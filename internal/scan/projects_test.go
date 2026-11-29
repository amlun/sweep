package scan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/rules"
)

func projectOptions(home string, roots ...string) Options {
	return Options{Mode: Deep, Home: home, ProjectRoots: roots, Process: idleOwners,
		RunningBundles: func(context.Context) (map[string]struct{}, bool, error) { return nil, true, nil },
		OpenFile:       func(context.Context, string) (bool, bool, error) { return false, true, nil }}
}

func projectEntries(r Result) map[string]Entry {
	out := map[string]Entry{}
	for _, e := range r.Entries {
		if e.Category == "构建产物" {
			out[e.Path] = e
		}
	}
	return out
}

func makeProject(t *testing.T, dir string, files ...string) {
	t.Helper()
	for _, f := range files {
		writeFile(t, filepath.Join(dir, f), "x")
	}
	ageTree(t, dir)
}

func TestProjectArtifactsRequireMarkersAndIdleProjects(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Projects")
	makeProject(t, filepath.Join(root, "web"), "package.json", "node_modules/left-pad/index.js")
	makeProject(t, filepath.Join(root, "loose"), "node_modules/x/index.js")
	makeProject(t, filepath.Join(root, "crate"), "Cargo.toml", "target/debug/app")
	makeProject(t, filepath.Join(root, "tool"), "Package.swift", ".build/debug/tool")
	makeProject(t, filepath.Join(root, "android"), "settings.gradle.kts", "build/out.apk", ".gradle/cache.bin")
	makeProject(t, filepath.Join(root, "site"), "package.json", "next.config.mjs", ".next/cache/a")
	makeProject(t, filepath.Join(root, "plain-next"), "package.json", ".next/cache/a")
	makeProject(t, filepath.Join(root, "py"), "pyproject.toml", ".pytest_cache/v/cache/nodeids", ".mypy_cache/3.13/module.data.json", "pkg/__pycache__/m.pyc", ".venv/pyvenv.cfg", ".venv/lib/x.py")
	makePythonToolCaches(t, filepath.Join(root, "py"))
	makeProject(t, filepath.Join(root, "ios"), "Podfile.lock", ".gitignore", "Pods/A/a.m")
	makeProject(t, filepath.Join(root, "ios-committed"), "Podfile.lock", "Pods/A/a.m")
	makeProject(t, filepath.Join(root, "ios-negated"), "Podfile.lock", ".gitignore", "Pods/A/a.m")
	if err := os.WriteFile(filepath.Join(root, "ios/.gitignore"), []byte("# deps\n/Pods/\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ios-negated/.gitignore"), []byte("/Pods/\n!Pods/Local\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ageTree(t, root)
	got := projectEntries(Run(context.Background(), projectOptions(home, root), nil))
	for _, want := range []string{"web/node_modules", "crate/target", "tool/.build", "android/build", "android/.gradle", "site/.next", "py/.pytest_cache", "py/.mypy_cache", "py/pkg/__pycache__", "py/.venv", "ios/Pods"} {
		e, ok := got[filepath.Join(root, want)]
		if !ok || !e.Removable || e.Root != root || e.RuleID == "" {
			t.Fatalf("missing artifact %s: %+v", want, got)
		}
	}
	for _, unwanted := range []string{"loose/node_modules", "plain-next/.next", "ios-committed/Pods", "ios-negated/Pods", "web/node_modules/left-pad"} {
		if _, ok := got[filepath.Join(root, unwanted)]; ok {
			t.Fatalf("listed %s without its evidence", unwanted)
		}
	}
	if e := got[filepath.Join(root, "web/node_modules")]; e.Name != "web / node_modules" {
		t.Fatalf("entry name does not identify the project: %q", e.Name)
	}
}

func TestActiveProjectsAndUnregisteredRootsAreSkipped(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Projects")
	makeProject(t, filepath.Join(root, "web"), "package.json", "package-lock.json", "README.md", "node_modules/a/index.js")
	ageTree(t, root)
	if got := projectEntries(Run(context.Background(), projectOptions(home), nil)); len(got) != 0 {
		t.Fatal("artifacts listed without a registered project root")
	}
	now := time.Now()
	for _, touch := range []string{"web/package-lock.json", "web/node_modules/a/index.js", "web/README.md"} {
		path := filepath.Join(root, touch)
		if err := os.Chtimes(path, now, now); err != nil {
			t.Fatal(err)
		}
		if got := projectEntries(Run(context.Background(), projectOptions(home, root), nil)); len(got) != 0 {
			t.Fatalf("recent change to %s did not keep the project", touch)
		}
		ageTree(t, root)
	}
	opts := projectOptions(home, root)
	opts.ProjectIdleDays = 365
	if got := projectEntries(Run(context.Background(), opts, nil)); len(got) != 0 {
		t.Fatal("idle-days setting ignored")
	}
}

func TestProjectWalkBoundaries(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Projects")
	makeProject(t, filepath.Join(root, "web"), "package.json", "node_modules/pkg/package.json", "node_modules/pkg/build/x", "node_modules/pkg/node_modules/y/z")
	makeProject(t, filepath.Join(home, "elsewhere"), "package.json", "node_modules/a/b")
	if err := os.Symlink(filepath.Join(home, "elsewhere"), filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	makeProject(t, filepath.Join(root, ".hidden/app"), "package.json", "node_modules/a/b")
	makeProject(t, filepath.Join(root, "App.app/Contents"), "package.json", "node_modules/a/b")
	makeProject(t, filepath.Join(root, "repo/.git/modules/x"), "package.json", "node_modules/a/b")
	deep := filepath.Join(root, "a/b/c/d/e/f/g/h/i")
	makeProject(t, deep, "package.json", "node_modules/a/b")
	ageTree(t, root)
	got := projectEntries(Run(context.Background(), projectOptions(home, root), nil))
	if len(got) != 1 {
		t.Fatalf("walk crossed a boundary: %v", got)
	}
	if _, ok := got[filepath.Join(root, "web/node_modules")]; !ok {
		t.Fatalf("expected only web/node_modules: %v", got)
	}
	for _, bad := range []string{filepath.Join(home, "Library"), home, filepath.Join(root, ".hidden")} {
		if err := ValidProjectRoot(bad, home); err == nil {
			t.Fatalf("unsafe project root accepted: %s", bad)
		}
	}
}

func TestProjectArtifactsRespectProtectionAndOwners(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Projects")
	makeProject(t, filepath.Join(root, "web"), "package.json", "node_modules/a/b")
	makeProject(t, filepath.Join(root, "crate"), "Cargo.toml", "target/debug/app")
	ageTree(t, root)
	opts := projectOptions(home, root)
	opts.ProtectedPaths = []string{filepath.Join(root, "web/node_modules/a")}
	opts.Process = func(_ context.Context, names []string) (bool, bool, error) { return names[0] == "cargo", true, nil }
	if got := projectEntries(Run(context.Background(), opts, nil)); len(got) != 0 {
		t.Fatalf("protected or owner-held artifacts listed: %v", got)
	}
	opts = projectOptions(home, root)
	opts.OpenFile = func(_ context.Context, path string) (bool, bool, error) {
		return filepath.Base(path) == "node_modules", true, nil
	}
	got := projectEntries(Run(context.Background(), opts, nil))
	if _, ok := got[filepath.Join(root, "web/node_modules")]; ok {
		t.Fatal("node_modules with an open file was listed")
	}
	if _, ok := got[filepath.Join(root, "crate/target")]; !ok {
		t.Fatal("unrelated artifact dropped")
	}
}

func TestOverlappingProjectRootsListEachArtifactOnce(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Projects")
	makeProject(t, filepath.Join(root, "web"), "package.json", "node_modules/a/b")
	ageTree(t, root)
	target := filepath.Join(root, "web/node_modules")
	cases := map[string][]string{
		"nested":          {root, filepath.Join(root, "web")},
		"nested reversed": {filepath.Join(root, "web"), root},
		"identical":       {root, root},
	}
	if variant := filepath.Join(home, "projects"); variant != root {
		if _, err := os.Stat(variant); err == nil {
			cases["case variant"] = []string{root, variant}
			cases["case variant reversed"] = []string{variant, root}
		} else {
			t.Log("case-sensitive filesystem: skipping case-variant sub-cases")
		}
	}
	for name, roots := range cases {
		t.Run(name, func(t *testing.T) {
			r := Run(context.Background(), projectOptions(home, roots...), nil)
			count := 0
			for _, e := range r.Entries {
				if e.Category == "构建产物" && strings.EqualFold(e.Path, target) {
					count++
				}
			}
			if count != 1 {
				t.Fatalf("%s listed %d times for roots %v", target, count, roots)
			}
			if len(r.Warnings) != 0 {
				t.Fatalf("covered root produced warnings: %v", r.Warnings)
			}
		})
	}
}

func TestProjectDirectoryBudgetMarksResultTruncated(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Projects")
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	old := maxProjectDirs
	maxProjectDirs = 3
	t.Cleanup(func() { maxProjectDirs = old })
	r := Run(context.Background(), projectOptions(home, root), nil)
	if !r.Truncated || len(r.Warnings) == 0 {
		t.Fatalf("budget exhaustion not recorded: truncated=%v warnings=%v", r.Truncated, r.Warnings)
	}
}

func TestProjectWalkDoesNotEnterUnmatchedArtifacts(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Projects")
	makeProject(t, filepath.Join(root, "loose"), "node_modules/inner/package.json", "node_modules/inner/node_modules/x")
	makeProject(t, filepath.Join(root, "envs/.venv/app"), "package.json", "node_modules/a/b")
	ageTree(t, root)
	if got := projectEntries(Run(context.Background(), projectOptions(home, root), nil)); len(got) != 0 {
		t.Fatalf("walk entered an unmatched artifact directory: %v", got)
	}
}

func TestProjectWalkDepthLimitIsInclusive(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Projects")
	makeProject(t, filepath.Join(root, "a/b/c/d/e/f/g"), "package.json", "node_modules/a/b")
	ageTree(t, root)
	got := projectEntries(Run(context.Background(), projectOptions(home, root), nil))
	if _, ok := got[filepath.Join(root, "a/b/c/d/e/f/g/node_modules")]; !ok || len(got) != 1 {
		t.Fatalf("artifact at the depth limit missing: %v", got)
	}
}

func TestProjectOwnerProbeErrorIsCachedPerRule(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Projects")
	makeProject(t, filepath.Join(root, "one"), "Cargo.toml", "target/debug/app")
	makeProject(t, filepath.Join(root, "two"), "Cargo.toml", "target/debug/app")
	ageTree(t, root)
	opts := projectOptions(home, root)
	probes := 0
	opts.Process = func(context.Context, []string) (bool, bool, error) {
		probes++
		return false, false, os.ErrPermission
	}
	if got := projectEntries(Run(context.Background(), opts, nil)); len(got) != 0 {
		t.Fatalf("artifacts listed although owner check failed: %v", got)
	}
	if probes != 1 {
		t.Fatalf("owner probe repeated %d times for one rule", probes)
	}
}

func TestProjectCheckErrorsWarnOnceAndKeepWalking(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Projects")
	makeProject(t, filepath.Join(root, "one"), "Cargo.toml", "package.json", "target/debug/app", "node_modules/a/b")
	makeProject(t, filepath.Join(root, "two"), "Cargo.toml", "target/debug/app")
	makeProject(t, filepath.Join(root, "three"), "package.json", "node_modules/a/b")
	ageTree(t, root)
	opts := projectOptions(home, root)
	opts.Process = func(_ context.Context, names []string) (bool, bool, error) {
		if names[0] == "cargo" {
			return false, false, os.ErrPermission
		}
		return false, true, nil
	}
	r := Run(context.Background(), opts, nil)
	got := projectEntries(r)
	for _, want := range []string{"one/node_modules", "three/node_modules"} {
		if _, ok := got[filepath.Join(root, want)]; !ok {
			t.Fatalf("probe error for another rule dropped %s: %v", want, got)
		}
	}
	if len(got) != 2 || len(r.Warnings) != 1 {
		t.Fatalf("probe error: entries=%v warnings=%v", got, r.Warnings)
	}

	opts = projectOptions(home, root)
	opts.OpenFile = func(_ context.Context, path string) (bool, bool, error) {
		if filepath.Base(path) == "node_modules" {
			return false, false, os.ErrPermission
		}
		return false, true, nil
	}
	r = Run(context.Background(), opts, nil)
	got = projectEntries(r)
	for _, want := range []string{"one/target", "two/target"} {
		if _, ok := got[filepath.Join(root, want)]; !ok {
			t.Fatalf("open-file error dropped %s: %v", want, got)
		}
	}
	if len(got) != 2 || len(r.Warnings) != 1 {
		t.Fatalf("open-file error: entries=%v warnings=%v", got, r.Warnings)
	}
}

func TestProjectRootsCannotReachHomeLibrary(t *testing.T) {
	parent := testDir(t)
	home := filepath.Join(parent, "home")
	makeProject(t, filepath.Join(home, "Library/Application Support/Tool"), "pyproject.toml", "venv/pyvenv.cfg")
	makeProject(t, filepath.Join(home, "Library/Foo"), "package.json", "node_modules/a/b")
	makeProject(t, filepath.Join(home, ".Trash/web"), "package.json", "node_modules/a/b")
	makeProject(t, filepath.Join(home, "Code/web"), "package.json", "node_modules/a/b")
	ageTree(t, parent)
	if err := ValidProjectRoot(parent, home); err == nil {
		t.Fatal("ancestor of home accepted as a project root")
	}
	for _, variant := range []string{filepath.Join(parent, "HOME"), filepath.Join(parent, "HOME/Library"), filepath.Join(home, "library")} {
		if _, err := os.Stat(variant); err != nil {
			t.Logf("case-sensitive filesystem: skipping %s", variant)
			continue
		}
		if err := ValidProjectRoot(variant, home); err == nil {
			t.Fatalf("case variant accepted as a project root: %s", variant)
		}
	}
	set, err := rules.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	var r Result
	var got []string
	add := func(e Entry) error { got = append(got, e.Path); return nil }
	opts := projectOptions(home)
	opts.Now = time.Now()
	if err := walkProjects(context.Background(), opts, set, &r, func(int64) {}, add, []string{parent}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != filepath.Join(home, "Code/web/node_modules") {
		t.Fatalf("walk of a root containing home listed protected locations: %v", got)
	}
}

func TestProjectWalkHonorsPreserveRules(t *testing.T) {
	home := testDir(t)
	downloads := filepath.Join(home, "Downloads")
	makeProject(t, filepath.Join(downloads, "keep/web"), "package.json", "node_modules/a/b")
	makeProject(t, filepath.Join(downloads, "web"), "package.json", "node_modules/a/b")
	ageTree(t, home)
	set, err := rules.Load([]byte(`{"schemaVersion":1,"version":"test.1","rules":[
{"id":"p.node","name":"Node","kind":"cleanup","modes":["deep"],"target":{"base":"project_roots","path":""},"category":"构建产物","reason":"npm install","artifact":"node_modules","markers":[["package.json"]]},
{"id":"keep","name":"Keep","kind":"preserve","modes":["deep"],"target":{"base":"downloads","path":"keep"},"reason":"keep"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	opts := projectOptions(home, downloads)
	opts.Rules = set
	got := projectEntries(Run(context.Background(), opts, nil))
	if _, ok := got[filepath.Join(downloads, "web/node_modules")]; !ok || len(got) != 1 {
		t.Fatalf("preserve rule ignored by project walk: %v", got)
	}
}

func TestRecyclingOneArtifactKeepsSiblingsRecyclable(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Projects")
	py := filepath.Join(root, "py")
	trashDir := testDir(t)
	scan := func() []Entry {
		t.Helper()
		makeProject(t, py, "pyproject.toml", "main.py", ".pytest_cache/v/cache/nodeids", ".mypy_cache/3.13/module.data.json", ".venv/pyvenv.cfg")
		makePythonToolCaches(t, py)
		ageTree(t, root)
		var out []Entry
		for _, e := range projectEntries(Run(context.Background(), projectOptions(home, root), nil)) {
			out = append(out, e)
		}
		if len(out) != 3 {
			t.Fatalf("expected three artifacts: %v", out)
		}
		return out
	}
	trash := func(p string) error { return os.Rename(p, filepath.Join(trashDir, filepath.Base(p))) }
	if report := Recycle(context.Background(), scan(), trash); report.Moved != 3 {
		t.Fatalf("recycling one artifact blocked its siblings: %+v", report)
	}
	entries := scan()
	now := time.Now()
	if err := os.Chtimes(filepath.Join(py, "main.py"), now, now); err != nil {
		t.Fatal(err)
	}
	report := Recycle(context.Background(), entries, func(string) error { t.Fatal("recycled an active project"); return nil })
	if report.Moved != 0 || len(report.Failed) != 3 {
		t.Fatalf("edited project file did not keep artifacts: %+v", report)
	}
}

func TestMissingProjectRootWarnsInChinese(t *testing.T) {
	home := testDir(t)
	missing := filepath.Join(home, "gone")
	r := Run(context.Background(), projectOptions(home, missing), nil)
	if len(r.Warnings) != 1 || r.Warnings[0] != "项目目录不存在："+missing {
		t.Fatalf("missing root warning: %v", r.Warnings)
	}
}

func TestProjectWalkReportsProgress(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Projects")
	makeProject(t, filepath.Join(root, "web"), "package.json", "node_modules/a/b")
	ageTree(t, root)
	seen := false
	Run(context.Background(), projectOptions(home, root), func(p Progress) {
		if p.Phase == "检查构建产物" && (p.Path == root || within(root, p.Path)) {
			seen = true
		}
	})
	if !seen {
		t.Fatal("project walk did not report progress")
	}
}

func TestRecycleRechecksProjectEvidenceAndActivity(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Projects")
	scanWeb := func() Entry {
		t.Helper()
		makeProject(t, filepath.Join(root, "web"), "package.json", "node_modules/a/b")
		ageTree(t, root)
		e, ok := projectEntries(Run(context.Background(), projectOptions(home, root), nil))[filepath.Join(root, "web/node_modules")]
		if !ok {
			t.Fatal("artifact not listed")
		}
		return e
	}
	refuse := func(e Entry, why string) {
		t.Helper()
		report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatalf("recycled after %s", why); return nil })
		if report.Moved != 0 || len(report.Failed) != 1 || !strings.Contains(report.Failed[0], "项目近期有活动或已不符合规则") {
			t.Fatalf("%s: %+v", why, report)
		}
	}
	scanOne := func(path string) Entry {
		t.Helper()
		ageTree(t, root)
		e, ok := projectEntries(Run(context.Background(), projectOptions(home, root), nil))[path]
		if !ok {
			t.Fatalf("%s not listed", path)
		}
		return e
	}
	old := time.Now().AddDate(0, 0, -30)
	e := scanWeb()
	if err := os.Remove(filepath.Join(root, "web/package.json")); err != nil {
		t.Fatal(err)
	}
	refuse(e, "marker removed")
	e = scanWeb()
	now := time.Now()
	if err := os.Chtimes(filepath.Join(root, "web/package.json"), now, now); err != nil {
		t.Fatal(err)
	}
	refuse(e, "project became active")

	writeFile(t, filepath.Join(root, "web/package-lock.json"), "x")
	e = scanWeb()
	if err := os.Chtimes(filepath.Join(root, "web/package-lock.json"), now, now); err != nil {
		t.Fatal(err)
	}
	refuse(e, "activity file touched")

	ios := filepath.Join(root, "ios")
	writeFile(t, filepath.Join(ios, "Podfile.lock"), "x")
	writeFile(t, filepath.Join(ios, "Pods/A/a.m"), "x")
	writeFile(t, filepath.Join(ios, ".gitignore"), "Pods/\n")
	e = scanOne(filepath.Join(ios, "Pods"))
	writeFile(t, filepath.Join(ios, ".gitignore"), "build/\n")
	if err := os.Chtimes(filepath.Join(ios, ".gitignore"), old, old); err != nil {
		t.Fatal(err)
	}
	refuse(e, ".gitignore entry removed")

	py := filepath.Join(root, "py")
	writeFile(t, filepath.Join(py, "pyproject.toml"), "x")
	writeFile(t, filepath.Join(py, "pkg/__pycache__/m.pyc"), "x")
	e = scanOne(filepath.Join(py, "pkg/__pycache__"))
	if err := os.Remove(filepath.Join(py, "pyproject.toml")); err != nil {
		t.Fatal(err)
	}
	refuse(e, "ancestor marker removed")

	writeFile(t, filepath.Join(py, "pyproject.toml"), "x")
	writeFile(t, filepath.Join(py, ".venv/pyvenv.cfg"), "x")
	e = scanOne(filepath.Join(py, ".venv"))
	if err := os.Remove(filepath.Join(py, ".venv/pyvenv.cfg")); err != nil {
		t.Fatal(err)
	}
	// The evidence lies inside the artifact, so Recycle's snapshot check fails
	// first; the project check must reject it on its own as well.
	if report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("recycled without pyvenv.cfg"); return nil }); report.Moved != 0 {
		t.Fatalf("contains evidence removed: %+v", report)
	}
	snap, err := snapshot(context.Background(), e.Path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.policy.validate(context.Background(), e, snap, newRecycleChecks()); err == nil || !strings.Contains(err.Error(), "项目近期有活动或已不符合规则") {
		t.Fatalf("project check accepted a venv without pyvenv.cfg: %v", err)
	}

	e = scanWeb()
	var moved []string
	if report := Recycle(context.Background(), []Entry{e}, func(p string) error { moved = append(moved, p); return nil }); report.Moved != 1 || moved[0] != e.Path {
		t.Fatalf("idle artifact not recyclable: %+v", report)
	}
}
