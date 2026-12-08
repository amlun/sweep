package scan

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func writeInstallerZIP(t *testing.T, file string, contents map[string]string) {
	t.Helper()
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	for name, content := range contents {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	writeFile(t, file, data.String())
}

func installerOptions(home string) Options {
	return Options{Mode: Deep, Home: home, Process: idleOwners, OpenFile: func(context.Context, string) (bool, bool, error) { return false, true, nil }}
}

func installerEntries(r Result) map[string]Entry {
	out := map[string]Entry{}
	for _, e := range r.Entries {
		if e.Category == "安装包" {
			out[e.Path] = e
		}
	}
	return out
}

func TestInstallersFindNestedDownloadsAndDesktopButKeepOtherData(t *testing.T) {
	home := testDir(t)
	for _, name := range []string{
		"Downloads/Tools/old.DMG", "Desktop/Packages/old.pkg",
		"Downloads/repo/.git/HEAD", "Downloads/repo/release.dmg",
		"Downloads/Demo.APP/Contents/fixture.dmg", "Downloads/folder.pkg/fixture.iso",
		"Downloads/.private/secret.dmg", "Downloads/protected/keep.dmg",
		"Downloads/recent.dmg", "Downloads/plain.txt",
	} {
		writeFile(t, filepath.Join(home, name), "fixture")
	}
	writeInstallerZIP(t, filepath.Join(home, "Downloads/nested/App.ZIP"), map[string]string{
		"App.app/Contents/Info.plist": "plist", "App.app/Contents/MacOS/App": "binary",
	})
	writeInstallerZIP(t, filepath.Join(home, "Desktop/installer.zip"), map[string]string{"Setup.pkg": "package"})
	writeInstallerZIP(t, filepath.Join(home, "Downloads/documents.zip"), map[string]string{"notes.txt": "personal document"})
	writeInstallerZIP(t, filepath.Join(home, "Downloads/mixed.zip"), map[string]string{"Setup.pkg": "package", "notes.txt": "personal document"})
	writeInstallerZIP(t, filepath.Join(home, "Downloads/incomplete-app.zip"), map[string]string{"App.app/Contents/Info.plist": "plist"})
	ageTree(t, home)
	now := time.Now()
	if err := os.Chtimes(filepath.Join(home, "Downloads/recent.dmg"), now, now); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "Downloads/Tools"), filepath.Join(home, "Desktop/linked")); err != nil {
		t.Fatal(err)
	}
	o := installerOptions(home)
	o.ProtectedPaths = []string{filepath.Join(home, "Downloads/protected")}
	r := Run(context.Background(), o, nil)
	got := installerEntries(r)
	if r.Skipped != 0 || len(got) != 4 {
		t.Fatalf("unexpected installer discovery: %+v", r)
	}
	for _, name := range []string{"Downloads/Tools/old.DMG", "Desktop/Packages/old.pkg", "Downloads/nested/App.ZIP", "Desktop/installer.zip"} {
		e, ok := got[filepath.Join(home, name)]
		if !ok || !e.Removable || e.Directory || Revalidate(context.Background(), e) != nil {
			t.Fatalf("missing or invalid installer %s: %+v", name, e)
		}
	}
}

func TestInstallerZIPRejectsCorruptionUnsafeNamesAndOversizedMetadata(t *testing.T) {
	for _, test := range []string{"crc", "truncated", "traversal", "oversized-index", "oversized-payload", "duplicate-name", "empty"} {
		t.Run(test, func(t *testing.T) {
			home := testDir(t)
			file := filepath.Join(home, "Downloads/setup.zip")
			contents := map[string]string{"Setup.pkg": "unique-payload"}
			if test == "traversal" {
				contents["../notes.txt"] = "private"
			}
			if test == "duplicate-name" {
				contents["setup.PKG"] = "another"
			}
			if test == "empty" {
				contents = nil
			}
			writeInstallerZIP(t, file, contents)
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			switch test {
			case "crc":
				index := bytes.Index(data, []byte("unique-payload"))
				if index < 0 {
					t.Fatal("missing payload fixture")
				}
				data[index] ^= 1
			case "truncated":
				data = data[:len(data)-10]
			case "oversized-index":
				binary.LittleEndian.PutUint16(data[len(data)-22+10:], maxZIPEntries+1)
			case "oversized-payload":
				index := bytes.Index(data, []byte{'P', 'K', 1, 2})
				binary.LittleEndian.PutUint32(data[index+24:], 0xffffffff)
			}
			if err := os.WriteFile(file, data, 0600); err != nil {
				t.Fatal(err)
			}
			ageTree(t, home)
			if r := Run(context.Background(), installerOptions(home), nil); len(installerEntries(r)) != 0 {
				t.Fatalf("unsafe archive offered: %+v", r)
			}
		})
	}
}

