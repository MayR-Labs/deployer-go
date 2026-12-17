# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- `deployer init` / `deployer add`: guided setup of Netlify deploy configurations.
  Verifies the token and shows its owner, lists your teams, suggests site names
  (`{team}-{project}`, `{owner}-{project}`, `{owner}-{repo}`, `{project}`, with a
  suffix for non-production configurations), creates the site or links an existing
  one (suggested names that already exist are found and offered first), and writes
  `deployer.json`, a starter `netlify.toml` (only if missing) and a `.netlify`
  `.gitignore` entry.
- `deployer deploy`: builds and deploys with the project's own netlify-cli.
  Production from the production branch, previews elsewhere (`pr-<n>` aliases in
  pull requests), `--prod`, `--preview`, `--alias`, `--message`, `--yes`, `--json`,
  `-P/--prompt-for-token`, and extra `netlify deploy` arguments after `--`.
- CI mode: never prompts when `CI=true`, reads `NETLIFY_AUTH_TOKEN`, and on GitHub
  Actions writes step outputs and a job summary.
- Encrypted token store in the user data directory (Argon2id + XChaCha20-Poly1305),
  one password with a hint, tokens reusable across configurations and projects.
  `deployer tokens list|add|use|rotate|remove|password`.
- Terminal-bound unlock cache (`deployer unlock|lock|status`), keyed by tty and
  session ID so a new terminal that reuses a tty device is not unlocked.
- `deployer list`, `whoami`, `default`, `remove`.
