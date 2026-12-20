package netlify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDeploysAndRestore(t *testing.T) {
	mux := http.NewServeMux()
	restored := ""
	mux.HandleFunc("GET /sites/s1", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"s1","published_deploy":{"id":"d2"}}`))
	})
	mux.HandleFunc("GET /sites/s1/deploys", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("per_page") != "50" {
			t.Errorf("per_page = %q", r.URL.Query().Get("per_page"))
		}
		_, _ = w.Write([]byte(`[
			{"id":"d3","state":"ready","context":"deploy-preview","created_at":"2026-12-20T10:00:00Z"},
			{"id":"d2","state":"ready","context":"production","title":"fix","created_at":"2026-12-19T10:00:00Z"},
			{"id":"d1","state":"error","context":"production","created_at":"2026-12-18T10:00:00Z"}]`))
	})
	mux.HandleFunc("POST /sites/s1/deploys/{id}/restore", func(w http.ResponseWriter, r *http.Request) {
		restored = r.PathValue("id")
		_, _ = w.Write([]byte(`{"id":"` + restored + `","state":"ready"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	t.Setenv(BaseURLEnvVar, srv.URL)
	c := NewClient("tok")
	ctx := context.Background()

	live, err := c.PublishedDeployID(ctx, "s1")
	if err != nil || live != "d2" {
		t.Fatalf("PublishedDeployID = %q, %v", live, err)
	}
	ds, err := c.Deploys(ctx, "s1", 50)
	if err != nil || len(ds) != 3 {
		t.Fatalf("Deploys = %v, %v", ds, err)
	}
	if ds[0].IsProduction() || !ds[1].IsProduction() || ds[2].IsReady() {
		t.Errorf("classification wrong: %+v", ds)
	}
	if _, err := c.RestoreDeploy(ctx, "s1", "d3"); err != nil || restored != "d3" {
		t.Fatalf("RestoreDeploy: %v (restored %q)", err, restored)
	}
}

func TestDeployIDFromURL(t *testing.T) {
	cases := map[string]string{
		"https://65f1c2a9e4b0d10008a1b2c3--my-site.netlify.app": "65f1c2a9e4b0d10008a1b2c3",
		"65f1c2a9e4b0d10008a1b2c3--my-site.netlify.app/path":    "65f1c2a9e4b0d10008a1b2c3",
		"https://pr-3--my-site.netlify.app":                     "",
		"65f1c2a9e4b0d10008a1b2c3":                              "",
	}
	for in, want := range cases {
		if got := DeployIDFromURL(in); got != want {
			t.Errorf("DeployIDFromURL(%q) = %q, want %q", in, got, want)
		}
	}
}
