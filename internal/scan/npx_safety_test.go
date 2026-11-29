package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNpxCacheRequiresCoherentLockAndKnownLayout(t *testing.T) {
	for _, state := range []string{"lock-v2", "lock-v3", "bad-lock", "future-lock", "missing-root", "different-dependencies", "null-dependencies", "uppercase-manifest", "uppercase-lock", "extra-note", "extra-config", "symlink-lock", "nested-git", "git-file", "budget", "canceled"} {
		t.Run(state, func(t *testing.T) {
			home := testDir(t)
			path := makeNpxEntry(t, home, "0123456789abcdef")
			lock := filepath.Join(path, "package-lock.json")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch state {
			case "lock-v2":
				writeFile(t, lock, `{"lockfileVersion":2,"packages":{"":{"dependencies":{"test-tool":"1"}}}}`)
			case "bad-lock":
				writeFile(t, lock, "not JSON")
			case "future-lock":
				writeFile(t, lock, `{"lockfileVersion":4,"packages":{"":{"dependencies":{"test-tool":"1"}}}}`)
			case "missing-root":
				writeFile(t, lock, `{"lockfileVersion":3,"packages":{}}`)
			case "different-dependencies":
				writeFile(t, lock, `{"lockfileVersion":3,"packages":{"":{"dependencies":{"other":"1"}}}}`)
			case "null-dependencies":
				writeFile(t, lock, `{"lockfileVersion":3,"packages":{"":{"dependencies":null}}}`)
			case "uppercase-manifest":
				writeFile(t, filepath.Join(path, "package.json"), `{"DEPENDENCIES":{"test-tool":"1"},"_NPX":{"PACKAGES":["test-tool@1"]}}`)
				writeFile(t, lock, `{"lockfileVersion":3,"packages":{"":{"dependencies":{"test-tool":"1"}}}}`)
			case "uppercase-lock":
				writeFile(t, lock, `{"LOCKFILEVERSION":3,"PACKAGES":{"":{"DEPENDENCIES":{"test-tool":"1"}}}}`)
			case "extra-note":
				writeFile(t, filepath.Join(path, "notes.txt"), "necessary note")
			case "extra-config":
				writeFile(t, filepath.Join(path, ".npmrc"), "token must stay")
			case "symlink-lock":
				outside := filepath.Join(testDir(t), "lock")
				data, err := os.ReadFile(lock)
				if err != nil {
					t.Fatal(err)
				}
				writeFile(t, outside, string(data))
				if err := os.Remove(lock); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, lock); err != nil {
					t.Fatal(err)
				}
			case "nested-git":
				if err := os.Mkdir(filepath.Join(path, "node_modules/test-tool/.git"), 0700); err != nil {
					t.Fatal(err)
				}
			case "git-file":
				writeFile(t, filepath.Join(path, "node_modules/test-tool/.git"), "gitdir: /outside/project.git")
			case "budget":
				old := maxProjectCheckNodes
				maxProjectCheckNodes = 1
				t.Cleanup(func() { maxProjectCheckNodes = old })
			case "canceled":
				cancel()
			}
			ageTree(t, home)
			err := validateNpxCache(ctx, path)
			if state == "lock-v2" || state == "lock-v3" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil {
				t.Fatal("ambiguous npx environment accepted")
			}
			if state == "budget" && !errors.Is(err, errProjectCheckSize) {
				t.Fatalf("missing traversal budget: %v", err)
			}
			if state == "canceled" && !errors.Is(err, context.Canceled) {
				t.Fatalf("ignored cancellation: %v", err)
			}
			result := Run(ctx, projectOptions(home), nil)
			for _, entry := range result.Entries {
				if entry.Removable {
					t.Fatalf("unsafe layout offered: %+v", entry)
				}
			}
		})
	}
}

func TestNpxCachePreservesFilesTrackedByAncestorRepository(t *testing.T) {
	for _, state := range []string{"already-tracked", "tracked-after-scan"} {
		t.Run(state, func(t *testing.T) {
			home := testDir(t)
			path := makeNpxEntry(t, home, "0123456789abcdef")
			repo := filepath.Dir(path)
			projectGit(t, repo, "init", "--quiet")
			var entry Entry
			if state == "already-tracked" {
				projectGit(t, repo, "add", "0123456789abcdef/node_modules/test-tool/index.js")
			} else {
				result := Run(context.Background(), projectOptions(home), nil)
				if len(result.Entries) != 1 || !result.Entries[0].Removable {
					t.Fatalf("expected candidate before adding it to Git: %+v", result)
				}
				entry = result.Entries[0]
			}
			if state == "already-tracked" {
				result := Run(context.Background(), projectOptions(home), nil)
				for _, candidate := range result.Entries {
					if candidate.Removable {
						t.Fatalf("ancestor Git tracked npx data offered: %+v", candidate)
					}
				}
			} else {
				projectGit(t, repo, "add", "0123456789abcdef/node_modules/test-tool/index.js")
				if err := Revalidate(context.Background(), entry); err == nil || !errors.Is(err, errProjectTracked) {
					t.Fatalf("newly tracked npx data not rejected: %v", err)
				}
				report := Recycle(context.Background(), []Entry{entry}, func(string) error {
					t.Fatal("recycled npx data tracked after scan")
					return nil
				})
				if report.Moved != 0 || report.Unprocessed != 1 || len(report.Failed) != 1 {
					t.Fatalf("invalid preservation report: %+v", report)
				}
			}
		})
	}
}

func TestNpxEvidenceRecheckedEvenWhenMetadataIsRestored(t *testing.T) {
	home := testDir(t)
	path := makeNpxEntry(t, home, "0123456789abcdef")
	result := Run(context.Background(), projectOptions(home), nil)
	if len(result.Entries) != 1 || !result.Entries[0].Removable {
		t.Fatalf("missing candidate: %+v", result)
	}
	entry := result.Entries[0]
	manifest := filepath.Join(path, "package.json")
	info, err := os.Stat(manifest)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(data), `"packages"`, `"archives"`, 1)
	if len(changed) != len(data) || changed == string(data) {
		t.Fatal("fixture must change evidence without changing length")
	}
	writeFile(t, manifest, changed)
	if err := os.Chtimes(manifest, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	after, err := snapshot(context.Background(), path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if after.fingerprint != entry.fingerprint {
		t.Fatal("test did not preserve metadata fingerprint")
	}
	if err := Revalidate(context.Background(), entry); err == nil {
		t.Fatal("relied only on unchanged metadata")
	}
	report := Recycle(context.Background(), []Entry{entry}, func(string) error { t.Fatal("recycled invalid semantic evidence"); return nil })
	if report.Moved != 0 || report.Unprocessed != 1 {
		t.Fatalf("invalid report: %+v", report)
	}
}

func TestNpxRechecksNewRepositoryBeforeRecycle(t *testing.T) {
	home := testDir(t)
	path := makeNpxEntry(t, home, "0123456789abcdef")
	result := Run(context.Background(), projectOptions(home), nil)
	if len(result.Entries) != 1 {
		t.Fatalf("missing candidate: %+v", result)
	}
	writeFile(t, filepath.Join(path, "node_modules/test-tool/.git"), "gitdir: /must/not/touch")
	if err := validateNpxCache(context.Background(), path); !errors.Is(err, errProjectNestedGit) {
		t.Fatalf("missed linked checkout: %v", err)
	}
	report := Recycle(context.Background(), result.Entries, func(string) error { t.Fatal("recycled a new repository"); return nil })
	if report.Moved != 0 || report.Unprocessed != 1 {
		t.Fatalf("invalid report: %+v", report)
	}
}
