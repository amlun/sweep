package apps

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/amlun/sweep/internal/scan"
)

// StartupIconIndex is positive ownership evidence only. It is built off-thread
// once per startup scan; partial discovery still supplies usable icon matches.
func StartupIconIndex(ctx context.Context, home string) map[string]string {
	paths, _ := mdfindBundlePaths(ctx, "kMDItemContentType == 'com.apple.application-bundle' && kMDItemCFBundleIdentifier != ''")
	_ = scan.WalkApplications(ctx, []string{"/Applications", filepath.Join(home, "Applications"), "/System/Applications"}, func(_, path string) error {
		if len(paths) < 20000 {
			paths = append(paths, path)
		}
		return ctx.Err()
	})
	out := map[string]string{}
	for i, path := range paths {
		if i >= 20000 || ctx.Err() != nil {
			break
		}
		if m, err := readMetadata(ctx, path); err == nil {
			id := strings.ToLower(m.ID)
			if out[id] == "" {
				out[id] = path
			}
		}
	}
	return out
}
