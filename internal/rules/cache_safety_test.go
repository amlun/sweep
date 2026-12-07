package rules

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestChromiumStorageSafetyIsEngineDerived(t *testing.T) {
	var builtinPack pack
	if err := json.Unmarshal(builtin, &builtinPack); err != nil {
		t.Fatal(err)
	}
	for _, r := range builtinPack.Rules {
		if !editorChromiumCache(r.Target) {
			continue
		}
		t.Run(r.ID, func(t *testing.T) {
			r.Idle = false // The package cannot disable this storage-level guard.
			data, err := json.Marshal(pack{SchemaVersion: 1, Version: "test.cache", Rules: []rule{r}})
			if err != nil {
				t.Fatal(err)
			}
			set, err := Load(data)
			if err != nil {
				t.Fatal(err)
			}
			scopes, err := set.Cleanup("/Users/demo", "deep", 7)
			if err != nil || len(scopes) != 1 || !scopes[0].ChromiumCache || !scopes[0].Idle {
				t.Fatalf("package disabled engine storage guards: %+v %v", scopes, err)
			}
		})
	}
	set, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	scopes, err := set.Cleanup("/Users/demo", "deep", 7)
	if err != nil {
		t.Fatal(err)
	}
	for _, scope := range scopes {
		if strings.Contains(scope.Root, "/CachedData") || strings.Contains(scope.Root, "/logs") || scope.ProfileCache {
			if scope.ChromiumCache {
				t.Fatalf("unrelated editor data gained a storage policy: %+v", scope)
			}
		}
	}
}
