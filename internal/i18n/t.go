package i18n

import (
	"regexp"
	"strings"
)

// T translates a user-visible string when the UI language is English.
// Canonical Chinese values remain in application state and business logic;
// call T only when text is shown to the user.
func T(s string) string {
	loadCatalog()
	if Current() != English || s == "" {
		return s
	}
	if tr, ok := enExact[s]; ok {
		return tr
	}
	for _, p := range enPatterns {
		if loc := p.re.FindStringSubmatchIndex(s); loc != nil {
			return string(p.re.ExpandString(nil, p.en, s, loc))
		}
	}
	for _, p := range enPrefixes {
		if strings.HasPrefix(s, p.zh) {
			rest := s[len(p.zh):]
			if tr, ok := enExact[rest]; ok {
				rest = tr
			}
			return p.en + rest
		}
	}
	return s
}

type pattern struct {
	re *regexp.Regexp
	en string
}

type prefix struct {
	zh, en string
}
