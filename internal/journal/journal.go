// Package journal records Sweep's own operations in a local file.
// It never uploads logs. Values are trimmed and scrubbed so file contents,
// tokens, and the home-directory prefix are not stored.
package journal

import (
	"archive/zip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

const (
	logName     = "sweep.log"
	maxLogBytes = 256 << 10
	maxValue    = 240
)

// Info is the non-sensitive system note included in a feedback export.
type Info struct {
	App, Version, OS, Arch, Locale string
}

// Field is one key-value detail on a log line.
type Field struct{ Key, Value string }

// F returns a log field.
func F(key, value string) Field { return Field{Key: key, Value: value} }

// Logger appends to sweep.log and keeps one rotated backup.
type Logger struct {
	dir, home string
	now       func() time.Time
	mu        sync.Mutex
}

// Dir is the on-disk log directory. macOS uses ~/Library/Logs/Sweep.
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return dirFor(runtime.GOOS, home, config)
}

func dirFor(goos, home, config string) (string, error) {
	if goos == "darwin" {
		if home == "" {
			return "", errors.New("home directory is unavailable")
		}
		return filepath.Join(home, "Library", "Logs", "Sweep"), nil
	}
	if config == "" {
		return "", errors.New("config directory is unavailable")
	}
	return filepath.Join(config, "Sweep", "logs"), nil
}

// Open creates a logger that writes under dir. home is removed from values.
func Open(dir, home string) (*Logger, error) {
	if !filepath.IsAbs(dir) {
		return nil, errors.New("log directory must be absolute")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return nil, err
	}
	home = filepath.Clean(home)
	if home == "." || home == string(filepath.Separator) {
		home = ""
	}
	return &Logger{dir: dir, home: home}, nil
}

// Record appends one line. level is info or error. Secret-like fields are dropped.
func (l *Logger) Record(level, event string, fields ...Field) error {
	if l == nil {
		return nil
	}
	if level != "info" && level != "error" {
		level = "info"
	}
	event = cleanEvent(event)
	now := time.Now()
	if l.now != nil {
		now = l.now()
	}
	var b strings.Builder
	b.WriteString(now.UTC().Format("2006-01-02T15:04:05.000"))
	b.WriteString("Z ")
	b.WriteString(level)
	b.WriteByte(' ')
	b.WriteString(event)
	for _, f := range fields {
		key := fieldKey(f.Key)
		if key == "" || droppedKey[key] {
			continue
		}
		value := l.sanitize(f.Value)
		if value == "" {
			continue
		}
		b.WriteByte(' ')
		b.WriteString(key)
		b.WriteByte('=')
		b.WriteString(formatValue(value))
	}
	b.WriteByte('\n')
	return l.append(b.String())
}

