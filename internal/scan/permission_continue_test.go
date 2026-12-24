package scan

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPermissionErrorContinuesLaterCleanup(t *testing.T) {
	laterCache := "Library/Caches/LarkShell/aha"
	cases := []struct {
		name    string
		mode    Mode
		blocked string
		plant   func(t *testing.T, home string)
		want    []string
		install bool
	}{
		{
			name:    "safari-cache-dir",
			mode:    Smart,
			blocked: "Library/Caches/com.apple.Safari",
			plant: func(t *testing.T, home string) {
				writeFile(t, filepath.Join(home, "Library/Caches/com.apple.Safari/other/data"), "safari")
			},
			want: []string{laterCache},
		},
		{
			name:    "wechat-web-profiles",
			mode:    Smart,
			blocked: "Library/Containers/com.tencent.xinWeChat/Data/Documents/app_data/radium/web/profiles",
			plant: func(t *testing.T, home string) {
				writeFile(t, filepath.Join(home, "Library/Containers/com.tencent.xinWeChat/Data/Documents/app_data/radium/web/profiles/tab/Cache/data"), "wechat")
			},
			want: []string{laterCache},
		},
		{
			name:    "wechat-cachestorage",
			mode:    Smart,
			blocked: "Library/Containers/com.tencent.xinWeChat/Data/Documents/app_data/radium/web/profiles/tab/Service Worker/CacheStorage",
			plant: func(t *testing.T, home string) {
				writeFile(t, filepath.Join(home, "Library/Containers/com.tencent.xinWeChat/Data/Documents/app_data/radium/web/profiles/tab/Service Worker/CacheStorage/abcd/index.txt"), "https://example.com/\n")
				writeFile(t, filepath.Join(home, "Library/Containers/com.tencent.xinWeChat/Data/Documents/app_data/radium/web/profiles/zzz/Cache/data"), "later-wechat")
			},
			want: []string{
				"Library/Containers/com.tencent.xinWeChat/Data/Documents/app_data/radium/web/profiles/zzz/Cache",
				laterCache,
			},
		},
		{
			name:    "geod-tmp",
			mode:    Smart,
			blocked: "Library/Containers/com.apple.geod/Data/tmp",
			plant: func(t *testing.T, home string) {
				writeFile(t, filepath.Join(home, "Library/Containers/com.apple.geod/Data/tmp/geo-cache/data"), "maps")
			},
			want: []string{laterCache},
		},
		{
			name:    "feishu-sandbox-aha",
			mode:    Smart,
			blocked: "Library/Containers/com.bytedance.macos.feishu/Data/Library/Application Support/LarkShell/aha/users",
			plant: func(t *testing.T, home string) {
				writeFile(t, filepath.Join(home, "Library/Containers/com.bytedance.macos.feishu/Data/Library/Application Support/LarkShell/aha/users/a/profile_explorer/Service Worker/CacheStorage/data"), "feishu")
			},
			want: []string{laterCache},
		},
		{
			name:    "wecom-cefcache",
			mode:    Smart,
			blocked: "Library/Containers/com.tencent.WeWorkMac/Data/Documents/cefcache",
			plant: func(t *testing.T, home string) {
				writeFile(t, filepath.Join(home, "Library/Containers/com.tencent.WeWorkMac/Data/Documents/cefcache/Default/Cache/data"), "wecom")
			},
			want: []string{laterCache},
		},
		{
			name:    "sandbox-later-container",
			mode:    Smart,
			blocked: "",
			plant: func(t *testing.T, home string) {
				writeFile(t, filepath.Join(home, "Library/Containers/com.example.aaa/Data/Library/Caches/images/data"), "aaa")
				writeFile(t, filepath.Join(home, "Library/Containers/com.example.zzz/Data/Library/Caches/images/data"), "zzz")
			},
			want: []string{laterCache},
		},
		{
			name:    "figma-profile-root",
			mode:    Deep,
			blocked: "Library/Application Support/Figma/DesktopProfile",
			plant: func(t *testing.T, home string) {
				writeFile(t, filepath.Join(home, "Library/Application Support/Figma/DesktopProfile/v1/Cache/data"), "figma")
			},
			want: []string{laterCache},
		},
		{
			name:    "deep-feishu-profiles",
			mode:    Deep,
			blocked: "Library/Application Support/LarkShell/aha/users",
			plant: func(t *testing.T, home string) {
				writeFile(t, filepath.Join(home, "Library/Application Support/LarkShell/aha/users/a/profile_explorer/Service Worker/CacheStorage/data"), "feishu")
			},
			want: []string{laterCache},
		},
		{
			name:    "residual-containers",
			mode:    Deep,
			blocked: "Library/Containers",
			plant:   func(t *testing.T, home string) {},
			want:    []string{laterCache},
			install: true,
		},
		{
			name:    "residual-app-support",
			mode:    Deep,
			blocked: "Library/Application Support",
			plant:   func(t *testing.T, home string) {},
			want:    []string{laterCache},
			install: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := testDir(t)
			tc.plant(t, home)
			writeFile(t, filepath.Join(home, laterCache, "data"), "feishu")
			writeFile(t, filepath.Join(home, "Library/Application Support/Google/Chrome/Default/Cookies"), "cookie")
			writeFile(t, filepath.Join(home, "Library/Containers/com.tencent.xinWeChat/Data/Documents/xwechat_files/account/db_storage/message.db"), "chat")
			ageTree(t, home)
			blocked := filepath.Join(home, tc.blocked)
			want := append([]string(nil), tc.want...)
			if tc.name == "sandbox-later-container" {
				blocked, want = firstSandboxCache(t, home, want)
			} else if err := os.MkdirAll(blocked, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(blocked, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(blocked, 0700) })
			if f, err := os.Open(blocked); err == nil {
				f.Close()
				t.Skip("runner bypasses permissions")
			}
			opts := Options{Mode: tc.mode, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}
			if tc.install {
				opts.InstalledBundleIDs = func(context.Context) (map[string]struct{}, error) { return nil, nil }
			}
			r := Run(context.Background(), opts, nil)
			if r.Canceled || !r.PermissionDenied || len(r.Warnings) == 0 {
				t.Fatalf("permission skip was hidden: %+v", r)
			}
			found := map[string]bool{}
			for _, e := range r.Entries {
				found[e.Path] = true
				if e.Path == filepath.Join(home, "Library/Application Support/Google/Chrome/Default/Cookies") || e.Path == filepath.Join(home, "Library/Containers/com.tencent.xinWeChat/Data/Documents/xwechat_files/account/db_storage/message.db") {
					t.Fatalf("keep-out listed: %s", e.Path)
				}
			}
			for _, rel := range want {
				if !found[filepath.Join(home, rel)] {
					t.Fatalf("later result missing %s: entries=%d warnings=%v", rel, len(r.Entries), r.Warnings)
				}
			}
		})
	}
}

