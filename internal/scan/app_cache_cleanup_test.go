package scan

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestChromeSafariFeishuWeChatCachesStayOnConfirmedLeaves(t *testing.T) {
	home := testDir(t)
	keep := []string{
		"Library/Application Support/Google/Chrome/Default/History",
		"Library/Application Support/Google/Chrome/Default/Cookies",
		"Library/Application Support/Google/Chrome/Default/Login Data",
		"Library/Application Support/Google/Chrome/Default/Bookmarks",
		"Library/Application Support/Google/Chrome/Default/Local Storage/leveldb/data",
		"Library/Application Support/Google/Chrome/Default/IndexedDB/data",
		"Library/Application Support/Google/Chrome/Default/Service Worker/CacheStorage/data",
		"Library/Application Support/Google/Chrome/Default/Sessions/Session_1",
		"Library/Caches/Google/Chrome/Default/Media Cache/data",
		"Library/Containers/com.apple.Safari/Data/Library/Caches/WebKit/CacheStorage/data",
		"Library/Containers/com.apple.Safari/Data/Library/Caches/WebKit/HSTS/data",
		"Library/Containers/com.apple.Safari/Data/Library/Caches/com.apple.Safari/TabSnapshots/Metadata.db",
		"Library/Containers/com.apple.Safari/Data/Library/Caches/com.apple.Safari/Cache.db",
		"Library/Containers/com.apple.Safari/Data/Library/Caches/com.apple.Safari/fsCachedData/blob",
		"Library/Containers/com.apple.Safari/Data/Library/Safari/History.db",
		"Library/Containers/com.apple.Safari/Data/Library/WebKit/WebsiteData/LocalStorage/data",
		"Library/Safari/History.db",
		"Library/Application Support/LarkShell/sdk_storage/user/messages.db",
		"Library/Application Support/LarkShell/aha/users/a/profile_explorer/Cookies",
		"Library/Application Support/LarkShell/aha/users/a/profile_explorer/Local Storage/data",
		"Library/Application Support/LarkInternational/sdk_storage/user/im.db",
		"Library/Application Support/LarkShell/PC_Gadget/data",
		"Library/Containers/com.tencent.xinWeChat/Data/Documents/xwechat_files/account/db_storage/message.db",
		"Library/Containers/com.tencent.xinWeChat/Data/Documents/xwechat_files/account/msg/file/doc.pdf",
		"Library/Containers/com.tencent.xinWeChat/Data/Documents/xwechat_files/account/cache/2026-12/Message/thumb",
		"Library/Containers/com.tencent.xinWeChat/Data/Library/Application Support/com.tencent.xinWeChat/data",
		"Library/Containers/com.tencent.xinWeChat/Data/Library/Caches/ImageCache/data",
		"Library/Containers/com.tencent.xinWeChat/Data/Library/Caches/com.tencent.xinWeChat/Cache.db",
		"Library/Containers/com.tencent.xinWeChat/Data/Library/Caches/WebKit/CacheStorage/data",
		"Library/Containers/com.tencent.xinWeChat/Data/Library/Caches/WebKit/HSTS/data",
	}
	want := map[string]string{}
	for rel, ruleID := range map[string]string{
		"Library/Caches/Google/Chrome/Default/Cache":                                           "browser.chrome-cache",
		"Library/Caches/Google/Chrome/Default/Code Cache":                                      "browser.chrome-cache",
		"Library/Application Support/Google/Chrome/Default/GPUCache":                           "browser.chrome-support",
		"Library/Application Support/Google/Chrome/GPUPersistentCache":                         "browser.chrome-support",
		"Library/Application Support/Google/Chrome/extensions_crx_cache":                       "browser.chrome-support",
		"Library/Application Support/Google/Chrome/component_crx_cache":                        "browser.chrome-support",
		"Library/Caches/com.apple.Safari/WebKit/NetworkCache":                                  "browser.safari-cache",
		"Library/Caches/com.apple.Safari/WebKitCache":                                          "browser.safari-webkit-cache",
		"Library/Containers/com.apple.Safari/Data/Library/Caches/WebKit/NetworkCache":          "browser.safari-sandbox-cache",
		"Library/Containers/com.apple.Safari/Data/Library/Caches/com.apple.Safari/WebKitCache": "browser.safari-sandbox-webkit-cache",
		"Library/Application Support/LarkShell/Cache":                                          "app.feishu.cache",
		"Library/Application Support/LarkShell/Code Cache":                                     "app.feishu.code-cache",
		"Library/Application Support/LarkShell/GPUCache":                                       "app.feishu.gpu-cache",
		"Library/Application Support/LarkInternational/Cache":                                  "app.lark.cache",
		"Library/Caches/LarkShell":                                                             "app.feishu.user-cache",
		"Library/Caches/LarkInternational":                                                     "app.lark.user-cache",
		"Library/Caches/com.tencent.xinWeChat":                                                 "app.wechat.user-cache",
		"Library/Containers/com.tencent.xinWeChat/Data/Library/Caches/WebKit/NetworkCache":     "app.wechat.network-cache",
	} {
		path := filepath.Join(home, rel)
		want[path] = ruleID
		writeFile(t, filepath.Join(path, "data_0"), "cache")
		writeFile(t, filepath.Join(path, "entry"), "cache")
	}
	for _, rel := range keep {
		writeFile(t, filepath.Join(home, rel), "personal")
	}
	ageTree(t, home)
	opts := Options{Mode: Deep, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}
	result := Run(context.Background(), opts, nil)
	found := map[string]bool{}
	for _, e := range result.Entries {
		if !e.Removable {
			continue
		}
		for _, rel := range keep {
			personal := filepath.Join(home, rel)
			if e.Path == personal || within(e.Path, personal) {
				t.Fatalf("personal data entered cleanup: %+v", e)
			}
		}
		if ruleID, ok := want[e.Path]; ok {
			if e.RuleID != ruleID {
				t.Fatalf("cache used the wrong rule: got %s want %s for %s", e.RuleID, ruleID, e.Path)
			}
			found[e.Path] = true
			if err := Revalidate(context.Background(), e); err != nil {
				t.Fatalf("cache failed revalidation: %v", err)
			}
			continue
		}
		if filepath.Base(e.Path) == "Cache" || filepath.Base(e.Path) == "Code Cache" || filepath.Base(e.Path) == "GPUCache" || filepath.Base(e.Path) == "NetworkCache" || filepath.Base(e.Path) == "WebKitCache" {
			t.Fatalf("unexpected cache candidate: %+v", e)
		}
	}
	for path := range want {
		if !found[path] {
			t.Errorf("confirmed cache missed: %s", path)
		}
	}
}

