package scan

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSteamHTMLCacheKeepsCookiesAndLoginState(t *testing.T) {
	home := testDir(t)
	roots := []string{
		"Library/Application Support/Steam/htmlcache",
		"Library/Application Support/Steam/config/htmlcache",
	}
	keep := []string{}
	want := map[string]string{}
	for i, root := range roots {
		ruleID := "app.steam.htmlcache"
		if i == 1 {
			ruleID = "app.steam.config-htmlcache"
		}
		writeFile(t, filepath.Join(home, root, "Cache", "data"), "cache")
		writeFile(t, filepath.Join(home, root, "Default", "Cache", "data"), "cache")
		writeFile(t, filepath.Join(home, root, "Default", "Code Cache", "data"), "cache")
		want[filepath.Join(home, root, "Cache")] = ruleID
		want[filepath.Join(home, root, "Default", "Cache")] = ruleID
		want[filepath.Join(home, root, "Default", "Code Cache")] = ruleID
		for _, rel := range []string{
			root + "/Cookies",
			root + "/History",
			root + "/Local Storage/leveldb/000001.log",
			root + "/IndexedDB/https_store.steampowered.com_0.indexeddb.leveldb/000001.log",
			root + "/Default/Cookies",
			root + "/Default/History",
			root + "/Default/Local Storage/leveldb/000001.log",
			root + "/Default/IndexedDB/https_store.steampowered.com_0.indexeddb.leveldb/000001.log",
			root + "/Network/Cookies",
			root + "/Default/Network/Cookies",
			root + "/Login Data",
			root + "/Default/Login Data",
		} {
			writeFile(t, filepath.Join(home, rel), "personal")
			keep = append(keep, rel)
		}
	}
	ageTree(t, home)

	for _, mode := range []Mode{Smart, Deep} {
		r := Run(context.Background(), Options{Mode: mode, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}, nil)
		found := map[string]bool{}
		for _, e := range r.Entries {
			if !e.Removable && !e.PolicyKept() {
				continue
			}
			for _, rel := range keep {
				personal := filepath.Join(home, rel)
				if e.Path == personal || within(e.Path, personal) || within(personal, e.Path) {
					t.Fatalf("%s offered Steam login state: %+v", mode, e)
				}
			}
			for _, root := range roots {
				htmlcache := filepath.Join(home, root)
				if e.Path == htmlcache || e.Path == filepath.Join(htmlcache, "Default") || e.Path == filepath.Join(htmlcache, "Network") {
					t.Fatalf("%s offered Steam htmlcache profile: %+v", mode, e)
				}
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
				t.Errorf("%s missed regenerable Steam cache leaf: %s in %+v", mode, path, r.Entries)
			}
		}
	}
}

func TestSteamHTMLCacheRunningOwnerListsHeldLeaves(t *testing.T) {
	home := testDir(t)
	roots := []string{
		"Library/Application Support/Steam/htmlcache",
		"Library/Application Support/Steam/config/htmlcache",
	}
	keep := []string{}
	want := map[string]string{}
	for i, root := range roots {
		ruleID := "app.steam.htmlcache"
		if i == 1 {
			ruleID = "app.steam.config-htmlcache"
		}
		writeFile(t, filepath.Join(home, root, "Cache", "data"), "cache")
		writeFile(t, filepath.Join(home, root, "Default", "Cache", "data"), "cache")
		writeFile(t, filepath.Join(home, root, "Default", "Code Cache", "data"), "cache")
		want[filepath.Join(home, root, "Cache")] = ruleID
		want[filepath.Join(home, root, "Default", "Cache")] = ruleID
		want[filepath.Join(home, root, "Default", "Code Cache")] = ruleID
		for _, rel := range []string{
			root + "/Cookies",
			root + "/History",
			root + "/Local Storage/leveldb/000001.log",
			root + "/IndexedDB/https_store.steampowered.com_0.indexeddb.leveldb/000001.log",
			root + "/Default/Cookies",
			root + "/Default/History",
			root + "/Default/Local Storage/leveldb/000001.log",
			root + "/Default/IndexedDB/https_store.steampowered.com_0.indexeddb.leveldb/000001.log",
			root + "/Network/Cookies",
			root + "/Default/Network/Cookies",
			root + "/Login Data",
			root + "/Default/Login Data",
		} {
			writeFile(t, filepath.Join(home, rel), "personal")
			keep = append(keep, rel)
		}
	}
	ageTree(t, home)

	for _, owner := range []string{"steam_osx", "steamwebhelper"} {
		probe := func(_ context.Context, names []string) (bool, bool, error) {
			return slices.Contains(names, owner), true, nil
		}
		for _, mode := range []Mode{Smart, Deep} {
			r := Run(context.Background(), Options{Mode: mode, Home: home, Process: probe, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}, nil)
			found := map[string]bool{}
			for _, e := range r.Entries {
				if e.RuleID != "app.steam.htmlcache" && e.RuleID != "app.steam.config-htmlcache" {
					continue
				}
				for _, rel := range keep {
					personal := filepath.Join(home, rel)
					if e.Path == personal || within(e.Path, personal) || within(personal, e.Path) {
						t.Fatalf("%s %s offered Steam login state: %+v", owner, mode, e)
					}
				}
				for _, root := range roots {
					htmlcache := filepath.Join(home, root)
					if e.Path == htmlcache || e.Path == filepath.Join(htmlcache, "Default") || e.Path == filepath.Join(htmlcache, "Network") {
						t.Fatalf("%s %s offered Steam htmlcache profile: %+v", owner, mode, e)
					}
				}
				if ruleID, ok := want[e.Path]; ok {
					if e.RuleID != ruleID {
						t.Fatalf("wrong rule for %s: got %s want %s", e.Path, e.RuleID, ruleID)
					}
					if e.Removable || !e.PolicyKept() {
						t.Fatalf("%s %s did not hold Steam cache leaf: %+v", owner, mode, e)
					}
					found[e.Path] = true
				}
			}
			for path := range want {
				if !found[path] {
					t.Errorf("%s %s missed held Steam cache leaf: %s in %+v", owner, mode, path, r.Entries)
				}
			}
		}
	}
}

