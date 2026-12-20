package cmd

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/MayR-Labs/deployer-go/internal/cloudflare"
	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/netlify"
	"github.com/MayR-Labs/deployer-go/internal/vercel"
)

// maxReleases is how many deploys rollback and promote offer
const maxReleases = 10

// release is a deploy (Netlify, Vercel, Pages) or a Worker deployment or
// version, in a shape rollback and promote can list and act on
type release struct {
	ID      string
	Short   string // shown instead of ID when set
	When    time.Time
	Message string
	URL     string
	Live    bool
	Note    string // e.g. "production build"
	// versions is the traffic split a Worker deployment restores
	versions []cloudflare.VersionSplit
	// production marks a Vercel deployment built for production
	production bool
}

func (r release) label() string {
	id := r.ID
	if r.Short != "" {
		id = r.Short
	}
	msg := strings.TrimSpace(strings.SplitN(r.Message, "\n", 2)[0])
	if msg == "" {
		msg = "(no message)"
	} else if len(msg) > 60 {
		msg = msg[:57] + "…"
	}
	s := fmt.Sprintf("%s  %-10s  %s", id, ago(r.When), msg)
	if r.Note != "" {
		s += "  [" + r.Note + "]"
	}
	if r.Live {
		s += "  ← live"
	}
	return s
}

// matches reports whether ref names r: its ID, a prefix of it, or its URL
func (r release) matches(ref string) bool {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return false
	}
	if r.ID == ref || r.Short == ref || (len(ref) >= 6 && strings.HasPrefix(r.ID, ref)) {
		return true
	}
	host := func(u string) string {
		u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
		return strings.TrimSuffix(u, "/")
	}
	return r.URL != "" && host(r.URL) == host(ref)
}

// releaseOps lists and switches the live deploy of one configuration
type releaseOps struct {
	noun string // "deploy", "deployment" or "version"
	// production lists recent production releases, newest first
	production func(ctx context.Context) ([]release, error)
	// previews lists recent releases that could be promoted, newest first
	previews func(ctx context.Context) ([]release, error)
	// find resolves a deploy ID or URL given on the command line (nil: by ID only)
	find     func(ctx context.Context, ref string) (*release, error)
	rollback func(ctx context.Context, r release) error
	promote  func(ctx context.Context, r release) error
	// after is printed once a rollback succeeded, when set
	afterRollback string
}

func releaseOpsFor(e config.Entry, token string) (*releaseOps, error) {
	switch e.Platform {
	case config.PlatformNetlify:
		if e.Netlify == nil {
			break
		}
		return netlifyReleases(netlify.NewClient(token), e.Netlify.Site.ID), nil
	case config.PlatformVercel:
		if e.Vercel == nil {
			break
		}
		return vercelReleases(vercel.NewClient(token), e.Vercel), nil
	case config.PlatformCloudflare:
		if e.Cloudflare == nil {
			break
		}
		c := cloudflare.NewClient(token)
		if e.Cloudflare.Product == config.CloudflareWorkers {
			return workerReleases(c, e.Cloudflare.AccountID, e.Cloudflare.Project), nil
		}
		return pagesReleases(c, e.Cloudflare.AccountID, e.Cloudflare.Project), nil
	}
	return nil, fmt.Errorf("configuration %q has no %s settings", e.Name, e.Platform)
}

