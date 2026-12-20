package vercel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
)

// Environments are the targets env commands accept
var Environments = []string{"production", "preview", "development"}

// EnvVar is a project variable for one target
type EnvVar struct {
	Key   string
	Value string
	// Readable is false for sensitive variables, whose values can't be read back
	Readable bool

	id      string
	targets []string
}

// envRecord is one variable as the API returns it
type envRecord struct {
	ID                   string          `json:"id"`
	Key                  string          `json:"key"`
	Value                string          `json:"value"`
	Type                 string          `json:"type"`
	Target               json.RawMessage `json:"target"`
	GitBranch            string          `json:"gitBranch"`
	CustomEnvironmentIDs []string        `json:"customEnvironmentIds"`
	Decrypted            bool            `json:"decrypted"`
}

// targets reads target, which is an array or a single string
func (r envRecord) targets() []string {
	var list []string
	if json.Unmarshal(r.Target, &list) == nil {
		return list
	}
	var one string
	if json.Unmarshal(r.Target, &one) == nil && one != "" {
		return []string{one}
	}
	return nil
}

func envPath(projectID, suffix string, q url.Values) string {
	return withQuery("/projects/"+url.PathEscape(projectID)+"/env"+suffix, q)
}

func envCheckEnvironment(environment string) error {
	if !slices.Contains(Environments, environment) {
		return fmt.Errorf("unknown environment %q (use production, preview or development)", environment)
	}
	return nil
}

// envRecords lists the project's variables (any of three response shapes)
func (c *Client) envRecords(ctx context.Context, teamID, projectID string) ([]envRecord, error) {
	var raw json.RawMessage
	if err := c.api.Do(ctx, http.MethodGet, "/v10"+envPath(projectID, "", teamQuery(teamID)), nil, &raw); err != nil {
		return nil, err
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] == '[' {
		var list []envRecord
		err := json.Unmarshal(raw, &list)
		return list, err
	}
	var obj struct {
		Envs []envRecord `json:"envs"`
	}
	err := json.Unmarshal(raw, &obj)
	return obj.Envs, err
}

// EnvVars lists the project's variables for environment (not branch- or
// custom-environment-specific ones). With decrypt, encrypted values are
// read one by one; otherwise only plain values are filled in.
func (c *Client) EnvVars(ctx context.Context, teamID, projectID, environment string, decrypt bool) ([]EnvVar, error) {
	if err := envCheckEnvironment(environment); err != nil {
		return nil, err
	}
	recs, err := c.envRecords(ctx, teamID, projectID)
	if err != nil {
		return nil, err
	}
	var out []EnvVar
	for _, r := range recs {
		t := r.targets()
		if r.GitBranch != "" || len(r.CustomEnvironmentIDs) > 0 || !slices.Contains(t, environment) {
			continue
		}
		v := EnvVar{Key: r.Key, id: r.ID, targets: t}
		switch r.Type {
		case "plain":
			v.Value, v.Readable = r.Value, true
		case "encrypted", "system":
			if !decrypt {
				break
			}
			var d envRecord
			if err := c.api.Do(ctx, http.MethodGet, "/v1"+envPath(projectID, "/"+url.PathEscape(r.ID), teamQuery(teamID)), nil, &d); err != nil {
				return nil, fmt.Errorf("reading %s: %w", r.Key, err)
			}
			if d.Decrypted || d.Type == "plain" {
				v.Value, v.Readable = d.Value, true
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// SetEnvVars sets each variable for environment. A variable shared with
// other targets is split off so only this target changes. It carries on past
// failures and returns them together.
func (c *Client) SetEnvVars(ctx context.Context, teamID, projectID, environment string, vars []EnvVar) error {
	current, err := c.EnvVars(ctx, teamID, projectID, environment, false)
	if err != nil {
		return err
	}
	byKey := map[string]EnvVar{}
	for _, v := range current {
		byKey[v.Key] = v
	}
	q := teamQuery(teamID)
	var create []map[string]any
	var errs []error
	for _, v := range vars {
		cur, ok := byKey[v.Key]
		switch {
		case ok && len(cur.targets) == 1:
			if err := c.api.Do(ctx, http.MethodPatch, "/v9"+envPath(projectID, "/"+url.PathEscape(cur.id), q),
				map[string]any{"value": v.Value}, nil); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", v.Key, err))
			}
			continue
		case ok:
			if err := c.envDropTarget(ctx, teamID, projectID, cur, environment); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", v.Key, err))
				continue
			}
		}
		create = append(create, map[string]any{"key": v.Key, "value": v.Value, "type": "encrypted", "target": []string{environment}})
	}
	if len(create) == 0 {
		return errors.Join(errs...)
	}
	var res struct {
		Failed []struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
				Key     string `json:"key"`
			} `json:"error"`
		} `json:"failed"`
	}
	if err := c.api.Do(ctx, http.MethodPost, "/v10"+envPath(projectID, "", q), create, &res); err != nil {
		errs = append(errs, fmt.Errorf("creating %d variable(s): %w", len(create), err))
	}
	for _, f := range res.Failed {
		errs = append(errs, fmt.Errorf("%s: %s (%s)", f.Error.Key, f.Error.Message, f.Error.Code))
	}
	return errors.Join(errs...)
}

// dropTarget takes environment off a variable shared with other targets
func (c *Client) envDropTarget(ctx context.Context, teamID, projectID string, v EnvVar, environment string) error {
	rest := slices.DeleteFunc(slices.Clone(v.targets), func(t string) bool { return t == environment })
	return c.api.Do(ctx, http.MethodPatch, "/v9"+envPath(projectID, "/"+url.PathEscape(v.id), teamQuery(teamID)),
		map[string]any{"target": rest}, nil)
}

// DeleteEnvVars removes the variables from environment: deleted when it
// was their only target, otherwise just untargeted
func (c *Client) DeleteEnvVars(ctx context.Context, teamID, projectID, environment string, vars []EnvVar) error {
	var errs []error
	for _, v := range vars {
		var err error
		if len(v.targets) > 1 {
			err = c.envDropTarget(ctx, teamID, projectID, v, environment)
		} else {
			err = c.api.Do(ctx, http.MethodDelete, "/v9"+envPath(projectID, "/"+url.PathEscape(v.id), teamQuery(teamID)), nil, nil)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", v.Key, err))
		}
	}
	return errors.Join(errs...)
}
