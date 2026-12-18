package i18n

import (
	"regexp"
	"strings"
)

// T looks up a stable message key in the active catalog.
// Missing keys fall back to English, then to the key itself.
// Optional args fill printf placeholders in the translated template.
func T(key string, args ...any) string {
	loadCatalog()
	if key == "" {
		return ""
	}
	tmpl, ok := message(key)
	if !ok {
		return key
	}
	if len(args) == 0 {
		return tmpl
	}
	return formatTemplateText(tmpl, stringify(args))
}

// Text translates source-language UI text that is still stored as Chinese
// because business logic compares those canonical values. It resolves the
// source text to a message key through the Chinese catalog, then renders
// that key in the active language.
func Text(s string) string {
	loadCatalog()
	if s == "" {
		return s
	}
	if string(Current()) == sourceLang {
		return s
	}
	out, ok := resolve(s, true, true, true)
	if !ok {
		return s
	}
	return out
}

func resolve(s string, splitLines, splitSegments, bareSegments bool) (string, bool) {
	if s == "" {
		return s, false
	}
	if key, ok := sourceExact[s]; ok {
		return T(key), true
	}
	if splitLines && strings.Contains(s, "\n") {
		parts := strings.Split(s, "\n")
		changed := false
		for i, part := range parts {
			tr, ok := resolve(part, false, true, bareSegments)
			if !ok {
				tr, ok = resolveNewlineAffixed(part)
			}
			if ok {
				changed = true
				parts[i] = tr
			}
		}
		if changed {
			return strings.Join(parts, "\n"), true
		}
	}
	partial, partialOK := "", false
	for _, tmpl := range sourceForms {
		m := tmpl.re.FindStringSubmatch(s)
		if m == nil {
			continue
		}
		args := append([]string(nil), m[1:]...)
		for i, verb := range tmpl.verb {
			if i >= len(args) {
				break
			}
			if verb == 's' || verb == 'w' || verb == 'v' {
				if tr, ok := resolve(args[i], false, true, false); ok {
					args[i] = tr
				}
			}
		}
		tmplText, ok := message(tmpl.key)
		if !ok {
			continue
		}
		out := formatTemplateText(tmplText, args)
		if !hasChinese(out) {
			return out, true
		}
		if !partialOK {
			partial, partialOK = out, true
		}
	}
	for _, p := range sourcePref {
		if strings.HasPrefix(s, p.text) && len(s) > len(p.text) {
			rest := s[len(p.text):]
			tr, ok := resolve(rest, false, true, false)
			if !ok {
				tr = rest
			}
			out := T(p.key) + tr
			if !hasChinese(out) {
				return out, true
			}
			if !partialOK {
				partial, partialOK = out, true
			}
		}
	}
	for _, p := range sourceSuff {
		if strings.HasSuffix(s, p.text) && len(s) > len(p.text) {
			head := s[:len(s)-len(p.text)]
			tr, ok := resolve(head, false, true, false)
			if ok || !hasChinese(head) {
				if !ok {
					tr = head
				}
				suffix := T(p.key)
				if tr != "" && suffix != "" && !strings.HasSuffix(tr, " ") && !strings.HasPrefix(suffix, " ") && !strings.HasPrefix(suffix, "·") {
					suffix = " " + strings.ToLower(suffix[:1]) + suffix[1:]
				}
				out := tr + suffix
				if !hasChinese(out) {
					return out, true
				}
				if !partialOK {
					partial, partialOK = out, true
				}
			}
		}
	}
	if splitSegments && strings.Contains(s, " · ") {
		parts := strings.Split(s, " · ")
		changed := false
		out := make([]string, len(parts))
		for i, part := range parts {
			segment := part
			if i > 0 {
				segment = " · " + part
			}
			tr, ok := resolve(segment, false, false, false)
			// Catalog entries such as " · 占用 " include the separator. A bare
			// category ("工作目录") does not, so translate that part on its own.
			// This stays off for text captured by a format placeholder, where a
			// shorter catalog word can be a prefix of a counted phrase.
			if bareSegments && i > 0 && (!ok || hasChinese(tr)) {
				if bare, bareOK := bareSegment(part); bareOK {
					tr, ok = " · "+bare, true
				}
			}
			if ok {
				changed = true
				out[i] = tr
			} else {
				out[i] = segment
			}
		}
		if changed {
			joined := strings.Join(out, "")
			if !hasChinese(joined) {
				return joined, true
			}
			if !partialOK {
				partial, partialOK = joined, true
			}
		}
	}
	if labeled, ok := translateLabeledSize(s); ok {
		return labeled, true
	}
	if partialOK {
		return partial, true
	}
	return s, false
}

// labeledSizeTail matches the decimal size system.Bytes appends after a category label.
var labeledSizeTail = regexp.MustCompile(`^ [0-9]+(?:\.[0-9]+)? (?:B|KB|MB|GB|TB|PB)(?: \+)?$`)

// bareSegment translates one " · " piece that is itself a catalog phrase or a
// category plus a size. It does not run the general resolver, so a counted
// phrase such as "筛选外 1 项" keeps its own template.
func bareSegment(part string) (string, bool) {
	lead, trail := 0, len(part)
	for lead < trail && part[lead] == ' ' {
		lead++
	}
	for trail > lead && part[trail-1] == ' ' {
		trail--
	}
	core := part[lead:trail]
	if key, ok := sourceExact[core]; ok {
		label := T(key)
		if label != "" && !hasChinese(label) {
			return part[:lead] + label + part[trail:], true
		}
	}
	return translateLabeledSize(part)
}

// translateLabeledSize translates a canonical category that was joined to a
// size, as in "文件夹 204 GB". The remainder must be only that size, so a
// longer Chinese sentence that happens to start with the same word stays intact.
func translateLabeledSize(s string) (string, bool) {
	if s == "" || !hasChinese(s) {
		return "", false
	}
	lead, trail := 0, len(s)
	for lead < trail && s[lead] == ' ' {
		lead++
	}
	for trail > lead && s[trail-1] == ' ' {
		trail--
	}
	core := s[lead:trail]
	best := ""
	for phrase := range sourceExact {
		if len(phrase) <= len(best) || strings.Contains(phrase, "%") || !strings.HasPrefix(core, phrase) {
			continue
		}
		if !labeledSizeTail.MatchString(core[len(phrase):]) {
			continue
		}
		best = phrase
	}
	if best == "" {
		return "", false
	}
	label := T(sourceExact[best])
	if label == "" || hasChinese(label) {
		return "", false
	}
	return s[:lead] + label + core[len(best):] + s[trail:], true
}

func resolveNewlineAffixed(part string) (string, bool) {
	if part == "" {
		return part, false
	}
	if key, ok := sourceExact[part+"\n"]; ok {
		return strings.TrimSuffix(T(key), "\n"), true
	}
	if key, ok := sourceExact["\n"+part]; ok {
		return strings.TrimPrefix(T(key), "\n"), true
	}
	if key, ok := sourceExact["\n"+part+"\n"]; ok {
		return strings.TrimSuffix(strings.TrimPrefix(T(key), "\n"), "\n"), true
	}
	return part, false
}
