// Package project infers facts about the project being deployed: its name,
// the repository owner, the framework and package manager, and git state.
package project

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// Info is what deployer could work out about a project directory
type Info struct {
	Dir            string
	PackageName    string // name from package.json, scope removed
	PackageScope   string // e.g. "mayrlabs" from "@mayrlabs/site"
	FolderName     string
	RepoOwner      string // from the git remote
	RepoName       string
	Framework      string // "nextjs" or ""
	PackageManager string // npm | pnpm | yarn | bun
}

// ProjectName is the best guess at the project's name
func (i Info) ProjectName() string {
	if i.PackageName != "" {
		return i.PackageName
	}
	if i.RepoName != "" {
		return i.RepoName
	}
	return i.FolderName
}

// Owner is the best guess at the owner prefix
func (i Info) Owner() string {
	if i.RepoOwner != "" {
		return i.RepoOwner
	}
	return i.PackageScope
}

type packageJSON struct {
	Name            string            `json:"name"`
	PackageManager  string            `json:"packageManager"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
}

// Inspect gathers Info for dir
func Inspect(dir string) Info {
	info := Info{Dir: dir, FolderName: filepath.Base(dir), PackageManager: "npm"}
	if data, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
		var pkg packageJSON
		if json.Unmarshal(data, &pkg) == nil {
			info.PackageScope, info.PackageName = splitScope(pkg.Name)
			if _, ok := pkg.Dependencies["next"]; ok {
				info.Framework = "nextjs"
			} else if _, ok := pkg.DevDependencies["next"]; ok {
				info.Framework = "nextjs"
			}
			if pm, _, _ := strings.Cut(pkg.PackageManager, "@"); pm != "" {
				info.PackageManager = pm
			} else {
				info.PackageManager = lockfilePM(dir)
			}
		}
	}
	if remote, err := Git(dir, "remote", "get-url", "origin"); err == nil {
		info.RepoOwner, info.RepoName = ParseRemote(remote)
	}
	return info
}

func splitScope(name string) (scope, base string) {
	if strings.HasPrefix(name, "@") {
		if s, b, ok := strings.Cut(name[1:], "/"); ok {
			return s, b
		}
	}
	return "", name
}

func lockfilePM(dir string) string {
	for _, c := range []struct{ file, pm string }{
		{"pnpm-lock.yaml", "pnpm"}, {"yarn.lock", "yarn"}, {"bun.lockb", "bun"}, {"bun.lock", "bun"},
	} {
		if _, err := os.Stat(filepath.Join(dir, c.file)); err == nil {
			return c.pm
		}
	}
	return "npm"
}

var remoteRe = regexp.MustCompile(`[:/]([^/:]+)/([^/]+?)(\.git)?/?$`)

// ParseRemote extracts owner and repo from an https or ssh git remote URL
func ParseRemote(url string) (owner, repo string) {
	m := remoteRe.FindStringSubmatch(strings.TrimSpace(url))
	if m == nil {
		return "", ""
	}
	return m[1], m[2]
}

// Git runs a git command in dir and returns its trimmed stdout
func Git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return strings.TrimSpace(out.String()), nil
}

// DefaultBranch guesses the repository's default branch (origin/HEAD), else main
func DefaultBranch(dir string) string {
	if ref, err := Git(dir, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		if _, b, ok := strings.Cut(ref, "/"); ok && b != "" {
			return b
		}
	}
	return "main"
}

// InstallCommand is how to add a dev dependency with this package manager
func InstallCommand(pm, pkg string) string {
	switch pm {
	case "pnpm":
		return "pnpm add -D " + pkg
	case "yarn":
		return "yarn add -D " + pkg
	case "bun":
		return "bun add -d " + pkg
	default:
		return "npm install --save-dev " + pkg
	}
}

// RunCommand is how to run a package.json script with this package manager
func RunCommand(pm, script string) string {
	switch pm {
	case "npm":
		return "npm run " + script
	default:
		return pm + " " + script
	}
}
