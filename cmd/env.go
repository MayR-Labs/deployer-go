package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/MayR-Labs/deployer-go/internal/cloudflare"
	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/dotenv"
	"github.com/MayR-Labs/deployer-go/internal/netlify"
	"github.com/MayR-Labs/deployer-go/internal/project"
	"github.com/MayR-Labs/deployer-go/internal/utils"
	"github.com/MayR-Labs/deployer-go/internal/vercel"
)

// envDefaultFile is where pull writes and push reads, next to deployer.json
const envDefaultFile = ".env.local"

var (
	envEnvironment string
	envOutput      string
	envFile        string
	envForce       bool
	envYes         bool
	envPrune       bool
	envPrompt      bool
)

// envItem is a platform variable, whatever the platform
type envItem struct {
	Key      string
	Value    string
	Readable bool
	Prunable bool
	raw      any // the platform's own EnvVar, handed back on remove
}

// envBackend reads and writes one configuration's variables
type envBackend struct {
	envs []string // environments it has; the first is the default
	// pullNote explains values pull can't read
	pullNote string
	list     func(ctx context.Context, env string, values bool) ([]envItem, error)
	set      func(ctx context.Context, env string, vars []dotenv.Var) error
	remove   func(ctx context.Context, env string, items []envItem) error
}

func envBackendFor(c *config.Configuration, token string) (*envBackend, error) {
	switch c.Platform {
	case "netlify":
		if c.Netlify == nil {
			return nil, errors.New("the configuration has no netlify settings")
		}
		cl, site := netlify.NewClient(token), c.Netlify.Site.ID
		return &envBackend{
			envs:     []string{"production", "preview", "development"},
			pullNote: "secret: Netlify only returns secret values for the dev context",
			list: func(ctx context.Context, env string, _ bool) ([]envItem, error) {
				vars, err := cl.EnvVars(ctx, site, env)
				out := make([]envItem, len(vars))
				for i, v := range vars {
					out[i] = envItem{Key: v.Key, Value: v.Value, Readable: v.Readable, Prunable: v.Prunable(), raw: v}
				}
				return out, err
			},
			set: func(ctx context.Context, env string, vars []dotenv.Var) error {
				in := make([]netlify.EnvVar, len(vars))
				for i, v := range vars {
					in[i] = netlify.EnvVar{Key: v.Key, Value: v.Value}
				}
				return cl.SetEnvVars(ctx, site, env, in)
			},
			remove: func(ctx context.Context, env string, items []envItem) error {
				in := make([]netlify.EnvVar, len(items))
				for i, it := range items {
					in[i] = it.raw.(netlify.EnvVar)
				}
				return cl.DeleteEnvVars(ctx, site, in)
			},
		}, nil
	case "vercel":
		if c.Vercel == nil {
			return nil, errors.New("the configuration has no vercel settings")
		}
		cl, team, proj := vercel.NewClient(token), c.Vercel.OrgID, c.Vercel.Project.ID
		return &envBackend{
			envs:     vercel.Environments,
			pullNote: "sensitive: Vercel doesn't return sensitive values",
			list: func(ctx context.Context, env string, values bool) ([]envItem, error) {
				vars, err := cl.EnvVars(ctx, team, proj, env, values)
				out := make([]envItem, len(vars))
				for i, v := range vars {
					out[i] = envItem{Key: v.Key, Value: v.Value, Readable: v.Readable, Prunable: true, raw: v}
				}
				return out, err
			},
			set: func(ctx context.Context, env string, vars []dotenv.Var) error {
				in := make([]vercel.EnvVar, len(vars))
				for i, v := range vars {
					in[i] = vercel.EnvVar{Key: v.Key, Value: v.Value}
				}
				return cl.SetEnvVars(ctx, team, proj, env, in)
			},
			remove: func(ctx context.Context, env string, items []envItem) error {
				in := make([]vercel.EnvVar, len(items))
				for i, it := range items {
					in[i] = it.raw.(vercel.EnvVar)
				}
				return cl.DeleteEnvVars(ctx, team, proj, env, in)
			},
		}, nil
	case "cloudflare":
		cf := c.Cloudflare
		if cf == nil {
			return nil, errors.New("the configuration has no cloudflare settings")
		}
		cl := cloudflare.NewClient(token)
		wrap := func(vars []cloudflare.EnvVar, err error) ([]envItem, error) {
			out := make([]envItem, len(vars))
			for i, v := range vars {
				out[i] = envItem{Key: v.Key, Value: v.Value, Readable: v.Readable, Prunable: v.Secret || cf.Product == "pages", raw: v}
			}
			return out, err
		}
		toCF := func(vars []dotenv.Var) []cloudflare.EnvVar {
			in := make([]cloudflare.EnvVar, len(vars))
			for i, v := range vars {
				in[i] = cloudflare.EnvVar{Key: v.Key, Value: v.Value}
			}
			return in
		}
		fromItems := func(items []envItem) []cloudflare.EnvVar {
			in := make([]cloudflare.EnvVar, len(items))
			for i, it := range items {
				in[i] = it.raw.(cloudflare.EnvVar)
			}
			return in
		}
		if cf.Product == "pages" {
			return &envBackend{
				envs:     cloudflare.PagesEnvironments,
				pullNote: "secret: Cloudflare doesn't return secret values",
				list: func(ctx context.Context, env string, _ bool) ([]envItem, error) {
					return wrap(cl.PagesEnvVars(ctx, cf.AccountID, cf.Project, env))
				},
				set: func(ctx context.Context, env string, vars []dotenv.Var) error {
					return cl.SetPagesEnvVars(ctx, cf.AccountID, cf.Project, env, toCF(vars))
				},
				remove: func(ctx context.Context, env string, items []envItem) error {
					return cl.DeletePagesEnvVars(ctx, cf.AccountID, cf.Project, env, fromItems(items))
				},
			}, nil
		}
		return &envBackend{
			envs:     []string{"production"},
			pullNote: "secret: Cloudflare doesn't return secret values",
			list: func(ctx context.Context, _ string, _ bool) ([]envItem, error) {
				return wrap(cl.WorkerEnvVars(ctx, cf.AccountID, cf.Project))
			},
			set: func(ctx context.Context, _ string, vars []dotenv.Var) error {
				return cl.SetWorkerSecrets(ctx, cf.AccountID, cf.Project, toCF(vars))
			},
			remove: func(ctx context.Context, _ string, items []envItem) error {
				return cl.DeleteWorkerSecrets(ctx, cf.AccountID, cf.Project, fromItems(items))
			},
		}, nil
	}
	return nil, fmt.Errorf("env isn't supported for platform %q", c.Platform)
}

