// Package cloudflare talks to the Cloudflare API (accounts, Pages projects,
// Workers) and runs the project's own wrangler for deploys.
package cloudflare

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/MayR-Labs/deployer-go/internal/httpapi"
)

// DefaultBaseURL is the Cloudflare API root
const DefaultBaseURL = "https://api.cloudflare.com/client/v4"

// BaseURLEnvVar points the client at another API root (tests, proxies)
const BaseURLEnvVar = "DEPLOYER_CLOUDFLARE_API_URL"

// TokenEnvVar is the variable wrangler and deployer read a token from
const TokenEnvVar = "CLOUDFLARE_API_TOKEN"

// AccountEnvVar is the variable wrangler reads the account ID from
const AccountEnvVar = "CLOUDFLARE_ACCOUNT_ID"

// TokenHelpURL is where API tokens are created
const TokenHelpURL = "https://dash.cloudflare.com/profile/api-tokens"

// ErrUnauthorized means the token is invalid, expired or revoked
var ErrUnauthorized = errors.New("Cloudflare rejected the token (invalid, expired or revoked)")

// ErrNameTaken means a Pages project with that name already exists
var ErrNameTaken = errors.New("a Pages project with that name already exists")

// Client is a minimal Cloudflare API client
type Client struct{ api *httpapi.Client }

// NewClient returns a client for token
func NewClient(token string) *Client {
	c := httpapi.New("Cloudflare", DefaultBaseURL, BaseURLEnvVar, token, ErrUnauthorized)
	c.ParseError = parseError
	return &Client{api: c}
}

// envelope is Cloudflare's response wrapper
type envelope struct {
	Success    bool            `json:"success"`
	Errors     []apiMessage    `json:"errors"`
	Result     json.RawMessage `json:"result"`
	ResultInfo *struct {
		Page       int `json:"page"`
		PerPage    int `json:"per_page"`
		TotalPages int `json:"total_pages"`
		Count      int `json:"count"`
		TotalCount int `json:"total_count"`
	} `json:"result_info"`
}

type apiMessage struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func parseError(data []byte, e *httpapi.Error) {
	var env envelope
	if json.Unmarshal(data, &env) != nil || len(env.Errors) == 0 {
		return
	}
	msgs := make([]string, len(env.Errors))
	for i, m := range env.Errors {
		msgs[i] = m.Message
	}
	e.Code = strconv.Itoa(env.Errors[0].Code)
	e.Message = strings.Join(msgs, "; ")
}

// get decodes result into out and returns the envelope
func (c *Client) call(ctx context.Context, method, path string, body, out any) (*envelope, error) {
	var env envelope
	if err := c.api.Do(ctx, method, path, body, &env); err != nil {
		return nil, err
	}
	if !env.Success {
		e := &httpapi.Error{Service: "Cloudflare", Status: http.StatusOK}
		data, _ := json.Marshal(env)
		parseError(data, e)
		return nil, e
	}
	if out != nil && len(env.Result) > 0 {
		if err := json.Unmarshal(env.Result, out); err != nil {
			return nil, fmt.Errorf("Cloudflare API: unexpected response: %w", err)
		}
	}
	return &env, nil
}

// IsNotFound reports whether err is a 404
func IsNotFound(err error) bool { return httpapi.IsStatus(err, http.StatusNotFound) }

