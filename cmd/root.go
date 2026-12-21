// Package cmd defines deployer's CLI commands (Cobra). Commands stay thin:
// the logic lives in internal/.
package cmd

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/MayR-Labs/deployer-go/internal/ci"
)

var (
	// Version is set at build time with -ldflags "-X .../cmd.Version=vX.Y.Z";
	// see useModuleVersion for `go install` builds.
	Version = "dev"

	// Global flags
	nonInteractive bool
	noCache        bool
)

var rootCmd = &cobra.Command{
	Use:   "deployer",
	Short: "Deployer - deploy projects to Netlify, Vercel and Cloudflare",
	Long: `Deployer sets up and runs deploys from your terminal and from CI.

  deployer init        set up the first deploy configuration (deployer.json)
  deployer deploy      build and deploy with the platform's own CLI

deployer.json lists a project's deploy configurations and is safe to commit.
Auth tokens never go in the project: they live encrypted in your user data
directory, unlocked by one password that is cached for 15 minutes in the
terminal you typed it in. In CI, set NETLIFY_AUTH_TOKEN instead.`,
	Version:       Version,
	SilenceUsage:  true,
	SilenceErrors: true, // Execute prints the error itself
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		if ci.Detect().CI {
			nonInteractive = true
		}
	},
}

// exitError carries a child process's exit code through Cobra
type exitError struct{ code int }

func (e *exitError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

// Execute runs the root command
func Execute() {
	useModuleVersion()
	rootCmd.Version = Version
	if err := rootCmd.Execute(); err != nil {
		var ee *exitError
		if errors.As(err, &ee) {
			os.Exit(ee.code)
		}
		printError(err)
		os.Exit(1)
	}
}

func init() {
	rootCmd.PersistentFlags().BoolVar(&nonInteractive, "non-interactive", false, "never prompt (on automatically when CI=true)")
	rootCmd.PersistentFlags().BoolVar(&noCache, "no-cache", false, "don't use or update the cached unlock; always ask for the password")
	rootCmd.SetVersionTemplate("deployer {{.Version}}\n")
}
