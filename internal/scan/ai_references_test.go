package scan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Consume exported review metadata without inferring references from prose.
func modelReferences(t *testing.T, e Entry) AIModelReferences {
	t.Helper()
	if e.AI == nil || e.AI.References == nil {
		t.Fatal("model has no structured reference review metadata")
	}
	return *e.AI.References
}

func TestAIHFStructuredReferencesDefaultAndCustomPaths(t *testing.T) {
	for _, custom := range []bool{false, true} {
		t.Run(map[bool]string{false: "default", true: "custom"}[custom], func(t *testing.T) {
			home := testDir(t)
			root, snapshot, _ := makeHFSnapshot(t, home, strings.Repeat("a", 40))
			writeFile(t, filepath.Join(root, "models--publisher--model/refs/main"), filepath.Base(snapshot))
			writeFile(t, filepath.Join(root, "models--publisher--model/refs/pr/12"), filepath.Base(snapshot))
			opts := aiWorktreeOptions(home)
			if custom {
				moved := filepath.Join(testDir(t), "custom-hub")
				if err := os.Rename(root, moved); err != nil {
					t.Fatal(err)
				}
				root = moved
				opts.AIPaths = map[string]string{"huggingface": root}
			}
			ageTree(t, root)
			entries := modelChildren(Run(context.Background(), opts, nil), "Hugging Face")
			if len(entries) != 1 {
				t.Fatalf("missing model: %+v", entries)
			}
			refs := modelReferences(t, entries[0])
			if !refs.Complete || !refs.Shared || refs.ConfirmedBytes != 20 || !slices.Equal(refs.Names, []string{"main", "pr/12"}) {
				t.Fatalf("incorrect refs: %+v", refs)
			}
			if entries[0].Removable || entries[0].AI.IncludedIn != root || entries[0].Size != 0 {
				t.Fatalf("references changed cleanup or accounting: %+v", entries[0])
			}
		})
	}
}

func TestAIHFInvalidReferencesRemainIncomplete(t *testing.T) {
	for _, kind := range []string{"malformed", "missing-snapshot", "linked-ref"} {
		t.Run(kind, func(t *testing.T) {
			home := testDir(t)
			root, _, _ := makeHFSnapshot(t, home, strings.Repeat("b", 40))
			ref := filepath.Join(root, "models--publisher--model/refs/main")
			content := "not-a-revision"
			if kind == "missing-snapshot" {
				content = strings.Repeat("c", 40)
			}
			writeFile(t, ref, content)
			if kind == "linked-ref" {
				outside := filepath.Join(testDir(t), "ref")
				writeFile(t, outside, strings.Repeat("b", 40))
				if err := os.Remove(ref); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, ref); err != nil {
					t.Fatal(err)
				}
			}
			entries := modelChildren(Run(context.Background(), aiWorktreeOptions(home), nil), "Hugging Face")
			if len(entries) != 1 {
				t.Fatalf("missing model: %+v", entries)
			}
			refs := modelReferences(t, entries[0])
			if refs.Complete || refs.ConfirmedBytes != 20 || entries[0].Removable {
				t.Fatalf("invalid refs accepted: %+v %+v", refs, entries[0])
			}
		})
	}
}

func TestAIOllamaStructuredReferences(t *testing.T) {
	for _, kind := range []string{"complete", "missing", "conflicting", "format", "linked", "custom", "empty-layer"} {
		t.Run(kind, func(t *testing.T) {
			home := testDir(t)
			root := filepath.Join(home, ".ollama/models")
			opts := aiWorktreeOptions(home)
			if kind == "custom" {
				root = filepath.Join(testDir(t), "custom-models")
				opts.AIPaths = map[string]string{"ollama": root}
			}
			digest := "sha256:" + strings.Repeat("a", 64)
			blob := filepath.Join(root, "blobs", strings.Replace(digest, ":", "-", 1))
			if kind != "missing" {
				writeFile(t, blob, "model")
			}
			manifest := aiOllamaManifest{SchemaVersion: 2, MediaType: "application/vnd.docker.distribution.manifest.v2+json", Config: aiOllamaLayer{Digest: digest, Size: 5}, Layers: []aiOllamaLayer{{Digest: digest, Size: 5}}}
			if kind == "conflicting" {
				manifest.Layers[0].Size = 6
			}
			if kind == "format" {
				manifest.SchemaVersion = 9
			}
			if kind == "empty-layer" {
				manifest.Layers = append(manifest.Layers, aiOllamaLayer{})
			}
			if kind == "linked" {
				target := filepath.Join(testDir(t), "external")
				writeFile(t, target, "model")
				if err := os.Remove(blob); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, blob); err != nil {
					t.Fatal(err)
				}
			}
			data, err := json.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(root, "manifests/registry.ollama.ai/library/model/latest"), string(data))
			entries := modelChildren(Run(context.Background(), opts, nil), "Ollama")
			if len(entries) != 1 {
				t.Fatalf("missing manifest: %+v", entries)
			}
			refs := modelReferences(t, entries[0])
			complete := kind == "complete" || kind == "custom"
			if refs.Complete != complete || !refs.Shared || !slices.Equal(refs.Names, []string{digest}) {
				t.Fatalf("incorrect references: %+v", refs)
			}
			if complete && refs.ConfirmedBytes != 5 {
				t.Fatalf("shared layer counted twice: %+v", refs)
			}
			if (kind == "missing" || kind == "linked") && refs.ConfirmedBytes != 0 {
				t.Fatalf("unverified blob counted: %+v", refs)
			}
			if entries[0].Removable || entries[0].AI.IncludedIn != root || Revalidate(context.Background(), entries[0]) == nil {
				t.Fatal("Ollama reference review granted delete ability")
			}
		})
	}
}

