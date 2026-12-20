// Package names gives a langtag Tag its English name, composed the way
// CLDR en's locale display pattern composes one: "Serbian (Latin)",
// "Chinese (Traditional, Hong Kong SAR China)", and [FromName] reads a
// listed language name back to its tag. The table is generated from pinned
// CLDR and ISO 639-2 files and checked in, so importing the package does no
// work at init.
package names

//go:generate go -C ../internal/gen run ./names

import (
	"slices"
	"strings"

	"github.com/cplieger/langtag/v3"
)

// entry is one table row: a subtag and its English name.
type entry struct{ code, name string }

// English composes t's name with CLDR en's locale display pattern:
// "Language", "Language (Script)", "Language (Region)" or
// "Language (Script, Region)", from the stated subtags only, so a bare "zh"
// is "Chinese". The language name is CLDR en's entry for the language subtag
// alone, never a combined one ("Brazilian Portuguese"), else the ISO 639-2
// English name, else the name of a code Parse canonicalizes to the subtag
// ("bh" from ISO's "bih"); ok is false when none names the subtag or t is
// zero. A script or region CLDR en does not name is written as its code.
func English(t langtag.Tag) (name string, ok bool) {
	if t.IsZero() {
		return "", false
	}
	code, _, _ := strings.Cut(t.String(), "-")
	language, ok := lookup(languages[:], code)
	if !ok {
		return "", false
	}
	detail := ""
	if s := t.StatedScript(); s != "" {
		detail = nameOrCode(scripts[:], s)
	}
	if r := t.Region(); r != "" {
		region := nameOrCode(regions[:], r)
		if detail == "" {
			detail = region
		} else {
			detail = compose(localeSeparator, detail, region)
		}
	}
	if detail == "" {
		return language, true
	}
	return compose(localePattern, language, detail), true
}

// Language is one language subtag the table names and its English name.
type Language struct {
	Code, Name string
}

// Languages returns every language subtag the table names with its English
// name, sorted by code, in a slice the caller owns. It lists the subtags as
// CLDR and ISO 639-2 spell them, so it holds codes Parse canonicalizes to
// another, each with its own name: {"tl", "Tagalog"} beside
// {"fil", "Filipino"}.
func Languages() []Language {
	out := make([]Language, len(languages))
	for i, e := range &languages {
		out[i] = Language{Code: e.code, Name: e.name}
	}
	return out
}

// maxInputBytes caps FromName's input, whitespace included, before any work,
// at Parse's cap, so the two refuse the same input. Every listed name is far
// shorter.
const maxInputBytes = 255

// asciiSpace holds the six bytes Parse trims as ASCII whitespace.
const asciiSpace = " \t\n\v\f\r"

// FromName returns the tag of the language [Languages] lists under name, its
// reverse: "French" and " french " give fr, and "Tagalog" gives fil, the tag
// Parse reads tl as. name matches a listed name whole, with ASCII case folded
// and ASCII whitespace around it; where several codes share the name, the
// two-letter one wins. ok is false for any other input, such as a composed
// name ("Serbian (Latin)"), a code ("fr") or input over 255 bytes, and for a
// name whose code Parse refuses ("Unknown language" is und).
func FromName(name string) (langtag.Tag, bool) {
	if len(name) > maxInputBytes {
		return langtag.Tag{}, false
	}
	return langtag.Parse(codeOf(languages[:], strings.Trim(name, asciiSpace)))
}

// codeOf returns the code table lists name under, with ASCII case folded,
// preferring a two-letter code, or "", which Parse refuses, when it lists
// none.
func codeOf(table []entry, name string) string {
	code := ""
	for _, e := range table {
		if equalFoldASCII(e.name, name) && (code == "" || len(e.code) == 2 && len(code) != 2) {
			code = e.code
		}
	}
	return code
}

// equalFoldASCII reports whether a and b are equal once ASCII letters are
// folded to one case; every other byte must match as it is.
func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		if lowerASCII(a[i]) != lowerASCII(b[i]) {
			return false
		}
	}
	return true
}

func lowerASCII(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

func lookup(table []entry, code string) (string, bool) {
	i, found := slices.BinarySearchFunc(table, code, func(e entry, c string) int { return strings.Compare(e.code, c) })
	if !found {
		return "", false
	}
	return table[i].name, true
}

func nameOrCode(table []entry, code string) string {
	if name, ok := lookup(table, code); ok {
		return name
	}
	return code
}

// compose fills a CLDR pattern's {0} and {1} in one pass, so a brace in a
// name is never read as a placeholder.
func compose(pattern, first, second string) string {
	return strings.NewReplacer("{0}", first, "{1}", second).Replace(pattern)
}
