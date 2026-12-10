// Package scan discovers maintenance candidates without modifying the filesystem.
package scan

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/amlun/sweep/internal/rules"
)

// Mode selects a read-only discovery workflow.
type Mode string

const (
	Smart        Mode = "smart"
	Deep         Mode = "deep"
	Applications Mode = "applications"
	Large        Mode = "large"
	Old          Mode = "old"
	Duplicates   Mode = "duplicates"
	Space        Mode = "space"
	Startup      Mode = "startup"
	Trash        Mode = "trash"
	AI           Mode = "ai"
)

// Options controls bounded discovery. Scope must be an explicitly chosen directory.
type Options struct {
	Mode               Mode
	Home, Scope        string
	MinSize            int64
	OldDays, CacheDays int
	Limit              int
	Now                time.Time
	ProtectedPaths     []string
	Rules              *rules.Set // nil uses the bundled immutable rule set
	// Process reports whether any named executable is running. known is false
	// when the check itself fails; callers keep the cache in that case.
	Process func(context.Context, []string) (running, known bool, err error)
	// RunningBundles lists bundle IDs of applications that are running.
	// known is false when the list could not be collected.
	RunningBundles func(context.Context) (map[string]struct{}, bool, error)
	// OpenFile reports whether a process currently holds path open.
	OpenFile func(context.Context, string) (open, known bool, err error)
	// InstalledBundleIDs returns fresh known owners. A nil error certifies complete
	// coverage; incomplete discovery must return an error even with known owners.
	InstalledBundleIDs func(context.Context) (map[string]struct{}, error)
	// ProjectRoots are user-registered directories searched for build
	// artifacts during deep cleanup; ProjectIdleDays < 1 uses 30.
	ProjectRoots    []string
	ProjectIdleDays int
	// AIPaths overrides known tool storage roots. Missing keys use Home-based
	// defaults. Only the AI workflow consumes these explicitly scoped locations.
	AIPaths   map[string]string
	bundles   *bundleLookup
	openFiles *openFileLookup
	policy    *cleanupPolicy
	location  func(string, string)
}

func (o Options) locate(path, phase string) {
	if o.location != nil {
		o.location(path, phase)
	}
}

// Entry is an immutable scan snapshot. Removal uses Recycle or EmptyTrash.
type Entry struct {
	Path, Root, Name, Category, Note string
	BundleID, Version                string
	RuleID, RuleName, RuleVersion    string
	AI                               *AIInfo
	Size                             int64
	Allocated                        int64 // allocated blocks, only meaningful when AllocatedKnown
	AllocatedKnown                   bool
	Modified                         time.Time
	Removable                        bool
	Directory                        bool
	State                            ScanState // populated by read-only space measurements
	Keep                             *Entry    // retained original of a duplicate group
	info                             os.FileInfo
	fingerprint                      [32]byte
	digest                           [32]byte
	hashed                           bool
	trash                            bool // only live Trash scans authorize permanent deletion
	policy                           *cleanupPolicy
	aiPolicy                         aiEntryPolicy
}

// ScanState distinguishes measured zero bytes from incomplete or missing data.
type ScanState string

const (
	Complete    ScanState = "complete"
	Partial     ScanState = "partial"
	Unavailable ScanState = "unavailable"
)

// Progress is coalesced by the caller; it contains no list of visited paths.
type Progress struct {
	Files      int64
	Bytes      int64
	Phase      string
	Path       string
	Candidates int
	Elapsed    time.Duration
}

// Result distinguishes complete results from partial or canceled scans.
type Result struct {
	Space               *SpaceIndex // read-only hierarchy, only populated by Space scans
	RuleVersion         string
	Entries             []Entry
	Visited, Bytes      int64
	Allocated           int64 // deduplicated allocated blocks for a space directory
	AllocatedKnown      bool
	Skipped             int
	PermissionDenied    bool
	Warnings            []string
	Truncated, Canceled bool
	Duration            time.Duration
}

func (r *Result) warn(message string) {
	r.Skipped++
	if len(r.Warnings) < 6 {
		r.Warnings = append(r.Warnings, message)
	}
}

func (r *Result) warnError(err error) {
	if errors.Is(err, os.ErrPermission) {
		r.PermissionDenied = true
	}
	r.warn(err.Error())
}
