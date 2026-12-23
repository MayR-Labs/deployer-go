package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/naming"
	"github.com/MayR-Labs/deployer-go/internal/project"
	"github.com/MayR-Labs/deployer-go/internal/vercel"
)

// vercelCLI is the vercel CLI, run from the project's node_modules
var vercelCLI = nodeCLI{Package: "vercel", Bin: "vercel", Purpose: "builds and deploys"}

func vercelVerify(ctx context.Context, token string) (string, error) {
	u, err := vercel.NewClient(token).CurrentUser(ctx)
	if err != nil {
		return "", err
	}
	return u.Display(), nil
}

func vercelDescribe(c *config.Configuration) string {
	if c.Vercel == nil {
		return "-"
	}
	if c.Vercel.Team != "" {
		return c.Vercel.Team + "/" + c.Vercel.Project.Name
	}
	return c.Vercel.Project.Name
}

// vercelFramework maps deployer's framework detection to Vercel's slugs
func vercelFramework(f string) string {
	switch f {
	case "nextjs", "vite", "astro", "remix", "nuxtjs", "sveltekit", "gatsby":
		return f
	}
	return ""
}

func vercelConfigure(ctx context.Context, cc *configureContext, c *config.Configuration) error {
	client := vercel.NewClient(cc.Token)
	teams, err := client.Teams(ctx)
	if err != nil {
		return fmt.Errorf("listing your Vercel teams: %w", err)
	}
	if len(teams) == 0 {
		return errors.New("this token can't see any Vercel teams (a token scoped to one team still lists it)")
	}
	groups := make([]group, len(teams))
	for i, t := range teams {
		groups[i] = group{ID: t.ID, Slug: t.Slug, Name: t.Name}
	}
	toTarget := func(g group, p *vercel.Project) *target {
		return &target{ID: p.ID, Name: p.Name, URL: "https://" + p.Name + ".vercel.app", Group: g, Extra: p}
	}
	flow := targetFlow{
		Noun:   "project",
		Groups: groups,
		MaxLen: naming.MaxLength,
		Find: func(ctx context.Context, g group, name string) (*target, error) {
			p, err := client.ProjectByName(ctx, g.ID, name)
			if err != nil || p == nil {
				return nil, err
			}
			return toTarget(g, p), nil
		},
		List: func(ctx context.Context, g group) ([]target, error) {
			ps, err := client.Projects(ctx, g.ID, "")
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
			p, err := client.CreateProject(ctx, g.ID, name, vercelFramework(cc.Project.Framework))
			if errors.Is(err, vercel.ErrNameTaken) {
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

	plain("")
	info("Vercel can build the uploaded source itself (like a git deploy), or deploy\n" +
		"output built here with `vercel build` (needs the project's env vars locally,\n" +
		"which deployer pulls with `vercel pull`).")
	prebuilt, err := confirmDefault("Build here and upload the output (--prebuilt)?", false)
	if err != nil {
		return err
	}
	branch, err := askProductionBranch(cc)
	if err != nil {
		return err
	}
	if changed, err := ensureGitignored(cc.File.Dir, ".vercel", "Vercel CLI local state"); err != nil {
		warn("could not update .gitignore: %v", err)
	} else if changed {
		cc.Touched = append(cc.Touched, ".gitignore")
	}

	c.Vercel = &config.Vercel{
		Team:    t.Group.Slug,
		OrgID:   t.Group.ID,
		Project: config.VercelProject{ID: t.ID, Name: t.Name},
		Build:   config.VercelBuild{Prebuilt: prebuilt},
		Deploy:  config.Deploy{Production: config.ProductionAuto, ProductionBranch: branch},
	}
	return nil
}

// askProductionBranch asks which branch deploys to production (a
// non-production configuration suggests a branch named after it)
func askProductionBranch(cc *configureContext) (string, error) {
	def := project.DefaultBranch(cc.File.Dir)
	if !naming.IsProductionName(cc.ConfigName) {
		def = naming.Slug(cc.ConfigName)
	}
	return ask("Branch whose deploys go to production", strings.TrimSpace(def))
}

// ── Deploy ──────────────────────────────────────────────────────────────────

func vercelLiveMessage(ctx context.Context, dc *deployContext) (string, error) {
	v := dc.Entry.Vercel
	d, err := vercel.NewClient(dc.Token).LatestProduction(ctx, v.OrgID, v.Project.ID)
	if err != nil || d == nil {
		return "", err
	}
	return d.Meta["deployMessage"], nil
}

func vercelDeploy(ctx context.Context, dc *deployContext) error {
	v := dc.Entry.Vercel
	client := vercel.NewClient(dc.Token)
	proj, err := client.Project(ctx, v.OrgID, v.Project.ID)
	if vercel.IsNotFound(err) {
		return fmt.Errorf("project %s (%s) doesn't exist or this token can't see it", v.Project.Name, v.Project.ID)
	}
	if err != nil {
		return err
	}

	production, reason := decideProduction(dc, v.Deploy)
	message := finalMessage(dc)
	kind, err := announceDeploy(dc, production, reason, proj.Name, "")
	if err != nil {
		return err
	}

	found, err := vercelCLI.require(dc.File.Dir)
	if err != nil {
		return err
	}
	cli := &vercel.CLI{CLI: found}
	opts := vercel.DeployOptions{
		Dir: dc.File.Dir, Token: dc.Token, OrgID: v.OrgID, ProjectID: proj.ID,
		Prebuilt: v.Build.Prebuilt, Production: production,
		Meta:      map[string]string{"deployMessage": message},
		ExtraArgs: dc.ExtraArgs,
	}
	plain("$ vercel %s", shellJoin(opts.DeployArgs(true)))
	res, err := cli.Deploy(opts, os.Stderr)
	if err != nil {
		return err
	}
	res.URL = withScheme(res.URL)
	if res.ID == "" || res.InspectorURL == "" {
		if d, err := client.Deployment(ctx, v.OrgID, res.URL); err == nil {
			res.ID, res.InspectorURL = d.ID, d.InspectorURL
		}
	}

	url := res.URL
	if production {
		url = "https://" + proj.Name + ".vercel.app"
		if res.ProductionURL != "" {
			url = withScheme(res.ProductionURL)
		}
	} else if alias := vercelAlias(dc, proj.Name); alias != "" && res.ID != "" {
		// A stable preview URL: <project>-<alias>.vercel.app (names are global)
		if err := client.AssignAlias(ctx, v.OrgID, res.ID, alias); err != nil {
			warn("%v; the preview is still at %s", err, res.URL)
		} else {
			url = "https://" + alias
		}
	}
	return finishDeploy(ctx, dc, deployReport{
		Kind: kind, Production: production, URL: url, DeployURL: res.URL, Permalink: res.URL,
		DeployID: res.ID, LogsURL: res.InspectorURL, SiteID: proj.ID, SiteName: proj.Name,
	})
}

// vercelAlias is the preview host name <project>-<alias>.vercel.app, kept
// within one 63-character DNS label ("" if the project name leaves no room)
func vercelAlias(dc *deployContext, project string) string {
	room := naming.MaxLength - len(project) - 1
	if room < 3 {
		return ""
	}
	a := previewAlias(dc, room)
	if a == "" {
		return ""
	}
	return project + "-" + a + ".vercel.app"
}

func withScheme(u string) string {
	if u == "" || strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") {
		return u
	}
	return "https://" + u
}
