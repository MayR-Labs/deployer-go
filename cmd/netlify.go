package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/MayR-Labs/deployer-go/internal/ci"
	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/naming"
	"github.com/MayR-Labs/deployer-go/internal/netlify"
	"github.com/MayR-Labs/deployer-go/internal/project"
	"github.com/MayR-Labs/deployer-go/internal/utils"
)

// maxListedSites is how many sites are listed before asking for a filter
const maxListedSites = 25

func netlifyVerify(ctx context.Context, token string) (string, error) {
	u, err := netlify.NewClient(token).CurrentUser(ctx)
	if err != nil {
		return "", err
	}
	return u.Display(), nil
}

func netlifyDescribe(c *config.Configuration) string {
	if c.Netlify == nil {
		return "-"
	}
	return c.Netlify.Site.Name + ".netlify.app"
}

// ── Onboarding ──────────────────────────────────────────────────────────────

// lockfiles a dev-dependency install may change
var lockfiles = []string{"package.json", "pnpm-lock.yaml", "package-lock.json", "yarn.lock", "bun.lock", "bun.lockb"}

// netlifySetup makes sure netlify-cli is available, offering to install it
// in the project (recommended) or globally
func netlifySetup(ctx context.Context, cc *configureContext) error {
	dir := cc.File.Dir
	cli, _ := netlify.FindCLI(dir)
	if cli != nil && cli.Local {
		success("netlify-cli is in this project (%s)", firstLine(cli.Version(dir)))
		return nil
	}

	pm := cc.Project.PackageManager
	type option struct {
		label string
		run   []string
		dev   bool
	}
	var opts []option
	if cc.Project.HasPackageJSON {
		opts = append(opts, option{
			label: fmt.Sprintf("Add it to this project's dev dependencies (%s). Recommended: the same version runs locally and in CI", project.InstallCommand(pm, "netlify-cli")),
			run:   project.InstallDevArgs(pm, "netlify-cli"),
			dev:   true,
		})
	}
	if cli != nil {
		opts = append(opts, option{label: fmt.Sprintf("Keep using the global netlify-cli (%s)", cli.Path)})
	} else {
		global := project.InstallGlobalArgs("netlify-cli")
		opts = append(opts, option{label: "Install it globally (" + strings.Join(global, " ") + ")", run: global})
	}
	opts = append(opts, option{label: "Skip: I'll install it myself"})

	labels := make([]string, len(opts))
	for i, o := range opts {
		labels[i] = o.label
	}
	title := "Deployer builds and deploys with netlify-cli, which isn't installed yet."
	if cli != nil {
		title = "netlify-cli is installed globally but isn't one of this project's dependencies."
	}
	choice, err := choose(title, labels, 0)
	if err != nil {
		return err
	}
	o := opts[choice]
	if o.run == nil {
		if cli == nil {
			warn("Deploys need netlify-cli: run `%s` before `deployer deploy`", project.InstallCommand(pm, "netlify-cli"))
		}
		return nil
	}
	info("$ %s", strings.Join(o.run, " "))
	if err := project.Run(dir, o.run); err != nil {
		warn("%v. Install it later with `%s`; setup continues.", err, strings.Join(o.run, " "))
		return nil
	}
	if o.dev {
		cc.Touched = append(cc.Touched, lockfiles...)
	}
	success("Installed netlify-cli")
	return nil
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	if line == "" {
		return "installed"
	}
	return line
}

