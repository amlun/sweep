package scan

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const maxAIModelParseBytes = 64 << 20

const maxAIReferenceNames = 64
const maxAIReferenceNameBytes = 8 << 10

var ggufShardName = regexp.MustCompile(`(?i)-[0-9]{5}-of-[0-9]{5}\.gguf$`)

type aiModelScan struct {
	ctx       context.Context
	o         Options
	r         *Result
	add       func(Entry) error
	parsed    int64
	processes map[string]error
	openFiles *openFileLookup
}

type aiModelPolicy struct {
	tool, root, path, modelID, repo, revision string
	rootInfo                                  os.FileInfo
	digest                                    [32]byte
	cutoff                                    time.Time
	protected                                 []string
	process                                   func(context.Context, []string) (bool, bool, error)
	openFile                                  func(context.Context, string) (bool, bool, error)
	paths                                     []string
	wholeHF                                   bool
}

type hfSnapshotInfo struct {
	digest         [32]byte
	newest         time.Time
	referencedSize int64
	paths          []string
}

type lmModelLayout struct {
	linked bool
	issues map[string]string
}

// Model inventory parents retain the complete tool size. Explicit management
// children are single-path Trash targets and never authorize deleting blobs.
func scanAIModels(ctx context.Context, o Options, paths map[string]string, r *Result, tick func(int64), add func(Entry) error) error {
	ctx = withAIMeasureBudget(ctx)
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	if o.CacheDays < 1 {
		o.CacheDays = 7
	}
	s := &aiModelScan{ctx: ctx, o: o, r: r, add: add, processes: map[string]error{}, openFiles: &openFileLookup{maxAge: 2 * time.Second}}
	if err := s.huggingFace(paths["huggingface"]); err != nil {
		return err
	}
	if err := s.lmStudio(paths["lmstudio"]); err != nil {
		return err
	}
	return s.ollama(paths["ollama"])
}

func aiModelRoot(path string) (os.FileInfo, error) {
	if path == "" {
		return nil, os.ErrNotExist
	}
	if err := securePath(path); err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("模型存储位置不是目录")
	}
	return info, nil
}

func (s *aiModelScan) huggingFace(root string) error {
	rootInfo, err := aiModelRoot(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		s.r.warnError(err)
		return nil
	}
	hub, hubErr := readHFHubEvidence(s.ctx, root, s.r)
	if errors.Is(hubErr, errAIMeasureBudget) || s.ctx.Err() != nil {
		return hubErr
	}
	err = eachDir(s.ctx, root, func(de os.DirEntry) error {
		if err := aiBudget(s.ctx).take(s.r); err != nil {
			return err
		}
		if !de.IsDir() || !strings.HasPrefix(de.Name(), "models--") {
			return nil
		}
		repo := filepath.Join(root, de.Name())
		info, err := os.Lstat(repo)
		if err != nil || !info.IsDir() || differentDevice(rootInfo, info) || securePath(repo) != nil {
			return nil
		}
		if hubErr == nil {
			if handled, err := s.hfWholeRepository(root, rootInfo, repo, hub); handled || err != nil {
				return err
			}
		}
		snapshots := filepath.Join(repo, "snapshots")
		if _, err := aiModelRoot(snapshots); errors.Is(err, os.ErrNotExist) {
			return nil
		} else if err != nil {
			s.r.warnError(err)
			return nil
		}
		return s.hfSnapshots(root, rootInfo, repo, snapshots)
	})
	return s.localError(err)
}

