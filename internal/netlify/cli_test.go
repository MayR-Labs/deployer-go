package netlify

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestArgs(t *testing.T) {
	o := DeployOptions{SiteID: "s1", PublishDir: ".next", Message: "hi", Alias: "pr-4", Build: true}
	got := strings.Join(o.Args(true), " ")
	want := "deploy --site s1 --json --dir .next --message hi --alias pr-4 --build"
	if got != want {
		t.Fatalf("Args = %q, want %q", got, want)
	}
	o = DeployOptions{SiteID: "s1", Production: true, Alias: "ignored", ExtraArgs: []string{"--skip-functions-cache"}}
	got = strings.Join(o.Args(true), " ")
	want = "deploy --site s1 --json --prod --no-build --skip-functions-cache"
	if got != want {
		t.Fatalf("Args = %q, want %q", got, want)
	}
	if strings.Contains(strings.Join(o.Args(false), " "), "--no-build") {
		t.Fatal("--no-build passed to a CLI that doesn't support it")
	}
}

func TestJSONSplitter(t *testing.T) {
	var logs bytes.Buffer
	s := &jsonSplitter{logs: &logs}
	_, _ = s.Write([]byte("Building...\nDone\n{\n  \"deploy_id\": \"d1\","))
	_, _ = s.Write([]byte("\n  \"site_name\": \"x\"\n}"))
	s.flush()
	if logs.String() != "Building...\nDone\n" {
		t.Fatalf("logs = %q", logs.String())
	}
	if !strings.Contains(s.json.String(), `"deploy_id": "d1"`) || !strings.HasSuffix(s.json.String(), "}") {
		t.Fatalf("json = %q", s.json.String())
	}
}

// fakeCLI writes a node_modules/.bin/netlify script that records its args
// and env and prints a deploy result like netlify-cli's --json output
func fakeCLI(t *testing.T, dir string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script CLI")
	}
	bin := filepath.Join(dir, "node_modules", ".bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(dir, "record.txt")
	script := `#!/bin/sh
if [ "$1" = "deploy" ] && [ "$2" = "--help" ]; then echo "  --no-build  Do not build"; exit 0; fi
echo "args: $*" > "` + record + `"
echo "token: $NETLIFY_AUTH_TOKEN site: $NETLIFY_SITE_ID" >> "` + record + `"
echo "Deploying..." 
echo "progress on stderr" >&2
cat <<JSON
{
  "site_id": "s1",
  "site_name": "mayrlabs-squish",
  "deploy_id": "d123",
  "deploy_url": "https://d123--mayrlabs-squish.netlify.app",
  "url": "https://mayrlabs-squish.netlify.app",
  "logs": "https://app.netlify.com/projects/mayrlabs-squish/deploys/d123"
}
JSON
`
	if err := os.WriteFile(filepath.Join(bin, "netlify"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return record
}

func TestFindCLIAndDeploy(t *testing.T) {
	root := t.TempDir()
	record := fakeCLI(t, root)
	_ = os.Mkdir(filepath.Join(root, ".git"), 0o755)
	app := filepath.Join(root, "apps", "web")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(TokenEnvVar, "inherited-should-be-replaced")

	cli, err := FindCLI(app)
	if err != nil || !cli.Local {
		t.Fatalf("FindCLI = %+v, %v (hoisted bin not found)", cli, err)
	}
	var logs bytes.Buffer
	res, err := cli.Deploy(DeployOptions{Dir: app, SiteID: "s1", Token: "tok", Production: true}, &logs)
	if err != nil {
		t.Fatalf("Deploy: %v\n%s", err, logs.String())
	}
	if res.DeployID != "d123" || res.PrimaryURL(true) != "https://mayrlabs-squish.netlify.app" ||
		res.Permalink() != "https://d123--mayrlabs-squish.netlify.app" {
		t.Fatalf("result = %+v", res)
	}
	if !strings.Contains(logs.String(), "Deploying...") || !strings.Contains(logs.String(), "progress on stderr") {
		t.Fatalf("logs = %q", logs.String())
	}
	rec, _ := os.ReadFile(record)
	if !strings.Contains(string(rec), "args: deploy --site s1 --json --prod --no-build") ||
		!strings.Contains(string(rec), "token: tok site: s1") {
		t.Fatalf("recorded = %s", rec)
	}
}

func TestTomlPublishDir(t *testing.T) {
	dir := t.TempDir()
	toml := "[build]\n  command = \"pnpm build\"\n  publish = \".next\"\n\n[functions]\n  publish = \"nope\"\n"
	_ = os.WriteFile(filepath.Join(dir, TomlName), []byte(toml), 0o644)
	if got := TomlPublishDir(dir); got != ".next" {
		t.Fatalf("TomlPublishDir = %q", got)
	}
	if !strings.Contains(Toml("nextjs", "pnpm build"), `publish = ".next"`) {
		t.Fatal("Next.js toml should publish .next")
	}
}