func netlifyReleases(c *netlify.Client, siteID string) *releaseOps {
	list := func(ctx context.Context, production bool) ([]release, error) {
		live, err := c.PublishedDeployID(ctx, siteID)
		if err != nil {
			return nil, err
		}
		deploys, err := c.Deploys(ctx, siteID, 50)
		if err != nil {
			return nil, err
		}
		var out []release
		for _, d := range deploys {
			if !d.IsReady() || d.IsProduction() != production {
				continue
			}
			r := release{ID: d.ID, When: d.CreatedAt, Message: d.Title, URL: d.URL(), Live: d.ID == live}
			if !production {
				r.Note = d.Context
				if d.Branch != "" {
					r.Note += " · " + d.Branch
				}
			}
			out = append(out, r)
		}
		return out, nil
	}
	restore := func(ctx context.Context, r release) error {
		_, err := c.RestoreDeploy(ctx, siteID, r.ID)
		return err
	}
	return &releaseOps{
		noun:       "deploy",
		production: func(ctx context.Context) ([]release, error) { return list(ctx, true) },
		previews:   func(ctx context.Context) ([]release, error) { return list(ctx, false) },
		find: func(ctx context.Context, ref string) (*release, error) {
			id := ref
			if u := netlify.DeployIDFromURL(ref); u != "" {
				id = u
			}
			d, err := c.Deploy(ctx, siteID, id)
			if err != nil {
				return nil, err
			}
			return &release{ID: d.ID, When: d.CreatedAt, Message: d.Title, URL: d.URL(), Note: d.Context}, nil
		},
		rollback: restore,
		promote:  restore,
	}
}

func vercelReleases(c *vercel.Client, v *config.Vercel) *releaseOps {
	team, project := v.OrgID, v.Project.ID
	toRelease := func(d vercel.ListedDeployment, live string) release {
		id := d.DeploymentID()
		return release{
			ID: id, When: d.CreatedAt(), Message: d.Message(), URL: "https://" + d.URL,
			Live: id == live, production: d.IsProduction(),
		}
	}
	return &releaseOps{
		noun: "deployment",
		production: func(ctx context.Context) ([]release, error) {
			live, err := c.LiveDeploymentID(ctx, team, project)
			if err != nil {
				return nil, err
			}
			ds, err := c.Deployments(ctx, team, project, "production", maxReleases)
			if err != nil {
				return nil, err
			}
			out := make([]release, 0, len(ds))
			for _, d := range ds {
				out = append(out, toRelease(d, live))
			}
			return out, nil
		},
		// previews, plus production builds newer than the live one (e.g. made
		// while a rollback paused production domain assignment)
		previews: func(ctx context.Context) ([]release, error) {
			live, err := c.LiveDeploymentID(ctx, team, project)
			if err != nil {
				return nil, err
			}
			prod, err := c.Deployments(ctx, team, project, "production", maxReleases)
			if err != nil {
				return nil, err
			}
			prev, err := c.Deployments(ctx, team, project, "preview", maxReleases)
			if err != nil {
				return nil, err
			}
			var out []release
			for _, d := range prod {
				if d.DeploymentID() == live {
					break // older ones are rollback candidates
				}
				r := toRelease(d, live)
				r.Note = "production build"
				out = append(out, r)
			}
			for _, d := range prev {
				r := toRelease(d, live)
				r.Note = "preview"
				out = append(out, r)
			}
			sort.SliceStable(out, func(i, j int) bool { return out[i].When.After(out[j].When) })
			return out, nil
		},
		find: func(ctx context.Context, ref string) (*release, error) {
			d, err := c.Deployment(ctx, team, ref)
			if err != nil {
				return nil, err
			}
			return &release{ID: d.ID, Message: d.Meta["deployMessage"], URL: "https://" + d.URL, production: d.Target == "production"}, nil
		},
		rollback: func(ctx context.Context, r release) error {
			return c.Rollback(ctx, team, project, r.ID, "deployer rollback")
		},
		promote: func(ctx context.Context, r release) error {
			if r.production {
				return c.Promote(ctx, team, project, r.ID)
			}
			// Vercel only promotes production builds as they are; a preview
			// is rebuilt with the production environment
			warn("Vercel can't promote a preview as is: it is rebuilt with the production environment.")
			d, err := c.RedeployToProduction(ctx, team, v.Project.Name, r.ID)
			if err != nil {
				return err
			}
			info("🔨 Production build started: https://%s", d.URL)
			if d.InspectorURL != "" {
				info("   follow it at %s", d.InspectorURL)
			}
			return nil
		},
		afterRollback: "Vercel won't put new production deploys live until you promote one (`deployer promote`).",
	}
}

