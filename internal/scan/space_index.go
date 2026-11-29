package scan

import (
	"path/filepath"
	"slices"
	"strings"
)

const (
	maxSpaceItems = 100000
	maxSpaceDirs  = 10000
	maxSpaceText  = 8 << 20
)

// SpaceIndex stores a bounded, immutable measurement hierarchy. Reading a
// directory creates a display projection without accessing the filesystem.
// It contains no file identities or credentials authorizing deletion.
type SpaceIndex struct {
	root        string
	rootResult  Result
	directories map[string]*spaceDirectory
	items, text int
	itemLimit   int
	limited     bool
}

type spaceDirectory struct {
	items              []spaceItem
	logical, allocated int64
	allocatedKnown     bool
	skipped            int
	truncated          bool
}

type spaceItem struct {
	name            string
	size, allocated int64
	allocatedKnown  bool
	state           ScanState
	directory       bool
}

func newSpaceIndex(root string, limit int) *SpaceIndex {
	return &SpaceIndex{root: root, itemLimit: limit, directories: make(map[string]*spaceDirectory)}
}

func (s *SpaceIndex) directory(path string) *spaceDirectory {
	if len(s.directories) >= maxSpaceDirs || s.text+len(path) > maxSpaceText {
		s.limited = true
		return nil
	}
	d := &spaceDirectory{}
	s.directories[path] = d
	s.text += len(path)
	return d
}

func (s *SpaceIndex) add(d *spaceDirectory, e Entry) {
	if d == nil {
		return
	}
	if s.items >= maxSpaceItems || s.text+len(e.Name) > maxSpaceText || len(d.items) >= s.itemLimit {
		d.truncated, s.limited = true, true
		return
	}
	d.items = append(d.items, spaceItem{name: e.Name, size: e.Size, allocated: e.Allocated, allocatedKnown: e.AllocatedKnown, state: e.State, directory: e.Directory})
	s.items++
	s.text += len(e.Name)
}

// Root is the scope measured in this snapshot.
func (s *SpaceIndex) Root() string { return s.root }

// Limited reports that some directory details exceeded the memory budget.
// It does not mean that their measured totals are incomplete.
func (s *SpaceIndex) Limited() bool { return s.limited }

// Directory projects retained children, including partial/unreadable states.
// A false return means details were not retained, never an empty directory.
func (s *SpaceIndex) Directory(path string) (Result, bool) {
	if path == s.root {
		return s.rootResult, true
	}
	d, ok := s.directories[path]
	if !ok {
		return Result{}, false
	}
	r := Result{Entries: make([]Entry, 0, len(d.items)), Allocated: d.allocated, AllocatedKnown: d.allocatedKnown, Skipped: d.skipped, Truncated: d.truncated}
	if d.skipped > 0 {
		r.Warnings = []string{"部分内容无法读取：" + path}
	}
	for _, item := range d.items {
		r.Entries = append(r.Entries, Entry{Path: filepath.Join(path, item.name), Root: path, Name: item.name,
			Size: item.size, Allocated: item.allocated, AllocatedKnown: item.allocatedKnown, State: item.state, Directory: item.directory, Category: "空间占用"})
	}
	slices.SortFunc(r.Entries, func(a, b Entry) int {
		if a.Size > b.Size {
			return -1
		}
		if a.Size < b.Size {
			return 1
		}
		return strings.Compare(a.Path, b.Path)
	})
	return r, true
}
