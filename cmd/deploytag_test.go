package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/project"
)

func TestTagTarget(t *testing.T) {
	const id = "01JF0000000000000000000000"
	for _, c := range [][3]string{
		{"", "production", "production"},
		{"", "Production", "production"},
		{"apps/web/", "production", "apps.web.production"},
		{"apps/my_App/", "preview-eu", "apps.my_App.preview-eu"},
		// Anything that would have to be changed uses the ID instead
		{"", "a.b", strings.ToLower(id)},
		{"", "prod:eu", strings.ToLower(id)},
		{"my app/", "production", strings.ToLower(id)},
		{strings.Repeat("deep/", 40), "production", strings.ToLower(id)},
	} {
		if got := tagTarget(c[0], c[1], id); got != c[2] {
			t.Errorf("tagTarget(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

// fixture is a project with a git remote, a fake Netlify API and a fake
// netlify-cli that writes down how it was called
type fixture struct {
	t         *testing.T
	dir, log  string
	live      string // message of the live deploy
	remote    string
	outputs   string
	file      *config.File
	deploySet *config.Deploy
}

func newFixture(t *testing.T, folder string) *fixture {
	if runtime.GOOS == "windows" {
		t.Skip("the fake CLI is a shell script")
	}
	for _, v := range []string{"CI", "GITHUB_ACTIONS", "GITLAB_CI", "BITBUCKET_BUILD_NUMBER", "GITHUB_HEAD_REF", "GITHUB_EVENT_NAME", "GITHUB_REF_TYPE", "GITHUB_STEP_SUMMARY"} {
		t.Setenv(v, "")
	}
	top := t.TempDir()
	x := &fixture{t: t, dir: filepath.Join(top, "repo", folder), log: filepath.Join(top, "log"), remote: filepath.Join(top, "remote.git"), outputs: filepath.Join(top, "outputs")}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "s1", "name": "site", "ssl_url": "https://site.netlify.app",
			"published_deploy": map[string]any{"id": "d0", "title": x.live}})
	}))
	t.Cleanup(srv.Close)
	t.Setenv("DEPLOYER_NETLIFY_API_URL", srv.URL)
	t.Setenv("DEPLOYER_HOME", filepath.Join(top, "home"))
	t.Setenv("NETLIFY_AUTH_TOKEN", "test")
	t.Setenv("GITHUB_OUTPUT", x.outputs)

	bin := filepath.Join(x.dir, "node_modules", ".bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	x.write(filepath.Join(bin, "netlify"), "#!/bin/sh\necho \"$*\" >> '"+x.log+"'\n"+
		`echo '{"site_id":"s1","site_name":"site","deploy_id":"d1","url":"https://site.netlify.app"}'`+"\n")
	x.write(filepath.Join(x.dir, ".gitignore"), "node_modules\n")
	x.file = config.New(x.dir)
	n := &config.Netlify{Site: config.Site{ID: "s1", Name: "site"}, Build: config.NetlifyBuild{NetlifyBuild: true}}
	x.deploySet = &n.Deploy
	x.file.Add(&config.Configuration{Name: "production", Platform: config.PlatformNetlify, Netlify: n})
	if err := x.file.Save(); err != nil {
		t.Fatal(err)
	}
	x.git("init", "-q", "-b", "main", filepath.Join(top, "repo"))
	x.git("init", "-q", "--bare", x.remote)
	x.git("config", "user.email", "test@example.com")
	x.git("config", "user.name", "Test")
	x.git("config", "commit.gpgsign", "false")
	x.git("remote", "add", "origin", x.remote)
	x.commit("one")
	t.Chdir(x.dir)
	return x
}

func (x *fixture) write(path, text string) {
	x.t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		x.t.Fatal(err)
	}
}

func (x *fixture) git(args ...string) string {
	x.t.Helper()
	out, err := project.Git(x.dir, args...)
	if err != nil {
		x.t.Fatalf("git %v: %v", args, err)
	}
	return out
}

func (x *fixture) commit(message string) {
	x.git("add", "-A")
	x.git("commit", "-q", "--allow-empty", "-m", message)
}

// inCI makes the next deploys run as GitHub Actions does, on a ref
func (x *fixture) inCI(kind, ref string) {
	x.t.Setenv("GITHUB_ACTIONS", "true")
	x.t.Setenv("GITHUB_REF_TYPE", kind)
	x.t.Setenv("GITHUB_REF_NAME", ref)
	x.t.Setenv("GITHUB_SHA", x.git("rev-parse", "HEAD"))
}

