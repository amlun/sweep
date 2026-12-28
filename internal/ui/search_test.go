package ui

import (
	"fmt"
	"testing"

	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func TestSearchMakesHiddenSelectionsExplicitAndCanBeCleared(t *testing.T) {
	a := newApp("/Users/demo")
	a.page = page(scan.Large)
	d := a.pages[a.page]
	d.scanned = true
	d.result.Entries = []scan.Entry{
		{Name: "Archive", Path: "/demo/archive.zip", Size: 200, Removable: true},
		{Name: "Video", Path: "/demo/video.mov", Size: 300, Removable: true},
		{Name: "Keep", Path: "/demo/keep", Removable: false},
	}
	d.selected = []bool{false, true, false}
	d.recount()
	d.query = "archive"
	d.filter()
	v := native.NewTester(a.view, 960, 680)
	if d.hiddenSelected != 1 || d.selectable != 1 || !v.HasText("已选 1 项 · 筛选外 1 项") || !v.HasText("已选") || !v.HasText("300 B") {
		t.Fatalf("filtered-out cleanup target is not explicit: hidden=%d text=%v", d.hiddenSelected, v.Texts())
	}
	if err := v.Click("全选"); err != nil {
		t.Fatal(err)
	}
	if d.count != 2 || d.hiddenSelected != 1 || !d.selected[0] || !d.selected[1] || d.selected[2] {
		t.Fatal("select-all did not preserve existing hidden choices or included a read-only entry")
	}
	d.query = "no-match"
	d.filter()
	v.Frame()
	if d.selectable != 0 || d.hiddenSelected != 2 {
		t.Fatal("empty search dropped hidden selections")
	}
	if err := v.Click("清除搜索"); err != nil {
		t.Fatal(err)
	}
	if d.query != "" || len(d.visible) != 3 || d.count != 2 || d.hiddenSelected != 0 {
		t.Fatal("clearing search changed selected targets or failed to restore results")
	}
}

func TestResultSearchTracksNewSnapshotAndPreservesSelection(t *testing.T) {
	d := &pageData{result: scan.Result{Entries: []scan.Entry{
		{Name: "Editor", Path: "/demo/Applications/Editor.app", BundleID: "com.example.editor", Size: 100, Removable: true},
		{Name: "Archive", Path: "/demo/Downloads/archive.zip", Size: 200, Removable: true},
	}}, selected: []bool{false, true}}
	d.recount()
	d.query = "COM.EXAMPLE"
	d.filter()
	if len(d.visible) != 1 || d.visible[0] != 0 || d.count != 1 || d.bytes != 200 {
		t.Fatal("search lost identity matching or changed selection")
	}
	d.result.Entries = []scan.Entry{{Name: "Replacement", Path: "/demo/new", Category: "开发缓存"}, {Name: "Other", Path: "/demo/other"}}
	d.filter()
	if len(d.visible) != 0 {
		t.Fatal("search returned entries from a previous snapshot")
	}
	d.query = "开发缓存"
	d.filter()
	if len(d.visible) != 1 || d.visible[0] != 0 {
		t.Fatal("new snapshot categories were not searchable")
	}
	d.result.Entries = d.result.Entries[1:]
	d.filter()
	if len(d.visible) != 0 {
		t.Fatal("pruned result retained its old search index")
	}
}

func BenchmarkResultSearch20000(b *testing.B) {
	d := &pageData{result: scan.Result{Entries: make([]scan.Entry, 20000)}}
	for i := range d.result.Entries {
		d.result.Entries[i] = scan.Entry{Name: fmt.Sprintf("Editor-%05d", i), Path: fmt.Sprintf("/Users/demo/Library/Caches/com.example.editor/%05d", i), Category: "应用缓存", BundleID: "com.example.editor"}
	}
	d.query = "editor"
	d.filter()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d.query = "EDITOR"
		if i%2 == 0 {
			d.query = "123"
		}
		d.filter()
	}
}
