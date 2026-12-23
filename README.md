# 🚚 Deployer

**Deployer** sets up and runs deploys for your projects, from your terminal and from CI. It supports **Netlify**, **Vercel** and **Cloudflare** (Pages and Workers): it creates or links the site or project, writes the config, and deploys with the platform's own CLI from your project (`netlify-cli`, `vercel`, `wrangler`).

```bash
deployer init      # pick a token, create or link a site, write deployer.json
deployer deploy    # build and deploy (production on main, previews elsewhere)
```

```json
// deployer.json (commit it: no secrets inside)
{
  "version": 1,
  "default": "01JF8Z...",
  "configurations": {
    "01JF8Z...": {
      "name": "production",
      "platform": "netlify",
      "netlify": {
        "team": "mayrlabs",
        "site": { "id": "3f1c...", "name": "mayrlabs-squish" },
        "build": { "netlifyBuild": true, "publishDir": ".next" },
        "deploy": { "production": "auto", "productionBranch": "main" }
      }
    }
  }
}
```

---

## ✨ Why Deployer?

- **🌍 Three platforms**: Netlify, Vercel, and Cloudflare Pages or Workers (Next.js through OpenNext). See [docs/platforms.md](docs/platforms.md).
- **🧭 Guided setup**: installs the platform's CLI (as a dev dependency or globally, your choice), checks your token and shows who owns it, suggests site names (`{team}-{project}`, `{owner}-{project}`, `{owner}-{repo}`, `{project}`, with `-staging`-style suffixes), creates the site or project or links one you already have, writes `netlify.toml` for Netlify, and offers to commit the setup files.
- **🔗 Links existing sites**: suggested names that already exist in your teams are found and offered, so moving a repo off the old GitHub action doesn't create a duplicate site.
- **🔒 Tokens never touch the project**: they're encrypted (Argon2id + XChaCha20-Poly1305) in your user data directory, behind one password with a hint. A token is saved once and reused by as many configurations as you like.
- **⏱️ Unlock once per terminal**: the password is cached for 15 minutes, only in the terminal you typed it in.
- **🤖 Same command in CI**: set the platform's token (`NETLIFY_AUTH_TOKEN`, `VERCEL_TOKEN`, `CLOUDFLARE_API_TOKEN`) and run `deployer deploy`, or use the GitHub Action. Pull requests get `pr-<n>` preview aliases on every platform, and GitHub step outputs and a job summary are written.
- **📦 Your CLI, your build**: deploys run the project's own `node_modules/.bin/netlify`, `vercel` or `wrangler`, so builds behave exactly as on the platform, with the version pinned in your lockfile.
- **📝 Clean deploys**: before a local deploy it offers to commit uncommitted changes, then asks for a deploy message (defaulting to the last commit's).
- **🏷️ No commit deployed twice**: production deploys tag their commit (`deployer-production-5dcb9c426e8d`). CI skips tagged commits, and a local deploy asks first. See [docs/ci.md](docs/ci.md#deploying-locally-and-in-ci).
- **🧩 Several targets per project**: `production`, `staging`, `preview-eu`… each with its own site, token and production branch.
- **🚀 Single binary**: pure Go, for macOS, Linux and Windows.

---

## 📋 Table of Contents

- [Quick Start](#-quick-start)
- [Installation](#-installation)
- [How It Works](#-how-it-works)
- [Deploying](#-deploying)
- [Tokens](#-tokens)
- [CI](#-ci)
- [Commands](#-commands)
- [Security](#-security)
- [Development](#-development)

---

## 🚀 Quick Start

```bash
cd squish-nextjs
deployer init
#   Platform: Netlify
#   netlify-cli isn't installed yet › 1) Add it to this project's dev dependencies (pnpm add -D netlify-cli)
#   Configuration name [production]:
#   🔑 Netlify auth token:            (create one at app.netlify.com → User settings → Applications)
#   ✅ Token belongs to Ada Lovelace <ada@mlabs.ng>
#   🔎 Found an existing site named mayrlabs-squish (team MayR Labs)
#   Netlify site › 2) Link an existing site
#   No netlify.toml found. Create one? (Y/n)
#   🔑 New password / 💡 Password hint     (first time only: protects your token store)
#   Add them to git? › 1) Commit them now (deployer.json, netlify.toml, package.json, pnpm-lock.yaml, .gitignore)

deployer deploy
#   ⚠️  You have 2 uncommitted change(s) › 1) Commit all changes, then deploy
#   Deploy message [Add dark mode]:
#   🚀 Production deploy … Deploy to production at https://mayrlabs-squish.netlify.app? (y/N)

deployer deploy --preview   # always a preview
```

Add more targets with `deployer add` (for example `staging`, which suggests `mayrlabs-squish-staging`).

---

## 🔧 Installation

### Package managers

| With | Run |
|---|---|
| **Homebrew** (macOS, Linux) | `brew install mayr-labs/tap/deployer` |
| **winget** (Windows) | `winget install MayRLabs.Deployer` |
| **Go** 1.26+ | `go install github.com/MayR-Labs/deployer-go/cmd/deployer@latest` |

With **Scoop** (Windows):

```powershell
scoop bucket add mayr-labs https://github.com/MayR-Labs/scoop-bucket
scoop install deployer
```

### Install script (Linux, macOS)

```bash
curl -sSL https://raw.githubusercontent.com/MayR-Labs/deployer-go/main/install.sh | bash
```

The script detects your OS and CPU, downloads the latest release, verifies its SHA-256 checksum and installs it to `/usr/local/bin`. Set `INSTALL_DIR` to install somewhere else:

```bash
curl -sSL https://raw.githubusercontent.com/MayR-Labs/deployer-go/main/install.sh | INSTALL_DIR="$HOME/.local/bin" bash
```

### Download a binary

Every [release](https://github.com/MayR-Labs/deployer-go/releases) has binaries for Linux, macOS and Windows, on x64 and ARM64. Check a download's build provenance with the GitHub CLI:

```bash
gh attestation verify deployer-darwin-arm64 --repo MayR-Labs/deployer-go
```

### Build from source

```bash
git clone https://github.com/MayR-Labs/deployer-go && cd deployer-go
go build -o deployer ./cmd/deployer && sudo mv deployer /usr/local/bin/
```

### Verify the installation

```bash
deployer --version
```

---

## 🧠 How It Works

| What | Where | Committed? |
| :-- | :-- | :-- |
| Configurations (platform, site or project, team, build, production branch) | `deployer.json` in the project | ✅ yes |
| Netlify build settings | `netlify.toml` (created if missing, never overwritten) | ✅ yes |
| Encrypted tokens, and which token each configuration uses on this machine | `tokens.json` in your user data directory¹ | ❌ never in a project |
| Cached unlock | the deployer agent's memory, per terminal | ❌ |

¹ `~/Library/Application Support/deployer` on macOS, `~/.config/deployer` on Linux, `%AppData%\deployer` on Windows. Override with `DEPLOYER_HOME`.

Configurations are keyed by a ULID, so the token store can remember "this configuration uses that token" across all your projects without putting anything machine-specific in `deployer.json`. A teammate who clones the repo is simply asked which token to use the first time they deploy.

---

## 🚢 Deploying

```bash
deployer deploy [configuration] [flags] [-- extra platform CLI args]
```

**Which configuration**: the one you name (by name or ID), else the default (`deployer default <name>`), else the only one, else you're asked.

**Production or preview**: `--prod` / `--preview` decide. Otherwise the configuration's `deploy.production` mode does:

| Mode | Behaviour |
| :-- | :-- |
| `auto` (default) | production when deploying `productionBranch`; a preview elsewhere. Pull requests always preview. |
| `always` | every deploy goes to production |
| `never` | previews only |

Before a local deploy, deployer offers to commit uncommitted changes (the platform CLIs deploy the working directory, so they'd be included otherwise), asks before deploying a commit that was already deployed, asks for the deploy message (default: the last commit subject), and asks before a production deploy. `--yes` skips all of these; `-m` sets the message. In CI none of this is asked. Previews get an alias: `--alias`, else `pr-<number>` in a pull request, else the branch name: `<alias>--<site>.netlify.app` on Netlify, `<project>-<alias>.vercel.app` on Vercel, `<alias>.<project>.pages.dev` on Pages, `<alias>-<worker>.<subdomain>.workers.dev` on Workers.

**How**: deployer runs the platform's CLI from the project (found in `node_modules/.bin`, walking up to the repo root for monorepos; a global one is used with a warning): `netlify deploy --json …`, `vercel deploy --json [--prebuilt] [--prod]`, `wrangler pages deploy …`, `wrangler deploy` / `wrangler versions upload --preview-alias …` (or `opennextjs-cloudflare deploy` / `upload`). Details per platform: [docs/platforms.md](docs/platforms.md). In CI the deploy message defaults to the PR title or the last commit subject.

```bash
deployer deploy staging --preview --alias demo -m "Client demo"
deployer deploy production --prod --yes
deployer deploy production --json          # result as JSON on stdout
deployer deploy production -- --skip-functions-cache
```

---

## 🔑 Tokens

The token for a deploy comes from, in order:

1. `--prompt-for-token` / `-P`: you type one now and it isn't saved
2. the platform's variable (`NETLIFY_AUTH_TOKEN`, `VERCEL_TOKEN`, `CLOUDFLARE_API_TOKEN`), else `DEPLOYER_TOKEN`, if set (CI)
3. the token saved for this configuration on this machine (asks for your password, then cached for 15 minutes in this terminal)
4. otherwise you're asked to pick a saved token or enter a new one, and it's saved for next time

```bash
deployer tokens list                 # labels, owners, which configs use them (no password needed)
deployer tokens add                  # verify and save a token
deployer tokens use staging "Netlify - Ada Lovelace"
deployer tokens rotate "Netlify - Ada Lovelace"   # new value, every config follows
deployer tokens password             # change the password and hint
deployer unlock / deployer lock      # cache or forget the unlock for this terminal
```

---

## 🤖 CI

### GitHub Action (recommended for GitHub)

Add your platform's token as a repository secret (here `NETLIFY_AUTH_TOKEN`; for Vercel `VERCEL_TOKEN`, for Cloudflare `CLOUDFLARE_API_TOKEN`) and use the Deployer action in the job that installs your dependencies. It downloads the right binary for the runner (Linux/macOS/Windows, x64/ARM64), verifies its SHA-256 checksum and build provenance, adds `deployer` to `PATH`, and deploys:

```yaml
name: Deploy
on:
  push:
    branches: [main]
  pull_request:

concurrency:
  group: deploy-${{ github.ref_name }}
  cancel-in-progress: false

jobs:
  deploy:
    runs-on: ubuntu-latest
    permissions:
      contents: write # to tag deployed commits; read works too, without tags
    steps:
      - uses: actions/checkout@v4
      - uses: pnpm/action-setup@v4
      - uses: actions/setup-node@v5
        with: { node-version-file: .nvmrc, cache: pnpm }
      - run: pnpm install --frozen-lockfile

      - name: Deploy
        id: deploy
        uses: MayR-Labs/deployer-go@v0.7.0
        with:
          auth-token: ${{ secrets.NETLIFY_AUTH_TOKEN }}
          configuration: production

      - run: echo "Deployed to ${{ steps.deploy.outputs.url }}"
```

| Input | Default | Description |
|---|---|---|
| `auth-token` | — | The configuration's platform token (from a secret). Required unless `command: install`. |
| `configuration` | default | Configuration name or ID from `deployer.json`. |
| `production` | `auto` | `auto` (production branch → production, else preview; PRs always preview), `true` or `false`. |
| `alias` | `pr-<n>` / branch | Preview alias. |
| `message` | PR title / last commit | Deploy message. |
| `working-directory` | `.` | Where `deployer.json` is. |
| `args` | — | Extra `deployer deploy` arguments (`-- …` passes them to the platform's deploy command). |
| `command` | `deploy` | `deploy`, or `install` to only put `deployer` on `PATH`. |
| `version` | pinned tag | Deployer release to install, e.g. `v0.7.0` or `latest`. |
| `verify-provenance` | `true` | Check the binary's GitHub build attestation (needs `gh`, present on GitHub runners). |

Outputs: `url`, `deploy-url`, `permalink`, `deploy-id`, `logs-url`, `site-id`, `site-name`, `production`, `version`, `path`. A job summary is added too.

### Other CI systems

Install the binary and run `deployer deploy` with the token in the platform's variable (`NETLIFY_AUTH_TOKEN`, `VERCEL_TOKEN`, `CLOUDFLARE_API_TOKEN`) or `DEPLOYER_TOKEN`. With `CI=true` deployer never prompts.

```bash
curl -sSL https://raw.githubusercontent.com/MayR-Labs/deployer-go/main/install.sh | INSTALL_DIR="$HOME/.local/bin" bash
deployer deploy production
```

See [docs/ci.md](docs/ci.md).

---

## 📖 Commands

| Command | What it does |
| :-- | :-- |
| `deployer init` | Create `deployer.json` and its first configuration |
| `deployer add` (`configure`) | Add another configuration |
| `deployer deploy [config]` | Build and deploy |
| `deployer list` | Configurations, their targets and the token each uses here |
| `deployer whoami [config]` | Who owns the token a configuration deploys with |
| `deployer doctor` | Check config, CLIs, tokens, platform files and CI |
| `deployer open [config]` | Open the live site (`--dashboard` for the platform page) |
| `deployer rollback [config]` | Put an earlier production deploy back live |
| `deployer promote [config] [deploy]` | Make a preview the production deploy, no rebuild |
| `deployer env pull` / `push` | Sync environment variables with a `.env.local` file |
| `deployer ci` | Write a GitHub, GitLab or Bitbucket deploy pipeline and set its secrets |
| `deployer default <config>` | Set the default configuration |
| `deployer remove <config>` | Remove a configuration (the site stays) |
| `deployer tokens …` | `list`, `add`, `use`, `rotate`, `remove`, `password` |
| `deployer unlock` / `lock` / `status` | Unlock cache for this terminal |

Full reference: [docs/commands.md](docs/commands.md).

---

## 🔐 Security

- Tokens are encrypted with a random store key; the store key is wrapped by your password through Argon2id (64 MiB, t=3, p=4). Each token is bound to its ID, so swapping ciphertexts inside the file fails to decrypt.
- `deployer.json` holds no secrets; `tokens.json` is written with `0600` permissions.
- Unlocks are cached by a background agent only for the terminal session you typed the password in. Processes without a terminal (AI agents, editors, background jobs) always get "locked".
- Tokens are passed to the platform CLIs through their environment, never on the command line.

Details and threat model: [docs/security.md](docs/security.md).

---

## 🛠️ Development

```bash
go build ./...
go test -race ./...
gofmt -l . && go vet ./...
```

`DEPLOYER_HOME` points the token store somewhere else, and `DEPLOYER_NETLIFY_API_URL`, `DEPLOYER_VERCEL_API_URL` and `DEPLOYER_CLOUDFLARE_API_URL` point the API clients at a fake API, which is handy for end-to-end tests. See [.github/copilot-instructions.md](.github/copilot-instructions.md) for the architecture and rules.

---

MIT © [MayR Labs](https://mlabs.ng)
