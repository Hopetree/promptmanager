package app

import (
	"regexp"
	"strings"
)

// Variable syntax (mirrors web/src/variable-syntax.ts):
//
//	{{ name }} and {{ name | default(value) }}
//
// Escaped \{{name}} is literal; default values are literal text; quoted defaults
// keep inner whitespace and turn a literal \n into a real newline.
var placeholderRe = regexp.MustCompile(`(?s)(\\?)\{\{\s*([\p{L}\p{N}_-]{1,64})\s*(?:\\?\|\s*default\s*\((.*?)\)\s*)?\}\}`)

type VariableScan struct {
	Variables []string          `json:"variables"`
	Defaults  map[string]string `json:"defaults"`
}

func parseDefaultText(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) >= 2 {
		first := trimmed[0]
		last := trimmed[len(trimmed)-1]
		if (first == '\'' || first == '"') && first == last {
			inner := trimmed[1 : len(trimmed)-1]
			return strings.ReplaceAll(inner, `\n`, "\n")
		}
	}
	return trimmed
}

func scanVariables(texts ...string) VariableScan {
	out := VariableScan{Variables: []string{}, Defaults: map[string]string{}}
	seen := map[string]bool{}
	for _, text := range texts {
		if text == "" {
			continue
		}
		for _, idx := range placeholderRe.FindAllStringSubmatchIndex(text, -1) {
			// groups: 1 escape, 2 name, 3 default raw
			if idx[2] >= 0 && text[idx[2]:idx[3]] == `\` {
				continue
			}
			name := ""
			if idx[4] >= 0 {
				name = text[idx[4]:idx[5]]
			}
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			out.Variables = append(out.Variables, name)
			if idx[6] >= 0 {
				out.Defaults[name] = parseDefaultText(text[idx[6]:idx[7]])
			}
		}
	}
	return out
}

func extractVariables(texts ...string) []string {
	return scanVariables(texts...).Variables
}

func normalizeVariableValue(value string) string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	return strings.ReplaceAll(value, "\r", "\n")
}

func renderVariableText(text string, values map[string]any, defaultsScope map[string]string) (string, []string) {
	missing := []string{}
	seenMissing := map[string]bool{}
	defaults := defaultsScope
	if defaults == nil {
		defaults = scanVariables(text).Defaults
	}
	var b strings.Builder
	last := 0
	for _, idx := range placeholderRe.FindAllStringSubmatchIndex(text, -1) {
		b.WriteString(text[last:idx[0]])
		whole := text[idx[0]:idx[1]]
		escape := ""
		if idx[2] >= 0 {
			escape = text[idx[2]:idx[3]]
		}
		name := ""
		if idx[4] >= 0 {
			name = text[idx[4]:idx[5]]
		}
		if escape == `\` {
			b.WriteString(whole[1:])
			last = idx[1]
			continue
		}
		if raw, ok := values[name]; ok {
			if s, ok := raw.(string); ok {
				b.WriteString(normalizeVariableValue(s))
				last = idx[1]
				continue
			}
		}
		if fallback, ok := defaults[name]; ok {
			b.WriteString(fallback)
			last = idx[1]
			continue
		}
		if !seenMissing[name] {
			seenMissing[name] = true
			missing = append(missing, name)
		}
		b.WriteString(whole)
		last = idx[1]
	}
	b.WriteString(text[last:])
	return b.String(), missing
}

func renderVariables(text string, values map[string]any, defaultsScope map[string]string) (string, []string) {
	return renderVariableText(text, values, defaultsScope)
}
