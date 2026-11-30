package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAIWorktreeScanDoesNotExecuteRepositoryFilters(t *testing.T) {
	for _, filter := range []string{"clean", "process"} {
		t.Run(filter, func(t *testing.T) {
			home := testDir(t)
			source, tree := makeAIWorktree(t, home, filepath.Join(home, ".codex/worktrees"), "filter")
			marker := filepath.Join(home, "filter-called")
			script := filepath.Join(home, "filter.sh")
			writeFile(t, script, "#!/bin/sh\nprintf called >> '"+marker+"'\ncat\n")
			if err := os.Chmod(script, 0700); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(tree, ".gitattributes"), "*.dat filter=sweep-test\n")
			file := filepath.Join(tree, "example.dat")
			writeFile(t, file, "payload\n")
			projectGit(t, tree, "add", ".gitattributes", "example.dat")
			projectGit(t, source, "config", "filter.sweep-test."+filter, script)
			later := time.Now().Add(time.Hour)
			if err := os.Chtimes(file, later, later); err != nil {
				t.Fatal(err)
			}
			result := Run(context.Background(), aiWorktreeOptions(home), nil)
			workspaces, _ := aiWorkspaceEntries(result)
			if len(workspaces) != 1 || !strings.Contains(workspaces[0].AI.Evidence, "未检查文件修改状态") {
				t.Fatalf("workspace missing or modification status misrepresented: %+v", result)
			}
			if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("scan executed the repository %s filter: marker stat=%v", filter, err)
			}
		})
	}
}

func TestAIWorktreeDetachedHEADUsesOnlyRefMetadata(t *testing.T) {
	home := testDir(t)
	_, tree := makeAIWorktree(t, home, filepath.Join(home, ".codex/worktrees"), "detached")
	projectGit(t, tree, "checkout", "--detach", "--quiet")
	workspaces, _ := aiWorkspaceEntries(Run(context.Background(), aiWorktreeOptions(home), nil))
	if len(workspaces) != 1 || !strings.Contains(workspaces[0].AI.Evidence, "分离 HEAD") || !strings.Contains(workspaces[0].AI.Evidence, "未检查文件修改状态") {
		t.Fatalf("detached HEAD not explained: %+v", workspaces)
	}
}

func TestFileScansSkipCaseVariantAppBundles(t *testing.T) {
	for _, suffix := range []string{".app", ".APP", ".App"} {
		for _, mode := range []Mode{Large, Old, Duplicates} {
			t.Run(string(mode)+suffix, func(t *testing.T) {
				root := testDir(t)
				bundle := filepath.Join(root, "Example"+suffix)
				internal := filepath.Join(bundle, "Contents/MacOS/program")
				writeFile(t, internal, "application executable")
				writeFile(t, filepath.Join(root, "first.bin"), "application executable")
				writeFile(t, filepath.Join(root, "second.bin"), "application executable")
				ageTree(t, root)
				result := Run(context.Background(), Options{Mode: mode, Scope: root, MinSize: 1, OldDays: 1}, nil)
				if len(result.Entries) == 0 {
					t.Fatalf("ordinary files no longer discovered: %+v", result)
				}
				for _, item := range result.Entries {
					if strings.HasPrefix(item.Path, bundle+string(filepath.Separator)) {
						t.Fatalf("app internals indexed: %+v", item)
					}
				}
				for _, scope := range []string{bundle, filepath.Dir(internal)} {
					if err := validScope(scope, ""); err == nil {
						t.Fatalf("explicit bundle scope accepted: %s", scope)
					}
				}
			})
		}
	}
}

func TestDuplicateScanIncludesOrdinaryLibraryFoldersButProtectsUserLibrary(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Documents")
	writeFile(t, filepath.Join(root, "Library/copy.dat"), "same bytes")
	writeFile(t, filepath.Join(root, "other.dat"), "same bytes")
	writeFile(t, filepath.Join(home, "Library/private.dat"), "same bytes")
	ageTree(t, home)
	r := Run(context.Background(), Options{Mode: Duplicates, Home: home, Scope: home}, nil)
	if len(r.Entries) != 1 || r.Entries[0].Path != filepath.Join(root, "other.dat") || r.Entries[0].Keep == nil || r.Entries[0].Keep.Path != filepath.Join(root, "Library/copy.dat") {
		t.Fatalf("ordinary Library directory was not scanned or user Library leaked: %+v", r)
	}
}

func TestProjectDiscoverySkipsCaseVariantAppBundles(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Projects")
	makeProject(t, filepath.Join(root, "Example.APP"), "package.json", "node_modules/pkg/index.js")
	makeProject(t, filepath.Join(root, "ordinary"), "package.json", "node_modules/pkg/index.js")
	entries := projectEntries(Run(context.Background(), projectOptions(home, root), nil))
	if len(entries) != 1 || entries[filepath.Join(root, "ordinary/node_modules")].Path == "" {
		t.Fatalf("project discovery entered app bundle or lost ordinary artifact: %+v", entries)
	}
}

func TestAIWorktreeDiscoverySkipsCaseVariantAppBundles(t *testing.T) {
	t.Run("tool-container", func(t *testing.T) {
		home := testDir(t)
		_, _ = makeAIWorktree(t, home, filepath.Join(home, ".codex/worktrees"), "Example.APP")
		workspaces, artifacts := aiWorkspaceEntries(Run(context.Background(), aiWorktreeOptions(home), nil))
		if len(workspaces) != 0 || len(artifacts) != 0 {
			t.Fatalf("tool discovery entered app bundle: parents=%+v artifacts=%+v", workspaces, artifacts)
		}
	})
	t.Run("registered-project", func(t *testing.T) {
		home := testDir(t)
		root := filepath.Join(home, "Projects")
		_, _ = makeAIWorktree(t, home, filepath.Join(root, "Example.APP/.claude/worktrees"), "task")
		opts := aiWorktreeOptions(home)
		opts.ProjectRoots = []string{root}
		workspaces, artifacts := aiWorkspaceEntries(Run(context.Background(), opts, nil))
		if len(workspaces) != 0 || len(artifacts) != 0 {
			t.Fatalf("registered project discovery entered app bundle: parents=%+v artifacts=%+v", workspaces, artifacts)
		}
	})
}
