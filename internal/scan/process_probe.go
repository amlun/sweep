package scan

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
)

// Failed commands are hard errors. Only successful probes can return
// incomplete observations, such as unresolved application metadata.
func probeBundles(ctx context.Context, cmd *exec.Cmd, read func(context.Context, string) (string, bool)) (map[string]struct{}, bool, error) {
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	if err != nil {
		return nil, false, err
	}
	ids, known := runningBundleIDs(ctx, strings.Split(string(out), "\n"), read)
	return ids, known, ctx.Err()
}

// maxOpenFileList bounds lsof output; a typical session lists ~1.2 MB.
const maxOpenFileList = 32 << 20

type boundedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.limit {
		return 0, errors.New("output exceeds limit")
	}
	return b.Buffer.Write(p)
}

func probeOpenFiles(ctx context.Context, cmd *exec.Cmd) ([]string, bool, error) {
	out := &boundedBuffer{limit: maxOpenFileList}
	cmd.Stdout = out
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	if err != nil {
		return nil, false, err
	}
	return parseOpenFiles(out.String()), true, nil
}

func probeProcess(ctx context.Context, cmd *exec.Cmd) (bool, bool, error) {
	err := cmd.Run()
	if ctx.Err() != nil {
		return false, false, ctx.Err()
	}
	if err == nil {
		return true, true, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, true, nil
	}
	return false, false, err
}
