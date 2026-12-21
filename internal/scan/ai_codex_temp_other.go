//go:build !darwin

package scan

import "context"

func resolveCodexDesktopTempDir(context.Context) string {
	return ""
}
