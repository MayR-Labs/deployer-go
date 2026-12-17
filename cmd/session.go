package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/MayR-Labs/deployer-go/internal/agent"
	"github.com/MayR-Labs/deployer-go/internal/crypto"
	"github.com/MayR-Labs/deployer-go/internal/paths"
	"github.com/MayR-Labs/deployer-go/internal/tokenstore"
	"github.com/MayR-Labs/deployer-go/internal/utils"
)

// Environment variables for non-interactive use. Exporting the store
// password in your shell profile defeats the point of encrypting; in CI,
// pass the platform token itself (e.g. NETLIFY_AUTH_TOKEN) instead.
const (
	PasswordEnvVar = "DEPLOYER_PASSWORD"
	TTLEnvVar      = "DEPLOYER_TTL"
	// TokenEnvVar supplies a token for any platform (the GitHub Action sets
	// it); the platform's own variable, e.g. NETLIFY_AUTH_TOKEN, wins
	TokenEnvVar = "DEPLOYER_TOKEN"
)

const maxPasswordAttempts = 3

// agentUser labels the store key in the shared agent protocol
const agentUser = "deployer"

func agentClient() (*agent.Client, string, error) {
	home, err := paths.EnsureHome()
	if err != nil {
		return nil, "", err
	}
	return &agent.Client{Socket: paths.SocketPath(home)}, home, nil
}

func unlockTTL() time.Duration {
	if s := os.Getenv(TTLEnvVar); s != "" {
		if d, err := time.ParseDuration(s); err == nil && d > 0 {
			return d
		}
		warn("ignoring invalid %s=%q (use e.g. 15m)", TTLEnvVar, s)
	}
	return agent.DefaultTTL
}

// loadStore reads the user's token store (tokenstore.ErrNotSetUp if none)
func loadStore() (*tokenstore.Store, error) {
	home, err := paths.EnsureHome()
	if err != nil {
		return nil, err
	}
	return tokenstore.Load(paths.TokensPath(home))
}

// createStore asks for a password and hint and returns a new, unsaved store
func createStore() (*tokenstore.Store, []byte, error) {
	if err := requireInteractive("creating the token store"); err != nil {
		return nil, nil, err
	}
	home, err := paths.EnsureHome()
	if err != nil {
		return nil, nil, err
	}
	plain("")
	info("🔐 Tokens are kept encrypted in %s, protected by one password.", paths.TokensPath(home))
	pw, hint, err := askNewPassword()
	if err != nil {
		return nil, nil, err
	}
	s, key, err := tokenstore.Create(paths.TokensPath(home), pw, hint)
	if err != nil {
		return nil, nil, err
	}
	cacheKey(s, key, unlockTTL(), false)
	return s, key, nil
}

// openOrCreateStore loads and unlocks the store, creating it if needed
func openOrCreateStore() (*tokenstore.Store, []byte, error) {
	s, err := loadStore()
	if errors.Is(err, tokenstore.ErrNotSetUp) {
		return createStore()
	}
	if err != nil {
		return nil, nil, err
	}
	key, err := unlockStore(s, unlockTTL())
	if err != nil {
		return nil, nil, err
	}
	return s, key, nil
}

// unlockStore returns the store key from this terminal's cached unlock, or
// from DEPLOYER_PASSWORD, or by asking, and caches it for ttl
func unlockStore(s *tokenstore.Store, ttl time.Duration) ([]byte, error) {
	client, _, err := agentClient()
	if err != nil {
		return nil, err
	}
	if !noCache && agent.Supported() {
		if u, err := client.Get(); err == nil {
			if u.UserID == s.ID && s.VerifyKey(u.PrivateKey) == nil {
				return u.PrivateKey, nil
			}
			_ = client.Lock(false) // cached key belongs to another (or a replaced) store
		}
	}

	if pw := os.Getenv(PasswordEnvVar); pw != "" {
		return s.Unlock(pw)
	}
	if err := requireInteractive("unlocking the token store"); err != nil {
		return nil, fmt.Errorf("%w; set %s, or run `deployer unlock` in your terminal first", err, PasswordEnvVar)
	}
	prompt := "🔑 Token store password: "
	if s.Hint != "" {
		prompt = fmt.Sprintf("🔑 Token store password (hint: %s): ", s.Hint)
	}
	for attempt := 1; ; attempt++ {
		pw, err := utils.ReadPassword(prompt)
		if err != nil {
			return nil, err
		}
		key, err := s.Unlock(pw)
		if err == nil {
			cacheKey(s, key, ttl, true)
			return key, nil
		}
		if !errors.Is(err, tokenstore.ErrWrongPassword) || attempt >= maxPasswordAttempts {
			return nil, err
		}
		warn("wrong password, try again")
	}
}

