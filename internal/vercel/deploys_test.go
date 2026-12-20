package vercel

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRollbackAndPromote(t *testing.T) {
	mux := http.NewServeMux()
	var calls []string
	mux.HandleFunc("GET /v9/projects/prj", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"prj","targets":{"production":{"id":"dpl_2"}}}`))
	})
	mux.HandleFunc("GET /v6/deployments", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("teamId") != "team_1" || q.Get("projectId") != "prj" || q.Get("state") != "READY" {
			t.Errorf("query = %v", q)
		}
		if q.Get("target") == "preview" {
			_, _ = w.Write([]byte(`{"deployments":[{"uid":"dpl_p","url":"p.vercel.app","target":null,"created":1766200000000}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"deployments":[{"uid":"dpl_2","url":"b.vercel.app","target":"production","created":1766100000000,"meta":{"githubCommitMessage":"two"}},{"uid":"dpl_1","url":"a.vercel.app","target":"production","created":1766000000000,"meta":{"deployMessage":"one"}}]}`))
	})
	mux.HandleFunc("POST /v1/projects/prj/rollback/{id}", func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, "rollback "+r.PathValue("id")+" "+r.URL.Query().Get("teamId"))
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("POST /v10/projects/prj/promote/{id}", func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, "promote "+r.PathValue("id"))
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("POST /v13/deployments", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		calls = append(calls, "redeploy "+b["deploymentId"]+" "+b["target"]+" "+b["name"])
		_, _ = w.Write([]byte(`{"id":"dpl_3","url":"c.vercel.app"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	t.Setenv(BaseURLEnvVar, srv.URL)
	c := NewClient("tok")
	ctx := context.Background()

	live, err := c.LiveDeploymentID(ctx, "team_1", "prj")
	if err != nil || live != "dpl_2" {
		t.Fatalf("LiveDeploymentID = %q, %v", live, err)
	}
	ds, err := c.Deployments(ctx, "team_1", "prj", "production", 10)
	if err != nil || len(ds) != 2 {
		t.Fatalf("Deployments = %v, %v", ds, err)
	}
	if ds[0].DeploymentID() != "dpl_2" || !ds[0].IsProduction() || ds[0].Message() != "two" || ds[1].Message() != "one" {
		t.Errorf("unexpected deployments: %+v", ds)
	}
	prev, _ := c.Deployments(ctx, "team_1", "prj", "preview", 10)
	if len(prev) != 1 || prev[0].IsProduction() {
		t.Errorf("previews = %+v", prev)
	}
	if err := c.Rollback(ctx, "team_1", "prj", "dpl_1", "why"); err != nil {
		t.Fatal(err)
	}
	if err := c.Promote(ctx, "team_1", "prj", "dpl_2"); err != nil {
		t.Fatal(err)
	}
	if d, err := c.RedeployToProduction(ctx, "team_1", "app", "dpl_p"); err != nil || d.URL != "c.vercel.app" {
		t.Fatalf("RedeployToProduction = %v, %v", d, err)
	}
	want := []string{"rollback dpl_1 team_1", "promote dpl_2", "redeploy dpl_p production app"}
	for i := range want {
		if i >= len(calls) || calls[i] != want[i] {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	}
}
