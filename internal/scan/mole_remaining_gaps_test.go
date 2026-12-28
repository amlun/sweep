package scan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRemainingMoleGapsOfferRegenerableCaches(t *testing.T) {
	home := testDir(t)
	want := map[string]string{}
	addDir := func(rel, ruleID string) {
		path := filepath.Join(home, rel)
		want[path] = ruleID
		writeFile(t, filepath.Join(path, "data"), "cache")
	}
	addSW := func(rel, ruleID string) {
		origin := filepath.Join(home, rel, "abcd1234")
		cache := filepath.Join(origin, "cache-uuid")
		want[cache] = ruleID
		writeFile(t, filepath.Join(cache, "index"), "cache")
		writeFile(t, filepath.Join(origin, "index.txt"), "https://example.com/\n")
	}

	addSW("Library/Application Support/obsidian/Service Worker/CacheStorage", "app.obsidian.cache-storage")
	addDir("Library/Containers/com.tencent.WeWorkMac/Data/Library/Caches/images", "app.wecom.sandbox-cache")
	addDir("Library/Containers/com.utmapp.UTM/Data/tmp/scratch", "app.utm.container-tmp")
	addDir("Library/Containers/com.wuziqi.SenPlayer/Data/tmp/videoCache/clip", "app.senplayer.video-cache")
	addDir("Library/Containers/com.microsoft.Word/Data/tmp/save", "app.word.container-tmp")
	addDir("Library/Containers/com.microsoft.Excel/Data/tmp/save", "app.excel.container-tmp")
	addDir("Library/Containers/com.microsoft.Powerpoint/Data/tmp/save", "app.powerpoint.container-tmp")
	addDir("Library/Application Support/com.operasoftware.Opera/Default/Code Cache", "browser.opera-support")
	addDir("Library/Caches/com.operasoftware.Opera/Default/Cache", "browser.opera-cache")
	addDir("Library/Application Support/Chromium/Default/Cache", "browser.chromium-support")
	addDir("Library/Caches/Chromium/Default/Cache", "browser.chromium-cache")
	addDir("Library/Application Support/Dia/User Data/Default/GPUCache", "browser.dia-support")
	addDir("Library/Caches/Dia/User Data/Default/Cache", "browser.dia-cache")
	addDir("Library/Application Support/net.imput.helium/Default/Application Cache", "browser.helium-support")
	addDir("Library/Caches/net.imput.helium/Default/Cache", "browser.helium-cache")
	addDir("Library/Application Support/QQBrowser3/Default/Code Cache", "browser.qqbrowser-support")
	addDir("Library/Caches/com.tencent.QQBrowser3/Default/Cache", "browser.qqbrowser-cache")
	addSW("Library/Application Support/Chromium/Default/Service Worker/CacheStorage", "browser.chromium-support")
	addSW("Library/Application Support/net.imput.helium/Default/Service Worker/CacheStorage", "browser.helium-support")

	oldCrash := filepath.Join(home, "Library/Application Support/CrashReporter/old.crash")
	writeFile(t, oldCrash, "old crash")
	want[oldCrash] = "macos.crash-reporter"

	keep := []string{
		"Library/Application Support/obsidian/Service Worker/ScriptCache/data",
		"Library/Application Support/obsidian/IndexedDB/data",
		"Library/Application Support/obsidian/vault/note.md",
		"Library/Application Support/obsidian/Service Worker/CacheStorage/ffffeeee/cache-uuid/index",
		"Library/Containers/com.tencent.WeWorkMac/Data/Documents/Profiles/chat.db",
		"Library/Containers/com.tencent.WeWorkMac/Data/Documents/Files/received.pdf",
		"Library/Containers/com.utmapp.UTM/Data/tmp/lock",
		"Library/Containers/com.utmapp.UTM/Data/tmp/clipboard.png",
		"Library/Containers/com.wuziqi.SenPlayer/Data/tmp/session/state",
		"Library/Containers/com.microsoft.Word/Data/tmp/config/settings",
		"Library/Containers/com.microsoft.Powerpoint/Data/tmp/config/settings",
		"Library/Containers/com.microsoft.Powerpoint/Data/Library/Preferences/AutoRecovery/deck.pptx",
		"Library/Application Support/com.operasoftware.Opera/Default/Cookies",
		"Library/Application Support/com.operasoftware.Opera/Default/History",
		"Library/Application Support/Chromium/Default/Cookies",
		"Library/Application Support/Chromium/Default/History",
		"Library/Application Support/Dia/User Data/Default/Cookies",
		"Library/Application Support/net.imput.helium/Default/History",
		"Library/Application Support/QQBrowser3/Default/Cookies",
		"Library/Application Support/CrashReporter/recent.crash",
	}
	if err := os.MkdirAll(filepath.Join(home, "Library/Application Support/obsidian/Service Worker/CacheStorage/ffffeeee/cache-uuid"), 0700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(home, "Library/Application Support/obsidian/Service Worker/CacheStorage/ffffeeee/index.txt"), "https://docs.google.com/\n")
	for _, rel := range keep {
		writeFile(t, filepath.Join(home, rel), "personal")
	}
	ageTree(t, home)
	old := time.Now().AddDate(0, 0, -40)
	if err := os.Chtimes(oldCrash, old, old); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := os.Chtimes(filepath.Join(home, "Library/Application Support/CrashReporter/recent.crash"), now, now); err != nil {
		t.Fatal(err)
	}

	r := Run(context.Background(), Options{Mode: Smart, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}, nil)
	found := map[string]bool{}
	for _, e := range r.Entries {
		if !e.Removable && !e.PolicyKept() {
			continue
		}
		for _, rel := range keep {
			personal := filepath.Join(home, rel)
			if e.Path == personal || within(e.Path, personal) || within(personal, e.Path) {
				t.Fatalf("personal or kept data entered cleanup: %+v", e)
			}
		}
		if ruleID, ok := want[e.Path]; ok {
			if e.RuleID != ruleID {
				t.Fatalf("wrong rule for %s: got %s want %s", e.Path, e.RuleID, ruleID)
			}
			requireTrashOnce(t, e)
			found[e.Path] = true
			continue
		}
		for path, ruleID := range want {
			if within(path, e.Path) && e.RuleID == ruleID {
				found[path] = true
			}
		}
	}
	for path := range want {
		if !found[path] {
			t.Errorf("regenerable cache missed: %s in %+v", path, r.Entries)
		}
	}
}

