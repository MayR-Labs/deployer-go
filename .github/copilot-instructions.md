# Instructions for AI assistants working on Deployer

## Project overview

Deployer is a Go CLI that sets up and runs deploys (Netlify first). `deployer.json`
in a project lists deploy configurations keyed by ULID (committed, no secrets).
Tokens live encrypted in the user's data directory (`tokens.json`), which also maps
configuration ULIDs to tokens. Deploys run the project's own netlify-cli. See
README.md and docs/.

## Architecture

```
deployer-go/
├── cmd/                 # Cobra commands only: parse flags, prompt, call internal/, print
│   ├── root.go          # root command, global flags, CI → non-interactive
│   ├── platforms.go     # platform registry (Verify, Configure, Deploy, Describe)
│   ├── netlify.go       # Netlify onboarding (create/link site) and deploy
│   ├── configure.go     # init, add, remove, default
│   ├── deploy.go        # deploy, configuration selection
│   ├── session.go       # token store unlock (agent → env → prompt), token resolution
│   ├── tokens.go        # tokens subcommands
│   ├── agent.go         # unlock, lock, status, hidden agent serve/stop
│   ├── prompt.go        # numbered-list prompts on stderr
│   └── output.go        # emoji + color helpers (stderr)
├── internal/
│   ├── config/          # deployer.json load/validate/save
│   ├── tokenstore/      # encrypted tokens + bindings
│   ├── crypto/          # Argon2id, XChaCha20-Poly1305
│   ├── agent/           # terminal-bound unlock agent (keyed by tty + session ID)
│   ├── netlify/         # API client, netlify-cli runner, netlify.toml helpers
│   ├── naming/          # site-name slugs and suggestions
│   ├── project/         # package.json / git inference
│   ├── ci/              # CI detection, GitHub outputs and summary
│   ├── paths/           # data dir, socket path
│   ├── ulid/            # ULID generation
│   └── utils/           # prompts, colors, atomic writes
├── action.yml           # GitHub Action: install the release binary, then deploy
└── main.go
```

## Rules

- **Never** put tokens, or anything machine-specific, in `deployer.json`. Config →
  token bindings live in the token store.
- **Never** log or print token values. Pass them to child processes through the
  environment, never as arguments.
- Token resolution order is fixed: `-P` prompt → platform env var → bound saved
  token → interactive pick. Keep `resolveToken` the single place that does it.
- Every token ciphertext uses `tokenAD(id, token)` as associated data.
- Prompts go through `cmd/prompt.go` and must respect `nonInteractive`
  (`requireInteractive`). CI must never hang on a prompt.
- Status output goes to **stderr**; stdout is reserved for `--json` results.
- Files are written with `utils.WriteFileAtomic` (`0o600` for secrets).
- Never overwrite an existing `netlify.toml`.
- Platform-specific code stays behind the `platform` struct; don't grow a bigger
  abstraction until a second platform needs it.
- Keep dependencies minimal and pure Go (no cgo), and avoid packages that run code
  at init (TUI frameworks).
- Deployer is standalone: don't import, call or reference other tools; it must
  work with nothing installed but itself and the project's netlify-cli.

## Coding standards

- `gofmt`, `go vet`, idiomatic Go; wrap errors with `fmt.Errorf("context: %w", err)`.
- Tests: `go test -race ./...`. Lower `crypto.DefaultKDF` in `TestMain` for speed.
  Use `DEPLOYER_HOME` and `DEPLOYER_NETLIFY_API_URL` for end-to-end tests.
- Update README.md, docs/ and CHANGELOG.md with user-visible changes.
