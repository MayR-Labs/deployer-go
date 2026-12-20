package cloudflare

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"
)

// ErrPagesPromote explains that the API can't promote a Pages preview
var ErrPagesPromote = errors.New("Cloudflare Pages can't promote a preview deployment to production through its API; " +
	"deploy that branch or commit to production instead (`deployer deploy --prod` from it, " +
	"or merge it into the production branch)")

// PagesDeployment is one deployment of a Pages project
type PagesDeployment struct {
	ID          string    `json:"id"`
	ShortID     string    `json:"short_id"`
	Environment string    `json:"environment"` // production | preview
	URL         string    `json:"url"`
	CreatedOn   time.Time `json:"created_on"`
	IsSkipped   bool      `json:"is_skipped"`
	LatestStage struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	} `json:"latest_stage"`
	Trigger struct {
		Metadata struct {
			Branch        string `json:"branch"`
			CommitHash    string `json:"commit_hash"`
			CommitMessage string `json:"commit_message"`
		} `json:"metadata"`
	} `json:"deployment_trigger"`
}

// IsReady reports whether the deployment finished successfully
func (d *PagesDeployment) IsReady() bool {
	return !d.IsSkipped && d.LatestStage.Name == "deploy" && d.LatestStage.Status == "success"
}

func pagesPath(accountID, project string) string {
	return accountPath(accountID) + "/pages/projects/" + url.PathEscape(project)
}

// PagesDeployments lists a project's newest deployments for env
// ("production" or "preview"), newest first
// (GET /accounts/{account_id}/pages/projects/{project}/deployments)
func (c *Client) PagesDeployments(ctx context.Context, accountID, project, env string) ([]PagesDeployment, error) {
	q := url.Values{"page": {"1"}}
	if env != "" {
		q.Set("env", env)
	}
	var d []PagesDeployment
	if _, err := c.call(ctx, http.MethodGet, pagesPath(accountID, project)+"/deployments?"+q.Encode(), nil, &d); err != nil {
		return nil, err
	}
	return d, nil
}

// PagesLiveDeploymentID returns the ID of the project's canonical
// (live production) deployment, "" if none
func (c *Client) PagesLiveDeploymentID(ctx context.Context, accountID, project string) (string, error) {
	var p struct {
		CanonicalDeployment *struct {
			ID string `json:"id"`
		} `json:"canonical_deployment"`
	}
	if _, err := c.call(ctx, http.MethodGet, pagesPath(accountID, project), nil, &p); err != nil {
		return "", err
	}
	if p.CanonicalDeployment == nil {
		return "", nil
	}
	return p.CanonicalDeployment.ID, nil
}

// RollbackPages makes an earlier successful production deployment live again
// (POST .../pages/projects/{project}/deployments/{deployment_id}/rollback)
func (c *Client) RollbackPages(ctx context.Context, accountID, project, deploymentID string) (*PagesDeployment, error) {
	var d PagesDeployment
	if _, err := c.call(ctx, http.MethodPost, pagesPath(accountID, project)+"/deployments/"+url.PathEscape(deploymentID)+"/rollback", nil, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// VersionSplit is a version and the share of traffic it gets
type VersionSplit struct {
	VersionID  string  `json:"version_id"`
	Percentage float64 `json:"percentage"`
}

// WorkerDeployment is one deployment of a Worker: which versions serve traffic
type WorkerDeployment struct {
	ID          string            `json:"id"`
	CreatedOn   time.Time         `json:"created_on"`
	Source      string            `json:"source"`
	AuthorEmail string            `json:"author_email"`
	Annotations map[string]string `json:"annotations"`
	Versions    []VersionSplit    `json:"versions"`
}

// Message is the deployment's workers/message annotation
func (d *WorkerDeployment) Message() string { return d.Annotations["workers/message"] }

func workerScriptPath(accountID, script string) string {
	return accountPath(accountID) + "/workers/scripts/" + url.PathEscape(script)
}

// WorkerDeployments lists a Worker's deployments; the first one is live
// (GET /accounts/{account_id}/workers/scripts/{script}/deployments)
func (c *Client) WorkerDeployments(ctx context.Context, accountID, script string) ([]WorkerDeployment, error) {
	var r struct {
		Deployments []WorkerDeployment `json:"deployments"`
	}
	if _, err := c.call(ctx, http.MethodGet, workerScriptPath(accountID, script)+"/deployments", nil, &r); err != nil {
		return nil, err
	}
	return r.Deployments, nil
}

// WorkerVersion is an uploaded version of a Worker (wrangler deploy or
// wrangler versions upload)
type WorkerVersion struct {
	ID       string `json:"id"`
	Number   int    `json:"number"`
	Metadata struct {
		CreatedOn   time.Time `json:"created_on"`
		Source      string    `json:"source"`
		AuthorEmail string    `json:"author_email"`
	} `json:"metadata"`
	Annotations map[string]string `json:"annotations"`
}

// Message is the version's workers/message annotation, else its tag
func (v *WorkerVersion) Message() string {
	if m := v.Annotations["workers/message"]; m != "" {
		return m
	}
	return v.Annotations["workers/tag"]
}

// WorkerVersions lists a Worker's newest versions, newest first
// (GET /accounts/{account_id}/workers/scripts/{script}/versions)
func (c *Client) WorkerVersions(ctx context.Context, accountID, script string, perPage int) ([]WorkerVersion, error) {
	q := url.Values{"page": {"1"}, "per_page": {strconv.Itoa(perPage)}}
	var r struct {
		Items []WorkerVersion `json:"items"`
	}
	if _, err := c.call(ctx, http.MethodGet, workerScriptPath(accountID, script)+"/versions?"+q.Encode(), nil, &r); err != nil {
		return nil, err
	}
	sort.SliceStable(r.Items, func(i, j int) bool { return r.Items[i].Number > r.Items[j].Number })
	return r.Items, nil
}

// DeployWorkerVersions creates a deployment sending traffic to versions
// (percentages must add up to 100): how a Worker is rolled back or a
// version promoted (POST /accounts/{account_id}/workers/scripts/{script}/deployments)
func (c *Client) DeployWorkerVersions(ctx context.Context, accountID, script string, versions []VersionSplit, message string) (*WorkerDeployment, error) {
	body := map[string]any{"strategy": "percentage", "versions": versions}
	if message != "" {
		body["annotations"] = map[string]string{"workers/message": message}
	}
	var d WorkerDeployment
	if _, err := c.call(ctx, http.MethodPost, workerScriptPath(accountID, script)+"/deployments", body, &d); err != nil {
		return nil, err
	}
	return &d, nil
}
