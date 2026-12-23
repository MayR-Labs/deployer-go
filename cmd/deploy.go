package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/MayR-Labs/deployer-go/internal/ci"
	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/project"
	"github.com/MayR-Labs/deployer-go/internal/utils"
)

var (
	deployProd        bool
	deployPreview     bool
	deployAlias       string
	deployMessageFlag string
	deployPrompt      bool
	deployYes         bool
	deployJSON        bool
	deployNoSkip      bool
)

var deployCmd = &cobra.Command{
	Use:   "deploy [configuration] [-- extra platform CLI args]",
	Short: "Build and deploy a configuration",
	Long: `Builds and deploys with the platform's own CLI from the project's
node_modules: netlify-cli for Netlify, vercel for Vercel, wrangler for
Cloudflare.

Which configuration: the one named, else the default, else the only one, else
you're asked (in CI, name it or set a default).

Which token: --prompt-for-token asks for one and doesn't save it; otherwise
the platform's variable (NETLIFY_AUTH_TOKEN, VERCEL_TOKEN or
CLOUDFLARE_API_TOKEN) or DEPLOYER_TOKEN if set (CI), otherwise the token saved for this
configuration on this machine (unlocked with your password), otherwise you're
asked for one.

Production or preview: --prod / --preview decide. Otherwise the configuration's
deploy.production mode does: "auto" (default) deploys to production from the
production branch and a preview elsewhere (pull requests always preview, with
alias pr-<number>), "always" or "never". Local production deploys ask first
unless --yes.

Before a local deploy in a git repository, deployer offers to commit any
uncommitted changes (the CLIs deploy the working directory, so they would
be included), then asks for the deploy message, defaulting to the last commit
subject. --yes skips these questions and deploys as is.

A production deploy of a commit is recorded with a git tag,
deployer-<configuration>-<commit>, which is pushed to origin. When the commit
was already deployed, a local deploy asks whether to deploy it again, and CI
skips it unless the configuration sets deploy.skipDeployed to false.

Arguments after -- go to the platform's deploy command as they are.`,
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
			info("🔑 Using %s from the environment", tok.Label[1:])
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
		if err := prepareWorkingTree(dc); err != nil {
			return err
		}
		dc.Marker = commitMarker(dc)
		dc.Tag, dc.Commit = deployTag(dc)
		if skip, err := skipDeployed(ctx, p, dc); err != nil || skip {
			return err
		}
		if err := askDeployMessage(dc); err != nil {
			return err
		}
		return p.Deploy(ctx, dc)
	},
}

// maxListedChanges is how many uncommitted files are shown before "and N more"
const maxListedChanges = 10

// interactiveDeploy reports whether deploy may ask questions
func interactiveDeploy(dc *deployContext) bool {
	return !dc.CI.CI && !nonInteractive && !dc.Yes && utils.StdinIsTerminal()
}

// prepareWorkingTree runs before a local deploy: the platform CLI deploys the
// working directory, so offer to commit uncommitted changes first.
func prepareWorkingTree(dc *deployContext) error {
	dir := dc.File.Dir
	if dc.CI.CI || nonInteractive || !project.IsGitRepo(dir) {
		return nil
	}
	changes, err := project.Changes(dir)
	if err != nil {
		return err
	}
	if len(changes) > 0 {
		plain("")
		warn("You have %d uncommitted change(s):", len(changes))
		for i, c := range changes {
			if i == maxListedChanges {
				plain("   … and %d more", len(changes)-maxListedChanges)
				break
			}
			plain("   %s", c)
		}
		if !interactiveDeploy(dc) {
			warn("deploying them anyway (--yes)")
		} else {
			choice, err := choose("The deploy includes uncommitted changes. Commit them first?", []string{
				"Commit all changes, then deploy",
				"Deploy without committing",
				"Cancel",
			}, 0)
			if err != nil {
				return err
			}
			switch choice {
			case 0:
				msg, err := askRequired("Commit message", "", nil)
				if err != nil {
					return err
				}
				if err := project.CommitAll(dir, msg); err != nil {
					return err
				}
				success("Committed")
			case 2:
				return errors.New("cancelled")
			}
		}
	}

	return nil
}

// askDeployMessage asks for a local deploy's message, defaulting to the last
// commit's subject
func askDeployMessage(dc *deployContext) error {
	dir := dc.File.Dir
	if dc.Message == "" && interactiveDeploy(dc) && project.IsGitRepo(dir) {
		def := project.LastCommitSubject(dir)
		if def == "" {
			def = "Deployed with deployer"
		}
		msg, err := ask("Deploy message", def)
		if err != nil {
			return err
		}
		dc.Message = msg
	}
	return nil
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
	fl.StringVarP(&deployMessageFlag, "message", "m", "", "deploy message (default: asks, suggesting the last commit subject; PR title in CI)")
	fl.BoolVarP(&deployPrompt, "prompt-for-token", "P", false, "ask for the auth token now and don't save it")
	fl.BoolVarP(&deployYes, "yes", "y", false, "don't ask anything: deploy as is, with the default message")
	fl.BoolVar(&deployNoSkip, "no-skip", false, "deploy even when this commit was already deployed to production")
	fl.BoolVar(&deployJSON, "json", false, "print the deploy result as JSON on stdout")
}
