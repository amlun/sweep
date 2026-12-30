package scan

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCodexBundleCacheListsRegenerableLeaves(t *testing.T) {
	home, bundle := writeCodexBundleCacheFixture(t)
	writeCodexApp(t, filepath.Join(home, "Applications", "Codex.app"), "1.0.0")
	opts := codexBundleCacheOptions(home)
	for _, mode := range []Mode{Smart, Deep} {
		opts.Mode = mode
		found := map[string]Entry{}
		for _, e := range Run(t.Context(), opts, nil).Entries {
			found[e.Path] = e
			if e.Path == bundle {
				t.Fatalf("%s offered Codex bundle cache root: %+v", mode, e)
			}
			if strings.HasPrefix(e.Path, filepath.Join(bundle, "org.sparkle-project.Sparkle", "Launcher")) {
				t.Fatalf("%s offered Sparkle launcher: %+v", mode, e)
			}
			if e.Path == filepath.Join(bundle, "Cookies") || e.Path == filepath.Join(bundle, "unknown-state") {
				t.Fatalf("%s offered non-cache Codex data: %+v", mode, e)
			}
		}
		fsCache := filepath.Join(bundle, "fsCachedData")
		cacheDB := filepath.Join(bundle, "Cache.db")
		if e, ok := found[fsCache]; !ok || !e.Removable || e.RuleID != "codex.bundle-cache" {
			t.Fatalf("%s fsCachedData: %+v", mode, found[fsCache])
		}
		if e, ok := found[cacheDB]; !ok || !e.Removable || e.RuleID != "codex.bundle-cache" {
			t.Fatalf("%s Cache.db: %+v", mode, found[cacheDB])
		}
		for _, companion := range []string{"Cache.db-wal", "Cache.db-shm"} {
			if _, ok := found[filepath.Join(bundle, companion)]; ok {
				t.Fatalf("%s listed %s separately from Cache.db", mode, companion)
			}
		}
	}
}

func TestCodexBundleCacheChecksOpenFiles(t *testing.T) {
	home, bundle := writeCodexBundleCacheFixture(t)
	opts := codexBundleCacheOptions(home)
	opts.OpenFile = func(_ context.Context, path string) (bool, bool, error) {
		return path == filepath.Join(bundle, "Cache.db-wal") || path == filepath.Join(bundle, "fsCachedData"), true, nil
	}
	found := map[string]Entry{}
	for _, e := range Run(t.Context(), opts, nil).Entries {
		found[e.Path] = e
	}
	if e := found[filepath.Join(bundle, "Cache.db")]; e.Removable || e.PolicyKept() || !strings.Contains(e.Note, fileInUseText) {
		t.Fatalf("open Cache.db companion stayed selectable: %+v", e)
	}
	if e := found[filepath.Join(bundle, "fsCachedData")]; e.Removable || e.PolicyKept() || !strings.Contains(e.Note, fileInUseText) {
		t.Fatalf("open fsCachedData stayed selectable: %+v", e)
	}
}

func TestCodexBundleCacheKeepsPendingSparkleUpdate(t *testing.T) {
	home, bundle := writeCodexBundleCacheFixture(t)
	writeCodexApp(t, filepath.Join(home, "Applications", "Codex.app"), "1.0.0")
	pending := writeCodexSparkleApp(t, filepath.Join(bundle, "org.sparkle-project.Sparkle", "Installation", "pending"), "2.0.0")
	ageTree(t, bundle)
	found := scanCodexBundleEntries(t, home)
	e, ok := found[pending]
	if !ok || e.Removable || e.PolicyKept() {
		t.Fatalf("pending Sparkle update was offered: %+v", e)
	}
	requireKept(t, e)
}

func TestCodexBundleCacheOffersInstalledSparkleLeftover(t *testing.T) {
	home, bundle := writeCodexBundleCacheFixture(t)
	writeCodexApp(t, filepath.Join(home, "Applications", "Codex.app"), "2.0.0")
	leftover := writeCodexSparkleApp(t, filepath.Join(bundle, "org.sparkle-project.Sparkle", "Installation", "leftover"), "2.0.0")
	ageTree(t, bundle)
	found := scanCodexBundleEntries(t, home)
	e, ok := found[leftover]
	if !ok || !e.Removable {
		t.Fatalf("installed Sparkle leftover was not offered: %+v", e)
	}
	requireTrashOnce(t, e)
}

