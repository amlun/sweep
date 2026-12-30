package apps

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/rules"
	"github.com/amlun/sweep/internal/scan"
)

func TestNestedApplicationsShareDataAndRoundTripIndex(t *testing.T) {
	home, root, app := fixture(t)
	other := fixtureApp(t, filepath.Join(root, "Tools"), "Editor Copy", app.BundleID)
	writeFixture(t, filepath.Join(home, "Library/Caches", app.BundleID, "data"), "shared")
	plan, err := prepare(context.Background(), home, []scan.Entry{app, other}, []string{root})
	if err != nil || len(plan.Groups) != 2 {
		t.Fatalf("nested application not accepted: %+v %v", plan, err)
	}
	for _, g := range plan.Groups {
		if len(g.Targets) != 1 || len(g.Warnings) == 0 {
			t.Fatalf("shared data offered for removal: %+v", g)
		}
	}
	path := filepath.Join(home, "index.json")
	helper := fixtureApp(t, filepath.Join(app.Path, "Contents"), "Helper", "com.example.helper")
	if err := SaveIndex(path, []scan.Entry{other, helper}, time.Now()); err != nil {
		t.Fatal(err)
	}
	entries, _, err := LoadIndex(path, home)
	if err != nil || len(entries) != 1 || entries[0].Path != other.Path || entries[0].Root != root {
		t.Fatalf("nested index boundaries disagree: %+v %v", entries, err)
	}
}

func TestUnknownApplicationIdentityPreservesRelatedData(t *testing.T) {
	home, root, app := fixture(t)
	writeFixture(t, filepath.Join(root, "Unknown.app/Contents/Info.plist"), "invalid plist")
	writeFixture(t, filepath.Join(home, "Library/Caches", app.BundleID, "data"), "keep")
	plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
	if err != nil || len(plan.Groups) != 1 || len(plan.Groups[0].Targets) != 1 || len(plan.Groups[0].Warnings) == 0 {
		t.Fatalf("incomplete ownership allowed data removal: %+v err=%v", plan, err)
	}
}

func TestPrepareUsesPinnedUpdatedRules(t *testing.T) {
	home, root, app := fixture(t)
	writeFixture(t, filepath.Join(home, "Library/Caches", app.BundleID, "data"), "preserve")
	data, err := os.ReadFile("../rules/builtin.json")
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.ReplaceAll(data, []byte("com.spotify.client"), []byte(app.BundleID))
	updated, err := rules.Load(data)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := prepareWithRules(context.Background(), home, []scan.Entry{app}, []string{root}, updated, nil)
	if err != nil || len(plan.Groups[0].Targets) != 1 {
		t.Fatalf("updated uninstall protection ignored: %+v %v", plan, err)
	}
	original, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
	if err != nil || len(original.Groups[0].Targets) != 2 {
		t.Fatalf("updated rules mutated builtin policy: %+v %v", original, err)
	}
}

func TestUninstallRulesPreserveOfflineCacheAndIdentifyRelatedTargets(t *testing.T) {
	home, root, app := fixture(t)
	spotify := fixtureApp(t, root, "Spotify", "com.spotify.client")
	for _, e := range []scan.Entry{app, spotify} {
		writeFixture(t, filepath.Join(home, "Library/Caches", e.BundleID, "data"), "cache or offline content")
	}
	plan, err := prepare(context.Background(), home, []scan.Entry{app, spotify}, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Groups[0].Targets) != 2 || len(plan.Groups[1].Targets) != 1 || len(plan.Groups[1].Warnings) == 0 {
		t.Fatalf("uninstall rules did not preserve offline content: %+v", plan)
	}
	e := plan.Groups[0].Targets[1].Entry
	if e.RuleID != "uninstall.caches" || e.RuleName == "" || e.RuleVersion == "" || scan.Revalidate(context.Background(), e) != nil {
		t.Fatalf("uninstall target lost rule provenance: %+v", e)
	}
}

