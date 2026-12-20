package vercel

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// ListedDeployment is an item of GET /v6/deployments
type ListedDeployment struct {
	UID          string            `json:"uid"`
	ID           string            `json:"id"` // newer API versions; same as UID
	URL          string            `json:"url"`
	Name         string            `json:"name"`
	Target       *string           `json:"target"` // "production" or null (preview)
	State        string            `json:"state"`
	Created      int64             `json:"created"` // ms since epoch
	InspectorURL string            `json:"inspectorUrl"`
	Meta         map[string]string `json:"meta"`
}

// DeploymentID is the deployment's ID
func (d *ListedDeployment) DeploymentID() string {
	if d.UID != "" {
		return d.UID
	}
	return d.ID
}

// IsProduction reports whether the deployment was built for production
func (d *ListedDeployment) IsProduction() bool { return d.Target != nil && *d.Target == "production" }

// CreatedAt is when the deployment was created
func (d *ListedDeployment) CreatedAt() time.Time { return time.UnixMilli(d.Created) }

// Message is the deploy message: deployer's, else the git commit's
func (d *ListedDeployment) Message() string {
	for _, k := range []string{"deployMessage", "githubCommitMessage", "gitlabCommitMessage", "bitbucketCommitMessage"} {
		if v := d.Meta[k]; v != "" {
			return v
		}
	}
	return ""
}

// Deployments lists a project's newest ready deployments for target
// ("production" or "preview"), newest first
func (c *Client) Deployments(ctx context.Context, teamID, projectID, target string, limit int) ([]ListedDeployment, error) {
	q := teamQuery(teamID)
	q.Set("projectId", projectID)
	q.Set("state", "READY")
	q.Set("limit", strconv.Itoa(limit))
	if target != "" {
		q.Set("target", target)
	}
	var out struct {
		Deployments []ListedDeployment `json:"deployments"`
	}
	if err := c.api.Do(ctx, http.MethodGet, withQuery("/v6/deployments", q), nil, &out); err != nil {
		return nil, err
	}
	return out.Deployments, nil
}

// LiveDeploymentID returns the ID of the deployment serving the project's
// production domains ("" if none), from the project's targets.production
func (c *Client) LiveDeploymentID(ctx context.Context, teamID, projectID string) (string, error) {
	var p struct {
		Targets map[string]*struct {
			ID string `json:"id"`
		} `json:"targets"`
	}
	if err := c.api.Do(ctx, http.MethodGet, withQuery("/v9/projects/"+url.PathEscape(projectID), teamQuery(teamID)), nil, &p); err != nil {
		return "", err
	}
	if t := p.Targets["production"]; t != nil {
		return t.ID, nil
	}
	return "", nil
}

// Rollback points production traffic back at an earlier production
// deployment (POST /v1/projects/{projectId}/rollback/{deploymentId}).
// Vercel then stops assigning production domains to new deploys until one
// is promoted.
func (c *Client) Rollback(ctx context.Context, teamID, projectID, deploymentID, description string) error {
	q := teamQuery(teamID)
	if description != "" {
		q.Set("description", description)
	}
	return c.api.Do(ctx, http.MethodPost, withQuery("/v1/projects/"+url.PathEscape(projectID)+"/rollback/"+url.PathEscape(deploymentID), q), nil, nil)
}

// Promote points production traffic at a deployment built for production,
// without rebuilding (POST /v10/projects/{projectId}/promote/{deploymentId}).
// Preview deployments are refused (422): see RedeployToProduction.
func (c *Client) Promote(ctx context.Context, teamID, projectID, deploymentID string) error {
	return c.api.Do(ctx, http.MethodPost, withQuery("/v10/projects/"+url.PathEscape(projectID)+"/promote/"+url.PathEscape(deploymentID), teamQuery(teamID)), nil, nil)
}

// RedeployToProduction rebuilds a deployment (e.g. a preview) for
// production: Vercel's documented way to promote a preview
// (POST /v13/deployments with deploymentId and target production)
func (c *Client) RedeployToProduction(ctx context.Context, teamID, name, deploymentID string) (*Deployment, error) {
	body := map[string]string{"name": name, "deploymentId": deploymentID, "target": "production"}
	var d Deployment
	if err := c.api.Do(ctx, http.MethodPost, withQuery("/v13/deployments", teamQuery(teamID)), body, &d); err != nil {
		return nil, err
	}
	return &d, nil
}
