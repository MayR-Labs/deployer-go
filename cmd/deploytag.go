package cmd

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/MayR-Labs/deployer-go/internal/ci"
	"github.com/MayR-Labs/deployer-go/internal/project"
)

// Deploy tags record in git which commits were deployed to production:
//
//	deployer-<configuration>-<commit>            deployer.json at the repository root
//	deployer-<folder>.<configuration>-<commit>   deployer.json in a folder
//
// The name follows from the deploy, so finding out whether a commit was
// deployed is looking up one tag.

const (
	tagPrefix = "deployer-"
	// maxTagTarget keeps the ref's file name well under what file systems allow
	maxTagTarget = 150
)

var (
	tagPartRe   = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	deployTagRe = regexp.MustCompile(`^deployer-.+-[0-9a-f]{12}$`)
)

// deployTag names the tag for this deploy and the commit it goes on. Both are
// "" when what's deployed isn't exactly the commit that is checked out:
// uncommitted changes, or a pull request's merge commit.
func deployTag(dc *deployContext) (tag, commit string) {
	if dc.Marker == "" {
		return "", ""
	}
	head, err := project.Git(dc.File.Dir, "rev-parse", "HEAD")
	if err != nil || len(head) < 12 || head != commitSHA(dc) {
		return "", ""
	}
	folder, err := project.Git(dc.File.Dir, "rev-parse", "--show-prefix")
	if err != nil {
		return "", ""
	}
	return tagPrefix + tagTarget(folder, dc.Entry.Name, dc.Entry.ID) + "-" + head[:12], head
}

// tagTarget is the part of a tag that tells targets in one repository apart.
// Names a tag can't hold as they are give way to the configuration's ID:
// changing them could make two targets share a tag, and one would be skipped.
func tagTarget(folder, name, id string) string {
	var parts []string
	if folder = strings.Trim(folder, "/"); folder != "" {
		parts = strings.Split(folder, "/")
	}
	parts = append(parts, strings.ToLower(name)) // names differ in more than case
	for _, p := range parts {
		if !tagPartRe.MatchString(p) {
			return strings.ToLower(id)
		}
	}
	target := strings.Join(parts, ".")
	if len(target) > maxTagTarget {
		return strings.ToLower(id)
	}
	return target
}

// hasDeployTag looks for the deploy's tag here, then on the remote
func hasDeployTag(ctx context.Context, dc *deployContext) bool {
	if dc.Tag == "" {
		return false
	}
	if project.HasTag(dc.File.Dir, dc.Tag) {
		return true
	}
	remote := project.Remote(dc.File.Dir)
	if remote == "" {
		return false
	}
	found, err := project.RemoteHasTag(ctx, dc.File.Dir, remote, dc.Tag)
	if err != nil {
		warn("couldn't look for deploy tags on %s (%v)", remote, err)
	}
	return found
}

// skipDeployed decides what to do about a commit that was already deployed to
// production. CI skips it, unless the configuration says otherwise; a person
// is asked. It returns true to stop without deploying.
func skipDeployed(ctx context.Context, p *platform, dc *deployContext) (bool, error) {
	if deployNoSkip {
		return false, nil
	}
	if dc.CI.CI && deployTagRe.MatchString(dc.CI.Tag) {
		info("This run was started by deployer's own tag %s: nothing to deploy.", dc.CI.Tag)
		return true, skippedOutput()
	}
	settings := dc.Entry.DeploySettings()
	if dc.Marker == "" || (dc.CI.CI && !settings.SkipsDeployed()) {
		return false, nil
	}
	if production, _ := decideProduction(dc, settings); !production {
		return false, nil
	}

	commit := strings.TrimPrefix(dc.Marker, markerPrefix)
	live, err := isLive(ctx, p, dc)
	if err != nil {
		warn("couldn't check the live deploy (%v)", err)
	}
	if !live && !hasDeployTag(ctx, dc) {
		return false, nil
	}

	if dc.CI.CI {
		if live {
			success("Commit %s is already live in production: skipping. Use --no-skip to deploy anyway.", commit)
		} else {
			success("Commit %s was already deployed to production (tag %s): skipping. Use --no-skip to deploy anyway.", commit, dc.Tag)
			if err == nil {
				warn("Another deploy is live now, so this commit isn't what visitors see.")
			}
		}
		return true, skippedOutput()
	}

	if live {
		warn("Commit %s is already live in production.", commit)
	} else {
		warn("Commit %s was already deployed to production (tag %s).", commit, dc.Tag)
	}
	if !interactiveDeploy(dc) {
		info("Deploying it again")
		return false, nil
	}
	again, err := confirmDefault("Deploy it again?", false)
	if err != nil {
		return false, err
	}
	if !again {
		return false, errors.New("cancelled: this commit is already deployed")
	}
	return false, nil
}

func skippedOutput() error {
	if err := ci.SetOutputs([][2]string{{"skipped", "true"}}); err != nil {
		warn("%v", err)
	}
	return nil
}

// tagDeploy tags the commit that was just deployed to production and pushes
// the tag. The deploy is done by now, so problems are only reported.
func tagDeploy(ctx context.Context, dc *deployContext) {
	if dc.Tag == "" {
		return
	}
	dir := dc.File.Dir
	if err := project.Tag(ctx, dir, dc.Tag, dc.Commit); err != nil {
		warn("couldn't tag the deployed commit: %v", err)
		return
	}
	remote := project.Remote(dir)
	if remote == "" {
		plain("   Tagged:     %s", dc.Tag)
		return
	}
	if err := project.PushTag(ctx, dir, remote, dc.Tag); err != nil {
		warn("couldn't push the tag %s to %s: %v", dc.Tag, remote, err)
		plain("   %s", pushHint(dc, remote))
		return
	}
	plain("   Tagged:     %s (pushed to %s)", dc.Tag, remote)
}

func pushHint(dc *deployContext, remote string) string {
	switch {
	case dc.CI.GitHub:
		return "The deploy is fine. To let deployer push tags, give the job `permissions: contents: write`."
	case dc.CI.CI:
		return "The deploy is fine. To let deployer push tags, allow this pipeline to push to the repository."
	}
	return fmt.Sprintf("The deploy is fine. To push the tag yourself: git push %s refs/tags/%s", remote, dc.Tag)
}
