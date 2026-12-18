package apps

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amlun/sweep/internal/rules"
	"github.com/amlun/sweep/internal/scan"
)

func TestPrepareUserAssociationsHaveExactOwnershipAndDefaults(t *testing.T) {
	home, root, app := fixture(t)
	fixtures := map[string]bool{
		"Containers/" + app.BundleID + ".extension/data":                       true,
		"Containers/" + app.BundleID + "Other/data":                            false,
		"Application Scripts/" + app.BundleID + "Other/script":                 false,
		"Application Support/FileProvider/" + app.BundleID + "/data":           true,
		"Application Support/FileProvider/" + app.BundleID + ".extension/data": true,
		"Application Support/FileProvider/" + app.BundleID + "Other/data":      false,
		"WebKit/com.apple.WebKit.WebContent/" + app.BundleID + "/data":         true,
		"Group Containers/" + app.BundleID + ".helper/data":                    false,
		"LaunchAgents/" + app.BundleID + ".plist":                              true,
		"LaunchAgents/" + app.BundleID + ".helper.plist":                       true,
		"LaunchAgents/" + app.BundleID + "Other.plist":                         false,
		"LaunchAgents/" + app.BundleID + "..plist":                             false,
		"LaunchAgents/" + app.BundleID + ".helper.txt":                         false,
		"Application Scripts/" + app.BundleID + "/script":                      true,
		"Application Scripts/" + app.BundleID + ".helper/script":               true,
		"Group Containers/" + app.BundleID + "/document":                       true,
		"Group Containers/TEAM." + app.BundleID + "/document":                  false,
		"Group Containers/group.shared/document":                               false,
	}
	for relative := range fixtures {
		writeFixture(t, filepath.Join(home, "Library", relative), "fixture")
	}
	plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	targets := map[string]Target{}
	for _, target := range plan.Groups[0].Targets[1:] {
		targets[target.Entry.Path] = target
	}
	for relative, want := range fixtures {
		path := filepath.Join(home, "Library", relative)
		personal := !strings.HasPrefix(relative, "LaunchAgents/")
		if personal {
			path = filepath.Dir(path)
		}
		target, found := targets[path]
		if found != want {
			t.Fatalf("%s: found=%v want=%v", relative, found, want)
		}
		if found && (target.Personal != personal || !target.Selected) {
			t.Fatalf("incorrect defaults: %+v", target)
		}
	}
	if len(targets) != 9 {
		t.Fatalf("unexpected targets: %+v", targets)
	}
}

func TestLaunchAgentHelperOwnedByAnotherInstalledAppIsOmitted(t *testing.T) {
	home, root, app := fixture(t)
	fixtureApp(t, root, "Helper", app.BundleID+".helper")
	for _, suffix := range []string{".helper.plist", ".helper.worker.plist"} {
		writeFixture(t, filepath.Join(home, "Library/LaunchAgents", app.BundleID+suffix), "fixture")
	}
	plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Groups[0].Targets) != 1 {
		t.Fatalf("ambiguous helper ownership: %+v", plan)
	}
}

func TestNewAssociationsRespectSharedOwnersAndProtection(t *testing.T) {
	for _, shared := range []bool{false, true} {
		home, root, app := fixture(t)
		agent := filepath.Join(home, "Library/LaunchAgents", app.BundleID+".plist")
		writeFixture(t, agent, "fixture")
		writeFixture(t, filepath.Join(home, "Library/Application Scripts", app.BundleID, "script"), "fixture")
		writeFixture(t, filepath.Join(home, "Library/Group Containers", app.BundleID, "data"), "fixture")
		set, err := rules.Builtin()
		if err != nil {
			t.Fatal(err)
		}
		if shared {
			fixtureApp(t, root, "Copy", app.BundleID)
		}
		plan, err := prepareWithRules(context.Background(), home, []scan.Entry{app}, []string{root}, set, []string{agent})
		if err != nil {
			t.Fatal(err)
		}
		if shared {
			if len(plan.Groups[0].Targets) != 1 {
				t.Fatal("shared data offered")
			}
		} else {
			for _, target := range plan.Groups[0].Targets {
				if target.Entry.Path == agent && (!target.Protected || target.Selected) {
					t.Fatalf("protected agent: %+v", target)
				}
			}
		}
	}
}

