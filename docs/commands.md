# Command reference

Global flags: `--non-interactive` (never prompt; on automatically when `CI=true`),
`--no-cache` (don't use or update the cached unlock).

Status output goes to stderr; stdout carries only `--json` results.

## Setup

### `deployer init`

Creates `deployer.json` in the current directory with a first configuration.
Fails if one already exists (use `add`).

Steps: platform (Netlify) → configuration name (default `production`) and
description → token (saved or new; a new one is verified and its owner shown) →
create or link a site → build settings (let netlify-cli build, publish directory,
production branch) → `netlify.toml` if missing → save the token (creating the token
store with a password and hint the first time).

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

### `deployer deploy [configuration] [-- netlify args]`

| Flag | Meaning |
| :-- | :-- |
| `--prod` | deploy to production |
| `--preview` | make a preview deploy |
| `--alias <name>` | preview alias (default `pr-<n>` in a PR, else the branch) |
| `-m, --message <text>` | deploy message (default PR title or last commit subject) |
| `-P, --prompt-for-token` | type a token now; not saved |
| `-y, --yes` | don't ask before a local production deploy |
| `--json` | print the result as JSON on stdout |

### `deployer whoami [configuration]`

Resolves the token exactly as `deploy` would and shows who owns it. `-P` checks a
token you type instead.

### `deployer list` (alias `ls`)

Configurations, their targets, production mode and the token each uses on this
machine. ★ marks the default.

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
| `NETLIFY_AUTH_TOKEN` | token to deploy with (takes priority over saved tokens) |
| `CI` | `true` turns prompts off |
| `DEPLOYER_HOME` | token store directory |
| `DEPLOYER_PASSWORD` | store password for scripts (prefer `NETLIFY_AUTH_TOKEN` in CI) |
| `DEPLOYER_TTL` | how long an unlock lasts (default `15m`, max `12h`) |
| `DEPLOYER_NETLIFY_API_URL` | Netlify API root (tests) |
