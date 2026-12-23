package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/project"
	"github.com/MayR-Labs/deployer-go/internal/tokenstore"
	"github.com/MayR-Labs/deployer-go/internal/utils"
)

// CI providers deployer writes pipelines for
const (
	providerGitHub    = "github"
	providerGitLab    = "gitlab"
	providerBitbucket = "bitbucket"
)

var providerNames = map[string]string{
	providerGitHub: "GitHub Actions", providerGitLab: "GitLab CI", providerBitbucket: "Bitbucket Pipelines",
}

var ciCmd = &cobra.Command{
	Use:   "ci",
	Short: "Set up CI deploys: pipeline files and secrets (interactive menu)",
	Long: `With no subcommand, a menu for everything CI: write a GitHub Actions,
GitLab CI or Bitbucket Pipelines deploy pipeline, and set the secrets it reads.

  deployer ci github      .github/workflows/deploy.yml
  deployer ci gitlab      .gitlab-ci.yml
  deployer ci bitbucket   bitbucket-pipelines.yml
  deployer ci secrets     set the token secrets the pipeline reads`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := requireInteractive("the CI menu"); err != nil {
			return fmt.Errorf("%w; run `deployer ci github|gitlab|bitbucket|secrets` instead", err)
		}
		f, err := config.Find(".")
		if err != nil {
			return err
		}
		detected := detectProvider(f.Dir)
		order := []string{providerGitHub, providerGitLab, providerBitbucket}
		var options []string
		def := 0
		for i, p := range order {
			label := "Write a " + providerNames[p] + " deploy pipeline"
			if p == detected {
				label += " (this repository's host)"
				def = i
			}
			options = append(options, label)
		}
		options = append(options, "Set the CI secrets (deploy tokens)")
		i, err := choose("What do you want to set up?", options, def)
		if err != nil {
			return err
		}
		if i == len(order) {
			return runCISecrets(f, nil, detected)
		}
		return runCIGenerate(f, nil, order[i])
	},
}

var (
	ciForce     bool
	ciStdout    bool
	ciOutput    string
	ciActionRef string
	ciProvider  string
)

func ciGenerateCmd(provider, file string) *cobra.Command {
	c := &cobra.Command{
		Use:   provider + " [configuration...]",
		Short: fmt.Sprintf("Write a %s pipeline (%s) that deploys this project", providerNames[provider], file),
		Long: fmt.Sprintf(`Writes %s at the repository root. It deploys on pushes to the
configurations' production branches (production deploys) and on pull/merge
requests (previews), with Node set up for the project's package manager.

With no configuration named it deploys every configuration (asking first when
there are several), so one pipeline can deploy to several platforms. Each
deploy reads its token from a secret: the platform's variable
(NETLIFY_AUTH_TOKEN, VERCEL_TOKEN or CLOUDFLARE_API_TOKEN), or
<VARIABLE>_<CONFIGURATION> when two configurations on one platform use
different tokens. Set them with `+"`deployer ci secrets`.", file),
		RunE: func(cmd *cobra.Command, args []string) error {
			f, err := config.Find(".")
			if err != nil {
				return err
			}
			return runCIGenerate(f, args, provider)
		},
	}
	c.Flags().BoolVar(&ciForce, "force", false, "overwrite an existing pipeline file")
	c.Flags().BoolVar(&ciStdout, "stdout", false, "print the pipeline instead of writing it")
	c.Flags().StringVarP(&ciOutput, "output", "o", "", "file to write (default "+file+" at the repository root)")
	if provider == providerGitHub {
		c.Flags().StringVar(&ciActionRef, "action-ref", "", "Deployer action version to pin (default: this binary's release)")
	}
	return c
}

