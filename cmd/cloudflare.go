package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MayR-Labs/deployer-go/internal/cloudflare"
	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/naming"
	"github.com/MayR-Labs/deployer-go/internal/nodecli"
	"github.com/MayR-Labs/deployer-go/internal/project"
	"github.com/MayR-Labs/deployer-go/internal/utils"
)

// wranglerCLI is Cloudflare's wrangler, run from the project's node_modules
var wranglerCLI = nodeCLI{Package: "wrangler", Bin: "wrangler", Purpose: "deploys"}

// pagesMaxName is the longest Pages project name Cloudflare accepts
const pagesMaxName = 58

func cloudflareVerify(ctx context.Context, token string) (string, error) {
	client := cloudflare.NewClient(token)
	if err := client.VerifyToken(ctx); err != nil {
		// Account-owned tokens can't use the user verify endpoint, but can
		// list their account: that proves the token works too
		if errors.Is(err, cloudflare.ErrUnauthorized) {
			if accts, aerr := client.Accounts(ctx); aerr == nil && len(accts) > 0 {
				return accountNames(accts), nil
			}
		}
		return "", err
	}
	if u, err := client.CurrentUser(ctx); err == nil && u.Email != "" {
		return u.Email, nil
	}
	accts, err := client.Accounts(ctx)
	if err != nil {
		return "", err
	}
	return accountNames(accts), nil
}

func accountNames(accts []cloudflare.Account) string {
	switch len(accts) {
	case 0:
		return "a token with no accounts"
	case 1:
		return accts[0].Name
	default:
		return fmt.Sprintf("%s (+%d more accounts)", accts[0].Name, len(accts)-1)
	}
}

func cloudflareDescribe(c *config.Configuration) string {
	cf := c.Cloudflare
	if cf == nil {
		return "-"
	}
	if cf.Product == config.CloudflarePages {
		return "Pages " + cf.Project
	}
	return "Worker " + cf.Project
}

func cloudflareConfigure(ctx context.Context, cc *configureContext, c *config.Configuration) error {
	client := cloudflare.NewClient(cc.Token)
	accts, err := client.Accounts(ctx)
	if err != nil {
		return fmt.Errorf("listing your Cloudflare accounts (the token needs Account Settings: Read): %w", err)
	}
	if len(accts) == 0 {
		return errors.New("this token can't see any Cloudflare accounts")
	}
	groups := make([]group, len(accts))
	for i, a := range accts {
		// No slug: account names ("Ada's Account") make poor name prefixes
		groups[i] = group{ID: a.ID, Name: a.Name}
	}

	nextjs := cc.Project.Framework == "nextjs"
	staticExport := nextjs && project.NextStaticExport(cc.File.Dir)
	def := 0
	if nextjs && !staticExport {
		def = 1
	}
	plain("")
	if staticExport {
		info(`Detected a Next.js static export (output: "export"): it deploys as plain files from out/, no OpenNext needed. Pages is the simplest fit.`)
	} else if nextjs {
		info("Detected Next.js: Cloudflare runs it on Workers through the OpenNext adapter (@opennextjs/cloudflare).")
	}
	product, err := choose("Deploy to", []string{
		"Cloudflare Pages: upload a static build output directory",
		"Cloudflare Workers: run wrangler deploy (Next.js via OpenNext, or a Worker with static assets)",
	}, def)
	if err != nil {
		return err
	}

	cf := &config.Cloudflare{}
	if product == 0 {
		err = cloudflarePages(ctx, cc, client, groups, cf)
	} else {
		err = cloudflareWorkers(ctx, cc, client, groups, cf)
	}
	if err != nil {
		return err
	}
	if changed, err := ensureGitignored(cc.File.Dir, ".wrangler", "Wrangler local state"); err != nil {
		warn("could not update .gitignore: %v", err)
	} else if changed {
		cc.Touched = append(cc.Touched, ".gitignore")
	}
	c.Cloudflare = cf
	return nil
}

