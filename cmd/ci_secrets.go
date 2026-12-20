package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/crypto"
	"github.com/MayR-Labs/deployer-go/internal/tokenstore"
)

// runCISecrets asks, for each secret the pipeline reads, which token to
// use (a saved one or a new one), and stores it with the provider's CLI
func runCISecrets(f *config.File, refs []string, provider string) error {
	if err := requireInteractive("setting CI secrets"); err != nil {
		return err
	}
	pl, err := newCIPlan(f, refs)
	if err != nil {
		return err
	}
	if provider == providerGitHub || provider == providerGitLab {
		bin := map[string]string{providerGitHub: "gh", providerGitLab: "glab"}[provider]
		if _, err := exec.LookPath(bin); err != nil {
			return fmt.Errorf("setting %s secrets needs the %s CLI (install it and run `%s auth login`)", providerNames[provider], bin, bin)
		}
	}
	ctx := context.Background()
	done := map[string]bool{}
	for _, e := range pl.Entries {
		name := pl.Secrets[e.ID]
		if done[name] {
			continue
		}
		done[name] = true
		p, err := platformByID(e.Platform)
		if err != nil {
			return err
		}
		plain("")
		info("%s: the %s token for %q", name, p.Name, e.Name)
		value, err := chooseCIToken(ctx, p, e)
		if err != nil {
			return err
		}
		if value == "" {
			continue
		}
		if err := setCISecret(pl.Root, provider, name, value); err != nil {
			return err
		}
	}
	return nil
}

// chooseCIToken offers the saved tokens for p (the one e uses first) or a
// new one, verified with the platform. "" means skip.
func chooseCIToken(ctx context.Context, p *platform, e config.Entry) (string, error) {
	s, err := loadStore()
	if err != nil && !errors.Is(err, tokenstore.ErrNotSetUp) {
		return "", err
	}
	var saved []tokenstore.Entry
	if s != nil {
		saved = s.List(p.ID)
		if b, ok := s.Bound(e.ID); ok {
			for i, t := range saved {
				if t.ID == b.ID {
					saved[0], saved[i] = saved[i], saved[0]
				}
			}
		}
	}
	var options []string
	for i, t := range saved {
		label := fmt.Sprintf("Saved token %q (%s)", t.Label, t.Owner)
		if i == 0 && s != nil {
			if b, ok := s.Bound(e.ID); ok && b.ID == t.ID {
				label += ", used by this configuration here"
			}
		}
		options = append(options, label)
	}
	options = append(options, "Paste a new token", "Skip this secret")
	i, err := choose("Which token should CI use?", options, 0)
	if err != nil {
		return "", err
	}
	switch {
	case i == len(options)-1:
		return "", nil
	case i < len(saved):
		key, err := unlockStore(s, unlockTTL())
		if err != nil {
			return "", err
		}
		defer crypto.Zero(key)
		return s.Reveal(key, saved[i].ID)
	}
	tokenHelp(p, "")
	v, err := askSecret(fmt.Sprintf("🔑 %s token for CI", p.Name))
	if err != nil {
		return "", err
	}
	owner, err := p.Verify(ctx, v)
	if err != nil {
		return "", fmt.Errorf("that token didn't work: %w", err)
	}
	success("Token belongs to %s", owner)
	return v, nil
}

// setCISecret stores value as a CI secret; the value goes on stdin
func setCISecret(dir, provider, name, value string) error {
	var argv []string
	switch provider {
	case providerGitHub:
		argv = []string{"gh", "secret", "set", name}
	case providerGitLab:
		argv = []string{"glab", "variable", "set", name, "--masked"}
	default:
		warn("Bitbucket has no CLI for this: add %s as a secured variable in Repository settings > Repository variables (value not shown here)", name)
		return nil
	}
	info("$ %s", strings.Join(argv, " "))
	c := exec.Command(argv[0], argv[1:]...)
	c.Dir = dir
	c.Stdin = strings.NewReader(value)
	c.Stdout, c.Stderr = os.Stderr, os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s failed: %w", strings.Join(argv, " "), err)
	}
	success("Set %s", name)
	return nil
}
