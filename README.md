# 🚚 Deployer

**Deployer** sets up and runs deploys for your projects, from your terminal and from CI. It starts with **Netlify**: it creates or links the site, writes the config, and deploys with the project's own `netlify-cli`.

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

- **🧭 Guided setup**: checks your token and shows who owns it, suggests site names (`{team}-{project}`, `{owner}-{project}`, `{owner}-{repo}`, `{project}`, with `-staging`-style suffixes), and creates the site or links one you already have.
- **🔗 Links existing sites**: suggested names that already exist in your teams are found and offered, so moving a repo off the old GitHub action doesn't create a duplicate site.
- **🔒 Tokens never touch the project**: they're encrypted (Argon2id + XChaCha20-Poly1305) in your user data directory, behind one password with a hint. A token is saved once and reused by as many configurations as you like.
- **⏱️ Unlock once per terminal**: the password is cached for 15 minutes, only in the terminal you typed it in.
- **🤖 Same command in CI**: set `NETLIFY_AUTH_TOKEN` and run `deployer deploy`. Pull requests get `pr-<n>` preview aliases, and GitHub step outputs and a job summary are written.
- **📦 Your netlify-cli, your build**: deploys run the project's own `node_modules/.bin/netlify`, so `netlify.toml`, build plugins and the Next.js runtime behave exactly as on Netlify.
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
# 1. In your project (add netlify-cli to it if it isn't there yet)
cd squish-nextjs
pnpm add -D netlify-cli

# 2. Set up the first configuration
deployer init
#   Configuration name [production]:
#   🔑 Netlify auth token:            (create one at app.netlify.com → User settings → Applications)
#   ✅ Token belongs to Ada Lovelace <ada@mayrlabs.com>
#   🔎 Found an existing site named mayrlabs-squish (team MayR Labs)
#   Netlify site › 2) Link an existing site
#   ...
#   🔑 New password / 💡 Password hint     (first time only: protects your token store)

# 3. Commit deployer.json (and netlify.toml if it was created)
git add deployer.json netlify.toml && git commit -m "Set up deployer"

# 4. Deploy
deployer deploy             # production from main (asks first), preview elsewhere
deployer deploy --preview   # always a preview
```

Add more targets with `deployer add` (for example `staging`, which suggests `mayrlabs-squish-staging`).

---

## 🔧 Installation

```bash
curl -sSL https://raw.githubusercontent.com/MayR-Labs/deployer-go/main/install.sh | bash
```

The script detects your OS and CPU, downloads the latest release, verifies its SHA-256 checksum and installs it to `/usr/local/bin`. Set `INSTALL_DIR` to install somewhere else. Binaries are also on the [Releases](https://github.com/MayR-Labs/deployer-go/releases) page, with build provenance you can check:

```bash
gh attestation verify deployer-darwin-arm64 --repo MayR-Labs/deployer-go
```

Or build from source (Go 1.26+):

```bash
git clone https://github.com/MayR-Labs/deployer-go && cd deployer-go
go build -o deployer . && sudo mv deployer /usr/local/bin/
```

---

## 🧠 How It Works

| What | Where | Committed? |
| :-- | :-- | :-- |
| Configurations (site, team, build, production branch) | `deployer.json` in the project | ✅ yes |
| Netlify build settings | `netlify.toml` (created if missing, never overwritten) | ✅ yes |
| Encrypted tokens, and which token each configuration uses on this machine | `tokens.json` in your user data directory¹ | ❌ never in a project |
| Cached unlock | the deployer agent's memory, per terminal | ❌ |

¹ `~/Library/Application Support/deployer` on macOS, `~/.config/deployer` on Linux, `%AppData%\deployer` on Windows. Override with `DEPLOYER_HOME`.

Configurations are keyed by a ULID, so the token store can remember "this configuration uses that token" across all your projects without putting anything machine-specific in `deployer.json`. A teammate who clones the repo is simply asked which token to use the first time they deploy.

---

## 🚢 Deploying

```bash
deployer deploy [configuration] [flags] [-- extra netlify deploy args]
```

**Which configuration**: the one you name (by name or ID), else the default (`deployer default <name>`), else the only one, else you're asked.

**Production or preview**: `--prod` / `--preview` decide. Otherwise the configuration's `deploy.production` mode does:

| Mode | Behaviour |
| :-- | :-- |
| `auto` (default) | production when deploying `productionBranch`; a preview elsewhere. Pull requests always preview. |
| `always` | every deploy goes to production |
| `never` | previews only |

Local production deploys ask before going ahead (skip with `--yes`). Previews get an alias: `--alias`, else `pr-<number>` in a pull request, else the branch name (`<alias>--<site>.netlify.app`).

**How**: deployer runs `netlify deploy --site <id> --json [--prod|--alias …] [--build] …` with the project's own netlify-cli (found in `node_modules/.bin`, walking up to the repo root for monorepos; a global one is used with a warning). The deploy message defaults to the PR title or the last commit subject.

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
2. `NETLIFY_AUTH_TOKEN`, if set (CI)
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

Add `NETLIFY_AUTH_TOKEN` as a repository secret and run deployer. A drop-in replacement for the `ym-actions/netlify-deploy` workflow:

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
      contents: read
    steps:
      - uses: actions/checkout@v4
      - uses: pnpm/action-setup@v4
      - uses: actions/setup-node@v5
        with: { node-version-file: .nvmrc, cache: pnpm }
      - run: pnpm install --frozen-lockfile
      - run: curl -sSL https://raw.githubusercontent.com/MayR-Labs/deployer-go/main/install.sh | INSTALL_DIR="$HOME/.local/bin" bash
      - run: deployer deploy production
        env:
          NETLIFY_AUTH_TOKEN: ${{ secrets.NETLIFY_AUTH_TOKEN }}
```

With `CI=true` deployer never prompts. On GitHub Actions it writes the step outputs `url`, `deploy-url`, `permalink`, `deploy-id`, `logs-url`, `site-id`, `site-name` and `production`, plus a job summary. See [docs/ci.md](docs/ci.md).

---

## 📖 Commands

| Command | What it does |
| :-- | :-- |
| `deployer init` | Create `deployer.json` and its first configuration |
| `deployer add` (`configure`) | Add another configuration |
| `deployer deploy [config]` | Build and deploy |
| `deployer list` | Configurations, their targets and the token each uses here |
| `deployer whoami [config]` | Who owns the token a configuration deploys with |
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
- Tokens are passed to netlify-cli through its environment, never on the command line.

Details and threat model: [docs/security.md](docs/security.md).

---

## 🛠️ Development

```bash
go build ./...
go test -race ./...
gofmt -l . && go vet ./...
```

`DEPLOYER_HOME` points the token store somewhere else, and `DEPLOYER_NETLIFY_API_URL` points the Netlify client at a fake API, which is handy for end-to-end tests. See [.github/copilot-instructions.md](.github/copilot-instructions.md) for the architecture and rules.

---

MIT © [MayR Labs](https://mayrlabs.com)
