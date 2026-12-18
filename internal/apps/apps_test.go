package apps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/scan"
)

func writeFixture(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) (string, string, scan.Entry) {
	t.Helper()
	previous := uninstallApplicationSearch
	uninstallApplicationSearch = func(context.Context) ([]string, error) { return nil, nil }
	t.Cleanup(func() { uninstallApplicationSearch = previous })
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, "Applications")
	app := fixtureApp(t, root, "Editor", "com.example.editor")
	return home, root, app
}

func fixtureApp(t *testing.T, root, name, id string) scan.Entry {
	t.Helper()
	path := filepath.Join(root, name+".app")
	writeFixture(t, filepath.Join(path, "Contents/Info.plist"), fmt.Sprintf(`<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>%s</string><key>CFBundleName</key><string>%s</string><key>CFBundleShortVersionString</key><string>1.2.3</string></dict></plist>`, id, name))
	return scan.Entry{Path: path, Root: root, Name: name, BundleID: id, Directory: true, Removable: true}
}

func TestIndexRoundTripIsDisplayOnly(t *testing.T) {
	home, _, app := fixture(t)
	path := filepath.Join(home, "cache/applications.json")
	at := time.Now().UTC().Truncate(time.Second)
	app.Size, app.Version = 1234, "1.2.3"
	if err := SaveIndex(path, []scan.Entry{app}, at); err != nil {
		t.Fatal(err)
	}
	entries, gotAt, err := LoadIndex(path, home)
	if err != nil || len(entries) != 1 || !gotAt.Equal(at) {
		t.Fatalf("round trip: entries=%+v at=%v err=%v", entries, gotAt, err)
	}
	if entries[0].Size != app.Size || entries[0].BundleID != app.BundleID || entries[0].Version != app.Version {
		t.Fatalf("lost metadata: %+v", entries[0])
	}
	called := false
	out := scan.Recycle(context.Background(), entries, func(string) error { called = true; return nil })
	if called || out.Moved != 0 || len(out.Failed) != 1 {
		t.Fatal("a persisted display index authorized removal")
	}
}

func TestIndexRejectsInvalidRecordsAndCorruption(t *testing.T) {
	home, _, app := fixture(t)
	path := filepath.Join(home, "index.json")
	outside := app
	outside.Path = filepath.Join(home, "Documents/Editor.app")
	negative := app
	negative.Path, negative.Size = filepath.Join(home, "Applications/Other.app"), -1
	if err := SaveIndex(path, []scan.Entry{outside, negative, app, app}, time.Now()); err != nil {
		t.Fatal(err)
	}
	entries, _, err := LoadIndex(path, home)
	if err != nil || len(entries) != 1 || entries[0].Path != app.Path {
		t.Fatalf("invalid records accepted: %+v %v", entries, err)
	}
	for _, index := range []Index{{Version: 2, ScannedAt: time.Now()}, {Version: 1}} {
		data, err := json.Marshal(index)
		if err != nil {
			t.Fatal(err)
		}
		writeFixture(t, path, string(data))
		if _, _, err := LoadIndex(path, home); err == nil {
			t.Fatal("invalid index accepted")
		}
	}
	writeFixture(t, path, `{broken`)
	if _, _, err := LoadIndex(path, home); err == nil {
		t.Fatal("corrupt index accepted")
	}
}

func TestPrepareExactRelatedFilesAndPersonalDefaults(t *testing.T) {
	home, root, app := fixture(t)
	for _, relative := range []string{"Caches/com.example.editor/item", "Preferences/com.example.editor.plist", "Application Support/com.example.editor/document", "Caches/com.example.editor.helper/item", "Caches/Editor/item"} {
		writeFixture(t, filepath.Join(home, "Library", relative), "fixture")
	}
	plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Groups) != 1 || len(plan.Groups[0].Targets) != 4 {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	for _, target := range plan.Groups[0].Targets {
		if !target.Selected {
			t.Fatalf("attributed leftover was not selected: %+v", target)
		}
	}
	if err := scan.Revalidate(context.Background(), plan.Groups[0].Application); err != nil {
		t.Fatalf("application was not recaptured: %v", err)
	}
}

