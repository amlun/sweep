package apps

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amlun/sweep/internal/scan"
)

func TestExternalOwnersAtReviewAndExecution(t *testing.T) {
	for _, before := range []bool{true, false} {
		for _, sameID := range []bool{true, false} {
			for _, upper := range []bool{true, false} {
				t.Run(stringBool(before)+"/"+stringBool(sameID)+"/"+stringBool(upper), func(t *testing.T) {
					home, root, app := fixture(t)
					id := app.BundleID
					if !sameID {
						id += ".helper"
					}
					if upper {
						id = strings.ToUpper(id)
					}
					external := fixtureApp(t, filepath.Join(home, "Downloads"), "Helper", id)
					paths := []string{
						"LaunchAgents/" + app.BundleID + ".helper.plist",
						"Application Scripts/" + app.BundleID + ".helper/data",
						"Containers/" + app.BundleID + ".helper/data",
						"Application Support/FileProvider/" + app.BundleID + ".helper/data",
						"Preferences/ByHost/" + app.BundleID + ".helper.UUID.plist",
					}
					for _, path := range paths {
						writeFixture(t, filepath.Join(home, "Library", path), "keep")
					}
					visible := before
					uninstallApplicationSearch = func(context.Context) ([]string, error) {
						if visible {
							return []string{app.Path, external.Path}, nil
						}
						return []string{app.Path}, nil
					}
					plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
					if err != nil {
						t.Fatal(err)
					}
					if before {
						if len(plan.Groups[0].Targets) != 1 {
							t.Fatalf("other owner offered: %+v", plan)
						}
						if sameID && !strings.Contains(strings.Join(plan.Groups[0].Warnings, ""), "相同标识") {
							t.Fatal(plan)
						}
						return
					}
					if len(plan.Groups[0].Targets) != 6 {
						t.Fatalf("missing review targets: %+v", plan)
					}
					for i := range plan.Groups[0].Targets {
						if i > 0 && plan.Groups[0].Targets[i].Selected {
							t.Fatal("optional association selected by default")
						}
						plan.Groups[0].Targets[i].Selected = true
					}
					visible = true
					out := Execute(context.Background(), plan, func(path string) error {
						if path != app.Path {
							t.Fatal("external owner's data removed", path)
						}
						return nil
					}, func(string) (bool, error) { return false, nil })
					if out.Moved != 1 || out.Unprocessed != 5 || len(out.Failed) == 0 {
						t.Fatal(out)
					}
				})
			}
		}
	}
}

func stringBool(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func TestHelperRecheckFailurePreservesExplicitSelection(t *testing.T) {
	home, root, app := fixture(t)
	agent := filepath.Join(home, "Library/LaunchAgents", app.BundleID+".worker.plist")
	writeFixture(t, agent, "keep")
	plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Groups[0].Targets) != 2 || plan.Groups[0].Targets[1].Selected {
		t.Fatal(plan)
	}
	plan.Groups[0].Targets[1].Selected = true
	uninstallApplicationSearch = func(context.Context) ([]string, error) { return nil, errors.New("index unavailable") }
	out := Execute(context.Background(), plan, func(path string) error {
		if path != app.Path {
			t.Fatal("unverified helper removed")
		}
		return nil
	}, func(string) (bool, error) { return false, nil })
	if out.Moved != 1 || len(out.Failed) != 1 {
		t.Fatal(out)
	}
}

func TestCaseInsensitiveRootDuplicatePreservesData(t *testing.T) {
	home, root, app := fixture(t)
	writeFixture(t, filepath.Join(home, "Library/LaunchAgents", app.BundleID+".plist"), "keep")
	fixtureApp(t, root, "Copy", strings.ToUpper(app.BundleID))
	plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
	if err != nil || len(plan.Groups[0].Targets) != 1 {
		t.Fatalf("%+v %v", plan, err)
	}
}
