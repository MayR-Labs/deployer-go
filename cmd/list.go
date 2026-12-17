package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/tokenstore"
)

var listCmd = &cobra.Command{
	Use:     "list",
	Aliases: []string{"ls"},
	Short:   "List this project's deploy configurations",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		f, err := config.Find(".")
		if err != nil {
			return err
		}
		list := f.List()
		if len(list) == 0 {
			plain("No configurations yet; run `deployer add`.")
			return nil
		}
		s, err := loadStore()
		if err != nil && !errors.Is(err, tokenstore.ErrNotSetUp) {
			return err
		}
		w := tabwriter.NewWriter(os.Stderr, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "  NAME\tTARGET\tPRODUCTION\tTOKEN (THIS MACHINE)\tID")
		for _, e := range list {
			mark := " "
			if e.ID == f.Default {
				mark = "★"
			}
			prod := "-"
			if e.Netlify != nil {
				prod = e.Netlify.Deploy.ProductionMode()
				if prod == config.ProductionAuto {
					prod = "from " + e.Netlify.Deploy.Branch()
				}
			}
			tok := boundToken(s, e.ID)
			if tok == "" {
				tok = "none (asks, or $NETLIFY_AUTH_TOKEN)"
			}
			fmt.Fprintf(w, "%s %s\t%s\t%s\t%s\t%s\n", mark, e.Name, describe(e.Configuration), prod, tok, e.ID)
		}
		w.Flush()
		plain("\n★ default · %s", f.Path())
		return nil
	},
}

var whoamiPrompt bool

var whoamiCmd = &cobra.Command{
	Use:   "whoami [configuration]",
	Short: "Show who owns the token a configuration deploys with",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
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
		tok, err := resolveToken(ctx, p, e.ID, e.Name, whoamiPrompt)
		if err != nil {
			return err
		}
		owner, err := p.Verify(ctx, tok.Value)
		if err != nil {
			return err
		}
		source := tok.Source
		if tok.Label != "" {
			source = fmt.Sprintf("saved token %q", tok.Label)
		} else if tok.Source == "env" {
			source = "$" + p.TokenEnv
		}
		success("%q deploys to %s as %s (%s)", e.Name, describe(e.Configuration), owner, source)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(listCmd, whoamiCmd)
	whoamiCmd.Flags().BoolVarP(&whoamiPrompt, "prompt-for-token", "P", false, "check a token you type now instead")
}
