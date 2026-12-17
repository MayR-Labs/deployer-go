package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/MayR-Labs/deployer-go/internal/ci"
	"github.com/MayR-Labs/deployer-go/internal/config"
)

var (
	deployProd        bool
	deployPreview     bool
	deployAlias       string
	deployMessageFlag string
	deployPrompt      bool
	deployYes         bool
	deployJSON        bool
)

var deployCmd = &cobra.Command{
	Use:   "deploy [configuration] [-- extra netlify deploy args]",
	Short: "Build and deploy a configuration",
	Long: `Builds and deploys with the project's own netlify-cli.

Which configuration: the one named, else the default, else the only one, else
you're asked (in CI, name it or set a default).

Which token: --prompt-for-token asks for one and doesn't save it; otherwise
NETLIFY_AUTH_TOKEN if set (CI), otherwise the token saved for this
configuration on this machine (unlocked with your password), otherwise you're
asked for one.

Production or preview: --prod / --preview decide. Otherwise the configuration's
deploy.production mode does: "auto" (default) deploys to production from the
production branch and a preview elsewhere (pull requests always preview, with
alias pr-<number>), "always" or "never". Local production deploys ask first
unless --yes.

Arguments after -- go to netlify deploy as they are.`,
	Example: `  deployer deploy
  deployer deploy staging --preview --alias demo
  deployer deploy production --prod -P
  deployer deploy production -- --skip-functions-cache`,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		if deployProd && deployPreview {
			return errors.New("--prod and --preview can't be used together")
		}
		var extra []string
		if dash := cmd.ArgsLenAtDash(); dash >= 0 {
			extra = args[dash:]
			args = args[:dash]
		}
		if len(args) > 1 {
			return fmt.Errorf("expected at most one configuration, got %s", strings.Join(args, ", "))
		}

		f, err := config.Find(".")
		if err != nil {
			return err
		}
		ref := ""
		if len(args) == 1 {
			ref = args[0]
		}
		e, err := selectConfiguration(f, ref)
		if err != nil {
			return err
		}
		p, err := platformByID(e.Platform)
		if err != nil {
			return err
		}
		tok, err := resolveToken(ctx, p, e.ID, e.Name, deployPrompt)
		if err != nil {
			return err
		}
		switch tok.Source {
		case "env":
			info("🔑 Using %s from the environment", p.TokenEnv)
		case "store":
			info("🔑 Using saved token %q", tok.Label)
		}

		dc := &deployContext{
			File: f, Entry: e, Token: tok.Value, CI: ci.Detect(),
			Alias: deployAlias, Message: deployMessageFlag, Yes: deployYes, JSON: deployJSON, ExtraArgs: extra,
		}
		if deployProd {
			dc.Force = "production"
		} else if deployPreview {
			dc.Force = "preview"
		}
		return p.Deploy(ctx, dc)
	},
}

// selectConfiguration picks by name/ID, then default, then the only one,
// then asks
func selectConfiguration(f *config.File, ref string) (config.Entry, error) {
	if ref != "" {
		return f.Lookup(ref)
	}
	if f.Default != "" {
		return f.Lookup(f.Default)
	}
	list := f.List()
	switch len(list) {
	case 0:
		return config.Entry{}, errors.New("no configurations yet; run `deployer add`")
	case 1:
		return list[0], nil
	}
	names := make([]string, len(list))
	for i, e := range list {
		names[i] = e.Name
	}
	if err := requireInteractive("choosing a configuration"); err != nil {
		return config.Entry{}, fmt.Errorf("%w; name one (%s) or set a default with `deployer default`", err, strings.Join(names, ", "))
	}
	options := make([]string, len(list))
	for i, e := range list {
		options[i] = fmt.Sprintf("%s  (%s)", e.Name, describe(e.Configuration))
	}
	i, err := choose("Which configuration?", options, 0)
	if err != nil {
		return config.Entry{}, err
	}
	return list[i], nil
}

func init() {
	rootCmd.AddCommand(deployCmd)
	fl := deployCmd.Flags()
	fl.BoolVar(&deployProd, "prod", false, "deploy to production")
	fl.BoolVar(&deployPreview, "preview", false, "make a preview deploy")
	fl.StringVar(&deployAlias, "alias", "", "alias for a preview deploy (default: pr-<number> or the branch name)")
	fl.StringVarP(&deployMessageFlag, "message", "m", "", "deploy message (default: PR title or last commit subject)")
	fl.BoolVarP(&deployPrompt, "prompt-for-token", "P", false, "ask for the auth token now and don't save it")
	fl.BoolVarP(&deployYes, "yes", "y", false, "don't ask before a local production deploy")
	fl.BoolVar(&deployJSON, "json", false, "print the deploy result as JSON on stdout")
}
