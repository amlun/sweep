package scan

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/amlun/sweep/internal/rules"
)

const maxObsoleteBytes = 1 << 20

// scanObsoleteExtensions lists only direct child directories that the editor
// itself marked true in extensions/.obsolete. Invalid names are ignored.
func scanObsoleteExtensions(ctx context.Context, scope rules.Cleanup, o Options, r *Result, add func(Entry) error) error {
	if _, err := os.Lstat(scope.Root); os.IsNotExist(err) {
		return nil
	}
	if err := securePath(scope.Root); err != nil {
		r.warnError(err)
		return nil
	}
	names, err := readObsoleteNames(filepath.Join(scope.Root, ".obsolete"))
	if err != nil {
		if !os.IsNotExist(err) {
			r.warnError(err)
		}
		return nil
	}
	if len(names) == 0 {
		return nil
	}
	held, note, err := processHold(ctx, o, scope.Processes)
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(scope.Root, name)
		if err := securePath(path); err != nil {
			r.warnError(err)
			continue
		}
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || IsProtected(path, o.ProtectedPaths) {
			continue
		}
		snap, err := snapshot(ctx, path, nil, 0)
		if err != nil {
			if ctx.Err() != nil {
				return err
			}
			r.warnError(err)
			continue
		}
		if o.policy != nil && snap.newest.After(o.policy.cutoff) {
			continue
		}
		entry := withRule(Entry{Path: path, Root: scope.Root, Name: name, Category: scope.Category, Directory: true, Size: snap.size, Modified: info.ModTime(), Removable: !held, info: info, fingerprint: snap.fingerprint}, o.policy)
		if held {
			entry.Note = note
		}
		if err := add(entry); err != nil {
			return err
		}
	}
	return nil
}

func readObsoleteNames(path string) ([]string, error) {
	if err := securePath(path); err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxObsoleteBytes {
		return nil, os.ErrInvalid
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !unchanged(info, opened) {
		return nil, errors.New("扩展过时清单读取期间已变化")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxObsoleteBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxObsoleteBytes {
		return nil, os.ErrInvalid
	}
	after, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !unchanged(info, after) {
		return nil, errors.New("扩展过时清单读取期间已变化")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	var raw map[string]json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, os.ErrInvalid
	}
	names := make([]string, 0, len(raw))
	for key, value := range raw {
		if strings.TrimSpace(string(value)) != "true" || !oneDirectoryName(key) {
			continue
		}
		names = append(names, key)
	}
	slices.Sort(names)
	return names, nil
}

// validateObsoleteExtension checks the editor's current decision. The manifest
// lies beside the extension directory and is not part of its tree snapshot.
func validateObsoleteExtension(ctx context.Context, root, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if filepath.Dir(path) != root || !oneDirectoryName(filepath.Base(path)) {
		return errors.New("扩展路径已不符合规则，请重新扫描")
	}
	names, err := readObsoleteNames(filepath.Join(root, ".obsolete"))
	if err != nil {
		return errors.New("无法确认扩展仍已过时，已保留，请重新扫描：" + err.Error())
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !slices.Contains(names, filepath.Base(path)) {
		return errors.New("扩展已不再标记为过时，已保留，请重新扫描")
	}
	return nil
}

func oneDirectoryName(name string) bool {
	if name == "" || name == "." || name == ".." || name == ".obsolete" {
		return false
	}
	return filepath.Base(name) == name && !strings.ContainsAny(name, `/\`)
}
