package i18n

import (
	"embed"
	"encoding/json"
	"path"
	"sort"
	"strings"
	"sync"
)

// Catalogs are key -> text maps. The file name is the language tag, so a new
// language is added by dropping locales/<tag>.json with the same keys.
//
//go:embed locales/*.json
var localeFS embed.FS

const (
	fallbackLang = "en"
	sourceLang   = "zh"
)

var (
	loadOnce sync.Once
	catalogs map[string]map[string]string
	langs    []string

	sourceExact map[string]string // source text -> key
	sourceForms []formatTemplate
	sourcePref  []affix
	sourceSuff  []affix
)

func loadCatalog() {
	loadOnce.Do(func() {
		catalogs = map[string]map[string]string{}
		entries, err := localeFS.ReadDir("locales")
		if err != nil {
			return
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			data, err := localeFS.ReadFile(path.Join("locales", e.Name()))
			if err != nil {
				continue
			}
			m := map[string]string{}
			if err := json.Unmarshal(data, &m); err != nil {
				continue
			}
			tag := strings.TrimSuffix(e.Name(), ".json")
			catalogs[tag] = m
			langs = append(langs, tag)
		}
		sort.Strings(langs)
		buildSourceIndex()
	})
}

// Languages returns the catalog tags currently available.
func Languages() []string {
	loadCatalog()
	out := make([]string, len(langs))
	copy(out, langs)
	return out
}

func buildSourceIndex() {
	sourceExact = map[string]string{}
	src := catalogs[sourceLang]
	for key, text := range src {
		if strings.HasPrefix(key, "prefix.") || strings.HasPrefix(key, "suffix.") {
			continue
		}
		if _, exists := sourceExact[text]; !exists {
			sourceExact[text] = key
		}
	}
	buildSourceFormats(src)
	buildSourceAffixes(src)
}
