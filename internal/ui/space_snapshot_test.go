package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/scan"

	native "github.com/egoist/mygo/ui"
)

func spaceSnapshotFixture(t *testing.T) (*app, string, scan.Result) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		path := filepath.Join(root, fmt.Sprintf("folder-%02d/nested/file", i))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("12345"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := newApp(root)
	a.page = page(scan.Space)
	d := a.pages[a.page]
	d.scope, d.scopeRoot = root, root
	r := scan.Run(context.Background(), scan.Options{Mode: scan.Space, Scope: root}, nil)
	if r.Space == nil || !a.acceptSpaceResult(d, r, time.Now()) {
		t.Fatal("scan did not publish its directory hierarchy")
	}
	return a, root, r
}

func TestSpaceSnapshotNavigationNeverRescansMeasuredDirectories(t *testing.T) {
	a, root, _ := spaceSnapshotFixture(t)
	// Navigation must work even when the filesystem no longer contains the
	// original root; no synthetic per-directory cache is prepopulated.
	if err := os.Rename(root, root+"-moved"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(root+"-moved", root) })
	view := native.NewTester(a.view, 960, 680)
	for i := 0; i < 20; i++ {
		path := filepath.Join(root, fmt.Sprintf("folder-%02d", i))
		a.openSpace(path)
		view.Frame()
		if a.busy || a.pages[a.page].scope != path || !view.HasText("nested") {
			t.Fatalf("first visit to %s started a scan or lost retained content", path)
		}
		a.openSpace(filepath.Join(path, "nested"))
		view.Frame()
		d := a.pages[a.page]
		if a.busy || !d.cached || d.spaceDetailsMissing || len(d.result.Entries) != 1 || d.result.Entries[0].Size != 5 || !view.HasText("file") {
			t.Fatal("deep navigation did not reuse the original measurement")
		}
		if err := view.Click("上一级"); err != nil {
			t.Fatal(err)
		}
		if err := view.Click("起始目录"); err != nil {
			t.Fatal(err)
		}
		if a.busy || a.pages[a.page].scope != root || len(a.pages[a.page].result.Entries) != 20 {
			t.Fatal("ancestor navigation rebuilt or evicted the snapshot")
		}
	}
	if len(a.spaceCache) != 0 {
		t.Fatal("navigation duplicated snapshot views into the old directory cache")
	}
}

