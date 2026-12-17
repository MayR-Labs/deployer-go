package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/project"
	"github.com/MayR-Labs/deployer-go/internal/tokenstore"
	"github.com/MayR-Labs/deployer-go/internal/ulid"
	"github.com/MayR-Labs/deployer-go/internal/utils"
)

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Set up deployer in this directory: create deployer.json and its first configuration",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		if utils.FileExists(filepath.Join(cwd, config.FileName)) {
			return fmt.Errorf("%s already exists here; add another configuration with `deployer add`", config.FileName)
		}
		return runConfigure(cmd.Context(), config.New(cwd))
	},
}

var addCmd = &cobra.Command{
	Use:     "add",
	Aliases: []string{"configure"},
	Short:   "Add a deploy configuration (create or link a site, choose a token)",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		f, err := config.Find(".")
		if errors.Is(err, config.ErrNotFound) {
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			info("No %s yet; creating one in %s", config.FileName, cwd)
			f = config.New(cwd)
		} else if err != nil {
			return err
		}
		return runConfigure(cmd.Context(), f)
	},
}

func runConfigure(ctx context.Context, f *config.File) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := requireInteractive("configuring a deploy"); err != nil {
		return err
	}
	proj := project.Inspect(f.Dir)
	info("🚚 Configuring a deploy for %s (%s)", proj.ProjectName(), f.Dir)

	// Platform
	p := platforms[0]
	if len(platforms) > 1 {
		names := make([]string, len(platforms))
		for i, pl := range platforms {
			names[i] = pl.Name
			if pl.Summary != "" {
				names[i] += "  (" + pl.Summary + ")"
			}
		}
		i, err := choose("Platform", names, 0)
		if err != nil {
			return err
		}
		p = platforms[i]
	} else {
		plain("Platform: %s (the only one supported so far)", p.Name)
	}
	cc := &configureContext{File: f, Project: proj}
	if p.Setup != nil {
		if err := p.Setup(ctx, cc); err != nil {
			return err
		}
	}

	// Name and description
	def := "production"
	if len(f.Configurations) > 0 {
		def = ""
	}
	plain("")
	name, err := askRequired("Configuration name (e.g. production, staging)", def, func(s string) error {
		if f.NameTaken(s) {
			return fmt.Errorf("a configuration named %q already exists", s)
		}
		if ulid.Valid(s) {
			return errors.New("a name can't look like a ULID")
		}
		if strings.ContainsAny(s, " \t") {
			return errors.New("use a single word (e.g. staging or preview-eu)")
		}
		return nil
	})
	if err != nil {
		return err
	}
	desc, err := ask("Description (optional)", "")
	if err != nil {
		return err
	}

	// Token
	pick, err := pickToken(ctx, p, name, false)
	if err != nil {
		return err
	}

	// Platform onboarding
	c := &config.Configuration{Name: name, Description: desc, Platform: p.ID}
	cc.ConfigName, cc.Token = name, pick.Value
	if err := p.Configure(ctx, cc, c); err != nil {
		return err
	}

	id := f.Add(c)
	if err := f.Save(); err != nil {
		return err
	}
	success("Saved configuration %q to %s", name, f.Path())

	// Remember the token for this configuration on this machine
	if pick.Save {
		if err := pick.persist(id); err != nil {
			return fmt.Errorf("configuration saved, but the token wasn't: %w (run `deployer tokens add`, then `deployer tokens use %s <token>`)", err, name)
		}
	} else if pick.ID != "" {
		if err := bindToken(id, pick.ID); err != nil {
			return err
		}
	}

	if err := offerCommitSetup(f.Dir, append([]string{config.FileName}, cc.Touched...), name, p.Name); err != nil {
		warn("%v", err)
	}

	plain("")
	success("Ready. Deploy with: deployer deploy %s", name)
	plain("   In CI, set the %s secret and run: deployer deploy %s", p.TokenEnv, name)
	return nil
}

// offerCommitSetup offers to commit (or stage) the files setup created or
// changed. deployer.json holds no secrets, so it is safe to commit.
func offerCommitSetup(dir string, candidates []string, configName, platformName string) error {
	if !project.IsGitRepo(dir) {
		plain("   Commit %s with your project (it holds no secrets).", config.FileName)
		return nil
	}
	var paths []string
	seen := map[string]bool{}
	for _, c := range candidates {
		if seen[c] || !utils.FileExists(filepath.Join(dir, c)) {
			continue
		}
		seen[c] = true
		if changes, err := project.Changes(dir, c); err == nil && len(changes) > 0 {
			paths = append(paths, c)
		}
	}
	if len(paths) == 0 {
		return nil
	}
	plain("")
	info("Setup created or changed: %s", strings.Join(paths, ", "))
	choice, err := choose("Add them to git?", []string{
		"Commit them now (only these files)",
		"Stage them (git add) without committing",
		"Leave them for now",
	}, 0)
	if err != nil {
		return err
	}
	switch choice {
	case 0:
		msg, err := ask("Commit message", fmt.Sprintf("Set up deployer: %s on %s", configName, platformName))
		if err != nil {
			return err
		}
		if err := project.CommitPaths(dir, msg, paths); err != nil {
			return err
		}
		success("Committed %s", strings.Join(paths, ", "))
	case 1:
		if err := project.StagePaths(dir, paths); err != nil {
			return err
		}
		success("Staged %s", strings.Join(paths, ", "))
	}
	return nil
}

var removeCmd = &cobra.Command{
	Use:     "remove <configuration>",
	Aliases: []string{"rm"},
	Short:   "Remove a configuration from deployer.json (the site itself is left alone)",
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		f, err := config.Find(".")
		if err != nil {
			return err
		}
		e, err := f.Lookup(args[0])
		if err != nil {
			return err
		}
		ok, err := confirmDefault(fmt.Sprintf("Remove configuration %q (%s)?", e.Name, describe(e.Configuration)), false)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("cancelled")
		}
		f.Remove(e.ID)
		if err := f.Save(); err != nil {
			return err
		}
		if s, err := loadStore(); err == nil {
			if _, bound := s.Bound(e.ID); bound {
				delete(s.Bindings, e.ID)
				_ = s.Save()
			}
		}
		success("Removed %q. The site on the platform was not deleted.", e.Name)
		return nil
	},
}

var defaultCmd = &cobra.Command{
	Use:   "default <configuration>",
	Short: "Set the configuration `deployer deploy` uses when none is given",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		f, err := config.Find(".")
		if err != nil {
			return err
		}
		e, err := f.Lookup(args[0])
		if err != nil {
			return err
		}
		f.Default = e.ID
		if err := f.Save(); err != nil {
			return err
		}
		success("Default configuration is now %q", e.Name)
		return nil
	},
}

func describe(c *config.Configuration) string {
	p, err := platformByID(c.Platform)
	if err != nil {
		return c.Platform
	}
	return p.Name + ": " + p.Describe(c)
}

// boundToken returns the label of the token a configuration uses here
func boundToken(s *tokenstore.Store, configID string) string {
	if s == nil {
		return ""
	}
	if e, ok := s.Bound(configID); ok {
		return e.Label
	}
	return ""
}

func init() {
	rootCmd.AddCommand(initCmd, addCmd, removeCmd, defaultCmd)
}