func TestPermissionErrorStillHonorsCancelAndLimit(t *testing.T) {
	home := testDir(t)
	blocked := filepath.Join(home, "Library/Caches/com.apple.Safari")
	writeFile(t, filepath.Join(blocked, "other/data"), "safari")
	writeFile(t, filepath.Join(home, "Library/Caches/LarkShell/aha/data"), "feishu")
	writeFile(t, filepath.Join(home, "Library/Caches/LarkInternational/aha/data"), "lark")
	ageTree(t, home)
	if err := os.Chmod(blocked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(blocked, 0700) })
	if f, err := os.Open(blocked); err == nil {
		f.Close()
		t.Skip("runner bypasses permissions")
	}
	opts := Options{Mode: Smart, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles, Limit: 1}
	r := Run(context.Background(), opts, nil)
	if !r.Truncated || len(r.Entries) != 1 {
		t.Fatalf("scan limit was ignored: %+v", r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := Run(ctx, opts, nil); !r.Canceled {
		t.Fatalf("cancellation was ignored: %+v", r)
	}
}

func firstSandboxCache(t *testing.T, home string, want []string) (string, []string) {
	t.Helper()
	root := filepath.Join(home, "Library/Containers")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, entry := range entries {
		if entry.IsDir() && (entry.Name() == "com.example.aaa" || entry.Name() == "com.example.zzz") {
			ids = append(ids, entry.Name())
		}
	}
	if len(ids) != 2 {
		t.Fatalf("sandbox fixtures missing: %v", ids)
	}
	later := "com.example.zzz"
	if ids[0] == "com.example.zzz" {
		later = "com.example.aaa"
	}
	return filepath.Join(root, ids[0], "Data/Library/Caches"), append(want, filepath.Join("Library/Containers", later, "Data/Library/Caches/images"))
}
