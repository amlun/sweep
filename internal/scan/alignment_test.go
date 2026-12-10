package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/rules"
)

func TestAlignedArtifactsEvidenceAndRevalidation(t *testing.T) {
	for _, artifact := range []string{"dist", ".turbo", ".output", ".astro", ".angular", ".expo", ".dart_tool", "zig-cache", "zig-out", "coverage", ".tox", ".nox", "vendor", "obj", ".cxx", ".terragrunt-cache"} {
		t.Run(artifact, func(t *testing.T) {
			home := testDir(t)
			root := filepath.Join(home, "Projects")
			project := filepath.Join(root, "example")
			files := []string{"package.json", "turbo.json", "nuxt.config.ts", "astro.config.ts", "angular.json", "app.json", "pubspec.yaml", "build.zig", "tox.ini", "noxfile.py", "go.mod", "go.sum", "example.csproj", "build.gradle", "CMakeLists.txt", "terragrunt.hcl", artifact + "/output"}
			makeProject(t, project, files...)
			writeFile(t, filepath.Join(project, "package.json"), `{"devDependencies":{"turbo":"1","nuxt":"1","astro":"1","@angular/core":"1","expo":"1"}}`)
			writeFile(t, filepath.Join(project, ".gitignore"), artifact+"/\n")
			if artifact == "vendor" {
				writeFile(t, filepath.Join(project, "vendor/modules.txt"), "# example.com/dependency v1.0.0\n## explicit; go 1.22\nexample.com/dependency\n")
			}
			if artifact == "obj" {
				writeFile(t, filepath.Join(project, "obj/project.assets.json"), "{}")
			}
			projectGit(t, project, "init", "--quiet")
			ageTree(t, root)
			opts := projectOptions(home, root)
			e := projectEntries(Run(context.Background(), opts, nil))[filepath.Join(project, artifact)]
			if !e.Removable {
				t.Fatalf("artifact missing: %+v", e)
			}
			// Ignore evidence must be reread even though the artifact is unchanged.
			writeFile(t, filepath.Join(project, ".gitignore"), "# no longer ignored\n")
			ageTree(t, root)
			moved := false
			report := Recycle(context.Background(), []Entry{e}, func(string) error { moved = true; return nil })
			if moved || report.Moved != 0 {
				t.Fatal("recycled without current evidence")
			}
		})
	}
}