func TestAIHFReferenceNamesBudgetAndCancellation(t *testing.T) {
	home := testDir(t)
	root, _, _ := makeHFSnapshot(t, home, strings.Repeat("a", 40))
	repo := filepath.Join(root, "models--publisher--model")
	for i := range 65 {
		writeFile(t, filepath.Join(repo, "refs", strings.Repeat("x", i+1)), strings.Repeat("a", 40))
	}
	entries := modelChildren(Run(context.Background(), aiWorktreeOptions(home), nil), "Hugging Face")
	if len(entries) != 1 {
		t.Fatalf("missing snapshot: %+v", entries)
	}
	refs := modelReferences(t, entries[0])
	if refs.Complete || len(refs.Names) > 64 || entries[0].Removable {
		t.Fatalf("reference detail budget escaped: %+v", refs)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readHFRefs(ctx, repo, &Result{}); err != context.Canceled {
		t.Fatalf("reference discovery ignored cancellation: %v", err)
	}
}

func TestAIHFReferenceNameTextBudget(t *testing.T) {
	home := testDir(t)
	root, _, _ := makeHFSnapshot(t, home, strings.Repeat("a", 40))
	repo := filepath.Join(root, "models--publisher--model")
	for i := range 60 {
		writeFile(t, filepath.Join(repo, "refs", strings.Repeat("x", 150)+fmt.Sprintf("%03d", i)), strings.Repeat("a", 40))
	}
	names, err := readHFRefNames(withAIMeasureBudget(context.Background()), repo, &Result{})
	if err == nil {
		t.Fatal("reference name text budget ignored")
	}
	bytes := 0
	for _, name := range names[strings.Repeat("a", 40)] {
		bytes += len(name)
	}
	if bytes > 8<<10 {
		t.Fatalf("reference metadata retained too much text: %d", bytes)
	}
}

func TestAIOllamaReferencesHonorNodeAndNameBudgets(t *testing.T) {
	for _, limited := range []bool{false, true} {
		t.Run(fmt.Sprint(limited), func(t *testing.T) {
			home := testDir(t)
			root := filepath.Join(home, ".ollama/models")
			manifest := aiOllamaManifest{SchemaVersion: 2, MediaType: "application/vnd.docker.distribution.manifest.v2+json"}
			for i := range 65 {
				digest := fmt.Sprintf("sha256:%064x", i)
				writeFile(t, filepath.Join(root, "blobs", strings.Replace(digest, ":", "-", 1)), "x")
				manifest.Layers = append(manifest.Layers, aiOllamaLayer{Digest: digest, Size: 1})
			}
			manifest.Config = manifest.Layers[0]
			data, err := json.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(root, "manifests/registry.ollama.ai/library/model/latest"), string(data))
			budget := &aiMeasureBudget{}
			if limited {
				budget.nodes = maxAIMeasureNodes - 4
			}
			ctx := context.WithValue(context.Background(), aiMeasureBudgetKey{}, budget)
			var result Result
			s := aiModelScan{ctx: ctx, r: &result, add: func(e Entry) error { result.Entries = append(result.Entries, e); return nil }}
			err = s.ollama(root)
			if limited && (!errors.Is(err, errAIMeasureBudget) || !result.Truncated) {
				t.Fatalf("node budget ignored: %v %+v", err, result)
			}
			if len(result.Entries) != 1 {
				t.Fatalf("missing incomplete evidence: %+v", result)
			}
			refs := modelReferences(t, result.Entries[0])
			if refs.Complete || len(refs.Names) > 64 || result.Entries[0].Removable {
				t.Fatalf("budget escaped: %+v", refs)
			}
		})
	}
}