var ciSecretsCmd = &cobra.Command{
	Use:   "secrets [configuration...]",
	Short: "Set the deploy token secrets your CI pipeline reads (GitHub, GitLab)",
	Long: `For each configuration, pick a saved token or paste a new one (it's
verified with the platform first), then store it as a CI secret under the name
the generated pipeline reads. GitHub uses the gh CLI and GitLab the glab CLI;
for Bitbucket it says where to add the secured variable. Values are passed on
stdin, never on a command line or in output.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		f, err := config.Find(".")
		if err != nil {
			return err
		}
		provider := ciProvider
		if provider == "" {
			provider = detectProvider(f.Dir)
		}
		return runCISecrets(f, args, provider)
	},
}

// ── Plan ────────────────────────────────────────────────────────────────────

// ciPlan is what every pipeline generator needs
type ciPlan struct {
	Entries   []config.Entry
	Secrets   map[string]string // configuration ID -> secret name
	Project   project.Info
	Root      string // repository root
	WorkDir   string // deployer.json's directory, relative to Root ("." at the root)
	NodeFile  string // .nvmrc or .node-version relative to Root, or ""
	NodeMajor string // Node version for container images, e.g. "22" or "lts"
	ActionRef string
}

func newCIPlan(f *config.File, refs []string) (*ciPlan, error) {
	entries, err := ciEntries(f, refs)
	if err != nil {
		return nil, err
	}
	dir := realPath(f.Dir)
	root := dir
	if top, err := project.Git(f.Dir, "rev-parse", "--show-toplevel"); err == nil && top != "" {
		root = realPath(top)
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || strings.HasPrefix(rel, "..") {
		rel = "."
	}
	s, _ := loadStore() // only bindings are read: no unlock needed
	pl := &ciPlan{
		Entries:  entries,
		Secrets:  ciSecretNames(entries, s),
		Project:  project.Inspect(f.Dir),
		Root:     root,
		WorkDir:  filepath.ToSlash(rel),
		NodeFile: nodeVersionFile(f.Dir, rel),
	}
	pl.NodeMajor = nodeImageVersion(f.Dir)
	pl.ActionRef = ciActionRef
	if pl.ActionRef == "" {
		pl.ActionRef = defaultActionRef()
	}
	return pl, nil
}

func (pl *ciPlan) inSubdir() bool { return pl.WorkDir != "." && pl.WorkDir != "" }

// ciEntries picks the configurations to deploy: those named, else all of
// them (interactively: all, or one)
func ciEntries(f *config.File, refs []string) ([]config.Entry, error) {
	var out []config.Entry
	for _, r := range refs {
		e, err := f.Lookup(r)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if len(out) > 0 {
		return out, nil
	}
	all := f.List()
	if len(all) == 0 {
		return nil, fmt.Errorf("no configurations yet; run `deployer add`")
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	if len(all) == 1 || requireInteractive("") != nil {
		return all, nil
	}
	names := make([]string, len(all))
	for i, e := range all {
		names[i] = e.Name
	}
	options := []string{fmt.Sprintf("All %d configurations (%s)", len(all), strings.Join(names, ", "))}
	for _, e := range all {
		options = append(options, fmt.Sprintf("Only %s  (%s)", e.Name, describe(e.Configuration)))
	}
	i, err := choose("Which configurations should CI deploy?", options, 0)
	if err != nil {
		return nil, err
	}
	if i == 0 {
		return all, nil
	}
	return []config.Entry{all[i-1]}, nil
}

// ciSecretNames gives each configuration the secret its token comes from:
// the platform's variable, shared by configurations on that platform unless
// they use different saved tokens, in which case each gets
// <VARIABLE>_<CONFIGURATION>
func ciSecretNames(entries []config.Entry, s *tokenstore.Store) map[string]string {
	tokensByPlatform := map[string]map[string]bool{}
	for _, e := range entries {
		tok := ""
		if s != nil {
			if b, ok := s.Bound(e.ID); ok {
				tok = b.ID
			}
		}
		if tokensByPlatform[e.Platform] == nil {
			tokensByPlatform[e.Platform] = map[string]bool{}
		}
		tokensByPlatform[e.Platform][tok] = true
	}
	out := map[string]string{}
	for _, e := range entries {
		name := tokenEnvFor(e.Platform)
		if len(tokensByPlatform[e.Platform]) > 1 {
			name += "_" + secretSuffix(e.Name)
		}
		out[e.ID] = name
	}
	return out
}

var nonSecretRe = regexp.MustCompile(`[^A-Z0-9]+`)

func secretSuffix(name string) string {
	return strings.Trim(nonSecretRe.ReplaceAllString(strings.ToUpper(name), "_"), "_")
}

// realPath resolves symlinks (macOS's /var is /private/var) so paths compare
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

var releaseVersionRe = regexp.MustCompile(`^v?\d+\.\d+\.\d+$`)

// defaultActionRef pins the action to this binary's release, or main for
// development builds
func defaultActionRef() string {
	if releaseVersionRe.MatchString(Version) {
		return "v" + strings.TrimPrefix(Version, "v")
	}
	return "main"
}

// nodeVersionFile finds .nvmrc or .node-version in the project, as a path
// relative to the repository root
func nodeVersionFile(dir, rel string) string {
	for _, n := range []string{".nvmrc", ".node-version"} {
		if utils.FileExists(filepath.Join(dir, n)) {
			return filepath.ToSlash(filepath.Join(rel, n))
		}
	}
	return ""
}

var nodeMajorRe = regexp.MustCompile(`^v?(\d+)`)

// nodeImageVersion is the node image tag for the project's Node version
func nodeImageVersion(dir string) string {
	for _, n := range []string{".nvmrc", ".node-version"} {
		if data, err := os.ReadFile(filepath.Join(dir, n)); err == nil {
			if m := nodeMajorRe.FindStringSubmatch(strings.TrimSpace(string(data))); m != nil {
				return m[1]
			}
		}
	}
	return "lts"
}

// detectProvider guesses the CI provider from the origin remote
func detectProvider(dir string) string {
	remote, _ := project.Git(dir, "remote", "get-url", "origin")
	switch {
	case strings.Contains(remote, "gitlab"):
		return providerGitLab
	case strings.Contains(remote, "bitbucket"):
		return providerBitbucket
	}
	return providerGitHub
}

// ── Generate ────────────────────────────────────────────────────────────────

func runCIGenerate(f *config.File, refs []string, provider string) error {
	pl, err := newCIPlan(f, refs)
	if err != nil {
		return err
	}
	var body, file string
	switch provider {
	case providerGitLab:
		body, file = gitlabPipeline(pl), ".gitlab-ci.yml"
	case providerBitbucket:
		body, file = bitbucketPipeline(pl), "bitbucket-pipelines.yml"
	default:
		body, file = githubWorkflow(pl), filepath.Join(".github", "workflows", "deploy.yml")
	}
	if ciStdout {
		fmt.Print(body)
		return nil
	}

	out := ciOutput
	if out == "" {
		out = filepath.Join(pl.Root, file)
	}
	if utils.FileExists(out) && !ciForce {
		if requireInteractive("") != nil {
			return fmt.Errorf("%s exists: pass --force to overwrite it, or --stdout to print the pipeline", out)
		}
		ok, err := confirmDefault(fmt.Sprintf("%s exists. Overwrite it?", out), false)
		if err != nil || !ok {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	if err := utils.WriteFileAtomic(out, []byte(body), 0o644); err != nil {
		return err
	}
	success("Wrote %s", out)

	secrets := uniqueSecrets(pl)
	plain("")
	info("It reads these secrets: %s", strings.Join(secrets, ", "))
	if provider == providerGitHub && !strings.HasPrefix(pl.ActionRef, "v") {
		warn("The action is pinned to %q: pin it to a release tag (e.g. @v0.4.0) with --action-ref", pl.ActionRef)
	}
	if requireInteractive("") != nil {
		plain("   Set them with: deployer ci secrets --provider %s", provider)
		return nil
	}
	if relOut, err := filepath.Rel(pl.Root, out); err == nil && !strings.HasPrefix(relOut, "..") {
		if err := offerCommitSetup(pl.Root, []string{relOut}, "deploy pipeline", providerNames[provider]); err != nil {
			return err
		}
	}
	ok, err := confirmDefault("Set the secrets now?", true)
	if err != nil || !ok {
		if err == nil {
			plain("   Later: deployer ci secrets --provider %s", provider)
		}
		return err
	}
	names := make([]string, len(pl.Entries))
	for i, e := range pl.Entries {
		names[i] = e.ID
	}
	return runCISecrets(f, names, provider)
}

func uniqueSecrets(pl *ciPlan) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range pl.Entries {
		if s := pl.Secrets[e.ID]; !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// productionBranches lists the configurations' production branches
func productionBranches(entries []config.Entry) []string {
	set := map[string]bool{}
	for _, e := range entries {
		set[e.DeploySettings().Branch()] = true
	}
	var out []string
	for b := range set {
		out = append(out, b)
	}
	sort.Strings(out)
	return out
}

// githubWorkflow renders .github/workflows/deploy.yml
func githubWorkflow(pl *ciPlan) string {
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }

	w("# Generated by `deployer ci github`: production deploys on pushes to the")
	w("# production branch, previews on pull requests. Edit freely.")
	w("name: Deploy")
	w("")
	w("on:")
	w("  push:")
	w("    branches: [%s]", strings.Join(productionBranches(pl.Entries), ", "))
	w("  pull_request:")
	w("  workflow_dispatch:")
	w("")
	w("# One deploy at a time per branch")
	w("concurrency:")
	w("  group: deploy-${{ github.ref }}")
	w("  cancel-in-progress: false")
	w("")
	w("jobs:")
	w("  deploy:")
	w("    runs-on: ubuntu-latest")
	w("    permissions:")
	w("      contents: write # to tag deployed commits; read works too, without tags")
	w("    steps:")
	w("      - uses: actions/checkout@v4")

	p := pl.Project
	if p.HasPackageJSON {
		pm := p.PackageManager
		switch pm {
		case "bun":
			w("      - uses: oven-sh/setup-bun@v2")
		case "pnpm":
			w("      - uses: pnpm/action-setup@v4")
			// It reads the pnpm version from package.json's packageManager
			if !declaresPackageManager(p.Dir) {
				w("        with:")
				w("          version: latest")
			} else if pl.inSubdir() {
				w("        with:")
				w("          package_json_file: %s/package.json", pl.WorkDir)
			}
		}
		if pm != "bun" {
			w("      - uses: actions/setup-node@v5")
			w("        with:")
			if pl.NodeFile != "" {
				w("          node-version-file: %s", pl.NodeFile)
			} else {
				w("          node-version: lts/*")
			}
			w("          cache: %s", pm)
			if lock := lockfileFor(pm); lock != "" && pl.inSubdir() && utils.FileExists(filepath.Join(p.Dir, lock)) {
				w("          cache-dependency-path: %s/%s", pl.WorkDir, lock)
			}
		}
		w("      - run: %s", frozenInstall(pm))
		if pl.inSubdir() {
			w("        working-directory: %s", pl.WorkDir)
		}
	}

	for _, e := range pl.Entries {
		w("      - name: Deploy %s", e.Name)
		w("        id: %s", stepID(e.Name))
		w("        uses: MayR-Labs/deployer-go@%s", pl.ActionRef)
		w("        with:")
		w("          auth-token: ${{ secrets.%s }}", pl.Secrets[e.ID])
		w("          configuration: %s", yamlString(e.Name))
		if pl.inSubdir() {
			w("          working-directory: %s", pl.WorkDir)
		}
	}
	return b.String()
}

// installDeployer installs the latest deployer release on a Linux runner
const installDeployer = `curl -fsSL https://raw.githubusercontent.com/MayR-Labs/deployer-go/main/install.sh | INSTALL_DIR="$HOME/.local/bin" bash`

// shellSteps are the commands that set up Node, install, and deploy, for
// CI systems that run a plain script in a node image
func shellSteps(pl *ciPlan) []string {
	var out []string
	if pl.inSubdir() {
		out = append(out, "cd "+shellJoin([]string{pl.WorkDir}))
	}
	if pl.Project.HasPackageJSON {
		switch pm := pl.Project.PackageManager; pm {
		case "pnpm", "yarn":
			out = append(out, "corepack enable")
		case "bun":
			out = append(out, "npm install --global bun")
		}
		out = append(out, frozenInstall(pl.Project.PackageManager))
	}
	out = append(out, installDeployer, `export PATH="$HOME/.local/bin:$PATH"`)
	for _, e := range pl.Entries {
		cmd := shellJoin([]string{"deployer", "deploy", e.Name, "--non-interactive"})
		if env := tokenEnvFor(e.Platform); pl.Secrets[e.ID] != env {
			cmd = fmt.Sprintf(`%s="$%s" %s`, env, pl.Secrets[e.ID], cmd)
		}
		out = append(out, cmd)
	}
	return out
}

// gitlabPipeline renders .gitlab-ci.yml
func gitlabPipeline(pl *ciPlan) string {
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	w("# Generated by `deployer ci gitlab`: production deploys on pushes to the")
	w("# production branch, previews on merge requests. Set the secrets as masked")
	w("# CI/CD variables (deployer ci secrets). Edit freely.")
	w("stages:")
	w("  - deploy")
	w("")
	w("deploy:")
	w("  stage: deploy")
	w("  image: node:%s", pl.NodeMajor)
	w("  resource_group: deploy-$CI_COMMIT_REF_SLUG")
	w("  rules:")
	for _, br := range productionBranches(pl.Entries) {
		w("    - if: $CI_COMMIT_BRANCH == %q", br)
	}
	w("    - if: $CI_PIPELINE_SOURCE == \"merge_request_event\"")
	w("  script:")
	for _, s := range shellSteps(pl) {
		w("    - %s", yamlString(s))
	}
	return b.String()
}

// bitbucketPipeline renders bitbucket-pipelines.yml
func bitbucketPipeline(pl *ciPlan) string {
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	w("# Generated by `deployer ci bitbucket`: production deploys on pushes to the")
	w("# production branch, previews on pull requests. Add the secrets as secured")
	w("# repository variables. Edit freely.")
	w("image: node:%s", pl.NodeMajor)
	w("")
	w("definitions:")
	w("  steps:")
	w("    - step: &deploy")
	w("        name: Deploy")
	w("        caches:")
	w("          - node")
	w("        script:")
	for _, s := range shellSteps(pl) {
		w("          - %s", yamlString(s))
	}
	w("")
	w("pipelines:")
	w("  branches:")
	for _, br := range productionBranches(pl.Entries) {
		w("    %s:", yamlString(br))
		w("      - step: *deploy")
	}
	w("  pull-requests:")
	w("    '**':")
	w("      - step: *deploy")
	return b.String()
}

// declaresPackageManager reports whether package.json in dir has a
// packageManager field
func declaresPackageManager(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return false
	}
	var p struct {
		PackageManager string `json:"packageManager"`
	}
	return json.Unmarshal(data, &p) == nil && p.PackageManager != ""
}

