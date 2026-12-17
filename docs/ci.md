# Deploying from CI

In CI deployer reads the token from `NETLIFY_AUTH_TOKEN` and never prompts
(`CI=true` is set by GitHub Actions, GitLab and most others). The site ID comes
from `deployer.json`, so no `NETLIFY_SITE_ID` secret is needed.

## GitHub Actions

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
      - name: Install deployer
        run: curl -sSL https://raw.githubusercontent.com/MayR-Labs/deployer-go/main/install.sh | INSTALL_DIR="$HOME/.local/bin" bash
      - name: Deploy
        id: deploy
        run: deployer deploy production
        env:
          NETLIFY_AUTH_TOKEN: ${{ secrets.NETLIFY_AUTH_TOKEN }}
      - run: echo "Deployed to ${{ steps.deploy.outputs.url }}"
```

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
      - run: deployer deploy production
      - run: deployer deploy staging --preview
```

Each configuration can use a different secret: set `NETLIFY_AUTH_TOKEN` per step.

## Differences from `ym-actions/netlify-deploy`

- Node setup, install and caching are ordinary workflow steps you control.
- Sticky PR comments aren't posted yet; the URL is in the step output and summary.
- The site is never created or guessed by name in CI: it was chosen during
  `deployer init` and is pinned in `deployer.json`.
