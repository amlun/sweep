package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// AIKind describes the purpose of tool data, independently of its location.
type AIKind string

const (
	AIWorkspace AIKind = "workspace"
	AIArtifact  AIKind = "artifact"
	AISession   AIKind = "session"
	AIModel     AIKind = "model"
	AICache     AIKind = "cache"
	AILog       AIKind = "log"
	AIRuntime   AIKind = "runtime"
	AIOutput    AIKind = "output"
)

// AIInfo supplies the evidence and consequence shown during review. IncludedIn
// identifies a parent inventory row whose size already contains this item.
// It prevents workspace totals from counting build artifacts twice.
type AIInfo struct {
	Tool, Project string
	Kind          AIKind
	Impact        string
	Evidence      string
	IncludedIn    string
	SessionID     string
	ModelID       string
	Action        AIAction
	References    *AIModelReferences
}

// AIModelReferences is bounded, read-only review evidence. ConfirmedBytes is
// the sum of distinct local data files, not additional inventory or Trash bytes.
// Complete covers only the tool's recognized local layout, never external use.
type AIModelReferences struct {
	Names           []string
	ConfirmedBytes  int64
	Complete        bool
	Shared          bool
	WholeRepository bool
}

// AIAction is an explicit, reviewable management action. Bulk rebuildable
// selection only includes artifacts, while histories and models require
// their own selection in the AI page.
type AIAction string

const (
	AIActionSession AIAction = "session"
	AIActionModel   AIAction = "model"
	// AIActionCleanup is an individually reviewed log, task output, or leftover runtime.
	// It is not included in rebuildable batch selection.
	AIActionCleanup AIAction = "cleanup"
)

type aiEntryPolicy interface {
	validate(context.Context, Entry) error
}

// AIStorageKeys is the small set of tool roots the AI detector understands.
// A root selects one tool's layout and never authorizes general home cleanup.
var AIStorageKeys = []string{"codex", "claude", "gemini", "cursor", "huggingface", "ollama", "lmstudio", "playwright"}

func aiDefaultPaths(home string) map[string]string {
	return map[string]string{
		"codex":       filepath.Join(home, ".codex"),
		"claude":      filepath.Join(home, ".claude"),
		"gemini":      filepath.Join(home, ".gemini"),
		"cursor":      filepath.Join(home, ".cursor"),
		"huggingface": filepath.Join(home, ".cache/huggingface/hub"),
		"ollama":      filepath.Join(home, ".ollama/models"),
		"lmstudio":    filepath.Join(home, ".lmstudio/models"),
		"playwright":  filepath.Join(home, "Library/Caches/ms-playwright"),
	}
}

// AIEnvironmentPaths reads only supported storage overrides. Callers opt in so
// fixture scans cannot accidentally inspect the developer's real tool data.
func AIEnvironmentPaths() map[string]string {
	paths := map[string]string{}
	for key, env := range map[string]string{"codex": "CODEX_HOME", "claude": "CLAUDE_CONFIG_DIR", "ollama": "OLLAMA_MODELS", "playwright": "PLAYWRIGHT_BROWSERS_PATH"} {
		if value := os.Getenv(env); filepath.IsAbs(value) && filepath.Clean(value) == value {
			paths[key] = value
		}
	}
	if value := os.Getenv("HF_HUB_CACHE"); filepath.IsAbs(value) && filepath.Clean(value) == value {
		paths["huggingface"] = value
	} else if value := os.Getenv("HF_HOME"); filepath.IsAbs(value) && filepath.Clean(value) == value {
		paths["huggingface"] = filepath.Join(value, "hub")
	}
	return paths
}

func aiPaths(o Options) (map[string]string, error) {
	if !filepath.IsAbs(o.Home) || filepath.Clean(o.Home) != o.Home || o.Home == string(filepath.Separator) {
		return nil, errors.New("AI 扫描需要有效的用户目录")
	}
	paths := aiDefaultPaths(o.Home)
	for key, value := range o.AIPaths {
		if _, known := paths[key]; !known {
			return nil, errors.New("AI 工具存储位置无效")
		}
		if err := ValidAIStoragePath(value, o.Home); err != nil {
			return nil, err
		}
		paths[key] = value
	}
	return paths, nil
}

// ValidAIStoragePath checks the scope of a user-supplied tool root. Detectors
// still verify the tool's layout, links and filesystem boundaries when used.
func ValidAIStoragePath(path, home string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == string(filepath.Separator) || strings.EqualFold(path, home) || pathBelow(path, home) {
		return errors.New("请选择工具目录")
	}
	for _, broad := range []string{"/System", "/Library", "/Applications", "/Users", "/usr", "/bin", "/sbin", "/Volumes"} {
		if strings.EqualFold(path, broad) {
			return errors.New("请选择工具目录")
		}
	}
	return nil
}

func scanAI(ctx context.Context, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	paths, err := aiPaths(o)
	if err != nil {
		return err
	}
	ctx = withAIMeasureBudget(ctx)
	if err := scanAIInventory(ctx, o, paths, r, tick, add); err != nil {
		if errors.Is(err, errAIMeasureBudget) {
			return nil
		}
		return err
	}
	if err := scanAISessions(ctx, o, paths, r, tick, add); err != nil {
		if errors.Is(err, errAIMeasureBudget) {
			return nil
		}
		return err
	}
	if err := scanAISnapshots(ctx, o, paths, r, tick, add); err != nil {
		if errors.Is(err, errAIMeasureBudget) {
			return nil
		}
		return err
	}
	if err := scanAIAgentJunk(ctx, o, paths, r, tick, add); err != nil {
		if errors.Is(err, errAIMeasureBudget) {
			return nil
		}
		return err
	}
	if err := scanAICodexDesktopTemp(ctx, o, r, tick, add); err != nil {
		if !errors.Is(err, errAIMeasureBudget) {
			return err
		}
	}
	if err := scanAICodexRuntimeInstall(ctx, o, r, tick, add); err != nil {
		if !errors.Is(err, errAIMeasureBudget) {
			return err
		}
	}
	if err := scanAICodexDesktopCache(ctx, o, r, tick, add); err != nil {
		if !errors.Is(err, errAIMeasureBudget) {
			return err
		}
	}
	if err := scanAIClaudeVersions(ctx, o, r, tick, add); err != nil {
		if !errors.Is(err, errAIMeasureBudget) {
			return err
		}
	}
	if err := scanAIModels(ctx, o, paths, r, tick, add); err != nil {
		if errors.Is(err, errAIMeasureBudget) {
			return nil
		}
		return err
	}
	err = scanAIWorktrees(ctx, o, paths, r, tick, add)
	if errors.Is(err, errAIMeasureBudget) {
		return nil
	}
	return err
}
