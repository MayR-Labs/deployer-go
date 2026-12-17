package cmd

import (
	"context"
	"fmt"

	"github.com/MayR-Labs/deployer-go/internal/ci"
	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/netlify"
	"github.com/MayR-Labs/deployer-go/internal/project"
)

// platform is everything deployer needs from a hosting platform. Keep it
// small until a second platform shows what is really shared.
type platform struct {
	ID        string
	Name      string
	TokenEnv  string // env var that supplies a token (CI)
	TokenHelp string // where to create a token

	// Setup prepares the project right after the platform is chosen
	// (e.g. installs the platform's CLI)
	Setup func(ctx context.Context, cc *configureContext) error
	// Verify checks a token and returns who owns it, for display
	Verify func(ctx context.Context, token string) (string, error)
	// Configure runs the platform's onboarding and fills in c
	Configure func(ctx context.Context, cc *configureContext, c *config.Configuration) error
	// Deploy runs a deploy
	Deploy func(ctx context.Context, dc *deployContext) error
	// Describe is a one-line summary of a configuration's target
	Describe func(c *config.Configuration) string
}

// configureContext is what onboarding knows so far
type configureContext struct {
	File       *config.File
	Project    project.Info
	ConfigName string
	Token      string
	// Touched lists files (relative to File.Dir) that setup created or
	// changed, so they can be offered for commit with deployer.json
	Touched []string
}

// deployContext is one deploy request
type deployContext struct {
	File      *config.File
	Entry     config.Entry
	Token     string
	CI        ci.Env
	Force     string // "", "production" or "preview" (from --prod / --preview)
	Alias     string
	Message   string
	Yes       bool
	JSON      bool
	ExtraArgs []string
}

var platforms = []*platform{
	{
		ID:        "netlify",
		Name:      "Netlify",
		TokenEnv:  netlify.TokenEnvVar,
		TokenHelp: netlify.TokenHelpURL,
		Setup:     netlifySetup,
		Verify:    netlifyVerify,
		Configure: netlifyConfigure,
		Deploy:    netlifyDeploy,
		Describe:  netlifyDescribe,
	},
}

func platformByID(id string) (*platform, error) {
	for _, p := range platforms {
		if p.ID == id {
			return p, nil
		}
	}
	return nil, fmt.Errorf("unsupported platform %q", id)
}
