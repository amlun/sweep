//go:build darwin

package scan

import (
	"context"
	"os/exec"
	"time"
)

func resolveCodexDesktopTempDir(ctx context.Context) string {
	if err := ctx.Err(); err != nil {
		return ""
	}
	bounded, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(bounded, "/usr/bin/getconf", "DARWIN_USER_TEMP_DIR")
	cmd.Env = []string{"LC_ALL=C", "PATH=/bin:/usr/bin"}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return acceptDarwinUserTempDir(string(out))
}
