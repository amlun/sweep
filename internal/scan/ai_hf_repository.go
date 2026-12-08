package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Whole-repository recycling preserves the relative snapshot/blob layout in
// one system Trash operation. Individual shared blobs are never Trash targets.
type hfRepositoryEvidence struct {
	info      os.FileInfo
	digest    [32]byte
	size      int64
	blobBytes int64
	newest    time.Time
	revisions []string
	refs      []string
	paths     []string
	external  bool
}

type hfHubEvidence struct {
	repositories map[string]*hfRepositoryEvidence
	// A target repository remains protected even when its referrer is old.
	borrowed map[string]bool
}

func hfRepositoryName(name string) bool {
	for _, prefix := range []string{"models--", "datasets--", "spaces--"} {
		if strings.HasPrefix(name, prefix) {
			parts := strings.Split(strings.TrimPrefix(name, prefix), "--")
			if len(parts) < 1 || len(parts) > 2 {
				return false
			}
			for _, part := range parts {
				if part == "" || part == "." || part == ".." {
					return false
				}
				for _, c := range part {
					if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
						return false
					}
				}
			}
			return true
		}
	}
	return false
}

// Every known repository is inspected, including datasets and spaces: a model
// cannot be moved if another cache repository links into its blobs. Unknown
// root entries or layouts disable this capability rather than imply no users.
func readHFHubEvidence(ctx context.Context, root string, r *Result) (hfHubEvidence, error) {
	out := hfHubEvidence{repositories: map[string]*hfRepositoryEvidence{}, borrowed: map[string]bool{}}
	rootInfo, err := aiModelRoot(root)
	if err != nil {
		return out, err
	}
	err = eachDir(ctx, root, func(de os.DirEntry) error {
		if err := aiBudget(ctx).take(r); err != nil {
			return err
		}
		path := filepath.Join(root, de.Name())
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if de.Name() == "version.txt" || de.Name() == "CACHEDIR.TAG" {
			if differentDevice(rootInfo, info) {
				return errors.New("Hub 标记文件跨卷")
			}
			_, data, err := readAIModelFile(ctx, path, 4096)
			if err != nil {
				return err
			}
			if de.Name() == "version.txt" && strings.TrimSpace(string(data)) == "1" || de.Name() == "CACHEDIR.TAG" && strings.HasPrefix(string(data), "Signature: 8a477f597d28d172789f06886806bc55") {
				return nil // Root metadata is retained and never included in the candidate.
			}
			return errors.New("Hub 标记文件格式无法确认")
		}
		if !info.IsDir() || differentDevice(rootInfo, info) || securePath(path) != nil {
			return errors.New("Hub 根目录含未知文件、链接或跨卷目录")
		}
		if de.Name() == ".locks" {
			return nil // Not moved; the selected repository's lock scope is checked for occupancy.
		}
		if !hfRepositoryName(de.Name()) {
			return errors.New("Hub 根目录含未识别的共享数据布局")
		}
		evidence, err := readHFRepositoryEvidence(ctx, root, path, info, r, out.borrowed)
		if err != nil {
			return err
		}
		out.repositories[path] = evidence
		return nil
	})
	if err == nil {
		after, statErr := os.Lstat(root)
		if statErr != nil || !unchanged(rootInfo, after) {
			err = errors.New("Hub 存储目录在检查期间变化")
		}
	}
	return out, err
}

