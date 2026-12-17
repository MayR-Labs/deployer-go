package project

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// IsGitRepo reports whether dir is inside a git work tree
func IsGitRepo(dir string) bool {
	out, err := Git(dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && out == "true"
}

// Change is one line of `git status --porcelain`
type Change struct {
	Status string // two-letter porcelain code, e.g. " M", "??"
	Path   string
}

func (c Change) String() string { return c.Status + " " + c.Path }

// Changes lists uncommitted changes (including untracked files) under dir,
// optionally limited to paths
func Changes(dir string, paths ...string) ([]Change, error) {
	args := []string{"status", "--porcelain", "--untracked-files=all"}
	if len(paths) > 0 {
		args = append(append(args, "--"), paths...)
	}
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git status: %w", err)
	}
	var changes []Change
	for _, line := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if len(line) < 4 {
			continue
		}
		changes = append(changes, Change{Status: line[:2], Path: strings.TrimSpace(line[3:])})
	}
	return changes, nil
}

// LastCommitSubject returns the subject of HEAD, or "" without commits
func LastCommitSubject(dir string) string {
	s, err := Git(dir, "log", "-1", "--pretty=%s")
	if err != nil {
		return ""
	}
	return s
}

// runGit runs git attached to the terminal so hooks, signing prompts and
// their output behave as they would by hand. Output goes to stderr.
func runGit(dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git %s: %w", args[0], err)
	}
	return nil
}

// CommitAll stages every change (including untracked files) and commits
func CommitAll(dir, message string) error {
	if err := runGit(dir, "add", "-A"); err != nil {
		return err
	}
	return runGit(dir, "commit", "-m", message)
}

// StagePaths runs `git add` on paths
func StagePaths(dir string, paths []string) error {
	return runGit(dir, append([]string{"add", "--"}, paths...)...)
}

// CommitPaths stages and commits only paths, leaving anything else that is
// staged or modified out of the commit
func CommitPaths(dir, message string, paths []string) error {
	if err := StagePaths(dir, paths); err != nil {
		return err
	}
	return runGit(dir, append([]string{"commit", "-m", message, "--"}, paths...)...)
}