// envSetup picks the configuration, its token, backend and environment
func envSetup(ctx context.Context, args []string) (*config.File, config.Entry, *envBackend, string, error) {
	f, err := config.Find(".")
	if err != nil {
		return nil, config.Entry{}, nil, "", err
	}
	ref := ""
	if len(args) == 1 {
		ref = args[0]
	}
	e, err := selectConfiguration(f, ref)
	if err != nil {
		return nil, e, nil, "", err
	}
	p, err := platformByID(e.Platform)
	if err != nil {
		return nil, e, nil, "", err
	}
	b, err := envBackendFor(e.Configuration, "")
	if err != nil {
		return nil, e, nil, "", err
	}
	env := envEnvironment
	if env == "" {
		env = b.envs[0]
	}
	if !slices.Contains(b.envs, env) {
		what := describe(e.Configuration)
		if len(b.envs) == 1 {
			return nil, e, nil, "", fmt.Errorf("%s has one set of variables; drop --environment (or use %s)", what, b.envs[0])
		}
		return nil, e, nil, "", fmt.Errorf("%s has no %q environment; use one of: %s", what, env, strings.Join(b.envs, ", "))
	}
	tok, err := resolveToken(ctx, p, e.ID, e.Name, envPrompt)
	if err != nil {
		return nil, e, nil, "", err
	}
	if tok.Source == "env" {
		info("🔑 Using %s from the environment", tok.Label[1:])
	}
	b, err = envBackendFor(e.Configuration, tok.Value)
	return f, e, b, env, err
}

