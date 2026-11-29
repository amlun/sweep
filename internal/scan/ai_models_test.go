package scan

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func modelChildren(result Result, tool string) []Entry {
	var entries []Entry
	for _, entry := range result.Entries {
		if entry.AI != nil && entry.AI.Kind == AIModel && entry.AI.Tool == tool && entry.AI.IncludedIn != "" {
			entries = append(entries, entry)
		}
	}
	return entries
}

func makeHFSnapshot(t *testing.T, home string, revision string) (string, string, string) {
	t.Helper()
	root := filepath.Join(home, ".cache/huggingface/hub")
	repo := filepath.Join(root, "models--publisher--model")
	blob := filepath.Join(repo, "blobs", strings.Repeat("b", 64))
	writeFile(t, blob, "shared model weights")
	snapshot := filepath.Join(repo, "snapshots", revision)
	if err := os.MkdirAll(snapshot, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "..", "blobs", filepath.Base(blob)), filepath.Join(snapshot, "model.safetensors")); err != nil {
		t.Fatal(err)
	}
	ageTree(t, home)
	return root, snapshot, blob
}

func ggufFixture(t *testing.T, split uint16, elements uint64) []byte {
	t.Helper()
	var out bytes.Buffer
	write := func(value any) {
		t.Helper()
		if err := binary.Write(&out, binary.LittleEndian, value); err != nil {
			t.Fatal(err)
		}
	}
	text := func(value string) { write(uint64(len(value))); out.WriteString(value) }
	out.WriteString("GGUF")
	write(uint32(3))
	write(uint64(1))
	count := uint64(1)
	if split != 0 {
		count++
	}
	write(count)
	text("general.architecture")
	write(uint32(8))
	text("llama")
	if split != 0 {
		text("split.count")
		write(uint32(2))
		write(split)
	}
	text("weight")
	write(uint32(1))
	write(elements)
	write(uint32(0))
	write(uint64(0))
	for out.Len()%32 != 0 {
		out.WriteByte(0)
	}
	out.Write(make([]byte, 4*int(elements)))
	return out.Bytes()
}

func makeLMModel(t *testing.T, home, name string, split uint16) string {
	t.Helper()
	path := filepath.Join(home, ".lmstudio/models/publisher/model", name)
	writeFile(t, path, string(ggufFixture(t, split, 1)))
	ageTree(t, home)
	return path
}