func pagesReleases(c *cloudflare.Client, accountID, project string) *releaseOps {
	return &releaseOps{
		noun: "deployment",
		production: func(ctx context.Context) ([]release, error) {
			live, err := c.PagesLiveDeploymentID(ctx, accountID, project)
			if err != nil {
				return nil, err
			}
			ds, err := c.PagesDeployments(ctx, accountID, project, "production")
			if err != nil {
				return nil, err
			}
			var out []release
			for _, d := range ds {
				if !d.IsReady() {
					continue
				}
				out = append(out, release{
					ID: d.ID, Short: d.ShortID, When: d.CreatedOn, Message: d.Trigger.Metadata.CommitMessage,
					URL: d.URL, Live: d.ID == live,
				})
			}
			return out, nil
		},
		rollback: func(ctx context.Context, r release) error {
			_, err := c.RollbackPages(ctx, accountID, project, r.ID)
			return err
		},
	}
}

func workerReleases(c *cloudflare.Client, accountID, script string) *releaseOps {
	splitLabel := func(vs []cloudflare.VersionSplit) string {
		parts := make([]string, len(vs))
		for i, v := range vs {
			parts[i] = fmt.Sprintf("%s %g%%", short(v.VersionID), v.Percentage)
		}
		return strings.Join(parts, ", ")
	}
	versionsList := func(ctx context.Context) ([]release, error) {
		ds, err := c.WorkerDeployments(ctx, accountID, script)
		if err != nil {
			return nil, err
		}
		live := map[string]bool{}
		if len(ds) > 0 {
			for _, v := range ds[0].Versions {
				live[v.VersionID] = true
			}
		}
		vs, err := c.WorkerVersions(ctx, accountID, script, maxReleases)
		if err != nil {
			return nil, err
		}
		out := make([]release, 0, len(vs))
		for _, v := range vs {
			out = append(out, release{
				ID: v.ID, Short: fmt.Sprintf("v%d %s", v.Number, short(v.ID)), When: v.Metadata.CreatedOn,
				Message: v.Message(), Live: live[v.ID],
			})
		}
		return out, nil
	}
	deploy := func(what string) func(ctx context.Context, r release) error {
		return func(ctx context.Context, r release) error {
			versions := r.versions
			if len(versions) == 0 {
				versions = []cloudflare.VersionSplit{{VersionID: r.ID, Percentage: 100}}
			}
			_, err := c.DeployWorkerVersions(ctx, accountID, script, versions, "deployer "+what+" to "+splitLabel(versions))
			if err != nil {
				return fmt.Errorf("%w (if secrets or bindings changed since that version, use `wrangler rollback`, which can force it)", err)
			}
			return nil
		}
	}
	return &releaseOps{
		noun: "version",
		// past deployments, each restoring its own traffic split
		production: func(ctx context.Context) ([]release, error) {
			ds, err := c.WorkerDeployments(ctx, accountID, script)
			if err != nil {
				return nil, err
			}
			if len(ds) > maxReleases {
				ds = ds[:maxReleases]
			}
			out := make([]release, 0, len(ds))
			for i, d := range ds {
				msg := d.Message()
				if msg == "" {
					msg = d.Source
				}
				out = append(out, release{
					ID: d.ID, Short: short(d.ID), When: d.CreatedOn, Message: msg,
					Note: splitLabel(d.Versions), Live: i == 0, versions: d.Versions,
				})
			}
			return out, nil
		},
		previews: versionsList,
		rollback: deploy("rollback"),
		promote:  deploy("promote"),
	}
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

var (
	rollbackTo     string
	rollbackYes    bool
	rollbackPrompt bool
	promoteYes     bool
	promotePrompt  bool
)

var rollbackCmd = &cobra.Command{
	Use:   "rollback [configuration]",
	Short: "Make an earlier production deploy live again",
	Long: `Lists the configuration's recent production deploys (newest first, the live
one marked) and makes the one you pick live again, without rebuilding.

Netlify publishes the chosen deploy, Vercel points production domains back at
it (and stops promoting new production deploys until you run deployer
promote), Cloudflare Pages rolls back to it, and a Worker gets a new deployment
with that deployment's versions.

In CI or with --non-interactive, pass --to <deploy-id> and --yes.`,
	Example: `  deployer rollback
  deployer rollback production
  deployer rollback production --to 65f1c2a9e4b0d10008a1b2c3 --yes`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		e, ops, err := releaseSetup(ctx, args, rollbackPrompt)
		if err != nil {
			return err
		}
		list, err := ops.production(ctx)
		if err != nil {
			return fmt.Errorf("listing production %ss: %w", ops.noun, err)
		}

		var target release
		if rollbackTo != "" {
			target = release{ID: rollbackTo}
			for _, r := range list {
				if r.matches(rollbackTo) {
					target = r
					break
				}
			}
		} else {
			if len(list) == 0 {
				return fmt.Errorf("%q has no production %ss to roll back to", e.Name, ops.noun)
			}
			if err := requireInteractive("choosing a " + ops.noun); err != nil {
				return fmt.Errorf("%w; pass --to <%s-id>", err, ops.noun)
			}
			def := 0
			for i, r := range list {
				if r.Live && i+1 < len(list) {
					def = i + 1 // the one before the live one
					break
				}
			}
			options := make([]string, len(list))
			for i, r := range list {
				options[i] = r.label()
			}
			i, err := choose(fmt.Sprintf("Roll %q back to which production %s?", e.Name, ops.noun), options, def)
			if err != nil {
				return err
			}
			target = list[i]
		}
		if target.Live {
			return fmt.Errorf("%s %s is already live", ops.noun, target.ID)
		}

		ok, err := confirmRelease(fmt.Sprintf("Make %s %s live for %q (%s)?", ops.noun, displayID(target), e.Name, describe(e.Configuration)), rollbackYes)
		if err != nil || !ok {
			return err
		}
		if err := ops.rollback(ctx, target); err != nil {
			return fmt.Errorf("rolling back to %s: %w", target.ID, err)
		}
		success("%s %s is live again", capitalize(ops.noun), displayID(target))
		if target.URL != "" {
			plain("   %s", target.URL)
		}
		if ops.afterRollback != "" {
			warn("%s", ops.afterRollback)
		}
		return nil
	},
}