// envPathFlag resolves a file flag: relative to the working directory when
// given, else .env.local next to deployer.json
func envPathFlag(f *config.File, flag string) (string, error) {
	if flag == "" {
		return filepath.Join(f.Dir, envDefaultFile), nil
	}
	return filepath.Abs(flag)
}

// envGitIgnored reports whether git already ignores path
func envGitIgnored(dir, path string) bool {
	return exec.Command("git", "-C", dir, "check-ignore", "-q", path).Run() == nil
}

// envKeepOutOfGit makes sure a file holding secrets is gitignored
func envKeepOutOfGit(dir, path string) {
	if !project.IsGitRepo(dir) || envGitIgnored(dir, path) {
		return
	}
	rel, err := filepath.Rel(dir, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		warn("%s isn't ignored by git: keep it out of commits", path)
		return
	}
	added, err := ensureGitignored(dir, filepath.ToSlash(rel), "Local environment variables (deployer env pull)")
	if err != nil {
		warn("couldn't update .gitignore: %v", err)
	}
	if !added && !envGitIgnored(dir, path) {
		warn("%s isn't ignored by git (no .gitignore here): add it before committing", rel)
	}
}

var envCmd = &cobra.Command{
	Use:   "env",
	Short: "Pull or push a configuration's environment variables",
	Long: `Copies environment variables between the platform and a local dotenv file
(.env.local next to deployer.json by default).

Environments: Netlify and Vercel have production, preview and development;
Cloudflare Pages has production and preview; a Worker has one set of
variables. Secret values can't be read back from Cloudflare, from Netlify
(except the dev context) or for Vercel's sensitive variables: pull writes
those keys commented out.`,
}

var envPullCmd = &cobra.Command{
	Use:   "pull [configuration]",
	Short: "Write the platform's environment variables to a dotenv file",
	Args:  cobra.MaximumNArgs(1),
	Example: `  deployer env pull
  deployer env pull staging --environment preview -o .env.preview.local`,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		f, e, b, env, err := envSetup(ctx, args)
		if err != nil {
			return err
		}
		out, err := envPathFlag(f, envOutput)
		if err != nil {
			return err
		}
		if utils.FileExists(out) && !envForce {
			if err := requireInteractive("overwriting " + out); err != nil {
				return fmt.Errorf("%s already exists; pass --force to overwrite it", out)
			}
			ok, err := confirmDefault(fmt.Sprintf("%s already exists. Overwrite it?", out), false)
			if err != nil {
				return err
			}
			if !ok {
				return errors.New("cancelled")
			}
		}
		items, err := b.list(ctx, env, true)
		if err != nil {
			return fmt.Errorf("reading variables from %s: %w", describe(e.Configuration), err)
		}
		slices.SortFunc(items, func(a, b envItem) int { return strings.Compare(a.Key, b.Key) })
		vars := make([]dotenv.Var, 0, len(items))
		var missing []string
		for _, it := range items {
			if !dotenv.ValidKey(it.Key) {
				warn("skipping %q: not a valid dotenv key", it.Key)
				continue
			}
			v := dotenv.Var{Key: it.Key, Value: it.Value}
			if !it.Readable {
				v.Missing, v.Note = true, "value not readable ("+b.pullNote+")"
				missing = append(missing, it.Key)
			}
			vars = append(vars, v)
		}
		header := []string{
			fmt.Sprintf("Pulled by deployer from %s (%s), %q.", describe(e.Configuration), env, e.Name),
			"Holds secrets: don't commit or share this file.",
		}
		if err := utils.WriteFileAtomic(out, dotenv.Format(header, vars), 0o600); err != nil {
			return err
		}
		success("Wrote %d variable(s) to %s", len(vars)-len(missing), out)
		if len(missing) > 0 {
			warn("%d value(s) can't be pulled and are commented out: %s", len(missing), strings.Join(missing, ", "))
		}
		envKeepOutOfGit(f.Dir, out)
		warn("%s holds secrets: don't commit or share it", filepath.Base(out))
		return nil
	},
}

