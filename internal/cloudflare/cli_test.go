package cloudflare

import (
	"os/exec"
	"reflect"
	"runtime"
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

func TestWorkerRunArgs(t *testing.T) {
	o := WorkerOptions{Tool: ToolWrangler, Name: "w", Production: true, Message: "Fix nav (deployer:abc)"}
	if got, want := o.RunArgs(), o.Args(); !reflect.DeepEqual(got, want) {
		t.Errorf("wrangler RunArgs = %q, want Args %q", got, want)
	}
	o = WorkerOptions{Tool: ToolOpenNext, Production: true, Message: "Fix nav (deployer:abc)", ExtraArgs: []string{"--keep-vars"}}
	want := []string{"deploy", "--message", "'Fix nav (deployer:abc)'", "--keep-vars"}
	if runtime.GOOS == "windows" {
		want[2] = `"Fix nav (deployer:abc)"`
	}
	if got := o.RunArgs(); !reflect.DeepEqual(got, want) {
		t.Errorf("OpenNext RunArgs = %q, want %q", got, want)
	}
	if got := o.Args()[2]; got != "Fix nav (deployer:abc)" {
		t.Errorf("Args quoted the message: %q", got)
	}
}

// Each quoted argument must reach the program unchanged through sh -c,
// which is how OpenNext runs wrangler
func TestQuoteShellMetaRoundTrip(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	args := []string{
		"plain", "--keep-vars", "--var=A:b", "", "Fix nav (deployer:abc)",
		`it's "quoted"`, "$HOME `id` $(id) *.go ~", `back\slash`, "a;b|c&d>e<f", "multi\nline", "!bang #hash",
	}
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = quoteShellMeta(a, false)
	}
	script := "set -- " + strings.Join(quoted, " ") + `; for a in "$@"; do printf '%s\0' "$a"; done`
	out, err := exec.Command("sh", "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s\n%s", err, out, script)
	}
	got := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if !reflect.DeepEqual(got, args) {
		t.Errorf("through sh:\n got %q\nwant %q", got, args)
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
