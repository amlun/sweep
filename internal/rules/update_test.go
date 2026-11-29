package rules

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func publisher(t *testing.T) (ed25519.PrivateKey, map[string]ed25519.PublicKey) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key, map[string]ed25519.PublicKey{"test": pub}
}

func release(t *testing.T, key ed25519.PrivateKey, version string, sequence uint64) []byte {
	t.Helper()
	data := bytes.Replace(builtin, []byte(strconv.Quote(builtinVersion(t))), []byte(`"`+version+`"`), 1)
	out, err := Sign(data, sequence, "Test release "+version, "test", key)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func testStore(t *testing.T, keys map[string]ed25519.PublicKey) *Store {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return NewStore(filepath.Join(dir, "rules/state.json"), keys)
}

func TestSignedUpdateRejectsTamperingAndUntrustedPublishers(t *testing.T) {
	key, keys := publisher(t)
	data := release(t, key, "test.2", BuiltinSequence+1)
	valid, err := Verify(data, keys)
	if err != nil || valid.Version() != "test.2" || valid.Sequence() != BuiltinSequence+1 {
		t.Fatalf("valid release rejected: %+v %v", valid, err)
	}
	if _, err := Verify(data, nil); err == nil {
		t.Fatal("untrusted publisher accepted")
	}
	_, otherKeys := publisher(t)
	if _, err := Verify(data, otherKeys); err == nil {
		t.Fatal("wrong publisher key accepted")
	}
	for _, field := range []string{"signature", "key-id", "payload", "digest", "schema", "capability", "sequence"} {
		t.Run(field, func(t *testing.T) {
			var e envelope
			if err := json.Unmarshal(data, &e); err != nil {
				t.Fatal(err)
			}
			switch field {
			case "signature":
				e.Signature[0] ^= 1
			case "key-id":
				e.KeyID = "other"
			case "payload":
				e.Payload[0] ^= 1
			default:
				var p payload
				if err := json.Unmarshal(e.Payload, &p); err != nil {
					t.Fatal(err)
				}
				switch field {
				case "digest":
					p.SHA256 = strings.Repeat("0", 64)
				case "schema":
					p.FormatVersion = 999
				case "capability":
					p.Pack = bytes.Replace(p.Pack, []byte(`"user_caches"`), []byte(`"system_root"`), 1)
					digest := sha256.Sum256(p.Pack)
					p.SHA256 = hex.EncodeToString(digest[:])
				case "sequence":
					p.Sequence = 0
				}
				e.Payload, _ = json.Marshal(p)
				e.Signature = ed25519.Sign(key, signedMessage(e.KeyID, e.Payload))
			}
			changed, _ := json.Marshal(e)
			if _, err := Verify(changed, keys); err == nil {
				t.Fatalf("invalid %s was accepted", field)
			}
		})
	}
	if _, err := Verify(make([]byte, MaxUpdateBytes+1), keys); err == nil {
		t.Fatal("oversized update accepted")
	}
	if _, err := Sign(builtin, BuiltinSequence, "test", "test", key); err == nil {
		t.Fatal("old release sequence signed")
	}
}

func TestInstallRestartRollbackAndReplayProtection(t *testing.T) {
	key, keys := publisher(t)
	store := testStore(t, keys)
	initial, err := store.Load()
	if err != nil || initial.Downloaded || initial.CanRollback || initial.Set == nil {
		t.Fatalf("missing builtin fallback: %+v %v", initial, err)
	}
	first, _ := Verify(release(t, key, "test.2", BuiltinSequence+1), keys)
	second, _ := Verify(release(t, key, "test.3", BuiltinSequence+2), keys)
	installed, err := store.Install(first)
	if err != nil || installed.Set.Version() != "test.2" || !installed.CanRollback {
		t.Fatalf("install failed: %+v %v", installed, err)
	}
	if _, err := store.Install(second); err != nil {
		t.Fatal(err)
	}
	restarted := NewStore(store.path, keys)
	current, err := restarted.Load()
	if err != nil || current.Set.Version() != "test.3" {
		t.Fatalf("restart lost current rules: %+v %v", current, err)
	}
	rolled, err := restarted.Rollback()
	if err != nil || rolled.Set.Version() != "test.2" || current.Set.Version() != "test.3" || initial.Set.Version() != builtinVersion(t) {
		t.Fatalf("rollback mutated another snapshot: %+v %v", rolled, err)
	}
	for _, u := range []*Update{first, second} {
		if err := restarted.Check(u); !errors.Is(err, ErrNoUpdate) {
			t.Fatalf("rollback allowed update replay: %v", err)
		}
	}
	rolled, err = restarted.Rollback()
	if err != nil || rolled.Downloaded || rolled.CanRollback {
		t.Fatalf("builtin rollback failed: %+v %v", rolled, err)
	}
	if _, err := restarted.Install(second); !errors.Is(err, ErrNoUpdate) {
		t.Fatalf("builtin rollback reset sequence: %v", err)
	}
	info, err := os.Stat(store.path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("rule state permissions: %v %v", info, err)
	}
}

func TestFailedUpdatePreservesStateAndCorruptionFallsBack(t *testing.T) {
	key, keys := publisher(t)
	store := testStore(t, keys)
	u, _ := Verify(release(t, key, "test.2", BuiltinSequence+1), keys)
	if _, err := store.Install(u); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(store.path)
	u.raw[len(u.raw)/2] ^= 1
	if _, err := store.Install(u); err == nil {
		t.Fatal("tampered review candidate installed")
	}
	after, _ := os.ReadFile(store.path)
	if !bytes.Equal(before, after) {
		t.Fatal("failed verification changed active state")
	}
	for _, data := range [][]byte{[]byte(`{broken`), []byte(`{}`), bytes.Replace(before, []byte(`"highest":`+strconv.FormatUint(BuiltinSequence+1, 10)), []byte(`"highest":1`), 1)} {
		if err := os.WriteFile(store.path, data, 0600); err != nil {
			t.Fatal(err)
		}
		fallback, err := store.Load()
		if err == nil || fallback.Set == nil || fallback.Downloaded || fallback.Set.Version() != builtinVersion(t) {
			t.Fatalf("corrupt state did not fall back visibly: %+v %v", fallback, err)
		}
	}
}

func TestBuiltinUpgradeTakesPrecedenceOverOlderDownload(t *testing.T) {
	key, keys := publisher(t)
	data := release(t, key, "old.download", BuiltinSequence+1)
	var e envelope
	var p payload
	if err := json.Unmarshal(data, &e); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		t.Fatal(err)
	}
	p.Sequence = BuiltinSequence - 1
	e.Payload, _ = json.Marshal(p)
	e.Signature = ed25519.Sign(key, signedMessage(e.KeyID, e.Payload))
	data, _ = json.Marshal(e)
	store := testStore(t, keys)
	if err := os.MkdirAll(filepath.Dir(store.path), 0700); err != nil {
		t.Fatal(err)
	}
	state, _ := json.Marshal(storedState{Version: 1, Highest: p.Sequence, Current: data})
	if err := os.WriteFile(store.path, state, 0600); err != nil {
		t.Fatal(err)
	}
	current, err := store.Load()
	if err != nil || current.Downloaded || current.Set.Version() != builtinVersion(t) {
		t.Fatalf("older download replaced upgraded builtin: %+v %v", current, err)
	}
	newer, _ := Verify(release(t, key, "newer", BuiltinSequence+2), keys)
	if _, err := store.Install(newer); err != nil {
		t.Fatalf("valid new update blocked after builtin upgrade: %v", err)
	}
}

