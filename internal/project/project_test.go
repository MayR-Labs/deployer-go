package project

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseRemote(t *testing.T) {
	cases := map[string][2]string{
		"https://github.com/MayR-Labs/squish-nextjs.git": {"MayR-Labs", "squish-nextjs"},
		"git@github.com:MayR-Labs/squish-nextjs.git":     {"MayR-Labs", "squish-nextjs"},
		"https://github.com/MayR-Labs/squish-nextjs":     {"MayR-Labs", "squish-nextjs"},
		"ssh://git@gitlab.com/group/app.git/":            {"group", "app"},
	}
	for in, want := range cases {
		o, r := ParseRemote(in)
		if o != want[0] || r != want[1] {
			t.Errorf("ParseRemote(%q) = %q, %q", in, o, r)
		}
	}
}

func TestInspectPackageJSON(t *testing.T) {
	dir := t.TempDir()
	pkg := `{"name":"@mayrlabs/squish","packageManager":"pnpm@10.0.0","dependencies":{"next":"15.0.0"}}`
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(pkg), 0o644); err != nil {
		t.Fatal(err)
	}
	i := Inspect(dir)
	if i.PackageName != "squish" || i.PackageScope != "mayrlabs" || i.Framework != "nextjs" || i.PackageManager != "pnpm" {
		t.Fatalf("Inspect = %+v", i)
	}
	if i.ProjectName() != "squish" || i.Owner() != "mayrlabs" {
		t.Fatalf("ProjectName/Owner = %q/%q", i.ProjectName(), i.Owner())
	}
}

func TestInspectLockfileFallback(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"site"}`), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "yarn.lock"), nil, 0o644)
	if pm := Inspect(dir).PackageManager; pm != "yarn" {
		t.Fatalf("PackageManager = %q", pm)
	}
}

func TestIgnoredBuilds(t *testing.T) {
	out := "Error: ERR_PNPM_IGNORED_BUILDS\n  ╰─▶ Ignored build scripts: workerd@1.20261210.1, @swc/core@1.2.3, esbuild.\n  help: ..."
	got := IgnoredBuilds(out)
	want := []string{"workerd", "@swc/core", "esbuild"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if IgnoredBuilds("all good") != nil {
		t.Fatal("expected nil")
	}
}
