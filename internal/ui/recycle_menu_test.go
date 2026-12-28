package ui

import (
	"context"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func chooseRecycleRow(t *testing.T, v *native.Tester, label string) {
	t.Helper()
	if err := v.RightClick(label); err != nil {
		t.Fatal(err)
	}
	if err := v.ChooseMenuItem("移入废纸篓"); err != nil {
		t.Fatal(err)
	}
}

func TestRecycleMenuOnlyMovesPointedEntry(t *testing.T) {
	a, d := cleanupFixture()
	d.selected[1], d.selected[2] = true, true
	d.recount()
	d.query = "Caches"
	d.filter()
	target, other := d.result.Entries[0], d.result.Entries[1]
	hidden := d.result.Entries[2]
	done := make(chan []scan.Entry, 1)
	a.recycleItems = func(_ context.Context, entries []scan.Entry) scan.RecycleReport {
		done <- entries
		return scan.RecycleReport{}
	}
	v := native.NewTester(a.view, 1120, 760)
	chooseRecycleRow(t, v, target.Name)
	if a.confirmation == nil || len(a.confirmation.options.Items) != 1 || a.confirmation.options.Items[0].path != target.Path || d.count != 2 || d.hiddenSelected != 1 {
		t.Fatal("wrong review or selection")
	}
	if err := v.Click("移入废纸篓"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if len(got) != 1 || got[0].Path != target.Path {
			t.Fatal("wrong execution target")
		}
		// Headless tests have no window to dispatch the completion callback.
		a.recycledSelection(d, scan.RecycleReport{Moved: 1, Removed: []string{target.Path}}, got, true)
		if d.count != 2 || d.hiddenSelected != 1 || !d.selected[0] || !d.selected[1] ||
			d.result.Entries[0].Path != other.Path || d.result.Entries[1].Path != hidden.Path {
			t.Fatal("visible or filtered selection lost")
		}
	case <-time.After(time.Second):
		t.Fatal("no execution")
	}
}

func TestRecycleMenuOtherPageSelections(t *testing.T) {
	a, d := cleanupFixture()
	target := policyHoldFixture(t)
	target.Override = true
	d.result.Entries[0] = target
	other := a.pages[page(scan.Smart)]
	other.scanned = true
	keep := d.result.Entries[1]
	other.result.Entries = []scan.Entry{keep, target}
	other.selected = []bool{true, true}
	other.recount()
	other.query = keep.Name
	other.filter()
	report := scan.RecycleReport{Moved: 1, Removed: []string{target.Path}}
	a.recycledSelection(d, report, []scan.Entry{target}, true)
	if !other.stale || other.selected[1] || !other.result.Entries[1].PolicyKept() {
		t.Fatal("removed path retained selection or override on another page")
	}
	if !other.selected[0] || other.count != 1 || other.bytes != keep.Size || other.hiddenSelected != 0 {
		t.Fatal("other page selection totals did not reflect the remaining item")
	}
}

func TestRecycleMenuOtherPageDescendants(t *testing.T) {
	a, d := cleanupFixture()
	root := a.home + "/workspace/site/node_modules"
	target := scan.Entry{Path: root + "/", Directory: true, Removable: true}
	d.result.Entries[0] = target
	other := a.pages[page(scan.Large)]
	other.scanned = true
	other.result.Entries = []scan.Entry{
		{Path: root + "/pkg/visible.js", Size: 1, Override: true},
		{Path: a.home + "/Workspace/site/./node_modules/pkg/hidden.js", Size: 2, Override: true},
		{Path: root + "2/visible.js", Size: 4, Override: true},
		{Path: root + "-old/hidden.js", Size: 8, Override: true},
	}
	other.selected = []bool{true, true, true, true}
	other.recount()
	other.query = "visible"
	other.filter()
	if other.hiddenSelected != 2 {
		t.Fatal("expected two hidden selections before recycling")
	}
	// The differently spelled hidden descendant is the same item only when
	// the volume ignores case.
	stubCaseSensitivity(t, true)

	report := scan.RecycleReport{Moved: 1, Removed: []string{target.Path}}
	a.recycledSelection(d, report, []scan.Entry{target}, true)
	for i, e := range other.result.Entries {
		want := i >= 2
		if other.selected[i] != want || e.Override != want {
			t.Errorf("%s selected=%t override=%t, want both %t", e.Path, other.selected[i], e.Override, want)
		}
	}
	if other.count != 2 || other.bytes != 12 || other.hiddenSelected != 1 {
		t.Fatalf("remaining count=%d bytes=%d hidden=%d", other.count, other.bytes, other.hiddenSelected)
	}
}

func TestRecycleMenuKeepsSelectedAncestor(t *testing.T) {
	a, d := cleanupFixture()
	parent := d.result.Entries[0]
	parent.Override = true
	other := a.pages[page(scan.Smart)]
	other.scanned = true
	other.result.Entries = []scan.Entry{parent}
	other.selected = []bool{true}
	other.recount()
	file := scan.Entry{Path: parent.Path + "/child.log", Removable: true}
	d.result.Entries[0] = file
	report := scan.RecycleReport{Moved: 1, Removed: []string{file.Path}}
	a.recycledSelection(d, report, []scan.Entry{file}, true)
	if !other.selected[0] || !other.result.Entries[0].Override {
		t.Fatal("recycling a file cleared its parent selection or override")
	}
}

func stubCaseSensitivity(t *testing.T, insensitive bool) {
	t.Helper()
	previous := directoryCaseInsensitiveProbe
	directoryCaseInsensitiveProbe = func(string) bool { return insensitive }
	t.Cleanup(func() { directoryCaseInsensitiveProbe = previous })
}

func TestRecycleMenuCaseSensitiveVolumeKeepsDistinctSpelling(t *testing.T) {
	a, d := cleanupFixture()
	root := a.home + "/dev/site/node_modules"
	target := scan.Entry{Path: root, Directory: true, Removable: true}
	d.result.Entries[0] = target
	other := a.pages[page(scan.Large)]
	other.scanned = true
	other.result.Entries = []scan.Entry{
		{Path: root + "/pkg/same.js", Size: 1, Override: true},
		{Path: a.home + "/Dev/site/node_modules/pkg/distinct.js", Size: 2, Override: true},
		{Path: a.home + "/Dev/site/node_modules", Size: 4, Directory: true, Override: true},
	}
	other.selected = []bool{true, true, true}
	other.recount()
	stubCaseSensitivity(t, false)

	report := scan.RecycleReport{Moved: 1, Removed: []string{target.Path}}
	a.recycledSelection(d, report, []scan.Entry{target}, true)
	want := []bool{false, true, true}
	for i, e := range other.result.Entries {
		if other.selected[i] != want[i] || e.Override != want[i] {
			t.Errorf("%s selected=%t override=%t, want both %t", e.Path, other.selected[i], e.Override, want[i])
		}
	}
	if other.count != 2 || other.bytes != 6 {
		t.Fatalf("remaining count=%d bytes=%d", other.count, other.bytes)
	}
}

func TestRecycleMenuUnicodeCaseEquivalentDescendant(t *testing.T) {
	a, d := cleanupFixture()
	// U+023A and U+2C65 are case equivalents with different UTF-8 lengths.
	root := a.home + "/Ⱥ/cache"
	target := scan.Entry{Path: root, Directory: true, Removable: true}
	d.result.Entries[0] = target
	other := a.pages[page(scan.Old)]
	other.scanned = true
	descendant := a.home + "/ⱥ/cache/file.bin"
	sibling := a.home + "/ⱥ/cache2/file.bin"
	other.result.Entries = []scan.Entry{
		{Path: descendant, Size: 3, Override: true},
		{Path: sibling, Size: 5, Override: true},
	}
	other.selected = []bool{true, true}
	other.recount()
	stubCaseSensitivity(t, true)

	report := scan.RecycleReport{Moved: 1, Removed: []string{target.Path}}
	a.recycledSelection(d, report, []scan.Entry{target}, true)
	if other.selected[0] || other.result.Entries[0].Override {
		t.Error("case-equivalent descendant kept its selection or override")
	}
	if !other.selected[1] || !other.result.Entries[1].Override {
		t.Error("similarly prefixed sibling lost its selection or override")
	}
	if other.count != 1 || other.bytes != 5 {
		t.Fatalf("remaining count=%d bytes=%d", other.count, other.bytes)
	}
}

func TestRecycleMenuRetentionAuthorizesOnlySnapshot(t *testing.T) {
	a, d := cleanupFixture()
	d.result.Entries[0] = policyHoldFixture(t)
	d.selected[1] = true
	d.recount()
	d.filter()
	done := make(chan []scan.Entry, 1)
	a.recycleItems = func(_ context.Context, entries []scan.Entry) scan.RecycleReport {
		done <- entries
		return scan.RecycleReport{}
	}
	v := native.NewTester(a.view, 1120, 760)
	chooseRecycleRow(t, v, "Kept")
	if err := v.Click("仍然选择"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if err := v.Click("移入废纸篓"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if len(got) != 1 || got[0].Path != d.result.Entries[0].Path || !got[0].ConfirmedHold() {
			t.Fatal("expected only the confirmed policy hold at execution")
		}
		if !d.result.Entries[0].PolicyKept() || d.selected[0] || !d.selected[1] || d.count != 1 {
			t.Fatal("single confirmation changed the original hold or selection")
		}
	case <-time.After(time.Second):
		t.Fatal("no execution after both confirmations")
	}
}

func TestRecycleMenuBlocked(t *testing.T) {
	a, d := cleanupFixture()
	d.result.Entries[0].Removable = false
	a.config.ProtectedPaths = []string{d.result.Entries[1].Path}
	v := native.NewTester(a.view, 1120, 760)
	for _, e := range d.result.Entries[:2] {
		if err := v.RightClick(e.Name); err != nil {
			t.Fatal(err)
		}
		if len(v.Menu()) != 1 || v.ChooseMenuItem("移入废纸篓") == nil || a.confirmation != nil || a.retention != nil {
			t.Fatal("unavailable row offered recycling")
		}
		v.CloseMenu()
	}
}

func TestRecycleMenuRetentionAndCancel(t *testing.T) {
	a, d := cleanupFixture()
	d.result.Entries[0] = policyHoldFixture(t)
	d.selected[1] = true
	d.recount()
	d.filter()
	a.recycleItems = func(context.Context, []scan.Entry) scan.RecycleReport {
		t.Error("canceled action executed")
		return scan.RecycleReport{}
	}
	v := native.NewTester(a.view, 1120, 760)
	for _, accept := range []bool{false, true} {
		chooseRecycleRow(t, v, "Kept")
		if a.retention == nil || a.confirmation != nil {
			t.Fatal("missing retention prompt")
		}
		if accept {
			if err := v.Click("仍然选择"); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			if a.confirmation == nil || len(a.confirmation.options.Items) != 1 || a.confirmation.options.Items[0].path != d.result.Entries[0].Path {
				t.Fatal("missing single item confirmation")
			}
		}
		if err := v.Click("取消"); err != nil {
			t.Fatal(err)
		}
		if a.busy || a.retention != nil || a.confirmation != nil || d.selected[0] || !d.selected[1] || !d.result.Entries[0].PolicyKept() {
			t.Fatal("cancel changed selection or authorized a hold")
		}
	}
}

func TestRecycleMenuAI(t *testing.T) {
	a, d := aiFixture()
	d.selected[2] = true
	d.recount()
	v := native.NewTester(a.view, 1120, 760)
	if err := v.RightClick("打开 site"); err != nil {
		t.Fatal(err)
	}
	if v.ChooseMenuItem("移入废纸篓") == nil {
		t.Fatal("workspace was removable")
	}
	v.CloseMenu()
	if err := v.Click("打开 site"); err != nil {
		t.Fatal(err)
	}
	chooseRecycleRow(t, v, "查看 node_modules")
	if a.confirmation == nil || len(a.confirmation.options.Items) != 1 || a.confirmation.options.Items[0].path != d.result.Entries[1].Path {
		t.Fatal("wrong child")
	}
	a.finishConfirmation(a.confirmation, false)
	target := d.result.Entries[1]
	a.recycledSelection(d, scan.RecycleReport{Moved: 1, Removed: []string{target.Path}}, []scan.Entry{target}, true)
	if !d.stale || d.count != 1 || !d.selected[1] || d.result.Entries[1].Name != ".next" {
		t.Fatal("AI selection or stale flag lost")
	}
}

func TestRecycleMenuFilteredFile(t *testing.T) {
	a, d := cleanupFixture()
	a.page = page(scan.Large)
	a.pages[a.page] = d
	d.selected[0] = true
	d.recount()
	d.query = "Browser"
	d.filter()
	v := native.NewTester(a.view, 960, 680)
	chooseRecycleRow(t, v, "Browser")
	if a.confirmation == nil || len(a.confirmation.options.Items) != 1 || a.confirmation.options.Items[0].path != d.result.Entries[1].Path || d.hiddenSelected != 1 {
		t.Fatal("filtered row targeted hidden selection")
	}
	a.finishConfirmation(a.confirmation, false)
}

func TestRecycleMenuAIRoot(t *testing.T) {
	a, d := aiFixture()
	e := d.result.Entries[1]
	e.AI.IncludedIn = ""
	d.filter()
	v := native.NewTester(a.view, 1120, 760)
	chooseRecycleRow(t, v, "打开 node_modules")
	if a.confirmation == nil || len(a.confirmation.options.Items) != 1 || a.confirmation.options.Items[0].path != e.Path {
		t.Fatal("wrong AI root target")
	}
	a.finishConfirmation(a.confirmation, false)
}
