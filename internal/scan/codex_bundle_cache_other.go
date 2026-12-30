//go:build !darwin

package scan

import "context"

func readCodexAppVersionFallback(context.Context, string) (string, bool) {
	return "", false
}
