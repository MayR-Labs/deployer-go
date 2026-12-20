package cmd

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/MayR-Labs/deployer-go/internal/project"
	"github.com/MayR-Labs/deployer-go/internal/utils"
)

// openNextPackage is Cloudflare's Next.js adapter
const openNextPackage = "@opennextjs/cloudflare"

// openNextOutput is where opennextjs-cloudflare build writes the Worker
const openNextOutput = ".open-next"

// setupOpenNext prepares a Next.js app for Workers the way OpenNext's
// get-started guide does: it installs @opennextjs/cloudflare, writes
// wrangler.jsonc and open-next.config.ts when they're missing, and
// gitignores the build output. Each step asks first; a declined or failed
// step leaves a hint and setup continues.
func setupOpenNext(cc *configureContext, worker string) error {
	dir := cc.File.Dir
	pm := cc.Project.PackageManager

	if project.HasDependency(dir, openNextPackage) {
		success("%s is in this project", openNextPackage)
	} else {
		install := project.InstallArgs(pm, openNextPackage+"@latest")
		ok, err := confirmDefault(fmt.Sprintf("Next.js on Workers needs %s. Install it now (%s)?", openNextPackage, strings.Join(install, " ")), true)
		if err != nil {
			return err
		}
		if ok {
			info("$ %s", strings.Join(install, " "))
			out, err := project.RunCapture(dir, install)
			if err != nil && pm == "pnpm" {
				err = approveIgnoredBuilds(dir, out, err)
			}
			if err != nil {
				warn("%v. Install it later with `%s`; setup continues.", err, strings.Join(install, " "))
			} else {
				cc.Touched = append(cc.Touched, lockfiles...)
				success("Installed %s", openNextPackage)
			}
		} else {
			warn("Deploys need %s: run `%s` (https://opennext.js.org/cloudflare/get-started)", openNextPackage, strings.Join(install, " "))
		}
	}

	if hasWranglerConfig(dir) {
		info("Using your wrangler config: OpenNext deploys the Worker it names, so make sure that's %q", worker)
	} else {
		ok, err := confirmDefault(fmt.Sprintf("No wrangler config found. Create wrangler.jsonc for OpenNext (Worker %q)?", worker), true)
		if err != nil {
			return err
		}
		if ok {
			if err := writeNewFile(cc, "wrangler.jsonc", openNextWranglerConfig(worker, time.Now().UTC())); err != nil {
				warn("could not write wrangler.jsonc: %v", err)
			}
		} else {
			warn("OpenNext needs a wrangler.jsonc whose name is %q and main is %s/worker.js", worker, openNextOutput)
		}
	}

	if !hasOpenNextConfig(dir) {
		if err := writeNewFile(cc, "open-next.config.ts", openNextConfigTS); err != nil {
			warn("could not write open-next.config.ts: %v", err)
		}
	}

	if changed, err := ensureGitignored(dir, openNextOutput, "OpenNext build output"); err != nil {
		warn("could not update .gitignore: %v", err)
	} else if changed {
		cc.Touched = append(cc.Touched, ".gitignore")
	}
	return nil
}

// openNextWranglerConfig is the wrangler.jsonc from OpenNext's guide
func openNextWranglerConfig(worker string, now time.Time) string {
	return fmt.Sprintf(`{
  "$schema": "node_modules/wrangler/config-schema.json",
  "name": %q,
  "main": "%[3]s/worker.js",
  "compatibility_date": %[2]q,
  "compatibility_flags": ["nodejs_compat", "global_fetch_strictly_public"],
  "assets": {
    "directory": "%[3]s/assets",
    "binding": "ASSETS"
  },
  "services": [
    {
      "binding": "WORKER_SELF_REFERENCE",
      "service": %[1]q
    }
  ]
}
`, worker, now.Format("2006-01-02"), openNextOutput)
}

// openNextConfigTS is the minimal open-next.config.ts
const openNextConfigTS = `import { defineCloudflareConfig } from "@opennextjs/cloudflare";

export default defineCloudflareConfig();
`

func hasOpenNextConfig(dir string) bool {
	for _, n := range []string{"open-next.config.ts", "open-next.config.mts", "open-next.config.js", "open-next.config.mjs"} {
		if utils.FileExists(filepath.Join(dir, n)) {
			return true
		}
	}
	return false
}

// writeNewFile writes name in the project and records it for the commit offer
func writeNewFile(cc *configureContext, name, body string) error {
	if err := utils.WriteFileAtomic(filepath.Join(cc.File.Dir, name), []byte(body), 0o644); err != nil {
		return err
	}
	cc.Touched = append(cc.Touched, name)
	success("Created %s", name)
	return nil
}
