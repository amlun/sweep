package scan

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestRebuildableToolCachesStayWhileTheirOwnerRuns(t *testing.T) {
	home := testDir(t)
	for _, rel := range []string{
		".gradle/caches/modules/lib.jar",
		".cargo/registry/cache/index/crate.crate",
		".cargo/registry/src/crate/src/lib.rs",
		".bun/install/cache/pkg.tgz",
		"Library/Caches/Yarn/pkg.tgz",
		"Library/Caches/CocoaPods/Specs/pod.tar.gz",
		"Library/Caches/org.swift.swiftpm/repositories/pkg",
		"Library/Caches/org.carthage.CarthageKit/dependencies/lib",
	} {
		writeFile(t, filepath.Join(home, rel), "cached")
	}
	ageTree(t, home)
	idle := func(context.Context, []string) (bool, bool, error) { return false, true, nil }
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: idle, OpenFile: func(context.Context, string) (bool, bool, error) { return false, true, nil }}, nil)
	found := map[string]bool{}
	for _, e := range r.Entries {
		if e.Removable {
			found[e.RuleID] = true
		}
		if e.RuleID == "developer.cargo-registry-cache" && filepath.Base(e.Path) == "lib.rs" {
			t.Fatal("cargo source checkout was offered for cleanup")
		}
	}
	for _, id := range []string{"developer.gradle-caches", "developer.cargo-registry-cache", "developer.bun-cache", "developer.yarn-cache", "developer.cocoapods-cache", "developer.swiftpm-cache", "developer.carthage-cache"} {
		if !found[id] {
			t.Fatalf("missing idle cache %s: %+v", id, r.Entries)
		}
	}
	gradle := func(_ context.Context, names []string) (bool, bool, error) {
		for _, name := range names {
			if name == "gradle" || name == "GradleDaemon" {
				return true, true, nil
			}
		}
		return false, true, nil
	}
	r = Run(context.Background(), Options{Mode: Deep, Home: home, Process: gradle, OpenFile: func(context.Context, string) (bool, bool, error) { return false, true, nil }}, nil)
	var held bool
	for _, e := range r.Entries {
		if e.RuleID == "developer.gradle-caches" {
			if e.Removable || !held && e.Name != "caches" {
				t.Fatalf("gradle cache was not held as a whole: %+v", e)
			}
			held = true
		}
		if e.RuleID == "developer.yarn-cache" && !e.Removable {
			t.Fatal("yarn cache was held because gradle was running")
		}
	}
	if !held {
		t.Fatal("running gradle did not keep its cache")
	}
	pod := func(_ context.Context, names []string) (bool, bool, error) {
		for _, name := range names {
			if name == "pod" {
				return true, true, nil
			}
		}
		return false, true, nil
	}
	r = Run(context.Background(), Options{Mode: Deep, Home: home, Process: pod, OpenFile: func(context.Context, string) (bool, bool, error) { return false, true, nil }}, nil)
	held = false
	for _, e := range r.Entries {
		if e.RuleID == "developer.cocoapods-cache" {
			held = !e.Removable
		}
		if e.RuleID == "developer.swiftpm-cache" && !e.Removable {
			t.Fatal("swift package cache was held because CocoaPods was running")
		}
	}
	if !held {
		t.Fatal("running pod did not keep its cache")
	}
}

func TestMoleAlignedPythonCachesAreScopedAndPoetryEnvironmentsStayProtected(t *testing.T) {
	home := testDir(t)
	fixtures := map[string]string{
		".cache/pypoetry/artifacts/pkg.whl":                   "developer.poetry-artifacts.xdg",
		".cache/pypoetry/cache/packages/pkg.whl":              "developer.poetry-packages.xdg",
		".cache/ruff/0.1.0/cache.db":                          "developer.ruff-cache",
		".cache/mypy/3.12/pkg.data.json":                      "developer.mypy-cache",
		"Library/Caches/pypoetry/artifacts/pkg.whl":           "developer.poetry-artifacts.macos",
		"Library/Caches/pypoetry/cache/repositories/cache.db": "developer.poetry-packages.macos",
	}
	for rel := range fixtures {
		writeFile(t, filepath.Join(home, rel), "rebuildable cache")
	}
	for _, rel := range []string{
		"Library/Caches/pypoetry/virtualenvs/project/bin/python",
		".cache/pypoetry/virtualenvs/project/bin/python",
		".cache/poetry/virtualenvs/project/bin/python",
		".cache/poetry/custom-envs/project/bin/python",
	} {
		writeFile(t, filepath.Join(home, rel), "project environment")
	}
	ageTree(t, home)

	idle := func(context.Context, []string) (bool, bool, error) { return false, true, nil }
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: idle, RunningBundles: closedBrowserBundles}, nil)
	wantRoots := map[string]string{
		"developer.poetry-artifacts.xdg":   filepath.Join(home, ".cache/pypoetry/artifacts"),
		"developer.poetry-packages.xdg":    filepath.Join(home, ".cache/pypoetry/cache"),
		"developer.ruff-cache":             filepath.Join(home, ".cache/ruff"),
		"developer.mypy-cache":             filepath.Join(home, ".cache/mypy"),
		"developer.poetry-artifacts.macos": filepath.Join(home, "Library/Caches/pypoetry/artifacts"),
		"developer.poetry-packages.macos":  filepath.Join(home, "Library/Caches/pypoetry/cache"),
	}
	found := make(map[string]bool)
	for _, entry := range r.Entries {
		if root, ok := wantRoots[entry.RuleID]; ok {
			rel, err := filepath.Rel(root, entry.Path)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || !entry.Removable {
				t.Fatalf("cache did not use its narrow guarded rule: %+v, root %s", entry, root)
			}
			found[entry.RuleID] = true
		}
		if strings.Contains(entry.Path, "/virtualenvs") || strings.Contains(entry.Path, "/.cache/poetry/") {
			t.Fatalf("Poetry virtual environment appeared in cleanup results: %+v", entry)
		}
	}
	if len(found) != len(wantRoots) {
		t.Fatalf("missing guarded Python cache results: found=%v entries=%+v", found, r.Entries)
	}

	poetryRunning := func(_ context.Context, names []string) (bool, bool, error) {
		for _, name := range names {
			if name == "poetry" {
				return true, true, nil
			}
		}
		return false, true, nil
	}
	r = Run(context.Background(), Options{Mode: Deep, Home: home, Process: poetryRunning}, nil)
	for _, entry := range r.Entries {
		if strings.Contains(entry.RuleID, "poetry") && entry.Removable {
			t.Fatalf("running Poetry task was offered for cleanup: %+v", entry)
		}
	}

	unknown := func(context.Context, []string) (bool, bool, error) { return false, false, nil }
	r = Run(context.Background(), Options{Mode: Deep, Home: home, Process: unknown}, nil)
	for _, entry := range r.Entries {
		if _, guarded := wantRoots[entry.RuleID]; guarded && entry.Removable {
			t.Fatalf("cache was offered when its owner state was unknown: %+v", entry)
		}
	}
}
