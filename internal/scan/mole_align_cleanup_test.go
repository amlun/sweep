package scan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecentCachesAndLogsAreListedForConfirmation(t *testing.T) {
	home := testDir(t)
	cache := filepath.Join(home, "Library/Caches/com.example.editor")
	logDir := filepath.Join(home, "Library/Logs/App")
	writeFile(t, filepath.Join(cache, "data"), "recent cache")
	writeFile(t, filepath.Join(logDir, "current.log"), "recent log")
	closed := func(context.Context, string) (bool, bool, error) { return false, true, nil }
	idle := func(context.Context, []string) (bool, bool, error) { return false, true, nil }
	r := Run(context.Background(), Options{Mode: Smart, Home: home, OpenFile: closed, Process: idle, RunningBundles: closedBrowserBundles}, nil)
	found := map[string]Entry{}
	for _, e := range r.Entries {
		found[e.Path] = e
	}
	for _, path := range []string{cache, logDir} {
		e, ok := found[path]
		if !ok {
			t.Fatalf("recent regenerable item was omitted: %s in %+v", path, r.Entries)
		}
		if e.Removable || !e.PolicyKept() || !strings.Contains(e.PolicyHold, retentionHoldText) {
			t.Fatalf("recent item was not a confirmable hold: %+v", e)
		}
	}
}

func TestDeepRecentAppCacheIsListedForConfirmation(t *testing.T) {
	home := testDir(t)
	cache := filepath.Join(home, "Library/Application Support/discord/Cache")
	writeFile(t, filepath.Join(cache, "Cache_Data/index"), "recent")
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}, nil)
	var got *Entry
	for i := range r.Entries {
		if r.Entries[i].Path == cache || within(cache, r.Entries[i].Path) {
			got = &r.Entries[i]
			break
		}
	}
	if got == nil {
		t.Fatalf("recent Discord cache was omitted: %+v", r.Entries)
	}
	if got.Removable || !got.PolicyKept() {
		t.Fatalf("recent Discord cache was not confirmable: %+v", *got)
	}
}

func TestRunningProfileCacheStaysSelectableAfterConfirmation(t *testing.T) {
	home := testDir(t)
	cache := filepath.Join(home, "Library/Application Support/LarkShell/aha/users/a/profile_explorer/Service Worker/CacheStorage")
	writeFile(t, filepath.Join(cache, "index"), "cache")
	ageTree(t, cache)
	running := func(context.Context, []string) (bool, bool, error) { return true, true, nil }
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: running, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}, nil)
	var got *Entry
	for i := range r.Entries {
		if r.Entries[i].Path == cache {
			got = &r.Entries[i]
		}
	}
	if got == nil || got.Removable || !got.PolicyKept() || !strings.Contains(got.PolicyHold, "运行中") {
		t.Fatalf("running Feishu profile cache was not confirmable: %+v", r.Entries)
	}
}

