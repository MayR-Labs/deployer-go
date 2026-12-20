package netlify

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Deploy is one deploy of a site (the fields rollback and promote use)
type Deploy struct {
	ID          string    `json:"id"`
	State       string    `json:"state"`   // ready, error, building, …
	Context     string    `json:"context"` // production, deploy-preview, branch-deploy, …
	Draft       bool      `json:"draft"`
	Branch      string    `json:"branch"`
	Title       string    `json:"title"`
	CommitRef   string    `json:"commit_ref"`
	DeployURL   string    `json:"deploy_url"`
	SSLURL      string    `json:"deploy_ssl_url"`
	CreatedAt   time.Time `json:"created_at"`
	PublishedAt string    `json:"published_at"`
}

// IsProduction reports whether d is a production (not draft or preview) deploy
func (d *Deploy) IsProduction() bool { return d.Context == "production" && !d.Draft }

// IsReady reports whether d finished and can be published
func (d *Deploy) IsReady() bool {
	switch d.State {
	case "ready", "current", "old":
		return true
	}
	return false
}

// URL is the deploy's own (permalink) URL
func (d *Deploy) URL() string {
	if d.SSLURL != "" {
		return d.SSLURL
	}
	return d.DeployURL
}

// Deploys lists a site's most recent deploys, newest first
// (GET /sites/{site_id}/deploys)
func (c *Client) Deploys(ctx context.Context, siteID string, perPage int) ([]Deploy, error) {
	q := url.Values{"page": {"1"}, "per_page": {strconv.Itoa(perPage)}}
	var d []Deploy
	if err := c.do(ctx, http.MethodGet, "/sites/"+url.PathEscape(siteID)+"/deploys?"+q.Encode(), nil, &d); err != nil {
		return nil, err
	}
	return d, nil
}

// Deploy fetches one deploy of a site (GET /sites/{site_id}/deploys/{deploy_id})
func (c *Client) Deploy(ctx context.Context, siteID, deployID string) (*Deploy, error) {
	var d Deploy
	if err := c.do(ctx, http.MethodGet, "/sites/"+url.PathEscape(siteID)+"/deploys/"+url.PathEscape(deployID), nil, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// PublishedDeployID returns the ID of the site's live deploy ("" if none)
func (c *Client) PublishedDeployID(ctx context.Context, siteID string) (string, error) {
	var s struct {
		PublishedDeploy *struct {
			ID string `json:"id"`
		} `json:"published_deploy"`
	}
	if err := c.do(ctx, http.MethodGet, "/sites/"+url.PathEscape(siteID), nil, &s); err != nil {
		return "", err
	}
	if s.PublishedDeploy == nil {
		return "", nil
	}
	return s.PublishedDeploy.ID, nil
}

// RestoreDeploy publishes a ready deploy as the site's live one: an older
// production deploy (rollback) or a draft/preview deploy (promote)
// (POST /sites/{site_id}/deploys/{deploy_id}/restore)
func (c *Client) RestoreDeploy(ctx context.Context, siteID, deployID string) (*Deploy, error) {
	var d Deploy
	if err := c.do(ctx, http.MethodPost, "/sites/"+url.PathEscape(siteID)+"/deploys/"+url.PathEscape(deployID)+"/restore", nil, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// DeployIDFromURL pulls the deploy ID out of a permalink such as
// https://<deploy-id>--<site>.netlify.app ("" when ref isn't one)
func DeployIDFromURL(ref string) string {
	host := strings.TrimPrefix(strings.TrimPrefix(ref, "https://"), "http://")
	host, _, _ = strings.Cut(host, "/")
	id, _, ok := strings.Cut(host, "--")
	if !ok || len(id) != 24 {
		return ""
	}
	for _, r := range id {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return ""
		}
	}
	return id
}