func TestInstallerRecycleRechecksArchiveParentsAndOccupancy(t *testing.T) {
	for _, change := range []string{"zip-content", "git-marker", "symlink-parent", "open", "unknown-open", "protected"} {
		t.Run(change, func(t *testing.T) {
			home := testDir(t)
			dir := filepath.Join(home, "Downloads/nested")
			file := filepath.Join(dir, "setup.zip")
			writeInstallerZIP(t, file, map[string]string{"Setup.pkg": "payload"})
			ageTree(t, home)
			opts := installerOptions(home)
			open, known := false, true
			opts.OpenFile = func(context.Context, string) (bool, bool, error) { return open, known, nil }
			r := Run(context.Background(), opts, nil)
			if len(r.Entries) != 1 {
				t.Fatalf("missing fixture: %+v", r)
			}
			e := r.Entries[0]
			switch change {
			case "zip-content":
				// Same inode, size and mtime: metadata alone cannot catch this.
				data, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				index := bytes.Index(data, []byte("payload"))
				data[index] ^= 1
				if err := os.WriteFile(file, data, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(file, e.Modified, e.Modified); err != nil {
					t.Fatal(err)
				}
			case "git-marker":
				writeFile(t, filepath.Join(dir, ".git"), "gitdir: elsewhere")
			case "symlink-parent":
				moved := filepath.Join(home, "saved")
				if err := os.Rename(dir, moved); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(moved, dir); err != nil {
					t.Fatal(err)
				}
			case "open":
				open = true
			case "unknown-open":
				known = false
			case "protected":
				e = BindUserProtection(e, []string{dir})
			}
			report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("changed installer recycled"); return nil })
			if report.Moved != 0 || len(report.Failed) != 1 {
				t.Fatalf("unsafe recycle: %+v", report)
			}
		})
	}
}

func TestHomebrewCacheRetainsInstallerAndOtherArchiveCoverage(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Library/Caches/Homebrew/downloads")
	writeFile(t, filepath.Join(root, "abc123--setup.dmg"), "image")
	writeFile(t, filepath.Join(root, "abc123--bottle.tar.gz"), "bottle")
	ageTree(t, home)
	running, known := false, true
	opts := installerOptions(home)
	opts.Process = func(_ context.Context, names []string) (bool, bool, error) {
		if slices.Contains(names, "brew") {
			return running, known, nil
		}
		return false, true, nil
	}
	r := Run(context.Background(), opts, nil)
	if len(r.Entries) != 1 || r.Entries[0].RuleID != "developer.homebrew-cache" || r.Entries[0].Path != root || r.Entries[0].Size != 11 {
		t.Fatalf("Homebrew lost installer or bottle coverage: %+v", r)
	}
	for _, state := range []string{"running", "unknown"} {
		running, known = state == "running", state != "unknown"
		if report := Recycle(context.Background(), r.Entries, func(string) error { t.Fatal("active or unknown Homebrew cache recycled"); return nil }); report.Moved != 0 || len(report.Failed) != 1 {
			t.Fatalf("brew state %s did not hold cache: %+v", state, report)
		}
		for _, e := range Run(context.Background(), opts, nil).Entries {
			if e.Removable {
				t.Fatalf("brew state %s allowed cache selection: %+v", state, e)
			}
		}
	}
}

func TestInstallersBoundDepthResultsAndHonorCancel(t *testing.T) {
	home := testDir(t)
	deep := "Downloads/" + strings.Repeat("nested/", maxInstallerDepth+1) + "setup.dmg"
	writeFile(t, filepath.Join(home, deep), "image")
	writeFile(t, filepath.Join(home, "Downloads/first.dmg"), "image")
	writeFile(t, filepath.Join(home, "Downloads/second.dmg"), "image")
	ageTree(t, home)
	o := installerOptions(home)
	r := Run(context.Background(), o, nil)
	if !r.Truncated || len(installerEntries(r)) != 2 {
		t.Fatalf("depth budget ignored: %+v", r)
	}
	o.Limit = 1
	if r := Run(context.Background(), o, nil); !r.Truncated || len(r.Entries) != 1 {
		t.Fatalf("result budget ignored: %+v", r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := Run(ctx, o, nil); !r.Canceled || len(r.Entries) != 0 {
		t.Fatalf("cancellation ignored: %+v", r)
	}
	ctx, cancel = context.WithCancel(context.Background())
	o.OpenFile = func(context.Context, string) (bool, bool, error) { cancel(); return false, true, nil }
	if r := Run(ctx, o, nil); !r.Canceled || len(r.Entries) != 0 {
		t.Fatalf("mid-scan cancellation ignored: %+v", r)
	}
}

func TestInstallerZIPHonorsCanceledContext(t *testing.T) {
	file := filepath.Join(testDir(t), "setup.zip")
	writeInstallerZIP(t, file, map[string]string{"Setup.pkg": "payload"})
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := validateInstallerZIP(ctx, file, info); !errors.Is(err, context.Canceled) {
		t.Fatalf("archive validation ignored cancellation: %v", err)
	}
}