func lockfileFor(pm string) string {
	switch pm {
	case "pnpm":
		return "pnpm-lock.yaml"
	case "yarn":
		return "yarn.lock"
	case "npm":
		return "package-lock.json"
	}
	return ""
}

// frozenInstall installs exactly what the lockfile says
func frozenInstall(pm string) string {
	switch pm {
	case "pnpm":
		return "pnpm install --frozen-lockfile"
	case "yarn":
		return "yarn install --frozen-lockfile"
	case "bun":
		return "bun install --frozen-lockfile"
	default:
		return "npm ci"
	}
}

var nonIDRe = regexp.MustCompile(`[^a-z0-9_-]+`)

// stepID makes a configuration name usable as a step id
func stepID(name string) string {
	id := strings.Trim(nonIDRe.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if id == "" || id[0] < 'a' || id[0] > 'z' {
		id = "deploy-" + id
	}
	return strings.TrimRight(id, "-")
}

var plainYAMLRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9 _./-]*$`)

// yamlString quotes s when plain YAML would misread it
func yamlString(s string) string {
	if plainYAMLRe.MatchString(s) &&
		!map[string]bool{"true": true, "false": true, "yes": true, "no": true, "on": true, "off": true, "null": true}[strings.ToLower(s)] {
		return s
	}
	return fmt.Sprintf("'%s'", strings.ReplaceAll(s, "'", "''"))
}

func init() {
	ciSecretsCmd.Flags().StringVar(&ciProvider, "provider", "", "github, gitlab or bitbucket (default: from the origin remote)")
	ciCmd.AddCommand(
		ciGenerateCmd(providerGitHub, ".github/workflows/deploy.yml"),
		ciGenerateCmd(providerGitLab, ".gitlab-ci.yml"),
		ciGenerateCmd(providerBitbucket, "bitbucket-pipelines.yml"),
		ciSecretsCmd,
	)
	rootCmd.AddCommand(ciCmd)
}
