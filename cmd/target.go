package cmd

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/MayR-Labs/deployer-go/internal/naming"
)

// group is a team or account that owns projects
type group struct {
	ID   string
	Slug string // used in name suggestions
	Name string
}

// target is a project (or site, or Worker) to deploy to
type target struct {
	ID    string
	Name  string
	URL   string
	Group group
	Extra any // the platform's own value
}

// targetFlow is the link-or-create onboarding shared by Vercel and
// Cloudflare: suggest names, spot existing projects, browse, or create
type targetFlow struct {
	Noun     string // "project", "Worker"
	NameHint string // e.g. "<name>.vercel.app"
	Groups   []group
	MaxLen   int
	// Find returns the target named name in g, or nil
	Find func(ctx context.Context, g group, name string) (*target, error)
	// List returns g's targets
	List func(ctx context.Context, g group) ([]target, error)
	// Create makes a new target; return errNameTaken if the name is used
	Create func(ctx context.Context, g group, name string) (*target, error)
	// CreateLabel, if set, replaces "Create a new <noun>"
	CreateLabel string
	// CreatedLater means Create only picks the name: the first deploy creates it
	CreatedLater bool
}

var errNameTaken = errors.New("name taken")

// run asks whether to link or create, and returns the chosen target
func (f targetFlow) run(ctx context.Context, cc *configureContext) (*target, error) {
	if len(f.Groups) == 0 {
		return nil, errors.New("this token can't see any teams or accounts")
	}
	slugs := make([]string, len(f.Groups))
	for i, g := range f.Groups {
		slugs[i] = g.Slug
	}
	in := naming.Inputs{
		Owner: cc.Project.Owner(), Repo: cc.Project.RepoName, Project: cc.Project.ProjectName(),
		Teams: slugs, MaxLen: f.MaxLen,
	}
	if !naming.IsProductionName(cc.ConfigName) {
		in.Suffix = cc.ConfigName
	}
	suggestions := naming.Suggest(in)

	// Suggested names that already exist: likely the project to link
	existing := map[string]*target{}
	for _, s := range suggestions {
		for _, g := range f.groupsFor(s) {
			t, err := f.Find(ctx, g, s.Name)
			if err != nil {
				return nil, err
			}
			if t != nil {
				existing[s.Name] = t
				break
			}
		}
	}

	def := 0
	if len(existing) > 0 {
		def = 1
		plain("")
		for name, t := range existing {
			info("🔎 Found an existing %s named %s (%s)", f.Noun, name, t.Group.Name)
		}
	}
	create := f.CreateLabel
	if create == "" {
		create = "Create a new " + f.Noun
	}
	action, err := choose(capitalize(f.Noun), []string{create, "Link an existing " + f.Noun}, def)
	if err != nil {
		return nil, err
	}
	if action == 1 {
		return f.link(ctx, suggestions, existing)
	}
	return f.create(ctx, suggestions, existing)
}

// groupsFor is where a suggestion may live: its team, or every group
func (f targetFlow) groupsFor(s naming.Suggestion) []group {
	if s.Team != "" {
		for _, g := range f.Groups {
			if g.Slug == s.Team {
				return []group{g}
			}
		}
	}
	return f.Groups
}

func (f targetFlow) link(ctx context.Context, suggestions []naming.Suggestion, existing map[string]*target) (*target, error) {
	for {
		var options []string
		var picks []*target
		for _, s := range suggestions {
			if t := existing[s.Name]; t != nil {
				options = append(options, fmt.Sprintf("%s  ★ matches %s (%s)", t.Name, s.Pattern, t.Group.Name))
				picks = append(picks, t)
			}
		}
		browseStart := len(options)
		for _, g := range f.Groups {
			options = append(options, fmt.Sprintf("Browse %ss in %s", f.Noun, g.Name))
		}
		options = append(options, "Enter a "+f.Noun+" name")

		choice, err := choose("Which "+f.Noun+"?", options, 0)
		if err != nil {
			return nil, err
		}
		switch {
		case choice < browseStart:
			return picks[choice], nil
		case choice < browseStart+len(f.Groups):
			t, err := f.browse(ctx, f.Groups[choice-browseStart])
			if err != nil {
				return nil, err
			}
			if t != nil {
				return t, nil
			}
		default:
			name, err := askRequired(capitalize(f.Noun)+" name", "", nil)
			if err != nil {
				return nil, err
			}
			for _, g := range f.Groups {
				t, err := f.Find(ctx, g, strings.TrimSpace(name))
				if err != nil {
					return nil, err
				}
				if t != nil {
					return t, nil
				}
			}
			warn("no %s %q is visible to this token", f.Noun, name)
		}
	}
}