// deploy runs `deployer deploy` and reports whether it reached the platform
func (x *fixture) deploy() bool {
	x.t.Helper()
	before, _ := os.ReadFile(x.log)
	if err := deployCmd.RunE(deployCmd, nil); err != nil {
		x.t.Fatal(err)
	}
	after, _ := os.ReadFile(x.log)
	return len(after) > len(before)
}

func (x *fixture) remoteTags() string {
	var names []string
	for _, line := range strings.Split(x.git("ls-remote", "--tags", "origin"), "\n") {
		if _, ref, ok := strings.Cut(line, "refs/tags/"); ok {
			names = append(names, ref)
		}
	}
	return strings.Join(names, " ")
}

func (x *fixture) short() string { return x.git("rev-parse", "HEAD")[:12] }

func TestLocalDeployTagsAndCISkips(t *testing.T) {
	x := newFixture(t, "")
	deployYes = true
	defer func() { deployYes = false }()

	if !x.deploy() {
		t.Fatal("the first deploy should run")
	}
	want := "deployer-production-" + x.short()
	if got := x.remoteTags(); got != want {
		t.Fatalf("tags on the remote: %q, want %q", got, want)
	}
	if !x.deploy() {
		t.Fatal("--yes deploys again without asking")
	}

	// CI has a checkout without tags, and something else is live by now
	x.git("tag", "-d", want)
	x.live = "Two (deployer:ffffffffffff)"
	x.inCI("branch", "main")
	if x.deploy() {
		t.Fatal("CI should skip a tagged commit")
	}
	if out, _ := os.ReadFile(x.outputs); !strings.Contains(string(out), "skipped=true") {
		t.Fatalf("outputs: %q", out)
	}

	deployNoSkip = true
	if ran := x.deploy(); !ran {
		t.Error("--no-skip should deploy")
	}
	deployNoSkip = false

	x.commit("two")
	x.inCI("branch", "main")
	if !x.deploy() {
		t.Fatal("a new commit should deploy")
	}
	if !strings.Contains(x.remoteTags(), x.short()) {
		t.Fatal("a CI deploy should be tagged too")
	}

	no := false
	x.deploySet.SkipDeployed = &no
	if err := x.file.Save(); err != nil {
		t.Fatal(err)
	}
	x.commit("three: skipDeployed false")
	x.inCI("branch", "main")
	if !x.deploy() || !x.deploy() {
		t.Fatal("skipDeployed: false should deploy every time")
	}
}

func TestCISkipsWhatIsLiveWithoutATag(t *testing.T) {
	x := newFixture(t, "")
	x.inCI("branch", "main")
	x.live = "One (deployer:" + x.short() + ")"
	if x.deploy() {
		t.Fatal("this commit is live: CI should skip it")
	}
}

func TestDeploysThatGetNoTag(t *testing.T) {
	x := newFixture(t, "")
	deployYes = true
	defer func() { deployYes, deployPreview = false, false }()

	x.write(filepath.Join(x.dir, "draft.txt"), "x")
	if !x.deploy() || x.remoteTags() != "" {
		t.Fatalf("uncommitted changes: tags %q", x.remoteTags())
	}
	x.commit("two")
	deployPreview = true
	if !x.deploy() || x.remoteTags() != "" {
		t.Fatalf("preview: tags %q", x.remoteTags())
	}
	deployPreview = false
	if !x.deploy() || x.remoteTags() == "" {
		t.Fatal("a preview shouldn't stop the production deploy or its tag")
	}
}

func TestTagRunsAndFolders(t *testing.T) {
	x := newFixture(t, "apps/web")
	x.inCI("branch", "main")
	if !x.deploy() {
		t.Fatal("should deploy")
	}
	tag := "deployer-apps.web.production-" + x.short()
	if got := x.remoteTags(); got != tag {
		t.Fatalf("tags = %q, want %q", got, tag)
	}
	// A workflow that runs on every push also runs for the tag itself
	x.commit("two")
	x.inCI("tag", tag)
	if x.deploy() {
		t.Fatal("deployer's own tag shouldn't start a deploy")
	}
}

func TestDeployWorksWhenTheTagCannotBePushed(t *testing.T) {
	x := newFixture(t, "")
	x.git("remote", "set-url", "origin", x.remote+"-gone")
	x.inCI("branch", "main")
	if !x.deploy() {
		t.Fatal("should deploy")
	}
	if !project.HasTag(x.dir, "deployer-production-"+x.short()) {
		t.Fatal("the tag should exist here")
	}
}
