// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package walletroles

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// literalPattern is literal text: characters that are not regex syntax, or
// regex syntax escaped.
const literalPattern = `(?:[^.^$*+?()\[\]{}|\\]|\\[.^$*+?()\[\]{}|\\])+`

// wrappedLiteralMin is how many non-space characters a literal between a
// leading and a trailing `.*` needs: such an alternative matches any text that
// contains it.
const wrappedLiteralMin = 5

var (
	literalText   = regexp.MustCompile(`^(\.\*)?(` + literalPattern + `)(\.\*)?$`)
	literalID     = regexp.MustCompile(`^` + literalPattern + `$`)
	unescapedChar = regexp.MustCompile(`\\(.)`)
	// anyScreenProbes are texts and ids of unrelated screens: a condition
	// that fully matches one names no screen (Maestro matches text and id
	// selectors as case-insensitive full-string regexes).
	anyScreenProbes = []string{
		"", " ", "x", "0", "zq", "Lorem ipsum 123", "\n", "android:id/content",
		"The information and settings are loading, please wait: https://example.com/notice",
	}
)

// alternatives splits pattern at each unescaped `|`.
func alternatives(pattern string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '\\':
			i++
		case '|':
			parts = append(parts, pattern[start:i])
			start = i + 1
		}
	}
	return append(parts, pattern[start:])
}

// namesNoScreen reports whether a text (id: an id) selector names no
// particular screen. It must be literal words: each `|` alternative of a text
// a literal (with at most a leading and a trailing `.*`), an id one literal not
// of `android:`, each of at least 3 non-space characters once unescaped
// (wrappedLiteralMin between a leading and a trailing `.*`), and the whole
// pattern must fully match none of anyScreenProbes.
func namesNoScreen(pattern string, id bool) bool {
	parts := []string{pattern}
	if !id {
		parts = alternatives(pattern)
	}
	for _, part := range parts {
		var literal string
		wrapped := false
		if id {
			literal = literalID.FindString(part)
		} else if m := literalText.FindStringSubmatch(part); m != nil {
			literal, wrapped = m[2], m[1] != "" && m[3] != ""
		}
		minimum := 3
		if wrapped {
			minimum = wrappedLiteralMin
		}
		unescaped := strings.ReplaceAll(unescapedChar.ReplaceAllString(literal, "$1"), " ", "")
		if utf8.RuneCountInString(unescaped) < minimum {
			return true
		}
	}
	if id && strings.HasPrefix(strings.ToLower(pattern), "android:") {
		return true
	}
	compiled, err := regexp.Compile(`(?is)^(?:` + pattern + `)$`)
	if err != nil {
		return true
	}
	return slices.ContainsFunc(anyScreenProbes, compiled.MatchString)
}

// whenNamesScreen reports whether a runFlow when checks that a particular
// screen is shown: visible with a string text, or a string id, that names one.
func whenNamesScreen(when *yaml.Node) bool {
	visible := mappingValue(when, "visible")
	if id := mappingValue(visible, "id"); isString(id) {
		return !namesNoScreen(id.Value, true)
	}
	if visible != nil && visible.Kind == yaml.MappingNode {
		visible = mappingValue(visible, "text")
	}
	return isString(visible) && !namesNoScreen(visible.Value, false)
}