func cloudflarePages(ctx context.Context, cc *configureContext, client *cloudflare.Client, groups []group, cf *config.Cloudflare) error {
	branch, err := askProductionBranch(cc)
	if err != nil {
		return err
	}
	toTarget := func(g group, p *cloudflare.PagesProject) *target {
		return &target{ID: p.Name, Name: p.Name, URL: p.URL(), Group: g, Extra: p}
	}
	flow := targetFlow{
		Noun:     "project",
		NameHint: "<name>.pages.dev",
		Groups:   groups,
		MaxLen:   pagesMaxName,
		Find: func(ctx context.Context, g group, name string) (*target, error) {
			p, err := client.PagesProject(ctx, g.ID, name)
			if err != nil || p == nil {
				return nil, err
			}
			return toTarget(g, p), nil
		},
		List: func(ctx context.Context, g group) ([]target, error) {
			ps, err := client.PagesProjects(ctx, g.ID)
			if err != nil {
				return nil, err
			}
			out := make([]target, len(ps))
			for i := range ps {
				out[i] = *toTarget(g, &ps[i])
			}
			return out, nil
		},
		Create: func(ctx context.Context, g group, name string) (*target, error) {
			p, err := client.CreatePagesProject(ctx, g.ID, name, branch)
			if errors.Is(err, cloudflare.ErrNameTaken) {
				return nil, errNameTaken
			}
			if err != nil {
				return nil, err
			}
			return toTarget(g, p), nil
		},
	}
	t, err := flow.run(ctx, cc)
	if err != nil {
		return err
	}
	if p, ok := t.Extra.(*cloudflare.PagesProject); ok && p.ProductionBranch != "" && p.ProductionBranch != branch {
		warn("Cloudflare treats %s as this project's production branch; deployer will use %s (change it in the Pages settings to match)", p.ProductionBranch, branch)
	}

	out := defaultOutputDir(cc.Project.Framework)
	build, err := ask("Build command, run before each deploy (empty: deploy what's built)", project.RunCommand(cc.Project.PackageManager, "build"))
	if err != nil {
		return err
	}
	out, err = askRequired("Output directory to upload", out, nil)
	if err != nil {
		return err
	}
	*cf = config.Cloudflare{
		Account: t.Group.Name, AccountID: t.Group.ID, Product: config.CloudflarePages, Project: t.Name,
		Build:  config.CloudflareBuild{Command: build, OutputDir: out},
		Deploy: config.Deploy{Production: config.ProductionAuto, ProductionBranch: branch},
	}
	return nil
}

