package ui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func policyHoldFixture(t *testing.T) scan.Entry {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "kept.bin")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	captured, err := scan.Capture(context.Background(), dir, path, "应用缓存")
	if err != nil {
		t.Fatal(err)
	}
	captured.Name = "Kept"
	captured.Category = "应用缓存"
	captured = scan.HoldForPolicy(captured, "仍在保留期限内，已保留")
	if !captured.PolicyKept() {
		t.Fatal("fixture is not a policy hold")
	}
	return captured
}

func TestPolicyHoldAsksBeforeSelection(t *testing.T) {
	a, d := cleanupFixture()
	captured := policyHoldFixture(t)
	ready := scan.Entry{Path: a.home + "/Library/Caches/ready", Name: "Ready", Category: "应用缓存", Size: 10, Removable: true}
	blocked := scan.Entry{Path: a.home + "/Library/Logs/blocked", Name: "Blocked", Category: "日志文件", Size: 10, Note: "无法确认归属，已保留"}
	d.result.Entries = []scan.Entry{ready, captured, blocked}
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	d.cleanup.dirty = true
	v := native.NewTester(a.view, 1120, 760)

	if err := v.Click("全选"); err != nil {
		t.Fatal(err)
	}
	if !v.HasText("仍要选择这些保留项？") || !d.selected[0] || d.selected[1] || d.selected[2] {
		t.Fatalf("select all included a policy hold before confirmation: selected=%v texts=%v", d.selected, v.Texts())
	}
	if err := v.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if d.selected[1] || d.result.Entries[1].Override {
		t.Fatal("cancel selected the policy hold")
	}
	if err := v.Click("全选"); err != nil || !v.HasText("仍要选择这些保留项？") {
		t.Fatal(err)
	}
	if err := v.Click("仍然选择"); err != nil {
		t.Fatal(err)
	}
	if !d.selected[0] || !d.selected[1] || !d.result.Entries[1].ConfirmedHold() || d.selected[2] {
		t.Fatalf("confirmation did not select only the policy hold: selected=%v override=%v", d.selected, d.result.Entries[1].Override)
	}

	if err := v.Click("取消选择"); err != nil {
		t.Fatal(err)
	}
	if d.count != 0 || d.result.Entries[1].Override {
		t.Fatal("clear selection left a confirmation in place")
	}
	if err := v.Click("选择不建议现在清理"); err != nil {
		t.Fatal(err)
	}
	if !v.HasText("仍要选择这些保留项？") || d.selected[0] || d.selected[1] {
		t.Fatalf("section selection skipped the warning: selected=%v", d.selected)
	}
	if err := v.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if _, ok := v.Access("选择 Blocked"); ok {
		t.Fatal("a safety hold became selectable")
	}
	if err := v.Click("选择 Kept"); err != nil {
		t.Fatal(err)
	}
	if d.selected[1] || !v.HasText("仍要选择这些保留项？") {
		t.Fatal("checking a policy hold selected it immediately")
	}
	if err := v.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if d.selected[1] {
		t.Fatal("cancel left the row selected")
	}
	if err := v.Click("选择 Kept"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("仍然选择"); err != nil {
		t.Fatal(err)
	}
	if !d.selected[1] || !d.result.Entries[1].ConfirmedHold() {
		t.Fatal("confirmed row was not selected")
	}
	if i18n.T("select_anyway") == "" {
		t.Fatal("missing select action")
	}
}
