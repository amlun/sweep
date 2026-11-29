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

var evidenceArtifacts = []string{".ruff_cache", ".parcel-cache", ".svelte-kit"}

func evidenceProject(t *testing.T, home, artifact string) string {
	t.Helper()
	project := filepath.Join(home, "Projects", strings.TrimPrefix(artifact, "."))
	files := []string{"src/source.txt", artifact + "/record"}
	switch artifact {
	case ".ruff_cache":
		files = append(files, "pyproject.toml", artifact+"/CACHEDIR.TAG")
	case ".parcel-cache":
		files = append(files, "package.json", artifact+"/data.mdb")
	case ".svelte-kit":
		files = append(files, "package.json", "svelte.config.js", artifact+"/tsconfig.json")
	}
	makeProject(t, project, files...)
	switch artifact {
	case ".ruff_cache":
		writeFile(t, filepath.Join(project, artifact, "CACHEDIR.TAG"), cacheDirectorySignature+"\n# Ruff cache\n")
	case ".parcel-cache":
		writeFile(t, filepath.Join(project, "package.json"), `{"devDependencies":{"parcel":"^2.0.0"}}`)
	case ".svelte-kit":
		writeFile(t, filepath.Join(project, "package.json"), `{"devDependencies":{"@sveltejs/kit":"^2.0.0"}}`)
	}
	ageTree(t, project)
	return filepath.Join(project, artifact)
}

func TestNewProjectCachesRequireEvidenceAndSafetyChecks(t *testing.T) {
	for _, artifact := range evidenceArtifacts {
		t.Run(artifact, func(t *testing.T) {
			for _, state := range []string{"valid", "missing-marker", "invalid-evidence", "oversized-evidence", "symlink-evidence", "recent-source", "recent-cache", "owner-running", "owner-unknown", "owner-error", "busy", "open-unknown", "open-error", "protected-child", "symlink-artifact", "git-tracked", "nested-git"} {
				t.Run(state, func(t *testing.T) {
					home := testDir(t)
					path := evidenceProject(t, home, artifact)
					project := filepath.Dir(path)
					opts := projectOptions(home, filepath.Join(home, "Projects"))
					evidence := filepath.Join(project, "package.json")
					if artifact == ".ruff_cache" {
						evidence = filepath.Join(path, "CACHEDIR.TAG")
					}
					switch state {
					case "missing-marker":
						marker := filepath.Join(project, "package.json")
						if artifact == ".ruff_cache" {
							marker = filepath.Join(project, "pyproject.toml")
						}
						if err := os.Remove(marker); err != nil {
							t.Fatal(err)
						}
					case "invalid-evidence":
						writeFile(t, evidence, "not a valid cache signature or JSON")
					case "oversized-evidence":
						writeFile(t, evidence, strings.Repeat("x", maxProjectManifestBytes+1))
					case "symlink-evidence":
						target := filepath.Join(testDir(t), "outside")
						data, err := os.ReadFile(evidence)
						if err != nil {
							t.Fatal(err)
						}
						writeFile(t, target, string(data))
						if err := os.Remove(evidence); err != nil {
							t.Fatal(err)
						}
						if err := os.Symlink(target, evidence); err != nil {
							t.Fatal(err)
						}
					case "recent-source":
						if err := os.Chtimes(filepath.Join(project, "src/source.txt"), time.Now(), time.Now()); err != nil {
							t.Fatal(err)
						}
					case "recent-cache":
						if err := os.Chtimes(filepath.Join(path, "record"), time.Now(), time.Now()); err != nil {
							t.Fatal(err)
						}
					case "owner-running":
						opts.Process = func(context.Context, []string) (bool, bool, error) { return true, true, nil }
					case "owner-unknown":
						opts.Process = func(context.Context, []string) (bool, bool, error) { return false, false, nil }
					case "owner-error":
						opts.Process = func(context.Context, []string) (bool, bool, error) {
							return false, false, errors.New("cannot query owner")
						}
					case "busy":
						opts.OpenFile = func(context.Context, string) (bool, bool, error) { return true, true, nil }
					case "open-unknown":
						opts.OpenFile = func(context.Context, string) (bool, bool, error) { return false, false, nil }
					case "open-error":
						opts.OpenFile = func(context.Context, string) (bool, bool, error) {
							return false, false, errors.New("cannot query open files")
						}
					case "protected-child":
						opts.ProtectedPaths = []string{filepath.Join(path, "record")}
					case "symlink-artifact":
						moved := filepath.Join(testDir(t), "cache")
						if err := os.Rename(path, moved); err != nil {
							t.Fatal(err)
						}
						if err := os.Symlink(moved, path); err != nil {
							t.Fatal(err)
						}
					case "git-tracked":
						projectGit(t, project, "init", "--quiet")
						projectGit(t, project, "add", artifact+"/record")
						ageTree(t, project)
					case "nested-git":
						if err := os.Mkdir(filepath.Join(path, ".git"), 0700); err != nil {
							t.Fatal(err)
						}
						ageTree(t, project)
					}
					result := Run(context.Background(), opts, nil)
					entry, found := projectEntries(result)[path]
					if state == "valid" {
						if !found || !entry.Removable || entry.policy.project.cache != nil {
							t.Fatalf("missing independently revalidatable cache: %+v", result)
						}
						if err := Revalidate(context.Background(), entry); err != nil {
							t.Fatal(err)
						}
					} else if found && entry.Removable {
						t.Fatalf("unsafe %s cache offered: %+v", state, entry)
					}
				})
			}
		})
	}
}

