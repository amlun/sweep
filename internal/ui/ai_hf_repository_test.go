package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func TestAIHFRepositorySelectionAndScopeStayExplicit(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, size := range [][2]int{{960, 680}, {1120, 760}} {
			t.Run(fmt.Sprintf("%s-%d", appearance, size[0]), func(t *testing.T) {
				home, err := filepath.EvalSymlinks(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				repo := filepath.Join(home, ".cache/huggingface/hub/models--publisher--model")
				blob := filepath.Join(repo, "blobs", strings.Repeat("b", 64))
				snapshot := filepath.Join(repo, "snapshots", strings.Repeat("a", 40))
				for _, dir := range []string{filepath.Dir(blob), snapshot} {
					if err := os.MkdirAll(dir, 0700); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.WriteFile(blob, []byte("model weights"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join("..", "..", "blobs", filepath.Base(blob)), filepath.Join(snapshot, "model.safetensors")); err != nil {
					t.Fatal(err)
				}
				old := time.Now().AddDate(0, 0, -30)
				if err := filepath.Walk(home, func(path string, info os.FileInfo, err error) error {
					if err != nil {
						return err
					}
					return os.Chtimes(path, old, old)
				}); err != nil {
					t.Fatal(err)
				}
				a := newApp(home)
				a.config.Appearance = appearance
				a.page = page(scan.AI)
				d := a.pages[a.page]
				d.scanned = true
				d.result = scan.Run(context.Background(), scan.Options{Mode: scan.AI, Home: home,
					Process:  func(context.Context, []string) (bool, bool, error) { return false, true, nil },
					OpenFile: func(context.Context, string) (bool, bool, error) { return false, true, nil },
				}, nil)
				d.selected = make([]bool, len(d.result.Entries))
				d.filter()
				index := -1
				for i, e := range d.result.Entries {
					if e.Path == repo && aiCanRecycle(e) {
						index = i
					}
				}
				if index < 0 {
					t.Fatalf("missing whole cache candidate: %+v", d.result)
				}
				e := d.result.Entries[index]
				v := native.NewTester(a.view, size[0], size[1])
				if err := v.Click("选择可重建产物"); err != nil {
					t.Fatal(err)
				}
				if d.count != 0 || d.selected[index] || d.ai.recycleCount != 1 || e.Size != 13 {
					t.Fatal("whole model cache was preselected or counted incorrectly")
				}
				parent := d.result.Entries[d.ai.listEntries[0]]
				if err := v.Click("打开 " + parent.Name); err != nil {
					t.Fatal(err)
				}
				if err := v.Click("查看 " + e.Name); err != nil {
					t.Fatal(err)
				}
				for _, label := range []string{"清理范围", "全部缓存版本与权重", "缓存版本", "权重大小", "13 B"} {
					if !v.HasText(label) {
						t.Fatalf("scope or capacity missing: %s: %v", label, v.Texts())
					}
				}
				if err := v.Click(aiSelectionLabel(e)); err != nil {
					t.Fatal(err)
				}
				if d.count != 1 || d.bytes != 13 || !d.selected[index] {
					t.Fatal("explicit selection lost whole cache capacity")
				}
				confirmation := recycleConfirmation([]scan.Entry{e})
				if !strings.Contains(confirmation.Message, "13 B") || !strings.Contains(confirmation.Detail, "全部本地缓存版本及权重") || confirmation.DefaultButton != 0 {
					t.Fatalf("confirmation hides removal scope: %+v", confirmation)
				}
			})
		}
	}
}
