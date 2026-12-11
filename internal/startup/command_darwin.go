package startup

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"time"
)

type limitedBuffer struct{ bytes.Buffer }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > maxBytes {
		return 0, errors.New("系统命令输出过大")
	}
	return b.Buffer.Write(p)
}
func run(ctx context.Context, input []byte, path string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	cmd.Stdin = bytes.NewReader(input)
	out := &limitedBuffer{}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
func command(ctx context.Context, args ...string) ([]byte, error) {
	return run(ctx, nil, "/bin/launchctl", args...)
}
func convert(ctx context.Context, data []byte) ([]byte, error) {
	return run(ctx, data, "/usr/bin/plutil", "-convert", "xml1", "-o", "-", "-")
}
