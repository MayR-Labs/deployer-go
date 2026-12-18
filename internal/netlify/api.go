// Package netlify talks to the Netlify API (accounts, sites) and runs the
// project's own netlify-cli for builds and deploys.
package netlify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is the Netlify API root
const DefaultBaseURL = "https://api.netlify.com/api/v1"

// TokenEnvVar is the variable netlify-cli and deployer read a token from
const TokenEnvVar = "NETLIFY_AUTH_TOKEN"

// TokenHelpURL is where personal access tokens are created
const TokenHelpURL = "https://app.netlify.com/user/applications#personal-access-tokens"

// ErrUnauthorized means the token is invalid, expired or revoked
var ErrUnauthorized = errors.New("Netlify rejected the token (invalid, expired or revoked)")

// ErrNameTaken means a site name is already used somewhere on Netlify
var ErrNameTaken = errors.New("that site name is already taken on Netlify (names are global)")

// APIError is a non-2xx response
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("Netlify API returned HTTP %d", e.Status)
	}
	return fmt.Sprintf("Netlify API returned HTTP %d: %s", e.Status, e.Message)
}

// Client is a minimal Netlify API client
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// BaseURLEnvVar points the client at another API root (tests, proxies)
const BaseURLEnvVar = "DEPLOYER_NETLIFY_API_URL"

// NewClient returns a client for token
func NewClient(token string) *Client {
	base := DefaultBaseURL
	if v := os.Getenv(BaseURLEnvVar); v != "" {
		base = v
	}
	return &Client{BaseURL: base, Token: token, HTTP: &http.Client{Timeout: 30 * time.Second}}
}

// User is the owner of a token
type User struct {
	ID       string `json:"id"`
	FullName string `json:"full_name"`
	Email    string `json:"email"`
}

// Display formats the user as "Name <email>"
func (u *User) Display() string {
	switch {
	case u.FullName != "" && u.Email != "":
		return u.FullName + " <" + u.Email + ">"
	case u.Email != "":
		return u.Email
	default:
		return u.FullName
	}
}

// Account is a Netlify team
type Account struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
	Type string `json:"type_name"`
}

// Site is a Netlify site (the UI now calls these projects)
type Site struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	SSLURL      string `json:"ssl_url"`
	AdminURL    string `json:"admin_url"`
	AccountSlug string `json:"account_slug"`
	AccountName string `json:"account_name"`
	// PublishedDeploy is the live production deploy
	PublishedDeploy *struct {
		Title string `json:"title"`
	} `json:"published_deploy"`
}

// PrimaryURL prefers the https URL
func (s *Site) PrimaryURL() string {
	if s.SSLURL != "" {
		return s.SSLURL
	}
	return s.URL
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "deployer-go")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("Netlify API: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return fmt.Errorf("Netlify API: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &APIError{Status: resp.StatusCode, Message: errorMessage(data)}
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("Netlify API: unexpected response: %w", err)
		}
	}
	return nil
}

// errorMessage pulls a readable message out of an error body
func errorMessage(data []byte) string {
	var e struct {
		Message string          `json:"message"`
		Errors  json.RawMessage `json:"errors"`
	}
	if json.Unmarshal(data, &e) == nil {
		if e.Message != "" {
			return e.Message
		}
		if len(e.Errors) > 0 {
			return string(e.Errors)
		}
	}
	s := strings.TrimSpace(string(data))
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// IsNotFound reports whether err is a 404
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusNotFound
}

// CurrentUser returns the token's owner; use it to verify a token
func (c *Client) CurrentUser(ctx context.Context) (*User, error) {
	var u User
	if err := c.do(ctx, http.MethodGet, "/user", nil, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// Accounts lists the teams the token belongs to
func (c *Client) Accounts(ctx context.Context) ([]Account, error) {
	var a []Account
	if err := c.do(ctx, http.MethodGet, "/accounts", nil, &a); err != nil {
		return nil, err
	}
	return a, nil
}

// maxSitePages caps listing at 1,000 sites per team
const maxSitePages = 10

// Sites lists a team's sites
func (c *Client) Sites(ctx context.Context, accountSlug string) ([]Site, error) {
	var all []Site
	for page := 1; page <= maxSitePages; page++ {
		q := url.Values{"page": {strconv.Itoa(page)}, "per_page": {"100"}}
		var batch []Site
		if err := c.do(ctx, http.MethodGet, "/"+url.PathEscape(accountSlug)+"/sites?"+q.Encode(), nil, &batch); err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if len(batch) < 100 {
			break
		}
	}
	return all, nil
}

// Site fetches a site by ID or by "<name>.netlify.app"
func (c *Client) Site(ctx context.Context, idOrDomain string) (*Site, error) {
	var s Site
	if err := c.do(ctx, http.MethodGet, "/sites/"+url.PathEscape(idOrDomain), nil, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// SiteByName returns the site called name if this token can see it, or nil
func (c *Client) SiteByName(ctx context.Context, name string) (*Site, error) {
	s, err := c.Site(ctx, name+".netlify.app")
	if IsNotFound(err) {
		return nil, nil
	}
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusForbidden {
		return nil, nil // exists, but not ours
	}
	return s, err
}

// CreateSite creates a site called name in a team (the token owner's
// default team when accountSlug is empty)
func (c *Client) CreateSite(ctx context.Context, accountSlug, name string) (*Site, error) {
	path := "/sites"
	if accountSlug != "" {
		path = "/" + url.PathEscape(accountSlug) + "/sites"
	}
	var s Site
	err := c.do(ctx, http.MethodPost, path, map[string]string{"name": name}, &s)
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusUnprocessableEntity {
		return nil, fmt.Errorf("%w: %s", ErrNameTaken, ae.Message)
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}