var envPushCmd = &cobra.Command{
	Use:   "push [configuration]",
	Short: "Set the platform's environment variables from a dotenv file",
	Args:  cobra.MaximumNArgs(1),
	Example: `  deployer env push
  deployer env push staging --environment preview -f .env.preview.local
  deployer env push production --prune --yes`,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		f, err := config.Find(".")
		if err != nil {
			return err
		}
		in, err := envPathFlag(f, envFile)
		if err != nil {
			return err
		}
		vars, err := dotenv.ReadFile(in)
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s doesn't exist; pass -f to read another file, or `deployer env pull` first", in)
		}
		if err != nil {
			return err
		}
		if len(vars) == 0 {
			return fmt.Errorf("%s has no variables", in)
		}
		_, e, b, env, err := envSetup(ctx, args)
		if err != nil {
			return err
		}
		current, err := b.list(ctx, env, false)
		if err != nil {
			return fmt.Errorf("reading variables from %s: %w", describe(e.Configuration), err)
		}
		have := map[string]bool{}
		for _, c := range current {
			have[c.Key] = true
		}
		inFile := map[string]bool{}
		plain("")
		info("Setting %d variable(s) on %s (%s) from %s:", len(vars), describe(e.Configuration), env, in)
		for _, v := range vars {
			inFile[v.Key] = true
			mark := "+ %s (new)"
			if have[v.Key] {
				mark = "~ %s (update)"
			}
			plain("   "+mark, v.Key)
		}
		var stale []envItem
		if envPrune {
			for _, c := range current {
				if !inFile[c.Key] && c.Prunable {
					stale = append(stale, c)
				}
			}
		}
		if err := envConfirm(fmt.Sprintf("Set these %d variable(s)?", len(vars))); err != nil {
			return err
		}
		if len(stale) > 0 {
			warn("--prune deletes %d variable(s) that aren't in %s:", len(stale), filepath.Base(in))
			for _, s := range stale {
				plain("   - %s", s.Key)
			}
			if err := envConfirm(fmt.Sprintf("Delete these %d variable(s) from %s?", len(stale), env)); err != nil {
				return err
			}
		} else if envPrune {
			info("Nothing to prune.")
		}

		setErr := b.set(ctx, env, vars)
		if setErr != nil {
			warn("some variables weren't set")
		} else {
			success("Set %d variable(s) on %s (%s)", len(vars), describe(e.Configuration), env)
		}
		var pruneErr error
		if len(stale) > 0 {
			if pruneErr = b.remove(ctx, env, stale); pruneErr == nil {
				success("Deleted %d variable(s)", len(stale))
			}
		}
		if err := errors.Join(setErr, pruneErr); err != nil {
			return err
		}
		info("Variables apply to the next deploy: run `deployer deploy` to use them.")
		return nil
	},
}

// envConfirm asks a yes/no question that defaults to no; --yes skips it and
// non-interactive runs need --yes
func envConfirm(question string) error {
	if envYes {
		return nil
	}
	if err := requireInteractive("confirming"); err != nil {
		return fmt.Errorf("%w; pass --yes to proceed", err)
	}
	ok, err := confirmDefault(question, false)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("cancelled")
	}
	return nil
}

func init() {
	rootCmd.AddCommand(envCmd)
	envCmd.AddCommand(envPullCmd, envPushCmd)
	for _, c := range []*cobra.Command{envPullCmd, envPushCmd} {
		c.Flags().StringVarP(&envEnvironment, "environment", "e", "", "production, preview or development, where the platform has them (default production)")
		c.Flags().BoolVarP(&envPrompt, "prompt-for-token", "P", false, "ask for the auth token now and don't save it")
	}
	envPullCmd.Flags().StringVarP(&envOutput, "output", "o", "", "file to write (default .env.local next to deployer.json)")
	envPullCmd.Flags().BoolVar(&envForce, "force", false, "overwrite the file without asking")
	envPushCmd.Flags().StringVarP(&envFile, "file", "f", "", "dotenv file to read (default .env.local next to deployer.json)")
	envPushCmd.Flags().BoolVarP(&envYes, "yes", "y", false, "don't ask for confirmation")
	envPushCmd.Flags().BoolVar(&envPrune, "prune", false, "also delete variables that aren't in the file")
}
