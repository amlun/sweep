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

func TestAIHFWholeRepositoryRecyclesWeightsAndRestoresLinks(t *testing.T) {
	for _, custom := range []bool{false, true} {
		t.Run(map[bool]string{false: "default", true: "custom"}[custom], func(t *testing.T) {
			home := testDir(t)
			root, snapshot, blob := makeHFSnapshot(t, home, strings.Repeat("a", 40))
			_, second, _ := makeHFSnapshot(t, home, strings.Repeat("c", 40))
			o := aiWorktreeOptions(home)
			if custom {
				moved := filepath.Join(testDir(t), "hub")
				if err := os.Rename(root, moved); err != nil {
					t.Fatal(err)
				}
				root = moved
				o.AIPaths = map[string]string{"huggingface": root}
			}
			repo := filepath.Join(root, "models--publisher--model")
			ageTree(t, root)
			r := Run(context.Background(), o, nil)
			entries := modelChildren(r, "Hugging Face")
			if len(entries) != 1 || entries[0].Path != repo || !entries[0].Removable || !entries[0].Directory || entries[0].Size != 20 {
				t.Fatalf("expected one complete cache directory including weights: %+v", entries)
			}
			e := entries[0]
			if r.Bytes != 20 || e.AI.IncludedIn != root || e.AI.Action != AIActionModel {
				t.Fatalf("incorrect accounting or management action: %+v", r)
			}
			refs := modelReferences(t, e)
			if !refs.Complete || refs.Shared || refs.ConfirmedBytes != 20 || len(refs.Names) != 2 {
				t.Fatalf("shared versions counted more than once: %+v", refs)
			}
			trashPath := filepath.Join(testDir(t), filepath.Base(repo))
			report := Recycle(context.Background(), entries, func(path string) error { return os.Rename(path, trashPath) })
			if report.Moved != 1 || report.Bytes != 20 || report.Unprocessed != 0 || len(report.Failed) != 0 {
				t.Fatalf("whole cache was not recycled: %+v", report)
			}
			for _, revision := range []string{filepath.Base(snapshot), filepath.Base(second)} {
				if data, err := os.ReadFile(filepath.Join(trashPath, "snapshots", revision, "model.safetensors")); err != nil || string(data) != "shared model weights" {
					t.Fatalf("relative reference broke after a single directory move: %q %v", data, err)
				}
			}
			if err := os.Rename(trashPath, repo); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(filepath.Join(repo, "blobs", filepath.Base(blob))); err != nil || string(data) != "shared model weights" {
				t.Fatalf("restored data is missing: %q %v", data, err)
			}
		})
	}
}

func addHFBorrower(t *testing.T, root, prefix, target string) {
	t.Helper()
	repo := filepath.Join(root, prefix+"other--consumer")
	path := filepath.Join(repo, "snapshots", strings.Repeat("f", 40), "weights.bin")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(filepath.Dir(path), target)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(rel, path); err != nil {
		t.Fatal(err)
	}
}

