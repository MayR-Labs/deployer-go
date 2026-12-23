package project

import (
	"context"
	"testing"
)

func TestTagAndPush(t *testing.T) {
	ctx := context.Background()
	dir, remote := gitRepo(t), t.TempDir()
	if Remote(dir) != "" {
		t.Fatal("no remote yet")
	}
	write(t, dir, "a.txt", "a")
	if err := CommitAll(dir, "one"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "--bare", remote},
		{"remote", "add", "upstream", remote},
		// A signed tag would ask for a message and a key
		{"config", "tag.gpgSign", "true"},
	} {
		if _, err := Git(dir, args...); err != nil {
			t.Fatal(args, err)
		}
	}
	if got := Remote(dir); got != "upstream" {
		t.Fatalf("Remote = %q, want the only one", got)
	}
	sha, _ := Git(dir, "rev-parse", "HEAD")
	const tag = "deployer-production-0123456789ab"
	if HasTag(dir, tag) {
		t.Fatal("tag before it was made")
	}
	if found, err := RemoteHasTag(ctx, dir, "upstream", tag); found || err != nil {
		t.Fatalf("RemoteHasTag = %v, %v", found, err)
	}
	for range 2 { // deploying a commit again makes the same tag
		if err := Tag(ctx, dir, tag, sha); err != nil {
			t.Fatal(err)
		}
		if err := PushTag(ctx, dir, "upstream", tag); err != nil {
			t.Fatal(err)
		}
	}
	if found, err := RemoteHasTag(ctx, dir, "upstream", tag); !found || err != nil || !HasTag(dir, tag) {
		t.Fatalf("after pushing: %v, %v", found, err)
	}
	if heads, _ := Git(dir, "ls-remote", "--heads", "upstream"); heads != "" {
		t.Fatalf("only the tag should be pushed, got %q", heads)
	}
	if _, err := Git(dir, "remote", "add", "origin", dir+"/nowhere"); err != nil {
		t.Fatal(err)
	}
	if got := Remote(dir); got != "origin" {
		t.Fatalf("Remote = %q", got)
	}
	if err := PushTag(ctx, dir, "origin", tag); err == nil {
		t.Fatal("pushing nowhere should fail")
	}
}