func (s *aiModelScan) hfSnapshots(root string, rootInfo os.FileInfo, repo, snapshots string) error {
	err := eachDir(s.ctx, snapshots, func(de os.DirEntry) error {
		if err := aiBudget(s.ctx).take(s.r); err != nil {
			return err
		}
		if !de.IsDir() || !aiRevisionHash(de.Name()) {
			return nil
		}
		path := filepath.Join(snapshots, de.Name())
		info, err := os.Lstat(path)
		if err != nil || differentDevice(rootInfo, info) || securePath(path) != nil {
			return nil
		}
		model := strings.ReplaceAll(strings.TrimPrefix(filepath.Base(repo), "models--"), "--", "/")
		e := Entry{Root: root, Path: path, Name: model + " / " + de.Name()[:12], Category: "本地模型", Directory: true, Modified: info.ModTime(), State: Complete,
			AI: &AIInfo{Tool: "Hugging Face", Project: model, ModelID: model + "@" + de.Name(), Kind: AIModel, IncludedIn: root,
				References: &AIModelReferences{Shared: true},
				Impact:     "移除该版本的本地快照入口；再次使用需要重新解析版本", Evidence: "Hugging Face models 仓库与 snapshot revision"}}
		measured, measureErr := measureAIEntry(s.ctx, e, s.o, s.r, func(int64) {})
		e = measured
		if s.ctx.Err() != nil {
			return s.ctx.Err()
		}
		if measureErr != nil || e.State != Complete {
			if err := s.add(e); err != nil {
				return err
			}
			return s.localError(measureErr)
		}
		layout, err := readHFSnapshot(s.ctx, root, repo, path, s.r)
		e.AI.References.ConfirmedBytes = layout.referencedSize
		if err != nil {
			e.Note = "快照引用无法完整确认，已保留"
			if addErr := s.add(e); addErr != nil {
				return addErr
			}
			return s.localError(err)
		}
		e.AI.Evidence = fmt.Sprintf("快照独立文件 %d 字节；引用模型数据 %d 字节；版本 %s", e.Size, layout.referencedSize, de.Name())
		policy := s.policy("Hugging Face", root, rootInfo, path, e.AI.ModelID)
		policy.repo, policy.revision, policy.digest = repo, de.Name(), layout.digest
		policy.paths = append(layout.paths, filepath.Join(root, ".locks", filepath.Base(repo)))
		hold := policy.hfEvidence(s.ctx, s.r, e.AI.References)
		if errors.Is(hold, errAIMeasureBudget) {
			e.Note = "模型引用复核达到上限，已保留"
			if err := s.add(e); err != nil {
				return err
			}
			return hold
		}
		return s.review(e, policy, info, hold)
	})
	return s.localError(err)
}

func (s *aiModelScan) lmStudio(root string) error {
	rootInfo, err := aiModelRoot(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		s.r.warnError(err)
		return nil
	}
	var candidates []string
	err = walkAIModelMetadata(s.ctx, root, 8, s.r, func(path string, info os.FileInfo, depth int) (bool, error) {
		if depth == 3 && info.Mode().IsRegular() && strings.EqualFold(filepath.Ext(path), ".gguf") {
			candidates = append(candidates, path)
		}
		return info.IsDir(), nil
	})
	if err != nil {
		return s.localError(err)
	}
	layout, err := readLMModelLayout(s.ctx, root, s.r)
	if err != nil {
		return s.localError(err)
	}
	for _, path := range candidates {
		info, err := os.Lstat(path)
		if err != nil {
			s.r.warnError(err)
			continue
		}
		relative, _ := filepath.Rel(root, path)
		model := filepath.ToSlash(filepath.Dir(relative))
		e := Entry{Root: root, Path: path, Name: filepath.Base(path), Category: "本地模型", Modified: info.ModTime(), Size: info.Size(), State: Complete,
			AI: &AIInfo{Tool: "LM Studio", Project: model, ModelID: filepath.ToSlash(relative), Kind: AIModel, IncludedIn: root,
				Impact: "移除该 GGUF 模型文件；再次使用需要重新下载或导入", Evidence: "LM Studio publisher/model/file.gguf 目录结构"}}
		e.Allocated, e.AllocatedKnown = fileAllocation(info)
		policy := s.policy("LM Studio", root, rootInfo, path, e.AI.ModelID)
		policy.paths = []string{path, filepath.Dir(path)}
		var hold error
		if reason := layout.reason(path); reason != "" {
			hold = errors.New(reason)
		} else if hasMultipleLinks(info) {
			hold = errors.New("模型文件共享或无法确认，已保留")
		} else if ggufShardName.MatchString(filepath.Base(path)) || strings.HasPrefix(strings.ToLower(filepath.Base(path)), "mmproj-") || strings.HasPrefix(strings.ToLower(filepath.Base(path)), "mtp-") {
			hold = errors.New("模型为分片或伴随模块，保留并由 LM Studio 管理")
		} else if s.parsed > maxAIModelParseBytes-maxGGUFHeaderBytes {
			hold = errors.New("模型格式检查已达字节上限，已保留")
			s.r.Truncated = true
		} else {
			var summary ggufSummary
			summary, _, hold = readGGUF(s.ctx, path)
			s.parsed += summary.bytes
			policy.digest = summary.digest
		}
		if errors.Is(hold, errAIMeasureBudget) {
			return hold
		}
		if err := s.review(e, policy, info, hold); err != nil {
			return err
		}
	}
	return nil
}

