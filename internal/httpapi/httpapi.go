// Package httpapi is the small JSON-over-HTTPS client the platform API
// packages (vercel, cloudflare) share.
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// Error is a non-2xx response
type Error struct {
	Service string
	Status  int
	Code    string // the platform's error code, when it has one
	Message string
}

func (e *Error) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("%s API returned HTTP %d", e.Service, e.Status)
	}
	return fmt.Sprintf("%s API returned HTTP %d: %s", e.Service, e.Status, e.Message)
}

// IsStatus reports whether err is an *Error with the given status
func IsStatus(err error, status int) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == status
}

// Client sends authenticated JSON requests
type Client struct {
	Service string // for messages, e.g. "Vercel"
	BaseURL string
	Token   string
	HTTP    *http.Client
	// Unauthorized is returned for 401 responses (and those IsUnauthorized accepts)
	Unauthorized error
	// IsUnauthorized spots a rejected token in another status (e.g. Vercel's 403)
	IsUnauthorized func(status int, body []byte) bool
	// ParseError fills Code and Message from an error body; nil uses a
	// generic {"message"} / {"error":{"message"}} reader
	ParseError func(data []byte, e *Error)
}

// New returns a client for token, using the base URL from env when set
func New(service, defaultBase, baseEnv, token string, unauthorized error) *Client {
	base := defaultBase
	if v := os.Getenv(baseEnv); v != "" {
		base = v
	}
	return &Client{
		Service: service, BaseURL: base, Token: token, Unauthorized: unauthorized,
		HTTP: &http.Client{Timeout: 30 * time.Second},
	}
}

// Do sends a request and decodes a 2xx response body into out (if not nil)
func (c *Client) Do(ctx context.Context, method, path string, body, out any) error {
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
		return fmt.Errorf("%s API: %w", c.Service, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return fmt.Errorf("%s API: %w", c.Service, err)
	}
	if c.Unauthorized != nil && (resp.StatusCode == http.StatusUnauthorized ||
		(c.IsUnauthorized != nil && resp.StatusCode > 299 && c.IsUnauthorized(resp.StatusCode, data))) {
		return c.Unauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		e := &Error{Service: c.Service, Status: resp.StatusCode}
		if c.ParseError != nil {
			c.ParseError(data, e)
		} else {
			genericError(data, e)
		}
		if e.Message == "" {
			e.Message = snippet(data)
		}
		return e
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("%s API: unexpected response: %w", c.Service, err)
		}
	}
	return nil
}

func genericError(data []byte, e *Error) {
	var b struct {
		Message string `json:"message"`
		Error   *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &b) != nil {
		return
	}
	e.Message = b.Message
	if b.Error != nil {
		e.Code = b.Error.Code
		if b.Error.Message != "" {
			e.Message = b.Error.Message
		}
	}
}

func snippet(data []byte) string {
	s := strings.TrimSpace(string(data))
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}
