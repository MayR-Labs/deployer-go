# Platforms

Deployer works the same way on every platform: it checks the token and shows who
owns it, creates or links the site or project through the platform's API, saves
the choice in `deployer.json`, and deploys with the platform's own CLI from the
project's `node_modules`.

| | Netlify | Vercel | Cloudflare |
| :-- | :-- | :-- | :-- |
| CLI | `netlify-cli` | `vercel` | `wrangler` (+ `@opennextjs/cloudflare` for Next.js) |
| Token variable | `NETLIFY_AUTH_TOKEN` | `VERCEL_TOKEN` | `CLOUDFLARE_API_TOKEN` |
| Create a token | [User settings → Applications](https://app.netlify.com/user/applications#personal-access-tokens) | [Account settings → Tokens](https://vercel.com/account/settings/tokens) | [Profile → API Tokens](https://dash.cloudflare.com/profile/api-tokens) |
| Preview URL | `<alias>--<site>.netlify.app` | `<project>-<alias>.vercel.app` | Pages: `<alias>.<project>.pages.dev` · Workers: `<alias>-<worker>.<subdomain>.workers.dev` |
| Git ignored | `.netlify` | `.vercel` | `.wrangler` |

`DEPLOYER_TOKEN` works for any platform (the GitHub Action sets it); the
platform's own variable wins when both are set.

## Netlify

```json
"platform": "netlify",
"netlify": {
  "team": "mlabs",
  "site": { "id": "3f1c...", "name": "mlabs-squish" },
  "build": { "netlifyBuild": true, "publishDir": ".next" },
  "deploy": { "production": "auto", "productionBranch": "main" }
}
```

Deploys run `netlify deploy --site <id> --json [--build] [--prod | --alias <alias>]`.
`netlify.toml` is created at setup if missing (never overwritten).

## Vercel

```json
"platform": "vercel",
"vercel": {
  "team": "mlabs",
  "orgId": "team_...",
  "project": { "id": "prj_...", "name": "mlabs-squish" },
  "build": { "prebuilt": false },
  "deploy": { "production": "auto", "productionBranch": "main" }
}
```

- **Remote build** (`prebuilt: false`, the default): `vercel deploy --json [--prod]`
  uploads the source and Vercel builds it, as a git deploy would.
- **Local build** (`prebuilt: true`): `vercel pull --yes --environment=…`, then
  `vercel build [--prod]`, then `vercel deploy --prebuilt`. The build runs on your
  machine or CI runner with the project's env vars pulled from Vercel.
- The project is targeted with `VERCEL_ORG_ID` / `VERCEL_PROJECT_ID`, so no
  `vercel link` and no `.vercel/project.json` are needed.
- Previews are aliased to `<project>-<alias>.vercel.app`. These names are global
  on Vercel: if one is taken, the deploy still succeeds on its generated URL.
- The deploy message is attached as `--meta deployMessage=…`; Vercel also reads the
  commit from git.

## Cloudflare

Setup asks for **Pages** or **Workers**. Next.js projects default to Workers
with OpenNext, which is Cloudflare's supported way to run Next.js. Cloudflare
also has vinext, a newer option still in beta, which deployer doesn't support yet.

### Pages

```json
"platform": "cloudflare",
"cloudflare": {
  "account": "MLabs",
  "accountId": "...",
  "product": "pages",
  "project": "mlabs-squish",
  "build": { "command": "pnpm build", "outputDir": "out" },
  "deploy": { "production": "auto", "productionBranch": "main" }
}
```

The build command runs, then
`wrangler pages deploy <outputDir> --project-name <project> --branch <branch> …`.
Cloudflare decides production by branch, so deployer sends the project's
production branch for production deploys and the alias (`pr-42`, the branch name)
for previews. New projects are created as Direct Upload projects through the API.

### Workers

```json
"cloudflare": {
  "accountId": "...",
  "product": "workers",
  "project": "mlabs-squish",
  "tool": "opennextjs-cloudflare",
  "build": { "command": "pnpm exec opennextjs-cloudflare build" },
  "deploy": { "production": "auto", "productionBranch": "main" }
}
```

- Production: `wrangler deploy --name <worker>` (or `opennextjs-cloudflare deploy`).
- Preview: `wrangler versions upload --name <worker> --preview-alias <alias>` (or
  `opennextjs-cloudflare upload --preview-alias <alias>`). This uploads a version
  without sending it traffic. Preview URLs need workers.dev or `preview_urls`
  enabled, and aren't available for Workers with Durable Objects.
- The Worker is created by its first deploy, and its script and assets come from
  your `wrangler.jsonc`. With OpenNext the Worker name comes from `wrangler.jsonc`,
  so keep it equal to `project`.

Token permissions: **Account Settings: Read**, plus **Cloudflare Pages: Edit** or
**Workers Scripts: Edit**. Add **User Details: Read** if you want setup to show
your email instead of the account name.
