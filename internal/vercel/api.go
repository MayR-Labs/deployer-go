// Package vercel talks to the Vercel REST API (user, teams, projects,
// deployments) and runs the project's own vercel CLI for builds and deploys.
package vercel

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

// DefaultBaseURL is the Vercel API root
const DefaultBaseURL = "https://api.vercel.com"

// BaseURLEnvVar points the client at another API root (tests, proxies)
const BaseURLEnvVar = "DEPLOYER_VERCEL_API_URL"

// TokenEnvVar is the variable deployer reads a Vercel token from
const TokenEnvVar = "VERCEL_TOKEN"

// TokenHelpURL is where access tokens are created
const TokenHelpURL = "https://vercel.com/account/settings/tokens"

// ErrUnauthorized means the token is invalid, expired or revoked
var ErrUnauthorized = errors.New("Vercel rejected the token (invalid, expired or revoked)")

// ErrNameTaken means a project with that name already exists in the team
var ErrNameTaken = errors.New("a project with that name already exists in this team")

// Client is a minimal Vercel API client
type Client struct{ api *httpapi.Client }

// NewClient returns a client for token
func NewClient(token string) *Client {
	c := httpapi.New("Vercel", DefaultBaseURL, BaseURLEnvVar, token, ErrUnauthorized)
	c.IsUnauthorized = func(status int, body []byte) bool {
		var b struct {
			Error struct {
				InvalidToken bool `json:"invalidToken"`
			} `json:"error"`
		}
		return status == http.StatusForbidden && json.Unmarshal(body, &b) == nil && b.Error.InvalidToken
	}
	return &Client{api: c}
}

// IsNotFound reports whether err is a 404
func IsNotFound(err error) bool { return httpapi.IsStatus(err, http.StatusNotFound) }

// User is the owner of a token
type User struct {
	ID            string `json:"id"`
	Email         string `json:"email"`
	Name          string `json:"name"`
	Username      string `json:"username"`
	DefaultTeamID string `json:"defaultTeamId"`
}

// Display formats the user as "Name <email>"
func (u *User) Display() string {
	name := u.Name
	if name == "" {
		name = u.Username
	}
	switch {
	case name != "" && u.Email != "":
		return name + " <" + u.Email + ">"
	case u.Email != "":
		return u.Email
	default:
		return name
	}
}

// Team is a Vercel team (every account has at least one: Hobby accounts get
// a personal team)
type Team struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// Project is a Vercel project
type Project struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	AccountID string `json:"accountId"`
	Framework string `json:"framework"`
}

// Deployment is what GET /v13/deployments returns (the fields deployer uses)
type Deployment struct {
	ID           string            `json:"id"`
	URL          string            `json:"url"` // host name, no scheme
	Name         string            `json:"name"`
	Target       string            `json:"target"` // "production" or "" / "preview"
	Alias        []string          `json:"alias"`
	InspectorURL string            `json:"inspectorUrl"`
	ProjectID    string            `json:"projectId"`
	ReadyState   string            `json:"readyState"`
	Meta         map[string]string `json:"meta"`
}

func teamQuery(teamID string) url.Values {
	q := url.Values{}
	if teamID != "" {
		q.Set("teamId", teamID)
	}
	return q
}

func withQuery(path string, q url.Values) string {
	if len(q) == 0 {
		return path
	}
	return path + "?" + q.Encode()
}

// CurrentUser returns the token's owner; use it to verify a token
func (c *Client) CurrentUser(ctx context.Context) (*User, error) {
	var out struct {
		User User `json:"user"`
	}
	if err := c.api.Do(ctx, http.MethodGet, "/v2/user", nil, &out); err != nil {
		return nil, err
	}
	return &out.User, nil
}

// pagination is Vercel's cursor block (next is a millisecond timestamp)
type pagination struct {
	Next *int64 `json:"next"`
}

// maxPages caps listing at 2,000 items
const maxPages = 20