func TestNewProjectCacheEvidenceIsRecheckedBeforeRecycle(t *testing.T) {
	for _, artifact := range evidenceArtifacts {
		t.Run(artifact, func(t *testing.T) {
			home := testDir(t)
			path := evidenceProject(t, home, artifact)
			entry, ok := projectEntries(Run(context.Background(), projectOptions(home, filepath.Join(home, "Projects")), nil))[path]
			if !ok || !entry.Removable {
				t.Fatal("missing fixture candidate")
			}
			evidence := filepath.Join(filepath.Dir(path), "package.json")
			if artifact == ".ruff_cache" {
				evidence = filepath.Join(path, "CACHEDIR.TAG")
			}
			info, err := os.Stat(evidence)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, evidence, `{"dependencies":{"other":"1"}}`)
			if err := os.Chtimes(evidence, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
			if err := entry.policy.project.validate(context.Background(), entry.Path); !errors.Is(err, errProjectEvidence) {
				t.Fatalf("lost semantic evidence accepted: %v", err)
			}
			report := Recycle(context.Background(), []Entry{entry}, func(string) error { t.Fatal("recycled cache with changed evidence"); return nil })
			if report.Moved != 0 || report.Unprocessed != 1 || len(report.Failed) != 1 {
				t.Fatalf("invalid report: %+v", report)
			}
		})
	}
}

func TestProjectManifestRequiresActualToolDependency(t *testing.T) {
	project := testDir(t)
	path := filepath.Join(project, "package.json")
	for _, tc := range []struct {
		data string
		want bool
	}{
		{`{"dependencies":{"parcel":"2"}}`, true},
		{`{"devDependencies":{"@parcel/core":"2"}}`, true},
		{`{"optionalDependencies":{"parcel":"2"}}`, true},
		{`{"scripts":{"parcel":"parcel build"}}`, false},
		{`{"dependencies":{"other-parcel":"2"}}`, false},
		{`{"dependencies":{"parcel":" "}}`, false},
		{`{"dependencies":{"parcel":true}}`, false},
		{`{"DEPENDENCIES":{"parcel":"2"}}`, false},
		{`{"DEVDEPENDENCIES":{"@parcel/core":"2"}}`, false},
		{`{"devDependencies":null,"dependencies":{"parcel":"2"}}`, true},
		{`{"dependencies":{"parcel":"2"}} {}`, false},
		{`null`, false},
	} {
		writeFile(t, path, tc.data)
		if got := projectDeclaresTool(project, "parcel", "@parcel/core"); got != tc.want {
			t.Fatalf("data=%q got=%t want=%t", tc.data, got, tc.want)
		}
	}
}
