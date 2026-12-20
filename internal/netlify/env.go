package netlify

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// Environments are the deploy contexts env commands accept, mapped to
// Netlify's context names
var Environments = map[string]string{
	"production":  "production",
	"preview":     "deploy-preview",
	"development": "dev",
}

// EnvVar is a site variable's value in one context
type EnvVar struct {
	Key   string
	Value string
	// Readable is false for secrets, whose values the API only returns for
	// the dev context
	Readable bool

	valueID string
	own     bool // set for this context, not inherited from "all"
	sole    bool // the variable's only value
}

// Prunable reports whether the value can be removed from just this context
func (v EnvVar) Prunable() bool { return v.own }

type envValue struct {
	ID               string `json:"id,omitempty"`
	Value            string `json:"value"`
	Context          string `json:"context"`
	ContextParameter string `json:"context_parameter,omitempty"`
}

type envVarBody struct {
	Key      string     `json:"key"`
	IsSecret bool       `json:"is_secret,omitempty"`
	Values   []envValue `json:"values"`
}

// siteAccount returns the ID of the team a site belongs to
func (c *Client) envSiteAccount(ctx context.Context, siteID string) (string, error) {
	var s struct {
		AccountID   string `json:"account_id"`
		AccountSlug string `json:"account_slug"`
	}
	if err := c.do(ctx, http.MethodGet, "/sites/"+url.PathEscape(siteID), nil, &s); err != nil {
		return "", err
	}
	if s.AccountID != "" {
		return s.AccountID, nil
	}
	if s.AccountSlug != "" {
		return s.AccountSlug, nil
	}
	return "", fmt.Errorf("couldn't tell which team site %s belongs to", siteID)
}

func envPath(account, key, siteID string) string {
	p := "/accounts/" + url.PathEscape(account) + "/env"
	if key != "" {
		p += "/" + url.PathEscape(key)
	}
	return p + "?" + url.Values{"site_id": {siteID}}.Encode()
}

func envContextName(environment string) (string, error) {
	ctxName, ok := Environments[environment]
	if !ok {
		return "", fmt.Errorf("unknown environment %q (use production, preview or development)", environment)
	}
	return ctxName, nil
}

// EnvVars lists the site's variables that have a value in environment
// (production, preview or development), sorted as the API returns them
func (c *Client) EnvVars(ctx context.Context, siteID, environment string) ([]EnvVar, error) {
	ctxName, err := envContextName(environment)
	if err != nil {
		return nil, err
	}
	account, err := c.envSiteAccount(ctx, siteID)
	if err != nil {
		return nil, err
	}
	var raw []envVarBody
	if err := c.do(ctx, http.MethodGet, envPath(account, "", siteID), nil, &raw); err != nil {
		return nil, err
	}
	var out []EnvVar
	for _, r := range raw {
		var pick *envValue
		own := false
		for i := range r.Values {
			v := &r.Values[i]
			if v.Context == ctxName {
				pick, own = v, true
				break
			}
			if v.Context == "all" && pick == nil {
				pick = v
			}
		}
		if pick == nil {
			continue
		}
		out = append(out, EnvVar{
			Key: r.Key, Value: pick.Value, Readable: !r.IsSecret || pick.Value != "",
			valueID: pick.ID, own: own, sole: len(r.Values) == 1,
		})
	}
	return out, nil
}

// SetEnvVars sets each variable's value for environment on the site,
// creating site variables that don't exist yet. It carries on past
// failures and returns them together.
func (c *Client) SetEnvVars(ctx context.Context, siteID, environment string, vars []EnvVar) error {
	ctxName, err := envContextName(environment)
	if err != nil {
		return err
	}
	account, err := c.envSiteAccount(ctx, siteID)
	if err != nil {
		return err
	}
	var existing []envVarBody
	if err := c.do(ctx, http.MethodGet, envPath(account, "", siteID), nil, &existing); err != nil {
		return err
	}
	have := map[string]bool{}
	for _, e := range existing {
		have[e.Key] = true
	}
	var create []envVarBody
	var errs []error
	for _, v := range vars {
		if have[v.Key] {
			err := c.do(ctx, http.MethodPatch, envPath(account, v.Key, siteID), envValue{Context: ctxName, Value: v.Value}, nil)
			if err == nil {
				continue
			}
			if !IsNotFound(err) { // 404: a team-level variable, so create a site one
				errs = append(errs, fmt.Errorf("%s: %w", v.Key, err))
				continue
			}
		}
		create = append(create, envVarBody{Key: v.Key, Values: []envValue{{Context: ctxName, Value: v.Value}}})
	}
	if len(create) > 0 {
		if err := c.do(ctx, http.MethodPost, envPath(account, "", siteID), create, nil); err != nil {
			errs = append(errs, fmt.Errorf("creating %d variable(s): %w", len(create), err))
		}
	}
	return errors.Join(errs...)
}

// DeleteEnvVars removes the variables' values for their context (the whole
// variable when that was its only value). Values inherited from "all" are
// skipped: removing them would touch every context.
func (c *Client) DeleteEnvVars(ctx context.Context, siteID string, vars []EnvVar) error {
	account, err := c.envSiteAccount(ctx, siteID)
	if err != nil {
		return err
	}
	var errs []error
	for _, v := range vars {
		if !v.own {
			continue
		}
		path := envPath(account, v.Key, siteID)
		if !v.sole && v.valueID != "" {
			path = "/accounts/" + url.PathEscape(account) + "/env/" + url.PathEscape(v.Key) + "/value/" +
				url.PathEscape(v.valueID) + "?" + url.Values{"site_id": {siteID}}.Encode()
		}
		if err := c.do(ctx, http.MethodDelete, path, nil, nil); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", v.Key, err))
		}
	}
	return errors.Join(errs...)
}