func TestCodexBundleCacheKeepsUnknownSparkleStaging(t *testing.T) {
	home, bundle := writeCodexBundleCacheFixture(t)
	unknown := filepath.Join(bundle, "org.sparkle-project.Sparkle", "Installation", "unknown")
	writeFile(t, filepath.Join(unknown, "update.delta"), "delta")
	ageTree(t, bundle)
	found := scanCodexBundleEntries(t, home)
	e, ok := found[unknown]
	if !ok || e.Removable || e.PolicyKept() {
		t.Fatalf("unknown Sparkle staging was offered: %+v", e)
	}
	requireKept(t, e)
}

func TestCodexBundleCacheKeepsInProgressSparkleDownload(t *testing.T) {
	home, bundle := writeCodexBundleCacheFixture(t)
	writeCodexApp(t, filepath.Join(home, "Applications", "Codex.app"), "1.0.0")
	download := filepath.Join(bundle, "org.sparkle-project.Sparkle", "PersistentDownloads", "partial")
	writeFile(t, filepath.Join(download, "Codex.zip.download"), "partial")
	ageTree(t, bundle)
	found := scanCodexBundleEntries(t, home)
	e, ok := found[download]
	if !ok || e.Removable || e.PolicyKept() {
		t.Fatalf("in-progress Sparkle download was offered: %+v", e)
	}
	requireKept(t, e)
}

func TestCodexBundleCacheOffersLeftoverDownloadWhenIdle(t *testing.T) {
	home, bundle := writeCodexBundleCacheFixture(t)
	writeCodexApp(t, filepath.Join(home, "Applications", "Codex.app"), "2.0.0")
	download := filepath.Join(bundle, "org.sparkle-project.Sparkle", "PersistentDownloads", "done")
	writeCodexSparkleZip(t, filepath.Join(download, "Codex.zip"), "2.0.0")
	ageTree(t, bundle)
	found := scanCodexBundleEntries(t, home)
	e, ok := found[download]
	if !ok || !e.Removable {
		t.Fatalf("installed Sparkle download leftover was not offered: %+v", e)
	}
}

func TestCodexBundleCacheKeepsLeftoverWhileUpdaterRuns(t *testing.T) {
	home, bundle := writeCodexBundleCacheFixture(t)
	writeCodexApp(t, filepath.Join(home, "Applications", "Codex.app"), "2.0.0")
	leftover := writeCodexSparkleApp(t, filepath.Join(bundle, "org.sparkle-project.Sparkle", "Installation", "leftover"), "1.5.0")
	ageTree(t, bundle)
	for _, scenario := range []string{"codex", "autoupdate", "open"} {
		t.Run(scenario, func(t *testing.T) {
			opts := codexBundleCacheOptions(home)
			switch scenario {
			case "codex":
				opts.Process = func(_ context.Context, names []string) (bool, bool, error) {
					return slices.Contains(names, "Codex") || slices.Contains(names, "codex") || slices.Contains(names, "ChatGPT"), true, nil
				}
			case "autoupdate":
				opts.Process = func(_ context.Context, names []string) (bool, bool, error) {
					return slices.Contains(names, "Autoupdate"), true, nil
				}
			case "open":
				opts.OpenFile = func(_ context.Context, path string) (bool, bool, error) {
					return path == leftover || strings.HasPrefix(path, leftover+string(filepath.Separator)), true, nil
				}
			}
			found := map[string]Entry{}
			for _, e := range Run(t.Context(), opts, nil).Entries {
				found[e.Path] = e
			}
			e, ok := found[leftover]
			if !ok || e.Removable {
				t.Fatalf("%s leftover stayed selectable: %+v", scenario, e)
			}
			requireKept(t, e)
		})
	}
}