var promoteCmd = &cobra.Command{
	Use:   "promote [configuration] [deploy-id-or-url]",
	Short: "Make a preview deploy the production one",
	Long: `Makes a preview deploy live in production. With no deploy named, lists the
configuration's recent previews to pick from.

Netlify publishes the deploy as is. Vercel promotes production builds as they
are and rebuilds a preview with the production environment (Vercel can't
promote a preview without a rebuild). A Worker sends 100% of traffic to the
chosen version (upload previews with wrangler versions upload). Cloudflare
Pages has no API for this: deploy the branch to production instead.

In CI or with --non-interactive, name the deploy and pass --yes.`,
	Example: `  deployer promote
  deployer promote staging
  deployer promote production https://my-app-git-feature-ada.vercel.app --yes`,
	Args: cobra.MaximumNArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		var ref string
		if len(args) == 2 {
			ref = args[1]
			args = args[:1]
		}
		e, ops, err := releaseSetup(ctx, args, promotePrompt)
		if err != nil {
			return err
		}
		if ops.promote == nil {
			return cloudflare.ErrPagesPromote
		}

		var target release
		if ref != "" {
			if ops.find != nil {
				r, err := ops.find(ctx, ref)
				if err != nil {
					return fmt.Errorf("finding %s %s: %w", ops.noun, ref, err)
				}
				target = *r
			} else {
				target = release{ID: ref}
				if list, err := ops.previews(ctx); err == nil {
					for _, r := range list {
						if r.matches(ref) {
							target = r
							break
						}
					}
				}
			}
		} else {
			list, err := ops.previews(ctx)
			if err != nil {
				return fmt.Errorf("listing preview %ss: %w", ops.noun, err)
			}
			if len(list) > maxReleases {
				list = list[:maxReleases]
			}
			if len(list) == 0 {
				return fmt.Errorf("%q has no preview %ss to promote", e.Name, ops.noun)
			}
			if err := requireInteractive("choosing a " + ops.noun); err != nil {
				return fmt.Errorf("%w; name the %s: deployer promote %s <%s-id-or-url>", err, ops.noun, e.Name, ops.noun)
			}
			options := make([]string, len(list))
			for i, r := range list {
				options[i] = r.label()
			}
			i, err := choose(fmt.Sprintf("Promote which %s of %q to production?", ops.noun, e.Name), options, 0)
			if err != nil {
				return err
			}
			target = list[i]
		}
		if target.Live {
			return fmt.Errorf("%s %s is already live", ops.noun, displayID(target))
		}

		ok, err := confirmRelease(fmt.Sprintf("Promote %s %s to production for %q (%s)?", ops.noun, displayID(target), e.Name, describe(e.Configuration)), promoteYes)
		if err != nil || !ok {
			return err
		}
		if err := ops.promote(ctx, target); err != nil {
			return fmt.Errorf("promoting %s: %w", target.ID, err)
		}
		success("Promoted %s %s to production", ops.noun, displayID(target))
		return nil
	},
}