func TestNewAssociationsRejectSymlinksAndChangesBeforeExecution(t *testing.T) {
	for _, relative := range []string{"LaunchAgents/com.example.editor.plist", "Application Scripts/com.example.editor", "Group Containers/com.example.editor", "Application Scripts/com.example.editor.helper", "Containers/com.example.editor.helper", "Application Support/FileProvider/com.example.editor.helper", "Preferences/ByHost/com.example.editor.UUID.plist", "Cookies/com.example.editor.binarycookies", "WebKit/com.apple.WebKit.WebContent/com.example.editor"} {
		t.Run(relative, func(t *testing.T) {
			home, root, app := fixture(t)
			path := filepath.Join(home, "Library", relative)
			writeFixture(t, filepath.Join(home, "Documents/keep"), "keep")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(home, "Documents"), path); err != nil {
				t.Fatal(err)
			}
			plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.Groups[0].Targets) != 1 {
				t.Fatal("symlink offered")
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			dataPath := path
			if !strings.HasSuffix(path, ".plist") && !strings.HasSuffix(path, ".binarycookies") {
				dataPath = filepath.Join(path, "data")
			}
			writeFixture(t, dataPath, "original")
			plan, err = prepare(context.Background(), home, []scan.Entry{app}, []string{root})
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.Groups[0].Targets) != 2 {
				t.Fatalf("missing target: %+v", plan)
			}
			plan.Groups[0].Targets[1].Selected = true
			writeFixture(t, dataPath, "changed after review")
			out := Execute(context.Background(), plan, func(path string) error {
				if path != app.Path {
					t.Fatal("changed association removed")
				}
				return nil
			}, func(string) (bool, error) { return false, nil })
			if out.Moved != 1 || len(out.Failed) != 1 {
				t.Fatalf("incorrect result: %+v", out)
			}
		})
	}
}

func TestPrepareHomebrewCaskWarningWithoutExecutingBrew(t *testing.T) {
	home, root, app := fixture(t)
	prefix := filepath.Join(home, "brew")
	brew := filepath.Join(prefix, "bin/brew")
	writeFixture(t, brew, "#!/bin/sh\nexit 99\n")
	if err := os.Chmod(brew, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(brew))
	link := filepath.Join(prefix, "Caskroom/editor/1.2.3", filepath.Base(app.Path))
	if err := os.MkdirAll(filepath.Dir(link), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(app.Path, link); err != nil {
		t.Fatal(err)
	}
	plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(plan.Groups[0].Warnings, "\n"), "Homebrew cask：editor") {
		t.Fatalf("missing cask warning: %+v", plan)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := caskForApp(ctx, app.Path, []string{filepath.Join(prefix, "Caskroom")}); got != "" {
		t.Fatalf("canceled detection: %s", got)
	}
	t.Setenv("PATH", home)
	if got := homebrewCask(context.Background(), app.Path); got != "" {
		t.Fatalf("missing brew should be nonfatal: %s", got)
	}
}

func TestExecutePreservesLaunchAgentWhenHelperOwnerAppears(t *testing.T) {
	home, root, app := fixture(t)
	agent := filepath.Join(home, "Library/LaunchAgents", app.BundleID+".helper.plist")
	writeFixture(t, agent, "fixture")
	plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Groups[0].Targets) != 2 {
		t.Fatalf("missing helper: %+v", plan)
	}
	plan.Groups[0].Targets[1].Selected = true
	fixtureApp(t, root, "Helper", app.BundleID+".helper")
	out := Execute(context.Background(), plan, func(path string) error {
		if path != app.Path {
			t.Fatal("newly shared helper removed")
		}
		return nil
	}, func(string) (bool, error) { return false, nil })
	if out.Moved != 1 || len(out.Failed) != 1 {
		t.Fatalf("incorrect result: %+v", out)
	}
}

func TestLaunchAgentExactPlistSurvivesShorterInstalledPrefix(t *testing.T) {
	home, root, app := fixture(t)
	// Simulate another installed id that is only a prefix of this app's id.
	parts := strings.Split(app.BundleID, ".")
	if len(parts) < 2 {
		t.Fatal(app.BundleID)
	}
	prefix := strings.Join(parts[:len(parts)-1], ".")
	fixtureApp(t, root, "Prefix", prefix)
	agent := filepath.Join(home, "Library/LaunchAgents", app.BundleID+".plist")
	helper := filepath.Join(home, "Library/LaunchAgents", app.BundleID+".worker.plist")
	writeFixture(t, agent, "fixture")
	writeFixture(t, helper, "fixture")
	plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, target := range plan.Groups[0].Targets {
		found[target.Entry.Path] = true
	}
	if !found[agent] || !found[helper] {
		t.Fatalf("prefix owner stole launch agents: %+v", plan.Groups[0].Targets)
	}
}

