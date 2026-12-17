// Package naming builds site and project name suggestions. Names are DNS
// labels: lowercase letters, digits and hyphens, at most 63 characters (some
// platforms allow fewer; see Inputs.MaxLen).
package naming

import (
	"regexp"
	"strings"
)

// MaxLength is the longest name a DNS label allows
const MaxLength = 63

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// Slug turns s into a valid site name (possibly empty)
func Slug(s string) string {
	s = nonAlnum.ReplaceAllString(strings.ToLower(s), "-")
	s = strings.Trim(s, "-")
	if len(s) > MaxLength {
		s = strings.TrimRight(s[:MaxLength], "-")
	}
	return s
}

// Valid reports whether name is already a valid site name
func Valid(name string) bool {
	return name != "" && Slug(name) == name
}

// Inputs are the parts suggestions are built from
type Inputs struct {
	Owner   string   // repository owner or package scope
	Repo    string   // repository name
	Project string   // package.json name or folder name
	Teams   []string // team or account slugs the token can create sites in
	Suffix  string   // e.g. "staging" for a non-production configuration
	MaxLen  int      // longest name the platform allows; 0 means MaxLength
}

// Suggestion is a proposed site name and how it was built
type Suggestion struct {
	Name    string
	Pattern string
	Team    string // set when the pattern uses a team; create the site there
}

// Suggest returns unique, valid name suggestions, best first
func Suggest(in Inputs) []Suggestion {
	project := Slug(in.Project)
	owner := Slug(in.Owner)
	repo := Slug(in.Repo)
	suffix := Slug(in.Suffix)
	maxLen := in.MaxLen
	if maxLen <= 0 || maxLen > MaxLength {
		maxLen = MaxLength
	}

	var out []Suggestion
	seen := map[string]bool{}
	add := func(pattern, team string, parts ...string) {
		var kept []string
		for _, p := range parts {
			if p == "" {
				return // a part is missing: this pattern doesn't apply
			}
			kept = append(kept, p)
		}
		withSuffix := func(name, pat string) {
			name = truncate(Slug(name), maxLen)
			if name == "" || seen[name] {
				return
			}
			seen[name] = true
			out = append(out, Suggestion{Name: name, Pattern: pat, Team: team})
		}
		base := strings.Join(kept, "-")
		if suffix != "" {
			withSuffix(fitWithSuffix(base, suffix, maxLen), pattern+"-{suffix}")
		} else {
			withSuffix(base, pattern)
		}
	}

	for _, t := range in.Teams {
		add("{team}-{project}", t, Slug(t), project)
	}
	add("{owner}-{project}", "", owner, project)
	if repo != project {
		add("{owner}-{repo}", "", owner, repo)
	}
	add("{project}", "", project)
	return out
}

func truncate(s string, n int) string {
	if len(s) > n {
		s = strings.TrimRight(s[:n], "-")
	}
	return s
}

// fitWithSuffix trims base so base-suffix fits in maxLen
func fitWithSuffix(base, suffix string, maxLen int) string {
	room := maxLen - len(suffix) - 1
	if room < 1 {
		return truncate(Slug(suffix), maxLen)
	}
	if len(base) > room {
		base = strings.TrimRight(base[:room], "-")
	}
	return base + "-" + suffix
}

// IsProductionName reports whether a configuration name means production,
// in which case suggestions get no suffix
func IsProductionName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "production", "prod", "live", "main", "default":
		return true
	}
	return false
}
