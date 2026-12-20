package cmd

import (
	"context"
	"fmt"
	"net/url"
	"os/exec"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/MayR-Labs/deployer-go/internal/cloudflare"
	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/netlify"
	"github.com/MayR-Labs/deployer-go/internal/vercel"
)

var (
	openDashboard bool
	openPrint     bool
)

var openCmd = &cobra.Command{
	Use:   "open [configuration]",
	Short: "Open a configuration's live site (or its dashboard with --dashboard)",
	Long: `Opens the production URL of a configuration in your browser. With
--dashboard it opens the platform's page for the site, project or Worker
instead. The live URL is read from the platform when a token is available here
(custom domains included); otherwise it's the platform's default address.
--print (or a non-interactive run) prints the URL instead of opening it.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		f, err := config.Find(".")
		if err != nil {
			return err
		}
		ref := ""
		if len(args) == 1 {
			ref = args[0]
		}
		e, err := selectConfiguration(f, ref)
		if err != nil {
			return err
		}
		var u string
		if openDashboard {
			u = dashboardURL(e.Configuration)
		} else {
			u = liveURL(ctx, e)
		}
		if u == "" {
			return fmt.Errorf("no URL known for %q", e.Name)
		}
		if openPrint || nonInteractive {
			fmt.Println(u)
			return nil
		}
		info("Opening %s", u)
		if err := openBrowser(u); err != nil {
			warn("couldn't open a browser (%v): %s", err, u)
		}
		return nil
	},
}

// dashboardURL is the platform's page for a configuration's target
func dashboardURL(c *config.Configuration) string {
	switch c.Platform {
	case config.PlatformNetlify:
		if c.Netlify != nil {
			return "https://app.netlify.com/sites/" + url.PathEscape(c.Netlify.Site.Name) + "/overview"
		}
	case config.PlatformVercel:
		if v := c.Vercel; v != nil {
			if v.Team != "" {
				return "https://vercel.com/" + url.PathEscape(v.Team) + "/" + url.PathEscape(v.Project.Name)
			}
			return "https://vercel.com/dashboard"
		}
	case config.PlatformCloudflare:
		if cf := c.Cloudflare; cf != nil {
			base := "https://dash.cloudflare.com/" + url.PathEscape(cf.AccountID)
			if cf.Product == config.CloudflarePages {
				return base + "/pages/view/" + url.PathEscape(cf.Project)
			}
			return base + "/workers/services/view/" + url.PathEscape(cf.Project) + "/production"
		}
	}
	return ""
}

// liveURL asks the platform for the production URL when a token is
// available here, and falls back to the platform's default address
func liveURL(ctx context.Context, e config.Entry) string {
	c := e.Configuration
	tok := ""
	if p, err := platformByID(c.Platform); err == nil {
		tok, _, _ = availableToken(p, e)
	}
	switch c.Platform {
	case config.PlatformNetlify:
		if c.Netlify == nil {
			return ""
		}
		if tok != "" {
			if s, err := netlify.NewClient(tok).Site(ctx, c.Netlify.Site.ID); err == nil && s != nil && s.PrimaryURL() != "" {
				return s.PrimaryURL()
			}
		}
		return "https://" + c.Netlify.Site.Name + ".netlify.app"
	case config.PlatformVercel:
		if c.Vercel == nil {
			return ""
		}
		if tok != "" {
			if d, err := vercel.NewClient(tok).LatestProduction(ctx, c.Vercel.OrgID, c.Vercel.Project.ID); err == nil && d != nil && len(d.Alias) > 0 {
				return "https://" + d.Alias[0]
			}
		}
		return "https://" + c.Vercel.Project.Name + ".vercel.app"
	case config.PlatformCloudflare:
		cf := c.Cloudflare
		if cf == nil {
			return ""
		}
		if cf.Product == config.CloudflarePages {
			if tok != "" {
				if p, err := cloudflare.NewClient(tok).PagesProject(ctx, cf.AccountID, cf.Project); err == nil && p != nil {
					return p.URL()
				}
			}
			return "https://" + cf.Project + ".pages.dev"
		}
		if tok != "" {
			if sub, err := cloudflare.NewClient(tok).WorkersSubdomain(ctx, cf.AccountID); err == nil && sub != "" {
				return fmt.Sprintf("https://%s.%s.workers.dev", cf.Project, sub)
			}
		}
		warn("No token here to look up the Worker's address: opening its dashboard")
		return dashboardURL(c)
	}
	return ""
}

// openBrowser opens u with the system's default handler
func openBrowser(u string) error {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		c = exec.Command("open", u)
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		c = exec.Command("xdg-open", u)
	}
	return c.Start()
}

func init() {
	openCmd.Flags().BoolVarP(&openDashboard, "dashboard", "d", false, "open the platform dashboard instead of the site")
	openCmd.Flags().BoolVar(&openPrint, "print", false, "print the URL instead of opening it")
	rootCmd.AddCommand(openCmd)
}