func readHFRepositoryEvidence(ctx context.Context, root, repo string, info os.FileInfo, r *Result, borrowed map[string]bool) (*hfRepositoryEvidence, error) {
	out := &hfRepositoryEvidence{info: info, digest: stamp(repo, info), newest: info.ModTime()}
	revisions := map[string]bool{}
	err := walkAIModelMetadata(ctx, repo, 128, r, func(path string, fi os.FileInfo, depth int) (bool, error) {
		rel, err := filepath.Rel(repo, path)
		if err != nil {
			return false, err
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if strings.EqualFold(fi.Name(), ".git") || strings.HasSuffix(fi.Name(), ".incomplete") || strings.HasSuffix(fi.Name(), ".lock") {
			return false, errors.New("模型缓存含仓库数据或未完成下载")
		}
		st := stamp(path, fi)
		for i := range st {
			out.digest[i] ^= st[i]
		}
		if fi.Mode()&os.ModeSymlink == 0 && fi.ModTime().After(out.newest) {
			out.newest = fi.ModTime()
		}
		if fi.Mode().IsRegular() {
			if len(out.paths) >= 4094 {
				return false, errors.New("模型缓存文件过多，保留并由原工具管理")
			}
			out.paths = append(out.paths, path)
			if hasMultipleLinks(fi) {
				return false, errors.New("模型缓存含共享硬链接")
			}
			var overflow bool
			out.size, overflow = addAIBytes(out.size, fi.Size())
			if overflow {
				return false, errors.New("模型缓存容量超限")
			}
		}
		if len(parts) == 1 {
			if !fi.IsDir() || (parts[0] != "blobs" && parts[0] != "snapshots" && parts[0] != "refs" && parts[0] != ".no_exist") {
				return false, errors.New("模型缓存目录布局无法确认")
			}
			return true, nil
		}
		switch parts[0] {
		case "blobs":
			if len(parts) != 2 || !fi.Mode().IsRegular() || !aiRevisionHash(parts[1]) {
				return false, errors.New("模型数据块布局无法确认")
			}
			out.blobBytes, _ = addAIBytes(out.blobBytes, fi.Size())
		case "refs":
			if depth > 17 {
				return false, errors.New("模型 refs 层级超限")
			}
			if fi.IsDir() {
				return true, nil
			}
			_, data, err := readAIModelFile(ctx, path, 256)
			if err != nil || !aiRevisionHash(strings.TrimSpace(string(data))) {
				return false, errors.New("模型 refs 格式无法确认")
			}
			if len(out.refs) >= maxAIReferenceNames {
				return false, errors.New("模型 refs 数量超限")
			}
			out.refs = append(out.refs, strings.TrimSpace(string(data)))
		case "snapshots", ".no_exist":
			if !aiRevisionHash(parts[1]) {
				return false, errors.New("模型版本目录无法确认")
			}
			if len(parts) == 2 {
				if !fi.IsDir() {
					return false, errors.New("模型版本不是独立目录")
				}
				if parts[0] == "snapshots" {
					if len(out.revisions) >= maxAIReferenceNames {
						return false, errors.New("模型版本数量超限")
					}
					out.revisions = append(out.revisions, parts[1])
					revisions[parts[1]] = true
				}
				return true, nil
			}
			if fi.IsDir() {
				return true, nil
			}
			if parts[0] == ".no_exist" {
				if !fi.Mode().IsRegular() || fi.Size() != 0 {
					return false, errors.New("模型缺失文件标记无法确认")
				}
				return false, nil
			}
			if fi.Mode().IsRegular() {
				return false, nil
			}
			if fi.Mode()&os.ModeSymlink == 0 {
				return false, errors.New("模型快照文件类型无法确认")
			}
			target, targetInfo, err := resolveAIModelLink(ctx, root, path)
			if err != nil || !targetInfo.Mode().IsRegular() || hasMultipleLinks(targetInfo) {
				return false, errors.New("模型快照引用无法确认")
			}
			relative, err := filepath.Rel(root, target)
			targetParts := strings.Split(relative, string(filepath.Separator))
			if err != nil || len(targetParts) != 3 || !hfRepositoryName(targetParts[0]) || targetParts[1] != "blobs" || !aiRevisionHash(targetParts[2]) {
				return false, errors.New("模型快照引用了未知共享存储")
			}
			targetRepo := filepath.Join(root, targetParts[0])
			link, err := os.Readlink(path)
			if err != nil {
				return false, err
			}
			if targetRepo != repo {
				borrowed[strings.ToLower(targetRepo)] = true
				out.external = true
			}
			// Only direct relative blob references stay self-contained in Trash.
			// A chain may resolve here while its intermediary stays outside repo.
			expectedLink, err := filepath.Rel(filepath.Dir(path), target)
			if err != nil {
				return false, err
			}
			out.external = out.external || link != expectedLink
		default:
			return false, errors.New("模型缓存含未知内容")
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	for _, revision := range out.refs {
		if !revisions[revision] {
			return nil, errors.New("模型 refs 指向缺失版本")
		}
	}
	slices.Sort(out.revisions)
	return out, nil
}

func (h hfHubEvidence) eligible(repo string, cutoff time.Time) bool {
	e := h.repositories[repo]
	return e != nil && len(e.revisions) > 0 && len(e.refs) == 0 && !e.external && !h.borrowed[strings.ToLower(repo)] && !e.newest.After(cutoff)
}

func (s *aiModelScan) hfWholeRepository(root string, rootInfo os.FileInfo, repo string, hub hfHubEvidence) (bool, error) {
	if !hub.eligible(repo, s.o.Now.AddDate(0, 0, -s.o.CacheDays)) {
		return false, nil
	}
	evidence := hub.repositories[repo]
	model := strings.ReplaceAll(strings.TrimPrefix(filepath.Base(repo), "models--"), "--", "/")
	e := Entry{Root: root, Path: repo, Name: model + " · 全部缓存版本", Category: "本地模型", Directory: true, Size: evidence.size, Modified: evidence.info.ModTime(), State: Complete,
		AI: &AIInfo{Tool: "Hugging Face", Project: model, ModelID: model + "@cache", Kind: AIModel, IncludedIn: root,
			References: &AIModelReferences{Names: slices.Clone(evidence.revisions), ConfirmedBytes: evidence.blobBytes, Complete: true, WholeRepository: true},
			Impact:     "移除该模型的全部本地缓存版本及权重；再次使用需要重新下载", Evidence: "完整缓存目录；无本地 refs 与其他缓存仓库引用"}}
	policy := s.policy("Hugging Face", root, rootInfo, repo, e.AI.ModelID)
	policy.repo, policy.digest, policy.wholeHF = repo, evidence.digest, true
	policy.paths = append(slices.Clone(evidence.paths), filepath.Join(root, ".locks", filepath.Base(repo)))
	err := s.review(e, policy, evidence.info, nil)
	return true, err
}

func (p *aiModelPolicy) hfRepositoryEvidence(ctx context.Context, r *Result) error {
	hub, err := readHFHubEvidence(ctx, p.root, r)
	if err != nil {
		return err
	}
	current := hub.repositories[p.repo]
	if !hub.eligible(p.repo, p.cutoff) || current.digest != p.digest {
		return errors.New("模型缓存版本、引用或数据已变化，请重新扫描")
	}
	return nil
}

// Lock directories stay outside the moved repository. Read them again for each
// occupancy check so a newly created download lock cannot escape scan-time paths.
func hfRepositoryLockPaths(ctx context.Context, root, repo string) ([]string, error) {
	path := filepath.Join(root, ".locks", filepath.Base(repo))
	info, err := aiModelRoot(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rootInfo, err := aiModelRoot(root)
	if err != nil || differentDevice(rootInfo, info) {
		return nil, errors.New("模型下载锁目录跨卷或无法确认")
	}
	paths := []string{path}
	err = walkAIModelMetadata(ctx, path, 1, &Result{}, func(child string, fi os.FileInfo, _ int) (bool, error) {
		if !fi.Mode().IsRegular() || hasMultipleLinks(fi) || fi.Size() != 0 || !strings.HasSuffix(fi.Name(), ".lock") || !aiRevisionHash(strings.TrimSuffix(fi.Name(), ".lock")) || len(paths) >= 4095 {
			return false, errors.New("模型下载锁格式无法确认")
		}
		paths = append(paths, child)
		return false, nil
	})
	return paths, err
}
