// Package nodecli finds and runs a platform's Node.js CLI (netlify-cli,
// vercel, wrangler...), preferring the project's own node_modules copy so the
// same version runs locally and in CI.
package nodecli

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// CLI is an executable found by Find
type CLI struct {
	Name  string // executable name, e.g. "vercel"
	Path  string
	Local bool // from the project's node_modules
}

// NotFoundError means the executable is neither in node_modules nor on PATH
type NotFoundError struct{ Name string }

func (e *NotFoundError) Error() string {
	return e.Name + " not found in node_modules/.bin or on PATH"
}

// Find looks for node_modules/.bin/<name> in dir and its parents (up to the
// git root, so hoisted monorepo installs are found), then on PATH
func Find(dir, name string) (*CLI, error) {
	d, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	for {
		p := filepath.Join(d, "node_modules", ".bin", binName(name))
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return &CLI{Name: name, Path: p, Local: true}, nil
		}
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			break
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	if p, err := exec.LookPath(name); err == nil {
		return &CLI{Name: name, Path: p}, nil
	}
	return nil, &NotFoundError{Name: name}
}

func binName(name string) string {
	if os.PathSeparator == '\\' {
		return name + ".cmd"
	}
	return name
}

// Version returns `<cli> --version` (first line), or "" if it fails
func (c *CLI) Version(dir string) string {
	cmd := exec.Command(c.Path, "--version")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return line
}

// Help returns the combined output of `<cli> <args...> --help`
func (c *CLI) Help(dir string, args ...string) string {
	cmd := exec.Command(c.Path, append(args, "--help")...)
	cmd.Dir = dir
	out, _ := cmd.CombinedOutput()
	return string(out)
}

// Env returns the process environment with the given variables set, and
// any inherited values for them (or for the names in drop) removed
func Env(set map[string]string, drop ...string) []string {
	skip := map[string]bool{}
	for k := range set {
		skip[k] = true
	}
	for _, k := range drop {
		skip[k] = true
	}
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !skip[k] {
			out = append(out, kv)
		}
	}
	for k, v := range set {
		if v != "" {
			out = append(out, k+"="+v)
		}
	}
	return out
}

// Run runs the CLI in dir with env, sending stderr to logs and stdout to
// stdout (or logs if nil). It returns a descriptive error on failure.
func (c *CLI) Run(dir string, env []string, args []string, stdout, logs io.Writer) error {
	cmd := exec.Command(c.Path, args...)
	cmd.Dir = dir
	cmd.Env = env
	// stdout and stderr are copied by separate goroutines: share one lock
	lw := &LockedWriter{W: logs}
	cmd.Stderr = lw
	if stdout == nil {
		cmd.Stdout = lw
	} else {
		cmd.Stdout = stdout
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s failed: %w", c.Name, firstArg(args), err)
	}
	return nil
}

func firstArg(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

// LockedWriter serialises writes from several goroutines
type LockedWriter struct {
	mu sync.Mutex
	W  io.Writer
}

func (l *LockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.W.Write(p)
}
