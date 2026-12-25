package scan

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/amlun/sweep/internal/rules"
)

// policyHoldError is a conservative retention the user may override.
// Safety failures stay ordinary errors and cannot be overridden.
type policyHoldError struct{ reason string }

func (e policyHoldError) Error() string { return e.reason }

// PolicyHold marks a retention reason the user can accept in the review UI.
func PolicyHold(reason string) error {
	if reason == "" {
		return errors.New("kept")
	}
	return policyHoldError{reason: reason}
}

func holdReason(err error) (string, bool) {
	var hold policyHoldError
	if errors.As(err, &hold) && hold.reason != "" {
		return hold.reason, true
	}
	return "", false
}

func knownRunningHold(note string) bool {
	running := strings.Contains(note, "正在运行") || strings.Contains(note, "运行中")
	return running && !strings.Contains(note, "无法确认")
}

func confirmableHold(note string) bool {
	if knownRunningHold(note) {
		return true
	}
	return strings.Contains(note, "无法确认") && (strings.Contains(note, "是否在运行") || strings.Contains(note, "应用运行状态") || strings.Contains(note, "文件占用"))
}

// overrideAllows reports whether reason was included in the warning the user accepted.
func overrideAllows(e Entry, reason string) bool {
	if !e.Override || reason == "" || e.PolicyHold == "" {
		return false
	}
	if reason == e.PolicyHold {
		return true
	}
	allowed := map[string]bool{}
	for _, line := range strings.Split(e.PolicyHold, "\n") {
		if line != "" {
			allowed[line] = true
		}
	}
	for _, line := range strings.Split(reason, "\n") {
		if line == "" {
			continue
		}
		if !allowed[line] {
			return false
		}
	}
	return true
}

func acceptHold(e Entry, err error) bool {
	reason, ok := holdReason(err)
	return ok && overrideAllows(e, reason)
}

// holdScan keeps walking after an accepted policy hold so later safety checks still run.
type holdScan struct {
	entry   Entry
	reasons []string
}

func (h *holdScan) keep(err error) error {
	if err == nil {
		return nil
	}
	reason, ok := holdReason(err)
	if !ok {
		return err
	}
	for _, line := range strings.Split(reason, "\n") {
		if line == "" || overrideAllows(h.entry, line) {
			continue
		}
		if !slices.Contains(h.reasons, line) {
			h.reasons = append(h.reasons, line)
		}
	}
	return nil
}

func (h *holdScan) err() error {
	if len(h.reasons) == 0 {
		return nil
	}
	return PolicyHold(strings.Join(h.reasons, "\n"))
}

// PolicyKept is a policy retention with a removal snapshot. It stays unselected
// until the user confirms. Safety blocks leave PolicyHold empty.
func (e Entry) PolicyKept() bool {
	return !e.Removable && !e.Override && !e.trash && e.PolicyHold != "" && e.info != nil && (e.policy != nil || e.aiPolicy != nil)
}

// ConfirmedHold is a policy retention the user chose after the warning.
func (e Entry) ConfirmedHold() bool {
	return !e.Removable && e.Override && !e.trash && e.PolicyHold != "" && e.info != nil && (e.policy != nil || e.aiPolicy != nil)
}

func removalAuthorized(e Entry) bool {
	return e.Removable || e.ConfirmedHold()
}

// HoldForPolicy marks an existing removal snapshot as a policy retention.
// Entries without a snapshot are returned unchanged.
func HoldForPolicy(e Entry, reason string) Entry {
	if e.info == nil || e.trash || reason == "" {
		return e
	}
	e.Removable = false
	e.Override = false
	e.PolicyHold = reason
	e.Note = reason
	if e.policy == nil && e.aiPolicy == nil {
		e.policy = &cleanupPolicy{scope: rules.Cleanup{Root: e.Root, ID: e.RuleID, Name: e.RuleName}, version: e.RuleVersion}
	}
	return e
}

const retentionHoldText = "仍在保留期限内，已保留"

func holdRecent(e Entry) Entry {
	e.Removable = false
	e.Note = retentionHoldText
	e.PolicyHold = retentionHoldText
	return e
}

// withHoldSnapshot captures a removal snapshot for a confirmable hold.
// Open files, links, and protected descendants stay blocked.
func withHoldSnapshot(ctx context.Context, root, path string, e Entry, p *cleanupPolicy, files *openFileLookup, tick func(int64)) Entry {
	if p == nil || !confirmableHold(e.Note) || e.info != nil || path != root && !within(root, path) {
		return e
	}
	if IsProtected(path, p.protected) || containsProtectedDescendant(path, p.protected) {
		return e
	}
	if err := securePath(path); err != nil {
		return e
	}
	fi, err := os.Lstat(path)
	// A directory's link count includes "." and "..". Only a regular file with
	// extra links is a hard link that must stay blocked.
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() && hasMultipleLinks(fi) {
		return e
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || differentDevice(rootInfo, fi) {
		return e
	}
	snap, err := snapshot(ctx, path, tick, 0)
	if err != nil {
		return e
	}
	after, err := os.Lstat(path)
	if err != nil || !unchanged(fi, after) {
		return e
	}
	e.Size = snap.size
	e.Modified = fi.ModTime()
	e.Directory = fi.IsDir()
	e.info = fi
	e.fingerprint = snap.fingerprint
	e.Removable = false
	if !p.cutoff.IsZero() && snap.newest.After(p.cutoff) {
		e.Note += "\n" + retentionHoldText
	}
	e.PolicyHold = e.Note
	return checkOccupancy(ctx, e, files)
}
