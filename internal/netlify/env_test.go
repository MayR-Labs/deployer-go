package netlify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
)

func TestNetlifyEnv(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /sites/s1", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"s1","account_id":"acc1","account_slug":"team"}`))
	})
	mux.HandleFunc("GET /accounts/acc1/env", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("site_id") != "s1" {
			t.Errorf("site_id = %q", r.URL.Query().Get("site_id"))
		}
		_, _ = w.Write([]byte(`[
			{"key":"A","values":[{"id":"v1","value":"all","context":"all"}]},
			{"key":"B","values":[{"id":"v2","value":"prod","context":"production"},{"id":"v3","value":"dev","context":"dev"}]},
			{"key":"S","is_secret":true,"values":[{"id":"v4","value":"","context":"production"}]},
			{"key":"P","values":[{"id":"v5","value":"x","context":"deploy-preview"}]}]`))
	})
	record := func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var body any
		_ = json.NewDecoder(r.Body).Decode(&body)
		b, _ := json.Marshal(body)
		calls = append(calls, r.Method+" "+r.URL.Path+" "+string(b))
		if r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/TEAMVAR") {
			w.WriteHeader(http.StatusNotFound)
		}
	}
	mux.HandleFunc("/accounts/acc1/env/", record)
	mux.HandleFunc("POST /accounts/acc1/env", record)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	t.Setenv(BaseURLEnvVar, srv.URL)
	c := NewClient("good")
	ctx := context.Background()

	vars, err := c.EnvVars(ctx, "s1", "production")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]EnvVar{}
	for _, v := range vars {
		got[v.Key] = v
	}
	if len(got) != 3 || got["A"].Value != "all" || got["A"].Prunable() || got["B"].Value != "prod" || !got["B"].Prunable() || got["S"].Readable {
		t.Fatalf("unexpected vars: %+v", vars)
	}

	err = c.SetEnvVars(ctx, "s1", "preview", []EnvVar{{Key: "B", Value: "1"}, {Key: "NEW", Value: "2"}, {Key: "TEAMVAR", Value: "3"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteEnvVars(ctx, "s1", []EnvVar{got["A"], got["B"], got["S"]}); err != nil {
		t.Fatal(err)
	}
	sort.Strings(calls)
	want := []string{
		`DELETE /accounts/acc1/env/B/value/v2 null`,
		`DELETE /accounts/acc1/env/S null`,
		`PATCH /accounts/acc1/env/B {"context":"deploy-preview","value":"1"}`,
		`POST /accounts/acc1/env [{"key":"NEW","values":[{"context":"deploy-preview","value":"2"}]},{"key":"TEAMVAR","values":[{"context":"deploy-preview","value":"3"}]}]`,
	}
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s", strings.Join(calls, "\n"))
	}
	if _, err := c.EnvVars(ctx, "s1", "staging"); err == nil {
		t.Fatal("expected an unknown environment error")
	}
}