func cloudflareWorkers(ctx context.Context, cc *configureContext, client *cloudflare.Client, groups []group, cf *config.Cloudflare) error {
	toTarget := func(g group, name string) *target {
		return &target{ID: name, Name: name, Group: g}
	}
	flow := targetFlow{
		Noun:         "Worker",
		Groups:       groups,
		MaxLen:       63,
		CreateLabel:  "Use a new Worker name (created by the first deploy)",
		CreatedLater: true,
		Find: func(ctx context.Context, g group, name string) (*target, error) {
			ws, err := client.Workers(ctx, g.ID)
			if err != nil {
				return nil, err
			}
			for _, w := range ws {
				if w.ID == name {
					return toTarget(g, name), nil
				}
			}
			return nil, nil
		},
		List: func(ctx context.Context, g group) ([]target, error) {
			ws, err := client.Workers(ctx, g.ID)
			if err != nil {
				return nil, err
			}
			out := make([]target, len(ws))
			for i, w := range ws {
				out[i] = *toTarget(g, w.ID)
			}
			return out, nil
		},
		Create: func(ctx context.Context, g group, name string) (*target, error) {
			return toTarget(g, name), nil
		},
	}
	t, err := flow.run(ctx, cc)
	if err != nil {
		return err
	}
	if sub, err := client.WorkersSubdomain(ctx, t.Group.ID); err == nil && sub != "" {
		info("It will be served at https://%s.%s.workers.dev (plus any routes in your wrangler config)", t.Name, sub)
	}

	pm := cc.Project.PackageManager
	dir := cc.File.Dir
	tool := cloudflare.ToolWrangler
	buildDef := project.RunCommand(pm, "build")
	staticExport := cc.Project.Framework == "nextjs" && project.NextStaticExport(dir)
	if staticExport {
		if !hasWranglerConfig(dir) {
			if err := writeStaticWranglerConfig(cc, t.Name, "out"); err != nil {
				warn("could not write wrangler.jsonc: %v", err)
			}
		}
	} else if cc.Project.Framework == "nextjs" || project.HasDependency(dir, "@opennextjs/cloudflare") {
		useOpenNext, err := confirmDefault("Deploy with OpenNext (opennextjs-cloudflare build, then deploy / upload)?", true)
		if err != nil {
			return err
		}
		if useOpenNext {
			tool = cloudflare.ToolOpenNext
			buildDef = project.ExecCommand(pm, "opennextjs-cloudflare build")
			if !project.HasDependency(dir, "@opennextjs/cloudflare") {
				warn("@opennextjs/cloudflare isn't a dependency yet. Set it up with `%s` (https://opennext.js.org/cloudflare/get-started)",
					project.InstallCommand(pm, "@opennextjs/cloudflare"))
			}
			if !hasWranglerConfig(dir) {
				warn("No wrangler config found: OpenNext needs a wrangler.jsonc whose name is %q", t.Name)
			}
		}
	} else if !hasWranglerConfig(dir) {
		warn("No wrangler config found: wrangler deploy needs one (main script and/or assets directory)")
	}
	build, err := ask("Build command, run before each deploy (empty: none)", buildDef)
	if err != nil {
		return err
	}
	branch, err := askProductionBranch(cc)
	if err != nil {
		return err
	}
	*cf = config.Cloudflare{
		Account: t.Group.Name, AccountID: t.Group.ID, Product: config.CloudflareWorkers, Project: t.Name,
		Tool: tool, Build: config.CloudflareBuild{Command: build},
		Deploy: config.Deploy{Production: config.ProductionAuto, ProductionBranch: branch},
	}
	return nil
}

// writeStaticWranglerConfig offers to create a wrangler.jsonc that serves
// assetsDir as a static-assets Worker
func writeStaticWranglerConfig(cc *configureContext, name, assetsDir string) error {
	ok, err := confirmDefault(fmt.Sprintf("No wrangler config found. Create wrangler.jsonc serving ./%s as static assets?", assetsDir), true)
	if err != nil || !ok {
		if err == nil {
			warn("wrangler deploy needs a wrangler config with assets.directory set to ./%s", assetsDir)
		}
		return err
	}
	body := fmt.Sprintf(`{
  "$schema": "node_modules/wrangler/config-schema.json",
  "name": %q,
  "compatibility_date": %q,
  "assets": {
    "directory": "./%s",
    "not_found_handling": "404-page"
  }
}
`, name, time.Now().UTC().Format("2006-01-02"), assetsDir)
	if err := utils.WriteFileAtomic(filepath.Join(cc.File.Dir, "wrangler.jsonc"), []byte(body), 0o644); err != nil {
		return err
	}
	cc.Touched = append(cc.Touched, "wrangler.jsonc")
	success("Created wrangler.jsonc")
	return nil
}

func hasWranglerConfig(dir string) bool {
	for _, n := range []string{"wrangler.jsonc", "wrangler.json", "wrangler.toml"} {
		if utils.FileExists(filepath.Join(dir, n)) {
			return true
		}
	}
	return false
}

// defaultOutputDir guesses a static build's output directory
func defaultOutputDir(framework string) string {
	switch framework {
	case "nextjs":
		return "out"
	case "gatsby":
		return "public"
	case "create-react-app":
		return "build"
	case "sveltekit":
		return "build"
	}
	return "dist"
}

// ── Deploy ──────────────────────────────────────────────────────────────────

