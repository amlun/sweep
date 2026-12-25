package scan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCacheReadPermissionFailureRequestsAccess(t *testing.T) {
	fixtures := append([]string(nil), browserCacheFixtures...)
	fixtures = append(fixtures,
		"Library/Containers/com.example.notes/Data/Library/Caches/images",
		"Library/Application Support/Cursor/Cache/Cache_Data",
		"Library/Application Support/Code/Cache/Cache_Data",
		"Library/Application Support/CodeBuddy CN/Cache/Cache_Data",
	)
	for _, rel := range fixtures {
		t.Run(rel, func(t *testing.T) {
			home := testDir(t)
			root := filepath.Join(home, rel)
			writeFile(t, filepath.Join(root, "entry"), "cache")
			ageTree(t, home)
			if err := os.Chmod(root, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Chmod(root, 0700); err != nil {
					t.Error(err)
				}
			})
			if f, err := os.Open(root); err == nil {
				f.Close()
				t.Skip("runner bypasses permissions")
			}
			for _, mode := range []Mode{Smart, Deep} {
				// Application Support editor caches belong to space cleanup.
				if mode == Smart && strings.HasPrefix(rel, "Library/Application Support/") {
					continue
				}
				r := Run(context.Background(), Options{Mode: mode, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}, nil)
				if !r.PermissionDenied || r.Skipped == 0 || len(r.Warnings) == 0 || len(r.Entries) != 0 {
					t.Fatalf("%s permission failure was hidden: %+v", mode, r)
				}
			}
		})
	}
}