// releaseSetup picks the configuration and its token
func releaseSetup(ctx context.Context, args []string, promptToken bool) (config.Entry, *releaseOps, error) {
	f, err := config.Find(".")
	if err != nil {
		return config.Entry{}, nil, err
	}
	ref := ""
	if len(args) == 1 {
		ref = args[0]
	}
	e, err := selectConfiguration(f, ref)
	if err != nil {
		return config.Entry{}, nil, err
	}
	p, err := platformByID(e.Platform)
	if err != nil {
		return config.Entry{}, nil, err
	}
	tok, err := resolveToken(ctx, p, e.ID, e.Name, promptToken)
	if err != nil {
		return config.Entry{}, nil, err
	}
	ops, err := releaseOpsFor(e, tok.Value)
	if err != nil {
		return config.Entry{}, nil, err
	}
	return e, ops, nil
}

// confirmRelease asks before changing what's live; --yes skips it and
// non-interactive runs need it
func confirmRelease(question string, yes bool) (bool, error) {
	if yes {
		return true, nil
	}
	if err := requireInteractive("confirming"); err != nil {
		return false, fmt.Errorf("%w; pass --yes", err)
	}
	ok, err := confirmDefault(question, true)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, errors.New("cancelled")
	}
	return true, nil
}

func displayID(r release) string {
	if r.Short != "" {
		return r.Short
	}
	return r.ID
}

func init() {
	rootCmd.AddCommand(rollbackCmd, promoteCmd)
	rf := rollbackCmd.Flags()
	rf.StringVar(&rollbackTo, "to", "", "deploy ID to make live (skips the menu; needed in CI)")
	rf.BoolVarP(&rollbackYes, "yes", "y", false, "don't ask for confirmation")
	rf.BoolVarP(&rollbackPrompt, "prompt-for-token", "P", false, "ask for the auth token now and don't save it")
	pf := promoteCmd.Flags()
	pf.BoolVarP(&promoteYes, "yes", "y", false, "don't ask for confirmation")
	pf.BoolVarP(&promotePrompt, "prompt-for-token", "P", false, "ask for the auth token now and don't save it")
}
