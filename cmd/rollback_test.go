package cmd

import (
	"strings"
	"testing"
)

func TestReleaseMatches(t *testing.T) {
	r := release{ID: "65f1c2a9e4b0d10008a1b2c3", Short: "65f1c2a9", URL: "https://abc.pages.dev"}
	for _, ref := range []string{"65f1c2a9e4b0d10008a1b2c3", "65f1c2a9", "65f1c2", "abc.pages.dev", "https://abc.pages.dev/"} {
		if !r.matches(ref) {
			t.Errorf("%q should match", ref)
		}
	}
	for _, ref := range []string{"", "65f1", "other.pages.dev"} {
		if r.matches(ref) {
			t.Errorf("%q shouldn't match", ref)
		}
	}
}

func TestReleaseLabel(t *testing.T) {
	r := release{ID: "d1", Message: "first line\nsecond", Live: true, Note: "preview"}
	l := r.label()
	if !strings.Contains(l, "first line") || strings.Contains(l, "second") || !strings.Contains(l, "← live") || !strings.Contains(l, "[preview]") {
		t.Errorf("label = %q", l)
	}
	if !strings.Contains(release{ID: "d2"}.label(), "(no message)") {
		t.Error("empty message not labelled")
	}
}