func TestSpaceSnapshotRefreshReplacesAncestorsAndDescendantsTogether(t *testing.T) {
	a, root, _ := spaceSnapshotFixture(t)
	child := filepath.Join(root, "folder-00")
	a.openSpace(child)
	if err := os.WriteFile(filepath.Join(child, "nested/file"), []byte("123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	refreshed := scan.Run(context.Background(), scan.Options{Mode: scan.Space, Scope: root}, nil)
	d := a.pages[a.page]
	if !a.acceptSpaceResult(d, refreshed, time.Now()) || d.scope != child || d.result.Entries[0].Size != 9 {
		t.Fatal("refresh did not update the current child from the new root snapshot")
	}
	a.openSpace(root)
	if a.pages[a.page].result.Entries[0].Size != 9 {
		t.Fatal("parent totals retained an earlier measurement")
	}
	a.openSpace(filepath.Join(child, "nested"))
	if a.pages[a.page].result.Entries[0].Size != 9 || a.busy {
		t.Fatal("nested detail retained an earlier measurement")
	}
	if err := os.Rename(child, child+"-moved"); err != nil {
		t.Fatal(err)
	}
	refreshed = scan.Run(context.Background(), scan.Options{Mode: scan.Space, Scope: root}, nil)
	if !a.acceptSpaceResult(a.pages[a.page], refreshed, time.Now()) || a.pages[a.page].scope != root {
		t.Fatal("removed selected directory did not fall back to the refreshed root")
	}
}

func TestSpaceSnapshotFailedRefreshPreservesTreeAndCleanupInvalidatesIt(t *testing.T) {
	a, root, original := spaceSnapshotFixture(t)
	child := filepath.Join(root, "folder-00")
	a.openSpace(child)
	if !a.acceptSpaceResult(a.pages[a.page], scan.Result{Canceled: true}, time.Now()) || a.spaceSnapshot.result.Space != original.Space {
		t.Fatal("canceled refresh dropped the previous complete hierarchy")
	}
	a.openSpace(filepath.Join(root, "folder-19/nested"))
	if a.busy || a.pages[a.page].result.Entries[0].Size != 5 {
		t.Fatal("failed refresh retained only the current view")
	}
	a.markPageStale(page(scan.Space))
	if a.spaceSnapshot == nil || a.spaceSnapshot.result.Space != original.Space || !a.pages[a.page].stale {
		t.Fatal("cleanup should soft-invalidate without dropping the hierarchy")
	}
	a.openSpace(root)
	view := native.NewTester(a.view, 960, 680)
	if a.busy || a.pages[a.page].spaceDetailsMissing || !a.pages[a.page].stale || a.pages[a.page].scope != root || !view.HasText("容量可能已变化") {
		t.Fatal("stale navigation should reuse the snapshot and keep the refresh hint")
	}
	a.openSpace(child)
	if a.busy || !a.pages[a.page].stale || a.pages[a.page].scope != child {
		t.Fatal("soft-stale drill-down lost the retained hierarchy")
	}
}

func TestRepeatedUnreadableRefreshAdoptsNewHierarchy(t *testing.T) {
	a, root, original := spaceSnapshotFixture(t)
	if err := os.RemoveAll(filepath.Join(root, "folder-00")); err != nil {
		t.Fatal(err)
	}
	unreadable := func() scan.Result {
		r := scan.Run(context.Background(), scan.Options{Mode: scan.Space, Scope: root}, nil)
		r.Skipped = 1
		return r
	}
	if !a.acceptSpaceResult(a.pages[a.page], unreadable(), time.Now()) || a.spaceSnapshot.result.Space != original.Space {
		t.Fatal("a single refresh with unreadable items replaced the complete hierarchy")
	}
	if !strings.Contains(a.message, "仍显示上次结果") {
		t.Fatalf("kept result did not say the previous result is still shown: %s", a.message)
	}
	second := unreadable()
	a.acceptSpaceResult(a.pages[a.page], second, time.Now())
	if a.spaceSnapshot.result.Space != second.Space || len(a.pages[a.page].result.Entries) != 19 {
		t.Fatal("a persistent unreadable item kept deleted content visible forever")
	}
	third := scan.Run(context.Background(), scan.Options{Mode: scan.Space, Scope: root}, nil)
	a.acceptSpaceResult(a.pages[a.page], third, time.Now())
	fourth := unreadable()
	if !a.acceptSpaceResult(a.pages[a.page], fourth, time.Now()) || a.spaceSnapshot.result.Space != third.Space {
		t.Fatal("a complete refresh did not reset the repeated-refresh rule")
	}
}

func TestRepeatedUnreadableRefreshIsKeyedByAnalysisRoot(t *testing.T) {
	a, root, _ := spaceSnapshotFixture(t)
	unreadable := func() scan.Result {
		r := scan.Run(context.Background(), scan.Options{Mode: scan.Space, Scope: root}, nil)
		r.Skipped = 1
		return r
	}
	a.openSpace(filepath.Join(root, "folder-01"))
	a.acceptSpaceResult(a.pages[a.page], unreadable(), time.Now())
	a.openSpace(root)
	second := unreadable()
	a.acceptSpaceResult(a.pages[a.page], second, time.Now())
	if a.spaceSnapshot.result.Space != second.Space {
		t.Fatal("navigating between refreshes restarted the unreadable-refresh rule")
	}
}

func TestAdoptedFailureIsNotCachedAsComplete(t *testing.T) {
	a, root, _ := spaceSnapshotFixture(t)
	d := a.pages[a.page]
	failed := scan.Result{Skipped: 1, Warnings: []string{"lstat " + root + ": no such file or directory"}}
	if !a.acceptSpaceResult(d, failed, time.Now()) {
		t.Fatal("first failed refresh did not keep the complete result")
	}
	for i := range 2 {
		if kept := a.acceptSpaceResult(d, failed, time.Now()); kept || len(a.spaceCache) != 0 || a.spaceSnapshot != nil {
			t.Fatalf("refresh %d restored or cached a failed measurement as complete", i+2)
		}
	}
}

func TestRootReadFailureDropsIncompleteHierarchy(t *testing.T) {
	a, root, _ := spaceSnapshotFixture(t)
	a.spaceSnapshot.result.Skipped = 1
	failed := scan.Result{Skipped: 1, Warnings: []string{"open " + root + ": permission denied"}}
	a.acceptSpaceResult(a.pages[a.page], failed, time.Now())
	if a.spaceSnapshot != nil {
		t.Fatal("navigation could still read details from before the root became unreadable")
	}
}

func TestCanceledRefreshKeepsHierarchyThatAlreadySkippedChildren(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	visible := filepath.Join(root, "visible")
	blocked := filepath.Join(root, "blocked")
	if err := os.MkdirAll(visible, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(visible, "file"), []byte("12345"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blocked, "secret"), []byte("12345"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(blocked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(blocked, 0700) })
	if f, err := os.Open(blocked); err == nil {
		f.Close()
		t.Skip("test runner bypasses directory permissions")
	}
	a := newApp(root)
	a.page = page(scan.Space)
	d := a.pages[a.page]
	d.scope, d.scopeRoot = root, root
	measured := scan.Run(context.Background(), scan.Options{Mode: scan.Space, Scope: root}, nil)
	if measured.Space == nil || measured.Skipped == 0 || !a.acceptSpaceResult(d, measured, time.Now()) {
		t.Fatalf("partial hierarchy was not published: skipped=%d err=%v", measured.Skipped, measured.Warnings)
	}
	before := len(a.pages[a.page].result.Entries)
	if !a.acceptSpaceResult(a.pages[a.page], scan.Result{Canceled: true}, time.Now()) || a.pages[a.page].scope != root || len(a.pages[a.page].result.Entries) != before {
		t.Fatal("canceled refresh dropped a hierarchy that had unreadable children")
	}
	a.openSpace(visible)
	if a.busy || a.pages[a.page].scope != visible || len(a.pages[a.page].result.Entries) != 1 || a.pages[a.page].result.Entries[0].Size != 5 {
		t.Fatal("canceled refresh left navigation on a partial replacement")
	}
}

func TestExplicitAnalysisKeepsPreviousRootUntilTheNewScanSucceeds(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(child, name), []byte("123"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := newApp(root)
	a.page = page(scan.Space)
	d := a.pages[a.page]
	d.scope, d.scopeRoot = root, root
	measured := scan.Run(context.Background(), scan.Options{Mode: scan.Space, Scope: root, Limit: 1}, nil)
	if !a.acceptSpaceResult(d, measured, time.Now()) {
		t.Fatal("truncated hierarchy was not published")
	}
	a.openSpace(child)
	if !a.pages[a.page].needsSpaceAnalysis() {
		t.Fatal("truncated child did not require explicit analysis")
	}
	a.start(page(scan.Space))
	t.Cleanup(func() {
		if a.cancel != nil {
			a.cancel()
		}
	})
	if a.pages[a.page].scopeRoot != root {
		t.Fatal("explicit analysis replaced the snapshot root before a successful scan")
	}
	if !a.acceptSpaceResult(a.pages[a.page], scan.Result{Canceled: true}, time.Now()) || a.pages[a.page].scopeRoot != root || a.spaceSnapshot == nil || a.spaceSnapshot.result.Space.Root() != root {
		t.Fatal("canceled explicit analysis dropped the previous hierarchy")
	}
}

func TestSpaceMissingDetailsStartAnalysis(t *testing.T) {
	a := newApp("/Users/demo")
	a.page = page(scan.Space)
	d := a.pages[a.page]
	d.scanned = true
	a.openSpace("/Users/elsewhere")
	if a.busy || a.pages[a.page].scope != a.home {
		t.Fatal("snapshot navigation escaped its root")
	}
	cached := filepath.Join(a.home, "kept")
	a.spaceCache[cached] = spaceMeasurement{result: scan.Result{Entries: []scan.Entry{{Name: "cached-file", Path: filepath.Join(cached, "cached-file"), Size: 3}}}, at: time.Now()}
	a.openSpace(cached)
	if a.busy || !a.pages[a.page].cached || a.pages[a.page].spaceDetailsMissing || len(a.pages[a.page].result.Entries) != 1 {
		t.Fatal("cached directory started another scan")
	}
	a.pages[a.page] = d
	child := filepath.Join(a.home, "missing")
	a.openSpace(child)
	t.Cleanup(func() {
		if a.cancel != nil {
			a.cancel()
		}
	})
	page := a.pages[a.page]
	if !a.busy || page.scope != child || page.scopeRoot != a.home || !page.spaceDetailsMissing {
		t.Fatalf("missing directory details did not start analysis: busy=%v scope=%s root=%s missing=%v", a.busy, page.scope, page.scopeRoot, page.spaceDetailsMissing)
	}
	a.openSpace("/Users/elsewhere")
	if a.pages[a.page].scope != child {
		t.Fatal("analysis navigation escaped its root")
	}
}

func TestSpaceTruncatedChildOffersExplicitAnalysisInsteadOfRepeatingRoot(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(child, name), []byte("123"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := newApp(root)
	a.page = page(scan.Space)
	d := a.pages[a.page]
	d.scope, d.scopeRoot = root, root
	r := scan.Run(context.Background(), scan.Options{Mode: scan.Space, Scope: root, Limit: 1}, nil)
	a.acceptSpaceResult(d, r, time.Now())
	a.openSpace(child)
	v := native.NewTester(a.view, 960, 680)
	if a.busy || !a.pages[a.page].result.Truncated || !a.pages[a.page].needsSpaceAnalysis() || !v.HasText("分析此目录") {
		t.Fatal("truncated child silently rescans or only permits refreshing the exhausted root")
	}
}