func TestByHostAndLibraryCookiesArePersonalFiles(t *testing.T) {
	home, root, app := fixture(t)
	paths := map[string]bool{
		"Preferences/ByHost/" + app.BundleID + ".UUID.plist":      true,
		"Preferences/ByHost/" + app.BundleID + "Other.UUID.plist": false,
		"Preferences/ByHost/" + app.BundleID + "..plist":          false,
		"Preferences/ByHost/" + app.BundleID + ".UUID.txt":        false,
		"Cookies/" + app.BundleID + ".binarycookies":              true,
		"Cookies/" + app.BundleID + ".helper.binarycookies":       false,
	}
	for path := range paths {
		writeFixture(t, filepath.Join(home, "Library", path), "personal")
	}
	writeFixture(t, filepath.Join(home, "Library/Preferences/ByHost", app.BundleID+".directory.plist/data"), "keep")
	plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]Target{}
	for _, target := range plan.Groups[0].Targets[1:] {
		found[target.Entry.Path] = target
	}
	if len(found) != 2 {
		t.Fatal(found)
	}
	for path, want := range paths {
		target, ok := found[filepath.Join(home, "Library", path)]
		if ok != want || ok && (!target.Personal || !target.Selected) {
			t.Fatalf("%s: %+v %v", path, target, ok)
		}
	}
}

func TestDerivedPersonalAssociationsExcludeOtherOwnersAtReviewAndExecution(t *testing.T) {
	for _, installedBefore := range []bool{true, false} {
		home, root, app := fixture(t)
		for _, relative := range []string{"Application Scripts", "Containers", "Application Support/FileProvider"} {
			writeFixture(t, filepath.Join(home, "Library", relative, app.BundleID+".helper/data"), "personal")
		}
		if installedBefore {
			fixtureApp(t, root, "Helper", app.BundleID+".helper")
		}
		plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
		if err != nil {
			t.Fatal(err)
		}
		if installedBefore {
			if len(plan.Groups[0].Targets) != 1 {
				t.Fatal(plan)
			}
			continue
		}
		if len(plan.Groups[0].Targets) != 4 {
			t.Fatal(plan)
		}
		for i := range plan.Groups[0].Targets {
			plan.Groups[0].Targets[i].Selected = true
		}
		fixtureApp(t, root, "Helper", app.BundleID+".helper")
		out := Execute(context.Background(), plan, func(path string) error {
			if path != app.Path {
				t.Fatal("other owner's association removed", path)
			}
			return nil
		}, func(string) (bool, error) { return false, nil })
		if out.Moved != 1 || len(out.Failed) != 3 {
			t.Fatal(out)
		}
	}
}

func TestBundleResidualsUseIdentifierNotDisplayName(t *testing.T) {
	home, root, app := fixture(t)
	id := app.BundleID
	want := []string{
		"Caches/" + id + ".ShipIt",
		"Caches/com.crashlytics.data/" + id + "/report",
		"Autosave Information/" + id + "/note",
		"Input Methods/" + id + ".app/Contents/Info.plist",
		"SyncedPreferences/" + id + ".plist",
	}
	for _, rel := range want {
		writeFixture(t, filepath.Join(home, "Library", rel), "left")
	}
	writeFixture(t, filepath.Join(home, "Library/Caches/Editor/data"), "name")
	if err := os.MkdirAll(filepath.Join(home, "Library/QuickLook"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("elsewhere", filepath.Join(home, "Library/QuickLook", id+".qlgenerator")); err != nil {
		t.Fatal(err)
	}
	plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]Target{}
	for _, target := range plan.Groups[0].Targets[1:] {
		found[target.Entry.Path] = target
	}
	for _, rel := range []string{
		"Caches/" + id + ".ShipIt",
		"Caches/com.crashlytics.data/" + id,
		"Autosave Information/" + id,
		"Input Methods/" + id + ".app",
		"SyncedPreferences/" + id + ".plist",
	} {
		target, ok := found[filepath.Join(home, "Library", rel)]
		if !ok || !target.Selected || target.Entry.RuleID != "uninstall.bundle-residual" {
			t.Fatalf("missing residual %s: %+v", rel, target)
		}
	}
	if _, ok := found[filepath.Join(home, "Library/Caches/Editor")]; ok {
		t.Fatal("display-name cache was attributed")
	}
	if _, ok := found[filepath.Join(home, "Library/QuickLook", id+".qlgenerator")]; ok {
		t.Fatal("symlink residual was attributed")
	}
}

func TestBoundedAssociationsAndSystemHelperWarnings(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"com.example.appOther.plist", "com.example.app..plist", "com.example.app.helper.txt"} {
		writeFixture(t, filepath.Join(root, name), "keep")
	}
	if systemHelperExists(context.Background(), root, "com.example.app") {
		t.Fatal("non-boundary helper matched")
	}
	writeFixture(t, filepath.Join(root, "com.example.app.worker.plist"), "config")
	if !systemHelperExists(context.Background(), root, "com.example.app") {
		t.Fatal("missing system helper warning")
	}
	if len(boundedNames(root, 2)) != 2 {
		t.Fatal("directory read unbounded")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if systemHelperExists(ctx, root, "com.example.app") || len(userPersonalAssociations(ctx, root, "com.example.app", nil)) != 0 {
		t.Fatal("cancellation ignored")
	}
}