func (s *aiModelScan) policy(tool, root string, rootInfo os.FileInfo, path, modelID string) *aiModelPolicy {
	return &aiModelPolicy{tool: tool, root: root, rootInfo: rootInfo, path: path, modelID: modelID,
		cutoff: s.o.Now.AddDate(0, 0, -s.o.CacheDays), protected: slices.Clone(s.o.ProtectedPaths), process: s.o.Process, openFile: s.o.OpenFile}
}

func (s *aiModelScan) review(e Entry, policy *aiModelPolicy, info os.FileInfo, hold error) error {
	if s.ctx.Err() != nil {
		return s.ctx.Err()
	}
	if hold == nil && IsProtected(e.Path, policy.protected) {
		hold = errors.New("模型已受保护")
	}
	if hold == nil && info.ModTime().After(policy.cutoff) {
		hold = errors.New("模型近期有修改，已保留")
	}
	if hold == nil {
		var found bool
		hold, found = s.processes[policy.tool]
		if !found {
			hold = policy.owner(s.ctx)
			s.processes[policy.tool] = hold
		}
	}
	if hold == nil {
		hold = policy.busy(s.ctx, s.openFiles)
	}
	if hold != nil {
		e.Note = hold.Error()
		if err := s.add(e); err != nil {
			return err
		}
		if errors.Is(hold, errAIMeasureBudget) {
			s.r.Truncated = true
			return hold
		}
		return nil
	}
	captured, err := Capture(s.ctx, e.Root, e.Path, e.Category)
	if err != nil || !unchanged(info, captured.info) || captured.Size != e.Size || policy.wholeHF && captured.fingerprint != policy.digest {
		e.Note = "模型在准备期间变化，已保留"
		return s.add(e)
	}
	captured.Name, captured.AI, captured.State = e.Name, e.AI, Complete
	captured.Allocated, captured.AllocatedKnown = e.Allocated, e.AllocatedKnown
	captured.Note = "已核对模型格式与引用 · 超过保护期限"
	captured.AI.Action = AIActionModel
	captured.aiPolicy = policy
	return s.add(captured)
}

func (s *aiModelScan) localError(err error) error {
	if err == nil || errors.Is(err, errLimit) || errors.Is(err, errAIMeasureBudget) || s.ctx.Err() != nil {
		return err
	}
	s.r.warnError(err)
	return nil
}

func (p *aiModelPolicy) validate(ctx context.Context, e Entry) error {
	if e.Path != p.path || e.Root != p.root || e.AI == nil || e.AI.Kind != AIModel || e.AI.Action != AIActionModel || e.AI.ModelID != p.modelID {
		return errors.New("模型归属已变化，请重新扫描")
	}
	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	bounded = context.WithValue(bounded, aiMeasureBudgetKey{}, &aiMeasureBudget{})
	current, err := aiModelRoot(p.root)
	if err != nil || !os.SameFile(p.rootInfo, current) {
		return errors.New("模型存储位置已变化，请重新扫描")
	}
	if IsProtected(p.path, p.protected) {
		return errors.New("模型已受保护")
	}
	if info, err := os.Lstat(p.path); err != nil || info.ModTime().After(p.cutoff) {
		return errors.New("模型近期有修改或已变化，请重新扫描")
	}
	if p.tool == "Hugging Face" {
		if p.wholeHF {
			err = p.hfRepositoryEvidence(bounded, &Result{})
		} else {
			err = p.hfEvidence(bounded, &Result{}, nil)
		}
	} else {
		err = p.lmEvidence(bounded, &Result{})
	}
	if err != nil {
		return err
	}
	if err := p.owner(bounded); err != nil {
		return err
	}
	return p.busy(bounded, nil)
}

