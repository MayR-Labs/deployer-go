package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func netlifyConfig(name string) *Configuration {
	return &Configuration{Name: name, Platform: "netlify", Netlify: &Netlify{
		Site:  Site{ID: "site-" + name, Name: "mayrlabs-" + name},
		Build: NetlifyBuild{NetlifyBuild: true, PublishDir: ".next"},
	}}
}

func TestSaveFindLookup(t *testing.T) {
	dir := t.TempDir()
	f := New(dir)
	prod := f.Add(netlifyConfig("production"))
	staging := f.Add(netlifyConfig("staging"))
	if f.Default != prod {
		t.Fatalf("first configuration should be the default, got %q", f.Default)
	}
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}

	sub := filepath.Join(dir, "apps", "web")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := Find(sub)
	if err != nil {
		t.Fatal(err)
	}
	if got.Dir != dir {
		t.Fatalf("Dir = %s, want %s", got.Dir, dir)
	}
	if e, err := got.Lookup("STAGING"); err != nil || e.ID != staging {
		t.Fatalf("Lookup by name: %v %v", e.ID, err)
	}
	if e, err := got.Lookup(strings.ToLower(prod)); err != nil || e.Name != "production" {
		t.Fatalf("Lookup by id: %v %v", e.Name, err)
	}
	if _, err := got.Lookup("nope"); err == nil {
		t.Fatal("unknown name must fail")
	}
	if names := got.List(); names[0].Name != "production" || names[1].Name != "staging" {
		t.Fatalf("List order: %v, %v", names[0].Name, names[1].Name)
	}
}

func TestValidateRejectsBadFiles(t *testing.T) {
	f := New(t.TempDir())
	f.Add(netlifyConfig("prod"))
	f.Add(netlifyConfig("PROD"))
	if err := f.Validate(); err == nil || !strings.Contains(err.Error(), "both named") {
		t.Fatalf("duplicate names: %v", err)
	}

	f = New(t.TempDir())
	c := netlifyConfig("prod")
	c.Netlify.Site.ID = ""
	f.Add(c)
	if err := f.Validate(); err == nil {
		t.Fatal("missing site id must fail")
	}

	f = New(t.TempDir())
	c = netlifyConfig("prod")
	c.Netlify.Deploy.Production = "sometimes"
	f.Add(c)
	if err := f.Validate(); err == nil {
		t.Fatal("bad production mode must fail")
	}
}

func TestLoadRejectsUnknownFields(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, FileName)
	if err := os.WriteFile(p, []byte(`{"version":1,"configurations":{},"token":"oops"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("unknown fields must be rejected")
	}
}

func TestRemoveMovesDefault(t *testing.T) {
	f := New(t.TempDir())
	a := f.Add(netlifyConfig("a"))
	b := f.Add(netlifyConfig("b"))
	f.Remove(a)
	if f.Default != b {
		t.Fatalf("default should move to the only remaining configuration, got %q", f.Default)
	}
}

func TestDeployDefaults(t *testing.T) {
	var d Deploy
	if d.ProductionMode() != ProductionAuto || d.Branch() != "main" {
		t.Fatalf("defaults: %s %s", d.ProductionMode(), d.Branch())
	}
}

func TestValidateOtherPlatforms(t *testing.T) {
	f := New(t.TempDir())
	f.Add(&Configuration{Name: "web", Platform: PlatformVercel, Vercel: &Vercel{OrgID: "team_1", Project: VercelProject{ID: "prj_1", Name: "app"}}})
	f.Add(&Configuration{Name: "pages", Platform: PlatformCloudflare, Cloudflare: &Cloudflare{AccountID: "a1", Product: CloudflarePages, Project: "site", Build: CloudflareBuild{OutputDir: "out"}}})
	f.Add(&Configuration{Name: "worker", Platform: PlatformCloudflare, Cloudflare: &Cloudflare{AccountID: "a1", Product: CloudflareWorkers, Project: "w", Tool: "opennextjs-cloudflare"}})
	if err := f.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	g, err := Load(f.Path())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if e, err := g.Lookup("pages"); err != nil || e.DeploySettings().Branch() != "main" {
		t.Fatalf("Lookup(pages) = %+v, %v", e, err)
	}
	bad := []*Configuration{
		{Name: "x", Platform: PlatformVercel, Vercel: &Vercel{Project: VercelProject{ID: "prj_1"}}},
		{Name: "x", Platform: PlatformCloudflare, Cloudflare: &Cloudflare{AccountID: "a", Product: "functions", Project: "p"}},
		{Name: "x", Platform: PlatformCloudflare, Cloudflare: &Cloudflare{AccountID: "a", Product: CloudflarePages, Project: "p"}},
		{Name: "x", Platform: PlatformCloudflare, Cloudflare: &Cloudflare{AccountID: "a", Product: CloudflareWorkers, Project: "p", Tool: "npm"}},
	}
	for i, c := range bad {
		h := New(t.TempDir())
		h.Add(c)
		if err := h.Validate(); err == nil {
			t.Errorf("bad configuration %d validated", i)
		}
	}
}

func TestSchemaFileParses(t *testing.T) {
	data, err := os.ReadFile("../../schema/deployer.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		ID string `json:"$id"`
	}
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatalf("schema isn't valid JSON: %v", err)
	}
	if s.ID != SchemaURL {
		t.Fatalf("schema $id %q != SchemaURL %q", s.ID, SchemaURL)
	}
}
