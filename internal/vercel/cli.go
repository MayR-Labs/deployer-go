package vercel

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/MayR-Labs/deployer-go/internal/nodecli"
)

// DeployOptions describe one deploy with the vercel CLI
type DeployOptions struct {
	Dir        string // working directory (where deployer.json lives)
	Token      string
	OrgID      string
	ProjectID  string
	Prebuilt   bool // vercel pull + vercel build here, then deploy --prebuilt
	Production bool
	Meta       map[string]string
	ExtraArgs  []string
}

// DeployResult is what `vercel deploy --json` prints
type DeployResult struct {
	ID            string `json:"id"`
	URL           string `json:"url"`
	ProductionURL string `json:"productionUrl"`
	InspectorURL  string `json:"inspectorUrl"`
	ReadyState    string `json:"readyState"`
	Target        string `json:"target"`
}

// env passes the token and project through the environment, which keeps
// the token out of the process list
func (o DeployOptions) env() []string {
	return nodecli.Env(map[string]string{
		TokenEnvVar: o.Token, "VERCEL_ORG_ID": o.OrgID, "VERCEL_PROJECT_ID": o.ProjectID,
	})
}

func environment(production bool) string {
	if production {
		return "production"
	}
	return "preview"
}

// PullArgs fetches the project's settings and env vars for a local build
func (o DeployOptions) PullArgs() []string {
	return []string{"pull", "--yes", "--environment=" + environment(o.Production)}
}

// BuildArgs builds into .vercel/output
func (o DeployOptions) BuildArgs() []string {
	args := []string{"build"}
	if o.Production {
		args = append(args, "--prod")
	}
	return args
}

// DeployArgs builds the `vercel deploy` arguments; json says whether this
// CLI version supports --json
func (o DeployOptions) DeployArgs(json bool) []string {
	args := []string{"deploy", "--yes"}
	if json {
		args = append(args, "--json")
	}
	if o.Prebuilt {
		args = append(args, "--prebuilt")
	}
	if o.Production {
		args = append(args, "--prod")
	}
	keys := make([]string, 0, len(o.Meta))
	for k := range o.Meta {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if v := o.Meta[k]; v != "" {
			args = append(args, "--meta", k+"="+v)
		}
	}
	return append(args, o.ExtraArgs...)
}

// CLI is a vercel CLI executable
type CLI struct{ *nodecli.CLI }

// SupportsJSON asks the CLI whether `deploy` has --json
func (c *CLI) SupportsJSON(dir string) bool {
	return strings.Contains(c.Help(dir, "deploy"), "--json")
}

// Deploy runs pull and build (for prebuilt deploys) and deploy, streaming
// logs to logs. Without --json support only URL is set in the result.
func (c *CLI) Deploy(o DeployOptions, logs io.Writer) (*DeployResult, error) {
	env := o.env()
	if o.Prebuilt {
		for _, args := range [][]string{o.PullArgs(), o.BuildArgs()} {
			fmt.Fprintf(logs, "$ vercel %s\n", strings.Join(args, " "))
			if err := c.Run(o.Dir, env, args, nil, logs); err != nil {
				return nil, err
			}
		}
	}
	useJSON := c.SupportsJSON(o.Dir)
	var out bytes.Buffer
	if err := c.Run(o.Dir, env, o.DeployArgs(useJSON), &out, logs); err != nil {
		_, _ = logs.Write(out.Bytes())
		return nil, err
	}
	return parseDeployOutput(out.Bytes(), useJSON)
}

// parseDeployOutput reads `vercel deploy` stdout: a JSON document with
// --json, else the deployment URL
func parseDeployOutput(out []byte, isJSON bool) (*DeployResult, error) {
	if isJSON {
		i := bytes.IndexByte(out, '{')
		if i < 0 {
			return nil, fmt.Errorf("vercel deploy printed no JSON: %s", strings.TrimSpace(string(out)))
		}
		var res DeployResult
		if err := json.Unmarshal(out[i:], &res); err != nil {
			return nil, fmt.Errorf("could not read vercel deploy --json output: %w", err)
		}
		if res.URL == "" {
			// --non-interactive wraps it: {"status":"ok","deployment":{...}}
			var wrapped struct {
				Deployment DeployResult `json:"deployment"`
			}
			if json.Unmarshal(out[i:], &wrapped) == nil {
				res = wrapped.Deployment
			}
		}
		if res.URL == "" {
			return nil, fmt.Errorf("vercel deploy --json reported no URL")
		}
		return &res, nil
	}
	lines := strings.Fields(strings.TrimSpace(string(out)))
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], "https://") {
			return &DeployResult{URL: lines[i]}, nil
		}
	}
	return nil, fmt.Errorf("vercel deploy printed no deployment URL")
}