func (p *aiModelPolicy) owner(ctx context.Context) error {
	names := []string{"hf", "huggingface-cli"}
	if p.tool == "LM Studio" {
		names = []string{"LM Studio", "llmster", "lms", "llama-server"}
	}
	held, note, err := processHold(ctx, Options{Process: p.process}, names)
	if err != nil {
		return err
	}
	if held {
		return errors.New(note)
	}
	return nil
}

func (p *aiModelPolicy) busy(ctx context.Context, lookup *openFileLookup) error {
	if lookup == nil {
		lookup = &openFileLookup{}
	}
	paths := append([]string{p.path}, p.paths...)
	if p.wholeHF {
		locks, err := hfRepositoryLockPaths(ctx, p.root, p.repo)
		if err != nil {
			return err
		}
		paths = append(paths, locks...)
	}
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		if IsProtected(path, p.protected) {
			return errors.New("模型或引用数据已受保护")
		}
		busy, err := fileBusy(ctx, &cleanupPolicy{openFile: p.openFile}, lookup, path)
		if err != nil {
			return err
		}
		if busy {
			return errors.New("模型数据仍在使用或无法确认，已保留")
		}
	}
	return nil
}

func (p *aiModelPolicy) hfEvidence(ctx context.Context, r *Result, review *AIModelReferences) error {
	refs, err := readHFRefNames(ctx, p.repo, r)
	if review != nil {
		review.Names = refs[p.revision]
		review.Complete = err == nil
	}
	if err != nil {
		return fmt.Errorf("模型版本引用无法确认，已保留：%w", err)
	}
	if len(refs[p.revision]) > 0 {
		return errors.New("模型版本仍被 refs 引用，已保留")
	}
	layout, err := readHFSnapshot(ctx, p.root, p.repo, p.path, r)
	if err != nil {
		if review != nil {
			review.Complete = false
		}
		return err
	}
	if layout.digest != p.digest {
		if review != nil {
			review.Complete = false
		}
		return errors.New("模型快照引用已变化或无法确认，请重新扫描")
	}
	if layout.newest.After(p.cutoff) {
		return errors.New("模型快照或引用数据近期有修改，已保留")
	}
	return nil
}

func (p *aiModelPolicy) lmEvidence(ctx context.Context, r *Result) error {
	name := strings.ToLower(filepath.Base(p.path))
	if ggufShardName.MatchString(name) || strings.HasPrefix(name, "mmproj-") || strings.HasPrefix(name, "mtp-") {
		return errors.New("模型为分片或伴随模块，保留并由 LM Studio 管理")
	}
	info, err := os.Lstat(p.path)
	if err != nil || hasMultipleLinks(info) {
		return errors.New("模型文件共享或无法确认，已保留")
	}
	layout, err := readLMModelLayout(ctx, p.root, r)
	if err != nil {
		return err
	}
	if reason := layout.reason(p.path); reason != "" {
		return errors.New(reason)
	}
	if p.digest != ([32]byte{}) {
		summary, _, err := readGGUF(ctx, p.path)
		if err != nil || summary.digest != p.digest {
			return errGGUFFormat
		}
	}
	return nil
}

func (layout lmModelLayout) reason(path string) string {
	if layout.linked {
		return "模型目录存在链接引用，保留并由 LM Studio 管理"
	}
	return layout.issues[filepath.Dir(path)]
}