func netlifyConfigure(ctx context.Context, cc *configureContext, c *config.Configuration) error {
	client := netlify.NewClient(cc.Token)
	accounts, err := client.Accounts(ctx)
	if err != nil {
		return fmt.Errorf("listing your Netlify teams: %w", err)
	}
	if len(accounts) == 0 {
		return errors.New("this token has no Netlify teams")
	}
	teamSlugs := make([]string, len(accounts))
	for i, a := range accounts {
		teamSlugs[i] = a.Slug
	}

	in := naming.Inputs{
		Owner:   cc.Project.Owner(),
		Repo:    cc.Project.RepoName,
		Project: cc.Project.ProjectName(),
		Teams:   teamSlugs,
	}
	if !naming.IsProductionName(cc.ConfigName) {
		in.Suffix = cc.ConfigName
	}
	suggestions := naming.Suggest(in)

	// Suggested names that already exist in one of your teams: likely the
	// site the old GitHub action created, so offer to link it.
	existing := map[string]*netlify.Site{}
	for _, s := range suggestions {
		site, err := client.SiteByName(ctx, s.Name)
		if err != nil {
			return err
		}
		if site != nil {
			existing[s.Name] = site
		}
	}

	actionDefault := 0
	if len(existing) > 0 {
		actionDefault = 1
		plain("")
		for name, site := range existing {
			info("🔎 Found an existing site named %s (team %s)", name, site.AccountName)
		}
	}
	action, err := choose("Netlify site", []string{"Create a new site", "Link an existing site"}, actionDefault)
	if err != nil {
		return err
	}

	var site *netlify.Site
	if action == 1 {
		site, err = linkSite(ctx, client, accounts, suggestions, existing)
	} else {
		site, err = createSite(ctx, client, accounts, suggestions, existing)
	}
	if err != nil {
		return err
	}

	n, err := netlifyBuildSettings(cc)
	if err != nil {
		return err
	}
	n.Team = site.AccountSlug
	n.Site = config.Site{ID: site.ID, Name: site.Name}
	c.Netlify = n
	return nil
}

func linkSite(ctx context.Context, client *netlify.Client, accounts []netlify.Account, suggestions []naming.Suggestion, existing map[string]*netlify.Site) (*netlify.Site, error) {
	for {
		var options []string
		var picks []*netlify.Site
		for _, s := range suggestions {
			if site := existing[s.Name]; site != nil {
				options = append(options, fmt.Sprintf("%s  ★ matches %s (team %s)", site.Name, s.Pattern, site.AccountName))
				picks = append(picks, site)
			}
		}
		browseStart := len(options)
		for _, a := range accounts {
			options = append(options, fmt.Sprintf("Browse sites in team %s", a.Name))
		}
		options = append(options, "Enter a site name or ID")

		choice, err := choose("Which site?", options, 0)
		if err != nil {
			return nil, err
		}
		switch {
		case choice < browseStart:
			return picks[choice], nil
		case choice < browseStart+len(accounts):
			site, err := browseSites(ctx, client, accounts[choice-browseStart])
			if err != nil {
				return nil, err
			}
			if site != nil {
				return site, nil
			}
		default:
			ref, err := askRequired("Site name or ID", "", nil)
			if err != nil {
				return nil, err
			}
			site, err := findSite(ctx, client, ref)
			if err != nil {
				return nil, err
			}
			if site != nil {
				return site, nil
			}
			warn("no site %q is visible to this token", ref)
		}
	}
}

// findSite looks a site up by ID, name or <name>.netlify.app
func findSite(ctx context.Context, client *netlify.Client, ref string) (*netlify.Site, error) {
	ref = strings.TrimSuffix(strings.TrimSpace(ref), ".netlify.app")
	if site, err := client.Site(ctx, ref); err == nil {
		return site, nil
	} else if !netlify.IsNotFound(err) {
		var ae *netlify.APIError
		if !errors.As(err, &ae) {
			return nil, err
		}
	}
	return client.SiteByName(ctx, ref)
}