// cacheKey hands the store key to the unlock agent for this terminal
func cacheKey(s *tokenstore.Store, key []byte, ttl time.Duration, announce bool) {
	if noCache || !agent.Supported() {
		return
	}
	client, home, err := agentClient()
	if err != nil {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if err := client.Ensure(exe, []string{"agent", "serve"}, paths.AgentLogPath(home)); err != nil {
		warn("could not start the unlock agent (%v); you'll be asked again next time", err)
		return
	}
	expires, err := client.Put(s.ID, agentUser, key, ttl)
	if err != nil {
		return // e.g. no controlling terminal: nothing to bind the unlock to
	}
	if announce {
		info("🔓 Unlocked for %s in this terminal (`deployer lock` to forget)", until(expires))
	}
}

// resolvedToken is a token plus where it came from
type resolvedToken struct {
	Value  string
	Source string // prompt | env | store
	Label  string // store label, when from the store
}

// resolveToken finds the token for a configuration, in order: -P prompt,
// the platform's env var, the token bound to it in the store, then asking
// (and offering to save the answer).
func resolveToken(ctx context.Context, p *platform, configID, configName string, promptOnly bool) (*resolvedToken, error) {
	if promptOnly {
		if err := requireInteractive("--prompt-for-token"); err != nil {
			return nil, err
		}
		v, err := askSecret(fmt.Sprintf("🔑 %s auth token (used once, not saved)", p.Name))
		if err != nil {
			return nil, err
		}
		return &resolvedToken{Value: v, Source: "prompt"}, nil
	}
	if v := os.Getenv(p.TokenEnv); v != "" {
		return &resolvedToken{Value: v, Source: "env", Label: "$" + p.TokenEnv}, nil
	}
	if v := os.Getenv(TokenEnvVar); v != "" {
		return &resolvedToken{Value: v, Source: "env", Label: "$" + TokenEnvVar}, nil
	}

	s, err := loadStore()
	if err != nil && !errors.Is(err, tokenstore.ErrNotSetUp) {
		return nil, err
	}
	if s != nil {
		if e, ok := s.Bound(configID); ok {
			key, err := unlockStore(s, unlockTTL())
			if err != nil {
				return nil, err
			}
			defer crypto.Zero(key)
			v, err := s.Reveal(key, e.ID)
			if err != nil {
				return nil, err
			}
			return &resolvedToken{Value: v, Source: "store", Label: e.Label}, nil
		}
	}

	if err := requireInteractive("a token for configuration \"" + configName + "\""); err != nil {
		return nil, fmt.Errorf("no %s token for %q on this machine: set %s (or %s), or run `deployer tokens use %s <token>`", p.Name, configName, p.TokenEnv, TokenEnvVar, configName)
	}
	warn("No %s token is set up for %q on this machine.", p.Name, configName)
	pick, err := pickToken(ctx, p, configName, true)
	if err != nil {
		return nil, err
	}
	if pick.Save {
		if err := pick.persist(configID); err != nil {
			return nil, err
		}
	} else if pick.ID != "" {
		if err := bindToken(configID, pick.ID); err != nil {
			return nil, err
		}
	}
	return &resolvedToken{Value: pick.Value, Source: "prompt", Label: pick.Label}, nil
}

// tokenPick is the outcome of pickToken
type tokenPick struct {
	Value string
	Owner string
	ID    string // set when an existing saved token was chosen
	Label string
	Save  bool // a new token the user wants saved
	p     *platform
}

// pickToken lets the user reuse a saved token or enter a new one, and
// verifies it with the platform. allowOnce adds "use once, don't save".
func pickToken(ctx context.Context, p *platform, configName string, allowOnce bool) (*tokenPick, error) {
	s, err := loadStore()
	if err != nil && !errors.Is(err, tokenstore.ErrNotSetUp) {
		return nil, err
	}
	var saved []tokenstore.Entry
	if s != nil {
		saved = s.List(p.ID)
	}

	options := make([]string, 0, len(saved)+2)
	for _, e := range saved {
		label := fmt.Sprintf("Use saved token %q", e.Label)
		if e.Owner != "" {
			label += " (" + e.Owner + ")"
		}
		options = append(options, label)
	}
	options = append(options, "Enter a new "+p.Name+" token")
	if allowOnce {
		options = append(options, "Enter a token for this run only (not saved)")
	}

	choice := len(saved) // default: new token
	if len(saved) > 0 {
		choice = 0
	}
	if len(options) > 1 {
		if choice, err = choose("Which "+p.Name+" token should \""+configName+"\" use?", options, choice); err != nil {
			return nil, err
		}
	}

	if choice < len(saved) {
		e := saved[choice]
		key, err := unlockStore(s, unlockTTL())
		if err != nil {
			return nil, err
		}
		defer crypto.Zero(key)
		v, err := s.Reveal(key, e.ID)
		if err != nil {
			return nil, err
		}
		owner, err := p.Verify(ctx, v)
		if err != nil {
			return nil, fmt.Errorf("saved token %q: %w (replace it with `deployer tokens rotate %q`)", e.Label, err, e.Label)
		}
		success("Token belongs to %s", owner)
		return &tokenPick{Value: v, Owner: owner, ID: e.ID, Label: e.Label, p: p}, nil
	}

	plain("")
	plain("Create a personal access token at %s", p.TokenHelp)
	for {
		v, err := askSecret("🔑 " + p.Name + " auth token")
		if err != nil {
			return nil, err
		}
		owner, err := p.Verify(ctx, v)
		if err != nil {
			warn("%v", err)
			continue
		}
		success("Token belongs to %s", owner)
		ok, err := confirmDefault("Is this the right account?", true)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		once := allowOnce && choice == len(options)-1
		return &tokenPick{Value: v, Owner: owner, Save: !once, p: p}, nil
	}
}

// persist saves a new token to the store (creating the store if needed)
// and binds it to configID
func (t *tokenPick) persist(configID string) error {
	s, key, err := openOrCreateStore()
	if err != nil {
		return err
	}
	defer crypto.Zero(key)
	def := uniqueLabel(s, defaultLabel(t.p, t.Owner))
	label, err := askRequired("🏷️  Label for this token", def, func(l string) error {
		if _, err := s.Lookup(l); err == nil {
			return fmt.Errorf("a token labelled %q already exists", l)
		}
		return nil
	})
	if err != nil {
		return err
	}
	id, err := s.Add(key, label, t.p.ID, t.Owner, t.Value)
	if err != nil {
		return err
	}
	if err := s.Bind(configID, id); err != nil {
		return err
	}
	if err := s.Save(); err != nil {
		return err
	}
	t.ID, t.Label, t.Save = id, label, false
	success("Saved token %q to %s", label, s.Path())
	return nil
}

// defaultLabel is "<Platform> - <owner name>" (without the email)
func defaultLabel(p *platform, owner string) string {
	if name, _, ok := strings.Cut(owner, " <"); ok {
		owner = name
	}
	if owner == "" {
		return p.Name
	}
	return p.Name + " - " + owner
}

func uniqueLabel(s *tokenstore.Store, base string) string {
	label := base
	for i := 2; ; i++ {
		if _, err := s.Lookup(label); err != nil {
			return label
		}
		label = fmt.Sprintf("%s (%d)", base, i)
	}
}

// bindToken records which saved token a configuration uses on this machine
func bindToken(configID, tokenID string) error {
	s, err := loadStore()
	if err != nil {
		return err
	}
	if err := s.Bind(configID, tokenID); err != nil {
		return err
	}
	return s.Save()
}
