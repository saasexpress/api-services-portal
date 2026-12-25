// Package mask applies the shared Kong masking rules before storage or logging.
package mask

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dlclark/regexp2"
)

//go:embed rules.json
var raw []byte
var rules struct {
	Mask, VaultReference string
	SecretFields         struct {
		Names, Patterns []string
		ByParent        map[string][]string
	}
	SecretNames    struct{ Names, Contains, Prefixes, Suffixes []string }
	NameValueLists struct{ Fields, Except []string }
	HeaderMaps     []string
	TextRules      []struct {
		Pattern, Mask    string
		IgnoreCase       bool
		Group, NameGroup int
		re               *regexp2.Regexp
	}
}

var fields, vault *regexp.Regexp

func init() {
	if err := json.Unmarshal(raw, &rules); err != nil {
		panic(err)
	}
	fields = regexp.MustCompile(strings.Join(rules.SecretFields.Patterns, "|"))
	vault = regexp.MustCompile(rules.VaultReference)
	for i := range rules.TextRules {
		r := &rules.TextRules[i]
		opt := regexp2.ECMAScript
		if r.IgnoreCase {
			opt |= regexp2.IgnoreCase
		}
		r.re = regexp2.MustCompile(r.Pattern, regexp2.RegexOptions(opt))
		r.re.MatchTimeout = time.Second
	}
}

var separators = regexp.MustCompile(`[-_.\s]`)

func secret(name string) bool {
	n := separators.ReplaceAllString(strings.ToLower(name), "")
	s := rules.SecretNames
	for _, v := range s.Contains {
		if strings.Contains(n, v) {
			return true
		}
	}
	for _, v := range s.Prefixes {
		if strings.HasPrefix(n, v) {
			return true
		}
	}
	for _, v := range s.Suffixes {
		if strings.HasSuffix(n, v) {
			return true
		}
	}
	return slices.Contains(s.Names, n)
}

func maskable(v any) bool {
	switch x := v.(type) {
	case nil, bool, float64, json.Number:
		return false
	case string:
		return !vault.MatchString(strings.TrimSpace(x))
	}
	return true
}

func scrub(s string) string {
	for _, r := range rules.TextRules {
		var err error
		s, err = r.re.ReplaceFunc(s, func(m regexp2.Match) string {
			if r.Mask == "match" {
				return rules.Mask
			}
			v := m.GroupByNumber(r.Group).String()
			if r.NameGroup > 0 && (!secret(m.GroupByNumber(r.NameGroup).String()) || v == "" || !maskable(v)) {
				return m.String()
			}
			var b strings.Builder
			for i, g := range m.Groups()[1:] {
				if i+1 == r.Group {
					b.WriteString(rules.Mask)
				} else {
					b.WriteString(g.String())
				}
			}
			return b.String()
		}, -1, -1)
		if err != nil {
			return rules.Mask
		}
	}
	return s
}

func walk(v any, parent string, except bool) any {
	switch x := v.(type) {
	case string:
		return scrub(x)
	case []any:
		for i, e := range x {
			if s, ok := e.(string); ok && !except && slices.Contains(rules.NameValueLists.Fields, parent) {
				k, val, found := strings.Cut(s, ":")
				if found && secret(k) && strings.TrimSpace(val) != "" && maskable(val) {
					e = k + ":" + rules.Mask
				}
			}
			x[i] = walk(e, parent, except)
		}
	case map[string]any:
		for k, val := range x {
			n := strings.ToLower(k)
			if maskable(val) && (fields.MatchString(n) || slices.Contains(rules.SecretFields.Names, n) || slices.Contains(rules.SecretFields.ByParent[parent], n) || slices.Contains(rules.HeaderMaps, parent) && secret(k)) {
				x[k] = rules.Mask
			} else {
				x[k] = walk(val, k, except || slices.Contains(rules.NameValueLists.Except, k))
			}
		}
	}
	return v
}

func Plugin(p map[string]any) { walk(p["config"], "config", false) }