func TestResidualOwnershipProtectionAndExecution(t *testing.T) {
	home := testDir(t)
	path := filepath.Join(home, "Library/Application Support/com.example.removed")
	writeFile(t, filepath.Join(path, "personal.db"), "personal")
	opts := projectOptions(home)
	ids := map[string]struct{}{}
	opts.InstalledBundleIDs = func(context.Context) (map[string]struct{}, error) { return ids, nil }
	result := Run(context.Background(), opts, nil)
	var e Entry
	for _, item := range result.Entries {
		if item.Path == path {
			e = item
		}
	}
	if !e.Removable || e.Category != "应用残留" {
		t.Fatalf("missing residual: %+v", result)
	}
	ids["com.example.removed"] = struct{}{}
	if report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("reinstalled app data recycled"); return nil }); report.Moved != 0 {
		t.Fatal(report)
	}
	delete(ids, "com.example.removed")
	opts.ProtectedPaths = []string{filepath.Join(path, "personal.db")}
	for _, item := range Run(context.Background(), opts, nil).Entries {
		if item.Path == path && item.Removable {
			t.Fatal("protected descendant ignored")
		}
	}
	opts.ProtectedPaths = nil
	healthy := Run(context.Background(), opts, nil)
	found := false
	for _, item := range healthy.Entries {
		if item.Path == path && item.Category == "应用残留" && item.Removable {
			found = true
		}
	}
	if !found {
		t.Fatal("healthy index did not find fixture", healthy)
	}
	opts.InstalledBundleIDs = func(context.Context) (map[string]struct{}, error) { return nil, errors.New("incomplete") }
	incomplete := Run(context.Background(), opts, nil)
	if len(incomplete.Warnings) == 0 {
		t.Fatal("missing incomplete-index warning")
	}
	found = false
	for _, item := range incomplete.Entries {
		if item.Path == path {
			found = true
		}
		if item.Category == "应用残留" || item.Path == path && item.Removable {
			t.Fatal("incomplete index accepted")
		}
	}
	if !found {
		t.Fatal("uncertain ownership was hidden")
	}
	for _, id := range []string{"com.apple.finder", "group.com.example.app", "app.amlun.sweep", "com.example.editor.helper"} {
		if residualID(id, map[string]struct{}{"com.example.editor": {}}) {
			t.Fatal("unsafe residual", id)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if !Run(ctx, opts, nil).Canceled {
		t.Fatal("cancel ignored")
	}
}

func TestKnownLocationsReadOnlyAndOldDownloads(t *testing.T) {
	home := testDir(t)
	writeFile(t, filepath.Join(home, "Library/Developer/CoreSimulator/data"), "simulator")
	writeFile(t, filepath.Join(home, "Downloads/old.zip"), "old")
	writeFile(t, filepath.Join(home, "Downloads/recent.txt"), "recent")
	old := time.Now().AddDate(0, 0, -100)
	if err := os.Chtimes(filepath.Join(home, "Downloads/old.zip"), old, old); err != nil {
		t.Fatal(err)
	}
	opts := Options{Mode: Space, Home: home, Scope: KnownLocationsScope, Now: time.Now(), Limit: 100}
	var entries []Entry
	err := measureKnownLocations(context.Background(), opts, &Result{}, func(int64) {}, func(e Entry) error { entries = append(entries, e); return nil }, []struct{ name, path string }{{"iOS 模拟器", "Library/Developer/CoreSimulator"}, {"90 天以上旧下载", "Downloads"}})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if e.Removable || Revalidate(context.Background(), e) == nil {
			t.Fatal("view entry gained removal authority")
		}
		switch e.Name {
		case "iOS 模拟器":
			seen[e.Name] = true
			if e.Size != 9 {
				t.Fatal(e)
			}
		case "90 天以上旧下载":
			seen[e.Name] = true
			if e.Size != 3 {
				t.Fatal(e)
			}
		}
	}
	if !seen["iOS 模拟器"] || !seen["90 天以上旧下载"] {
		t.Fatalf("missing known locations: %+v", entries)
	}
	if !oldLocationTree(context.Background(), filepath.Join(home, "Downloads/old.zip"), time.Now().AddDate(0, 0, -90)) || oldLocationTree(context.Background(), filepath.Join(home, "Downloads/recent.txt"), time.Now().AddDate(0, 0, -90)) {
		t.Fatal("download age check")
	}
	set, _ := rules.Builtin()
	if len(set.Projects("deep")) != 32 {
		t.Fatal("artifact inventory")
	}
}

func TestDefaultProjectRootsMergeAndArtifactSafety(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Projects")
	project := filepath.Join(root, "example")
	makeProject(t, project, "package.json", "dist/index.js", "vendor/source.go")
	writeFile(t, filepath.Join(project, ".gitignore"), "dist/\nvendor/\n")
	projectGit(t, project, "init", "--quiet")
	ageTree(t, root)
	roots := DefaultProjectRoots(home, []string{root})
	if len(roots) != 1 {
		t.Fatal(roots)
	}
	opts := projectOptions(home, root, project)
	entries := projectEntries(Run(context.Background(), opts, nil))
	path := filepath.Join(project, "dist")
	if !entries[path].Removable || len(entries) != 1 {
		t.Fatal("duplicates or source vendor offered", entries)
	}
	opts.ProtectedPaths = []string{filepath.Join(path, "index.js")}
	if projectEntries(Run(context.Background(), opts, nil))[path].Removable {
		t.Fatal("protected descendant")
	}
	opts.ProtectedPaths = nil
	projectGit(t, project, "add", "-f", "dist/index.js")
	if projectEntries(Run(context.Background(), opts, nil))[path].Removable {
		t.Fatal("tracked output offered")
	}
	projectGit(t, project, "rm", "--cached", "-f", "dist/index.js")
	writeFile(t, filepath.Join(path, "nested/.git/config"), "nested repository")
	ageTree(t, root)
	if projectEntries(Run(context.Background(), opts, nil))[path].Removable {
		t.Fatal("nested repository offered")
	}
}

