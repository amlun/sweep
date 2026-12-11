//go:build darwin

package apps

import (
	"context"
	"os/exec"
	"time"
)

// Running checks executable paths without requesting process control privileges.
func Running(bundle string) (bool, error) {
	return RunningContext(context.Background(), bundle)
}

// RunningContext checks whether an executable inside bundle is running, honoring ctx.
func RunningContext(ctx context.Context, bundle string) (bool, error) {
	output, err := runningProcessSnapshot(ctx)
	if err != nil {
		return false, err
	}
	return hasRunningBundle(output, bundle), nil
}

func runningProcessSnapshot(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	bounded, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(bounded, "/bin/ps", "-ww", "-axo", "comm=")
	cmd.Env = []string{"LC_ALL=C", "PATH=/bin:/usr/bin"}
	output, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(output), nil
}
