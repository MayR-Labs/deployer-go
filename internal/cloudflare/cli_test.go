package cloudflare

import (
	"reflect"
	"strings"
	"testing"
)

func TestPagesArgs(t *testing.T) {
	o := PagesOptions{Project: "site", OutputDir: "out", Branch: "pr-42", CommitHash: "abc", CommitMessage: "Fix nav", CommitDirty: true}
	want := []string{"pages", "deploy", "out", "--project-name", "site", "--branch", "pr-42", "--commit-hash", "abc", "--commit-message", "Fix nav", "--commit-dirty=true"}
	if got := o.Args(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Args = %v", got)
	}
}

func TestWorkerArgs(t *testing.T) {
	cases := []struct {
		o    WorkerOptions
		want string
	}{
		{WorkerOptions{Tool: ToolWrangler, Name: "w", Production: true, Message: "m"}, "deploy --name w --message m"},
		{WorkerOptions{Tool: ToolWrangler, Name: "w", PreviewAlias: "pr-1"}, "versions upload --name w --preview-alias pr-1"},
		{WorkerOptions{Tool: ToolOpenNext, Name: "w", Production: true}, "deploy"},
		{WorkerOptions{Tool: ToolOpenNext, Name: "w", PreviewAlias: "pr-1", Message: "m"}, "upload --preview-alias pr-1 --message m"},
	}
	for _, c := range cases {
		if got := strings.Join(c.o.Args(), " "); got != c.want {
			t.Errorf("Args(%+v) = %q, want %q", c.o, got, c.want)
		}
	}
}

func TestParseOutput(t *testing.T) {
	pages := `{"type":"wrangler-session","version":1}
{"type":"pages-deploy","pages_project":"site","deployment_id":"d1","url":"https://abc.site.pages.dev"}
{"type":"pages-deploy-detailed","pages_project":"site","deployment_id":"d1","url":"https://abc.site.pages.dev","alias":"https://pr-42.site.pages.dev","environment":"preview","production_branch":"main"}
`
	r, err := ParseOutput(strings.NewReader(pages))
	if err != nil || r.DeploymentID != "d1" || r.Alias != "https://pr-42.site.pages.dev" || r.Environment != "preview" {
		t.Fatalf("pages = %+v, %v", r, err)
	}
	worker := `{"type":"deploy","worker_name":"w","version_id":"v1","targets":["https://w.mlabs.workers.dev"]}`
	if r, err := ParseOutput(strings.NewReader(worker)); err != nil || r.Targets[0] != "https://w.mlabs.workers.dev" || r.DeploymentID != "v1" {
		t.Fatalf("worker = %+v, %v", r, err)
	}
	upload := `{"type":"version-upload","worker_name":"w","version_id":"v2","preview_url":"https://v2-w.mlabs.workers.dev","preview_alias_url":"https://pr-1-w.mlabs.workers.dev"}`
	if r, err := ParseOutput(strings.NewReader(upload)); err != nil || r.PreviewAliasURL == "" || r.PreviewURL == "" {
		t.Fatalf("upload = %+v, %v", r, err)
	}
	if _, err := ParseOutput(strings.NewReader(`{"type":"command-failed","code":10000,"message":"Authentication error"}`)); err == nil || !strings.Contains(err.Error(), "Authentication error") {
		t.Fatalf("command-failed = %v", err)
	}
}
