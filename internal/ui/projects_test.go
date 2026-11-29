package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/settings"
	native "github.com/egoist/mygo/ui"
)

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
}

func TestProjectRootsAreValidatedAndReachDeepScans(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(home)
	deep := a.pages[page(scan.Deep)]
	deep.scanned = true
	ai := a.pages[page(scan.AI)]
	ai.scanned = true
	projects := filepath.Join(home, "Projects")
	mustMkdir(t, projects)
	a.addProjectRoot(home)
	if len(a.config.ProjectRoots) != 0 {
		t.Fatal("whole home directory accepted as a project root")
	}
	a.addProjectRoot(projects)
	a.addProjectRoot(projects)
	if len(a.config.ProjectRoots) != 1 || !deep.needsRescan() {
		t.Fatalf("root not added once or deep results not invalidated: %v", a.config.ProjectRoots)
	}
	if !ai.needsRescan() {
		t.Fatal("adding a root left the AI worktree inventory current")
	}
	a.addProjectRoot(filepath.Join(home, "Library"))
	if len(a.config.ProjectRoots) != 1 || a.message == "" {
		t.Fatal("protected location accepted as a project root")
	}
	o := a.scanOptions(page(scan.Deep), deep)
	if len(o.ProjectRoots) != 1 || o.ProjectRoots[0] != projects || o.ProjectIdleDays != a.config.ProjectIdleDays {
		t.Fatalf("deep scan options miss project settings: %+v", o)
	}
	o.ProjectRoots[0] = "changed"
	if a.config.ProjectRoots[0] != projects {
		t.Fatal("scan options share the settings slice")
	}
	for i := range settings.MaxProjectRoots {
		dir := filepath.Join(home, fmt.Sprintf("p%d", i))
		mustMkdir(t, dir)
		a.addProjectRoot(dir)
	}
	if len(a.config.ProjectRoots) != settings.MaxProjectRoots {
		t.Fatalf("project root limit not enforced: %d", len(a.config.ProjectRoots))
	}
	ai.stale = false
	a.removeProjectRoot(projects)
	if len(a.config.ProjectRoots) != settings.MaxProjectRoots-1 {
		t.Fatal("project root not removed")
	}
	if !ai.needsRescan() {
		t.Fatal("removing a root left the AI worktree inventory current")
	}
}

func TestProjectSettingsFitWithProtectionAndRules(t *testing.T) {
	store, candidate := ruleUpdateFixture(t)
	a := newApp("/Users/demo")
	a.page = settingsPage
	a.config.ProtectedPaths = []string{"/Users/demo/keep"}
	a.config.ProjectRoots = []string{"/Users/demo/Projects", "/Users/demo/work"}
	a.ruleStore, a.ruleCandidate = store, candidate
	a.ruleURL = "https://example.invalid/signed-rules.json"
	v := native.NewTester(a.view, 960, 680)
	for _, label := range []string{"项目产物", "添加目录…", "安装规则", "回滚规则"} {
		scrollUntilVisible(t, v, label)
	}
	scrollUntilVisible(t, v, "移除")
	if !v.HasText("~/Projects") {
		t.Fatal("registered project root not listed")
	}
}
