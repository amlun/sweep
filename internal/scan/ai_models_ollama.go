package scan

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type aiOllamaLayer struct {
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

type aiOllamaManifest struct {
	SchemaVersion int                `json:"schemaVersion"`
	MediaType     string             `json:"mediaType"`
	Digest        string             `json:"digest"`
	Config        aiOllamaLayer      `json:"config"`
	Layers        []aiOllamaLayer    `json:"layers"`
	Manifests     []aiOllamaManifest `json:"manifests"`
}

// Ollama manifests can share layers and reference other manifests. Their
// inventory is intentionally read-only, including apparently unreferenced
// blobs, so a single-path recycle cannot break the reference graph.
func (s *aiModelScan) ollama(root string) error {
	if _, err := aiModelRoot(root); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		s.r.warnError(err)
		return nil
	}
	for _, directory := range []string{"manifests", "manifests-v2"} {
		manifestRoot := filepath.Join(root, directory)
		if _, err := os.Lstat(manifestRoot); errors.Is(err, os.ErrNotExist) {
			continue
		}
		err := walkAIModelMetadata(s.ctx, manifestRoot, 5, s.r, func(path string, info os.FileInfo, depth int) (bool, error) {
			if info.IsDir() {
				return true, nil
			}
			if depth != 4 || !info.Mode().IsRegular() {
				return false, nil
			}
			relative, _ := filepath.Rel(manifestRoot, path)
			model := filepath.ToSlash(relative)
			e := Entry{Root: root, Path: path, Name: model, Category: "本地模型", Size: info.Size(), Modified: info.ModTime(), State: Complete,
				AI: &AIInfo{Tool: "Ollama", Project: filepath.ToSlash(filepath.Dir(relative)), ModelID: model, Kind: AIModel, IncludedIn: root,
					Impact: "模型数据块可能由多个版本共享，请在 Ollama 中管理模型", Evidence: "Ollama manifest 模型名称与 config/layer 引用"}}
			e.Allocated, e.AllocatedKnown = fileAllocation(info)
			if s.parsed > maxAIModelParseBytes-(1<<20) {
				e.Note = "模型清单解析已达字节上限，保留只读盘点"
				s.r.Truncated = true
				return false, s.add(e)
			}
			_, data, err := readAIModelFile(s.ctx, path, 1<<20)
			s.parsed += int64(len(data))
			var manifest aiOllamaManifest
			if err != nil || json.Unmarshal(data, &manifest) != nil {
				e.Note = "模型清单格式无法确认，保留只读盘点"
				return false, s.add(e)
			}
			layers := map[string]bool{}
			var referenced int64
			var referencedLayers int
			var incomplete bool
			var visit func(aiOllamaManifest, int)
			visit = func(current aiOllamaManifest, depth int) {
				if depth > 8 {
					incomplete = true
					return
				}
				if current.Digest != "" {
					incomplete = true // Manifest blobs need a full graph resolver.
				}
				for _, layer := range append(current.Layers, current.Config) {
					if layer.Digest == "" {
						continue
					}
					if !strings.HasPrefix(layer.Digest, "sha256:") || !aiSHA256(strings.TrimPrefix(layer.Digest, "sha256:")) || layer.Size < 0 {
						incomplete = true
						continue
					}
					if layers[layer.Digest] {
						continue
					}
					layers[layer.Digest] = true
					referencedLayers++
					blob := filepath.Join(root, "blobs", strings.Replace(layer.Digest, ":", "-", 1))
					info, err := os.Lstat(blob)
					if err != nil || !info.Mode().IsRegular() || securePath(blob) != nil || info.Size() != layer.Size {
						incomplete = true
						continue
					}
					referenced, _ = addAIBytes(referenced, info.Size())
				}
				for _, child := range current.Manifests {
					visit(child, depth+1)
				}
			}
			visit(manifest, 0)
			e.AI.Evidence = fmt.Sprintf("已解析 %d 个唯一 config/layer 引用，已确认引用数据 %d 字节；条目容量仅为 manifest 文件", referencedLayers, referenced)
			if incomplete || referencedLayers == 0 {
				e.Note = "引用图不完整或含新格式 manifest，保留并由 Ollama 管理"
			} else {
				e.Note = "共享数据块保留，请在 Ollama 中管理模型"
			}
			return false, s.add(e)
		})
		if err := s.localError(err); err != nil {
			return err
		}
	}
	return nil
}

func aiSHA256(value string) bool {
	return len(value) == 64 && aiRevisionHash(value)
}