func TestPrepareSharedIdentifierPreservesData(t *testing.T) {
	home, root, app := fixture(t)
	fixtureApp(t, root, "Editor Copy", app.BundleID)
	writeFixture(t, filepath.Join(home, "Library/Caches", app.BundleID, "data"), "shared")
	plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Groups[0].Targets) != 1 || len(plan.Groups[0].Warnings) == 0 {
		t.Fatalf("shared application data was selected: %+v", plan)
	}
}

func TestPrepareRejectsChangedIdentityAndProtectedApps(t *testing.T) {
	for _, id := range []string{"com.example.changed", "com.apple.example", "app.amlun.sweep"} {
		t.Run(id, func(t *testing.T) {
			home, root, app := fixture(t)
			if id == "com.example.changed" {
				app.BundleID = id
			} else {
				app = fixtureApp(t, root, "Protected", id)
			}
			if _, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root}); err == nil {
				t.Fatal("changed or protected application accepted")
			}
		})
	}
}

func TestPrepareDoesNotFollowRelatedSymlink(t *testing.T) {
	home, root, app := fixture(t)
	outside := filepath.Join(home, "Documents/personal")
	writeFixture(t, outside, "keep")
	base := filepath.Join(home, "Library/Caches")
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(base, app.BundleID)); err != nil {
		t.Fatal(err)
	}
	plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Groups[0].Targets) != 1 || len(plan.Groups[0].Warnings) == 0 {
		t.Fatalf("linked data accepted: %+v", plan)
	}
}

func TestExecuteBlocksDataWhenApplicationCannotBeRemoved(t *testing.T) {
	for _, reason := range []string{"running", "unknown-running-state", "stale", "trash-failed", "canceled"} {
		t.Run(reason, func(t *testing.T) {
			home, root, app := fixture(t)
			writeFixture(t, filepath.Join(home, "Library/Caches", app.BundleID, "data"), "keep")
			plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if reason == "canceled" {
				cancel()
			}
			if reason == "stale" {
				writeFixture(t, filepath.Join(app.Path, "Contents/new-file"), "changed")
			}
			var attempted []string
			out := Execute(ctx, plan, func(path string) error {
				attempted = append(attempted, path)
				return errors.New("trash unavailable")
			}, func(string) (bool, error) {
				if reason == "unknown-running-state" {
					return false, errors.New("ps unavailable")
				}
				return reason == "running", nil
			})
			if out.Moved != 0 || len(out.RemovedApps) != 0 || len(out.Failed) == 0 {
				t.Fatalf("reported success: %+v", out)
			}
			for _, path := range attempted {
				if path != app.Path {
					t.Fatalf("data removal attempted: %s", path)
				}
			}
		})
	}
}

func TestExecuteHonorsSelectionAndRevalidatesRelatedFiles(t *testing.T) {
	home, root, app := fixture(t)
	cache := filepath.Join(home, "Library/Caches", app.BundleID, "data")
	writeFixture(t, cache, "original")
	writeFixture(t, filepath.Join(home, "Library/Preferences", app.BundleID+".plist"), "preferences")
	writeFixture(t, filepath.Join(home, "Library/Application Support", app.BundleID, "document"), "personal")
	plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, cache, "changed after preview")
	for i := range plan.Groups[0].Targets {
		path := plan.Groups[0].Targets[i].Entry.Path
		plan.Groups[0].Targets[i].Selected = i == 0 || strings.Contains(path, string(filepath.Separator)+"Caches"+string(filepath.Separator)) || filepath.Ext(path) == ".plist"
	}
	var moved []string
	out := Execute(context.Background(), plan, func(path string) error { moved = append(moved, path); return nil }, func(string) (bool, error) { return false, nil })
	if len(moved) != 2 || moved[0] != app.Path || filepath.Ext(moved[1]) != ".plist" || len(out.RemovedApps) != 1 || len(out.Failed) != 1 {
		t.Fatalf("incorrect partial uninstall: moved=%v outcome=%+v", moved, out)
	}
}