func TestAIHFSnapshotPreservesSharedBlobsAndReferencedRevisions(t *testing.T) {
	home := testDir(t)
	root, old, blob := makeHFSnapshot(t, home, strings.Repeat("a", 40))
	_, referenced, _ := makeHFSnapshot(t, home, strings.Repeat("c", 40))
	writeFile(t, filepath.Join(root, "models--publisher--model/refs/main"), filepath.Base(referenced))
	ageTree(t, home)
	result := Run(context.Background(), aiWorktreeOptions(home), nil)
	entries := modelChildren(result, "Hugging Face")
	if len(entries) != 2 {
		t.Fatalf("expected two revision children: %+v", result)
	}
	var candidate Entry
	for _, entry := range entries {
		if entry.Path == old {
			candidate = entry
		} else if entry.Removable || !strings.Contains(entry.Note, "refs") {
			t.Fatalf("referenced revision should be kept: %+v", entry)
		}
	}
	if !candidate.Removable || candidate.Size != 0 || candidate.AI.IncludedIn != root || !strings.Contains(candidate.AI.Evidence, "引用模型数据 20 字节") {
		t.Fatalf("snapshot should report only independently recycled bytes: %+v", candidate)
	}
	if err := Revalidate(context.Background(), candidate); err != nil {
		t.Fatalf("snapshot cannot be revalidated before action: %v", err)
	}
	var total int64
	for _, entry := range result.Entries {
		if entry.AI != nil && entry.AI.IncludedIn == "" {
			total += entry.Size
		}
	}
	if result.Bytes != total {
		t.Fatalf("model children repeated parent bytes: progress=%d parents=%d", result.Bytes, total)
	}
	trash := testDir(t)
	report := Recycle(context.Background(), []Entry{candidate}, func(path string) error { return os.Rename(path, filepath.Join(trash, "snapshot")) })
	if report.Moved != 1 || report.Bytes != 0 {
		t.Fatalf("unreferenced snapshot could not be recycled: %+v", report)
	}
	if data, err := os.ReadFile(blob); err != nil || string(data) != "shared model weights" {
		t.Fatalf("shared weights changed: %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(referenced, "model.safetensors")); err != nil {
		t.Fatalf("retained snapshot no longer resolves shared weights: %v", err)
	}
}

func TestAIHFRechecksRefsAndSharedDataBeforeRecycle(t *testing.T) {
	for _, change := range []string{"new-ref", "broken-ref", "blob-protected", "busy", "owner-unknown"} {
		t.Run(change, func(t *testing.T) {
			home := testDir(t)
			root, path, blob := makeHFSnapshot(t, home, strings.Repeat("d", 40))
			opts := aiWorktreeOptions(home)
			busy, ownerKnown := false, true
			opts.Process = func(context.Context, []string) (bool, bool, error) { return false, ownerKnown, nil }
			opts.OpenFile = func(_ context.Context, current string) (bool, bool, error) { return busy && current == blob, true, nil }
			if change == "blob-protected" {
				opts.ProtectedPaths = []string{blob}
			}
			entries := modelChildren(Run(context.Background(), opts, nil), "Hugging Face")
			if len(entries) != 1 {
				t.Fatalf("missing snapshot: %+v", entries)
			}
			if change == "blob-protected" {
				if entries[0].Removable {
					t.Fatal("protected blob authorized snapshot removal")
				}
				return
			}
			if !entries[0].Removable {
				t.Fatalf("need recyclable snapshot: %+v", entries[0])
			}
			switch change {
			case "new-ref":
				writeFile(t, filepath.Join(root, "models--publisher--model/refs/heads/new"), filepath.Base(path))
			case "broken-ref":
				writeFile(t, filepath.Join(root, "models--publisher--model/refs/main"), "unrecognized")
			case "busy":
				busy = true
			case "owner-unknown":
				ownerKnown = false
			}
			report := Recycle(context.Background(), entries, func(string) error { t.Fatal("recycled after model references/activity changed"); return nil })
			if report.Moved != 0 || len(report.Failed) != 1 {
				t.Fatalf("model semantic guard failed: %+v", report)
			}
		})
	}
}

func TestAIHFRejectsEscapingLinksAndChangedBlobEvidence(t *testing.T) {
	home := testDir(t)
	_, path, blob := makeHFSnapshot(t, home, strings.Repeat("e", 40))
	entry := modelChildren(Run(context.Background(), aiWorktreeOptions(home), nil), "Hugging Face")[0]
	if !entry.Removable {
		t.Fatalf("need candidate: %+v", entry)
	}
	writeFile(t, blob, "weights changed since the review")
	if err := Revalidate(context.Background(), entry); err == nil {
		t.Fatal("changed shared blob evidence was accepted")
	}
	outside := filepath.Join(testDir(t), "private")
	writeFile(t, outside, "private")
	if err := os.Remove(filepath.Join(path, "model.safetensors")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(path, "model.safetensors")); err != nil {
		t.Fatal(err)
	}
	ageTree(t, home)
	entry = modelChildren(Run(context.Background(), aiWorktreeOptions(home), nil), "Hugging Face")[0]
	if entry.Removable || !strings.Contains(entry.Note, "引用") {
		t.Fatalf("escaping snapshot link was accepted: %+v", entry)
	}
}

func TestAIHFRepeatedBlobReferencesKeepIdentityInDigest(t *testing.T) {
	for _, change := range []string{"replace", "resize"} {
		t.Run(change, func(t *testing.T) {
			home := testDir(t)
			_, path, blob := makeHFSnapshot(t, home, strings.Repeat("e", 40))
			target, err := os.Readlink(filepath.Join(path, "model.safetensors"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(path, "another.safetensors")); err != nil {
				t.Fatal(err)
			}
			ageTree(t, home)
			entries := modelChildren(Run(context.Background(), aiWorktreeOptions(home), nil), "Hugging Face")
			if len(entries) != 1 || !entries[0].Removable {
				t.Fatalf("need snapshot candidate: %+v", entries)
			}
			before, err := os.Stat(blob)
			if err != nil {
				t.Fatal(err)
			}
			if change == "replace" {
				replacement := filepath.Join(testDir(t), "replacement")
				writeFile(t, replacement, strings.Repeat("x", int(before.Size())))
				if err := os.Rename(replacement, blob); err != nil {
					t.Fatal(err)
				}
			} else {
				writeFile(t, blob, "different length of shared model data")
			}
			if err := os.Chtimes(blob, before.ModTime(), before.ModTime()); err != nil {
				t.Fatal(err)
			}
			if err := Revalidate(context.Background(), entries[0]); err == nil {
				t.Fatal("repeated blob references canceled identity evidence")
			}
			report := Recycle(context.Background(), entries, func(string) error { t.Fatal("changed shared blob accepted"); return nil })
			if report.Moved != 0 || len(report.Failed) != 1 {
				t.Fatalf("changed shared blob recycled: %+v", report)
			}
		})
	}
}

func TestAILMStudioRecyclesVerifiedSingleGGUF(t *testing.T) {
	home := testDir(t)
	path := makeLMModel(t, home, "model-Q4.gguf", 0)
	result := Run(context.Background(), aiWorktreeOptions(home), nil)
	entries := modelChildren(result, "LM Studio")
	if len(entries) != 1 || !entries[0].Removable || entries[0].AI.Action != AIActionModel || entries[0].Path != path {
		t.Fatalf("complete single model not recognized: %+v", result)
	}
	if result.Bytes != entries[0].Size {
		t.Fatalf("model child was counted twice: progress=%d model=%d", result.Bytes, entries[0].Size)
	}
	trash := testDir(t)
	report := Recycle(context.Background(), entries, func(path string) error { return os.Rename(path, filepath.Join(trash, "model.gguf")) })
	if report.Moved != 1 || report.Bytes != entries[0].Size {
		t.Fatalf("model recycle failed: %+v", report)
	}
}

func TestAILMStudioKeepsShardsIncompleteAndAssociatedModels(t *testing.T) {
	for _, kind := range []string{"shard-name", "shard-metadata", "truncated", "bad-magic", "download", "config", "recent", "hardlink", "symlink", "unknown-type"} {
		t.Run(kind, func(t *testing.T) {
			home := testDir(t)
			name, split := "model.gguf", uint16(0)
			if kind == "shard-name" {
				name = "model-00001-of-00002.gguf"
			}
			if kind == "shard-metadata" {
				split = 2
			}
			path := makeLMModel(t, home, name, split)
			switch kind {
			case "truncated":
				info, _ := os.Stat(path)
				if err := os.Truncate(path, info.Size()-1); err != nil {
					t.Fatal(err)
				}
			case "bad-magic":
				writeFile(t, path, strings.Repeat("x", 100))
			case "unknown-type":
				data := ggufFixture(t, 0, 1)
				binary.LittleEndian.PutUint32(data[87:91], 999)
				writeFile(t, path, string(data))
			case "download":
				writeFile(t, path+".incomplete", "download")
			case "config":
				writeFile(t, filepath.Join(filepath.Dir(path), "model.yaml"), "models: []")
			case "hardlink":
				if err := os.Link(path, filepath.Join(filepath.Dir(path), "copy.gguf")); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Symlink(path, filepath.Join(filepath.Dir(path), "alias.gguf")); err != nil {
					t.Fatal(err)
				}
			}
			ageTree(t, home)
			if kind == "recent" {
				now := time.Now()
				if err := os.Chtimes(path, now, now); err != nil {
					t.Fatal(err)
				}
			}
			entries := modelChildren(Run(context.Background(), aiWorktreeOptions(home), nil), "LM Studio")
			if len(entries) == 0 {
				t.Fatal("missing read-only model inventory")
			}
			for _, entry := range entries {
				if entry.Removable || entry.Note == "" {
					t.Fatalf("unsafe model acquired removal authority: %+v", entry)
				}
			}
		})
	}
}

func TestAILMStudioRechecksRuntimeAndModelAssociation(t *testing.T) {
	for _, change := range []string{"config", "busy", "unknown", "running", "root"} {
		t.Run(change, func(t *testing.T) {
			home := testDir(t)
			path := makeLMModel(t, home, "model.gguf", 0)
			opts := aiWorktreeOptions(home)
			busy, known, running := false, true, false
			opts.Process = func(context.Context, []string) (bool, bool, error) { return running, known, nil }
			opts.OpenFile = func(context.Context, string) (bool, bool, error) { return busy, known, nil }
			entries := modelChildren(Run(context.Background(), opts, nil), "LM Studio")
			if len(entries) != 1 || !entries[0].Removable {
				t.Fatalf("missing candidate: %+v", entries)
			}
			switch change {
			case "config":
				writeFile(t, filepath.Join(filepath.Dir(path), "model.yaml"), "models: []")
			case "busy":
				busy = true
			case "unknown":
				known = false
			case "running":
				running = true
			case "root":
				root := filepath.Join(home, ".lmstudio/models")
				if err := os.Rename(root, root+"-old"); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(root, 0700); err != nil {
					t.Fatal(err)
				}
			}
			report := Recycle(context.Background(), entries, func(string) error { t.Fatal("recycled after model conditions changed"); return nil })
			if report.Moved != 0 || len(report.Failed) != 1 {
				t.Fatalf("live model guard failed: %+v", report)
			}
		})
	}
}

func TestAIOllamaReferenceInventoryIsReadOnly(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, ".ollama/models")
	digest := "sha256:" + strings.Repeat("a", 64)
	writeFile(t, filepath.Join(root, "blobs", strings.Replace(digest, ":", "-", 1)), "model")
	manifest := map[string]any{"schemaVersion": 2, "mediaType": "application/vnd.docker.distribution.manifest.v2+json", "config": map[string]any{"digest": digest, "size": 5}, "layers": []map[string]any{{"digest": digest, "size": 5}}}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "manifests/registry.ollama.ai/library/model/latest"), string(data))
	ageTree(t, home)
	entries := modelChildren(Run(context.Background(), aiWorktreeOptions(home), nil), "Ollama")
	if len(entries) != 1 || entries[0].Removable || !strings.Contains(entries[0].AI.Evidence, "1 个唯一") || !strings.Contains(entries[0].AI.Evidence, "5 字节") {
		t.Fatalf("incorrect shared reference inventory: %+v", entries)
	}
	if err := Revalidate(context.Background(), entries[0]); err == nil {
		t.Fatal("Ollama manifest acquired recycle authority")
	}
}

