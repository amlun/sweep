//go:build darwin

package scan

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func defaultRunningBundles(ctx context.Context) (map[string]struct{}, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	bounded, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(bounded, "/bin/ps", "-ww", "-axo", "comm=")
	cmd.Env = []string{"LC_ALL=C", "PATH=/bin:/usr/bin"}
	return probeBundles(ctx, cmd, bundleIdentifier)
}

var runningBundleIdentifiers bundleIdentifierCache

func bundleIdentifier(ctx context.Context, bundle string) (string, bool) {
	return runningBundleIdentifiers.get(ctx, bundle, readBundleIdentifier)
}

func readBundleIdentifier(ctx context.Context, bundle string) (string, bool) {
	bounded, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()
	return readBundleIdentifierWithFallback(bounded, bundle, readBundleIdentifierPlutil)
}

func readBundleIdentifierPlutil(ctx context.Context, bundle string) (string, bool) {
	plist := bundle + "/Contents/Info.plist"
	cmd := exec.CommandContext(ctx, "/usr/bin/plutil", "-extract", "CFBundleIdentifier", "raw", "-o", "-", plist)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	out, err := cmd.Output()
	if err != nil || ctx.Err() != nil {
		return "", false
	}
	id := strings.TrimSpace(string(out))
	if !looksLikeBundleID(id) {
		return "", false
	}
	return id, true
}

// defaultOpenFiles lists paths held open by the user's processes. Other
// users' descriptors are not visible without privileges either way.
func defaultOpenFiles(ctx context.Context) ([]string, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	bounded, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	args := []string{"-nP", "-w", "-Fn"}
	if uid := os.Getuid(); uid != 0 {
		// Root sees every process; filtering to uid 0 would miss the user's apps.
		args = append(args, "-u", strconv.Itoa(uid))
	}
	cmd := exec.CommandContext(bounded, "/usr/sbin/lsof", args...)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin:/usr/sbin"}
	return probeOpenFiles(ctx, cmd)
}

func defaultProcess(ctx context.Context, names []string) (bool, bool, error) {
	if len(names) == 0 {
		return false, true, nil
	}
	for _, args := range [][]string{{"-x", processAlternatives(names)}, {"-f", processPattern(names)}} {
		if err := ctx.Err(); err != nil {
			return false, false, err
		}
		running, known, err := pgrep(ctx, args...)
		if err != nil || !known {
			return false, false, err
		}
		if running {
			return true, true, nil
		}
	}
	return false, true, nil
}

func pgrep(ctx context.Context, args ...string) (running, known bool, err error) {
	bounded, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(bounded, "/usr/bin/pgrep", args...)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	return probeProcess(ctx, cmd)
}
