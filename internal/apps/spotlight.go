package apps

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	spotlightTimeout   = 2 * time.Second
	maxSpotlightOutput = 8 << 20
)

// spotlightSearch is replaceable in package tests so completeness handling
// can be exercised without a macOS metadata server.
var spotlightSearch = mdfindBundlePaths

// installedBundleIDsWithSearch builds an ownership index from Spotlight. A
// successful probe is required before accepting an empty or partial result;
// otherwise a disabled or incomplete index could make user data look orphaned.
func installedBundleIDsWithSearch(ctx context.Context, search func(context.Context, string) ([]string, error)) (map[string]struct{}, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	probe, err := search(ctx, "kMDItemContentType == 'com.apple.application-bundle' && kMDItemCFBundleIdentifier == 'com.apple.finder'")
	if err != nil {
		return nil, fmt.Errorf("Spotlight 探针失败：%w", err)
	}
	if len(probe) == 0 {
		return nil, errors.New("Spotlight 索引不完整：未找到系统应用探针")
	}
	paths, err := search(ctx, "kMDItemContentType == 'com.apple.application-bundle' && kMDItemCFBundleIdentifier != ''")
	if err != nil {
		return nil, fmt.Errorf("Spotlight 应用索引失败：%w", err)
	}
	if len(paths) == 0 {
		return nil, errors.New("Spotlight 索引不完整：应用结果为空")
	}
	ids := make(map[string]struct{}, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path || !strings.EqualFold(filepath.Ext(path), ".app") {
			return nil, errors.New("Spotlight 索引不完整：包含无效应用路径")
		}
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		m, err := readMetadata(ctx, path)
		if err != nil {
			return nil, fmt.Errorf("无法读取 Spotlight 应用元数据：%s：%w", path, err)
		}
		ids[m.ID] = struct{}{}
	}
	if _, ok := ids["com.apple.finder"]; !ok {
		return nil, errors.New("Spotlight 索引不完整：应用结果缺少系统探针")
	}
	return ids, nil
}

// mdfindBundlePaths runs a bounded, cancelable Spotlight query. The output is
// NUL-delimited so valid paths containing whitespace remain unambiguous.
func mdfindBundlePaths(ctx context.Context, query string) ([]string, error) {
	if runtime.GOOS != "darwin" {
		return nil, errors.New("Spotlight 应用索引仅支持 macOS")
	}
	bounded, cancel := context.WithTimeout(ctx, spotlightTimeout)
	defer cancel()
	cmd := exec.CommandContext(bounded, "/usr/bin/mdfind", "-0", query)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	output := &spotlightBuffer{}
	cmd.Stdout = output
	if err := cmd.Run(); err != nil {
		if output.tooLarge {
			return nil, errors.New("Spotlight 输出超过上限")
		}
		if bounded.Err() != nil {
			return nil, bounded.Err()
		}
		return nil, err
	}
	if output.tooLarge {
		return nil, errors.New("Spotlight 输出超过上限")
	}
	data := output.Bytes()
	if len(data) == 0 {
		return nil, nil
	}
	parts := bytes.Split(data, []byte{0})
	paths := make([]string, 0, len(parts))
	for _, part := range parts {
		if len(part) == 0 {
			continue
		}
		paths = append(paths, string(part))
	}
	return paths, nil
}

type spotlightBuffer struct {
	bytes.Buffer
	tooLarge bool
}

func (b *spotlightBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > maxSpotlightOutput {
		b.tooLarge = true
		return 0, errors.New("Spotlight output limit exceeded")
	}
	return b.Buffer.Write(p)
}