func TestAIModelDiscoveryHonorsCancellationLimitsAndBudget(t *testing.T) {
	home := testDir(t)
	makeLMModel(t, home, "model.gguf", 0)
	opts := aiWorktreeOptions(home)
	opts.Limit = 1
	result := Run(context.Background(), opts, nil)
	if !result.Truncated || len(result.Entries) != 1 || result.Entries[0].Removable {
		t.Fatalf("limit escaped model parent: %+v", result)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var r Result
	err := scanAIModels(ctx, opts, aiDefaultPaths(home), &r, nil, func(Entry) error { t.Fatal("canceled discovery added model"); return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation ignored: %v", err)
	}
	old := maxAIMeasureNodes
	maxAIMeasureNodes = 1
	t.Cleanup(func() { maxAIMeasureNodes = old })
	result = Run(context.Background(), aiWorktreeOptions(home), nil)
	if !result.Truncated {
		t.Fatal("model scan ignored shared node budget")
	}
}

func TestAIModelGGUFDetectsMetadataChangesWithRestoredMtime(t *testing.T) {
	home := testDir(t)
	path := makeLMModel(t, home, "model.gguf", 0)
	entries := modelChildren(Run(context.Background(), aiWorktreeOptions(home), nil), "LM Studio")
	if len(entries) != 1 || !entries[0].Removable {
		t.Fatalf("need complete model: %+v", entries)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = file.WriteAt([]byte("other"), 56)
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := Revalidate(context.Background(), entries[0]); err == nil {
		t.Fatal("model header changed without semantic revalidation")
	}
}

func TestAIModelGGUFRejectsEveryTruncatedPrefix(t *testing.T) {
	path := filepath.Join(testDir(t), "model.gguf")
	complete := ggufFixture(t, 0, 1)
	for end := range len(complete) {
		writeFile(t, path, string(complete[:end]))
		if _, _, err := readGGUF(context.Background(), path); err == nil {
			t.Fatalf("truncated prefix of %d/%d bytes was accepted", end, len(complete))
		}
	}
}

func TestAIModelManyIndependentFilesKeepDiscoveryBounded(t *testing.T) {
	home := testDir(t)
	for i := range 12 {
		makeLMModel(t, home, fmt.Sprintf("model-%02d.gguf", i), 0)
	}
	result := Run(context.Background(), aiWorktreeOptions(home), nil)
	entries := modelChildren(result, "LM Studio")
	if len(entries) != 12 || result.Truncated {
		t.Fatalf("independent models were lost to repeated full-tree checks: count=%d result=%+v", len(entries), result)
	}
	for _, entry := range entries {
		if !entry.Removable {
			t.Fatalf("complete independent model was held: %+v", entry)
		}
	}
}
