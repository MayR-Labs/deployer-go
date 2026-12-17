# Security

## What is protected, and where

| Data | Location | Protection |
| :-- | :-- | :-- |
| Auth tokens | `tokens.json` in the user data directory | XChaCha20-Poly1305 under a random 256-bit store key |
| Store key | `tokens.json` (`wrapped_key`) | wrapped by a key derived from your password with Argon2id (64 MiB, t=3, p=4; parameters stored with the data so they can be raised later) |
| Password hint, token labels and owners, configuration → token bindings | `tokens.json` | plain text (metadata, so `tokens list` and `list` need no password) |
| Site IDs, team, build settings | `deployer.json` in the project | none needed: no secrets |

`tokens.json` is written atomically with `0600` permissions inside a `0700`
directory.

Each token's ciphertext is bound (as associated data) to the store ID, the token's
ID and its platform, so copying or swapping ciphertexts inside the file makes
decryption fail. A check value sealed with the store key lets a cached key be
verified before use.

Changing the password rewraps the store key only; token ciphertexts don't change.

## The unlock cache

After you type the password, the store key is handed to a background agent over
a `0600` unix socket. The agent:

- serves the key only to processes of the same user (checked with the socket's
  peer credentials, not anything the client claims);
- binds each unlock to the caller's controlling terminal **and session ID**, so
  other terminals, and a new terminal that happens to reuse the same tty device,
  are not unlocked;
- refuses to cache or serve keys for processes with no terminal (AI coding agents,
  editors, background jobs);
- wipes keys when they expire (15 minutes by default) and exits when idle.

On Windows there is no agent: every command asks for the password.

## Tokens in use

- Tokens are passed to the platform CLIs in their environment (`NETLIFY_AUTH_TOKEN`,
  `VERCEL_TOKEN`, `CLOUDFLARE_API_TOKEN`), never as command-line arguments, which
  other users can see in the process list.
- Inherited target variables are replaced (`NETLIFY_SITE_ID`, `VERCEL_ORG_ID` /
  `VERCEL_PROJECT_ID`, `CLOUDFLARE_ACCOUNT_ID`), so a deploy never goes to a site
  or project other than the configuration's.
- `-P` tokens are used once and never written anywhere.

## Limits

- Anyone who can run code as you while the store is unlocked in your terminal can
  use the tokens. `deployer lock` ends the unlock early.
- Netlify personal access tokens can't be scoped to one site: a leaked token
  reaches every team you belong to. Vercel tokens can be scoped to a team, and
  Cloudflare API tokens to an account and permission set: prefer the narrowest. Prefer tokens with an expiry date, and rotate
  with `deployer tokens rotate`.
- `DEPLOYER_PASSWORD` exists for scripts. Putting it in a shell profile defeats the
  encryption; in CI, pass the platform token itself instead.
