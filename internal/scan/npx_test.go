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

func makeNpxEntry(t *testing.T, home, name string) string {
	t.Helper()
	path := filepath.Join(home, ".npm/_npx", name)
	writeFile(t, filepath.Join(path, "package.json"), `{"dependencies":{"test-tool":"1"},"_npx":{"packages":["test-tool@1"]}}`)
	writeFile(t, filepath.Join(path, "package-lock.json"), `{"lockfileVersion":3,"packages":{"":{"dependencies":{"test-tool":"1"}}}}`)
	writeFile(t, filepath.Join(path, "node_modules/test-tool/index.js"), "cached")
	ageTree(t, path)
	return path
}

func TestNpxCleanupOnlyOffersCompleteKnownIdleEnvironments(t *testing.T) {
	home := testDir(t)
	old := makeNpxEntry(t, home, "0123456789abcdef")
	recent := makeNpxEntry(t, home, "1123456789abcdef")
	unknown := makeNpxEntry(t, home, "unknown-layout")
	malformed := makeNpxEntry(t, home, "2123456789abcdef")
	writeFile(t, filepath.Join(malformed, "package.json"), `{"dependencies":{"test-tool":"1"}}`)
	writeFile(t, filepath.Join(home, ".npm/_npx/README"), "personal note")
	writeFile(t, filepath.Join(home, ".npm/npmrc"), "private registry configuration")
	ageTree(t, home)
	now := time.Now()
	if err := os.Chtimes(filepath.Join(recent, "node_modules/test-tool/index.js"), now, now); err != nil {
		t.Fatal(err)
	}
	opts := projectOptions(home)
	result := Run(context.Background(), opts, nil)
	found := 0
	for _, e := range result.Entries {
		if !e.Removable {
			continue
		}
		if e.RuleID != "developer.npx-cache" || e.Path != old || !e.Directory {
			t.Fatalf("split or unknown environment offered: %+v (recent=%s unknown=%s)", e, recent, unknown)
		}
		found++
		if err := Revalidate(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	if result.Skipped != 0 || found != 1 {
		t.Fatalf("expected one old environment: %+v", result)
	}
}

func TestNpxCleanupPreservesBusyUnknownProtectedAndLinkedEntries(t *testing.T) {
	for _, state := range []string{"owner-running", "owner-unknown", "owner-error", "busy", "open-unknown", "open-error", "protected-child", "symlink", "missing-lock", "invalid-manifest", "cancel"} {
		t.Run(state, func(t *testing.T) {
			home := testDir(t)
			path := makeNpxEntry(t, home, "0123456789abcdef")
			opts := projectOptions(home)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch state {
			case "owner-running":
				opts.Process = func(context.Context, []string) (bool, bool, error) { return true, true, nil }
			case "owner-unknown":
				opts.Process = func(context.Context, []string) (bool, bool, error) { return false, false, nil }
			case "owner-error":
				opts.Process = func(context.Context, []string) (bool, bool, error) { return false, false, errors.New("probe failed") }
			case "busy":
				opts.OpenFile = func(context.Context, string) (bool, bool, error) { return true, true, nil }
			case "open-unknown":
				opts.OpenFile = func(context.Context, string) (bool, bool, error) { return false, false, nil }
			case "open-error":
				opts.OpenFile = func(context.Context, string) (bool, bool, error) { return false, false, errors.New("probe failed") }
			case "protected-child":
				opts.ProtectedPaths = []string{filepath.Join(path, "node_modules/test-tool/index.js")}
			case "symlink":
				moved := filepath.Join(testDir(t), "outside")
				if err := os.Rename(path, moved); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(moved, path); err != nil {
					t.Fatal(err)
				}
			case "missing-lock":
				if err := os.Remove(filepath.Join(path, "package-lock.json")); err != nil {
					t.Fatal(err)
				}
			case "invalid-manifest":
				writeFile(t, filepath.Join(path, "package.json"), `{"_npx":{"packages":[""]}}`)
			case "cancel":
				cancel()
			}
			result := Run(ctx, opts, nil)
			for _, e := range result.Entries {
				if e.Removable {
					t.Fatalf("unsafe npx entry offered: %+v", e)
				}
			}
			if state == "cancel" && !result.Canceled {
				t.Fatal("cancellation ignored")
			}
		})
	}
}

func TestNpxRecycleRechecksOwnersAndOpenFilesPerEntry(t *testing.T) {
	for _, change := range []string{"owner", "open", "evidence"} {
		t.Run(change, func(t *testing.T) {
			home := testDir(t)
			first := makeNpxEntry(t, home, "0123456789abcdef")
			second := makeNpxEntry(t, home, "1123456789abcdef")
			opts := projectOptions(home)
			blocked := false
			opts.Process = func(context.Context, []string) (bool, bool, error) { return blocked && change == "owner", true, nil }
			opts.OpenFile = func(context.Context, string) (bool, bool, error) { return blocked && change == "open", true, nil }
			result := Run(context.Background(), opts, nil)
			if len(result.Entries) != 2 {
				t.Fatalf("need two candidates: %+v", result)
			}
			calls := 0
			report := Recycle(context.Background(), result.Entries, func(path string) error {
				calls++
				blocked = true
				if change == "evidence" {
					next := first
					if path == first {
						next = second
					}
					writeFile(t, filepath.Join(next, "package.json"), `{"_npx":{"packages":[]}}`)
				}
				return nil
			})
			if calls != 1 || report.Moved != 1 || report.Unprocessed != 1 || len(report.Failed) != 1 {
				t.Fatalf("did not refresh %s guard: %+v calls=%d", change, report, calls)
			}
		})
	}
}

func TestBuiltinPreservesUvCachesInSmartAndDeep(t *testing.T) {
	home := testDir(t)
	protected := []string{filepath.Join(home, ".cache/uv"), filepath.Join(home, "Library/Caches/uv")}
	for _, root := range protected {
		writeFile(t, filepath.Join(root, "archive-v0/blob"), "must stay intact")
	}
	writeFile(t, filepath.Join(home, "Library/Caches/ordinary-cache/data"), "cache")
	ageTree(t, home)
	for _, mode := range []Mode{Smart, Deep} {
		opts := projectOptions(home)
		opts.Mode = mode
		result := Run(context.Background(), opts, nil)
		found := false
		for _, e := range result.Entries {
			if e.Removable && IsProtected(e.Path, protected) {
				t.Fatalf("%s bypassed uv preservation: %+v", mode, e)
			}
			if e.Removable && e.Name == "ordinary-cache" {
				found = true
			}
		}
		if !found {
			t.Fatalf("uv preservation disabled unrelated cache cleanup: %+v", result)
		}
	}
}

func TestNpxProcessHoldAppliesOnlyToVerifiedEnvironments(t *testing.T) {
	for _, state := range []string{"running", "unknown"} {
		t.Run(state, func(t *testing.T) {
			ctx := context.Background()
			home := testDir(t)
			old := makeNpxEntry(t, home, "0123456789abcdef")
			recent := makeNpxEntry(t, home, "1123456789abcdef")
			writeFile(t, filepath.Join(recent, "node_modules/test-tool/index.js"), "updated")
			busy := makeNpxEntry(t, home, "2123456789abcdef")
			protected := makeNpxEntry(t, home, "3123456789abcdef")
			nested := makeNpxEntry(t, home, "4123456789abcdef")
			writeFile(t, filepath.Join(nested, "node_modules/test-tool/.git"), "gitdir: elsewhere")
			legacy := makeNpxEntry(t, home, "5123456789abcdef")
			writeFile(t, filepath.Join(legacy, "package.json"), "{}")
			linked := makeNpxEntry(t, home, "6123456789abcdef")
			if err := os.Link(filepath.Join(linked, "package.json"), filepath.Join(home, "alias")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(old, filepath.Join(filepath.Dir(old), "7123456789abcdef")); err != nil {
				t.Fatal(err)
			}
			makeNpxEntry(t, home, "unknown-layout")
			opts := projectOptions(home)
			opts.ProtectedPaths = []string{filepath.Join(protected, "package.json")}
			opts.Process = func(context.Context, []string) (bool, bool, error) {
				return state == "running", state == "running", nil
			}
			openPath := busy
			opts.OpenFile = func(_ context.Context, path string) (bool, bool, error) { return path == openPath, true, nil }
			result := Run(ctx, opts, nil)
			want := map[string]bool{old: false, recent: true}
			for _, e := range result.Entries {
				if e.Path == busy && !e.Removable && !e.PolicyKept() {
					continue
				}
				isRecent, ok := want[e.Path]
				if !ok || e.Root != filepath.Dir(old) || !e.PolicyKept() || !strings.Contains(e.PolicyHold, "npm、npx、node、bun") || strings.Contains(e.PolicyHold, retentionHoldText) != isRecent {
					t.Fatalf("unexpected npx candidate: %+v", e)
				}
				delete(want, e.Path)
				if err := Revalidate(ctx, e); err == nil {
					t.Fatal("accepted without confirmation")
				}
				e.Override = true
				if err := Revalidate(ctx, e); err != nil {
					t.Fatalf("confirmed %s: %v", e.Path, err)
				}
				openPath = e.Path
				if err := Revalidate(ctx, e); err == nil {
					t.Fatal("confirmation bypassed open file check")
				}
			}
			if len(want) != 0 {
				t.Fatalf("missing environments: %v", want)
			}
		})
	}
}
