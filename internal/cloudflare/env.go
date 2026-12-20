package cloudflare

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
)

// PagesEnvironments are the environments a Pages project has
var PagesEnvironments = []string{"production", "preview"}

// EnvVar is a Worker or Pages variable
type EnvVar struct {
	Key   string
	Value string
	// Secret values can't be read back
	Secret bool
	// Readable is true when Value holds the real value
	Readable bool

	kind string // plain_text | secret_text
}

func envScriptPath(accountID, script string) string {
	return accountPath(accountID) + "/workers/scripts/" + url.PathEscape(script)
}

// WorkerEnvVars lists a Worker's secrets (names only) and plain-text vars
func (c *Client) WorkerEnvVars(ctx context.Context, accountID, script string) ([]EnvVar, error) {
	var secrets []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if _, err := c.call(ctx, http.MethodGet, envScriptPath(accountID, script)+"/secrets", nil, &secrets); err != nil {
		return nil, err
	}
	var settings struct {
		Bindings []struct {
			Name string `json:"name"`
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"bindings"`
	}
	if _, err := c.call(ctx, http.MethodGet, envScriptPath(accountID, script)+"/settings", nil, &settings); err != nil {
		return nil, err
	}
	var out []EnvVar
	for _, s := range secrets {
		if s.Type == "secret_text" || s.Type == "" {
			out = append(out, EnvVar{Key: s.Name, Secret: true, kind: "secret_text"})
		}
	}
	for _, b := range settings.Bindings {
		if b.Type == "plain_text" {
			out = append(out, EnvVar{Key: b.Name, Value: b.Text, Readable: true, kind: "plain_text"})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// SetWorkerSecrets sets each variable as a Worker secret. It carries on
// past failures and returns them together.
func (c *Client) SetWorkerSecrets(ctx context.Context, accountID, script string, vars []EnvVar) error {
	var errs []error
	for _, v := range vars {
		body := map[string]string{"name": v.Key, "text": v.Value, "type": "secret_text"}
		if _, err := c.call(ctx, http.MethodPut, envScriptPath(accountID, script)+"/secrets", body, nil); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", v.Key, err))
		}
	}
	return errors.Join(errs...)
}

// DeleteWorkerSecrets deletes the given secrets (plain-text vars live in the
// wrangler config, so they are skipped)
func (c *Client) DeleteWorkerSecrets(ctx context.Context, accountID, script string, vars []EnvVar) error {
	var errs []error
	for _, v := range vars {
		if !v.Secret {
			continue
		}
		if _, err := c.call(ctx, http.MethodDelete, envScriptPath(accountID, script)+"/secrets/"+url.PathEscape(v.Key), nil, nil); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", v.Key, err))
		}
	}
	return errors.Join(errs...)
}

type pagesEnvValue struct {
	Type  string `json:"type,omitempty"`
	Value string `json:"value"`
}

func checkPagesEnvironment(environment string) error {
	if environment != "production" && environment != "preview" {
		return fmt.Errorf("Pages projects have production and preview environments, not %q", environment)
	}
	return nil
}

// PagesEnvVars lists a Pages project's variables for environment
// (production or preview); secret values come back redacted
func (c *Client) PagesEnvVars(ctx context.Context, accountID, project, environment string) ([]EnvVar, error) {
	if err := checkPagesEnvironment(environment); err != nil {
		return nil, err
	}
	var p struct {
		DeploymentConfigs map[string]struct {
			EnvVars map[string]*pagesEnvValue `json:"env_vars"`
		} `json:"deployment_configs"`
	}
	if _, err := c.call(ctx, http.MethodGet, accountPath(accountID)+"/pages/projects/"+url.PathEscape(project), nil, &p); err != nil {
		return nil, err
	}
	var out []EnvVar
	for k, v := range p.DeploymentConfigs[environment].EnvVars {
		if v == nil {
			continue
		}
		secret := v.Type == "secret_text"
		e := EnvVar{Key: k, Secret: secret, Readable: !secret, kind: "secret_text"}
		if !secret {
			e.Value, e.kind = v.Value, "plain_text"
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// patchPagesEnv sends env_vars changes for one environment (nil deletes)
func (c *Client) patchPagesEnv(ctx context.Context, accountID, project, environment string, vars map[string]*pagesEnvValue) error {
	body := map[string]any{"deployment_configs": map[string]any{environment: map[string]any{"env_vars": vars}}}
	_, err := c.call(ctx, http.MethodPatch, accountPath(accountID)+"/pages/projects/"+url.PathEscape(project), body, nil)
	return err
}

// SetPagesEnvVars sets the variables for environment in one update.
// Existing variables keep their type; new ones are stored as secrets.
func (c *Client) SetPagesEnvVars(ctx context.Context, accountID, project, environment string, vars []EnvVar) error {
	current, err := c.PagesEnvVars(ctx, accountID, project, environment)
	if err != nil {
		return err
	}
	kinds := map[string]string{}
	for _, v := range current {
		kinds[v.Key] = v.kind
	}
	patch := map[string]*pagesEnvValue{}
	for _, v := range vars {
		kind := kinds[v.Key]
		if kind == "" {
			kind = "secret_text"
		}
		patch[v.Key] = &pagesEnvValue{Type: kind, Value: v.Value}
	}
	return c.patchPagesEnv(ctx, accountID, project, environment, patch)
}

// DeletePagesEnvVars removes the variables from environment
func (c *Client) DeletePagesEnvVars(ctx context.Context, accountID, project, environment string, vars []EnvVar) error {
	if err := checkPagesEnvironment(environment); err != nil {
		return err
	}
	patch := map[string]*pagesEnvValue{}
	for _, v := range vars {
		patch[v.Key] = nil
	}
	return c.patchPagesEnv(ctx, accountID, project, environment, patch)
}
