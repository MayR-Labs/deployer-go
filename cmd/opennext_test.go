package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenNextWranglerConfig(t *testing.T) {
	body := openNextWranglerConfig("my-app", time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC))
	var c struct {
		Name     string   `json:"name"`
		Main     string   `json:"main"`
		Date     string   `json:"compatibility_date"`
		Flags    []string `json:"compatibility_flags"`
		Assets   struct{ Directory, Binding string }
		Services []struct{ Binding, Service string }
	}
	if err := json.Unmarshal([]byte(body), &c); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, body)
	}
	if c.Name != "my-app" || c.Main != ".open-next/worker.js" || c.Date != "2026-12-20" ||
		c.Assets.Directory != ".open-next/assets" || c.Assets.Binding != "ASSETS" ||
		len(c.Flags) != 2 || c.Flags[0] != "nodejs_compat" ||
		len(c.Services) != 1 || c.Services[0].Service != "my-app" {
		t.Fatalf("unexpected config: %+v", c)
	}
}

func TestHasOpenNextConfig(t *testing.T) {
	dir := t.TempDir()
	if hasOpenNextConfig(dir) {
		t.Fatal("empty dir has no config")
	}
	if err := os.WriteFile(filepath.Join(dir, "open-next.config.ts"), []byte(openNextConfigTS), 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasOpenNextConfig(dir) {
		t.Fatal("config not found")
	}
}

func nowForTest() time.Time { return time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC) }
