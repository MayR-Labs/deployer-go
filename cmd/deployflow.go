package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/MayR-Labs/deployer-go/internal/ci"
	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/naming"
	"github.com/MayR-Labs/deployer-go/internal/project"
)

// Deploy steps shared by every platform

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

// previewAlias is --alias, else pr-<n> in a pull request, else the branch,
// as a slug of at most maxLen characters (aliases become part of a subdomain)
func previewAlias(dc *deployContext, maxLen int) string {
	raw := dc.Alias
	if raw == "" {
		if dc.CI.PR > 0 {
			raw = fmt.Sprintf("pr-%d", dc.CI.PR)
		} else {
			raw = currentBranch(dc)
		}
	}
	alias := naming.Slug(raw)
	if len(alias) > maxLen {
		alias = strings.TrimRight(alias[:maxLen], "-")
	}
	return alias
}

// finalMessage is --message or the default message, plus the commit
// marker for a clean deploy
func finalMessage(dc *deployContext) string {
	m := dc.Message
	if m == "" {
		m = deployMessage(dc)
	}
	if dc.Marker != "" && !strings.Contains(m, dc.Marker) {
		m += " (" + dc.Marker + ")"
	}
	return m
}

// commitMarker is "deployer:<sha12>" when the deploy is exactly a commit
// (no uncommitted changes), else ""
func commitMarker(dc *deployContext) string {
	if treeDirty(dc) {
		return ""
	}
	sha := commitSHA(dc)
	if len(sha) < 12 {
		return ""
	}
	return "deployer:" + sha[:12]
}

// alreadyLive reports whether CI is about to redeploy the commit that is
// already live in production (e.g. deployed from a laptop before the push)
func alreadyLive(ctx context.Context, p *platform, dc *deployContext) bool {
	if !dc.CI.CI || dc.Marker == "" || p.LiveMessage == nil {
		return false
	}
	if prod, _ := decideProduction(dc, dc.Entry.DeploySettings()); !prod {
		return false
	}
	msg, err := p.LiveMessage(ctx, dc)
	if err != nil {
		warn("couldn't check the live deploy (%v); deploying", err)
		return false
	}
	return strings.Contains(msg, dc.Marker)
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

// deployReport is what a finished deploy reports
type deployReport struct {
	Kind       string // "🚀 Production" or "🔍 Preview"
	Production bool
	URL        string // production URL for production deploys, else the preview URL
	DeployURL  string // URL of this deploy as the platform reports it
	Permalink  string // immutable URL of this deploy
	DeployID   string
	LogsURL    string
	SiteID     string // site / project / worker ID
	SiteName   string
}

// announceDeploy prints what is about to be deployed and, for a local
// production deploy, asks first. It returns the kind label.
func announceDeploy(dc *deployContext, production bool, reason, target, prodURL string) (string, error) {
	kind := "🔍 Preview"
	if production {
		kind = "🚀 Production"
	}
	info("%s deploy of %q to %s (%s)", kind, dc.Entry.Name, target, reason)
	if production && !dc.Yes && !dc.CI.CI && !nonInteractive {
		q := "Deploy to production?"
		if prodURL != "" {
			q = fmt.Sprintf("Deploy to production at %s?", prodURL)
		}
		ok, err := confirmDefault(q, false)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", errors.New("cancelled (use --preview for a preview deploy)")
		}
	}
	return kind, nil
}

// finishDeploy prints the result, writes CI outputs and the job summary,
// and prints JSON with --json
func finishDeploy(dc *deployContext, r deployReport) error {
	plain("")
	success("%s deploy is live: %s", r.Kind, r.URL)
	if r.Permalink != "" && r.Permalink != r.URL {
		plain("   Permalink:  %s", r.Permalink)
	}
	if r.LogsURL != "" {
		plain("   Deploy log: %s", r.LogsURL)
	}
	if err := ci.SetOutputs([][2]string{
		{"url", r.URL}, {"deploy-url", r.DeployURL}, {"permalink", r.Permalink},
		{"deploy-id", r.DeployID}, {"logs-url", r.LogsURL}, {"site-id", r.SiteID},
		{"site-name", r.SiteName}, {"production", fmt.Sprint(r.Production)},
	}); err != nil {
		warn("%v", err)
	}
	if err := ci.AddSummary(summary(dc.Entry.Name, r, dc.CI.SHA)); err != nil {
		warn("%v", err)
	}
	if dc.JSON {
		out := map[string]any{
			"configuration": dc.Entry.Name, "platform": dc.Entry.Platform, "production": r.Production,
			"url": r.URL, "deploy_url": r.DeployURL, "permalink": r.Permalink, "deploy_id": r.DeployID,
			"logs": r.LogsURL, "site_id": r.SiteID, "site_name": r.SiteName,
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}
	return nil
}

func summary(name string, r deployReport, sha string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "### %s deploy of %s\n\n| | |\n| :-- | :-- |\n| **URL** | %s |\n", r.Kind, name, r.URL)
	if r.Permalink != "" && r.Permalink != r.URL {
		fmt.Fprintf(&b, "| **Permalink** | %s |\n", r.Permalink)
	}
	if r.LogsURL != "" {
		fmt.Fprintf(&b, "| **Deploy log** | %s |\n", r.LogsURL)
	}
	if len(sha) >= 7 {
		fmt.Fprintf(&b, "| **Commit** | `%s` |\n", sha[:7])
	}
	return b.String() + "\n"
}
