package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/MayR-Labs/deployer-go/internal/cloudflare"
	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/crypto"
	"github.com/MayR-Labs/deployer-go/internal/project"
	"github.com/MayR-Labs/deployer-go/internal/tokenstore"
)

var doctorNoVerify bool

var doctorCmd = &cobra.Command{
	Use:   "doctor [configuration...]",
	Short: "Check everything a deploy needs: config, CLIs, tokens, platform files, CI",
	Long: `Checks deployer.json, then for each configuration (or those named): its
platform CLI is installed in the project, a token is available here and works
(skip the API call with --no-verify), the platform's own files are in place
(wrangler config, OpenNext setup, .gitignore entries), and whether a CI
pipeline deploys it. Exits non-zero when something would make a deploy fail.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		d := &doctor{}
		f, err := config.Find(".")
		if err != nil {
			d.fail("%v", err)
			return d.result()
		}
		d.ok("%s is valid (%d configuration(s))", f.Path(), len(f.Configurations))
		if f.Schema == "" {
			d.warn(`no "$schema" key (deployer config validate --fix adds it for editor completion)`)
		}

		entries := f.List()
		if len(args) > 0 {
			entries = nil
			for _, a := range args {
				e, err := f.Lookup(a)
				if err != nil {
					return err
				}
				entries = append(entries, e)
			}
		}
		if len(entries) == 0 {
			d.warn("no configurations yet: run `deployer add`")
		}
		for _, e := range entries {
			plain("")
			info("%s  (%s)", e.Name, describe(e.Configuration))
			d.checkConfiguration(ctx, f, e)
		}

		plain("")
		info("CI")
		d.checkCI(f.Dir)
		return d.result()
	},
}

// doctor collects check results
type doctor struct{ errors, warnings int }

func (d *doctor) ok(format string, a ...any) { success("  "+format, a...) }
func (d *doctor) warn(format string, a ...any) {
	d.warnings++
	warn("  "+format, a...)
}
func (d *doctor) fail(format string, a ...any) {
	d.errors++
	printError(fmt.Errorf("  "+format, a...))
}

func (d *doctor) result() error {
	plain("")
	switch {
	case d.errors > 0:
		return fmt.Errorf("%d problem(s) and %d warning(s): deploys will fail until the problems are fixed", d.errors, d.warnings)
	case d.warnings > 0:
		success("No problems, %d warning(s)", d.warnings)
	default:
		success("Everything looks ready to deploy")
	}
	return nil
}

func (d *doctor) checkConfiguration(ctx context.Context, f *config.File, e config.Entry) {
	dir := f.Dir
	p, err := platformByID(e.Platform)
	if err != nil {
		d.fail("%v", err)
		return
	}

	// Platform CLI
	clis := map[string]nodeCLI{
		config.PlatformNetlify: netlifyCLI, config.PlatformVercel: vercelCLI, config.PlatformCloudflare: wranglerCLI,
	}
	if n, ok := clis[e.Platform]; ok {
		cli, err := n.find(dir)
		switch {
		case err != nil:
			d.fail("%s isn't installed: add it with `%s`", n.Package, project.InstallCommand(project.Inspect(dir).PackageManager, n.Package))
		case !cli.Local:
			d.warn("%s is only installed globally (%s): add it to the project to pin its version", n.Package, cli.Path)
		default:
			v := cli.Version(dir)
			if v == "" {
				v = "installed"
			}
			d.ok("%s %s", n.Package, v)
		}
	}

	// Token
	tok, source, err := availableToken(p, e)
	switch {
	case err != nil:
		d.fail("token: %v", err)
	case tok == "":
		d.fail("no %s token here: run `deployer tokens use %s <token>` (or set %s); CI needs the %s secret", p.Name, e.Name, p.TokenEnv, p.TokenEnv)
	case doctorNoVerify:
		d.ok("token from %s (not verified)", source)
	default:
		if owner, err := p.Verify(ctx, tok); err != nil {
			d.fail("token from %s doesn't work: %v", source, err)
		} else {
			d.ok("token from %s works (%s)", source, owner)
		}
	}

	// Platform files
	switch e.Platform {
	case config.PlatformCloudflare:
		d.checkCloudflare(dir, e.Cloudflare)
	case config.PlatformVercel:
		d.checkIgnored(dir, ".vercel", "the Vercel CLI's project link")
	case config.PlatformNetlify:
		d.checkIgnored(dir, ".netlify", "the Netlify CLI's local state")
	}
}

func (d *doctor) checkCloudflare(dir string, cf *config.Cloudflare) {
	if cf == nil {
		return
	}
	d.checkIgnored(dir, ".wrangler", "wrangler's local state")
	if cf.Product != config.CloudflareWorkers {
		return
	}
	if !hasWranglerConfig(dir) {
		d.fail("no wrangler config (wrangler.jsonc): wrangler deploy needs one")
	} else if name := wranglerName(dir); name != "" && name != cf.Project {
		d.fail("wrangler config names the Worker %q but deployer.json deploys %q: make them match", name, cf.Project)
	} else {
		d.ok("wrangler config")
	}
	if cf.Tool != cloudflare.ToolOpenNext {
		return
	}
	if project.NextStaticExport(dir) {
		d.fail(`static export (output: "export") can't be built by OpenNext: set cloudflare.tool to "wrangler" and serve ./out as assets`)
	}
	if project.HasDependency(dir, openNextPackage) {
		d.ok("%s", openNextPackage)
	} else {
		d.fail("%s isn't a dependency: `%s`", openNextPackage, strings.Join(project.InstallArgs(project.Inspect(dir).PackageManager, openNextPackage), " "))
	}
	if hasOpenNextConfig(dir) {
		d.ok("open-next.config.ts")
	} else {
		d.warn("no open-next.config.ts (re-run `deployer add`, or see https://opennext.js.org/cloudflare/get-started)")
	}
	d.checkIgnored(dir, openNextOutput, "OpenNext's build output")
}

