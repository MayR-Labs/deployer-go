package cloudflare

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPagesAndWorkerReleases(t *testing.T) {
	ok := func(w http.ResponseWriter, result string) {
		_, _ = w.Write([]byte(`{"success":true,"errors":[],"result":` + result + `}`))
	}
	mux := http.NewServeMux()
	var rolledBack string
	var deployBody map[string]any
	mux.HandleFunc("GET /accounts/acc/pages/projects/site", func(w http.ResponseWriter, r *http.Request) {
		ok(w, `{"name":"site","canonical_deployment":{"id":"pd2"}}`)
	})
	mux.HandleFunc("GET /accounts/acc/pages/projects/site/deployments", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("env") != "production" {
			t.Errorf("env = %q", r.URL.Query().Get("env"))
		}
		ok(w, `[{"id":"pd2","short_id":"pd2s","environment":"production","latest_stage":{"name":"deploy","status":"success"}},
			{"id":"pd1","environment":"production","latest_stage":{"name":"build","status":"failure"}}]`)
	})
	mux.HandleFunc("POST /accounts/acc/pages/projects/site/deployments/{id}/rollback", func(w http.ResponseWriter, r *http.Request) {
		rolledBack = r.PathValue("id")
		ok(w, `{"id":"`+rolledBack+`"}`)
	})
	mux.HandleFunc("GET /accounts/acc/workers/scripts/api/deployments", func(w http.ResponseWriter, r *http.Request) {
		ok(w, `{"deployments":[{"id":"wd2","versions":[{"version_id":"v2","percentage":100}],"annotations":{"workers/message":"two"}},{"id":"wd1","versions":[{"version_id":"v1","percentage":100}]}]}`)
	})
	mux.HandleFunc("POST /accounts/acc/workers/scripts/api/deployments", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&deployBody)
		ok(w, `{"id":"wd3","versions":[{"version_id":"v1","percentage":100}]}`)
	})
	mux.HandleFunc("GET /accounts/acc/workers/scripts/api/versions", func(w http.ResponseWriter, r *http.Request) {
		ok(w, `{"items":[{"id":"v1","number":1},{"id":"v3","number":3,"annotations":{"workers/tag":"beta"}},{"id":"v2","number":2}]}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	t.Setenv(BaseURLEnvVar, srv.URL)
	c := NewClient("tok")
	ctx := context.Background()

	live, err := c.PagesLiveDeploymentID(ctx, "acc", "site")
	if err != nil || live != "pd2" {
		t.Fatalf("PagesLiveDeploymentID = %q, %v", live, err)
	}
	pds, err := c.PagesDeployments(ctx, "acc", "site", "production")
	if err != nil || len(pds) != 2 || !pds[0].IsReady() || pds[1].IsReady() {
		t.Fatalf("PagesDeployments = %+v, %v", pds, err)
	}
	if _, err := c.RollbackPages(ctx, "acc", "site", "pd1"); err != nil || rolledBack != "pd1" {
		t.Fatalf("RollbackPages: %v (%q)", err, rolledBack)
	}

	wds, err := c.WorkerDeployments(ctx, "acc", "api")
	if err != nil || len(wds) != 2 || wds[0].Message() != "two" {
		t.Fatalf("WorkerDeployments = %+v, %v", wds, err)
	}
	vs, err := c.WorkerVersions(ctx, "acc", "api", 10)
	if err != nil || len(vs) != 3 || vs[0].ID != "v3" || vs[0].Message() != "beta" {
		t.Fatalf("WorkerVersions = %+v, %v", vs, err)
	}
	if _, err := c.DeployWorkerVersions(ctx, "acc", "api", []VersionSplit{{VersionID: "v1", Percentage: 100}}, "rollback"); err != nil {
		t.Fatal(err)
	}
	if deployBody["strategy"] != "percentage" {
		t.Errorf("body = %v", deployBody)
	}
	v := deployBody["versions"].([]any)[0].(map[string]any)
	if v["version_id"] != "v1" || v["percentage"].(float64) != 100 {
		t.Errorf("versions = %v", deployBody["versions"])
	}
	if deployBody["annotations"].(map[string]any)["workers/message"] != "rollback" {
		t.Errorf("annotations = %v", deployBody["annotations"])
	}
}
