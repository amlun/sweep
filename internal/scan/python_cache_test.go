package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func makePythonToolCaches(t *testing.T, project string) {
	t.Helper()
	for _, artifact := range []string{".pytest_cache", ".mypy_cache"} {
		writeFile(t, filepath.Join(project, artifact, "CACHEDIR.TAG"), cacheDirectorySignature+"\n# cache directory\n")
	}
	writeFile(t, filepath.Join(project, ".pytest_cache/v/cache/nodeids"), `["test_source.py::test_example"]`)
	writeFile(t, filepath.Join(project, ".mypy_cache/3.13/module.data.json"), `{}`)
}

func TestPythonCacheEvidenceRetainsAmbiguousOrBusyData(t *testing.T) {
	for _, artifact := range []string{".pytest_cache", ".mypy_cache"} {
		for _, state := range []string{"valid", "missing-tag", "invalid-tag", "symlink-tag", "missing-project", "owner-running", "owner-unknown", "open-unknown", "open-error", "busy", "protected-child", "recent-source"} {
			t.Run(artifact+"/"+state, func(t *testing.T) {
				home := testDir(t)
				project := filepath.Join(home, "Projects/py")
				makeProject(t, project, "pyproject.toml", "src/source.py")
				makePythonToolCaches(t, project)
				ageTree(t, project)
				path := filepath.Join(project, artifact)
				tag := filepath.Join(path, "CACHEDIR.TAG")
				opts := projectOptions(home, filepath.Join(home, "Projects"))
				switch state {
				case "missing-tag":
					if err := os.Remove(tag); err != nil {
						t.Fatal(err)
					}
				case "invalid-tag":
					writeFile(t, tag, "keep this note")
				case "symlink-tag":
					if err := os.Remove(tag); err != nil {
						t.Fatal(err)
					}
					outside := filepath.Join(testDir(t), "tag")
					writeFile(t, outside, cacheDirectorySignature)
					if err := os.Symlink(outside, tag); err != nil {
						t.Fatal(err)
					}
				case "missing-project":
					if err := os.Remove(filepath.Join(project, "pyproject.toml")); err != nil {
						t.Fatal(err)
					}
				case "owner-running":
					opts.Process = func(context.Context, []string) (bool, bool, error) { return true, true, nil }
				case "owner-unknown":
					opts.Process = func(context.Context, []string) (bool, bool, error) { return false, false, nil }
				case "open-unknown":
					opts.OpenFile = func(context.Context, string) (bool, bool, error) { return false, false, nil }
				case "open-error":
					opts.OpenFile = func(context.Context, string) (bool, bool, error) {
						return false, false, errors.New("unknown open files")
					}
				case "busy":
					opts.OpenFile = func(context.Context, string) (bool, bool, error) { return true, true, nil }
				case "protected-child":
					opts.ProtectedPaths = []string{tag}
				case "recent-source":
					if err := os.Chtimes(filepath.Join(project, "src/source.py"), time.Now(), time.Now()); err != nil {
						t.Fatal(err)
					}
				}
				result := Run(context.Background(), opts, nil)
				e, found := projectEntries(result)[path]
				if state == "valid" {
					if !found || !e.Removable {
						t.Fatalf("known cache was not available: %+v", result)
					}
					if err := Revalidate(context.Background(), e); err != nil {
						t.Fatal(err)
					}
				} else if found && e.Removable {
					t.Fatalf("unsafe %s cache offered: %+v", state, e)
				}
			})
		}
	}
}

func TestPytestCacheKeepsPluginDataAndUnknownLayouts(t *testing.T) {
	for _, extra := range []string{"d/plugin/database.sql", "v/plugin/state.json", "v/cache/plugin-state", "v/cache/nodeids/notes.txt", "source.py", "README.md", ".gitignore"} {
		t.Run(extra, func(t *testing.T) {
			home := testDir(t)
			project := filepath.Join(home, "Projects/py")
			makeProject(t, project, "pyproject.toml")
			makePythonToolCaches(t, project)
			cache := filepath.Join(project, ".pytest_cache")
			if strings.HasPrefix(extra, "v/cache/nodeids/") {
				if err := os.Remove(filepath.Join(cache, "v/cache/nodeids")); err != nil {
					t.Fatal(err)
				}
			}
			writeFile(t, filepath.Join(cache, extra), "potentially necessary data")
			ageTree(t, project)
			result := Run(context.Background(), projectOptions(home, filepath.Join(home, "Projects")), nil)
			if e, found := projectEntries(result)[cache]; found && e.Removable {
				t.Fatalf("plugin/user data classified as built-in cache: %+v", e)
			}
		})
	}
}

func TestPytestCachePayloadFormats(t *testing.T) {
	for _, tc := range []struct {
		name, data string
		want       bool
	}{
		{"nodeids", `[]`, true}, {"nodeids", `["test.py::test_case"]`, true}, {"nodeids", `[123]`, false}, {"nodeids", `null`, false},
		{"lastfailed", `{"test.py::test_case":true}`, true}, {"lastfailed", `{"test.py::test_case":false}`, true}, {"lastfailed", `{"test":42}`, false}, {"lastfailed", `{"custom-data":null}`, false}, {"lastfailed", `null`, false},
		{"stepwise", `null`, true}, {"stepwise", `"test.py::test_case"`, true}, {"stepwise", `[]`, true}, {"stepwise", `["user data"]`, false},
		{"stepwise", `{"last_failed":null,"last_test_count":2,"last_cache_date_str":"2026-01-01T00:00:00"}`, true},
		{"stepwise", `{"last_failed":null,"last_test_count":null,"last_cache_date_str":"2026-01-01T00:00:00"}`, true},
		{"stepwise", `{"last_failed":null,"last_test_count":-1,"last_cache_date_str":"2026-01-01T00:00:00"}`, false},
		{"stepwise", `{"last_failed":null,"last_test_count":2,"last_cache_date_str":"not a timestamp"}`, false},
		{"stepwise", `{"last_failed":null,"last_test_count":2,"last_cache_date_str":"date","custom":"keep"}`, false},
		{"stepwise", `{}`, false}, {"nodeids", `[] {}`, false}, {"plugin", `[]`, false}, {"nodeids", ``, false},
	} {
		if got := pytestCachePayload(tc.name, []byte(tc.data)); got != tc.want {
			t.Fatalf("%s %s got=%v want=%v", tc.name, tc.data, got, tc.want)
		}
	}
}

func TestPytestCacheRechecksUnknownDataBeforeRecycle(t *testing.T) {
	home := testDir(t)
	project := filepath.Join(home, "Projects/py")
	makeProject(t, project, "pyproject.toml")
	makePythonToolCaches(t, project)
	ageTree(t, project)
	cache := filepath.Join(project, ".pytest_cache")
	e, ok := projectEntries(Run(context.Background(), projectOptions(home, filepath.Join(home, "Projects")), nil))[cache]
	if !ok || !e.Removable {
		t.Fatal("missing cache fixture")
	}
	writeFile(t, filepath.Join(cache, "d/plugin/database.sql"), "must keep")
	ageTree(t, project)
	if err := e.policy.project.validate(context.Background(), cache); !errors.Is(err, errProjectEvidence) {
		t.Fatalf("unknown plugin data accepted by execution policy: %v", err)
	}
	report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("recycled custom pytest data"); return nil })
	if report.Moved != 0 || report.Unprocessed != 1 {
		t.Fatalf("invalid preservation report: %+v", report)
	}
}