func cloudflareLiveMessage(ctx context.Context, dc *deployContext) (string, error) {
	cf := dc.Entry.Cloudflare
	client := cloudflare.NewClient(dc.Token)
	if cf.Product == config.CloudflareWorkers {
		return client.WorkerDeploymentMessage(ctx, cf.AccountID, cf.Project)
	}
	p, err := client.PagesProject(ctx, cf.AccountID, cf.Project)
	if err != nil || p == nil || p.CanonicalDeployment == nil {
		return "", err
	}
	return p.CanonicalDeployment.Trigger.Metadata.CommitMessage, nil
}

func cloudflareDeploy(ctx context.Context, dc *deployContext) error {
	cf := dc.Entry.Cloudflare
	if cf.Product == config.CloudflarePages {
		return pagesDeploy(ctx, dc, cf)
	}
	return workersDeploy(ctx, dc, cf)
}

func cloudflareEnv(dc *deployContext, cf *config.Cloudflare) []string {
	return nodecli.Env(map[string]string{cloudflare.TokenEnvVar: dc.Token, cloudflare.AccountEnvVar: cf.AccountID})
}

func pagesDeploy(ctx context.Context, dc *deployContext, cf *config.Cloudflare) error {
	client := cloudflare.NewClient(dc.Token)
	proj, err := client.PagesProject(ctx, cf.AccountID, cf.Project)
	if err != nil {
		return err
	}
	if proj == nil {
		return fmt.Errorf("Pages project %s doesn't exist in account %s, or this token can't see it", cf.Project, cf.Account)
	}

	production, reason := decideProduction(dc, cf.Deploy)
	message := finalMessage(dc)
	// Cloudflare decides production by branch: send its production branch
	// for production deploys, and anything else for previews
	prodBranch := proj.ProductionBranch
	if prodBranch == "" {
		prodBranch = cf.Deploy.Branch()
	}
	branch := prodBranch
	if !production {
		branch = previewAlias(dc, pagesMaxAlias)
		if branch == "" || branch == prodBranch {
			branch = strings.TrimRight(("preview-" + branch), "-")
		}
	}
	kind, err := announceDeploy(dc, production, reason, proj.Name, proj.URL())
	if err != nil {
		return err
	}

	found, err := wranglerCLI.require(dc.File.Dir)
	if err != nil {
		return err
	}
	if err := runBuildCommand(dc.File.Dir, cf.Build.Command, cloudflareEnv(dc, cf)); err != nil {
		return err
	}
	opts := cloudflare.PagesOptions{
		Project: proj.Name, OutputDir: cf.Build.OutputDir, Branch: branch,
		CommitHash: commitSHA(dc), CommitMessage: message, CommitDirty: treeDirty(dc),
		ExtraArgs: dc.ExtraArgs,
	}
	plain("$ wrangler %s", shellJoin(opts.Args()))
	res, err := cloudflare.Run(found, dc.File.Dir, dc.Token, cf.AccountID, opts.Args(), os.Stderr)
	if err != nil {
		return err
	}
	if res.Environment != "" && (res.Environment == "production") != production {
		warn("Cloudflare made this a %s deploy (the project's production branch is %s)", res.Environment, prodBranch)
		production = res.Environment == "production"
	}
	url := res.URL
	if production {
		url = proj.URL()
	} else if res.Alias != "" {
		url = res.Alias
	}
	logs := ""
	if res.DeploymentID != "" {
		logs = fmt.Sprintf("https://dash.cloudflare.com/%s/pages/view/%s/%s", cf.AccountID, proj.Name, res.DeploymentID)
	}
	return finishDeploy(dc, deployReport{
		Kind: kind, Production: production, URL: url, DeployURL: res.URL, Permalink: res.URL,
		DeployID: res.DeploymentID, LogsURL: logs, SiteID: proj.ID, SiteName: proj.Name,
	})
}

// pagesMaxAlias keeps <branch>.<project>.pages.dev's first label short
const pagesMaxAlias = 28

