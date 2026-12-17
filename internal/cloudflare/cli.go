package cloudflare

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/MayR-Labs/deployer-go/internal/nodecli"
)

// OutputFileEnvVar makes wrangler write ND-JSON results to a file
const OutputFileEnvVar = "WRANGLER_OUTPUT_FILE_PATH"

// Deploy tools for Workers
const (
	ToolWrangler = "wrangler"
	ToolOpenNext = "opennextjs-cloudflare" // @opennextjs/cloudflare; forwards flags to wrangler
)

// PagesOptions describe one `wrangler pages deploy`
type PagesOptions struct {
	Project       string
	OutputDir     string
	Branch        string // production when it equals the project's production branch
	CommitHash    string
	CommitMessage string
	CommitDirty   bool
	ExtraArgs     []string
}

// Args builds the wrangler arguments
func (o PagesOptions) Args() []string {
	args := []string{"pages", "deploy", o.OutputDir, "--project-name", o.Project, "--branch", o.Branch}
	if o.CommitHash != "" {
		args = append(args, "--commit-hash", o.CommitHash)
	}
	if o.CommitMessage != "" {
		args = append(args, "--commit-message", o.CommitMessage)
	}
	args = append(args, "--commit-dirty="+strconv.FormatBool(o.CommitDirty))
	return append(args, o.ExtraArgs...)
}

// WorkerOptions describe one Worker deploy (production) or version upload (preview)
type WorkerOptions struct {
	Tool         string // ToolWrangler or ToolOpenNext
	Name         string // Worker name; not passed to OpenNext, which reads wrangler config
	Production   bool
	PreviewAlias string
	Message      string
	ExtraArgs    []string
}

// Args builds the deploy tool's arguments
func (o WorkerOptions) Args() []string {
	var args []string
	switch {
	case o.Tool == ToolOpenNext && o.Production:
		args = []string{"deploy"}
	case o.Tool == ToolOpenNext:
		args = []string{"upload"}
	case o.Production:
		args = []string{"deploy", "--name", o.Name}
	default:
		args = []string{"versions", "upload", "--name", o.Name}
	}
	if !o.Production && o.PreviewAlias != "" {
		args = append(args, "--preview-alias", o.PreviewAlias)
	}
	if o.Message != "" {
		args = append(args, "--message", o.Message)
	}
	return append(args, o.ExtraArgs...)
}

// Result is what wrangler reported in its output file
type Result struct {
	// Pages
	DeploymentID string // also the Worker version ID
	URL          string // the deployment's own URL
	Alias        string // Pages branch alias URL
	Environment  string // Pages: production | preview
	// Workers
	Targets         []string // production URLs (workers.dev and routes)
	PreviewURL      string   // version URL
	PreviewAliasURL string
}

// outputEntry is one ND-JSON line (the fields deployer reads)
type outputEntry struct {
	Type            string   `json:"type"`
	DeploymentID    string   `json:"deployment_id"`
	URL             string   `json:"url"`
	Alias           string   `json:"alias"`
	Environment     string   `json:"environment"`
	VersionID       string   `json:"version_id"`
	Targets         []string `json:"targets"`
	PreviewURL      string   `json:"preview_url"`
	PreviewAliasURL string   `json:"preview_alias_url"`
	Message         string   `json:"message"`
}

// ParseOutput reads a wrangler output file
func ParseOutput(r io.Reader) (*Result, error) {
	res := &Result{}
	found := false
	var failure string
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var e outputEntry
		if json.Unmarshal(line, &e) != nil {
			continue
		}
		switch e.Type {
		case "pages-deploy", "pages-deploy-detailed":
			found = true
			res.DeploymentID, res.URL = e.DeploymentID, e.URL
			if e.Alias != "" {
				res.Alias = e.Alias
			}
			if e.Environment != "" {
				res.Environment = e.Environment
			}
		case "deploy":
			found = true
			res.DeploymentID, res.Targets = e.VersionID, e.Targets
		case "version-upload":
			found = true
			res.DeploymentID, res.PreviewURL, res.PreviewAliasURL = e.VersionID, e.PreviewURL, e.PreviewAliasURL
		case "command-failed":
			failure = e.Message
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if !found {
		if failure != "" {
			return nil, fmt.Errorf("wrangler: %s", failure)
		}
		return nil, fmt.Errorf("wrangler reported no deployment")
	}
	return res, nil
}

// Run runs a deploy tool with the token and account in the environment and
// returns what wrangler wrote to its output file
func Run(cli *nodecli.CLI, dir, token, accountID string, args []string, logs io.Writer) (*Result, error) {
	tmp, err := os.MkdirTemp("", "deployer-wrangler-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	out := filepath.Join(tmp, "output.json")
	env := nodecli.Env(map[string]string{
		TokenEnvVar: token, AccountEnvVar: accountID, OutputFileEnvVar: out,
	}, "WRANGLER_OUTPUT_FILE_DIRECTORY", "CLOUDFLARE_API_KEY", "CLOUDFLARE_EMAIL")
	runErr := cli.Run(dir, env, args, nil, logs)
	f, err := os.Open(out)
	if err != nil {
		if runErr != nil {
			return nil, runErr
		}
		return nil, fmt.Errorf("%s wrote no output file (is it wrangler 3.x or later?)", cli.Name)
	}
	defer f.Close()
	res, perr := ParseOutput(f)
	if runErr != nil {
		// wrangler's own reason (e.g. an authentication error) beats "exit status 1"
		if perr != nil && strings.HasPrefix(perr.Error(), "wrangler: ") {
			return nil, fmt.Errorf("%w (%s)", runErr, strings.TrimPrefix(perr.Error(), "wrangler: "))
		}
		return nil, runErr
	}
	return res, perr
}
