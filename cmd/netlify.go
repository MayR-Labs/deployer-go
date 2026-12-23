package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/naming"
	"github.com/MayR-Labs/deployer-go/internal/netlify"
	"github.com/MayR-Labs/deployer-go/internal/project"
	"github.com/MayR-Labs/deployer-go/internal/utils"
)

// maxListedSites is how many sites are listed before asking for a filter
const maxListedSites = 25

// netlifyMaxAlias keeps <alias>--<site>.netlify.app within a DNS label
const netlifyMaxAlias = 37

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

// netlifyCLI is netlify-cli, run from the project's node_modules
var netlifyCLI = nodeCLI{Package: "netlify-cli", Bin: "netlify", Purpose: "builds and deploys"}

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
	if changed, err := ensureGitignored(dir, ".netlify", "Netlify CLI local state"); err != nil {
		warn("could not update .gitignore: %v", err)
	} else if changed {
		cc.Touched = append(cc.Touched, ".gitignore")
	}

	return &config.Netlify{
		Build:  config.NetlifyBuild{NetlifyBuild: build, PublishDir: publish},
		Deploy: config.Deploy{Production: config.ProductionAuto, ProductionBranch: branch},
	}, nil
}

// ── Deploy ──────────────────────────────────────────────────────────────────

func netlifyLiveMessage(ctx context.Context, dc *deployContext) (string, error) {
	site, err := netlify.NewClient(dc.Token).Site(ctx, dc.Entry.Netlify.Site.ID)
	if err != nil || site.PublishedDeploy == nil {
		return "", err
	}
	return site.PublishedDeploy.Title, nil
}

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
		alias = previewAlias(dc, netlifyMaxAlias)
	}
	message := finalMessage(dc)

	kind, err := announceDeploy(dc, production, reason, site.Name, site.PrimaryURL())
	if err != nil {
		return err
	}

	found, err := netlifyCLI.require(dc.File.Dir)
	if err != nil {
		return err
	}
	cli := &netlify.CLI{CLI: found}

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

	return finishDeploy(ctx, dc, deployReport{
		Kind: kind, Production: production, URL: res.PrimaryURL(production),
		DeployURL: res.DeployURL, Permalink: res.Permalink(), DeployID: res.DeployID,
		LogsURL: res.Logs, SiteID: site.ID, SiteName: site.Name,
	})
}
