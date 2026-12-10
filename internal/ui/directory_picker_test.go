package ui

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/amlun/sweep/internal/scan"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

func TestScopePickerWaitsForConfirmation(t *testing.T) {
	for _, mode := range []scan.Mode{scan.Large, scan.Old, scan.Duplicates, scan.Space} {
		for _, scanned := range []bool{false, true} {
			for _, outcome := range []string{"cancel", "confirm", "error"} {
				t.Run(fmt.Sprintf("%s/scanned=%t/%s", mode, scanned, outcome), func(t *testing.T) {
					home := t.TempDir()
					a := newApp(home)
					a.page = page(mode)
					d := a.pages[a.page]
					d.scanned = scanned
					d.query = "saved search"
					a.message = "saved message"
					if scanned {
						d.result.Entries = []scan.Entry{{Path: filepath.Join(home, "saved"), Name: "saved", Size: 42, Removable: true}}
						d.selected = []bool{true}
						d.count, d.bytes = 1, 42
						d.filter()
					}
					var complete func([]string, error)
					opens := 0
					a.directoryDialog = func(o mygo.OpenDialogOptions, done func([]string, error)) {
						opens++
						if !o.Directory || o.DefaultPath != d.scope {
							t.Fatalf("wrong picker options: %+v", o)
						}
						complete = done
					}
					v := native.NewTester(a.view, 960, 680)
					before := v.Texts()
					if err := v.Click("选择目录…"); err != nil {
						t.Fatal(err)
					}
					if !a.choosingDirectory || a.busy || a.cancel != nil || a.progress != (scan.Progress{}) {
						t.Fatal("opening picker started scan activity")
					}
					if !reflect.DeepEqual(before, v.Texts()) {
						t.Fatalf("picker changed page text: before=%v after=%v", before, v.Texts())
					}
					a.chooseScope()
					a.chooseProjectRoot()
					a.chooseAIStorage("codex", "Codex")
					a.start(page(scan.Smart))
					a.navigate(homePage)
					a.recycle()
					a.openSpace(home)
					v.Frame()
					if opens != 1 || a.page != page(mode) || a.pages[a.page] != d || a.busy || a.cancel != nil {
						t.Fatal("picker allowed another picker, navigation, cleanup or scan")
					}
					switch outcome {
					case "confirm":
						chosen := t.TempDir()
						complete([]string{chosen}, nil)
						if a.choosingDirectory || !a.busy || a.cancel == nil || a.pages[a.page].scope != chosen || a.pages[a.page].scopeRoot != chosen {
							t.Fatal("confirmation did not start scan of chosen directory")
						}
						a.cancel()
					case "cancel":
						complete(nil, nil)
						v.Frame()
						if a.choosingDirectory || a.busy || a.cancel != nil || a.pages[a.page] != d || !reflect.DeepEqual(before, v.Texts()) {
							t.Fatal("cancel changed the page or started a scan")
						}
					case "error":
						complete(nil, errors.New("picker failed"))
						if a.choosingDirectory || a.busy || a.cancel != nil || a.pages[a.page] != d || a.message != "无法选择目录：picker failed" {
							t.Fatal("picker failure did not retain results and release guard")
						}
					}
				})
			}
		}
	}
}

func TestSettingsDirectoryPickersDoNotStartActivity(t *testing.T) {
	for _, kind := range []string{"project", "AI"} {
		t.Run(kind, func(t *testing.T) {
			a := newApp(t.TempDir())
			a.page = settingsPage
			var complete func([]string, error)
			opens := 0
			a.directoryDialog = func(_ mygo.OpenDialogOptions, done func([]string, error)) { opens++; complete = done }
			v := native.NewTester(a.view, 1120, 760)
			before := v.Texts()
			choose := func() {
				if kind == "project" {
					a.chooseProjectRoot()
				} else {
					a.chooseAIStorage("codex", "Codex")
				}
			}
			choose()
			choose()
			a.start(page(scan.AI))
			a.navigate(page(scan.Large))
			v.Frame()
			if opens != 1 || !a.choosingDirectory || a.busy || a.cancel != nil || a.page != settingsPage || !reflect.DeepEqual(before, v.Texts()) {
				t.Fatal("settings picker started activity or allowed concurrent action")
			}
			complete(nil, nil)
			v.Frame()
			if a.choosingDirectory || a.busy || a.cancel != nil || len(a.config.ProjectRoots) != 0 || len(a.config.AIPaths) != 0 || !reflect.DeepEqual(before, v.Texts()) {
				t.Fatal("canceling settings picker changed the page or settings")
			}
		})
	}
}
