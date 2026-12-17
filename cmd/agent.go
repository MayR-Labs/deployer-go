package cmd

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/MayR-Labs/deployer-go/internal/agent"
	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/crypto"
	"github.com/MayR-Labs/deployer-go/internal/paths"
	"github.com/MayR-Labs/deployer-go/internal/tokenstore"
)

var unlockTTLFlag time.Duration

var unlockCmd = &cobra.Command{
	Use:   "unlock",
	Short: "Unlock the token store for this terminal (default 15 minutes)",
	Long: `Asks for your token store password and caches the unlock in the deployer
agent, bound to this terminal. Other terminals, and processes without a
terminal (AI agents, editors, background jobs), are not unlocked by it.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if !agent.Supported() {
			return fmt.Errorf("caching unlocks isn't supported on this platform; each command asks for your password")
		}
		if unlockTTLFlag > agent.MaxTTL {
			return fmt.Errorf("--ttl can be at most %s", agent.MaxTTL)
		}
		s, err := loadStore()
		if errors.Is(err, tokenstore.ErrNotSetUp) {
			return errors.New("no tokens saved yet; `deployer add` or `deployer tokens add` creates the store")
		}
		if err != nil {
			return err
		}
		client, _, err := agentClient()
		if err != nil {
			return err
		}
		_ = client.Lock(false) // always ask: unlock means "type the password now"
		key, err := unlockStore(s, unlockTTLFlag)
		if err != nil {
			return err
		}
		crypto.Zero(key)
		if st := client.Status(); !st.Unlocked {
			if !st.HasTTY {
				return fmt.Errorf("password accepted, but this process has no terminal to bind the unlock to")
			}
			return fmt.Errorf("password accepted, but the agent did not cache it")
		}
		return nil
	},
}

var lockAll bool

var lockCmd = &cobra.Command{
	Use:   "lock",
	Short: "Forget the cached unlock for this terminal (--all for every terminal)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, _, err := agentClient()
		if err != nil {
			return err
		}
		if err := client.Lock(lockAll); err != nil && err != agent.ErrUnavailable {
			return err
		}
		if lockAll {
			success("🔒 Locked in every terminal")
		} else {
			success("🔒 Locked in this terminal")
		}
		return nil
	},
}

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show the token store, unlock state and this directory's configurations",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		home, err := paths.Home()
		if err != nil {
			return err
		}
		tp := paths.TokensPath(home)
		if s, err := tokenstore.Load(tp); err == nil {
			plain("Tokens:   %d saved in %s", len(s.Tokens), tp)
		} else {
			plain("Tokens:   none saved yet (%s)", tp)
		}
		client, _, err := agentClient()
		if err != nil {
			return err
		}
		st := client.Status()
		switch {
		case !agent.Supported():
			plain("Unlock:   not cached on this platform (every command asks)")
		case !st.Running:
			plain("Unlock:   🔒 locked (agent not running)")
		case st.Unlocked:
			plain("Unlock:   🔓 %s left in this terminal", until(st.ExpiresAt))
		case !st.HasTTY:
			plain("Unlock:   🔒 locked (no terminal: this process can never use a cached unlock)")
		default:
			plain("Unlock:   🔒 locked in this terminal (%d other terminal(s) unlocked)", st.Sessions)
		}
		if f, err := config.Find("."); err == nil {
			plain("Project:  %s (%d configuration(s))", f.Path(), len(f.Configurations))
		} else {
			plain("Project:  no deployer.json here (run `deployer init`)")
		}
		return nil
	},
}

// agentCmd is the hidden plumbing behind the unlock cache
var agentCmd = &cobra.Command{
	Use:    "agent",
	Short:  "Unlock agent plumbing",
	Hidden: true,
}

var agentServeCmd = &cobra.Command{
	Use:   "serve",
	Short: "Run the unlock agent in the foreground",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, _, err := agentClient()
		if err != nil {
			return err
		}
		return agent.Serve(client.Socket)
	},
}

var agentStopCmd = &cobra.Command{
	Use:   "stop",
	Short: "Wipe cached keys and stop the agent",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, _, err := agentClient()
		if err != nil {
			return err
		}
		if err := client.Stop(); err != nil {
			fmt.Fprintln(os.Stderr, "agent not running")
			return nil
		}
		success("Agent stopped")
		return nil
	},
}

func init() {
	rootCmd.AddCommand(unlockCmd, lockCmd, statusCmd, agentCmd)
	agentCmd.AddCommand(agentServeCmd, agentStopCmd)
	unlockCmd.Flags().DurationVar(&unlockTTLFlag, "ttl", agent.DefaultTTL, "how long the unlock lasts")
	lockCmd.Flags().BoolVar(&lockAll, "all", false, "lock every terminal and wipe all cached keys")
}
