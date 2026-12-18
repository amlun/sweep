package ui

import (
	"context"
	"errors"
	"maps"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/amlun/sweep/internal/apps"
	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/journal"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
)

const maxLoggedFailures = 40

func (a *app) openLogs() {
	dir, err := journal.Dir()
	if err != nil {
		return
	}
	logs, err := journal.Open(dir, a.home)
	if err != nil {
		return
	}
	a.logs = logs
}

func (a *app) writeLog(level, event string, fields ...journal.Field) {
	if a == nil || a.logs == nil {
		return
	}
	_ = a.logs.Record(level, event, fields...)
}

func (a *app) logInfo(event string, fields ...journal.Field) {
	a.writeLog("info", event, fields...)
}

func (a *app) logError(event string, err error, fields ...journal.Field) {
	if err != nil {
		fields = append(append([]journal.Field{}, fields...), journal.F("error", err.Error()))
	}
	a.writeLog("error", event, fields...)
}

func (a *app) noteStartup() {
	version := a.version
	if version == "" {
		version = "unknown"
	}
	a.logInfo("startup",
		journal.F("version", version),
		journal.F("os", runtime.GOOS),
		journal.F("arch", runtime.GOARCH),
		journal.F("locale", string(i18n.Current())),
	)
	if a.configProblem != "" {
		a.logError("settings.load", errors.New(a.configProblem), journal.F("item", a.configPath))
	}
}

func (a *app) logScanStart(mode page, scope string) {
	a.logInfo("scan.start", journal.F("mode", string(mode)), journal.F("scope", scope))
}

func (a *app) logScan(mode page, scope string, result scan.Result) {
	a.logInfo("scan.finish",
		journal.F("mode", string(mode)),
		journal.F("scope", scope),
		journal.F("visited", strconv.FormatInt(result.Visited, 10)),
		journal.F("entries", strconv.Itoa(len(result.Entries))),
		journal.F("skipped", strconv.Itoa(result.Skipped)),
		journal.F("truncated", strconv.FormatBool(result.Truncated)),
		journal.F("canceled", strconv.FormatBool(result.Canceled)),
		journal.F("permission_denied", strconv.FormatBool(result.PermissionDenied)),
		journal.F("duration_ms", strconv.FormatInt(result.Duration.Milliseconds(), 10)),
	)
	if result.PermissionDenied && len(result.Warnings) == 0 {
		a.logError("scan.warning", errors.New("permission denied"), journal.F("mode", string(mode)), journal.F("scope", scope))
	}
	for _, warning := range result.Warnings {
		a.logError("scan.warning", errors.New(warning), journal.F("mode", string(mode)), journal.F("scope", scope))
	}
}

func (a *app) logRecycleStart(p page, entries []scan.Entry) {
	var bytes int64
	for _, e := range entries {
		bytes += e.Size
	}
	a.logInfo("recycle.start", journal.F("page", string(p)), journal.F("count", strconv.Itoa(len(entries))), journal.F("bytes", strconv.FormatInt(bytes, 10)))
}

func (a *app) logRecycle(p page, report scan.RecycleReport) {
	a.logInfo("recycle.finish",
		journal.F("page", string(p)),
		journal.F("moved", strconv.Itoa(report.Moved)),
		journal.F("failed", strconv.Itoa(len(report.Failed))),
		journal.F("unprocessed", strconv.Itoa(report.Unprocessed)),
		journal.F("canceled", strconv.FormatBool(report.Canceled)),
		journal.F("bytes", strconv.FormatInt(report.Bytes, 10)),
	)
	a.logItemErrors("recycle.item", report.Failed, journal.F("page", string(p)))
}

func (a *app) logTrashStart(count int) {
	a.logInfo("trash.start", journal.F("count", strconv.Itoa(count)))
}

func (a *app) logTrash(report scan.EmptyReport) {
	a.logInfo("trash.finish",
		journal.F("removed", strconv.Itoa(len(report.Removed))),
		journal.F("failed", strconv.Itoa(len(report.Failed))),
		journal.F("canceled", strconv.FormatBool(report.Canceled)),
		journal.F("bytes", strconv.FormatInt(report.Bytes, 10)),
	)
	a.logItemErrors("trash.item", report.Failed)
}

func (a *app) logUninstallStart(count int) {
	a.logInfo("uninstall.start", journal.F("apps", strconv.Itoa(count)))
}

