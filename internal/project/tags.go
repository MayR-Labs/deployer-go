package project

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// How long git may take to talk to the remote. Pushing also runs the
// project's own pre-push hook.
const (
	lookupTimeout = 15 * time.Second
	pushTimeout   = 2 * time.Minute
)

// Remote is the git remote to use: origin, else the only one, else ""
func Remote(dir string) string {
	out, err := Git(dir, "remote")
	if err != nil {
		return ""
	}
	names := strings.Fields(out)
	if slices.Contains(names, "origin") {
		return "origin"
	}
	if len(names) == 1 {
		return names[0]
	}
	return ""
}

// HasTag reports whether the tag exists in this clone
func HasTag(dir, tag string) bool {
	_, err := Git(dir, "rev-parse", "--verify", "--quiet", "refs/tags/"+tag)
	return err == nil
}

// RemoteHasTag asks the remote, because CI checkouts usually have no tags
func RemoteHasTag(ctx context.Context, dir, remote, tag string) (bool, error) {
	out, err := gitQuiet(ctx, lookupTimeout, dir, "ls-remote", remote, "refs/tags/"+tag)
	return out != "", err
}

// Tag points a lightweight tag at commit. Writing the ref directly ignores
// tag.gpgSign, which would ask for a message and a key.
func Tag(ctx context.Context, dir, tag, commit string) error {
	_, err := gitQuiet(ctx, lookupTimeout, dir, "update-ref", "refs/tags/"+tag, commit)
	return err
}

// PushTag pushes one tag and nothing else
func PushTag(ctx context.Context, dir, remote, tag string) error {
	ref := "refs/tags/" + tag
	_, err := gitQuiet(ctx, pushTimeout, dir, "push", "--quiet", remote, ref+":"+ref)
	return err
}

// gitQuiet runs git without ever prompting (for a password, a passphrase or a
// host key), and puts what it printed to stderr in the error
func gitQuiet(ctx context.Context, timeout time.Duration, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if os.Getenv("GIT_SSH_COMMAND") == "" && os.Getenv("GIT_SSH") == "" {
		if own, _ := Git(dir, "config", "core.sshCommand"); own == "" {
			cmd.Env = append(cmd.Env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
		}
	}
	cmd.WaitDelay = time.Second
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("git %s took longer than %s", args[0], timeout)
		}
		if msg := strings.TrimSpace(errOut.String()); msg != "" {
			return "", fmt.Errorf("git %s: %s", args[0], msg)
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return strings.TrimSpace(out.String()), nil
}
