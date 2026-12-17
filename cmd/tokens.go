package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/crypto"
	"github.com/MayR-Labs/deployer-go/internal/tokenstore"
)

var tokensCmd = &cobra.Command{
	Use:     "tokens",
	Aliases: []string{"token"},
	Short:   "Manage saved auth tokens (encrypted in your user data directory)",
}

var tokensListCmd = &cobra.Command{
	Use:     "list",
	Aliases: []string{"ls"},
	Short:   "List saved tokens (no password needed: values stay encrypted)",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		s, err := loadStore()
		if errors.Is(err, tokenstore.ErrNotSetUp) {
			plain("No tokens saved yet. `deployer add` or `deployer tokens add` saves one.")
			return nil
		}
		if err != nil {
			return err
		}
		list := s.List("")
		if len(list) == 0 {
			plain("No tokens saved.")
			return nil
		}
		w := tabwriter.NewWriter(os.Stderr, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "LABEL\tPLATFORM\tOWNER\tUSED BY\tUPDATED\tID")
		for _, e := range list {
			fmt.Fprintf(w, "%s\t%s\t%s\t%d config(s)\t%s\t%s\n", e.Label, e.Platform, e.Owner, s.UsedBy(e.ID), ago(e.UpdatedAt), e.ID)
		}
		w.Flush()
		plain("\n%s", s.Path())
		return nil
	},
}

var tokensAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Verify and save a new token",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmdContext(cmd)
		if err := requireInteractive("adding a token"); err != nil {
			return err
		}
		p, err := choosePlatform()
		if err != nil {
			return err
		}
		plain("Create a personal access token at %s", p.TokenHelp)
		v, owner, err := askVerifiedToken(ctx, p)
		if err != nil {
			return err
		}
		pick := &tokenPick{Value: v, Owner: owner, Save: true, p: p}
		s, key, err := openOrCreateStore()
		if err != nil {
			return err
		}
		defer crypto.Zero(key)
		label, err := askRequired("🏷️  Label for this token", uniqueLabel(s, defaultLabel(p, owner)), func(l string) error {
			if _, err := s.Lookup(l); err == nil {
				return fmt.Errorf("a token labelled %q already exists", l)
			}
			return nil
		})
		if err != nil {
			return err
		}
		if _, err := s.Add(key, label, p.ID, pick.Owner, pick.Value); err != nil {
			return err
		}
		if err := s.Save(); err != nil {
			return err
		}
		success("Saved token %q. Use it for a configuration with `deployer tokens use <configuration> %q`", label, label)
		return nil
	},
}

var tokensRotateCmd = &cobra.Command{
	Use:   "rotate <token>",
	Short: "Replace a saved token's value (every configuration using it follows)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmdContext(cmd)
		if err := requireInteractive("rotating a token"); err != nil {
			return err
		}
		s, err := loadStore()
		if err != nil {
			return err
		}
		e, err := s.Lookup(args[0])
		if err != nil {
			return err
		}
		p, err := platformByID(e.Platform)
		if err != nil {
			return err
		}
		key, err := unlockStore(s, unlockTTL())
		if err != nil {
			return err
		}
		defer crypto.Zero(key)
		plain("Create a new personal access token at %s", p.TokenHelp)
		v, owner, err := askVerifiedToken(ctx, p)
		if err != nil {
			return err
		}
		if e.Owner != "" && owner != e.Owner {
			ok, err := confirmDefault(fmt.Sprintf("The old token belonged to %s, this one to %s. Replace anyway?", e.Owner, owner), false)
			if err != nil {
				return err
			}
			if !ok {
				return errors.New("cancelled")
			}
		}
		if err := s.Replace(key, e.ID, owner, v); err != nil {
			return err
		}
		if err := s.Save(); err != nil {
			return err
		}
		success("Rotated %q (%d configuration(s) use it). Revoke the old token on %s.", e.Label, s.UsedBy(e.ID), p.Name)
		return nil
	},
}

var tokensRemoveCmd = &cobra.Command{
	Use:     "remove <token>",
	Aliases: []string{"rm"},
	Short:   "Delete a saved token (configurations using it will ask for another)",
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		s, err := loadStore()
		if err != nil {
			return err
		}
		e, err := s.Lookup(args[0])
		if err != nil {
			return err
		}
		ok, err := confirmDefault(fmt.Sprintf("Delete token %q (used by %d configuration(s))? This can't be undone.", e.Label, s.UsedBy(e.ID)), false)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("cancelled")
		}
		s.Remove(e.ID)
		if err := s.Save(); err != nil {
			return err
		}
		success("Deleted %q. It still works on the platform until you revoke it there.", e.Label)
		return nil
	},
}

var tokensUseCmd = &cobra.Command{
	Use:   "use <configuration> <token>",
	Short: "Make a configuration in this project use a saved token on this machine",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		f, err := config.Find(".")
		if err != nil {
			return err
		}
		c, err := f.Lookup(args[0])
		if err != nil {
			return err
		}
		s, err := loadStore()
		if err != nil {
			return err
		}
		t, err := s.Lookup(args[1])
		if err != nil {
			return err
		}
		if t.Platform != c.Platform {
			return fmt.Errorf("token %q is for %s, but %q deploys to %s", t.Label, t.Platform, c.Name, c.Platform)
		}
		if err := s.Bind(c.ID, t.ID); err != nil {
			return err
		}
		if err := s.Save(); err != nil {
			return err
		}
		success("%q now deploys with token %q on this machine", c.Name, t.Label)
		return nil
	},
}

var tokensPasswordCmd = &cobra.Command{
	Use:   "password",
	Short: "Change the token store password and hint",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := requireInteractive("changing the password"); err != nil {
			return err
		}
		s, err := loadStore()
		if err != nil {
			return err
		}
		noCache = true // prove you know the current password
		key, err := unlockStore(s, unlockTTL())
		if err != nil {
			return err
		}
		defer crypto.Zero(key)
		pw, hint, err := askNewPassword()
		if err != nil {
			return err
		}
		if err := s.ChangePassword(key, pw, hint); err != nil {
			return err
		}
		if err := s.Save(); err != nil {
			return err
		}
		success("Password changed")
		return nil
	},
}

func cmdContext(cmd *cobra.Command) context.Context {
	if ctx := cmd.Context(); ctx != nil {
		return ctx
	}
	return context.Background()
}

func choosePlatform() (*platform, error) {
	if len(platforms) == 1 {
		return platforms[0], nil
	}
	names := make([]string, len(platforms))
	for i, p := range platforms {
		names[i] = p.Name
	}
	i, err := choose("Platform", names, 0)
	if err != nil {
		return nil, err
	}
	return platforms[i], nil
}

// askVerifiedToken asks until the platform accepts a token
func askVerifiedToken(ctx context.Context, p *platform) (string, string, error) {
	for attempt := 0; attempt < 3; attempt++ {
		v, err := askSecret("🔑 " + p.Name + " auth token")
		if err != nil {
			return "", "", err
		}
		owner, err := p.Verify(ctx, v)
		if err != nil {
			warn("%v", err)
			continue
		}
		success("Token belongs to %s", owner)
		return v, owner, nil
	}
	return "", "", errors.New("no valid token entered")
}

func init() {
	rootCmd.AddCommand(tokensCmd)
	tokensCmd.AddCommand(tokensListCmd, tokensAddCmd, tokensRotateCmd, tokensRemoveCmd, tokensUseCmd, tokensPasswordCmd)
}