func TestExecutePreservesProtectedDataEvenWhenSelected(t *testing.T) {
	home, root, app := fixture(t)
	writeFixture(t, filepath.Join(home, "Library/Caches", app.BundleID, "data"), "keep")
	plan, err := prepare(context.Background(), home, []scan.Entry{app}, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	plan.Groups[0].Targets[1].Selected = true
	plan.Groups[0].Targets[1].Protected = true
	out := Execute(context.Background(), plan, func(path string) error {
		if path != app.Path {
			t.Fatal("protected data removed")
		}
		return nil
	}, func(string) (bool, error) { return false, nil })
	if out.Moved != 1 || len(out.RemovedApps) != 1 {
		t.Fatal(out)
	}
}

func TestRunningContextHonorsCancellationAndBundleBoundaries(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := RunningContext(ctx, "/Applications/Editor.app"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	sample := "  /Applications/Editor Helper.app/Contents/MacOS/Helper\n/Applications/Editor.app/Contents/MacOS/Editor\n"
	if !hasRunningBundle(sample, "/Applications/Editor.app/") {
		t.Fatal("failed to match running bundle")
	}
	if hasRunningBundle("/Applications/Editor Helper.app/Contents/MacOS/Helper\n", "/Applications/Editor.app") {
		t.Fatal("prefix collision matched unrelated bundle")
	}
}

func TestBinaryPlistMemoryDecodeAndConcurrentEnrich(t *testing.T) {
	if _, err := os.Stat("/usr/bin/plutil"); err != nil {
		t.Skip("plutil unavailable")
	}
	home, root, _ := fixture(t)
	var entries []scan.Entry
	for i := 0; i < 6; i++ {
		name := fmt.Sprintf("Tool%d", i)
		id := fmt.Sprintf("com.example.tool%d", i)
		app := fixtureApp(t, root, name, id)
		app.Name = name + ".app"
		app.BundleID = ""
		plistPath := filepath.Join(app.Path, "Contents/Info.plist")
		if err := exec.Command("/usr/bin/plutil", "-convert", "binary1", plistPath).Run(); err != nil {
			t.Fatalf("plutil binary1: %v", err)
		}
		entries = append(entries, app)
	}
	raw, err := os.ReadFile(filepath.Join(entries[0].Path, "Contents/Info.plist"))
	if err != nil {
		t.Fatal(err)
	}
	xmlBytes, err := decodeBinaryPlist(context.Background(), raw)
	if err != nil {
		t.Fatalf("decodeBinaryPlist from memory failed: %v", err)
	}
	if m, err := parseMetadata(xmlBytes); err != nil || m.ID != "com.example.tool0" {
		t.Fatalf("unexpected decoded metadata: %+v err=%v", m, err)
	}
	Enrich(context.Background(), entries)
	for i, e := range entries {
		wantID := fmt.Sprintf("com.example.tool%d", i)
		if e.BundleID != wantID || e.Version != "1.2.3" {
			t.Fatalf("entry %d not enriched: %+v", i, e)
		}
	}
	bad := entries[0]
	bad.BundleID = "../escape"
	indexPath := filepath.Join(home, "bad-id.json")
	if err := SaveIndex(indexPath, []scan.Entry{bad}, time.Now()); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := LoadIndex(indexPath, home)
	if err != nil || len(loaded) != 0 {
		t.Fatalf("invalid bundle ID accepted from cache: %+v err=%v", loaded, err)
	}
}

func TestLoadIndexAndMetadataRejectNonRegularFIFO(t *testing.T) {
	home, root, _ := fixture(t)
	fifoIndex := filepath.Join(home, "index.pipe")
	if err := syscall.Mkfifo(fifoIndex, 0600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, _, err := LoadIndex(fifoIndex, home)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("FIFO accepted as application index")
		}
	case <-time.After(200 * time.Millisecond):
		if w, err := os.OpenFile(fifoIndex, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			w.Close()
		}
		t.Fatal("LoadIndex blocked on FIFO")
	}

	bundle := filepath.Join(root, "PipeApp.app")
	if err := os.MkdirAll(filepath.Join(bundle, "Contents"), 0700); err != nil {
		t.Fatal(err)
	}
	plistPipe := filepath.Join(bundle, "Contents/Info.plist")
	if err := syscall.Mkfifo(plistPipe, 0600); err != nil {
		t.Fatal(err)
	}
	metaDone := make(chan error, 1)
	go func() {
		_, err := readMetadata(context.Background(), bundle)
		metaDone <- err
	}()
	select {
	case err := <-metaDone:
		if err == nil {
			t.Fatal("FIFO accepted as Info.plist")
		}
	case <-time.After(200 * time.Millisecond):
		if w, err := os.OpenFile(plistPipe, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			w.Close()
		}
		t.Fatal("readMetadata blocked on FIFO")
	}
}

func TestNamedSupportFoldersAreSelectedWithTheApp(t *testing.T) {
	for _, app := range []struct{ id, folder string }{
		{"com.microsoft.VSCode", "Code"}, {"com.microsoft.VSCodeInsiders", "Code - Insiders"},
		{"com.todesktop.230313mzl4w4u92", "Cursor"},
		{"com.tencent.codebuddycn", "CodeBuddy CN"},
		{"com.google.antigravity", "Antigravity"}, {"com.google.antigravity-ide", "Antigravity IDE"},
		{"com.trae.app", "Trae"}, {"cn.trae.app", "Trae CN"},
		{"com.vscodium", "VSCodium"},
		{"com.exafunction.windsurf", "Windsurf"}, {"dev.kiro.desktop", "Kiro"},
		{"com.github.GitHubClient", "GitHub Desktop"},
		{"com.anthropic.claudefordesktop", "Claude"},
		{"com.postmanlabs.mac", "Postman"},
		{"notion.id", "Notion"}, {"com.figma.Desktop", "Figma"},
		{"com.electron.lark", "LarkShell"}, {"com.larksuite.larkApp", "LarkInternational"},
	} {
		t.Run(app.folder, func(t *testing.T) {
			home, root, _ := fixture(t)
			entry := fixtureApp(t, root, app.folder, app.id)
			path := filepath.Join(home, "Library/Application Support", app.folder)
			writeFixture(t, filepath.Join(path, "settings.json"), "personal")
			for _, sibling := range []string{"Claude-3p", "CodeBuddyExtension", "Code", "Code - Insiders", "VSCodium", "Antigravity", "Antigravity IDE", "Trae", "Trae CN", "Windsurf", "Windsurf Next", "Kiro", "GitHub Desktop"} {
				if sibling == app.folder {
					continue
				}
				writeFixture(t, filepath.Join(filepath.Dir(path), sibling, "settings.json"), "keep")
			}
			plan, err := prepare(context.Background(), home, []scan.Entry{entry}, []string{root})
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.Groups[0].Targets) != 2 {
				t.Fatalf("expected only the app and its support folder: %+v", plan)
			}
			for _, target := range plan.Groups[0].Targets {
				if target.Entry.Path == path && target.Personal && target.Selected {
					return
				}
			}
			t.Fatalf("missing selected support folder %s: %+v", path, plan)
		})
	}
	for _, app := range []struct{ id, absent string }{
		{"com.microsoft.VSCode", "Code - Insiders"},
		{"com.microsoft.VSCodeInsiders", "Code"},
		{"com.google.antigravity", "Antigravity IDE"},
		{"com.google.antigravity-ide", "Antigravity"},
		{"com.trae.app", "Trae CN"},
		{"cn.trae.app", "Trae"},
		{"com.microsoft.VSCode", "VSCodium"},
		{"com.vscodium", "Code"},
		{"com.example.editor", "VSCodium"},
		{"com.exafunction.windsurf", "Kiro"},
		{"com.exafunction.windsurf", "GitHub Desktop"},
		{"com.exafunction.windsurf", "Windsurf Next"},
		{"dev.kiro.desktop", "Windsurf"},
		{"dev.kiro.desktop", "GitHub Desktop"},
		{"com.github.GitHubClient", "Windsurf"},
		{"com.github.GitHubClient", "Kiro"},
		{"com.github.GitHubClient", "com.github.GitHubClient.ShipIt"},
	} {
		t.Run(app.id+" excludes "+app.absent, func(t *testing.T) {
			home, root, _ := fixture(t)
			entry := fixtureApp(t, root, app.absent, app.id)
			absent := filepath.Join(home, "Library/Application Support", app.absent)
			writeFixture(t, filepath.Join(absent, "settings.json"), "keep")
			plan, err := prepare(context.Background(), home, []scan.Entry{entry}, []string{root})
			if err != nil {
				t.Fatal(err)
			}
			for _, target := range plan.Groups[0].Targets {
				if target.Entry.Path == absent || strings.HasPrefix(target.Entry.Path, absent+string(filepath.Separator)) {
					t.Fatalf("%s included lookalike support %s: %+v", app.id, absent, plan)
				}
			}
		})
	}
}
