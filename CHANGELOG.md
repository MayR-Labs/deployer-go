# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/).

## [0.7.0] - 2026-12-23

### Added

- **Deploy tags.** A production deploy of a commit, local or in CI, is recorded
  with a git tag, `deployer-<configuration>-<commit>`, pushed to the remote.
  `deployer.json` files in a folder get the folder in the tag too
  (`deployer-apps.web.production-<commit>`).
- **Deploying the same commit twice locally asks first.** With `--yes` it says
  so and deploys.
- `deploy.skipDeployed` in `deployer.json`: set it to `false` to have CI deploy
  commits that were already deployed to production. A pipeline pinned to an
  older deployer rejects a file with this setting.

### Changed

- CI skips a commit that was deployed to production before, even when another
  deploy is live by now. It used to skip only the commit that was live.
- `deployer ci github` writes `contents: write`, which pushing tags needs.
  Existing workflows keep working with `contents: read`: they deploy, and warn
  that the tag couldn't be pushed.

## [0.6.0] - 2026-12-21

### Added
- Install with Homebrew, Scoop or winget. See the README for the commands.
- `go install github.com/MayR-Labs/deployer-go/cmd/deployer@latest`, which installs the binary as `deployer`.
- Windows ARM64 binaries, and an archive for every platform with the licence, README and changelog.

### Changed
- Binaries built with `go install` report the version they were built from in `deployer --version`.

## [0.5.1] - 2026-12-20

### Fixed

- Cloudflare Workers: a deploy message with characters the shell treats
  specially, such as parentheses, no longer breaks an OpenNext deploy.

## [0.5.0] - 2026-12-20

### Added

- **`deployer ci`**: a menu for CI setup, plus `deployer ci github`,
  `ci gitlab` and `ci bitbucket`, which write a deploy pipeline from
  `deployer.json` (package-manager setup, every configuration, so several
  platforms in one pipeline, and `working-directory` for subfolder projects),
  and `deployer ci secrets`, which stores a saved or new token as a CI secret
  through `gh` or `glab`.
- **`deployer doctor`** checks config, CLIs, tokens, wrangler/OpenNext files,
  `.gitignore` entries and CI in one go, and exits non-zero on problems.
- **`deployer rollback [configuration]`** lists recent production deploys
  and makes an earlier one live again without rebuilding. **`deployer
  promote`** puts a preview into production. Both work on Netlify, Vercel,
  Cloudflare Pages (rollback only) and Workers. In CI, use `--to`, or name
  the deploy, together with `--yes`.
- **`deployer env pull` / `deployer env push`** copy a configuration's
  environment variables between Netlify, Vercel or Cloudflare and a local
  `.env.local`. Pull gitignores the file and comments out secrets the
  platform won't return. Push confirms the keys first and deletes others
  only with `--prune`.
- **`deployer open [configuration]`** opens the live site, or with
  `--dashboard` the platform dashboard.
- GitLab CI and Bitbucket Pipelines are detected at deploy time (branch,
  merge/pull request, commit), so production and preview deploys work there.
- Cloudflare Workers setup for Next.js now sets up OpenNext instead of just
  warning: it offers to install `@opennextjs/cloudflare`, writes a
  `wrangler.jsonc` (named after the chosen Worker) and `open-next.config.ts`
  when they're missing, and adds `.open-next` to `.gitignore`.

## [0.4.0] - 2026-12-18

### Added

- **CI skips commits that are already live.** Deploys from a clean tree add a
  `deployer:<commit>` marker to the deploy message; a production deploy in CI
  checks the live deploy and skips when it's the same commit (deployed locally
  before the push). `--no-skip` deploys anyway; the action gets a `skipped`
  output.

### Fixed

- Cloudflare: a Next.js static export (`output: "export"`) is no longer sent
  through OpenNext, which can't build it. Setup suggests Pages, or for Workers
  offers a `wrangler.jsonc` serving `out/` as static assets; deploying an
  existing OpenNext configuration of a static export fails early with how to
  fix it.

## [0.3.0] - 2026-12-18

### Added

- **JSON Schema for `deployer.json`** (`schema/deployer.schema.json`). New and
  saved files get a `"$schema"` key, so editors offer completion and flag
  mistakes.
- **`deployer config validate [path]`**: checks `deployer.json` against the
  current format and warns when a platform CLI isn't installed; `--fix` adds
  the `"$schema"` key. `deployer config schema` prints the schema URL.
- Token prompts now say which permissions to grant: the Cloudflare API token
  permissions wrangler needs, and the scope to pick for Vercel and Netlify.

### Fixed

- Installing a platform CLI with pnpm no longer gives up when pnpm blocks a
  dependency's build script (`ERR_PNPM_IGNORED_BUILDS`, e.g. `workerd` for
  wrangler): deployer offers to run `pnpm approve-builds <packages>`.

## [0.2.0] - 2026-12-17

### Added

- **Vercel**: `deployer init` / `add` creates or links a project (suggested names,
  existing projects found), installs the `vercel` CLI, and asks whether to build
  remotely or locally (`--prebuilt`, with `vercel pull` + `vercel build`).
  Deploys run `vercel deploy --json`; previews get a stable
  `<project>-<alias>.vercel.app` alias (`pr-<n>` in pull requests). Token from
  `VERCEL_TOKEN`.
- **Cloudflare Pages and Workers**: create or link a Pages project, or pick a
  Worker; install `wrangler`. Pages deploys run `wrangler pages deploy` (previews
  on `<alias>.<project>.pages.dev`); Workers run `wrangler deploy`, with previews
  from `wrangler versions upload --preview-alias`. Next.js deploys through OpenNext
  (`opennextjs-cloudflare build`, then `deploy` / `upload`). A build command runs
  before each deploy. Token from `CLOUDFLARE_API_TOKEN`.
- `deploy --json` reports the platform.

### Changed

- The GitHub Action accepts `VERCEL_TOKEN` / `CLOUDFLARE_API_TOKEN` as well as
  `NETLIFY_AUTH_TOKEN` and `auth-token`.

## [0.1.0] - 2026-12-17

### Added

- `deployer init` / `deployer add`: guided setup of Netlify deploy configurations.
  Offers to install netlify-cli as a dev dependency (with the project's package
  manager) or globally, and at the end to commit or stage the files it created or
  changed (only those files).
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
  Locally it offers to commit uncommitted changes first and asks for the deploy
  message (default: the last commit subject).
- CI mode: never prompts when `CI=true`, reads `NETLIFY_AUTH_TOKEN`, and on GitHub
  Actions writes step outputs and a job summary.
- Encrypted token store in the user data directory (Argon2id + XChaCha20-Poly1305),
  one password with a hint, tokens reusable across configurations and projects.
  `deployer tokens list|add|use|rotate|remove|password`.
- Terminal-bound unlock cache (`deployer unlock|lock|status`), keyed by tty and
  session ID so a new terminal that reuses a tty device is not unlocked.
- `deployer list`, `whoami`, `default`, `remove`.
- GitHub Action (`uses: MayR-Labs/deployer-go@v0.1.0`): installs the release
  binary for the runner (checksum and build provenance verified) and deploys, with
  the deploy URLs as step outputs. `DEPLOYER_TOKEN` supplies a token for any platform.
