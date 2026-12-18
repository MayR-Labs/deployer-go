package cmd

import (
	"strings"
	"testing"

	"github.com/MayR-Labs/deployer-go/internal/ci"
)

func TestVercelAlias(t *testing.T) {
	dc := &deployContext{CI: ci.Env{PR: 42}}
	if got := vercelAlias(dc, "mlabs-squish"); got != "mlabs-squish-pr-42.vercel.app" {
		t.Fatalf("vercelAlias = %q", got)
	}
	long := strings.Repeat("a", 61)
	if got := vercelAlias(dc, long); got != "" {
		t.Fatalf("vercelAlias with no room = %q, want empty", got)
	}
	dc = &deployContext{CI: ci.Env{Branch: "feature/" + strings.Repeat("x", 80)}}
	if got := vercelAlias(dc, "app"); len(strings.TrimSuffix(got, ".vercel.app")) > 63 {
		t.Fatalf("vercelAlias too long: %q", got)
	}
}

func TestWorkerAlias(t *testing.T) {
	if got := workerAlias(&deployContext{CI: ci.Env{PR: 7}}, "site"); got != "pr-7" {
		t.Fatalf("workerAlias(PR) = %q", got)
	}
	// must start with a letter
	if got := workerAlias(&deployContext{CI: ci.Env{Branch: "2026-launch"}}, "site"); got != "b-2026-launch" {
		t.Fatalf("workerAlias(digit branch) = %q", got)
	}
	got := workerAlias(&deployContext{CI: ci.Env{Branch: strings.Repeat("y", 90)}}, "site")
	if len(got)+len("-site") > 63 {
		t.Fatalf("workerAlias too long: %q", got)
	}
}

func TestFinalMessageMarker(t *testing.T) {
	dc := &deployContext{Message: "Ship it", Marker: "deployer:0123456789ab"}
	m := finalMessage(dc)
	if m != "Ship it (deployer:0123456789ab)" {
		t.Fatalf("got %q", m)
	}
	dc.Message = m
	if finalMessage(dc) != dc.Message {
		t.Fatal("marker added twice")
	}
	dc.Marker = ""
	dc.Message = "Dirty"
	if finalMessage(dc) != "Dirty" {
		t.Fatal("no marker expected for a dirty tree")
	}
}
