// Package paths locates deployer's per-user data directory.
package paths

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// HomeEnvVar overrides the data directory (useful for tests and multiple stores)
const HomeEnvVar = "DEPLOYER_HOME"

// Home returns the deployer data directory:
// $DEPLOYER_HOME, or <user config dir>/deployer
// (~/Library/Application Support/deployer on macOS, ~/.config/deployer on
// Linux, %AppData%\deployer on Windows).
func Home() (string, error) {
	if h := os.Getenv(HomeEnvVar); h != "" {
		return filepath.Abs(h)
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("cannot locate the user config directory (set %s): %w", HomeEnvVar, err)
	}
	return filepath.Join(dir, "deployer"), nil
}

// EnsureHome creates the data directory with owner-only permissions
func EnsureHome() (string, error) {
	h, err := Home()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(h, 0o700); err != nil {
		return "", fmt.Errorf("failed to create %s: %w", h, err)
	}
	_ = os.Chmod(h, 0o700)
	return h, nil
}

// TokensPath is the encrypted token store
func TokensPath(home string) string { return filepath.Join(home, "tokens.json") }

// maxSocketPath stays under the smallest sun_path limit (104 bytes on macOS)
const maxSocketPath = 100

// SocketPath is the unlock agent's socket. Unix socket paths are limited to
// about 100 bytes, so a long home falls back to a per-user private directory
// ($TMPDIR on macOS, $XDG_RUNTIME_DIR on Linux), never a shared one.
func SocketPath(home string) string {
	p := filepath.Join(home, "agent.sock")
	if len(p) <= maxSocketPath {
		return p
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if runtime.GOOS == "darwin" {
		dir = os.TempDir()
	}
	if dir == "" {
		return p
	}
	sum := sha256.Sum256([]byte(home))
	return filepath.Join(dir, "deployer-"+hex.EncodeToString(sum[:6])+".sock")
}

// AgentLogPath is where the background agent writes its log
func AgentLogPath(home string) string { return filepath.Join(home, "agent.log") }
