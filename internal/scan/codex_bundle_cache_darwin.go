//go:build darwin

package scan

import (
	"context"
	"os/exec"
	"strings"
)

func readCodexAppVersionFallback(ctx context.Context, app string) (string, bool) {
	plist := app + "/Contents/Info.plist"
	id, ok := plutilExtract(ctx, plist, "CFBundleIdentifier")
	if !ok || !strings.EqualFold(id, codexBundleCacheID) {
		return "", false
	}
	if version, ok := plutilExtract(ctx, plist, "CFBundleShortVersionString"); ok && version != "" {
		return version, true
	}
	return plutilExtract(ctx, plist, "CFBundleVersion")
}

func plutilExtract(ctx context.Context, plist, key string) (string, bool) {
	cmd := exec.CommandContext(ctx, "/usr/bin/plutil", "-extract", key, "raw", "-o", "-", plist)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	out, err := cmd.Output()
	if err != nil || ctx.Err() != nil {
		return "", false
	}
	value := strings.TrimSpace(string(out))
	return value, value != ""
}