// Export writes a zip the user chose, containing the log files and Info.
func (l *Logger) Export(dest string, info Info) error {
	if l == nil {
		return Export("", dest, info)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return exportDir(l.dir, dest, info)
}

// Export writes a feedback zip. An empty dir still writes the system note.
func Export(dir, dest string, info Info) error {
	return exportDir(dir, dest, info)
}

func (l *Logger) append(line string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.MkdirAll(l.dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(l.dir, logName)
	if err := rotate(path, int64(len(line))); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Chmod(0600); err != nil {
		return err
	}
	if _, err := f.WriteString(line); err != nil {
		return err
	}
	return f.Sync()
}

func rotate(path string, extra int64) error {
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return errors.New("log file must be a regular file")
	}
	if fi.Size()+extra <= maxLogBytes {
		return nil
	}
	backup := path + ".1"
	if bfi, err := os.Lstat(backup); err == nil {
		if !bfi.Mode().IsRegular() {
			return errors.New("log file must be a regular file")
		}
		if err := os.Remove(backup); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(path, backup)
}

func exportDir(dir, dest string, info Info) error {
	dest = filepath.Clean(dest)
	if dest == "" || dest == "." || strings.ContainsRune(dest, 0) {
		return errors.New("missing export destination")
	}
	parent := filepath.Dir(dest)
	if parent == "" {
		return errors.New("missing export destination")
	}
	cleanDir := ""
	if dir != "" {
		cleanDir = filepath.Clean(dir)
		if dest == cleanDir || strings.HasPrefix(dest, cleanDir+string(filepath.Separator)) {
			return errors.New("export destination must be outside the log directory")
		}
	}
	names := []string{logName, logName + ".1"}
	var include []string
	var notes []string
	if cleanDir == "" {
		notes = append(notes, "logs: unavailable")
	} else if fi, err := os.Lstat(cleanDir); err != nil || !fi.IsDir() {
		notes = append(notes, "logs: unavailable")
	} else {
		for _, name := range names {
			path := filepath.Join(cleanDir, name)
			fi, err := os.Lstat(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if !fi.Mode().IsRegular() {
				notes = append(notes, name+" skipped")
				continue
			}
			include = append(include, name)
		}
	}
	if fi, err := os.Lstat(dest); err == nil && !fi.Mode().IsRegular() {
		return errors.New("export destination must be a regular file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tmp, err := os.CreateTemp(parent, ".sweep-feedback-*.zip")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
		}
	}()
	zw := zip.NewWriter(tmp)
	entry, err := zw.Create("environment.txt")
	if err != nil {
		return err
	}
	if _, err := io.WriteString(entry, environmentText(info, notes)); err != nil {
		return err
	}
	for _, name := range include {
		if err := addLog(zw, filepath.Join(cleanDir, name), "logs/"+name); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := tmp.Chmod(0600); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return err
	}
	ok = true
	return os.Chmod(dest, 0600)
}

func addLog(zw *zip.Writer, path, name string) error {
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return errors.New("log file must be a regular file")
	}
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, io.LimitReader(f, maxLogBytes))
	return err
}

func environmentText(info Info, notes []string) string {
	app := oneLine(info.App)
	if app == "" {
		app = "Sweep"
	}
	version := oneLine(info.Version)
	if version == "" {
		version = "unknown"
	}
	var b strings.Builder
	b.WriteString("app: ")
	b.WriteString(app)
	b.WriteString("\nversion: ")
	b.WriteString(version)
	b.WriteString("\nos: ")
	b.WriteString(orUnknown(oneLine(info.OS)))
	b.WriteString("\narch: ")
	b.WriteString(orUnknown(oneLine(info.Arch)))
	b.WriteString("\nlocale: ")
	b.WriteString(orUnknown(oneLine(info.Locale)))
	b.WriteByte('\n')
	for _, note := range notes {
		note = oneLine(note)
		if note == "" {
			continue
		}
		b.WriteString(note)
		b.WriteByte('\n')
	}
	return b.String()
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.TrimSpace(sanitizeSecrets(s))
}

var (
	eventName    = regexp.MustCompile(`^[a-z][a-z0-9.]{0,40}$`)
	fieldName    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	simpleValue  = regexp.MustCompile(`^[A-Za-z0-9_./:~+-]+$`)
	secretAssign = regexp.MustCompile(`(?i)\b((?:api[_-]?key|access[_-]?token|refresh[_-]?token|token|password|passwd|secret|authorization|cookie)\s*[=:]\s*)\S+`)
	secretBearer = regexp.MustCompile(`(?i)\b(bearer\s+)\S+`)
	secretToken  = regexp.MustCompile(`\b(?:sk-|ghp_|github_pat_|xox[baprs]-|AKIA)[A-Za-z0-9_\-]{8,}`)
	droppedKey   = map[string]bool{
		"content": true, "token": true, "secret": true, "password": true, "passwd": true,
		"authorization": true, "cookie": true, "env": true, "body": true,
		"home": true, "hostname": true, "username": true,
	}
)

func cleanEvent(s string) string {
	if eventName.MatchString(s) {
		return s
	}
	return "event"
}

func fieldKey(s string) string {
	if fieldName.MatchString(s) {
		return s
	}
	return ""
}

func formatValue(v string) string {
	if simpleValue.MatchString(v) {
		return v
	}
	return strconv.Quote(v)
}

func (l *Logger) sanitize(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = redactHome(s, l.home)
	s = sanitizeSecrets(s)
	if utf8.RuneCountInString(s) > maxValue {
		runes := []rune(s)
		s = string(runes[:maxValue]) + "…"
	}
	return strings.TrimSpace(s)
}

func sanitizeSecrets(s string) string {
	s = secretAssign.ReplaceAllString(s, "${1}[redacted]")
	s = secretBearer.ReplaceAllString(s, "${1}[redacted]")
	return secretToken.ReplaceAllString(s, "[redacted]")
}

func redactHome(s, home string) string {
	if home == "" || home == "." || home == string(filepath.Separator) {
		return s
	}
	var b strings.Builder
	for {
		i := strings.Index(s, home)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		after := i + len(home)
		if after < len(s) {
			switch s[after] {
			case '/', ' ', ':', '"', '\'', ',', ';':
			default:
				b.WriteString(s[:after])
				s = s[after:]
				continue
			}
		}
		b.WriteString(s[:i])
		b.WriteByte('~')
		s = s[after:]
	}
}
