package cloudflare

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCloudflareEnv(t *testing.T) {
	var calls []string
	ok := func(w http.ResponseWriter, result string) {
		_, _ = w.Write([]byte(`{"success":true,"errors":[],"result":` + result + `}`))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /accounts/acc1/workers/scripts/app/secrets", func(w http.ResponseWriter, r *http.Request) {
		ok(w, `[{"name":"TOKEN","type":"secret_text"}]`)
	})
	mux.HandleFunc("GET /accounts/acc1/workers/scripts/app/settings", func(w http.ResponseWriter, r *http.Request) {
		ok(w, `{"bindings":[{"name":"MODE","type":"plain_text","text":"prod"},{"name":"KV","type":"kv_namespace"}]}`)
	})
	mux.HandleFunc("GET /accounts/acc1/pages/projects/site", func(w http.ResponseWriter, r *http.Request) {
		ok(w, `{"name":"site","deployment_configs":{"production":{"env_vars":{"A":{"type":"plain_text","value":"1"},"S":{"type":"secret_text","value":""}}},"preview":{"env_vars":null}}}`)
	})
	record := func(w http.ResponseWriter, r *http.Request) {
		var body any
		_ = json.NewDecoder(r.Body).Decode(&body)
		b, _ := json.Marshal(body)
		calls = append(calls, r.Method+" "+r.URL.Path+" "+string(b))
		ok(w, `{}`)
	}
	mux.HandleFunc("PUT /accounts/acc1/workers/scripts/app/secrets", record)
	mux.HandleFunc("DELETE /accounts/acc1/workers/scripts/app/secrets/{name}", record)
	mux.HandleFunc("PATCH /accounts/acc1/pages/projects/site", record)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	t.Setenv(BaseURLEnvVar, srv.URL)
	c := NewClient("good")
	ctx := context.Background()

	w, err := c.WorkerEnvVars(ctx, "acc1", "app")
	if err != nil {
		t.Fatal(err)
	}
	if len(w) != 2 || w[0].Key != "MODE" || w[0].Value != "prod" || !w[0].Readable || w[1].Key != "TOKEN" || w[1].Readable || !w[1].Secret {
		t.Fatalf("unexpected worker vars: %+v", w)
	}
	if err := c.SetWorkerSecrets(ctx, "acc1", "app", []EnvVar{{Key: "TOKEN", Value: "v"}}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteWorkerSecrets(ctx, "acc1", "app", w); err != nil {
		t.Fatal(err)
	}

	p, err := c.PagesEnvVars(ctx, "acc1", "site", "production")
	if err != nil {
		t.Fatal(err)
	}
	if len(p) != 2 || p[0].Value != "1" || !p[0].Readable || p[1].Readable {
		t.Fatalf("unexpected pages vars: %+v", p)
	}
	if err := c.SetPagesEnvVars(ctx, "acc1", "site", "production", []EnvVar{{Key: "A", Value: "2"}, {Key: "NEW", Value: "3"}}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeletePagesEnvVars(ctx, "acc1", "site", "production", p[1:]); err != nil {
		t.Fatal(err)
	}
	if _, err := c.PagesEnvVars(ctx, "acc1", "site", "development"); err == nil {
		t.Fatal("expected an environment error")
	}
	want := []string{
		`PUT /accounts/acc1/workers/scripts/app/secrets {"name":"TOKEN","text":"v","type":"secret_text"}`,
		`DELETE /accounts/acc1/workers/scripts/app/secrets/TOKEN null`,
		`PATCH /accounts/acc1/pages/projects/site {"deployment_configs":{"production":{"env_vars":{"A":{"type":"plain_text","value":"2"},"NEW":{"type":"secret_text","value":"3"}}}}}`,
		`PATCH /accounts/acc1/pages/projects/site {"deployment_configs":{"production":{"env_vars":{"S":null}}}}`,
	}
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s", strings.Join(calls, "\n"))
	}
}
