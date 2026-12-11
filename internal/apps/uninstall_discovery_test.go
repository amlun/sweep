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
		"LaunchAgents/" + app.BundleID + ".plist":                true,
		"LaunchAgents/" + app.BundleID + ".helper.plist":         true,
		"LaunchAgents/" + app.BundleID + "Other.plist":           false,
		"LaunchAgents/" + app.BundleID + "..plist":               false,
		"LaunchAgents/" + app.BundleID + ".helper.txt":           false,
		"Application Scripts/" + app.BundleID + "/script":        true,
		"Application Scripts/" + app.BundleID + ".helper/script": false,
		"Group Containers/" + app.BundleID + "/document":         true,
		"Group Containers/TEAM." + app.BundleID + "/document":    false,
		"Group Containers/group.shared/document":                 false,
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
		if found && (target.Personal != personal || target.Selected == personal) {
			t.Fatalf("incorrect defaults: %+v", target)
		}
	}
	if len(targets) != 4 {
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
	for _, relative := range []string{"LaunchAgents/com.example.editor.plist", "Application Scripts/com.example.editor", "Group Containers/com.example.editor"} {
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
			if !strings.HasSuffix(path, ".plist") {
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