func TestSmartModeListsRegenerableApplicationSupportCaches(t *testing.T) {
	home := testDir(t)
	discord := filepath.Join(home, "Library/Application Support/discord/Cache")
	feishu := filepath.Join(home, "Library/Application Support/LarkShell/aha/users/a/profile_explorer/Service Worker/CacheStorage")
	obsidian := filepath.Join(home, "Library/Application Support/obsidian/Cache")
	writeFile(t, filepath.Join(discord, "Cache_Data/index"), "cache")
	writeFile(t, filepath.Join(feishu, "index"), "cache")
	writeFile(t, filepath.Join(obsidian, "Cache_Data/index"), "cache")
	writeFile(t, filepath.Join(home, "Library/Application Support/discord/Cookies"), "personal")
	ageTree(t, home)
	r := Run(context.Background(), Options{Mode: Smart, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}, nil)
	found := map[string]bool{}
	for _, e := range r.Entries {
		if strings.Contains(e.Path, "/Cookies") {
			t.Fatalf("personal data entered smart cleanup: %+v", e)
		}
		for _, path := range []string{discord, feishu, obsidian} {
			if e.Path == path || within(path, e.Path) {
				found[path] = true
			}
		}
	}
	for _, path := range []string{discord, feishu, obsidian} {
		if !found[path] {
			t.Errorf("smart mode missed regenerable cache %s in %+v", path, r.Entries)
		}
	}
}

func TestUnknownOccupancyAndRunningStateAreConfirmable(t *testing.T) {
	home := testDir(t)
	cache := filepath.Join(home, "Library/Logs/App")
	writeFile(t, filepath.Join(cache, "current.log"), "old")
	ageTree(t, cache)
	unknownFiles := func(context.Context, string) (bool, bool, error) { return false, false, nil }
	idle := func(context.Context, []string) (bool, bool, error) { return false, true, nil }
	r := Run(context.Background(), Options{Mode: Smart, Home: home, OpenFile: unknownFiles, Process: idle, RunningBundles: closedBrowserBundles}, nil)
	if len(r.Entries) != 1 || r.Entries[0].Removable || !r.Entries[0].PolicyKept() || !strings.Contains(r.Entries[0].PolicyHold, "无法确认") {
		t.Fatalf("unknown occupancy was not confirmable: %+v", r.Entries)
	}
	held := r.Entries[0]
	held.Override = true
	moved := false
	report := Recycle(context.Background(), []Entry{held}, func(string) error { moved = true; return nil })
	if !moved || report.Moved != 1 {
		t.Fatalf("confirmed unknown occupancy was not recycled: %+v", report)
	}

	open := func(context.Context, string) (bool, bool, error) { return true, true, nil }
	r = Run(context.Background(), Options{Mode: Smart, Home: home, OpenFile: open, Process: idle, RunningBundles: closedBrowserBundles}, nil)
	if len(r.Entries) != 1 || r.Entries[0].Removable || r.Entries[0].PolicyKept() {
		t.Fatalf("open file became selectable: %+v", r.Entries)
	}
	blocked := r.Entries[0]
	blocked.Override = true
	if report := Recycle(context.Background(), []Entry{blocked}, func(string) error { t.Fatal("open file recycled"); return nil }); report.Moved != 0 {
		t.Fatalf("open file moved: %+v", report)
	}

	dev := filepath.Join(home, "Library/Caches/go-build")
	writeFile(t, filepath.Join(dev, "object"), "old")
	ageTree(t, dev)
	unknownOwner := func(context.Context, []string) (bool, bool, error) { return false, false, nil }
	r = Run(context.Background(), Options{Mode: Deep, Home: home, Process: unknownOwner, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}, nil)
	var got *Entry
	for i := range r.Entries {
		if r.Entries[i].Path == dev {
			got = &r.Entries[i]
		}
	}
	if got == nil || got.Removable || !got.PolicyKept() || !strings.Contains(got.PolicyHold, "无法确认") {
		t.Fatalf("unknown owner state was not confirmable: %+v", r.Entries)
	}
}