// browse lists a group's targets (filtered if there are many); nil means "go back"
func (f targetFlow) browse(ctx context.Context, g group) (*target, error) {
	all, err := f.List(ctx, g)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		warn("%s has no %ss", g.Name, f.Noun)
		return nil, nil
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	for len(all) > maxListedSites {
		filter, err := ask(fmt.Sprintf("%d %ss in %s; filter by name", len(all), f.Noun, g.Name), "")
		if err != nil {
			return nil, err
		}
		var kept []target
		for _, t := range all {
			if strings.Contains(strings.ToLower(t.Name), strings.ToLower(filter)) {
				kept = append(kept, t)
			}
		}
		if len(kept) == 0 {
			warn("no %ss match %q", f.Noun, filter)
			continue
		}
		all = kept
	}
	options := make([]string, 0, len(all)+1)
	for _, t := range all {
		if t.URL != "" {
			options = append(options, fmt.Sprintf("%s  (%s)", t.Name, t.URL))
		} else {
			options = append(options, t.Name)
		}
	}
	options = append(options, "← Back")
	choice, err := choose(capitalize(f.Noun)+"s in "+g.Name, options, 0)
	if err != nil || choice == len(all) {
		return nil, err
	}
	return &all[choice], nil
}

func (f targetFlow) create(ctx context.Context, suggestions []naming.Suggestion, existing map[string]*target) (*target, error) {
	taken := map[string]bool{}
	maxLen := f.MaxLen
	if maxLen <= 0 {
		maxLen = naming.MaxLength
	}
	for {
		var options []string
		var picks []naming.Suggestion
		for _, s := range suggestions {
			if existing[s.Name] != nil || taken[s.Name] {
				continue
			}
			options = append(options, fmt.Sprintf("%s  (%s)", s.Name, s.Pattern))
			picks = append(picks, s)
		}
		options = append(options, "Enter a custom name")
		title := "Name for the new " + f.Noun
		if f.NameHint != "" {
			title += " (" + f.NameHint + ")"
		}
		choice, err := choose(title, options, 0)
		if err != nil {
			return nil, err
		}

		var pick naming.Suggestion
		if choice < len(picks) {
			pick = picks[choice]
		} else {
			name, err := askRequired(capitalize(f.Noun)+" name", "", func(s string) error {
				if !naming.Valid(s) || len(s) > maxLen {
					hint := fmt.Sprintf("use lowercase letters, digits and hyphens, at most %d characters", maxLen)
					if slug := naming.Slug(s); slug != "" && len(slug) <= maxLen {
						hint += " (e.g. " + slug + ")"
					}
					return errors.New(hint)
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
			pick = naming.Suggestion{Name: name}
		}

		g := f.Groups[0]
		if gs := f.groupsFor(pick); len(gs) == 1 {
			g = gs[0]
		} else if len(f.Groups) > 1 {
			names := make([]string, len(f.Groups))
			for i, x := range f.Groups {
				names[i] = x.Name
			}
			i, err := choose("Create it in which team/account?", names, 0)
			if err != nil {
				return nil, err
			}
			g = f.Groups[i]
		}

		t, err := f.Create(ctx, g, pick.Name)
		if errors.Is(err, errNameTaken) {
			warn("%s is already taken, pick another name", pick.Name)
			taken[pick.Name] = true
			continue
		}
		if err != nil {
			return nil, err
		}
		if f.CreatedLater {
			success("%s will be created by the first deploy", t.Name)
		} else if t.URL != "" {
			success("Created %s (%s)", t.Name, t.URL)
		} else {
			success("Created %s", t.Name)
		}
		return t, nil
	}
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
