package rules

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const maxStateBytes = MaxUpdateBytes*2 + 4096

var ErrNoUpdate = errors.New("规则包序号不高于已安装版本")

type storedState struct {
	Version  int             `json:"version"`
	Highest  uint64          `json:"highest"`
	Current  json.RawMessage `json:"current,omitempty"`
	Previous json.RawMessage `json:"previous,omitempty"`
}

// Snapshot holds one immutable scan policy and its display metadata.
type Snapshot struct {
	Set         *Set
	Summary     string
	Downloaded  bool
	CanRollback bool
}

// Store serializes rule changes. Current, previous and replay protection are
// committed together; a failed write cannot activate half an update.
type Store struct {
	mu      sync.Mutex
	path    string
	trusted map[string]ed25519.PublicKey
}

func StorePath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "Sweep", "rules", "state.json"), nil
}

func NewStore(path string, trusted map[string]ed25519.PublicKey) *Store {
	keys := make(map[string]ed25519.PublicKey, len(trusted))
	for id, key := range trusted {
		keys[id] = append(ed25519.PublicKey(nil), key...)
	}
	return &Store{path: path, trusted: keys}
}

func (s *Store) CanImport() bool { return len(s.trusted) > 0 }

func checkPath(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("规则存储路径无效")
	}
	current := string(filepath.Separator)
	for _, part := range strings.Split(strings.TrimPrefix(path, current), string(filepath.Separator)) {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("规则文件路径不能包含符号链接")
		}
	}
	return nil
}

func readRegular(path string, limit int64) ([]byte, error) {
	if err := checkPath(path); err != nil {
		return nil, err
	}
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() > limit {
		return nil, errors.New("规则文件必须是大小受限的普通文件")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !after.Mode().IsRegular() || !os.SameFile(before, after) {
		return nil, errors.New("规则文件读取期间发生变化")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errors.New("规则文件超过大小上限")
	}
	return data, err
}

func (s *Store) read() (storedState, error) {
	state := storedState{Version: 1, Highest: BuiltinSequence}
	data, err := readRegular(s.path, maxStateBytes)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	state = storedState{}
	if err := strictJSON(data, &state); err != nil {
		return state, err
	}
	if state.Version != 1 || state.Highest == 0 {
		return state, errors.New("规则存储版本或序号无效")
	}
	for _, raw := range []json.RawMessage{state.Current, state.Previous} {
		if len(raw) == 0 {
			continue
		}
		u, err := Verify(raw, s.trusted)
		if err != nil {
			return state, err
		}
		if u.sequence > state.Highest {
			return state, errors.New("规则安装序号不一致")
		}
	}
	state.Highest = max(state.Highest, BuiltinSequence)
	return state, nil
}

func snapshot(state storedState, trusted map[string]ed25519.PublicKey) (Snapshot, error) {
	set, err := Builtin()
	if err != nil {
		return Snapshot{}, err
	}
	out := Snapshot{Set: set, Summary: "随应用提供的内置规则"}
	if len(state.Current) > 0 {
		u, err := Verify(state.Current, trusted)
		if err != nil {
			return out, err
		}
		if u.sequence <= BuiltinSequence {
			return out, nil
		}
		out = Snapshot{u.set, u.summary, true, true}
	}
	return out, nil
}

// Load re-verifies persisted artifacts. Corruption never replaces the builtin
// policy with untrusted data; the returned error remains available to the UI.
func (s *Store) Load() (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.read()
	if err != nil {
		fallback, builtinErr := snapshot(storedState{}, s.trusted)
		return fallback, errors.Join(fmt.Errorf("已使用内置规则：%w", err), builtinErr)
	}
	return snapshot(state, s.trusted)
}

// ReadUpdate loads an artifact from a user-selected file without importing keys.
func (s *Store) ReadUpdate(path string) (*Update, error) {
	data, err := readRegular(path, MaxUpdateBytes)
	if err != nil {
		return nil, err
	}
	return Verify(data, s.trusted)
}

func (s *Store) Download(ctx context.Context, rawURL string) (*Update, error) {
	return Download(ctx, rawURL, s.trusted)
}

func (s *Store) check(state storedState, u *Update) error {
	if u == nil {
		return errors.New("缺少规则更新")
	}
	verified, err := Verify(u.raw, s.trusted)
	if err != nil {
		return err
	}
	if verified.sequence <= state.Highest {
		return ErrNoUpdate
	}
	return nil
}

func (s *Store) Check(u *Update) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.read()
	if err != nil {
		return err
	}
	return s.check(state, u)
}

// Install rechecks signatures and sequence after review, then commits once.
func (s *Store) Install(u *Update) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.read()
	if err != nil {
		return Snapshot{}, err
	}
	if err := s.check(state, u); err != nil {
		return Snapshot{}, err
	}
	state.Previous, state.Current = state.Current, append([]byte(nil), u.raw...)
	state.Highest = u.sequence
	if err := s.write(state); err != nil {
		return Snapshot{}, err
	}
	return snapshot(state, s.trusted)
}

// Rollback is explicit and never lowers the highest accepted sequence.
func (s *Store) Rollback() (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.read()
	if err != nil {
		return Snapshot{}, err
	}
	if len(state.Current) == 0 {
		return Snapshot{}, errors.New("当前已使用内置规则")
	}
	state.Current, state.Previous = state.Previous, nil
	if err := s.write(state); err != nil {
		return Snapshot{}, err
	}
	return snapshot(state, s.trusted)
}

func (s *Store) write(state storedState) error {
	if err := checkPath(s.path); err != nil {
		return err
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if len(data) > maxStateBytes {
		return errors.New("规则状态超过大小上限")
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".rules-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), s.path)
}
