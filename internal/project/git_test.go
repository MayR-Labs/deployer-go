package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
		{"config", "commit.gpgsign", "false"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestChangesAndCommitAll(t *testing.T) {
	dir := gitRepo(t)
	if !IsGitRepo(dir) || IsGitRepo(t.TempDir()) {
		t.Fatal("IsGitRepo")
	}
	if LastCommitSubject(dir) != "" {
		t.Fatal("no commits yet")
	}
	write(t, dir, "a.txt", "a")
	ch, err := Changes(dir)
	if err != nil || len(ch) != 1 || ch[0].Path != "a.txt" || ch[0].Status != "??" {
		t.Fatalf("Changes = %v, %v", ch, err)
	}
	if err := CommitAll(dir, "First commit"); err != nil {
		t.Fatal(err)
	}
	if ch, _ := Changes(dir); len(ch) != 0 {
		t.Fatalf("clean after commit: %v", ch)
	}
	if LastCommitSubject(dir) != "First commit" {
		t.Fatalf("subject = %q", LastCommitSubject(dir))
	}
}

func TestCommitPathsLeavesOtherChanges(t *testing.T) {
	dir := gitRepo(t)
	write(t, dir, "app.ts", "v1")
	if err := CommitAll(dir, "init"); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "app.ts", "v2 work in progress")
	write(t, dir, "deployer.json", "{}")
	write(t, dir, "netlify.toml", "[build]")
	if err := CommitPaths(dir, "Set up deployer", []string{"deployer.json", "netlify.toml"}); err != nil {
		t.Fatal(err)
	}
	ch, _ := Changes(dir)
	if len(ch) != 1 || ch[0].Path != "app.ts" {
		t.Fatalf("only app.ts should remain uncommitted, got %v", ch)
	}
	files, _ := Git(dir, "show", "--name-only", "--pretty=", "HEAD")
	if strings.Contains(files, "app.ts") || !strings.Contains(files, "deployer.json") {
		t.Fatalf("commit contents: %q", files)
	}
	if ch, _ := Changes(dir, "deployer.json"); len(ch) != 0 {
		t.Fatalf("Changes(path) = %v", ch)
	}
}

func TestInstallArgs(t *testing.T) {
	if got := strings.Join(InstallDevArgs("pnpm", "netlify-cli"), " "); got != "pnpm add -D netlify-cli" {
		t.Fatal(got)
	}
	if got := InstallCommand("npm", "netlify-cli"); got != "npm install --save-dev netlify-cli" {
		t.Fatal(got)
	}
	if got := strings.Join(InstallGlobalArgs("netlify-cli"), " "); got != "npm install --global netlify-cli" {
		t.Fatal(got)
	}
}
