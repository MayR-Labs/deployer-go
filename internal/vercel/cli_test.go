package vercel

import (
	"reflect"
	"testing"
)

func TestDeployArgs(t *testing.T) {
	o := DeployOptions{Prebuilt: true, Production: true, Meta: map[string]string{"b": "2", "a": "1", "empty": ""}, ExtraArgs: []string{"--force"}}
	want := []string{"deploy", "--yes", "--json", "--prebuilt", "--prod", "--meta", "a=1", "--meta", "b=2", "--force"}
	if got := o.DeployArgs(true); !reflect.DeepEqual(got, want) {
		t.Fatalf("DeployArgs = %v\nwant %v", got, want)
	}
	if got := (DeployOptions{}).DeployArgs(false); !reflect.DeepEqual(got, []string{"deploy", "--yes"}) {
		t.Fatalf("preview DeployArgs without --json = %v", got)
	}
	if got := (DeployOptions{}).PullArgs(); !reflect.DeepEqual(got, []string{"pull", "--yes", "--environment=preview"}) {
		t.Fatalf("PullArgs = %v", got)
	}
}

func TestParseDeployOutput(t *testing.T) {
	flat := `Vercel CLI 69.2.0
{"id":"dpl_1","url":"https://app-abc-team.vercel.app","productionUrl":null,"inspectorUrl":"https://vercel.com/team/app/x","readyState":"READY","target":null}`
	r, err := parseDeployOutput([]byte(flat), true)
	if err != nil || r.ID != "dpl_1" || r.InspectorURL == "" {
		t.Fatalf("flat = %+v, %v", r, err)
	}
	wrapped := `{"status":"ok","deployment":{"id":"dpl_2","url":"https://b.vercel.app"},"message":"","next":[]}`
	if r, err := parseDeployOutput([]byte(wrapped), true); err != nil || r.ID != "dpl_2" {
		t.Fatalf("wrapped = %+v, %v", r, err)
	}
	if r, err := parseDeployOutput([]byte("https://app-xyz.vercel.app\n"), false); err != nil || r.URL != "https://app-xyz.vercel.app" {
		t.Fatalf("plain = %+v, %v", r, err)
	}
	if _, err := parseDeployOutput([]byte("oops"), true); err == nil {
		t.Fatal("expected an error without JSON")
	}
}
