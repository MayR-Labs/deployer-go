package cmd

import (
	"context"
	"fmt"

	"github.com/MayR-Labs/deployer-go/internal/ci"
	"github.com/MayR-Labs/deployer-go/internal/cloudflare"
	"github.com/MayR-Labs/deployer-go/internal/config"
	"github.com/MayR-Labs/deployer-go/internal/netlify"
	"github.com/MayR-Labs/deployer-go/internal/project"
	"github.com/MayR-Labs/deployer-go/internal/vercel"
)

// platform is everything deployer needs from a hosting platform
type platform struct {
	ID        string
	Name      string
	TokenEnv  string // env var that supplies a token (CI)
	TokenHelp string // where to create a token
	// TokenTips are shown under TokenHelp: which permissions or scope to pick
	TokenTips []string
	Summary   string // shown next to the name when choosing a platform

	// Setup prepares the project right after the platform is chosen
	// (e.g. installs the platform's CLI)
	Setup func(ctx context.Context, cc *configureContext) error
	// Verify checks a token and returns who owns it, for display
	Verify func(ctx context.Context, token string) (string, error)
	// Configure runs the platform's onboarding and fills in c
	Configure func(ctx context.Context, cc *configureContext, c *config.Configuration) error
	// Deploy runs a deploy
	Deploy func(ctx context.Context, dc *deployContext) error
	// LiveMessage returns the deploy message of the live production deploy
	// ("" if none), to tell whether a commit is already deployed
	LiveMessage func(ctx context.Context, dc *deployContext) (string, error)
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
	Marker    string // "deployer:<sha12>" added to clean deploys' messages, else ""
	Tag       string // tag that records a production deploy of Commit, else ""
	Commit    string // full SHA the tag goes on
	JSON      bool
	ExtraArgs []string
}

var platforms = []*platform{
	{
		ID:          "netlify",
		Name:        "Netlify",
		Summary:     "deployed with netlify-cli",
		TokenEnv:    netlify.TokenEnvVar,
		TokenHelp:   netlify.TokenHelpURL,
		TokenTips:   []string{"Netlify tokens have no permission scopes: they act as your account. Pick an expiration you're happy to rotate on."},
		Setup:       netlifyCLI.setup,
		Verify:      netlifyVerify,
		Configure:   netlifyConfigure,
		Deploy:      netlifyDeploy,
		LiveMessage: netlifyLiveMessage,
		Describe:    netlifyDescribe,
	},
	{
		ID:          "vercel",
		Name:        "Vercel",
		Summary:     "deployed with the vercel CLI",
		TokenEnv:    vercel.TokenEnvVar,
		TokenHelp:   vercel.TokenHelpURL,
		TokenTips:   []string{"Vercel tokens have no permission list. Set Scope to the team (or personal account) that owns the project, and pick an expiration."},
		Setup:       vercelCLI.setup,
		Verify:      vercelVerify,
		Configure:   vercelConfigure,
		Deploy:      vercelDeploy,
		LiveMessage: vercelLiveMessage,
		Describe:    vercelDescribe,
	},
	{
		ID:        "cloudflare",
		Name:      "Cloudflare",
		Summary:   "Pages or Workers, deployed with wrangler",
		TokenEnv:  cloudflare.TokenEnvVar,
		TokenHelp: cloudflare.TokenHelpURL,
		TokenTips: []string{
			"Use \"Create Custom Token\" (or start from the \"Edit Cloudflare Workers\" template) with these permissions:",
			"  Account › Cloudflare Pages › Edit",
			"  Account › Workers Scripts › Edit",
			"  Account › Account Settings › Read",
			"  User › User Details › Read",
			"  User › Memberships › Read",
			"  Zone › Workers Routes › Edit (only for Workers on a custom domain)",
			"Account Resources: include the account you deploy to.",
		},
		Setup:       wranglerCLI.setup,
		Verify:      cloudflareVerify,
		Configure:   cloudflareConfigure,
		Deploy:      cloudflareDeploy,
		LiveMessage: cloudflareLiveMessage,
		Describe:    cloudflareDescribe,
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

// tokenEnvFor names the env var that supplies a token for a platform ID
func tokenEnvFor(id string) string {
	if p, err := platformByID(id); err == nil {
		return p.TokenEnv
	}
	return TokenEnvVar
}

// tokenHelp prints where to create a token for p and what to grant it
func tokenHelp(p *platform, verb string) {
	plain("Create a %spersonal access token at %s", verb, p.TokenHelp)
	for _, t := range p.TokenTips {
		plain("  %s", t)
	}
}
