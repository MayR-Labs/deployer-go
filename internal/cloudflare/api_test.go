package cloudflare

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fakeAPI(t *testing.T, token string) *Client {
	t.Helper()
	mux := http.NewServeMux()
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer good" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":10000,"message":"Authentication error"}]}`))
				return
			}
			h(w, r)
		}
	}
	ok := func(result string, info ...string) string {
		s := `{"success":true,"errors":[],"result":` + result
		if len(info) > 0 {
			s += `,"result_info":` + info[0]
		}
		return s + "}"
	}
	mux.HandleFunc("GET /user/tokens/verify", auth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(ok(`{"id":"t1","status":"active"}`)))
	}))
	mux.HandleFunc("GET /accounts", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			_, _ = w.Write([]byte(ok(`[{"id":"acc1","name":"Ada's Account"}]`, `{"page":1,"per_page":50,"total_pages":2}`)))
			return
		}
		_, _ = w.Write([]byte(ok(`[{"id":"acc2","name":"MLabs"}]`, `{"page":2,"per_page":50,"total_pages":2}`)))
	}))
	mux.HandleFunc("GET /accounts/acc2/pages/projects/{name}", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("name") == "mlabs-squish" {
			_, _ = w.Write([]byte(ok(`{"id":"p1","name":"mlabs-squish","subdomain":"mlabs-squish.pages.dev","production_branch":"main","domains":["mlabs-squish.pages.dev","squish.mlabs.ng"]}`)))
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":8000007,"message":"Project not found."}]}`))
	}))
	mux.HandleFunc("POST /accounts/acc2/pages/projects", auth(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["name"] == "taken" {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":8000002,"message":"A project with this name already exists."}]}`))
			return
		}
		_, _ = w.Write([]byte(ok(`{"id":"p2","name":"` + body["name"] + `","subdomain":"` + body["name"] + `.pages.dev","production_branch":"` + body["production_branch"] + `"}`)))
	}))
	mux.HandleFunc("GET /accounts/acc2/workers/subdomain", auth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(ok(`{"subdomain":"mlabs"}`)))
	}))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Setenv(BaseURLEnvVar, srv.URL)
	return NewClient(token)
}

func TestCloudflareAPI(t *testing.T) {
	ctx := context.Background()
	c := fakeAPI(t, "good")
	if err := c.VerifyToken(ctx); err != nil {
		t.Fatalf("VerifyToken: %v", err)
	}
	accts, err := c.Accounts(ctx)
	if err != nil || len(accts) != 2 || accts[1].ID != "acc2" {
		t.Fatalf("Accounts (two pages) = %+v, %v", accts, err)
	}
	p, err := c.PagesProject(ctx, "acc2", "mlabs-squish")
	if err != nil || p == nil || p.URL() != "https://squish.mlabs.ng" {
		t.Fatalf("PagesProject = %+v, %v", p, err)
	}
	if p, err := c.PagesProject(ctx, "acc2", "nope"); err != nil || p != nil {
		t.Fatalf("PagesProject(missing) = %+v, %v; want nil, nil", p, err)
	}
	created, err := c.CreatePagesProject(ctx, "acc2", "fresh", "main")
	if err != nil || created.URL() != "https://fresh.pages.dev" || created.ProductionBranch != "main" {
		t.Fatalf("CreatePagesProject = %+v, %v", created, err)
	}
	if _, err := c.CreatePagesProject(ctx, "acc2", "taken", "main"); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("CreatePagesProject(taken) = %v, want ErrNameTaken", err)
	}
	if sub, err := c.WorkersSubdomain(ctx, "acc2"); err != nil || sub != "mlabs" {
		t.Fatalf("WorkersSubdomain = %q, %v", sub, err)
	}
}

func TestCloudflareBadToken(t *testing.T) {
	c := fakeAPI(t, "bad")
	err := c.VerifyToken(context.Background())
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("VerifyToken(bad) = %v, want ErrUnauthorized", err)
	}
	if !strings.Contains(err.Error(), "Cloudflare") {
		t.Fatalf("error should name Cloudflare: %v", err)
	}
}
