//go:build !darwin

package apps

import (
	"context"
	"errors"
)

func Running(bundle string) (bool, error) {
	return RunningContext(context.Background(), bundle)
}

func RunningContext(ctx context.Context, _ string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return false, errors.New("应用卸载仅支持 macOS")
}

func runningProcessSnapshot(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return "", errors.New("应用运行状态仅支持 macOS")
}
