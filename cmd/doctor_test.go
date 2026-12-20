package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/MayR-Labs/deployer-go/internal/config"
)

func TestWranglerName(t *testing.T) {
	dir := t.TempDir()
	if wranglerName(dir) != "" {
		t.Fatal("no config, no name")
	}
	os.WriteFile(filepath.Join(dir, "wrangler.jsonc"), []byte(openNextWranglerConfig("web", nowForTest())), 0o644)
	if got := wranglerName(dir); got != "web" {
		t.Fatalf("wranglerName = %q", got)
	}
}

func TestDashboardURL(t *testing.T) {
	c := &config.Configuration{Platform: config.PlatformCloudflare, Cloudflare: &config.Cloudflare{AccountID: "acc", Product: config.CloudflarePages, Project: "site"}}
	if got := dashboardURL(c); got != "https://dash.cloudflare.com/acc/pages/view/site" {
		t.Fatalf("dashboardURL = %q", got)
	}
	c = &config.Configuration{Platform: config.PlatformNetlify, Netlify: &config.Netlify{Site: config.Site{Name: "blog"}}}
	if got := dashboardURL(c); got != "https://app.netlify.com/sites/blog/overview" {
		t.Fatalf("dashboardURL = %q", got)
	}
}