// browseSites lists a team's sites (filtered if there are many); nil means "go back"
func browseSites(ctx context.Context, client *netlify.Client, a netlify.Account) (*netlify.Site, error) {
	sites, err := client.Sites(ctx, a.Slug)
	if err != nil {
		return nil, err
	}
	if len(sites) == 0 {
		warn("team %s has no sites", a.Name)
		return nil, nil
	}
	sort.Slice(sites, func(i, j int) bool { return sites[i].Name < sites[j].Name })
	for len(sites) > maxListedSites {
		filter, err := ask(fmt.Sprintf("%d sites in %s; filter by name", len(sites), a.Name), "")
		if err != nil {
			return nil, err
		}
		var kept []netlify.Site
		for _, s := range sites {
			if strings.Contains(s.Name, strings.ToLower(filter)) {
				kept = append(kept, s)
			}
		}
		if len(kept) == 0 {
			warn("no sites match %q", filter)
			continue
		}
		sites = kept
	}
	options := make([]string, 0, len(sites)+1)
	for _, s := range sites {
		options = append(options, fmt.Sprintf("%s  (%s)", s.Name, s.PrimaryURL()))
	}
	options = append(options, "← Back")
	choice, err := choose("Sites in "+a.Name, options, 0)
	if err != nil || choice == len(sites) {
		return nil, err
	}
	return &sites[choice], nil
}