func TestAtomicWriteFailureKeepsInstalledRules(t *testing.T) {
	key, keys := publisher(t)
	store := testStore(t, keys)
	first, _ := Verify(release(t, key, "test.2", BuiltinSequence+1), keys)
	second, _ := Verify(release(t, key, "test.3", BuiltinSequence+2), keys)
	if _, err := store.Install(first); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(store.path)
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0700)
	if f, err := os.CreateTemp(dir, "permission-probe-*"); err == nil {
		f.Close()
		os.Remove(f.Name())
		t.Skip("test runner bypasses write permissions")
	}
	if _, err := store.Install(second); err == nil {
		t.Fatal("failed state write reported installation success")
	}
	current, err := store.Load()
	if err != nil || current.Set.Version() != "test.2" {
		t.Fatalf("failed state write changed active rules: %+v %v", current, err)
	}
}

func TestStoreRejectsSymlinksAndWriteFailure(t *testing.T) {
	key, keys := publisher(t)
	store := testStore(t, keys)
	u, _ := Verify(release(t, key, "test.2", BuiltinSequence+1), keys)
	if err := os.MkdirAll(filepath.Dir(store.path), 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(filepath.Dir(store.path), "untouched")
	if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, store.path); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Install(u); err == nil {
		t.Fatal("symlink rule state overwritten")
	}
	data, _ := os.ReadFile(target)
	if string(data) != "keep" {
		t.Fatal("symlink target changed")
	}
	blocked := NewStore(filepath.Join(target, "state.json"), keys)
	if _, err := blocked.Install(u); err == nil {
		t.Fatal("write through a regular-file parent succeeded")
	}
}

func TestDownloadBoundsTransportAndVerifiesContent(t *testing.T) {
	key, keys := publisher(t)
	data := release(t, key, "test.2", BuiltinSequence+1)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/valid":
			w.Write(data)
		case "/oversized":
			w.Write(make([]byte, MaxUpdateBytes+1))
		case "/downgrade":
			http.Redirect(w, r, "http://example.invalid/rules", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	transport := server.Client().Transport
	u, err := download(context.Background(), server.URL+"/valid", keys, transport)
	if err != nil || u.Version() != "test.2" {
		t.Fatalf("valid download failed: %+v %v", u, err)
	}
	for _, path := range []string{"/oversized", "/downgrade", "/missing"} {
		if _, err := download(context.Background(), server.URL+path, keys, transport); err == nil {
			t.Fatalf("invalid download succeeded: %s", path)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := download(ctx, server.URL+"/valid", keys, transport); err == nil {
		t.Fatal("canceled download succeeded")
	}
	if _, err := download(context.Background(), "http://example.invalid", keys, transport); err == nil {
		t.Fatal("HTTP accepted")
	}
}