// checkIgnored warns when entry isn't in .gitignore
func (d *doctor) checkIgnored(dir, entry, what string) {
	data, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		if project.IsGitRepo(dir) {
			d.warn("no .gitignore: add %s (%s) to one", entry, what)
		}
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Trim(strings.TrimSpace(line), "/") == entry {
			return
		}
	}
	d.warn("%s (%s) isn't in .gitignore", entry, what)
}

func (d *doctor) checkCI(dir string) {
	root := dir
	if top, err := project.Git(dir, "rev-parse", "--show-toplevel"); err == nil && top != "" {
		root = top
	}
	var found []string
	candidates := []string{".gitlab-ci.yml", "bitbucket-pipelines.yml"}
	if m, _ := filepath.Glob(filepath.Join(root, ".github", "workflows", "*.y*ml")); m != nil {
		for _, p := range m {
			rel, _ := filepath.Rel(root, p)
			candidates = append(candidates, rel)
		}
	}
	for _, c := range candidates {
		if data, err := os.ReadFile(filepath.Join(root, c)); err == nil && strings.Contains(string(data), "deployer") {
			found = append(found, c)
		}
	}
	if len(found) == 0 {
		d.warn("no CI pipeline runs deployer: `deployer ci` writes one")
		return
	}
	d.ok("deployed from CI by %s", strings.Join(found, ", "))
}

// availableToken returns the token a deploy here would use, without asking
// for a new one: the platform's variable, DEPLOYER_TOKEN, or the saved token
// bound to the configuration (unlocking the store if needed)
func availableToken(p *platform, e config.Entry) (value, source string, err error) {
	if v := os.Getenv(p.TokenEnv); v != "" {
		return v, "$" + p.TokenEnv, nil
	}
	if v := os.Getenv(TokenEnvVar); v != "" {
		return v, "$" + TokenEnvVar, nil
	}
	s, err := loadStore()
	if errors.Is(err, tokenstore.ErrNotSetUp) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	b, ok := s.Bound(e.ID)
	if !ok {
		return "", "", nil
	}
	key, err := unlockStore(s, unlockTTL())
	if err != nil {
		return "", "", err
	}
	defer crypto.Zero(key)
	v, err := s.Reveal(key, b.ID)
	return v, fmt.Sprintf("saved token %q", b.Label), err
}

var (
	wranglerJSONNameRe = regexp.MustCompile(`"name"\s*:\s*"([^"]+)"`)
	wranglerTOMLNameRe = regexp.MustCompile(`(?m)^name\s*=\s*"([^"]+)"`)
)

// wranglerName reads the top-level Worker name from the wrangler config
func wranglerName(dir string) string {
	for _, n := range []string{"wrangler.jsonc", "wrangler.json", "wrangler.toml"} {
		data, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			continue
		}
		re := wranglerJSONNameRe
		if strings.HasSuffix(n, ".toml") {
			re = wranglerTOMLNameRe
		}
		if m := re.FindSubmatch(data); m != nil {
			return string(m[1])
		}
		return ""
	}
	return ""
}

func init() {
	doctorCmd.Flags().BoolVar(&doctorNoVerify, "no-verify", false, "don't call the platform APIs to check tokens")
	rootCmd.AddCommand(doctorCmd)
}