func TestAIHFWholeRepositoryKeepsReferencedRecentAndUnknownData(t *testing.T) {
	for _, kind := range []string{"refs", "recent-blob", "recent-snapshot", "protected-blob", "protected-snapshot", "hardlink", "incomplete", "unknown-repo", "unknown-hub", "shared-root", "absolute-link", "cross-model", "cross-dataset", "cross-space", "cross-case", "linked-blob", "outside-link", "bad-marker", "unknown-owner", "busy", "unknown-files"} {
		t.Run(kind, func(t *testing.T) {
			home := testDir(t)
			root, snapshot, blob := makeHFSnapshot(t, home, strings.Repeat("a", 40))
			repo := filepath.Join(root, "models--publisher--model")
			o := aiWorktreeOptions(home)
			switch kind {
			case "refs":
				writeFile(t, filepath.Join(repo, "refs/main"), filepath.Base(snapshot))
			case "protected-blob":
				o.ProtectedPaths = []string{blob}
			case "protected-snapshot":
				o.ProtectedPaths = []string{snapshot}
			case "hardlink":
				if err := os.Link(blob, filepath.Join(testDir(t), "shared")); err != nil {
					t.Fatal(err)
				}
			case "incomplete":
				writeFile(t, blob+".incomplete", "download")
			case "unknown-repo":
				writeFile(t, filepath.Join(repo, "personal.txt"), "keep")
			case "unknown-hub":
				writeFile(t, filepath.Join(root, "personal.txt"), "keep")
			case "shared-root":
				writeFile(t, filepath.Join(root, "blobs", strings.Repeat("f", 64)), "shared")
			case "absolute-link", "outside-link":
				target := blob
				if kind == "outside-link" {
					target = filepath.Join(testDir(t), "private")
					writeFile(t, target, "private")
				}
				path := filepath.Join(snapshot, "model.safetensors")
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			case "cross-model", "cross-dataset", "cross-space", "cross-case":
				prefix := map[string]string{"cross-model": "models--", "cross-dataset": "datasets--", "cross-space": "spaces--", "cross-case": "models--"}[kind]
				if kind == "cross-case" {
					if _, err := os.Stat(filepath.Join(root, "models--PUBLISHER--MODEL", "blobs", filepath.Base(blob))); err != nil {
						t.Skip("case-sensitive filesystem")
					}
					blob = filepath.Join(root, "models--PUBLISHER--MODEL", "blobs", filepath.Base(blob))
				}
				addHFBorrower(t, root, prefix, blob)
			case "linked-blob":
				target := filepath.Join(testDir(t), "blob")
				if err := os.Rename(blob, target); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, blob); err != nil {
					t.Fatal(err)
				}
			case "bad-marker":
				writeFile(t, filepath.Join(repo, ".no_exist", strings.Repeat("b", 40), "file"), "personal")
			case "unknown-owner":
				o.Process = func(context.Context, []string) (bool, bool, error) { return false, false, nil }
			case "busy", "unknown-files":
				o.OpenFile = func(_ context.Context, path string) (bool, bool, error) {
					return kind == "busy" && path == blob, kind != "unknown-files", nil
				}
			}
			ageTree(t, root)
			if kind == "recent-blob" || kind == "recent-snapshot" {
				path := blob
				if kind == "recent-snapshot" {
					path = filepath.Join(snapshot, "config.json")
					writeFile(t, path, "{}")
				}
				if err := os.Chtimes(path, time.Now(), time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			result := Run(context.Background(), o, nil)
			for _, e := range result.Entries {
				if e.Path == repo && e.Removable {
					t.Fatalf("%s authorized whole repository recycling: %+v", kind, e)
				}
			}
		})
	}
}

func TestAIHFWholeRepositoryRechecksIncomingReferencesAndState(t *testing.T) {
	for _, kind := range []string{"new-ref", "new-borrower", "new-unknown-repo", "new-data", "new-hardlink", "busy", "owner-unknown", "files-unknown", "canceled"} {
		t.Run(kind, func(t *testing.T) {
			home := testDir(t)
			root, snapshot, blob := makeHFSnapshot(t, home, strings.Repeat("a", 40))
			repo := filepath.Dir(filepath.Dir(snapshot))
			busy, knownOwner, knownFiles := false, true, true
			o := aiWorktreeOptions(home)
			o.Process = func(context.Context, []string) (bool, bool, error) { return false, knownOwner, nil }
			o.OpenFile = func(_ context.Context, path string) (bool, bool, error) { return busy && path == blob, knownFiles, nil }
			entries := modelChildren(Run(context.Background(), o, nil), "Hugging Face")
			if len(entries) != 1 || entries[0].Path != repo || !entries[0].Removable {
				t.Fatalf("missing repository candidate: %+v", entries)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch kind {
			case "new-ref":
				writeFile(t, filepath.Join(repo, "refs/main"), filepath.Base(snapshot))
			case "new-borrower":
				addHFBorrower(t, root, "datasets--", blob)
			case "new-unknown-repo":
				writeFile(t, filepath.Join(root, "unknown", "data"), "keep")
			case "new-data":
				writeFile(t, blob, "changed model data")
			case "new-hardlink":
				if err := os.Link(blob, filepath.Join(testDir(t), "alias")); err != nil {
					t.Fatal(err)
				}
			case "busy":
				busy = true
			case "owner-unknown":
				knownOwner = false
			case "files-unknown":
				knownFiles = false
			case "canceled":
				cancel()
			}
			report := Recycle(ctx, entries, func(string) error { t.Fatal("recycled changed or active repository"); return nil })
			if report.Moved != 0 || report.Unprocessed != 1 || report.Bytes != 0 {
				t.Fatalf("state change did not preserve the model: %+v", report)
			}
		})
	}
}

func TestAIHFWholeRepositoryBudgetAndCancellation(t *testing.T) {
	home := testDir(t)
	root, _, _ := makeHFSnapshot(t, home, strings.Repeat("a", 40))
	budget := &aiMeasureBudget{nodes: maxAIMeasureNodes - 2}
	ctx := context.WithValue(context.Background(), aiMeasureBudgetKey{}, budget)
	var result Result
	if _, err := readHFHubEvidence(ctx, root, &result); !errors.Is(err, errAIMeasureBudget) || !result.Truncated {
		t.Fatalf("unbounded repository discovery: %+v %v", result, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readHFHubEvidence(ctx, root, &Result{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation ignored: %v", err)
	}
}

func TestAIHFWholeRepositoryAcceptsLegacyHubMetadata(t *testing.T) {
	home := testDir(t)
	root, snapshot, _ := makeHFSnapshot(t, home, strings.Repeat("a", 40))
	writeFile(t, filepath.Join(root, "version.txt"), "1")
	writeFile(t, filepath.Join(root, "CACHEDIR.TAG"), "Signature: 8a477f597d28d172789f06886806bc55\n# Hugging Face cache")
	ageTree(t, root)
	entries := modelChildren(Run(context.Background(), aiWorktreeOptions(home), nil), "Hugging Face")
	if len(entries) != 1 || entries[0].Path != filepath.Dir(filepath.Dir(snapshot)) || !entries[0].Removable {
		t.Fatalf("recognized root metadata hid the whole cache: %+v", entries)
	}
}

func TestAIHFWholeRepositoryChecksNewLocksAndCancelsBeforeMove(t *testing.T) {
	for _, kind := range []string{"busy-lock", "linked-locks", "unknown-lock", "cancel-final"} {
		t.Run(kind, func(t *testing.T) {
			home := testDir(t)
			root, _, blob := makeHFSnapshot(t, home, strings.Repeat("a", 40))
			lockRoot := filepath.Join(root, ".locks/models--publisher--model")
			lock := filepath.Join(lockRoot, filepath.Base(blob)+".lock")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			armed := false
			o := aiWorktreeOptions(home)
			o.OpenFile = func(_ context.Context, path string) (bool, bool, error) {
				if armed && kind == "cancel-final" && path == blob {
					cancel()
				}
				return armed && kind == "busy-lock" && path == lock, true, nil
			}
			entries := modelChildren(Run(ctx, o, nil), "Hugging Face")
			if len(entries) != 1 || !entries[0].Removable || entries[0].Path != filepath.Dir(filepath.Dir(blob)) {
				t.Fatalf("missing whole repository: %+v", entries)
			}
			armed = true
			switch kind {
			case "busy-lock":
				writeFile(t, lock, "")
			case "linked-locks":
				if err := os.MkdirAll(filepath.Dir(lockRoot), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(testDir(t), lockRoot); err != nil {
					t.Fatal(err)
				}
			case "unknown-lock":
				writeFile(t, filepath.Join(lockRoot, "unknown"), "keep")
			}
			report := Recycle(ctx, entries, func(string) error { t.Fatal("moved after lock change or cancellation"); return nil })
			if report.Moved != 0 || report.Unprocessed != 1 {
				t.Fatalf("lock or cancellation was ignored: %+v", report)
			}
		})
	}
}

func TestAIHFWholeRepositoryCancelBetweenModelsKeepsRemaining(t *testing.T) {
	home := testDir(t)
	root, _, _ := makeHFSnapshot(t, home, strings.Repeat("a", 40))
	other := filepath.Join(root, "models--publisher--other")
	blob := filepath.Join(other, "blobs", strings.Repeat("c", 64))
	writeFile(t, blob, "other weights")
	snapshot := filepath.Join(other, "snapshots", strings.Repeat("d", 40))
	if err := os.MkdirAll(snapshot, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "..", "blobs", filepath.Base(blob)), filepath.Join(snapshot, "model.bin")); err != nil {
		t.Fatal(err)
	}
	ageTree(t, root)
	entries := modelChildren(Run(context.Background(), aiWorktreeOptions(home), nil), "Hugging Face")
	if len(entries) != 2 || !entries[0].Removable || !entries[1].Removable {
		t.Fatalf("missing independent models: %+v", entries)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	destination := filepath.Join(testDir(t), "moved")
	calls := 0
	report := Recycle(ctx, entries, func(path string) error {
		calls++
		if err := os.Rename(path, destination); err != nil {
			return err
		}
		cancel()
		return nil
	})
	if report.Moved != 1 || report.Unprocessed != 1 || !report.Canceled || calls != 1 || report.Bytes != entries[0].Size {
		t.Fatalf("cancel after one model lost individual outcomes: %+v", report)
	}
	if _, err := os.Stat(entries[1].Path); err != nil {
		t.Fatalf("unprocessed model changed: %v", err)
	}
}

func TestAIHFWholeRepositoryRetainsIndirectLinksThroughOtherDirectories(t *testing.T) {
	home := testDir(t)
	root, snapshot, blob := makeHFSnapshot(t, home, strings.Repeat("a", 40))
	alias := filepath.Join(root, ".locks", "alias")
	if err := os.MkdirAll(filepath.Dir(alias), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(blob, alias); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(snapshot, "model.safetensors")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	relative, err := filepath.Rel(snapshot, alias)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(relative, path); err != nil {
		t.Fatal(err)
	}
	ageTree(t, root)
	repo := filepath.Dir(filepath.Dir(snapshot))
	for _, e := range Run(context.Background(), aiWorktreeOptions(home), nil).Entries {
		if e.Path == repo && e.Removable {
			t.Fatal("indirect link would break when its intermediary stays outside Trash")
		}
	}
}

func TestAIHFWholeRepositoryRetainsRelativeLinksThatLeaveAndReenter(t *testing.T) {
	home := testDir(t)
	root, snapshot, blob := makeHFSnapshot(t, home, strings.Repeat("a", 40))
	repo := filepath.Dir(filepath.Dir(snapshot))
	path := filepath.Join(snapshot, "model.safetensors")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join("..", "..", "..", filepath.Base(repo), "blobs", filepath.Base(blob))
	if err := os.Symlink(link, path); err != nil {
		t.Fatal(err)
	}
	ageTree(t, root)
	for _, e := range Run(context.Background(), aiWorktreeOptions(home), nil).Entries {
		if e.Path == repo && e.Removable {
			t.Fatal("link escapes the moved directory when Trash chooses a different name")
		}
	}
}

func TestAIHFWholeRepositoryFailureLeavesAllContent(t *testing.T) {
	home := testDir(t)
	root, snapshot, blob := makeHFSnapshot(t, home, strings.Repeat("a", 40))
	entries := modelChildren(Run(context.Background(), aiWorktreeOptions(home), nil), "Hugging Face")
	if len(entries) != 1 || entries[0].Path != filepath.Dir(filepath.Dir(snapshot)) {
		t.Fatalf("missing whole repository candidate: %+v", entries)
	}
	report := Recycle(context.Background(), entries, func(string) error { return errors.New("fixture: move denied") })
	if report.Moved != 0 || report.Bytes != 0 || len(report.Failed) != 1 || report.Unprocessed != 1 {
		t.Fatalf("failed move was counted as success: %+v", report)
	}
	for _, path := range []string{root, snapshot, blob, filepath.Join(snapshot, "model.safetensors")} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("failed move removed part of the model: %s: %v", path, err)
		}
	}
}