func createSite(ctx context.Context, client *netlify.Client, accounts []netlify.Account, suggestions []naming.Suggestion, existing map[string]*netlify.Site) (*netlify.Site, error) {
	taken := map[string]bool{}
	for {
		var options []string
		var picks []naming.Suggestion
		for _, s := range suggestions {
			if existing[s.Name] != nil || taken[s.Name] {
				continue
			}
			options = append(options, fmt.Sprintf("%s  (%s)", s.Name, s.Pattern))
			picks = append(picks, s)
		}
		options = append(options, "Enter a custom name")
		choice, err := choose("Name for the new site (<name>.netlify.app)", options, 0)
		if err != nil {
			return nil, err
		}

		var pick naming.Suggestion
		if choice < len(picks) {
			pick = picks[choice]
		} else {
			name, err := askRequired("Site name", "", func(s string) error {
				if !naming.Valid(s) {
					if slug := naming.Slug(s); slug != "" {
						return fmt.Errorf("use lowercase letters, digits and hyphens (e.g. %s)", slug)
					}
					return errors.New("use lowercase letters, digits and hyphens")
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
			pick = naming.Suggestion{Name: name}
		}

		team := pick.Team
		if team == "" {
			if len(accounts) == 1 {
				team = accounts[0].Slug
			} else {
				names := make([]string, len(accounts))
				for i, a := range accounts {
					names[i] = fmt.Sprintf("%s (%s)", a.Name, a.Slug)
				}
				i, err := choose("Create it in which team?", names, 0)
				if err != nil {
					return nil, err
				}
				team = accounts[i].Slug
			}
		}

		site, err := client.CreateSite(ctx, team, pick.Name)
		if errors.Is(err, netlify.ErrNameTaken) {
			warn("%s is already taken on Netlify, pick another name", pick.Name)
			taken[pick.Name] = true
			continue
		}
		if err != nil {
			return nil, err
		}
		success("Created %s (%s)", site.Name, site.PrimaryURL())
		return site, nil
	}
}

// netlifyBuildSettings asks how deploys are built and which branch is production
func netlifyBuildSettings(cc *configureContext) (*config.Netlify, error) {
	dir := cc.File.Dir
	tomlPath := filepath.Join(dir, netlify.TomlName)
	hasToml := utils.FileExists(tomlPath)

	publish := netlify.TomlPublishDir(dir)
	if publish == "" {
		publish = netlify.DefaultPublishDir(cc.Project.Framework)
	}
	plain("")
	if cc.Project.Framework == "nextjs" {
		info("Detected Next.js: netlify-cli runs the build so Netlify's Next.js runtime is applied.")
	}
	build, err := confirmDefault("Let netlify-cli run the build (netlify.toml, build plugins)?", true)
	if err != nil {
		return nil, err
	}
	publish, err = ask("Publish directory", publish)
	if err != nil {
		return nil, err
	}

	branchDefault := project.DefaultBranch(dir)
	if !naming.IsProductionName(cc.ConfigName) {
		branchDefault = naming.Slug(cc.ConfigName)
	}
	branch, err := ask("Branch whose deploys go to production on this site", branchDefault)
	if err != nil {
		return nil, err
	}

	if !hasToml {
		create, err := confirmDefault("No netlify.toml found. Create one?", true)
		if err != nil {
			return nil, err
		}
		if create {
			content := netlify.Toml(cc.Project.Framework, project.RunCommand(cc.Project.PackageManager, "build"))
			if err := utils.WriteFileAtomic(tomlPath, []byte(content), 0o644); err != nil {
				return nil, err
			}
			cc.Touched = append(cc.Touched, netlify.TomlName)
			success("Created %s", netlify.TomlName)
		}
	}
	if changed, err := ensureGitignored(dir, ".netlify"); err != nil {
		warn("could not update .gitignore: %v", err)
	} else if changed {
		cc.Touched = append(cc.Touched, ".gitignore")
	}

	return &config.Netlify{
		Build:  config.NetlifyBuild{NetlifyBuild: build, PublishDir: publish},
		Deploy: config.Deploy{Production: config.ProductionAuto, ProductionBranch: branch},
	}, nil
}

// ensureGitignored appends entry to an existing .gitignore if it isn't
// there, and reports whether it changed the file
func ensureGitignored(dir, entry string) (bool, error) {
	p := filepath.Join(dir, ".gitignore")
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		l := strings.Trim(strings.TrimSpace(line), "/")
		if l == entry {
			return false, nil
		}
	}
	s := string(data)
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	s += "\n# Netlify CLI local state\n" + entry + "\n"
	if err := utils.WriteFileAtomic(p, []byte(s), 0o644); err != nil {
		return false, err
	}
	info("Added %s to .gitignore", entry)
	return true, nil
}

// ── Deploy ──────────────────────────────────────────────────────────────────

func netlifyDeploy(ctx context.Context, dc *deployContext) error {
	n := dc.Entry.Netlify
	client := netlify.NewClient(dc.Token)
	site, err := client.Site(ctx, n.Site.ID)
	if netlify.IsNotFound(err) {
		return fmt.Errorf("site %s (%s) doesn't exist or this token can't see it", n.Site.Name, n.Site.ID)
	}
	if err != nil {
		return err
	}

	production, reason := decideProduction(dc, n.Deploy)
	alias := ""
	if !production {
		alias = previewAlias(dc)
	}
	message := dc.Message
	if message == "" {
		message = deployMessage(dc)
	}

	kind := "🔍 Preview"
	if production {
		kind = "🚀 Production"
	}
	info("%s deploy of %q to %s (%s)", kind, dc.Entry.Name, site.Name, reason)

	if production && !dc.Yes && !dc.CI.CI && !nonInteractive {
		ok, err := confirmDefault(fmt.Sprintf("Deploy to production at %s?", site.PrimaryURL()), false)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("cancelled (use --preview for a preview deploy)")
		}
	}

	cli, err := netlify.FindCLI(dc.File.Dir)
	if err != nil {
		pm := project.Inspect(dc.File.Dir).PackageManager
		return fmt.Errorf("%w: add it with `%s`", err, project.InstallCommand(pm, "netlify-cli"))
	}
	if !cli.Local {
		warn("using the global netlify-cli at %s (add it to the project for pinned versions)", cli.Path)
	}

	opts := netlify.DeployOptions{
		Dir:          dc.File.Dir,
		SiteID:       site.ID,
		Token:        dc.Token,
		PublishDir:   n.Build.PublishDir,
		FunctionsDir: n.Build.FunctionsDir,
		Filter:       n.Build.Filter,
		Build:        n.Build.NetlifyBuild,
		Production:   production,
		Alias:        alias,
		Message:      message,
		ExtraArgs:    dc.ExtraArgs,
	}
	plain("$ netlify %s", shellJoin(opts.Args(false)))
	res, err := cli.Deploy(opts, os.Stderr)
	if err != nil {
		return err
	}

	url := res.PrimaryURL(production)
	plain("")
	success("%s deploy is live: %s", kind, url)
	if p := res.Permalink(); p != "" {
		plain("   Permalink:  %s", p)
	}
	if res.Logs != "" {
		plain("   Deploy log: %s", res.Logs)
	}

	if err := ci.SetOutputs([][2]string{
		{"url", url}, {"deploy-url", res.DeployURL}, {"permalink", res.Permalink()},
		{"deploy-id", res.DeployID}, {"logs-url", res.Logs}, {"site-id", site.ID},
		{"site-name", site.Name}, {"production", fmt.Sprint(production)},
	}); err != nil {
		warn("%v", err)
	}
	if err := ci.AddSummary(summary(kind, dc.Entry.Name, url, res, dc.CI.SHA)); err != nil {
		warn("%v", err)
	}
	if dc.JSON {
		out := map[string]any{
			"configuration": dc.Entry.Name, "production": production, "url": url,
			"deploy_url": res.DeployURL, "permalink": res.Permalink(), "deploy_id": res.DeployID,
			"logs": res.Logs, "site_id": site.ID, "site_name": site.Name,
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}
	return nil
}

// shellJoin quotes arguments that contain spaces, for display
func shellJoin(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		if a == "" || strings.ContainsAny(a, " \t\"'$") {
			out[i] = strconv.Quote(a)
		} else {
			out[i] = a
		}
	}
	return strings.Join(out, " ")
}

// decideProduction applies --prod/--preview, then the configuration's mode
func decideProduction(dc *deployContext, d config.Deploy) (bool, string) {
	switch dc.Force {
	case "production":
		return true, "--prod"
	case "preview":
		return false, "--preview"
	}
	switch d.ProductionMode() {
	case config.ProductionAlways:
		return true, "production: always"
	case config.ProductionNever:
		return false, "production: never"
	}
	if dc.CI.PR > 0 {
		return false, fmt.Sprintf("pull request #%d", dc.CI.PR)
	}
	branch := currentBranch(dc)
	if branch == "" {
		return false, "unknown branch"
	}
	if branch == d.Branch() {
		return true, "on " + branch
	}
	return false, fmt.Sprintf("on %s, production is %s", branch, d.Branch())
}

func currentBranch(dc *deployContext) string {
	if dc.CI.Branch != "" {
		return dc.CI.Branch
	}
	b, err := project.Git(dc.File.Dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil || b == "HEAD" {
		return ""
	}
	return b
}

// previewAlias is --alias, else pr-<n> in a pull request, else the branch
// (aliases become part of a subdomain: <alias>--<site>.netlify.app)
func previewAlias(dc *deployContext) string {
	raw := dc.Alias
	if raw == "" {
		if dc.CI.PR > 0 {
			raw = fmt.Sprintf("pr-%d", dc.CI.PR)
		} else {
			raw = currentBranch(dc)
		}
	}
	alias := naming.Slug(raw)
	if len(alias) > 37 {
		alias = strings.TrimRight(alias[:37], "-")
	}
	return alias
}

func deployMessage(dc *deployContext) string {
	if dc.CI.PRTitle != "" {
		return dc.CI.PRTitle
	}
	if subject, err := project.Git(dc.File.Dir, "log", "-1", "--pretty=%s"); err == nil {
		return subject
	}
	return "Deployed with deployer"
}

func summary(kind, name, url string, res *netlify.DeployResult, sha string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "### %s deploy of %s\n\n| | |\n| :-- | :-- |\n| **URL** | %s |\n", kind, name, url)
	if p := res.Permalink(); p != "" {
		fmt.Fprintf(&b, "| **Permalink** | %s |\n", p)
	}
	if res.Logs != "" {
		fmt.Fprintf(&b, "| **Deploy log** | %s |\n", res.Logs)
	}
	if len(sha) >= 7 {
		fmt.Fprintf(&b, "| **Commit** | `%s` |\n", sha[:7])
	}
	return b.String() + "\n"
}
