package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func TestAIStorageChangesInvalidateInventoryAndOverrideEnvironment(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	custom := filepath.Join(home, "models")
	if err := os.MkdirAll(custom, 0700); err != nil {
		t.Fatal(err)
	}
	a := newApp(home)
	d := a.pages[page(scan.AI)]
	d.scanned = true
	a.setAIStorage("ollama", custom)
	if a.config.AIPaths["ollama"] != custom || !d.stale {
		t.Fatalf("storage change did not invalidate inventory: %+v stale=%v", a.config.AIPaths, d.stale)
	}
	t.Setenv("OLLAMA_MODELS", filepath.Join(home, "environment-models"))
	options := a.scanOptions(page(scan.AI), d)
	if options.AIPaths["ollama"] != custom {
		t.Fatal("explicit user location did not override environment")
	}
	options.AIPaths["ollama"] = "changed-copy"
	if a.config.AIPaths["ollama"] != custom {
		t.Fatal("scan options share mutable settings")
	}
	a.setAIStorage("ollama", home)
	if a.config.AIPaths["ollama"] != custom || a.message == "" {
		t.Fatal("broad user directory replaced a tool storage root")
	}
}

func TestAIStorageSettingsFitScrollableSmallWindow(t *testing.T) {
	a := newApp("/Users/demo")
	a.page = settingsPage
	v := native.NewTester(a.view, 960, 680)
	for _, label := range []string{"AI 存储位置", "AI 存储工具", "选择 Codex 存储位置"} {
		scrollUntilVisible(t, v, label)
	}
}

func TestRetentionSettingsInvalidateAISelection(t *testing.T) {
	for _, label := range []string{"1 天", "14 天"} {
		t.Run(label, func(t *testing.T) {
			a := newApp("/Users/demo")
			a.page = settingsPage
			d := a.pages[page(scan.AI)]
			d.scanned = true
			d.result.Entries = []scan.Entry{{Path: "/Users/demo/agent/cache", Removable: true, Size: 100}}
			d.selected = []bool{true}
			d.recount()
			v := native.NewTester(a.view, 960, 680)
			scrollUntilVisible(t, v, label)
			if err := v.Click(label); err != nil {
				t.Fatal(err)
			}
			if !d.needsRescan() || d.count != 0 || d.selected[0] {
				t.Fatal("retention changed but the previous AI selection remained actionable")
			}
		})
	}
}