// Teams lists the teams the token can access
func (c *Client) Teams(ctx context.Context) ([]Team, error) {
	var all []Team
	q := url.Values{"limit": {"100"}}
	for page := 0; page < maxPages; page++ {
		var out struct {
			Teams      []Team     `json:"teams"`
			Pagination pagination `json:"pagination"`
		}
		if err := c.api.Do(ctx, http.MethodGet, withQuery("/v2/teams", q), nil, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Teams...)
		if out.Pagination.Next == nil || len(out.Teams) == 0 {
			break
		}
		q.Set("until", strconv.FormatInt(*out.Pagination.Next, 10))
	}
	return all, nil
}

// Projects lists a team's projects, optionally filtered by a name search
func (c *Client) Projects(ctx context.Context, teamID, search string) ([]Project, error) {
	var all []Project
	q := teamQuery(teamID)
	q.Set("limit", "100")
	if search != "" {
		q.Set("search", search)
	}
	for page := 0; page < maxPages; page++ {
		var out struct {
			Projects   []Project  `json:"projects"`
			Pagination pagination `json:"pagination"`
		}
		if err := c.api.Do(ctx, http.MethodGet, withQuery("/v10/projects", q), nil, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Projects...)
		if out.Pagination.Next == nil || len(out.Projects) == 0 {
			break
		}
		// projects page with "from" (teams use "until")
		q.Set("from", strconv.FormatInt(*out.Pagination.Next, 10))
	}
	return all, nil
}

// Project fetches a project by ID or name
func (c *Client) Project(ctx context.Context, teamID, idOrName string) (*Project, error) {
	var p Project
	if err := c.api.Do(ctx, http.MethodGet, withQuery("/v9/projects/"+url.PathEscape(idOrName), teamQuery(teamID)), nil, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// ProjectByName returns the team's project called name, or nil
func (c *Client) ProjectByName(ctx context.Context, teamID, name string) (*Project, error) {
	p, err := c.Project(ctx, teamID, name)
	if IsNotFound(err) || httpapi.IsStatus(err, http.StatusForbidden) {
		return nil, nil
	}
	return p, err
}

// CreateProject creates a project called name in a team; framework is
// Vercel's framework slug (e.g. "nextjs") or "" to let Vercel detect it
func (c *Client) CreateProject(ctx context.Context, teamID, name, framework string) (*Project, error) {
	body := map[string]any{"name": name}
	if framework != "" {
		body["framework"] = framework
	}
	var p Project
	err := c.api.Do(ctx, http.MethodPost, withQuery("/v11/projects", teamQuery(teamID)), body, &p)
	if httpapi.IsStatus(err, http.StatusConflict) {
		return nil, ErrNameTaken
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// Deployment fetches a deployment by ID or host name
func (c *Client) Deployment(ctx context.Context, teamID, idOrURL string) (*Deployment, error) {
	idOrURL = strings.TrimPrefix(strings.TrimPrefix(idOrURL, "https://"), "http://")
	var d Deployment
	if err := c.api.Do(ctx, http.MethodGet, withQuery("/v13/deployments/"+url.PathEscape(idOrURL), teamQuery(teamID)), nil, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// LatestProduction returns the project's newest ready production
// deployment, or nil if it has none
func (c *Client) LatestProduction(ctx context.Context, teamID, projectID string) (*Deployment, error) {
	q := teamQuery(teamID)
	q.Set("projectId", projectID)
	q.Set("target", "production")
	q.Set("state", "READY")
	q.Set("limit", "1")
	var out struct {
		Deployments []Deployment `json:"deployments"`
	}
	if err := c.api.Do(ctx, http.MethodGet, withQuery("/v6/deployments", q), nil, &out); err != nil {
		return nil, err
	}
	if len(out.Deployments) == 0 {
		return nil, nil
	}
	return &out.Deployments[0], nil
}

// AssignAlias points alias (a host name, e.g. app-pr-42.vercel.app) at a deployment
func (c *Client) AssignAlias(ctx context.Context, teamID, deploymentID, alias string) error {
	err := c.api.Do(ctx, http.MethodPost, withQuery("/v2/deployments/"+url.PathEscape(deploymentID)+"/aliases", teamQuery(teamID)),
		map[string]string{"alias": alias}, nil)
	if err != nil {
		return fmt.Errorf("aliasing %s: %w", alias, err)
	}
	return nil
}
