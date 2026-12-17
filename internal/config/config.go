// Package config reads and writes deployer.json, the project file that lists
// a project's deploy configurations. It is meant to be committed: it never
// holds tokens or anything machine-specific.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/MayR-Labs/deployer-go/internal/ulid"
	"github.com/MayR-Labs/deployer-go/internal/utils"
)

// FileName is the project file deployer looks for
const FileName = "deployer.json"

// CurrentVersion is the deployer.json format version this build writes
const CurrentVersion = 1

// Production modes
const (
	ProductionAuto   = "auto"   // production when deploying the production branch
	ProductionAlways = "always" // every deploy goes to production
	ProductionNever  = "never"  // previews only
)

// ErrNotFound means no deployer.json was found in this directory or above
var ErrNotFound = errors.New("no " + FileName + " found here or in any parent directory (run `deployer init`)")

// File is a parsed deployer.json
type File struct {
	Version        int                       `json:"version"`
	Default        string                    `json:"default,omitempty"`
	Configurations map[string]*Configuration `json:"configurations"`

	// Dir is the directory holding the file; deploys run from here
	Dir string `json:"-"`
}

// Configuration is one deploy target
type Configuration struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Platform    string   `json:"platform"`
	Netlify     *Netlify `json:"netlify,omitempty"`
}

// Netlify holds the Netlify-specific settings of a configuration
type Netlify struct {
	Team   string       `json:"team,omitempty"`
	Site   Site         `json:"site"`
	Build  NetlifyBuild `json:"build"`
	Deploy Deploy       `json:"deploy"`
}

// Site identifies a Netlify site
type Site struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// NetlifyBuild controls how a deploy is built
type NetlifyBuild struct {
	// NetlifyBuild lets the Netlify CLI run the build (netlify.toml, plugins,
	// the Next.js runtime). Turn it off to deploy a directory you built yourself.
	NetlifyBuild bool   `json:"netlifyBuild"`
	PublishDir   string `json:"publishDir,omitempty"`
	FunctionsDir string `json:"functionsDir,omitempty"`
	Filter       string `json:"filter,omitempty"`
}

// Deploy controls production vs preview deploys
type Deploy struct {
	Production       string `json:"production,omitempty"`       // auto | always | never
	ProductionBranch string `json:"productionBranch,omitempty"` // for auto; defaults to main
}

// ProductionMode returns the mode, defaulting to auto
func (d Deploy) ProductionMode() string {
	if d.Production == "" {
		return ProductionAuto
	}
	return d.Production
}

// Branch returns the production branch, defaulting to main
func (d Deploy) Branch() string {
	if d.ProductionBranch == "" {
		return "main"
	}
	return d.ProductionBranch
}

// New returns an empty file rooted at dir
func New(dir string) *File {
	return &File{Version: CurrentVersion, Configurations: map[string]*Configuration{}, Dir: dir}
}

// Find looks for deployer.json in dir and its parents
func Find(dir string) (*File, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	for {
		p := filepath.Join(dir, FileName)
		if utils.FileExists(p) {
			return Load(p)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil, ErrNotFound
		}
		dir = parent
	}
}

// Load reads and validates a deployer.json
func Load(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", path, err)
	}
	f := &File{}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(f); err != nil {
		return nil, fmt.Errorf("invalid %s: %w", path, err)
	}
	f.Dir = filepath.Dir(path)
	if f.Configurations == nil {
		f.Configurations = map[string]*Configuration{}
	}
	if f.Version > CurrentVersion {
		return nil, fmt.Errorf("%s uses format version %d; upgrade deployer", path, f.Version)
	}
	if err := f.Validate(); err != nil {
		return nil, fmt.Errorf("invalid %s: %w", path, err)
	}
	return f, nil
}

// Validate checks IDs, names and platform settings
func (f *File) Validate() error {
	names := map[string]string{}
	for id, c := range f.Configurations {
		if !ulid.Valid(id) {
			return fmt.Errorf("configuration key %q is not a ULID", id)
		}
		if strings.TrimSpace(c.Name) == "" {
			return fmt.Errorf("configuration %s has no name", id)
		}
		if ulid.Valid(c.Name) {
			return fmt.Errorf("configuration %s: a name can't look like a ULID", id)
		}
		key := strings.ToLower(c.Name)
		if other, dup := names[key]; dup {
			return fmt.Errorf("configurations %s and %s are both named %q", other, id, c.Name)
		}
		names[key] = id
		switch c.Platform {
		case "netlify":
			if c.Netlify == nil || c.Netlify.Site.ID == "" {
				return fmt.Errorf("configuration %q has no netlify.site.id", c.Name)
			}
			switch c.Netlify.Deploy.ProductionMode() {
			case ProductionAuto, ProductionAlways, ProductionNever:
			default:
				return fmt.Errorf("configuration %q: netlify.deploy.production must be auto, always or never", c.Name)
			}
		default:
			return fmt.Errorf("configuration %q: unsupported platform %q", c.Name, c.Platform)
		}
	}
	if f.Default != "" && f.Configurations[f.Default] == nil {
		return fmt.Errorf("default %q is not a configuration", f.Default)
	}
	return nil
}

// Path returns the file's path
func (f *File) Path() string { return filepath.Join(f.Dir, FileName) }

// Save validates and writes the file atomically
func (f *File) Save() error {
	if f.Version == 0 {
		f.Version = CurrentVersion
	}
	if err := f.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return utils.WriteFileAtomic(f.Path(), append(data, '\n'), 0o644)
}

// Entry pairs a configuration with its ID
type Entry struct {
	ID string
	*Configuration
}

// List returns the configurations sorted by name
func (f *File) List() []Entry {
	out := make([]Entry, 0, len(f.Configurations))
	for id, c := range f.Configurations {
		out = append(out, Entry{ID: id, Configuration: c})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// Lookup finds a configuration by ULID or by name (case-insensitive)
func (f *File) Lookup(ref string) (Entry, error) {
	if c := f.Configurations[strings.ToUpper(ref)]; c != nil {
		return Entry{ID: strings.ToUpper(ref), Configuration: c}, nil
	}
	for id, c := range f.Configurations {
		if strings.EqualFold(c.Name, ref) {
			return Entry{ID: id, Configuration: c}, nil
		}
	}
	return Entry{}, fmt.Errorf("no configuration named %q (run `deployer list`)", ref)
}

// NameTaken reports whether a configuration already uses name
func (f *File) NameTaken(name string) bool {
	_, err := f.Lookup(name)
	return err == nil
}

// Add stores c under a new ULID and returns it. The first configuration
// becomes the default.
func (f *File) Add(c *Configuration) string {
	id := ulid.New()
	f.Configurations[id] = c
	if len(f.Configurations) == 1 {
		f.Default = id
	}
	return id
}

// Remove deletes a configuration (and clears the default if it pointed there)
func (f *File) Remove(id string) {
	delete(f.Configurations, id)
	if f.Default == id {
		f.Default = ""
		if len(f.Configurations) == 1 {
			for only := range f.Configurations {
				f.Default = only
			}
		}
	}
}