func TestCodexBundleCacheRecyclesCacheDBCompanions(t *testing.T) {
	home, bundle := writeCodexBundleCacheFixture(t)
	opts := codexBundleCacheOptions(home)
	var db Entry
	for _, e := range Run(t.Context(), opts, nil).Entries {
		if e.Path == filepath.Join(bundle, "Cache.db") {
			db = e
		}
	}
	if db.Path == "" || !db.Removable {
		t.Fatalf("Cache.db was not removable: %+v", db)
	}
	var trashed []string
	report := Recycle(t.Context(), []Entry{db}, func(path string) error {
		trashed = append(trashed, path)
		return os.Remove(path)
	})
	if report.Moved != 1 {
		t.Fatalf("Cache.db recycle: %+v trashed=%v", report, trashed)
	}
	for _, name := range []string{"Cache.db", "Cache.db-wal", "Cache.db-shm"} {
		if _, err := os.Lstat(filepath.Join(bundle, name)); !os.IsNotExist(err) {
			t.Fatalf("%s remained after Cache.db recycle: %v", name, err)
		}
		if !slices.Contains(trashed, filepath.Join(bundle, name)) {
			t.Fatalf("recycle did not trash %s: %v", name, trashed)
		}
	}
}

func TestCodexBundleCacheRechecksPendingUpdateBeforeTrash(t *testing.T) {
	home, bundle := writeCodexBundleCacheFixture(t)
	writeCodexApp(t, filepath.Join(home, "Applications", "Codex.app"), "2.0.0")
	leftover := writeCodexSparkleApp(t, filepath.Join(bundle, "org.sparkle-project.Sparkle", "Installation", "staged"), "2.0.0")
	ageTree(t, bundle)
	found := scanCodexBundleEntries(t, home)
	e, ok := found[leftover]
	if !ok || !e.Removable {
		t.Fatalf("leftover was not removable at scan: %+v", e)
	}
	writeCodexApp(t, filepath.Join(home, "Applications", "Codex.app"), "1.0.0")
	requireKept(t, e)
}

func writeCodexBundleCacheFixture(t *testing.T) (string, string) {
	t.Helper()
	home := testDir(t)
	bundle := filepath.Join(home, "Library/Caches/com.openai.codex")
	writeFile(t, filepath.Join(bundle, "fsCachedData", "entry"), "fs-cache")
	writeFile(t, filepath.Join(bundle, "Cache.db"), "cache-db")
	writeFile(t, filepath.Join(bundle, "Cache.db-wal"), "wal")
	writeFile(t, filepath.Join(bundle, "Cache.db-shm"), "shm")
	writeFile(t, filepath.Join(bundle, "Cookies"), "cookie")
	writeFile(t, filepath.Join(bundle, "unknown-state"), "keep")
	writeFile(t, filepath.Join(bundle, "org.sparkle-project.Sparkle", "Launcher", "Sparkle"), "launcher")
	ageTree(t, bundle)
	return home, bundle
}

func writeCodexApp(t *testing.T, app, version string) {
	t.Helper()
	writeFile(t, filepath.Join(app, "Contents", "Info.plist"), `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>com.openai.codex</string>
<key>CFBundleShortVersionString</key><string>`+version+`</string>
<key>CFBundleVersion</key><string>`+version+`</string>
</dict></plist>
`)
}

func writeCodexSparkleApp(t *testing.T, dir, version string) string {
	t.Helper()
	writeCodexApp(t, filepath.Join(dir, "Codex.app"), version)
	return dir
}

func writeCodexSparkleZip(t *testing.T, path, version string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("Codex.app/Contents/Info.plist")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>com.openai.codex</string>
<key>CFBundleShortVersionString</key><string>` + version + `</string>
<key>CFBundleVersion</key><string>` + version + `</string>
</dict></plist>
`)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func codexBundleCacheOptions(home string) Options {
	return Options{Home: home, Mode: Smart, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}
}

func scanCodexBundleEntries(t *testing.T, home string) map[string]Entry {
	t.Helper()
	found := map[string]Entry{}
	for _, e := range Run(t.Context(), codexBundleCacheOptions(home), nil).Entries {
		found[e.Path] = e
	}
	return found
}
