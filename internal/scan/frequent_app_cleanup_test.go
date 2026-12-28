package scan

import (
	"context"
	"path/filepath"
	"testing"
)

func TestFrequentAppCachesAreOfferedWithoutPersonalData(t *testing.T) {
	home := testDir(t)
	want := map[string]string{}
	add := func(rel, ruleID string) {
		path := filepath.Join(home, rel)
		want[path] = ruleID
		writeFile(t, filepath.Join(path, "data"), "cache")
	}
	add("Library/Application Support/Claude/Cache", "app.claude.cache")
	add("Library/Application Support/Claude/Code Cache", "app.claude.code-cache")
	add("Library/Application Support/Claude/GPUCache", "app.claude.gpu-cache")
	add("Library/Application Support/Claude/DawnGraphiteCache", "app.claude.dawn-graphite-cache")
	add("Library/Application Support/Claude/DawnWebGPUCache", "app.claude.dawn-webgpu-cache")
	writeFile(t, filepath.Join(home, "Library/Application Support/Claude/logs/main.log"), "old log")
	want[filepath.Join(home, "Library/Application Support/Claude/logs")] = "app.claude.logs"
	add("Library/Application Support/Steam/appcache", "app.steam.appcache")
	add("Library/Application Support/Steam/depotcache", "app.steam.depotcache")
	add("Library/Application Support/Steam/htmlcache/Default/Cache", "app.steam.htmlcache")
	add("Library/Application Support/Steam/config/htmlcache/Default/Cache", "app.steam.config-htmlcache")
	add("Library/Application Support/Steam/steamapps/shadercache", "app.steam.shadercache")
	writeFile(t, filepath.Join(home, "Library/Application Support/Steam/logs/content.log"), "old log")
	want[filepath.Join(home, "Library/Application Support/Steam/logs")] = "app.steam.logs"
	add("Library/Application Support/obsidian/GPUCache", "app.obsidian.gpu-cache")

	keep := []string{
		"Library/Application Support/Claude/Cookies",
		"Library/Application Support/Claude/IndexedDB/https_claude.ai_0.indexeddb.leveldb/000001.log",
		"Library/Application Support/Claude/Local Storage/leveldb/000001.log",
		"Library/Application Support/Claude/claude_desktop_config.json",
		"Library/Application Support/Claude/claude-code/session.json",
		"Library/Application Support/Steam/userdata/123/config/localconfig.vdf",
		"Library/Application Support/Steam/steamapps/common/Game/game.bin",
		"Library/Application Support/Steam/config/config.vdf",
		"Library/Application Support/Steam/htmlcache/Default/Cookies",
		"Library/Application Support/Steam/config/htmlcache/Default/Cookies",
		"Library/Application Support/Steam/htmlcache/Network/Cookies",
		"Library/Application Support/Steam/config/htmlcache/Default/Network/Cookies",
		"Library/Application Support/obsidian/vault/note.md",
	}
	for _, rel := range keep {
		writeFile(t, filepath.Join(home, rel), "personal")
	}
	ageTree(t, home)

	r := Run(context.Background(), Options{Mode: Smart, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}, nil)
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

func TestFrequentAppCacheOwnerIsRecheckedBeforeRecycle(t *testing.T) {
	home := testDir(t)
	cache := filepath.Join(home, "Library/Application Support/Claude/Cache")
	writeFile(t, filepath.Join(cache, "Cache_Data/index"), "cache")
	ageTree(t, cache)
	calls := 0
	probe := func(context.Context, []string) (bool, bool, error) {
		calls++
		return calls > 1, true, nil
	}
	r := Run(context.Background(), Options{Mode: Smart, Home: home, Process: probe, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}, nil)
	var got *Entry
	for i := range r.Entries {
		if r.Entries[i].Path == cache || within(cache, r.Entries[i].Path) {
			got = &r.Entries[i]
			break
		}
	}
	if got == nil {
		t.Fatalf("Claude cache was not listed: %+v", r.Entries)
	}
	if report := Recycle(context.Background(), []Entry{*got}, func(string) error { t.Fatal("running owner recycled"); return nil }); report.Moved != 0 {
		t.Fatalf("running owner moved cache: %+v", report)
	}
}
