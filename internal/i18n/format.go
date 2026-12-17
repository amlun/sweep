package i18n

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

type formatTemplate struct {
	re   *regexp.Regexp
	key  string
	verb []byte
}

type affix struct {
	text string
	key  string
}

func buildSourceFormats(src map[string]string) {
	type item struct {
		key, text string
	}
	var items []item
	for key, text := range src {
		if strings.HasPrefix(key, "prefix.") || strings.HasPrefix(key, "suffix.") {
			continue
		}
		if strings.Contains(text, "%") {
			items = append(items, item{key, text})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		li, lj := literalLen(items[i].text), literalLen(items[j].text)
		if li != lj {
			return li > lj
		}
		return items[i].key < items[j].key
	})
	sourceForms = sourceForms[:0]
	for _, it := range items {
		re, verbs, ok := compileFormat(it.text)
		if !ok {
			continue
		}
		sourceForms = append(sourceForms, formatTemplate{re: re, key: it.key, verb: verbs})
	}
}

func literalLen(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '%' {
			i++
			continue
		}
		n++
	}
	return n
}

func compileFormat(tmpl string) (*regexp.Regexp, []byte, bool) {
	var b strings.Builder
	b.WriteByte('^')
	var verbs []byte
	for i := 0; i < len(tmpl); {
		if tmpl[i] != '%' {
			j := i + 1
			for j < len(tmpl) && tmpl[j] != '%' {
				j++
			}
			b.WriteString(regexp.QuoteMeta(tmpl[i:j]))
			i = j
			continue
		}
		if i+1 < len(tmpl) && tmpl[i+1] == '%' {
			b.WriteString("%")
			i += 2
			continue
		}
		j := i + 1
		for j < len(tmpl) && (tmpl[j] == '.' || tmpl[j] == '+' || tmpl[j] == '-' || (tmpl[j] >= '0' && tmpl[j] <= '9')) {
			j++
		}
		if j >= len(tmpl) {
			return nil, nil, false
		}
		verb := tmpl[j]
		switch verb {
		case 'd':
			b.WriteString("([0-9]+)")
		case 'f':
			b.WriteString("([0-9.]+)")
		case 's', 'w', 'v':
			b.WriteString("(.+?)")
		default:
			return nil, nil, false
		}
		verbs = append(verbs, verb)
		i = j + 1
	}
	b.WriteByte('$')
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil, nil, false
	}
	return re, verbs, true
}

func buildSourceAffixes(src map[string]string) {
	sourcePref = sourcePref[:0]
	sourceSuff = sourceSuff[:0]
	for key, text := range src {
		if text == "" || strings.Contains(text, "%") || strings.Contains(text, "\n") {
			continue
		}
		if strings.HasPrefix(key, "prefix.") || strings.HasSuffix(text, " ") || strings.HasSuffix(text, "：") || strings.HasSuffix(text, ":") {
			sourcePref = append(sourcePref, affix{text: text, key: key})
			continue
		}
		if strings.HasPrefix(key, "suffix.") || strings.HasPrefix(text, " ") || strings.HasPrefix(text, "·") {
			sourceSuff = append(sourceSuff, affix{text: text, key: key})
		}
	}
	// Suffix-like labels that do not start with a space.
	for _, text := range []string{"快捷入口", "设置分区"} {
		if key, ok := sourceExact[text]; ok {
			sourceSuff = append(sourceSuff, affix{text: text, key: key})
		}
	}
	sort.SliceStable(sourcePref, func(i, j int) bool { return len(sourcePref[i].text) > len(sourcePref[j].text) })
	sort.SliceStable(sourceSuff, func(i, j int) bool { return len(sourceSuff[i].text) > len(sourceSuff[j].text) })
}

func lookup(lang, key string) (string, bool) {
	if m, ok := catalogs[lang]; ok {
		if text, ok := m[key]; ok {
			return text, true
		}
	}
	return "", false
}

func message(key string) (string, bool) {
	if text, ok := lookup(string(Current()), key); ok {
		return text, true
	}
	if text, ok := lookup(fallbackLang, key); ok {
		return text, true
	}
	return "", false
}

func formatTemplateText(tmpl string, args []string) string {
	var b strings.Builder
	arg := 0
	for i := 0; i < len(tmpl); {
		if tmpl[i] != '%' {
			b.WriteByte(tmpl[i])
			i++
			continue
		}
		if i+1 < len(tmpl) && tmpl[i+1] == '%' {
			b.WriteByte('%')
			i += 2
			continue
		}
		j := i + 1
		for j < len(tmpl) && (tmpl[j] == '.' || tmpl[j] == '+' || tmpl[j] == '-' || (tmpl[j] >= '0' && tmpl[j] <= '9')) {
			j++
		}
		if j >= len(tmpl) {
			b.WriteString(tmpl[i:])
			break
		}
		if arg < len(args) {
			b.WriteString(args[arg])
		}
		arg++
		i = j + 1
	}
	return b.String()
}

func stringify(args []any) []string {
	out := make([]string, len(args))
	for i, a := range args {
		switch v := a.(type) {
		case string:
			out[i] = v
		case fmt.Stringer:
			out[i] = v.String()
		default:
			out[i] = fmt.Sprint(v)
		}
	}
	return out
}

func hasChinese(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}