func (a *app) logUninstall(outcome apps.Outcome) {
	a.logInfo("uninstall.finish",
		journal.F("removed", strconv.Itoa(len(outcome.RemovedApps))),
		journal.F("moved", strconv.Itoa(outcome.Moved)),
		journal.F("failed", strconv.Itoa(len(outcome.Failed))),
		journal.F("unprocessed", strconv.Itoa(outcome.Unprocessed)),
		journal.F("canceled", strconv.FormatBool(outcome.Canceled)),
		journal.F("bytes", strconv.FormatInt(outcome.Bytes, 10)),
	)
	a.logItemErrors("uninstall.item", outcome.Failed)
}

func (a *app) logUninstallNotes(plan apps.Plan) {
	logged, omitted := 0, 0
	for _, g := range plan.Groups {
		for _, warning := range g.Warnings {
			if logged >= maxLoggedFailures {
				omitted++
				continue
			}
			logged++
			a.logInfo("uninstall.note", journal.F("app", g.Application.Name), journal.F("item", g.Application.Path), journal.F("detail", warning))
		}
	}
	if omitted > 0 {
		a.logInfo("uninstall.note", journal.F("omitted", strconv.Itoa(omitted)))
	}
}

func (a *app) logStartupToggle(path string, on bool, err error) {
	fields := []journal.Field{journal.F("item", path), journal.F("enabled", strconv.FormatBool(on))}
	if err != nil {
		a.logError("startup.toggle", err, fields...)
		return
	}
	a.logInfo("startup.toggle", fields...)
}

func (a *app) logAppsIndex(action string, err error) {
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return
	}
	a.logError("apps.index", err, journal.F("action", action))
}

// logProjectAdd records a rejected project folder. A nil error means the list is full.
func (a *app) logProjectAdd(path string, err error) {
	if err == nil {
		err = errors.New("too many project roots")
	}
	a.logError("project.add", err, journal.F("item", path))
}

// logAIStorage records a rejected tool location. A nil error means the path is not a real directory.
func (a *app) logAIStorage(tool, path string, err error) {
	if err == nil {
		err = errors.New("storage directory is not available")
	}
	a.logError("ai.storage", err, journal.F("tool", tool), journal.F("item", path))
}

func (a *app) logProtectionLimit() {
	a.logError("protection.limit", errors.New("protection list is full"))
}

func (a *app) logUpdate(action, version string, err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	var fields []journal.Field
	if version != "" {
		fields = append(fields, journal.F("version", version))
	}
	a.logError("update."+action, err, fields...)
}

func (a *app) logOpen(target string, err error) {
	if err != nil {
		a.logError("system.open", err, journal.F("target", target))
	}
}

func (a *app) noteMonitor(status system.Status) {
	if len(status.Errors) == 0 {
		if a.monitorLogged != "" {
			a.logInfo("monitor.recovered")
			a.monitorLogged = ""
		}
		return
	}
	keys := slices.Sorted(maps.Keys(status.Errors))
	var b strings.Builder
	for _, key := range keys {
		b.WriteString(key)
		b.WriteByte('=')
		b.WriteString(status.Errors[key])
		b.WriteByte('\n')
	}
	sig := b.String()
	if sig == a.monitorLogged {
		return
	}
	a.monitorLogged = sig
	for _, key := range keys {
		a.logError("monitor.sample", errors.New(status.Errors[key]), journal.F("metric", key))
	}
}

// logItemErrors records each failure on its own line. The cleanup reports join
// the target and the cause with a fullwidth colon; those stay separate fields.
func (a *app) logItemErrors(event string, failed []string, extra ...journal.Field) {
	n := len(failed)
	limit := n
	if limit > maxLoggedFailures {
		limit = maxLoggedFailures
	}
	for _, item := range failed[:limit] {
		target, reason := splitItemError(item)
		fields := append([]journal.Field{}, extra...)
		if target != "" {
			fields = append(fields, journal.F("item", target))
		}
		if reason == "" {
			reason = item
		}
		a.logError(event, errors.New(reason), fields...)
	}
	if n > maxLoggedFailures {
		fields := append([]journal.Field{}, extra...)
		a.logError(event, errors.New("additional failures omitted"), append(fields, journal.F("omitted", strconv.Itoa(n-maxLoggedFailures)))...)
	}
}

func splitItemError(s string) (item, reason string) {
	const sep = "："
	if i := strings.Index(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):]
	}
	return "", s
}
