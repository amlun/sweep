//go:build !darwin

package startup

import (
	"context"
	"errors"
)

func command(context.Context, ...string) ([]byte, error) {
	return nil, errors.New("启动项管理仅支持 macOS")
}
func convert(context.Context, []byte) ([]byte, error) {
	return nil, errors.New("二进制 plist 仅支持 macOS")
}