func readLMModelLayout(ctx context.Context, root string, r *Result) (lmModelLayout, error) {
	layout := lmModelLayout{issues: map[string]string{}}
	err := walkAIModelMetadata(ctx, root, 8, r, func(path string, info os.FileInfo, depth int) (bool, error) {
		if info.Mode()&os.ModeSymlink != 0 {
			layout.linked = true
			return false, nil
		}
		name := strings.ToLower(info.Name())
		if name == "model.yaml" || name == "model.yml" || name == "model.json" {
			layout.issues[filepath.Dir(path)] = "模型有关联配置，保留并由 LM Studio 管理"
		}
		if strings.HasSuffix(name, ".part") || strings.HasSuffix(name, ".partial") || strings.HasSuffix(name, ".download") || strings.HasSuffix(name, ".incomplete") {
			layout.issues[filepath.Dir(path)] = "模型目录存在未完成下载，已保留"
		}
		return info.IsDir(), nil
	})
	return layout, err
}

func aiRevisionHash(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	for _, r := range value {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

func readHFRefs(ctx context.Context, repo string, r *Result) (map[string]bool, error) {
	names, err := readHFRefNames(ctx, repo, r)
	refs := map[string]bool{}
	for revision := range names {
		refs[revision] = true
	}
	return refs, err
}

func readHFRefNames(ctx context.Context, repo string, r *Result) (map[string][]string, error) {
	refs := map[string][]string{}
	if err := ctx.Err(); err != nil {
		return refs, err
	}
	root := filepath.Join(repo, "refs")
	if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
		return refs, nil
	}
	repoInfo, err := aiModelRoot(repo)
	if err != nil {
		return refs, err
	}
	refsInfo, err := aiModelRoot(root)
	if err != nil || differentDevice(repoInfo, refsInfo) {
		return refs, errors.New("版本引用目录跨卷或无法确认")
	}
	count, nameBytes := 0, 0
	err = walkAIModelMetadata(ctx, root, 16, r, func(path string, info os.FileInfo, depth int) (bool, error) {
		if info.IsDir() {
			return true, nil
		}
		_, data, err := readAIModelFile(ctx, path, 256)
		if err != nil {
			return false, err
		}
		revision := strings.TrimSpace(string(data))
		if !aiRevisionHash(revision) {
			return false, errors.New("版本引用格式无法确认")
		}
		snapshotInfo, err := aiModelRoot(filepath.Join(repo, "snapshots", revision))
		if err != nil || differentDevice(repoInfo, snapshotInfo) {
			return false, errors.New("版本引用的本地快照缺失或无法确认")
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return false, err
		}
		if count >= maxAIReferenceNames || len(name) > maxAIReferenceNameBytes-nameBytes {
			return false, errors.New("模型版本引用名称达到展示上限，未完整确认")
		}
		count++
		nameBytes += len(name)
		refs[revision] = append(refs[revision], filepath.ToSlash(name))
		return false, nil
	})
	for _, names := range refs {
		slices.Sort(names)
	}
	return refs, err
}

func readHFSnapshot(ctx context.Context, root, repo, path string, r *Result) (hfSnapshotInfo, error) {
	var summary hfSnapshotInfo
	seen := map[string]bool{}
	err := walkAIModelMetadata(ctx, path, 128, r, func(child string, info os.FileInfo, depth int) (bool, error) {
		if strings.EqualFold(info.Name(), ".git") {
			return false, errors.New("模型快照含 Git 仓库数据，已保留")
		}
		childStamp := stamp(child, info)
		for i, b := range childStamp {
			summary.digest[i] ^= b
		}
		if info.Mode()&os.ModeSymlink == 0 && info.ModTime().After(summary.newest) {
			summary.newest = info.ModTime()
		}
		if info.IsDir() {
			return true, nil
		}
		if strings.HasSuffix(info.Name(), ".incomplete") || strings.HasSuffix(info.Name(), ".lock") || harmlessSpecial(info.Mode()) {
			return false, errors.New("快照含未完成或特殊内容")
		}
		if info.Mode().IsRegular() {
			if hasMultipleLinks(info) {
				return false, errors.New("快照含共享硬链接")
			}
			return false, nil
		}
		if info.Mode()&os.ModeSymlink == 0 {
			return false, errors.New("快照文件类型无法确认")
		}
		target, targetInfo, err := resolveAIModelLink(ctx, root, child)
		if err != nil || !targetInfo.Mode().IsRegular() || !(within(filepath.Join(repo, "blobs"), target) || within(filepath.Join(root, "blobs"), target)) {
			return false, errors.New("快照链接超出已识别模型数据范围")
		}
		if targetInfo.ModTime().After(summary.newest) {
			summary.newest = targetInfo.ModTime()
		}
		if len(summary.paths) >= 4094 {
			return false, errors.New("模型快照引用过多，保留并由原工具管理")
		}
		summary.paths = append(summary.paths, child)
		if !seen[target] {
			seen[target] = true
			targetStamp := stamp(target, targetInfo)
			for i, b := range targetStamp {
				summary.digest[i] ^= b
			}
			summary.paths = append(summary.paths, target)
			summary.referencedSize, _ = addAIBytes(summary.referencedSize, targetInfo.Size())
		}
		return false, nil
	})
	slices.Sort(summary.paths)
	return summary, err
}

func resolveAIModelLink(ctx context.Context, root, path string) (string, os.FileInfo, error) {
	for range 8 {
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		if !within(root, path) {
			return "", nil, errors.New("模型链接越界")
		}
		if err := securePath(filepath.Dir(path)); err != nil {
			return "", nil, err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return "", nil, err
		}
		rootInfo, err := os.Lstat(root)
		if err != nil || differentDevice(rootInfo, info) {
			return "", nil, errors.New("模型链接跨卷，已保留")
		}
		if info.Mode()&os.ModeSymlink == 0 {
			return path, info, nil
		}
		target, err := os.Readlink(path)
		if err != nil {
			return "", nil, err
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		path = filepath.Clean(target)
	}
	return "", nil, errors.New("模型链接链过长")
}

func walkAIModelMetadata(ctx context.Context, root string, maxDepth int, r *Result, visit func(string, os.FileInfo, int) (bool, error)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	device, err := aiModelRoot(root)
	if err != nil {
		return err
	}
	var walk func(string, os.FileInfo, int) error
	walk = func(dir string, before os.FileInfo, depth int) error {
		if depth >= maxDepth {
			return errors.New("模型元数据目录层级超限，已保留")
		}
		err := eachDir(ctx, dir, func(de os.DirEntry) error {
			if err := aiBudget(ctx).take(r); err != nil {
				return err
			}
			path := filepath.Join(dir, de.Name())
			info, err := os.Lstat(path)
			if err != nil {
				return err
			}
			if differentDevice(device, info) {
				return errors.New("模型元数据跨卷，已保留")
			}
			descend, err := visit(path, info, depth+1)
			if err != nil || !descend || !info.IsDir() {
				return err
			}
			return walk(path, info, depth+1)
		})
		if err != nil {
			return err
		}
		after, err := os.Lstat(dir)
		if err != nil || !unchanged(before, after) {
			return errors.New("模型元数据在读取期间变化，已保留")
		}
		return nil
	}
	return walk(root, device, 0)
}

func readAIModelFile(ctx context.Context, path string, maxBytes int64) (os.FileInfo, []byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := securePath(path); err != nil {
		return nil, nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxBytes {
		return nil, nil, errors.New("模型元数据格式或大小无法确认")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !unchanged(info, opened) {
		return nil, nil, errors.New("模型元数据已变化")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || int64(len(data)) > maxBytes {
		return nil, nil, errors.New("模型元数据无法完整读取")
	}
	after, err := f.Stat()
	if err != nil || !unchanged(opened, after) {
		return nil, nil, errors.New("模型元数据读取期间变化")
	}
	return info, data, nil
}
