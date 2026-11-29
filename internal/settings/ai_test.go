package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestAIStorageSettingsRoundTripAndRejectUnknownScopes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	c := Defaults()
	c.AIPaths = map[string]string{"huggingface": "/Volumes/Models/hub", "ollama": "/Volumes/Models/ollama"}
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatalf("tool roots did not round trip: %+v %v", got, err)
	}
	for _, paths := range []map[string]string{{"unknown": "/Volumes/Models"}, {"codex": "relative"}, {"claude": "/tmp/a/../b"}, {"ollama": "/"}} {
		data, _ := json.Marshal(map[string]any{"aiPaths": paths})
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatalf("unsupported AI scope accepted: %v", paths)
		}
	}
}