func TestWeChatAndFeishuCachesHoldRunningOwners(t *testing.T) {
	home := testDir(t)
	paths := []string{
		"Library/Application Support/LarkShell/Cache",
		"Library/Caches/LarkShell",
		"Library/Caches/com.tencent.xinWeChat",
		"Library/Containers/com.tencent.xinWeChat/Data/Library/Caches/WebKit/NetworkCache",
	}
	for _, rel := range paths {
		writeFile(t, filepath.Join(home, rel, "data_0"), "cache")
		writeFile(t, filepath.Join(home, rel, "entry"), "cache")
	}
	ageTree(t, home)
	running := true
	seen := map[string]bool{}
	opts := Options{Mode: Deep, Home: home, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles, Process: func(_ context.Context, names []string) (bool, bool, error) {
		for _, name := range names {
			seen[name] = true
		}
		return running, true, nil
	}}
	held := Run(context.Background(), opts, nil)
	for _, e := range held.Entries {
		if e.Removable {
			t.Fatalf("running owner cache remained removable: %+v", e)
		}
	}
	running = false
	listed := Run(context.Background(), opts, nil)
	got := map[string]bool{}
	for _, e := range listed.Entries {
		if e.Removable {
			got[e.Path] = true
		}
	}
	for _, rel := range paths {
		if !got[filepath.Join(home, rel)] {
			t.Errorf("idle cache missed: %s", rel)
		}
	}
	for _, name := range []string{"WeChat", "Weixin", "WeChatAppEx", "Feishu", "Lark"} {
		if !seen[name] {
			t.Errorf("owner process was not checked: %s", name)
		}
	}
}

func TestSafariWebKitCacheIsNotTakenFromGenericUserCaches(t *testing.T) {
	home := testDir(t)
	cache := filepath.Join(home, "Library/Caches/com.apple.Safari/WebKitCache")
	writeFile(t, filepath.Join(cache, "Version 17/salt"), "cache")
	ageTree(t, home)
	result := Run(context.Background(), Options{Mode: Deep, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}, nil)
	var webkit, generic bool
	for _, e := range result.Entries {
		if e.Path == cache && e.Removable && e.RuleID == "browser.safari-webkit-cache" {
			webkit = true
		}
		if e.RuleID == "macos.user-caches" && (e.Path == cache || within(e.Path, cache) || within(cache, e.Path)) {
			generic = true
		}
		if e.Removable && filepath.Base(e.Path) == "com.apple.Safari" {
			t.Fatalf("mixed Safari cache directory listed: %+v", e)
		}
	}
	if !webkit {
		t.Fatal("Safari WebKitCache was not listed by the dedicated cache rule")
	}
	if generic {
		t.Fatal("generic user caches bypassed the Safari WebKitCache rule")
	}
}

func TestWeChatContainerRootAndChatDataStayOutOfCleanup(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Library/Containers/com.tencent.xinWeChat")
	writeFile(t, filepath.Join(root, "Data/Library/Caches/WebKit/NetworkCache/Version 17/salt"), "cache")
	writeFile(t, filepath.Join(root, "Data/Documents/xwechat_files/account/db_storage/msg.db"), "chat")
	ageTree(t, home)
	result := Run(context.Background(), Options{Mode: Deep, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}, nil)
	for _, e := range result.Entries {
		if e.Path == root || within(e.Path, filepath.Join(root, "Data/Documents")) {
			t.Fatalf("WeChat container or chat data listed: %+v", e)
		}
		if e.Removable && e.Path != filepath.Join(root, "Data/Library/Caches/WebKit/NetworkCache") {
			t.Fatalf("unexpected WeChat candidate: %+v", e)
		}
	}
	if _, err := os.Lstat(filepath.Join(root, "Data/Documents/xwechat_files/account/db_storage/msg.db")); err != nil {
		t.Fatal(err)
	}
}
