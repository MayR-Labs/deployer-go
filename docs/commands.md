# Command reference

Global flags: `--non-interactive` (never prompt; on automatically when `CI=true`),
`--no-cache` (don't use or update the cached unlock).

Status output goes to stderr; stdout carries only `--json` results.

## Setup

### `deployer init`

Creates `deployer.json` in the current directory with a first configuration.
Fails if one already exists (use `add`).

Steps: platform (Netlify, Vercel or Cloudflare) → the platform's CLI (netlify-cli, vercel or wrangler): if it isn't one of the project's
dependencies, choose to add it as a dev dependency (with the project's package
manager), install it globally (`npm install --global <cli>`), keep an
existing global one, or skip → configuration name (default `production`) and
description → token (saved or new; a new one is verified and its owner shown) →
create or link a site or project → build settings (per platform, see
[platforms.md](platforms.md)) and production branch → `netlify.toml` if missing (Netlify) → save the token (creating the token
store with a password and hint the first time) → in a git repository, commit,
stage or leave the files setup created or changed (`deployer.json`,
`netlify.toml`, `.gitignore`, `package.json` and the lockfile). Committing
includes only those files, whatever else is staged.

### `deployer add` (alias `configure`)

Adds a configuration to the nearest `deployer.json` (searching parent directories),
or creates one here. Same steps as `init`.

For a non-production name (anything but production/prod/live/main/default), site
name suggestions get the name as a suffix and the production branch defaults to it,
e.g. `staging` → `mayrlabs-squish-staging`, deployed to production from `staging`.

### `deployer default <configuration>`

Sets the configuration `deploy` uses when none is named.

### `deployer remove <configuration>` (alias `rm`)

Removes it from `deployer.json` and forgets its token binding. The site on the
platform is not deleted.

## Deploying

### `deployer deploy [configuration] [-- platform CLI args]`

| Flag | Meaning |
| :-- | :-- |
| `--prod` | deploy to production |
| `--preview` | make a preview deploy |
| `--alias <name>` | preview alias (default `pr-<n>` in a PR, else the branch) |
| `-m, --message <text>` | deploy message (default: asks, suggesting the last commit subject; PR title in CI) |
| `-P, --prompt-for-token` | type a token now; not saved |
| `-y, --yes` | ask nothing: deploy as is (uncommitted changes included) with the default message |
| `--json` | print the result as JSON on stdout |
| `--no-skip` | deploy even when this commit was already deployed to production ([details](ci.md#deploying-locally-and-in-ci)) |

Locally, in a git repository, deploy first lists uncommitted changes and offers
to commit them all (asking for a commit message), deploy without committing, or
cancel. If the commit was already deployed to production, it asks whether to
deploy it again. It then asks for the deploy message. None of this is asked in
CI or with `--yes`.

A production deploy tags its commit `deployer-<configuration>-<commit>` and
pushes the tag ([details](ci.md#deploying-locally-and-in-ci)).

### `deployer whoami [configuration]`

Resolves the token exactly as `deploy` would and shows who owns it. `-P` checks a
token you type instead.

### `deployer list` (alias `ls`)

Configurations, their targets, production mode and the token each uses on this
machine. ★ marks the default.

### `deployer config validate [path]`

Checks `deployer.json` (here or in a parent directory, or at `path`): known
keys only, valid IDs and names, and the settings each platform needs. Warns
when a configuration's platform CLI isn't installed, and exits non-zero when
the file is invalid. `--fix` adds the `"$schema"` key for editor completion.

### `deployer config schema`

Prints the URL of the JSON Schema for `deployer.json`.

## CI

### `deployer ci`

A menu for everything CI: write a pipeline for GitHub Actions, GitLab CI or
Bitbucket Pipelines (the repository's host is suggested), then set the secrets
it reads. Each piece is also a subcommand.

### `deployer ci github|gitlab|bitbucket [configuration...]`

Writes `.github/workflows/deploy.yml`, `.gitlab-ci.yml` or
`bitbucket-pipelines.yml` at the repository root: production deploys on pushes
to the configurations' production branches, previews on pull/merge requests.
It sets up Node for the project's package manager and installs from the
lockfile. GitHub uses the Deployer action; GitLab and Bitbucket run a `node`
image (the major version from `.nvmrc`), install deployer with `install.sh`
and run `deployer deploy`. Projects below the repository root are handled.

With no configuration named, it deploys every configuration (it asks first
when there are several), so one pipeline can deploy to several platforms.
Each deploy reads a secret named after the platform's variable
(`NETLIFY_AUTH_TOKEN`, `VERCEL_TOKEN`, `CLOUDFLARE_API_TOKEN`). When two
configurations on one platform use different saved tokens, each gets its own:
`<VARIABLE>_<CONFIGURATION>`, e.g. `NETLIFY_AUTH_TOKEN_STAGING`.

| Flag | |
| :-- | :-- |
| `--stdout` | print the pipeline instead of writing it |
| `-o, --output <file>` | write somewhere else |
| `--force` | overwrite an existing file (otherwise it asks; in CI it fails) |
| `--action-ref <tag>` | GitHub only: action version to pin (default: this binary's release) |

GitLab CI and Bitbucket Pipelines are detected at deploy time (branch,
merge/pull request number and title, commit), like GitHub Actions.

### `deployer ci secrets [configuration...]`

For each secret the pipeline reads, choose a saved token or paste a new one
(verified with the platform), and it is stored as a CI secret: with `gh secret
set` on GitHub and `glab variable set --masked` on GitLab. The value goes on
stdin, never on a command line or in output. Bitbucket has no CLI for this, so
it says where to add the secured variable. `--provider github|gitlab|bitbucket`
overrides the host read from the `origin` remote.

## Releases

### `deployer rollback [configuration]`

Lists the configuration's last 10 production deploys, newest first, with ID,
age and message, and marks the live one. It makes the one you pick live again
without rebuilding. The default choice is the deploy before the live one.

- Netlify publishes the chosen deploy again.
- Vercel points the production domains back at it. Until you promote a
  deploy (`deployer promote`), Vercel stops making new production deploys
  live.
- Cloudflare Pages rolls back to the chosen production deployment.
- Workers lists past deployments and creates a new deployment with the
  chosen one's version split. `--to` also takes a version ID, which then gets
  100% of traffic. If secrets or bindings changed since then, Cloudflare may
  refuse the rollback. Use `wrangler rollback` in that case.

`--to <deploy-id>` skips the menu and accepts a full ID, a 6+ character
prefix or the deploy URL. `--yes` skips the confirmation. In CI or with
`--non-interactive`, pass both. `-P` asks for a token you type now instead of
the saved one.

### `deployer promote [configuration] [deploy-id-or-url]`

Makes a preview deploy the production one. If you name no deploy, it lists
the 10 most recent previews to choose from. `--yes` skips the confirmation,
and in CI you must name the deploy and pass `--yes`.

- Netlify publishes the deploy as is. It accepts a deploy ID or a permalink
  such as `https://<deploy-id>--site.netlify.app`.
- On Vercel, a deployment built for production (for example, one made while
  a rollback was in effect) is promoted without a rebuild. Vercel can't
  promote a preview as is, so the preview is rebuilt with the production
  environment, and deployer prints the new build's URL. It accepts IDs and
  deployment or alias URLs.
- Workers promotes a version uploaded with `wrangler versions upload` by
  sending 100% of traffic to it.
- Cloudflare Pages has no API to promote a preview. Deploy that branch to
  production instead, with `deployer deploy --prod` from it or by merging it
  into the production branch.

## Environment

### `deployer env pull [configuration]`

Reads the configuration's environment variables from the platform and writes
them to a dotenv file: `.env.local` next to `deployer.json`, or `-o <file>`.
`--environment` (`-e`) picks `production` (default), `preview` or
`development` where the platform has them: Netlify and Vercel have all three
(Netlify's are its production, deploy-preview and dev contexts), Cloudflare
Pages has production and preview, and a Worker has one set of variables.

Asks before overwriting an existing file (`--force` skips; in CI it fails
instead). The file is written with owner-only permissions and added to
`.gitignore` when git doesn't already ignore it. It holds secrets: don't
commit or share it.

Values the platform won't return are written as commented-out keys, so you
can see what exists:

- Cloudflare: secret values (Worker secrets and Pages secret variables).
  A Worker's plain-text vars are pulled.
- Netlify: secret values, except in the dev context.
- Vercel: sensitive variables. Encrypted variables are decrypted.

Branch-specific and custom-environment variables on Vercel are left out.
`-P` asks for a token now instead of the saved one.

### `deployer env push [configuration]`

Sets the platform's variables from a dotenv file (`.env.local` next to
`deployer.json`, or `-f <file>`) for one `--environment` (default
`production`). It lists the keys it will add or update (never the values)
and asks first; `--yes` skips the question and is needed in CI.

Variables that aren't in the file are left alone. `--prune` deletes them
from that environment too, after a separate confirmation (also skipped by
`--yes`). Changes apply from the next deploy.

How each platform stores them:

- Netlify: sets the value for that context only, creating a site variable
  when there isn't one. `--prune` removes only values set for that context,
  not ones shared through "all contexts".
- Vercel: updates the variable for that target. A variable shared with other
  targets is split, so the other targets keep their value. New variables
  are `encrypted`.
- Cloudflare Workers: every variable is set as a secret. `--prune` deletes
  secrets only; plain vars live in your wrangler config.
- Cloudflare Pages: existing variables keep their type, and new ones are
  stored as secrets.

The file format: `KEY=value` lines, `#` comments, an optional `export `,
and single-, double- or backtick-quoted values (double quotes understand
`\n`, `\"`, `\\` and `\$`). `$VAR` references are not expanded.

```sh
deployer env pull
deployer env pull staging -e preview -o .env.preview.local
deployer env push --prune
deployer env push production --yes          # CI
```

## Checking and opening

### `deployer doctor [configuration...]`

Checks everything a deploy needs and exits non-zero when a deploy would fail:
`deployer.json` is valid; per configuration, the platform CLI is installed in
the project, a token is available here and works (`--no-verify` skips the API
call), and the platform's files are in place (wrangler config whose name
matches the Worker, OpenNext package and config, `.gitignore` entries for
`.wrangler`, `.open-next`, `.vercel`, `.netlify`); and whether a CI pipeline
runs deployer.

### `deployer open [configuration]`

Opens the configuration's production site in the browser. The URL comes from
the platform when a token is available here (custom domains included),
otherwise the default `*.netlify.app`, `*.vercel.app` or `*.pages.dev`
address. `-d, --dashboard` opens the platform's dashboard page instead;
`--print` prints the URL.

## Tokens

| Command | Meaning |
| :-- | :-- |
| `deployer tokens list` | labels, platform, owner, how many configurations use each (no password) |
| `deployer tokens add` | verify and save a token |
| `deployer tokens use <configuration> <token>` | make a configuration use a saved token here |
| `deployer tokens rotate <token>` | replace a token's value; configurations follow |
| `deployer tokens remove <token>` | delete it (revoke it on the platform too) |
| `deployer tokens password` | change the store password and hint |

Tokens are named by label or ID.

## Unlock cache

| Command | Meaning |
| :-- | :-- |
| `deployer unlock [--ttl 1h]` | ask for the password now and cache it for this terminal |
| `deployer lock [--all]` | forget it in this terminal (or everywhere) |
| `deployer status` | token store, unlock state, current project |

## Environment variables

| Variable | Meaning |
| :-- | :-- |
| `NETLIFY_AUTH_TOKEN`, `VERCEL_TOKEN`, `CLOUDFLARE_API_TOKEN` | token to deploy with on that platform (takes priority over saved tokens) |
| `DEPLOYER_TOKEN` | token for any platform (used by the GitHub Action; the platform's own variable wins) |
| `CI` | `true` turns prompts off |
| `DEPLOYER_HOME` | token store directory |
| `DEPLOYER_PASSWORD` | store password for scripts (prefer the platform's token variable in CI) |
| `DEPLOYER_TTL` | how long an unlock lasts (default `15m`, max `12h`) |
| `DEPLOYER_NETLIFY_API_URL`, `DEPLOYER_VERCEL_API_URL`, `DEPLOYER_CLOUDFLARE_API_URL` | API roots (tests) |
