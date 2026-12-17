package i18n

import (
	"os"
	"strings"
	"sync/atomic"
)

// Lang is a catalog tag such as "zh" or "en".
type Lang string

const (
	Chinese Lang = "zh"
	English Lang = "en"
)

var current atomic.Value // Lang
var locked atomic.Bool

func init() {
	current.Store(Lang(fallbackLang))
}

// Current returns the active UI language catalog tag.
func Current() Lang {
	if v, ok := current.Load().(Lang); ok && v != "" {
		return v
	}
	return Lang(fallbackLang)
}

// Set selects a catalog tag. Unknown tags fall back to English.
func Set(lang Lang) {
	loadCatalog()
	locked.Store(true)
	if _, ok := catalogs[string(lang)]; ok {
		current.Store(lang)
		return
	}
	current.Store(Lang(fallbackLang))
}

// Init chooses the UI language from the process environment.
func Init() {
	SyncFromPreferred(envPrefs())
}

func envPrefs() []string {
	var prefs []string
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			prefs = append(prefs, v)
		}
	}
	if v := strings.TrimSpace(os.Getenv("LANGUAGE")); v != "" {
		for _, part := range strings.Split(v, ":") {
			if part = strings.TrimSpace(part); part != "" {
				prefs = append(prefs, part)
			}
		}
	}
	return prefs
}

// SyncFromLocale selects the catalog matching a BCP 47 tag.
// If that language has no catalog, English is used.
func SyncFromLocale(tag string) {
	SyncFromPreferred([]string{tag})
}

// SyncFromPreferred selects the first preferred language that has a catalog.
// If none match, the UI language is English.
func SyncFromPreferred(tags []string) {
	loadCatalog()
	if locked.Load() {
		return
	}
	for _, raw := range tags {
		if lang, ok := matchCatalog(raw); ok {
			current.Store(Lang(lang))
			return
		}
	}
	current.Store(Lang(fallbackLang))
}

func matchCatalog(raw string) (string, bool) {
	tag := normalizeTag(raw)
	if tag == "" || tag == "c" || tag == "posix" {
		return "", false
	}
	if _, ok := catalogs[tag]; ok {
		return tag, true
	}
	parts := strings.Split(tag, "-")
	for i := len(parts) - 1; i >= 1; i-- {
		cand := strings.Join(parts[:i], "-")
		if _, ok := catalogs[cand]; ok {
			return cand, true
		}
	}
	base := parts[0]
	for _, lang := range langs {
		if lang == base || strings.HasPrefix(lang, base+"-") {
			return lang, true
		}
	}
	return "", false
}

func normalizeTag(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if i := strings.IndexAny(v, ".@"); i >= 0 {
		v = v[:i]
	}
	v = strings.ReplaceAll(v, "_", "-")
	return strings.ToLower(v)
}