func TestMoleAlignedBrowserWeChatFeishuAndSandboxCaches(t *testing.T) {
	home := testDir(t)
	want := map[string]string{}
	add := func(rel, ruleID string) {
		path := filepath.Join(home, rel)
		want[path] = ruleID
		writeFile(t, filepath.Join(path, "data_0"), "cache")
		writeFile(t, filepath.Join(path, "entry"), "cache")
	}
	add("Library/Caches/com.apple.WebKit.Networking", "browser.webkit-networking-cache")
	add("Library/Caches/com.apple.Safari/WebKit/NetworkCache", "browser.safari-cache")
	add("Library/Application Support/Google/Chrome/Crashpad/completed", "browser.chrome-crashpad")
	add("Library/Application Support/Google/Chrome/OptGuideOnDeviceModel", "browser.chrome-ondevice-model")
	add("Library/Application Support/Google/Chrome/OptGuideOnDeviceClassifierModel", "browser.chrome-ondevice-classifier")
	add("Library/Application Support/Google/Chrome/optimization_guide_model_store", "browser.chrome-optimization-guide")
	add("Library/Application Support/Google/Chrome/Default/Application Cache", "browser.chrome-support")
	add("Library/Containers/com.tencent.xinWeChat/Data/Documents/app_data/log", "app.wechat.logs")
	add("Library/Containers/com.tencent.xinWeChat/Data/.wxapplet/WMPF", "app.wechat.wmpf")
	add("Library/Containers/com.tencent.xinWeChat/Data/Documents/app_data/radium/web/profiles/tab/Cache", "app.wechat.web-cache")
	add("Library/Containers/com.bytedance.macos.feishu/Data/Library/Caches/aha", "app.feishu.sandbox-cache")
	add("Library/Containers/com.example.notes/Data/Library/Caches/images", "macos.sandbox-caches")
	add("Library/Group Containers/group.com.example.notes/Library/Caches/thumbs", "macos.group-container-caches")
	add("Library/Logs/DiagnosticReports", "macos.diagnostic-reports")
	add("Library/Containers/com.apple.geod/Data/tmp/geo-cache", "macos.geod-tmp")
	add("Library/Containers/com.apple.AppStore/Data/Library/Caches/images", "macos.appstore-container-cache")

	sw := filepath.Join(home, "Library/Application Support/Google/Chrome/Default/Service Worker/CacheStorage/abcd1234/cache-uuid")
	writeFile(t, filepath.Join(sw, "index"), "cache")
	writeFile(t, filepath.Join(home, "Library/Application Support/Google/Chrome/Default/Service Worker/CacheStorage/abcd1234/index.txt"), "https://example.com/\n")
	want[sw] = "browser.chrome-support"

	keep := []string{
		"Library/Application Support/Google/Chrome/Default/History",
		"Library/Application Support/Google/Chrome/Default/Cookies",
		"Library/Application Support/Google/Chrome/Default/Service Worker/ScriptCache/data",
		"Library/Application Support/Google/Chrome/Default/Service Worker/CacheStorage/ffffeeee/index.txt",
		"Library/Containers/com.apple.Safari/Data/Library/Caches/com.apple.Safari/TabSnapshots/Metadata.db",
		"Library/Containers/com.apple.Safari/Data/Library/Caches/WebKit/CacheStorage/data",
		"Library/Containers/com.tencent.xinWeChat/Data/Documents/xwechat_files/account/db_storage/message.db",
		"Library/Containers/com.tencent.xinWeChat/Data/Documents/app_data/radium/users/account/state",
		"Library/Containers/com.tencent.xinWeChat/Data/Documents/app_data/radium/web/profiles/tab/IndexedDB/data",
		"Library/Saved Application State/com.example.notes.savedState/windows.plist",
		"Library/Containers/com.tencent.xinWeChat/Data/Library/Caches/ImageCache/data",
		"Library/Containers/com.apple.geod/Data/Library/Caches/keep/data",
		"Library/Containers/com.apple.mediaanalysisd/Data/tmp/keep/data",
	}
	if err := os.MkdirAll(filepath.Join(home, "Library/Application Support/Google/Chrome/Default/Service Worker/CacheStorage/ffffeeee/cache-uuid"), 0700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(home, "Library/Application Support/Google/Chrome/Default/Service Worker/CacheStorage/ffffeeee/cache-uuid/index"), "offline")
	writeFile(t, filepath.Join(home, "Library/Application Support/Google/Chrome/Default/Service Worker/CacheStorage/ffffeeee/index.txt"), "https://docs.google.com/\n")
	for _, rel := range keep {
		writeFile(t, filepath.Join(home, rel), "personal")
	}
	ageTree(t, home)
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}, nil)
	found := map[string]bool{}
	for _, e := range r.Entries {
		if !e.Removable && !e.PolicyKept() {
			continue
		}
		for _, rel := range keep {
			personal := filepath.Join(home, rel)
			if e.Path == personal || within(e.Path, personal) || within(personal, e.Path) {
				t.Fatalf("personal data entered cleanup: %+v", e)
			}
		}
		protectedSW := filepath.Join(home, "Library/Application Support/Google/Chrome/Default/Service Worker/CacheStorage/ffffeeee/cache-uuid")
		if e.Path == protectedSW || within(e.Path, protectedSW) || within(protectedSW, e.Path) {
			t.Fatalf("protected service worker cache entered cleanup: %+v", e)
		}
		if ruleID, ok := want[e.Path]; ok {
			if e.RuleID != ruleID {
				t.Fatalf("wrong rule for %s: got %s want %s", e.Path, e.RuleID, ruleID)
			}
			requireTrashOnce(t, e)
			found[e.Path] = true
		}
	}
	for path := range want {
		if !found[path] {
			t.Errorf("Mole-aligned cache missed: %s in %+v", path, r.Entries)
		}
	}
}

func TestConfirmedRecentCacheCanBeRecycledToTrash(t *testing.T) {
	home := testDir(t)
	cache := filepath.Join(home, "Library/Caches/com.example.editor")
	writeFile(t, filepath.Join(cache, "data"), "recent cache")
	closed := func(context.Context, string) (bool, bool, error) { return false, true, nil }
	r := Run(context.Background(), Options{Mode: Smart, Home: home, OpenFile: closed, RunningBundles: closedBrowserBundles, Now: time.Now()}, nil)
	if len(r.Entries) != 1 || !r.Entries[0].PolicyKept() {
		t.Fatalf("recent cache was not held: %+v", r.Entries)
	}
	e := r.Entries[0]
	e.Override = true
	moved := ""
	report := Recycle(context.Background(), []Entry{e}, func(path string) error {
		moved = path
		return os.Rename(path, path+".trashed")
	})
	if report.Moved != 1 || moved != cache {
		t.Fatalf("confirmed recent cache was not moved: %+v moved=%s", report, moved)
	}
}
