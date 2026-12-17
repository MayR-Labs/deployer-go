package naming

import (
	"strings"
	"testing"
)

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"MayR-Labs":             "mayr-labs",
		"@scope/My App!":        "scope-my-app",
		"--x--":                 "x",
		strings.Repeat("a", 70): strings.Repeat("a", 63),
	}
	for in, want := range cases {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
	if !Valid("mayrlabs-squish") || Valid("Squish") || Valid("") {
		t.Error("Valid")
	}
}

func TestSuggest(t *testing.T) {
	got := Suggest(Inputs{Owner: "MayR-Labs", Repo: "squish-nextjs", Project: "squish", Teams: []string{"mayrlabs", "personal"}})
	var names []string
	for _, s := range got {
		names = append(names, s.Name)
	}
	want := []string{"mayrlabs-squish", "personal-squish", "mayr-labs-squish", "mayr-labs-squish-nextjs", "squish"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("Suggest = %v, want %v", names, want)
	}
	if got[0].Team != "mayrlabs" || got[2].Team != "" {
		t.Fatalf("team on suggestions: %+v", got)
	}
}

func TestSuggestWithSuffixAndMissingParts(t *testing.T) {
	got := Suggest(Inputs{Project: "squish", Suffix: "Staging"})
	if len(got) != 1 || got[0].Name != "squish-staging" || got[0].Pattern != "{project}-{suffix}" {
		t.Fatalf("Suggest = %+v", got)
	}
	long := Suggest(Inputs{Project: strings.Repeat("p", 70), Suffix: "staging"})
	if n := long[0].Name; len(n) > MaxLength || !strings.HasSuffix(n, "-staging") {
		t.Fatalf("long name %q (%d)", n, len(n))
	}
}

func TestIsProductionName(t *testing.T) {
	for _, n := range []string{"production", "Prod", "live", ""} {
		if !IsProductionName(n) {
			t.Errorf("%q should be production", n)
		}
	}
	if IsProductionName("staging") {
		t.Error("staging is not production")
	}
}
