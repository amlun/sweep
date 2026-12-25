package scan

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestFeishuLarkSecurityDirectoryIsKept(t *testing.T) {
	home := testDir(t)
	keyName := "com.bytedance.device_cryptographic_key.feishu.BE40047A-99E4-5CBC-8210-4ADC67641045"
	roots := []string{
		"Library/Caches/LarkShell",
		"Library/Caches/LarkInternational",
		"Library/Containers/com.bytedance.macos.feishu/Data/Library/Caches",
		"Library/Containers/com.bytedance.macos.feishu/Data/Library/Caches/LarkInternational",
	}
	keep := []string{}
	want := []string{}
	for _, root := range roots {
		writeFile(t, filepath.Join(home, root, "aha", "data"), "aha-cache")
		writeFile(t, filepath.Join(home, root, "iron", "data"), "iron-cache")
		key := filepath.Join(home, root, "security", keyName)
		writeFile(t, key, "device-key")
		keep = append(keep, filepath.Join(home, root), filepath.Join(home, root, "security"), key)
		want = append(want, filepath.Join(home, root, "aha"), filepath.Join(home, root, "iron"))
	}
	ageTree(t, home)
	opts := Options{Mode: Smart, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}
	for _, mode := range []Mode{Smart, Deep} {
		opts.Mode = mode
		r := Run(context.Background(), opts, nil)
		found := map[string]Entry{}
		for _, e := range r.Entries {
			found[e.Path] = e
			for _, path := range keep {
				if e.Path == path || within(e.Path, path) {
					t.Fatalf("%s listed protected Feishu security path %s via %+v", mode, path, e)
				}
			}
			if e.RuleID == "macos.user-caches" && (filepath.Base(e.Path) == "LarkShell" || filepath.Base(e.Path) == "LarkInternational" || filepath.Base(e.Path) == "security") {
				t.Fatalf("%s generic user caches listed Feishu cache: %+v", mode, e)
			}
		}
		for _, path := range want {
			if _, ok := found[path]; !ok {
				t.Fatalf("%s missed regenerable Feishu cache %s: %+v", mode, path, r.Entries)
			}
		}
		var selected []Entry
		for _, e := range r.Entries {
			if e.Removable {
				selected = append(selected, e)
			}
		}
		moved := map[string]bool{}
		report := Recycle(context.Background(), selected, func(path string) error {
			moved[path] = true
			return os.Rename(path, path+".trashed-"+string(mode))
		})
		if report.Moved == 0 {
			t.Fatalf("%s recycled nothing: %+v", mode, report)
		}
		for _, path := range keep {
			if moved[path] {
				t.Fatalf("%s recycled protected path %s", mode, path)
			}
			if _, err := os.Lstat(path); err != nil {
				t.Fatalf("%s parent cleanup removed %s: %v", mode, path, err)
			}
		}
		for _, path := range want {
			if _, err := os.Lstat(path); err == nil {
				t.Fatalf("%s regenerable cache remained: %s", mode, path)
			}
		}
		for _, root := range roots {
			if err := os.MkdirAll(filepath.Join(home, root, "aha"), 0700); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(home, root, "aha", "data"), "aha-cache")
			writeFile(t, filepath.Join(home, root, "iron", "data"), "iron-cache")
		}
		ageTree(t, home)
	}
}
