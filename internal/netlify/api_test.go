package netlify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fakeAPI(t *testing.T) *Client {
	t.Helper()
	mux := http.NewServeMux()
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer good" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /user", auth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"u1","full_name":"Ada Lovelace","email":"ada@example.com"}`))
	}))
	mux.HandleFunc("GET /accounts", auth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"a1","name":"MayR Labs","slug":"mayrlabs"}]`))
	}))
	mux.HandleFunc("GET /sites/{id}", auth(func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("id") {
		case "mayrlabs-squish.netlify.app", "s1":
			_, _ = w.Write([]byte(`{"id":"s1","name":"mayrlabs-squish","ssl_url":"https://mayrlabs-squish.netlify.app","account_slug":"mayrlabs"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		}
	}))
	mux.HandleFunc("POST /mayrlabs/sites", auth(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["name"] == "taken" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"errors":{"subdomain":["must be unique"]}}`))
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"new1","name":"` + body["name"] + `","account_slug":"mayrlabs"}`))
	}))
	mux.HandleFunc("GET /mayrlabs/sites", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			_, _ = w.Write([]byte(`[{"id":"s1","name":"mayrlabs-squish"},{"id":"s2","name":"mayrlabs-site"}]`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, Token: "good", HTTP: srv.Client()}
}

func TestCurrentUserAndBadToken(t *testing.T) {
	c := fakeAPI(t)
	ctx := context.Background()
	u, err := c.CurrentUser(ctx)
	if err != nil || u.Display() != "Ada Lovelace <ada@example.com>" {
		t.Fatalf("CurrentUser = %+v, %v", u, err)
	}
	c.Token = "bad"
	if _, err := c.CurrentUser(ctx); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("bad token: %v", err)
	}
}

func TestSites(t *testing.T) {
	c := fakeAPI(t)
	ctx := context.Background()
	if s, err := c.SiteByName(ctx, "mayrlabs-squish"); err != nil || s == nil || s.ID != "s1" {
		t.Fatalf("SiteByName = %+v, %v", s, err)
	}
	if s, err := c.SiteByName(ctx, "missing"); err != nil || s != nil {
		t.Fatalf("missing SiteByName = %+v, %v", s, err)
	}
	if _, err := c.Site(ctx, "missing"); !IsNotFound(err) {
		t.Fatalf("Site missing: %v", err)
	}
	sites, err := c.Sites(ctx, "mayrlabs")
	if err != nil || len(sites) != 2 {
		t.Fatalf("Sites = %v, %v", sites, err)
	}
	accts, err := c.Accounts(ctx)
	if err != nil || len(accts) != 1 || accts[0].Slug != "mayrlabs" {
		t.Fatalf("Accounts = %v, %v", accts, err)
	}
}

func TestCreateSite(t *testing.T) {
	c := fakeAPI(t)
	ctx := context.Background()
	s, err := c.CreateSite(ctx, "mayrlabs", "fresh")
	if err != nil || s.ID != "new1" || s.Name != "fresh" {
		t.Fatalf("CreateSite = %+v, %v", s, err)
	}
	if _, err := c.CreateSite(ctx, "mayrlabs", "taken"); !errors.Is(err, ErrNameTaken) || !strings.Contains(err.Error(), "unique") {
		t.Fatalf("taken name: %v", err)
	}
}
