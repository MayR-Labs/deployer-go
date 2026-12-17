package cmd

import (
	"testing"

	"github.com/MayR-Labs/deployer-go/internal/ci"
	"github.com/MayR-Labs/deployer-go/internal/config"
)

func TestDecideProduction(t *testing.T) {
	auto := config.Deploy{Production: config.ProductionAuto, ProductionBranch: "main"}
	cases := []struct {
		name string
		dc   deployContext
		d    config.Deploy
		want bool
	}{
		{"push to production branch", deployContext{CI: ci.Env{Branch: "main"}}, auto, true},
		{"other branch", deployContext{CI: ci.Env{Branch: "feature/x"}}, auto, false},
		{"pull request from main", deployContext{CI: ci.Env{Branch: "main", PR: 3}}, auto, false},
		{"--prod wins", deployContext{CI: ci.Env{Branch: "x"}, Force: "production"}, auto, true},
		{"--preview wins", deployContext{CI: ci.Env{Branch: "main"}, Force: "preview"}, auto, false},
		{"always", deployContext{CI: ci.Env{Branch: "x"}}, config.Deploy{Production: config.ProductionAlways}, true},
		{"never", deployContext{CI: ci.Env{Branch: "main"}}, config.Deploy{Production: config.ProductionNever}, false},
	}
	for _, c := range cases {
		c.dc.File = config.New(t.TempDir())
		if got, reason := decideProduction(&c.dc, c.d); got != c.want {
			t.Errorf("%s: got %v (%s), want %v", c.name, got, reason, c.want)
		}
	}
}

func TestPreviewAlias(t *testing.T) {
	f := config.New(t.TempDir())
	cases := []struct {
		dc   deployContext
		want string
	}{
		{deployContext{File: f, CI: ci.Env{PR: 42, Branch: "feature/x"}}, "pr-42"},
		{deployContext{File: f, CI: ci.Env{Branch: "Feature/Dark_Mode"}}, "feature-dark-mode"},
		{deployContext{File: f, Alias: "Demo Day"}, "demo-day"},
		{deployContext{File: f, CI: ci.Env{Branch: "a-very-long-branch-name-that-goes-on-and-on-forever"}}, "a-very-long-branch-name-that-goes-on"},
	}
	for _, c := range cases {
		if got := previewAlias(&c.dc, netlifyMaxAlias); got != c.want {
			t.Errorf("previewAlias = %q, want %q", got, c.want)
		}
	}
}

func TestShellJoin(t *testing.T) {
	got := shellJoin([]string{"deploy", "--message", "Add dark mode", "--prod"})
	if got != `deploy --message "Add dark mode" --prod` {
		t.Fatalf("shellJoin = %s", got)
	}
}

func TestSelectConfiguration(t *testing.T) {
	nonInteractive = true
	defer func() { nonInteractive = false }()
	f := config.New(t.TempDir())
	if _, err := selectConfiguration(f, ""); err == nil {
		t.Fatal("no configurations must fail")
	}
	mk := func(name string) *config.Configuration {
		return &config.Configuration{Name: name, Platform: "netlify", Netlify: &config.Netlify{Site: config.Site{ID: name}}}
	}
	f.Add(mk("production"))
	f.Add(mk("staging"))
	if e, err := selectConfiguration(f, ""); err != nil || e.Name != "production" {
		t.Fatalf("default: %v %v", e.Name, err)
	}
	f.Default = ""
	if _, err := selectConfiguration(f, ""); err == nil {
		t.Fatal("several configurations and no default must fail without prompts")
	}
	if e, err := selectConfiguration(f, "staging"); err != nil || e.Name != "staging" {
		t.Fatalf("by name: %v %v", e.Name, err)
	}
}

func TestDefaultLabel(t *testing.T) {
	p := platforms[0]
	if got := defaultLabel(p, "Ada Lovelace <ada@example.com>"); got != "Netlify - Ada Lovelace" {
		t.Fatalf("defaultLabel = %q", got)
	}
	if got := defaultLabel(p, ""); got != "Netlify" {
		t.Fatalf("defaultLabel = %q", got)
	}
}
