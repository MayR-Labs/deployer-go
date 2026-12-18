package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/MayR-Labs/deployer-go/internal/nodecli"
	"github.com/MayR-Labs/deployer-go/internal/project"
	"github.com/MayR-Labs/deployer-go/internal/utils"
)

// lockfiles a dev-dependency install may change
var lockfiles = []string{"package.json", "pnpm-lock.yaml", "package-lock.json", "yarn.lock", "bun.lock", "bun.lockb"}

// nodeCLI describes a platform's npm-distributed CLI
type nodeCLI struct {
	Package string // npm package, e.g. "netlify-cli"
	Bin     string // executable, e.g. "netlify"
	Purpose string // "builds and deploys", for the prompt
}

// find locates the CLI for dir
func (n nodeCLI) find(dir string) (*nodecli.CLI, error) {
	return nodecli.Find(dir, n.Bin)
}

// require finds the CLI for a deploy, with an install hint when it's missing
// and a warning when only a global copy exists
func (n nodeCLI) require(dir string) (*nodecli.CLI, error) {
	cli, err := n.find(dir)
	if err != nil {
		pm := project.Inspect(dir).PackageManager
		return nil, fmt.Errorf("%w: add it with `%s`", err, project.InstallCommand(pm, n.Package))
	}
	if !cli.Local {
		warn("using the global %s at %s (add it to the project for pinned versions)", n.Package, cli.Path)
	}
	return cli, nil
}

// setup makes sure the CLI is available, offering to install it in the
// project (recommended) or globally. It's a platform's Setup step.
func (n nodeCLI) setup(_ context.Context, cc *configureContext) error {
	dir := cc.File.Dir
	cli, _ := n.find(dir)
	if cli != nil && cli.Local {
		v := cli.Version(dir)
		if v == "" {
			v = "installed"
		}
		success("%s is in this project (%s)", n.Package, v)
		return nil
	}

	pm := cc.Project.PackageManager
	type option struct {
		label string
		run   []string
		dev   bool
	}
	var opts []option
	if cc.Project.HasPackageJSON {
		opts = append(opts, option{
			label: fmt.Sprintf("Add it to this project's dev dependencies (%s). Recommended: the same version runs locally and in CI", project.InstallCommand(pm, n.Package)),
			run:   project.InstallDevArgs(pm, n.Package),
			dev:   true,
		})
	}
	if cli != nil {
		opts = append(opts, option{label: fmt.Sprintf("Keep using the global %s (%s)", n.Package, cli.Path)})
	} else {
		global := project.InstallGlobalArgs(n.Package)
		opts = append(opts, option{label: "Install it globally (" + strings.Join(global, " ") + ")", run: global})
	}
	opts = append(opts, option{label: "Skip: I'll install it myself"})

	labels := make([]string, len(opts))
	for i, o := range opts {
		labels[i] = o.label
	}
	title := fmt.Sprintf("Deployer %s with %s, which isn't installed yet.", n.Purpose, n.Package)
	if cli != nil {
		title = n.Package + " is installed globally but isn't one of this project's dependencies."
	}
	choice, err := choose(title, labels, 0)
	if err != nil {
		return err
	}
	o := opts[choice]
	if o.run == nil {
		if cli == nil {
			warn("Deploys need %s: run `%s` before `deployer deploy`", n.Package, project.InstallCommand(pm, n.Package))
		}
		return nil
	}
	info("$ %s", strings.Join(o.run, " "))
	out, err := project.RunCapture(dir, o.run)
	if err != nil && o.dev && pm == "pnpm" {
		err = approveIgnoredBuilds(dir, out, err)
	}
	if err != nil {
		warn("%v. Install it later with `%s`; setup continues.", err, strings.Join(o.run, " "))
		return nil
	}
	if o.dev {
		cc.Touched = append(cc.Touched, lockfiles...)
	}
	success("Installed %s", n.Package)
	return nil
}

// approveIgnoredBuilds handles pnpm refusing to run dependencies' build
// scripts (ERR_PNPM_IGNORED_BUILDS): the packages are installed, but their
// builds need approving. It offers to approve them and returns nil once
// they're built, or the original error.
func approveIgnoredBuilds(dir, output string, installErr error) error {
	pkgs := project.IgnoredBuilds(output)
	if len(pkgs) == 0 {
		return installErr
	}
	ok, err := confirmDefault(fmt.Sprintf("pnpm blocked the build scripts of %s. Approve them and run the builds?", strings.Join(pkgs, ", ")), true)
	if err != nil || !ok {
		return fmt.Errorf("%w (approve the builds with `pnpm approve-builds`)", installErr)
	}
	argv := append([]string{"pnpm", "approve-builds"}, pkgs...)
	info("$ %s", strings.Join(argv, " "))
	if err := project.Run(dir, argv); err != nil {
		return fmt.Errorf("%w (then approving builds: %v; run `pnpm approve-builds` yourself)", installErr, err)
	}
	return nil
}

// ensureGitignored appends entry to an existing .gitignore if it isn't
// there, and reports whether it changed the file
func ensureGitignored(dir, entry, comment string) (bool, error) {
	p := filepath.Join(dir, ".gitignore")
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		l := strings.Trim(strings.TrimSpace(line), "/")
		if l == entry {
			return false, nil
		}
	}
	s := string(data)
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	s += "\n# " + comment + "\n" + entry + "\n"
	if err := utils.WriteFileAtomic(p, []byte(s), 0o644); err != nil {
		return false, err
	}
	info("Added %s to .gitignore", entry)
	return true, nil
}
