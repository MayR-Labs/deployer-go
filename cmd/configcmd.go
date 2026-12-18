package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/MayR-Labs/deployer-go/internal/config"
)

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Check deployer.json",
}

var configValidateFix bool

var configValidateCmd = &cobra.Command{
	Use:   "validate [path]",
	Short: "Check that deployer.json is valid and its platform CLIs are installed",
	Long: `Checks deployer.json (found here or in a parent directory, or at path)
against the current format: known keys only, valid IDs and names, and the
settings each platform needs. Also warns when a configuration's platform CLI
isn't installed. Exits non-zero when the file is invalid.

With --fix, adds the "$schema" key so editors offer completion.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var f *config.File
		var err error
		if len(args) == 1 {
			p := args[0]
			if st, serr := os.Stat(p); serr == nil && st.IsDir() {
				p = filepath.Join(p, config.FileName)
			}
			f, err = config.Load(p)
		} else {
			f, err = config.Find(".")
		}
		if err != nil {
			return err
		}
		success("%s is valid (%d configuration(s))", f.Path(), len(f.Configurations))

		clis := map[string]nodeCLI{
			config.PlatformNetlify:    netlifyCLI,
			config.PlatformVercel:     vercelCLI,
			config.PlatformCloudflare: wranglerCLI,
		}
		for _, e := range f.List() {
			n, ok := clis[e.Platform]
			if !ok {
				continue
			}
			if _, err := n.find(f.Dir); err != nil {
				warn("%s: %s isn't installed (%v)", e.Name, n.Package, err)
			}
		}

		if f.Schema == "" {
			if !configValidateFix {
				info(`No "$schema" key: run with --fix to add it for editor completion`)
				return nil
			}
			if err := f.Save(); err != nil {
				return err
			}
			success(`Added "$schema" to %s`, f.Path())
		}
		return nil
	},
}

var configSchemaCmd = &cobra.Command{
	Use:   "schema",
	Short: "Print the URL of deployer.json's JSON Schema",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		_, err := fmt.Println(config.SchemaURL)
		return err
	},
}

func init() {
	configValidateCmd.Flags().BoolVar(&configValidateFix, "fix", false, `add the "$schema" key if it's missing`)
	configCmd.AddCommand(configValidateCmd, configSchemaCmd)
	rootCmd.AddCommand(configCmd)
}
