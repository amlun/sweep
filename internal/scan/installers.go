package scan

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/amlun/sweep/internal/rules"
)

const (
	maxInstallerDepth = 8
	maxInstallerNodes = 100000
	maxZIPEntries     = 20000
	maxZIPIndexBytes  = 8 << 20
	maxZIPPayload     = 4 << 30
)

var errNotInstaller = errors.New("压缩包不属于独立安装包")

// Installer discovery never promotes a containing directory to a candidate.
func scanInstallers(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	if _, err := os.Lstat(scope.Root); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err := securePath(scope.Root); err != nil {
		r.warnError(err)
		return nil
	}
	rootInfo, err := os.Stat(scope.Root)
	if err != nil {
		r.warnError(err)
		return nil
	}
	nodes := 0
	var walk func(string, int) error
	walk = func(dir string, depth int) error {
		if err := installerDirectory(dir); err != nil {
			return nil
		}
		o.locate(dir, "检查安装包")
		return eachDir(ctx, dir, func(de os.DirEntry) error {
			nodes++
			if nodes > maxInstallerNodes {
				r.Truncated = true
				return errLimit
			}
			file := filepath.Join(dir, de.Name())
			if strings.HasPrefix(de.Name(), ".") || isCoveredByProtection(file, o.ProtectedPaths) {
				return nil
			}
			fi, err := os.Lstat(file)
			if err != nil {
				r.warnError(err)
				return nil
			}
			if fi.Mode()&os.ModeSymlink != 0 || differentDevice(rootInfo, fi) {
				return nil
			}
			if fi.IsDir() {
				if installerDirectory(file) != nil {
					return nil
				}
				if depth >= maxInstallerDepth {
					r.Truncated = true
					return nil
				}
				if err := walk(file, depth+1); err != nil {
					if ctx.Err() != nil || errors.Is(err, errLimit) {
						return err
					}
					r.warnError(err)
				}
				return nil
			}
			if !fi.Mode().IsRegular() {
				return nil
			}
			if !slices.Contains(scope.Extensions, strings.ToLower(filepath.Ext(file))) {
				return nil
			}
			tick(fi.Size())
			if fi.Size() == 0 || fi.ModTime().After(o.policy.cutoff) {
				return nil
			}
			busy, err := fileBusy(ctx, o.policy, o.openFiles, file)
			if err != nil {
				return err
			}
			if busy {
				return nil
			}
			if err := validateInstaller(ctx, scope.Root, file, fi); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if !errors.Is(err, errNotInstaller) {
					r.warnError(err)
				}
				return nil
			}
			e := withRule(Entry{Path: file, Root: scope.Root, Name: fi.Name(), Category: scope.Category, Size: fi.Size(), Modified: fi.ModTime(), Removable: true, info: fi, fingerprint: stamp(file, fi)}, o.policy)
			e.Note = scope.Reason
			return add(e)
		})
	}
	if err := walk(scope.Root, 0); err != nil {
		if ctx.Err() != nil || errors.Is(err, errLimit) {
			return err
		}
		r.warnError(err)
	}
	return nil
}

func installerDirectory(dir string) error {
	name := filepath.Base(dir)
	if strings.HasPrefix(name, ".") || slices.Contains([]string{".app", ".pkg", ".mpkg", ".bundle", ".framework", ".dmg", ".iso", ".xip", ".zip"}, strings.ToLower(filepath.Ext(name))) {
		return errNotInstaller
	}
	// Source repositories may contain fixtures or release inputs with installer
	// extensions. A Git marker (including a worktree link) keeps that directory.
	if _, err := os.Lstat(filepath.Join(dir, ".git")); !errors.Is(err, os.ErrNotExist) {
		return errNotInstaller
	}
	return nil
}

func validateInstaller(ctx context.Context, root, file string, before os.FileInfo) error {
	if !within(root, file) || before == nil || !before.Mode().IsRegular() {
		return errNotInstaller
	}
	rel, err := filepath.Rel(root, file)
	if err != nil || strings.HasPrefix(filepath.Base(file), ".") || strings.Count(rel, string(filepath.Separator)) > maxInstallerDepth {
		return errNotInstaller
	}
	for dir := filepath.Dir(file); ; dir = filepath.Dir(dir) {
		if err := installerDirectory(dir); err != nil {
			return err
		}
		if dir == root {
			break
		}
	}
	if err := securePath(file); err != nil {
		return err
	}
	ext := strings.ToLower(filepath.Ext(file))
	if ext == ".zip" {
		return validateInstallerZIP(ctx, file, before)
	}
	if !slices.Contains([]string{".dmg", ".pkg", ".mpkg", ".xip", ".iso"}, ext) {
		return errNotInstaller
	}
	return ctx.Err()
}

// Bound metadata reads before archive/zip allocates its directory index. ZIP64
// and oversized archives stay untouched. Payloads are streamed, never extracted.
type installerZIPReader struct {
	ctx    context.Context
	file   *os.File
	budget int64
}

type installerContextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r installerContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func (r *installerZIPReader) ReadAt(p []byte, off int64) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if r.budget >= 0 {
		if int64(len(p)) > r.budget {
			return 0, errors.New("ZIP 目录超过检查上限，已保留")
		}
		r.budget -= int64(len(p))
	}
	return r.file.ReadAt(p, off)
}

func validateInstallerZIP(ctx context.Context, file string, before os.FileInfo) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if !unchanged(before, fi) {
		return errors.New("安装包已变化，请重新扫描")
	}
	r := &installerZIPReader{ctx: ctx, file: f, budget: maxZIPIndexBytes}
	tail := make([]byte, min(fi.Size(), 65535+22))
	if _, err := r.ReadAt(tail, fi.Size()-int64(len(tail))); err != nil {
		return err
	}
	var end []byte
	for i := len(tail) - 22; i >= 0; i-- {
		if bytes.Equal(tail[i:i+4], []byte{'P', 'K', 5, 6}) && i+22+int(binary.LittleEndian.Uint16(tail[i+20:])) == len(tail) {
			end = tail[i:]
			break
		}
	}
	if end == nil {
		return errors.New("无法读取 ZIP 目录，已保留")
	}
	records := binary.LittleEndian.Uint16(end[10:])
	if binary.LittleEndian.Uint32(end[4:]) != 0 || binary.LittleEndian.Uint16(end[8:]) != records || records > maxZIPEntries || binary.LittleEndian.Uint32(end[12:]) > maxZIPIndexBytes/2 || binary.LittleEndian.Uint32(end[16:]) == 0xffffffff {
		return errors.New("ZIP 格式或目录超过检查范围，已保留")
	}
	z, err := zip.NewReader(r, fi.Size())
	if err != nil {
		return err
	}
	if len(z.File) > maxZIPEntries {
		return errors.New("ZIP 文件数量超过检查上限，已保留")
	}
	r.budget = -1
	type appEvidence struct{ plist, executable bool }
	apps := map[string]appEvidence{}
	seen := map[string]bool{}
	installer := false
	var total uint64
	// Classify the entire index first: unrelated user files disqualify a ZIP.
	for _, item := range z.File {
		name := strings.TrimSuffix(item.Name, "/")
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\\x00") || seen[strings.ToLower(name)] || item.Flags&1 != 0 {
			return errNotInstaller
		}
		seen[strings.ToLower(name)] = true
		if item.FileInfo().IsDir() {
			continue
		}
		if !item.Mode().IsRegular() && item.Mode()&os.ModeSymlink == 0 {
			return errNotInstaller
		}
		if item.UncompressedSize64 > maxZIPPayload-total {
			return errors.New("ZIP 展开容量超过检查上限，已保留")
		}
		total += item.UncompressedSize64
		parts := strings.Split(name, "/")
		app := -1
		for i, part := range parts {
			if strings.EqualFold(path.Ext(part), ".app") {
				app = i
				break
			}
		}
		if app >= 0 && app <= 1 {
			key := strings.Join(parts[:app+1], "/")
			e := apps[key]
			rel := strings.Join(parts[app+1:], "/")
			if rel == "Contents/Info.plist" && item.Mode().IsRegular() && item.UncompressedSize64 > 0 {
				e.plist = true
			}
			if strings.HasPrefix(rel, "Contents/MacOS/") && len(parts) == app+4 && item.Mode().IsRegular() && item.UncompressedSize64 > 0 {
				e.executable = true
			}
			apps[key] = e
			continue
		}
		if !item.Mode().IsRegular() {
			return errNotInstaller
		}
		if len(parts) <= 2 && slices.Contains([]string{".dmg", ".pkg", ".mpkg", ".xip", ".iso"}, strings.ToLower(path.Ext(name))) && item.UncompressedSize64 > 0 {
			installer = true
			continue
		}
		if path.Base(name) == ".DS_Store" || strings.HasPrefix(name, "__MACOSX/") && strings.HasPrefix(path.Base(name), "._") {
			continue
		}
		return errNotInstaller
	}
	for _, e := range apps {
		if !e.plist || !e.executable {
			return errNotInstaller
		}
		installer = true
	}
	if !installer {
		return errNotInstaller
	}
	buf := make([]byte, 128<<10)
	for _, item := range z.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		if item.FileInfo().IsDir() {
			continue
		}
		stream, err := item.Open()
		if err != nil {
			return err
		}
		// Reading through EOF checks each entry's CRC, including metadata.
		n, readErr := io.CopyBuffer(io.Discard, installerContextReader{ctx: ctx, r: io.LimitReader(stream, int64(item.UncompressedSize64)+1)}, buf)
		closeErr := stream.Close()
		if readErr != nil {
			return readErr
		}
		if closeErr != nil {
			return closeErr
		}
		if n != int64(item.UncompressedSize64) {
			return errors.New("ZIP 文件长度不符，已保留")
		}
	}
	after, err := f.Stat()
	if err != nil {
		return err
	}
	if !unchanged(before, after) {
		return errors.New("安装包在检查时发生变化，已保留")
	}
	return nil
}