func TestHiddenAndLinkedCopiesKeepRelatedFiles(t *testing.T) {
	for _, name := range []string{"hidden", "linked"} {
		t.Run(name, func(t *testing.T) {
			home, root, app := fixture(t)
			cache := filepath.Join(home, "Library/Caches", app.BundleID, "data")
			writeFixture(t, cache, "shared")
			switch name {
			case "hidden":
				fixtureApp(t, filepath.Join(root, ".hidden"), "Secret", app.BundleID)
			case "linked":
				outside, err := filepath.EvalSymlinks(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				fixtureApp(t, outside, "Secret", app.BundleID)
				if err := os.Symlink(outside, filepath.Join(root, "Mirrors")); err != nil {
					t.Fatal(err)
				}
			}
			plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
			if err != nil || len(plan.Groups) != 1 || len(plan.Groups[0].Targets) != 1 || len(plan.Groups[0].Warnings) == 0 {
				t.Fatalf("related files offered despite an unseen copy: %+v err=%v", plan, err)
			}
		})
	}
}

func TestProtectedDescendantBlocksRelatedRemovalWithoutUIFlag(t *testing.T) {
	home, root, app := fixture(t)
	cache := filepath.Join(home, "Library/Caches", app.BundleID)
	child := filepath.Join(cache, "data")
	writeFixture(t, child, "keep")
	set, err := rules.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	plan, err := prepareWithRules(context.Background(), home, []scan.Entry{app}, []string{root}, set, []string{child})
	if err != nil || len(plan.Groups) != 1 || len(plan.Groups[0].Targets) < 2 {
		t.Fatalf("unexpected plan: %+v err=%v", plan, err)
	}
	target := &plan.Groups[0].Targets[1]
	if target.Entry.Path != cache {
		t.Fatalf("cache target missing: %+v", plan.Groups[0].Targets)
	}
	target.Selected = true
	target.Protected = false
	report := scan.Recycle(context.Background(), []scan.Entry{target.Entry}, func(string) error {
		t.Fatal("protected descendant allowed the parent cache to be removed")
		return nil
	})
	if report.Moved != 0 {
		t.Fatalf("protected cache was removed: %+v", report)
	}
	var moved []string
	out := Execute(context.Background(), plan, func(path string) error {
		moved = append(moved, path)
		return nil
	}, func(string) (bool, error) { return false, nil })
	for _, path := range moved {
		if path != app.Path {
			t.Fatalf("protected related data removed: %v outcome=%+v", moved, out)
		}
	}
}

func TestExecuteRechecksOwnershipAfterReview(t *testing.T) {
	for _, unknown := range []bool{false, true} {
		home, root, app := fixture(t)
		writeFixture(t, filepath.Join(home, "Library/Caches", app.BundleID, "data"), "shared")
		plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
		if err != nil || len(plan.Groups[0].Targets) != 2 {
			t.Fatalf("unexpected original plan: %+v %v", plan, err)
		}
		if unknown {
			writeFixture(t, filepath.Join(root, "Unknown.app/Contents/Info.plist"), "invalid plist")
		} else {
			fixtureApp(t, filepath.Join(root, "Tools"), "Editor Copy", app.BundleID)
		}
		out := Execute(context.Background(), plan, func(path string) error {
			if path != app.Path {
				t.Fatal("shared data removed after ownership changed")
			}
			return nil
		}, func(string) (bool, error) { return false, nil })
		if out.Moved != 1 || len(out.RemovedApps) != 1 || out.Unprocessed != 1 || len(out.Failed) == 0 {
			t.Fatalf("ownership change was not reported: %+v", out)
		}
	}
}

func TestExecuteCancellationCountsRemainingTargetsAcrossGroups(t *testing.T) {
	home, root, app := fixture(t)
	other := fixtureApp(t, root, "Other", "com.example.other")
	for _, e := range []scan.Entry{app, other} {
		writeFixture(t, filepath.Join(home, "Library/Caches", e.BundleID, "data"), "keep")
	}
	plan, err := prepare(context.Background(), home, []scan.Entry{app, other}, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	trash := filepath.Join(home, "trash")
	if err := os.Mkdir(trash, 0700); err != nil {
		t.Fatal(err)
	}
	out := Execute(ctx, plan, func(path string) error {
		if err := os.Rename(path, filepath.Join(trash, filepath.Base(path))); err != nil {
			return err
		}
		cancel()
		return nil
	}, func(string) (bool, error) { return false, nil })
	if !out.Canceled || out.Moved != 1 || len(out.RemovedApps) != 1 || out.Unprocessed != 3 {
		t.Fatalf("remaining targets lost after cancellation: %+v", out)
	}
}

func TestCodexBundleCacheRemainsAvailableToUninstall(t *testing.T) {
	home, root, _ := fixture(t)
	app := fixtureApp(t, root, "Codex", "com.openai.codex")
	cache := filepath.Join(home, "Library/Caches/com.openai.codex")
	writeFixture(t, filepath.Join(cache, "org.sparkle-project.Sparkle/Installation/update"), "pending")
	plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, target := range plan.Groups[0].Targets {
		if target.Entry.Path == cache {
			found = true
			if target.Protected {
				t.Fatalf("uninstall blocked Codex bundle cache: %+v", target)
			}
		}
	}
	if !found {
		t.Fatalf("uninstall did not associate Codex bundle cache: %+v", plan.Groups[0].Targets)
	}
}