// Account is a Cloudflare account
type Account struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// User is the token owner, when the token may read it
type User struct {
	Email     string `json:"email"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
}

// PagesProject is a Cloudflare Pages project
type PagesProject struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Subdomain        string   `json:"subdomain"` // <name>.pages.dev (may differ from the name)
	ProductionBranch string   `json:"production_branch"`
	Domains          []string `json:"domains"`
	// CanonicalDeployment is the live production deployment
	CanonicalDeployment *struct {
		Trigger struct {
			Metadata struct {
				CommitHash    string `json:"commit_hash"`
				CommitMessage string `json:"commit_message"`
			} `json:"metadata"`
		} `json:"deployment_trigger"`
	} `json:"canonical_deployment"`
}

// URL is the project's production URL
func (p *PagesProject) URL() string {
	for _, d := range p.Domains {
		if !strings.HasSuffix(d, ".pages.dev") {
			return "https://" + d
		}
	}
	if p.Subdomain != "" {
		return "https://" + p.Subdomain
	}
	return "https://" + p.Name + ".pages.dev"
}

// Worker is a deployed Worker script
type Worker struct {
	ID string `json:"id"` // the Worker's name
}

// VerifyToken checks a user token (account-owned tokens are checked with
// VerifyAccountToken)
func (c *Client) VerifyToken(ctx context.Context) error {
	var r struct {
		Status string `json:"status"`
	}
	if _, err := c.call(ctx, http.MethodGet, "/user/tokens/verify", nil, &r); err != nil {
		return err
	}
	if r.Status != "" && r.Status != "active" {
		return fmt.Errorf("the Cloudflare token is %s", r.Status)
	}
	return nil
}

// CurrentUser returns the token's owner, if the token has User Details read access
func (c *Client) CurrentUser(ctx context.Context) (*User, error) {
	var u User
	if _, err := c.call(ctx, http.MethodGet, "/user", nil, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// maxPages caps listing at 5,000 items
const maxPages = 50

// Accounts lists the accounts the token can access
func (c *Client) Accounts(ctx context.Context) ([]Account, error) {
	var all []Account
	for page := 1; page <= maxPages; page++ {
		var batch []Account
		q := url.Values{"page": {strconv.Itoa(page)}, "per_page": {"50"}}
		env, err := c.call(ctx, http.MethodGet, "/accounts?"+q.Encode(), nil, &batch)
		if err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if env.ResultInfo == nil || page >= env.ResultInfo.TotalPages || len(batch) == 0 {
			break
		}
	}
	return all, nil
}

func accountPath(accountID string) string { return "/accounts/" + url.PathEscape(accountID) }

// PagesProjects lists an account's Pages projects
func (c *Client) PagesProjects(ctx context.Context, accountID string) ([]PagesProject, error) {
	var all []PagesProject
	for page := 1; page <= maxPages; page++ {
		var batch []PagesProject
		q := url.Values{"page": {strconv.Itoa(page)}, "per_page": {"10"}}
		env, err := c.call(ctx, http.MethodGet, accountPath(accountID)+"/pages/projects?"+q.Encode(), nil, &batch)
		if err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if env.ResultInfo == nil || page >= env.ResultInfo.TotalPages || len(batch) == 0 {
			break
		}
	}
	return all, nil
}

// PagesProject fetches a Pages project by name, or nil if there is none
func (c *Client) PagesProject(ctx context.Context, accountID, name string) (*PagesProject, error) {
	var p PagesProject
	_, err := c.call(ctx, http.MethodGet, accountPath(accountID)+"/pages/projects/"+url.PathEscape(name), nil, &p)
	if IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// CreatePagesProject creates a Direct Upload Pages project
func (c *Client) CreatePagesProject(ctx context.Context, accountID, name, productionBranch string) (*PagesProject, error) {
	var p PagesProject
	_, err := c.call(ctx, http.MethodPost, accountPath(accountID)+"/pages/projects",
		map[string]string{"name": name, "production_branch": productionBranch}, &p)
	var ae *httpapi.Error
	if errors.As(err, &ae) && (ae.Status == http.StatusConflict || strings.Contains(strings.ToLower(ae.Message), "already")) {
		return nil, ErrNameTaken
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// Workers lists an account's Worker scripts
func (c *Client) Workers(ctx context.Context, accountID string) ([]Worker, error) {
	var w []Worker
	if _, err := c.call(ctx, http.MethodGet, accountPath(accountID)+"/workers/scripts", nil, &w); err != nil {
		return nil, err
	}
	return w, nil
}

// WorkerDeploymentMessage returns the message of a Worker's active
// deployment ("" if it has none)
func (c *Client) WorkerDeploymentMessage(ctx context.Context, accountID, name string) (string, error) {
	var r struct {
		Deployments []struct {
			Annotations map[string]string `json:"annotations"`
		} `json:"deployments"`
	}
	_, err := c.call(ctx, http.MethodGet, accountPath(accountID)+"/workers/scripts/"+url.PathEscape(name)+"/deployments", nil, &r)
	if IsNotFound(err) || (err == nil && len(r.Deployments) == 0) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return r.Deployments[0].Annotations["workers/message"], nil
}

// WorkersSubdomain returns the account's <subdomain>.workers.dev name, or "" if none
func (c *Client) WorkersSubdomain(ctx context.Context, accountID string) (string, error) {
	var r struct {
		Subdomain string `json:"subdomain"`
	}
	_, err := c.call(ctx, http.MethodGet, accountPath(accountID)+"/workers/subdomain", nil, &r)
	if IsNotFound(err) {
		return "", nil
	}
	return r.Subdomain, err
}
