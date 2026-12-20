// Package project infers facts about the project being deployed: its name,
// the repository owner, the framework and package manager, and git state.
package project

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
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
	HasPackageJSON bool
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
		info.HasPackageJSON = true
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

// InstallDevArgs is the command that adds pkg as a dev dependency
func InstallDevArgs(pm, pkg string) []string {
	switch pm {
	case "pnpm":
		return []string{"pnpm", "add", "-D", pkg}
	case "yarn":
		return []string{"yarn", "add", "-D", pkg}
	case "bun":
		return []string{"bun", "add", "-d", pkg}
	default:
		return []string{"npm", "install", "--save-dev", pkg}
	}
}

// InstallArgs is the command that adds pkgs as regular dependencies
func InstallArgs(pm string, pkgs ...string) []string {
	switch pm {
	case "pnpm", "yarn", "bun":
		return append([]string{pm, "add"}, pkgs...)
	default:
		return append([]string{"npm", "install"}, pkgs...)
	}
}

// InstallGlobalArgs is the command that installs pkg globally. npm is used
// whatever the project's package manager: it needs no extra setup (pnpm and
// yarn global installs do).
func InstallGlobalArgs(pkg string) []string {
	return []string{"npm", "install", "--global", pkg}
}

// InstallCommand is InstallDevArgs as a command line, for messages
func InstallCommand(pm, pkg string) string {
	return strings.Join(InstallDevArgs(pm, pkg), " ")
}

// Run runs argv in dir attached to the terminal (output on stderr)
func Run(dir string, argv []string) error {
	if _, err := exec.LookPath(argv[0]); err != nil {
		return fmt.Errorf("%s isn't installed or isn't on PATH", argv[0])
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s failed: %w", strings.Join(argv, " "), err)
	}
	return nil
}

// RunCapture is Run that also returns what the command printed (its
// stdout and stderr, still streamed to the terminal), so callers can
// inspect a failure
func RunCapture(dir string, argv []string) (string, error) {
	if _, err := exec.LookPath(argv[0]); err != nil {
		return "", fmt.Errorf("%s isn't installed or isn't on PATH", argv[0])
	}
	var buf bytes.Buffer
	w := io.MultiWriter(os.Stderr, &buf)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Stdin = os.Stdin
	cmd.Stdout = w
	cmd.Stderr = w
	if err := cmd.Run(); err != nil {
		return buf.String(), fmt.Errorf("%s failed: %w", strings.Join(argv, " "), err)
	}
	return buf.String(), nil
}

// ignoredBuildsRe matches pnpm's "Ignored build scripts: a@1.0.0, b@2.0.0"
var ignoredBuildsRe = regexp.MustCompile(`Ignored build scripts:\s*([^\n]+)`)

// IgnoredBuilds returns the packages whose build scripts pnpm refused to
// run, from pnpm's output (names without versions), or nil
func IgnoredBuilds(output string) []string {
	m := ignoredBuildsRe.FindStringSubmatch(output)
	if m == nil {
		return nil
	}
	var pkgs []string
	for _, f := range strings.Split(m[1], ",") {
		f = strings.Trim(strings.TrimSpace(f), ".")
		if f == "" {
			continue
		}
		// strip the version, keeping a scope's leading @
		if i := strings.LastIndex(f, "@"); i > 0 {
			f = f[:i]
		}
		if strings.ContainsAny(f, " \t") {
			continue
		}
		pkgs = append(pkgs, f)
	}
	return pkgs
}

// nextExportRe matches `output: "export"` in a Next.js config
var nextExportRe = regexp.MustCompile(`output\s*:\s*["'\x60]export["'\x60]`)

// NextStaticExport reports whether the Next.js app in dir is a static
// export (output: "export"): plain files in out/, no server
func NextStaticExport(dir string) bool {
	for _, n := range []string{"next.config.ts", "next.config.mjs", "next.config.js", "next.config.cjs", "next.config.mts"} {
		if data, err := os.ReadFile(filepath.Join(dir, n)); err == nil {
			return nextExportRe.Match(data)
		}
	}
	return false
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

// ExecCommand runs a package binary through the package manager, e.g.
// "pnpm exec opennextjs-cloudflare build" or "npx opennextjs-cloudflare build"
func ExecCommand(pm, command string) string {
	switch pm {
	case "pnpm":
		return "pnpm exec " + command
	case "yarn":
		return "yarn " + command
	case "bun":
		return "bunx " + command
	default:
		return "npx " + command
	}
}

// HasDependency reports whether package.json in dir lists pkg in any
// dependency section
func HasDependency(dir, pkg string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return false
	}
	var p map[string]json.RawMessage
	if json.Unmarshal(data, &p) != nil {
		return false
	}
	for _, sec := range []string{"dependencies", "devDependencies", "optionalDependencies"} {
		var deps map[string]string
		if json.Unmarshal(p[sec], &deps) == nil {
			if _, ok := deps[pkg]; ok {
				return true
			}
		}
	}
	return false
}
