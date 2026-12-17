package netlify

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// TomlName is Netlify's file-based configuration
const TomlName = "netlify.toml"

// DefaultPublishDir is the publish directory for a framework
func DefaultPublishDir(framework string) string {
	if framework == "nextjs" {
		return ".next"
	}
	return "dist"
}

// Toml renders a starter netlify.toml
func Toml(framework, buildCommand string) string {
	var b strings.Builder
	b.WriteString("# Netlify build settings, used by `deployer deploy` (netlify-cli) and by Netlify itself.\n")
	if framework == "nextjs" {
		b.WriteString("# Next.js: https://docs.netlify.com/frameworks/next-js/overview/\n")
	}
	b.WriteString("\n[build]\n")
	fmt.Fprintf(&b, "  command = %q\n", buildCommand)
	fmt.Fprintf(&b, "  publish = %q\n", DefaultPublishDir(framework))
	b.WriteString("\n[build.environment]\n  NODE_VERSION = \"22\"\n")
	return b.String()
}

var publishRe = regexp.MustCompile(`(?m)^\s*publish\s*=\s*["']([^"']+)["']`)

// TomlPublishDir returns [build] publish from an existing netlify.toml, if any
func TomlPublishDir(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, TomlName))
	if err != nil {
		return ""
	}
	// Only look inside the [build] table
	s := string(data)
	start := strings.Index(s, "[build]")
	if start < 0 {
		return ""
	}
	s = s[start+len("[build]"):]
	if next := regexp.MustCompile(`(?m)^\s*\[`).FindStringIndex(s); next != nil {
		s = s[:next[0]]
	}
	if m := publishRe.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}