func TestOldDownloadsIncompleteChecksArePartial(t *testing.T) {
	for _, failure := range []string{"read", "budget"} {
		t.Run(failure, func(t *testing.T) {
			home := testDir(t)
			path := filepath.Join(home, "Downloads/old/data")
			writeFile(t, path, "old download")
			old := time.Now().AddDate(0, 0, -100)
			if err := filepath.Walk(home, func(p string, _ os.FileInfo, err error) error {
				if err != nil {
					return err
				}
				return os.Chtimes(p, old, old)
			}); err != nil {
				t.Fatal(err)
			}
			savedStat, savedBudget := oldLocationLstat, maxProjectCheckNodes
			defer func() { oldLocationLstat = savedStat; maxProjectCheckNodes = savedBudget }()
			if failure == "read" {
				oldLocationLstat = func(p string) (os.FileInfo, error) {
					if p == filepath.Dir(path) {
						return nil, os.ErrPermission
					}
					return os.Lstat(p)
				}
			} else {
				maxProjectCheckNodes = 0
			}
			var entry Entry
			err := measureKnownLocations(context.Background(), Options{Home: home, Now: time.Now()}, &Result{}, func(int64) {}, func(e Entry) error { entry = e; return nil }, []struct{ name, path string }{{"旧下载", "Downloads"}})
			if err != nil || entry.State != Partial || entry.Removable {
				t.Fatalf("incomplete size presented as complete: %+v %v", entry, err)
			}
		})
	}
}

func TestIncompleteOwnershipPreservesPersonalDataAndAllowsCaches(t *testing.T) {
	for _, dir := range []string{"Caches", "Logs", "Application Support", "Containers"} {
		t.Run(dir, func(t *testing.T) {
			home := testDir(t)
			path := filepath.Join(home, "Library", dir, "com.example.cache")
			writeFile(t, filepath.Join(path, "data"), "data")
			ageTree(t, home)
			opts := projectOptions(home)
			opts.InstalledBundleIDs = func(context.Context) (map[string]struct{}, error) {
				return nil, errors.New("coverage unknown")
			}
			personal := dir == "Application Support" || dir == "Containers"
			set, err := rules.Builtin()
			if err != nil {
				t.Fatal(err)
			}
			owned, err := scanResiduals(context.Background(), opts, set, &Result{}, func(e Entry) error {
				if !personal || e.Path != path || e.Removable || e.Category != "应用数据" {
					t.Fatalf("unexpected uncertain entry: %+v", e)
				}
				return nil
			})
			if err != nil || isCoveredByProtection(path, owned) != personal {
				t.Fatalf("wrong ownership: %v %v", owned, err)
			}
			r := Run(context.Background(), opts, nil)
			if len(r.Entries) != 1 {
				t.Fatalf("missing or duplicate result: %+v", r)
			}
			e := r.Entries[0]
			if e.Path != path || e.Removable == personal || personal && e.Category != "应用数据" || !personal && e.RuleID != map[string]string{"Caches": "macos.user-caches", "Logs": "macos.user-logs"}[dir] {
				t.Fatalf("wrong cache/personal handling: %+v", e)
			}
			if !personal {
				if err := Revalidate(context.Background(), e); err != nil {
					t.Fatal(err)
				}
				writeFile(t, filepath.Join(path, "data"), "recent data")
				for _, recent := range Run(context.Background(), opts, nil).Entries {
					if recent.Removable {
						t.Fatalf("ordinary cache bypassed age: %+v", recent)
					}
				}
				if dir == "Logs" {
					ageTree(t, home)
					opts.OpenFile = func(context.Context, string) (bool, bool, error) { return true, true, nil }
					for _, busy := range Run(context.Background(), opts, nil).Entries {
						if busy.Removable {
							t.Fatalf("busy log offered: %+v", busy)
						}
					}
				}
			}
		})
	}
}
