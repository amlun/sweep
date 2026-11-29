package ui

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/amlun/sweep/internal/rules"
	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func ruleUpdateFixture(t *testing.T) (*rules.Store, *rules.Update) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pack, err := os.ReadFile("../rules/builtin.json")
	if err != nil {
		t.Fatal(err)
	}
	builtin, err := rules.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	pack = bytes.Replace(pack, []byte(`"`+builtin.Version()+`"`), []byte(`"test.2"`), 1)
	data, err := rules.Sign(pack, rules.BuiltinSequence+1, "保留更多应用个人数据", "test", private)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]ed25519.PublicKey{"test": public}
	candidate, err := rules.Verify(data, keys)
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return rules.NewStore(filepath.Join(root, "state.json"), keys), candidate
}

func TestRuleUpdateControlsFitSettingsAndCancelReview(t *testing.T) {
	store, candidate := ruleUpdateFixture(t)
	for _, appearance := range []string{"light", "dark"} {
		a := newApp("/Users/demo")
		a.page = settingsPage
		a.config.Appearance = appearance
		a.config.ProtectedPaths = []string{"/Users/demo/keep"}
		a.ruleStore, a.ruleCandidate = store, candidate
		a.ruleURL = "https://example.invalid/signed-rules.json"
		v := native.NewTester(a.view, 960, 680)
		for _, label := range []string{"检查更新", "导入规则…", "回滚规则", "安装规则", "取消更新"} {
			scrollUntilVisible(t, v, label)
		}
		if !v.HasText("新规则 test.2 · 保留更多应用个人数据") {
			t.Fatal("verified candidate change summary missing")
		}
		if err := v.Click("取消更新"); err != nil {
			t.Fatal(err)
		}
		if a.ruleCandidate != nil || a.ruleSnapshot.Downloaded {
			t.Fatal("canceling review installed rules or retained candidate")
		}
	}
}

func TestRuleSwitchRequiresRescanBeforeCleanup(t *testing.T) {
	store, candidate := ruleUpdateFixture(t)
	a := newApp("/Users/demo")
	for _, p := range []page{page(scan.Smart), page(scan.Deep), page(scan.AI)} {
		d := a.pages[p]
		d.scanned = true
		d.result.Entries = []scan.Entry{{Path: "/Users/demo/Library/Caches/Editor", Removable: true}}
		d.selected = []bool{true}
		d.recount()
	}
	snapshot, err := store.Install(candidate)
	if err != nil {
		t.Fatal(err)
	}
	a.ruleSwitched(snapshot)
	for _, p := range []page{page(scan.Smart), page(scan.Deep), page(scan.AI)} {
		if d := a.pages[p]; !d.needsRescan() || d.count != 0 {
			t.Fatalf("results matched by the previous rules stayed actionable on %s", p)
		}
	}
	if a.ruleSnapshot.Set.Version() != "test.2" || a.ruleCandidate != nil {
		t.Fatal("rule switch did not activate the installed snapshot")
	}
}

func TestChangingRuleSnapshotPreservesExistingScanPolicy(t *testing.T) {
	store, candidate := ruleUpdateFixture(t)
	a := newApp("/Users/demo")
	d := a.pages[page(scan.Smart)]
	d.scanned = true
	d.result.RuleVersion = a.ruleSnapshot.Set.Version()
	d.result.Entries = []scan.Entry{{Path: "/Users/demo/Library/Caches/Editor", RuleVersion: d.result.RuleVersion}}
	old := a.ruleSnapshot.Set
	snapshot, err := store.Install(candidate)
	if err != nil {
		t.Fatal(err)
	}
	a.ruleSnapshot = snapshot
	if d.stale || d.result.RuleVersion != old.Version() || a.ruleSnapshot.Set.Version() != "test.2" {
		t.Fatal("rule activation rewrote existing scan results")
	}
	// Restoring does not mutate the policy retained by the scan or installed snapshot.
	rolled, err := store.Rollback()
	if err != nil || rolled.Downloaded || snapshot.Set.Version() != "test.2" || d.result.RuleVersion != old.Version() {
		t.Fatalf("rollback mutated a retained snapshot: %+v %v", rolled, err)
	}
}