func TestSteamOwnerProcessesHoldCleanup(t *testing.T) {
	home := testDir(t)
	writeSteamCleanupFixtures(t, home)
	ageTree(t, home)

	for _, owner := range []string{"steam_osx", "steamwebhelper"} {
		probe := func(_ context.Context, names []string) (bool, bool, error) {
			return slices.Contains(names, owner), true, nil
		}
		r := Run(context.Background(), Options{Mode: Smart, Home: home, Process: probe, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}, nil)
		held := 0
		for _, e := range r.Entries {
			if !strings.HasPrefix(e.RuleID, "app.steam.") {
				continue
			}
			if e.Removable || !e.PolicyKept() {
				t.Fatalf("%s did not hold Steam item: %+v", owner, e)
			}
			held++
		}
		if held == 0 {
			t.Fatalf("%s listed no Steam cleanup items: %+v", owner, r.Entries)
		}
	}
}

func TestSteamOwnerProcessesAreRecheckedBeforeRecycle(t *testing.T) {
	home := testDir(t)
	writeSteamCleanupFixtures(t, home)
	ageTree(t, home)

	for _, owner := range []string{"steam_osx", "steamwebhelper"} {
		running := false
		probe := func(_ context.Context, names []string) (bool, bool, error) {
			return running && slices.Contains(names, owner), true, nil
		}
		r := Run(context.Background(), Options{Mode: Smart, Home: home, Process: probe, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}, nil)
		var got []Entry
		for _, e := range r.Entries {
			if strings.HasPrefix(e.RuleID, "app.steam.") && e.Removable {
				got = append(got, e)
			}
		}
		if len(got) == 0 {
			t.Fatalf("%s scan listed no removable Steam items: %+v", owner, r.Entries)
		}
		running = true
		if report := Recycle(context.Background(), got, func(string) error { t.Fatal("running Steam owner recycled"); return nil }); report.Moved != 0 {
			t.Fatalf("%s running owner moved Steam items: %+v", owner, report)
		}
	}
}

func writeSteamCleanupFixtures(t *testing.T, home string) {
	t.Helper()
	writeFile(t, filepath.Join(home, "Library/Application Support/Steam/appcache/data"), "cache")
	writeFile(t, filepath.Join(home, "Library/Application Support/Steam/depotcache/data"), "cache")
	writeFile(t, filepath.Join(home, "Library/Application Support/Steam/htmlcache/Default/Cache/data"), "cache")
	writeFile(t, filepath.Join(home, "Library/Application Support/Steam/config/htmlcache/Default/Cache/data"), "cache")
	writeFile(t, filepath.Join(home, "Library/Application Support/Steam/steamapps/shadercache/data"), "cache")
	writeFile(t, filepath.Join(home, "Library/Application Support/Steam/logs/content.log"), "old log")
}
