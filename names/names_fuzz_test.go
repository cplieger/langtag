package names

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzFromName_foldAndTrimInvariant checks FromName's answer against inputs
// that must give the same one: the ASCII case swapped, and ASCII whitespace
// added within the cap. A refusal is the zero Tag, and an answer needs input
// within the cap.
func FuzzFromName_foldAndTrimInvariant(f *testing.F) {
	for _, l := range Languages()[:20] {
		f.Add(l.Name)
	}
	for _, s := range []string{
		"Norwegian Bokmål", "NORWEGIAN BOKMÅL", " \v\ffrench\t", "fr", "Serbian (Latin)",
		"Fr\u0435nch", "Norwegian Bokm\xc3", "\xff\xfe", "Unknown language",
		strings.Repeat(" ", 249) + "French", strings.Repeat(" ", 250) + "French",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, name string) {
		got, ok := FromName(name)
		if ok == got.IsZero() {
			t.Fatalf("FromName(%q) = %q, %v: an answer is a Tag and a refusal the zero Tag", name, got, ok)
		}
		if ok && len(name) > maxInputBytes {
			t.Fatalf("FromName answered %q for %d bytes, over the cap", got, len(name))
		}
		swapped := []byte(name)
		for i, c := range swapped {
			if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' {
				swapped[i] = c ^ 0x20
			}
		}
		if g, o := FromName(string(swapped)); g != got || o != ok {
			t.Fatalf("FromName(%q) = %q, %v but the case-swapped %q gives %q, %v", name, got, ok, swapped, g, o)
		}
		if padded := "\t" + name + " \r\n"; len(padded) <= maxInputBytes {
			if g, o := FromName(padded); g != got || o != ok {
				t.Fatalf("FromName(%q) = %q, %v but padded with ASCII whitespace it gives %q, %v", name, got, ok, g, o)
			}
		}
		if ok && !utf8.ValidString(name) {
			t.Fatalf("FromName answered %q for invalid UTF-8 %q, which no listed name is", got, name)
		}
	})
}