func workersDeploy(ctx context.Context, dc *deployContext, cf *config.Cloudflare) error {
	production, reason := decideProduction(dc, cf.Deploy)
	message := finalMessage(dc)
	client := cloudflare.NewClient(dc.Token)
	sub, _ := client.WorkersSubdomain(ctx, cf.AccountID)
	prodURL := ""
	if sub != "" {
		prodURL = fmt.Sprintf("https://%s.%s.workers.dev", cf.Project, sub)
	}
	kind, err := announceDeploy(dc, production, reason, "Worker "+cf.Project, prodURL)
	if err != nil {
		return err
	}

	tool := cf.Tool
	if tool == "" {
		tool = cloudflare.ToolWrangler
	}
	if tool == cloudflare.ToolOpenNext && project.NextStaticExport(dc.File.Dir) {
		return errors.New(`this Next.js app is a static export (output: "export" in next.config), which OpenNext can't build. ` +
			`Deploy out/ as static assets instead: re-run ` + "`deployer add`" + `, or set cloudflare.tool to "wrangler", ` +
			`build.command to your build script, and point wrangler.jsonc's assets.directory at ./out`)
	}
	var found *nodecli.CLI
	if tool == cloudflare.ToolOpenNext {
		found, err = nodeCLI{Package: "@opennextjs/cloudflare", Bin: tool}.require(dc.File.Dir)
	} else {
		found, err = wranglerCLI.require(dc.File.Dir)
	}
	if err != nil {
		return err
	}
	if err := runBuildCommand(dc.File.Dir, cf.Build.Command, cloudflareEnv(dc, cf)); err != nil {
		return err
	}
	opts := cloudflare.WorkerOptions{
		Tool: tool, Name: cf.Project, Production: production, Message: message, ExtraArgs: dc.ExtraArgs,
	}
	if !production {
		opts.PreviewAlias = workerAlias(dc, cf.Project)
	}
	plain("$ %s %s", tool, shellJoin(opts.Args()))
	res, err := cloudflare.Run(found, dc.File.Dir, dc.Token, cf.AccountID, opts.Args(), os.Stderr)
	if err != nil {
		return err
	}

	r := deployReport{
		Kind: kind, Production: production, DeployID: res.DeploymentID, SiteID: cf.Project, SiteName: cf.Project,
		LogsURL: fmt.Sprintf("https://dash.cloudflare.com/%s/workers/services/view/%s/production/deployments", cf.AccountID, cf.Project),
	}
	if production {
		r.URL = prodURL
		if len(res.Targets) > 0 {
			r.URL = withScheme(res.Targets[0])
		}
		r.DeployURL = r.URL
	} else {
		r.Permalink, r.DeployURL = res.PreviewURL, res.PreviewURL
		r.URL = res.PreviewAliasURL
		if r.URL == "" {
			r.URL = res.PreviewURL
		}
		if r.URL == "" {
			warn("Cloudflare returned no preview URL: enable workers.dev or preview_urls for this Worker")
			r.URL = prodURL + " (version " + res.DeploymentID + " uploaded, not deployed)"
		}
	}
	return finishDeploy(dc, r)
}

// workerAlias is the preview alias: it must start with a letter, and
// <alias>-<worker> must fit in 63 characters
func workerAlias(dc *deployContext, worker string) string {
	room := naming.MaxLength - len(worker) - 1
	if room < 3 {
		return ""
	}
	a := previewAlias(dc, room)
	if a != "" && (a[0] < 'a' || a[0] > 'z') {
		a = strings.TrimRight(("b-" + a), "-")
		if len(a) > room {
			a = strings.TrimRight(a[:room], "-")
		}
	}
	return a
}

func commitSHA(dc *deployContext) string {
	if dc.CI.SHA != "" {
		return dc.CI.SHA
	}
	sha, _ := project.Git(dc.File.Dir, "rev-parse", "HEAD")
	return sha
}

func treeDirty(dc *deployContext) bool {
	changes, err := project.Changes(dc.File.Dir)
	return err == nil && len(changes) > 0
}
