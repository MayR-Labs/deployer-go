# Deploying from CI

In CI deployer reads the token from the platform's variable (`NETLIFY_AUTH_TOKEN`,
`VERCEL_TOKEN` or `CLOUDFLARE_API_TOKEN`) or `DEPLOYER_TOKEN`, and never prompts
(`CI=true` is set by GitHub Actions, GitLab and most others). The site ID comes
from `deployer.json`, so no site or project ID secrets are needed (no
`NETLIFY_SITE_ID`, `VERCEL_PROJECT_ID` or `CLOUDFLARE_ACCOUNT_ID`).

## GitHub Actions

`deployer ci` writes this workflow for you, set up for your package manager
and every configuration (several platforms in one workflow work), then sets
the secrets it reads from your saved tokens (see [commands.md](commands.md#ci)).

Use the Deployer action (`action.yml` in this repository). It installs the
release binary for the runner, verifies its checksum and build provenance, adds
`deployer` to `PATH` and deploys:

```yaml
name: Deploy
on:
  push:
    branches: [main]
  pull_request:

# One deploy at a time per branch (migrations run during builds)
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
        with:
          node-version-file: .nvmrc
          cache: pnpm
      - run: pnpm install --frozen-lockfile
      - name: Deploy
        id: deploy
        uses: MayR-Labs/deployer-go@v0.6.0
        with:
          auth-token: ${{ secrets.NETLIFY_AUTH_TOKEN }}
          configuration: production
      - run: echo "Deployed to ${{ steps.deploy.outputs.url }}"
```

Pin the action to a release tag: the binary installed is the one with the same
tag (override with `version:`). To only install it (`deployer` on `PATH`, no
deploy), use `command: install`.

What happens:

| Event | Result |
| :-- | :-- |
| push to the configuration's `productionBranch` | production deploy |
| push to another branch | preview with the branch name as alias |
| pull request | preview with alias `pr-<number>`, message = PR title |

### Step outputs

`url` (production URL, or the preview URL), `deploy-url`, `permalink`, `deploy-id`,
`logs-url`, `site-id`, `site-name`, `production` (`true`/`false`). A job summary
with the URL, permalink, log and commit is added too.

### Several configurations

```yaml
      - uses: MayR-Labs/deployer-go@v0.6.0
        with:
          auth-token: ${{ secrets.NETLIFY_AUTH_TOKEN }}
          configuration: production
      - uses: MayR-Labs/deployer-go@v0.6.0
        with:
          auth-token: ${{ secrets.NETLIFY_STAGING_TOKEN }}
          configuration: staging
          production: false
```

## Deploying locally and in CI

If you run `deployer deploy` on your machine and then push, CI would deploy
the same commit again. It doesn't: every deploy made from a clean tree (no
uncommitted changes) carries a `deployer:<commit>` marker in its deploy
message. Before a production deploy in CI, deployer reads the live production
deploy from the platform, and when it carries this commit's marker it skips
the build and deploy, and sets the `skipped` output to `true`.

Deploys with uncommitted changes get no marker, so CI always deploys after
them. Pass `--no-skip` (in the action: `args: --no-skip`) to always deploy.

## Differences from `ym-actions/netlify-deploy`

- Node setup, install and caching are ordinary workflow steps you control.
- The site comes from `deployer.json`, so no `NETLIFY_SITE_ID` secret is needed.
- Sticky PR comments aren't posted yet; the URL is in the step output and summary.
- The site is never created or guessed by name in CI: it was chosen during
  `deployer init` and is pinned in `deployer.json`.

## Other CI systems

`deployer ci gitlab` and `deployer ci bitbucket` write a `.gitlab-ci.yml` or
`bitbucket-pipelines.yml` that does the same; deployer reads the branch and
merge/pull request from GitLab's and Bitbucket's variables. Elsewhere, install
the binary and run deployer with the token in the platform's variable
(or `DEPLOYER_TOKEN`, which works for any platform):

```bash
curl -sSL https://raw.githubusercontent.com/MayR-Labs/deployer-go/main/install.sh | INSTALL_DIR="$HOME/.local/bin" bash
deployer deploy production
```

## Vercel and Cloudflare

The action and the command are the same; only the secret changes:

```yaml
      - uses: MayR-Labs/deployer-go@v0.6.0
        with:
          auth-token: ${{ secrets.VERCEL_TOKEN }}         # or secrets.CLOUDFLARE_API_TOKEN
          configuration: production
```

- A Cloudflare token needs **Account Settings: Read** plus **Cloudflare Pages: Edit**
  (Pages) or **Workers Scripts: Edit** (Workers).
- A Vercel token scoped to the project's team is enough.
