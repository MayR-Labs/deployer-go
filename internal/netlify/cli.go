package netlify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"

	"github.com/MayR-Labs/deployer-go/internal/nodecli"
)

// CLI is a netlify-cli executable
type CLI struct{ *nodecli.CLI }

// FindCLI looks for netlify-cli in the project's node_modules (up to the git
// root), then on PATH
func FindCLI(dir string) (*CLI, error) {
	c, err := nodecli.Find(dir, "netlify")
	if err != nil {
		return nil, err
	}
	return &CLI{c}, nil
}

// DeployOptions describe one `netlify deploy`
type DeployOptions struct {
	Dir          string // working directory (where deployer.json lives)
	SiteID       string
	Token        string
	PublishDir   string
	FunctionsDir string
	Filter       string
	Build        bool // let netlify-cli run the build
	Production   bool
	Alias        string
	Message      string
	ExtraArgs    []string
}

// DeployResult is what netlify-cli reports with --json
type DeployResult struct {
	SiteID    string `json:"site_id"`
	SiteName  string `json:"site_name"`
	DeployID  string `json:"deploy_id"`
	DeployURL string `json:"deploy_url"`
	URL       string `json:"url"`
	Logs      string `json:"logs"`
}

// PrimaryURL is the production URL for production deploys, the deploy URL otherwise
func (r *DeployResult) PrimaryURL(production bool) string {
	if production && r.URL != "" {
		return r.URL
	}
	return r.DeployURL
}

// Permalink is the immutable URL of this deploy
func (r *DeployResult) Permalink() string {
	if r.DeployID == "" || r.SiteName == "" {
		return ""
	}
	return "https://" + r.DeployID + "--" + r.SiteName + ".netlify.app"
}

// Args builds the netlify-cli arguments. supportsNoBuild says whether this
// CLI version builds by default (and so needs --no-build to skip it).
func (o DeployOptions) Args(supportsNoBuild bool) []string {
	args := []string{"deploy", "--site", o.SiteID, "--json"}
	if o.PublishDir != "" {
		args = append(args, "--dir", o.PublishDir)
	}
	if o.FunctionsDir != "" {
		args = append(args, "--functions", o.FunctionsDir)
	}
	if o.Filter != "" {
		args = append(args, "--filter", o.Filter)
	}
	if o.Message != "" {
		args = append(args, "--message", o.Message)
	}
	if o.Production {
		args = append(args, "--prod")
	} else if o.Alias != "" {
		args = append(args, "--alias", o.Alias)
	}
	if o.Build {
		args = append(args, "--build")
	} else if supportsNoBuild {
		args = append(args, "--no-build")
	}
	return append(args, o.ExtraArgs...)
}

// env returns the process environment with the token and site set, and any
// inherited values for them replaced
func (o DeployOptions) env() []string {
	return nodecli.Env(map[string]string{TokenEnvVar: o.Token, "NETLIFY_SITE_ID": o.SiteID})
}

// SupportsNoBuild asks the CLI whether `deploy` has a --no-build flag
func (c *CLI) SupportsNoBuild(dir string) bool {
	cmd := exec.Command(c.Path, "deploy", "--help")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return err == nil && bytes.Contains(out, []byte("--no-build"))
}

// Deploy runs `netlify deploy`, streaming its logs to logs, and returns the
// parsed --json result
func (c *CLI) Deploy(o DeployOptions, logs io.Writer) (*DeployResult, error) {
	cmd := exec.Command(c.Path, o.Args(!o.Build && c.SupportsNoBuild(o.Dir))...)
	cmd.Dir = o.Dir
	cmd.Env = o.env()
	// stdout and stderr are copied by separate goroutines: share one lock
	logs = &nodecli.LockedWriter{W: logs}
	cmd.Stderr = logs
	split := &jsonSplitter{logs: logs}
	cmd.Stdout = split
	runErr := cmd.Run()
	split.flush()
	if runErr != nil {
		split.dumpJSON() // whatever looked like JSON may be an error report
		return nil, fmt.Errorf("netlify deploy failed: %w", runErr)
	}
	var res DeployResult
	if err := json.Unmarshal(split.json.Bytes(), &res); err != nil {
		split.dumpJSON()
		return nil, fmt.Errorf("could not read netlify-cli's --json output: %w", err)
	}
	return &res, nil
}

// jsonSplitter forwards log lines and keeps the trailing JSON object, which
// netlify-cli prints on stdout after any build output
type jsonSplitter struct {
	logs    io.Writer
	partial []byte
	inJSON  bool
	json    bytes.Buffer
}

func (s *jsonSplitter) Write(p []byte) (int, error) {
	s.partial = append(s.partial, p...)
	for {
		i := bytes.IndexByte(s.partial, '\n')
		if i < 0 {
			break
		}
		s.line(s.partial[:i+1])
		s.partial = s.partial[i+1:]
	}
	return len(p), nil
}

func (s *jsonSplitter) line(l []byte) {
	if !s.inJSON && bytes.HasPrefix(bytes.TrimLeft(l, " \t"), []byte("{")) {
		s.inJSON = true
	}
	if s.inJSON {
		s.json.Write(l)
		return
	}
	_, _ = s.logs.Write(l)
}

func (s *jsonSplitter) flush() {
	if len(s.partial) > 0 {
		s.line(s.partial)
		s.partial = nil
	}
}

func (s *jsonSplitter) dumpJSON() {
	if s.json.Len() > 0 {
		_, _ = s.logs.Write(s.json.Bytes())
	}
}
