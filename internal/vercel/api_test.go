package vercel

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func fakeAPI(t *testing.T, token string) *Client {
	t.Helper()
	mux := http.NewServeMux()
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer good" {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":{"code":"forbidden","message":"Not authorized","invalidToken":true}}`))
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /v2/user", auth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"user":{"id":"u1","email":"ada@example.com","name":"Ada","username":"ada","defaultTeamId":"team_1"}}`))
	}))
	mux.HandleFunc("GET /v2/teams", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("until") == "" {
			_, _ = w.Write([]byte(`{"teams":[{"id":"team_1","slug":"ada","name":"Ada's projects"}],"pagination":{"next":1700}}`))
			return
		}
		_, _ = w.Write([]byte(`{"teams":[{"id":"team_2","slug":"mlabs","name":"MLabs"}],"pagination":{"next":null}}`))
	}))
	mux.HandleFunc("GET /v9/projects/{id}", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("teamId") == "team_2" && (r.PathValue("id") == "mlabs-squish" || r.PathValue("id") == "prj_1") {
			_, _ = w.Write([]byte(`{"id":"prj_1","name":"mlabs-squish","accountId":"team_2","framework":"nextjs"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"Project not found"}}`))
	}))
	mux.HandleFunc("POST /v11/projects", auth(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["name"] == "taken" {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":{"code":"conflict","message":"Project already exists"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"prj_new","name":"` + body["name"] + `","framework":"` + body["framework"] + `"}`))
	}))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Setenv(BaseURLEnvVar, srv.URL)
	return NewClient(token)
}

func TestVercelAPI(t *testing.T) {
	ctx := context.Background()
	c := fakeAPI(t, "good")

	u, err := c.CurrentUser(ctx)
	if err != nil || u.Display() != "Ada <ada@example.com>" {
		t.Fatalf("CurrentUser = %+v, %v", u, err)
	}
	teams, err := c.Teams(ctx)
	if err != nil || len(teams) != 2 || teams[1].Slug != "mlabs" {
		t.Fatalf("Teams (two pages) = %+v, %v", teams, err)
	}
	p, err := c.ProjectByName(ctx, "team_2", "mlabs-squish")
	if err != nil || p == nil || p.ID != "prj_1" {
		t.Fatalf("ProjectByName = %+v, %v", p, err)
	}
	if p, err := c.ProjectByName(ctx, "team_1", "mlabs-squish"); err != nil || p != nil {
		t.Fatalf("ProjectByName in another team = %+v, %v; want nil, nil", p, err)
	}
	created, err := c.CreateProject(ctx, "team_2", "fresh", "nextjs")
	if err != nil || created.ID != "prj_new" || created.Framework != "nextjs" {
		t.Fatalf("CreateProject = %+v, %v", created, err)
	}
	if _, err := c.CreateProject(ctx, "team_2", "taken", ""); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("CreateProject(taken) = %v, want ErrNameTaken", err)
	}
}

func TestVercelBadToken(t *testing.T) {
	c := fakeAPI(t, "bad")
	if _, err := c.CurrentUser(context.Background()); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("CurrentUser(bad) = %v, want ErrUnauthorized", err)
	}
}
