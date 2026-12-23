// Package ci reads the CI environment (GitHub Actions first) and writes
// step outputs and summaries.
package ci

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Env describes where deployer is running
type Env struct {
	CI       bool   // any CI system (CI=true)
	GitHub   bool   // GitHub Actions
	Branch   string // branch being deployed (PR head branch for pull requests)
	PR       int    // pull request number, 0 if not a pull request
	PRTitle  string
	SHA      string
	RefIsTag bool
	Tag      string // the tag that started the run, if one did
}

// Detect reads the environment
func Detect() Env {
	e := Env{CI: truthy(os.Getenv("CI")), GitHub: os.Getenv("GITHUB_ACTIONS") == "true"}
	if !e.GitHub {
		detectOther(&e)
		return e
	}
	e.CI = true
	e.SHA = os.Getenv("GITHUB_SHA")
	e.RefIsTag = os.Getenv("GITHUB_REF_TYPE") == "tag"
	if e.RefIsTag {
		e.Tag = os.Getenv("GITHUB_REF_NAME")
	}
	if head := os.Getenv("GITHUB_HEAD_REF"); head != "" {
		e.Branch = head
	} else {
		e.Branch = os.Getenv("GITHUB_REF_NAME")
	}
	if strings.HasPrefix(os.Getenv("GITHUB_EVENT_NAME"), "pull_request") {
		var ev struct {
			PullRequest struct {
				Number int    `json:"number"`
				Title  string `json:"title"`
				Head   struct {
					SHA string `json:"sha"`
				} `json:"head"`
			} `json:"pull_request"`
		}
		if data, err := os.ReadFile(os.Getenv("GITHUB_EVENT_PATH")); err == nil && json.Unmarshal(data, &ev) == nil {
			e.PR, e.PRTitle = ev.PullRequest.Number, ev.PullRequest.Title
			if ev.PullRequest.Head.SHA != "" {
				e.SHA = ev.PullRequest.Head.SHA
			}
		}
	}
	return e
}

// detectOther reads GitLab CI and Bitbucket Pipelines, which check out a
// detached commit, so the branch must come from their variables
func detectOther(e *Env) {
	switch {
	case os.Getenv("GITLAB_CI") == "true":
		e.CI = true
		e.SHA = os.Getenv("CI_COMMIT_SHA")
		e.Tag = os.Getenv("CI_COMMIT_TAG")
		e.RefIsTag = e.Tag != ""
		if mr := os.Getenv("CI_MERGE_REQUEST_IID"); mr != "" {
			e.PR, _ = strconv.Atoi(mr)
			e.PRTitle = os.Getenv("CI_MERGE_REQUEST_TITLE")
			e.Branch = os.Getenv("CI_MERGE_REQUEST_SOURCE_BRANCH_NAME")
		} else {
			e.Branch = os.Getenv("CI_COMMIT_BRANCH")
		}
	case os.Getenv("BITBUCKET_BUILD_NUMBER") != "":
		e.CI = true
		e.SHA = os.Getenv("BITBUCKET_COMMIT")
		e.Tag = os.Getenv("BITBUCKET_TAG")
		e.RefIsTag = e.Tag != ""
		e.Branch = os.Getenv("BITBUCKET_BRANCH")
		if pr := os.Getenv("BITBUCKET_PR_ID"); pr != "" {
			e.PR, _ = strconv.Atoi(pr)
		}
	}
}

func truthy(s string) bool {
	switch strings.ToLower(s) {
	case "1", "true", "yes":
		return true
	}
	return false
}

// SetOutputs appends key=value lines to $GITHUB_OUTPUT (no-op elsewhere)
func SetOutputs(kv [][2]string) error {
	return appendTo("GITHUB_OUTPUT", func(f *os.File) error {
		for _, p := range kv {
			if strings.ContainsAny(p[1], "\r\n") {
				continue // single-line values only
			}
			if _, err := fmt.Fprintf(f, "%s=%s\n", p[0], p[1]); err != nil {
				return err
			}
		}
		return nil
	})
}

// AddSummary appends markdown to $GITHUB_STEP_SUMMARY (no-op elsewhere)
func AddSummary(markdown string) error {
	return appendTo("GITHUB_STEP_SUMMARY", func(f *os.File) error {
		_, err := f.WriteString(markdown)
		return err
	})
}

func appendTo(envVar string, write func(*os.File) error) error {
	path := os.Getenv(envVar)
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("failed to open $%s: %w", envVar, err)
	}
	defer f.Close()
	return write(f)
}
