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
| `--no-skip` | in CI, deploy even when this commit is already live in production ([details](ci.md#deploying-locally-and-in-ci)) |

Locally, in a git repository, deploy first lists uncommitted changes and offers
to commit them all (asking for a commit message), deploy without committing, or
cancel. It then asks for the deploy message. Neither question is asked in CI or
with `--yes`.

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
