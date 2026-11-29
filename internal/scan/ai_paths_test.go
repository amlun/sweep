package scan

import (
	"path/filepath"
	"testing"
)

func TestAIStoragePathsStayWithinExplicitToolScopes(t *testing.T) {
	home := testDir(t)
	for _, invalid := range []string{"/", home, filepath.Dir(home), "/Library", "/System", "/Applications", "relative/path"} {
		if _, err := aiPaths(Options{Home: home, AIPaths: map[string]string{"ollama": invalid}}); err == nil {
			t.Fatalf("broad or invalid tool root accepted: %s", invalid)
		}
	}
	if _, err := aiPaths(Options{Home: home, AIPaths: map[string]string{"arbitrary": filepath.Join(home, "secret")}}); err == nil {
		t.Fatal("an arbitrary root acquired AI scan capabilities")
	}
	custom := filepath.Join(home, "models")
	paths, err := aiPaths(Options{Home: home, AIPaths: map[string]string{"ollama": custom}})
	if err != nil || paths["ollama"] != custom || paths["codex"] != filepath.Join(home, ".codex") {
		t.Fatalf("specific tool override changed unrelated defaults: %v %v", paths, err)
	}
}

func TestAIEnvironmentPathsResolveOnlySupportedAbsoluteOverrides(t *testing.T) {
	t.Setenv("CODEX_HOME", "/Volumes/Tools/codex")
	t.Setenv("CLAUDE_CONFIG_DIR", "relative")
	t.Setenv("HF_HOME", "/Volumes/Models/hf")
	t.Setenv("HF_HUB_CACHE", "")
	t.Setenv("PLAYWRIGHT_BROWSERS_PATH", "0")
	paths := AIEnvironmentPaths()
	if paths["codex"] != "/Volumes/Tools/codex" || paths["huggingface"] != "/Volumes/Models/hf/hub" || paths["claude"] != "" || paths["playwright"] != "" {
		t.Fatalf("unexpected environment scopes: %v", paths)
	}
	t.Setenv("HF_HUB_CACHE", "/Volumes/Models/cache")
	if got := AIEnvironmentPaths()["huggingface"]; got != "/Volumes/Models/cache" {
		t.Fatalf("explicit hub cache did not take priority: %s", got)
	}
}
