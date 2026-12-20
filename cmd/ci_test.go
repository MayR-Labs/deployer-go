package cmd

import (
	"strings"
	"testing"

	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/project"
)

func testPlan(t *testing.T, workDir string, entries ...config.Entry) *ciPlan {
	secrets := ciSecretNames(entries, nil)
	return &ciPlan{
		Entries:   entries,
		Secrets:   secrets,
		Project:   project.Info{Dir: t.TempDir(), HasPackageJSON: true, PackageManager: "pnpm"},
		WorkDir:   workDir,
		NodeFile:  ".nvmrc",
		NodeMajor: "22",
		ActionRef: "v1.2.3",
	}
}

func cfEntry(name, branch string) config.Entry {
	return config.Entry{ID: strings.ToUpper(name), Configuration: &config.Configuration{Name: name, Platform: config.PlatformCloudflare,
		Cloudflare: &config.Cloudflare{Deploy: config.Deploy{ProductionBranch: branch}}}}
}

func nlEntry(name string) config.Entry {
	return config.Entry{ID: strings.ToUpper(name), Configuration: &config.Configuration{Name: name, Platform: config.PlatformNetlify,
		Netlify: &config.Netlify{}}}
}

func mustContain(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestGithubWorkflow(t *testing.T) {
	got := githubWorkflow(testPlan(t, ".", cfEntry("production", "trunk"), nlEntry("docs")))
	mustContain(t, got,
		"branches: [main, trunk]",
		"uses: pnpm/action-setup@v4",
		"node-version-file: .nvmrc",
		"run: pnpm install --frozen-lockfile",
		"uses: MayR-Labs/deployer-go@v1.2.3",
		"auth-token: ${{ secrets.CLOUDFLARE_API_TOKEN }}",
		"auth-token: ${{ secrets.NETLIFY_AUTH_TOKEN }}",
		"configuration: production",
		"id: docs",
	)
	if strings.Contains(got, "working-directory") {
		t.Errorf("root project needs no working-directory:\n%s", got)
	}
}

func TestGitlabAndBitbucket(t *testing.T) {
	pl := testPlan(t, "apps/web", cfEntry("production", "main"))
	gl := gitlabPipeline(pl)
	mustContain(t, gl, "image: node:22", `$CI_COMMIT_BRANCH == "main"`, "merge_request_event",
		"- cd apps/web", "- corepack enable", "- deployer deploy production --non-interactive")
	bb := bitbucketPipeline(pl)
	mustContain(t, bb, "image: node:22", "    main:\n      - step: *deploy", "'**':", "install.sh")
}

func TestCISecretNamesShareUnlessTokensDiffer(t *testing.T) {
	a, b := cfEntry("production", "main"), cfEntry("staging", "main")
	names := ciSecretNames([]config.Entry{a, b}, nil)
	if names[a.ID] != "CLOUDFLARE_API_TOKEN" || names[b.ID] != "CLOUDFLARE_API_TOKEN" {
		t.Fatalf("unbound configurations should share the platform secret: %v", names)
	}
	// A token-specific name is passed to deployer through the platform variable
	pl := testPlan(t, ".", a)
	pl.Secrets[a.ID] = "CLOUDFLARE_API_TOKEN_PRODUCTION"
	mustContain(t, strings.Join(shellSteps(pl), "\n"), `CLOUDFLARE_API_TOKEN="$CLOUDFLARE_API_TOKEN_PRODUCTION" deployer deploy production`)
}

func TestStepIDAndYAMLString(t *testing.T) {
	if got := stepID("My Staging!"); got != "my-staging" {
		t.Errorf("stepID = %q", got)
	}
	if got := stepID("2nd"); got != "deploy-2nd" {
		t.Errorf("stepID = %q", got)
	}
	if got := yamlString("yes"); got != "'yes'" {
		t.Errorf("yamlString(yes) = %s", got)
	}
	if got := yamlString("staging"); got != "staging" {
		t.Errorf("yamlString(staging) = %s", got)
	}
	if got := secretSuffix("my staging-2"); got != "MY_STAGING_2" {
		t.Errorf("secretSuffix = %s", got)
	}
}
