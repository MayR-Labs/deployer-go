package vercel

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
)

func TestVercelEnv(t *testing.T) {
	var calls []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v10/projects/prj_1/env", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("teamId") != "team_1" {
			t.Errorf("teamId = %q", r.URL.Query().Get("teamId"))
		}
		_, _ = w.Write([]byte(`{"envs":[
			{"id":"e1","key":"PLAIN","value":"p","type":"plain","target":["production","preview"]},
			{"id":"e2","key":"ENC","value":"cipher","type":"encrypted","target":["production"]},
			{"id":"e3","key":"SENS","value":"","type":"sensitive","target":"production"},
			{"id":"e4","key":"BRANCH","value":"b","type":"plain","target":["preview"],"gitBranch":"x"},
			{"id":"e5","key":"DEV","value":"d","type":"plain","target":["development"]}]}`))
	})
	mux.HandleFunc("GET /v1/projects/prj_1/env/e2", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"e2","key":"ENC","value":"clear","type":"encrypted","decrypted":true}`))
	})
	record := func(w http.ResponseWriter, r *http.Request) {
		var body any
		_ = json.NewDecoder(r.Body).Decode(&body)
		b, _ := json.Marshal(body)
		calls = append(calls, r.Method+" "+r.URL.Path+" "+string(b))
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"created":[],"failed":[{"error":{"code":"bad","message":"nope","key":"BAD"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}
	mux.HandleFunc("/v9/projects/prj_1/env/", record)
	mux.HandleFunc("POST /v10/projects/prj_1/env", record)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	t.Setenv(BaseURLEnvVar, srv.URL)
	c := NewClient("good")
	ctx := context.Background()

	vars, err := c.EnvVars(ctx, "team_1", "prj_1", "production", true)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]EnvVar{}
	for _, v := range vars {
		got[v.Key] = v
	}
	if len(got) != 3 || got["PLAIN"].Value != "p" || got["ENC"].Value != "clear" || !got["ENC"].Readable || got["SENS"].Readable {
		t.Fatalf("unexpected vars: %+v", vars)
	}

	err = c.SetEnvVars(ctx, "team_1", "prj_1", "production", []EnvVar{{Key: "PLAIN", Value: "1"}, {Key: "ENC", Value: "2"}, {Key: "BAD", Value: "3"}})
	if err == nil || !strings.Contains(err.Error(), "BAD: nope") {
		t.Fatalf("want the failed key reported, got %v", err)
	}
	if err := c.DeleteEnvVars(ctx, "team_1", "prj_1", "production", []EnvVar{got["PLAIN"], got["SENS"]}); err != nil {
		t.Fatal(err)
	}
	sort.Strings(calls)
	want := []string{
		`DELETE /v9/projects/prj_1/env/e3 null`,
		`PATCH /v9/projects/prj_1/env/e1 {"target":["preview"]}`,
		`PATCH /v9/projects/prj_1/env/e1 {"target":["preview"]}`,
		`PATCH /v9/projects/prj_1/env/e2 {"value":"2"}`,
		`POST /v10/projects/prj_1/env [{"key":"PLAIN","target":["production"],"type":"encrypted","value":"1"},{"key":"BAD","target":["production"],"type":"encrypted","value":"3"}]`,
	}
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s", strings.Join(calls, "\n"))
	}
}
