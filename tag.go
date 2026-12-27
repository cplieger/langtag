package langtag

import (
	"strings"
	"sync"

	"github.com/cplieger/langtag/v3/internal/multiscript"
	"golang.org/x/text/language"
)

// Tag is a canonical BCP 47 language tag that names an actual language.
//
// The zero Tag is invalid: it is what [Parse] returns for input that names no
// language, and it matches nothing at any tier, including another zero Tag.
// Two tracks both tagged "undetermined" are not known to share a language.
//
// Tag holds only strings and values derived from canon, so == is canonical
// equality and its public shape carries no reference to the parsing library.
type Tag struct {
	// canon is the canonical BCP 47 form, empty for the zero Tag. It decides
	// TierIdentical and is what String reports.
	canon string
	// macroBase is the primary language subtag after macrolanguage folding, so
	// that nb and no share "no" and cmn and zh share "zh". It decides whether
	// two tags name the same language.
	macroBase string
	// script is the ISO 15924 script: the stated one, else the generated CLDR
	// table's (scripts.go resolveScript), so that a bare "zh" compares equal to
	// "zh-Hans" and a bare "sr" to "sr-Cyrl".
	script string
	// scriptAt and regionAt index the stated script and region subtags in
	// canon, 0 when absent (index 0 is the language). Offsets rather than
	// strings keep Tag small enough to pass by value; the region is canon's
	// last subtag because Parse composes only language, script and region.
	scriptAt, regionAt uint8
	// multiScript reports that the table holds region rows for the tag's
	// subtag or its macroBase.
	multiScript bool
}

// nonLanguages are well-formed subtags that name no specific language. They
// parse successfully and must still be rejected: a track tagged with one of
// them tells us nothing about what a viewer would understand.
var nonLanguages = map[string]struct{}{
	"und": {}, // undetermined
	"zxx": {}, // no linguistic content
	"mul": {}, // multiple languages
	"mis": {}, // uncoded languages
}

// Parse canonicalizes one raw language identifier from an untrusted source:
// ISO 639-1, ISO 639-2, ISO 639-3 or BCP 47, in any ASCII case, with ASCII
// whitespace around it. It scans the structure, has x/text canonicalize the
// kept core, checks registered variants' prefixes, applies the aliases that
// change the language (hy-arevmda is hyw), then builds the key. ok is false,
// with the zero Tag, over 255 bytes, on RFC 5646 §2.1 grammar errors, for
// und, zxx, mul, mis, qaa to qtz, and a language, script or region subtag
// neither x/text nor the pinned registry's newer rows know. Case folding is
// ASCII.
func Parse(raw string) (Tag, bool) {
	t, r := parse(raw)
	return t, r.ok()
}

// parse is [Parse], returning why it refused raw.
func parse(raw string) (Tag, refusal) {
	if len(raw) > maxInputBytes {
		return Tag{}, refusal{why: reasonOverCap, size: len(raw)}
	}
	s, lo := trimASCIISpace(raw)
	if s == "" {
		return Tag{}, refusal{why: reasonEmpty}
	}
	var g tagScan
	k, r := pretokenize(&g, raw, lo, lo+len(s))
	if !r.ok() {
		return Tag{}, r
	}
	t, err := language.Parse(k.core)
	if err != nil {
		return Tag{}, refusal{why: reasonXText, name: g.coreName(k), xerr: err}
	}
	// Raw reports the subtags as written. Base would instead infer a language
	// for a placeholder tag: language.Parse("und").Base() answers "en", which
	// would silently turn an untagged track into English.
	rawBase, aliasScript, rawRegion := t.Raw()
	lang, rawRegion := g.registry(k.lang, rawBase, rawRegion)
	// The core carries no stated script, so x/text supplies one only through
	// a language alias (sh gives sr-Latn); a stated script wins. x/text
	// reports an absent subtag as the zero value, whose String is a real code
	// ("Zzzz", "ZZ"), so absence is tested on the value.
	script := ""
	if aliasScript != (language.Script{}) {
		script = aliasScript.String()
	}
	if k.script != "" {
		if script, r = canonScript(k.script); !r.ok() {
			return Tag{}, r
		}
	}
	if _, bad := nonLanguages[lang.name]; bad {
		name := lang.name
		if g.irregular != "" {
			name = g.irregular
		}
		return Tag{}, refusal{why: reasonNoLanguage, name: name}
	}
	if isPrivateUse(lang.name) {
		return Tag{}, refusal{why: reasonPrivateLanguage}
	}
	if lang, rawRegion, r = g.identity(lang, script, rawRegion); !r.ok() {
		return Tag{}, r
	}
	region := ""
	if rawRegion != (language.Region{}) {
		region = rawRegion.String()
	}

	// The key carries only the language, script and region: a variant changes
	// the language only through an identity alias, already applied, and the
	// key must survive a round trip (a fuzz run found
	// Parse("AA-u-0A-0A-u-00-00") re-parsing to something shorter).
	own, macroBase := lang.subtags()
	out := Tag{macroBase: macroBase}
	out.canon, out.scriptAt, out.regionAt = canonical(own, script, region)
	// An unstated script is read from the pinned table, never from x/text's
	// likely-subtags data, which lags CLDR (zh-MY resolves to Hant there).
	out.script = script
	if out.script == "" {
		out.script = resolveScript(own, out.macroBase, region)
	}
	out.multiScript = multiscript.Holds(hasRegionRows, own, out.macroBase)
	return out, refusal{}
}

// primary is the language of a tag parse works on: its subtag, and x/text's
// value for it, the zero Base for one of newLanguages.
type primary struct {
	name string
	base language.Base
}

// newLanguage is a row of newLanguages (registrytable.go).
type newLanguage struct{ own, macro string }

// primaryOf returns the language a generated table names.
func primaryOf(name string) primary {
	if n, listed := newLanguages[name]; listed {
		return primary{name: n.own}
	}
	base := language.MustParseBase(name)
	return primary{name: base.String(), base: base}
}

// registry applies the pinned registry before x/text's older alias data: a
// language it deprecates with a Preferred-Value, lang as the input names it,
// is that value, one of newLanguages is itself, and no region the input does
// not state is kept (x/text reads mo as ro-MD, the registry ro).
func (g *tagScan) registry(lang string, base language.Base, region language.Region) (primary, language.Region) {
	if g.irregular == "" && !g.statedRegion {
		region = language.Region{}
	}
	var lb [8]byte
	sub := lowerInto(&lb, lang)
	if pref, found := preferredLanguages[string(sub)]; found {
		return primaryOf(pref), region
	}
	if n, listed := newLanguages[string(sub)]; listed {
		return primary{name: n.own}, region
	}
	return primary{name: base.String(), base: base}, region
}

// subtags returns the language's own subtag as the registry spells it (x/text
// writes bih as bh, which the registry deprecates for bih) and its
// macrolanguage.
func (p primary) subtags() (own, macro string) {
	if p.base == (language.Base{}) {
		return p.name, newLanguages[p.name].macro
	}
	own, macro = multiscript.Subtags(p.base)
	if pref, found := preferredLanguages[own]; found {
		own = pref
	}
	return own, macro
}

// maxCanonBytes bounds a canonical form, language[-Script][-Region]: a
// language subtag of at most 8 bytes (RFC 5646 §2.2.1), then a 4-byte
// script and a 3-byte region, each after a separator.
const maxCanonBytes = 8 + 1 + 4 + 1 + 3

// canonical returns the canonical BCP 47 form of a language, script and
// region, the last two as x/text spells them and empty when absent, with the
// offsets of the script and the region in it, 0 for an absent one.
//
// It replaces language.Compose: a composed tag reaches x/text's compact
// core, which packs a script id above 255 into eight bits, so composing
// ssy-Zmth answers "st".
func canonical(lang, script, region string) (canon string, scriptAt, regionAt uint8) {
	// A bare language is lang itself, which points into x/text's static
	// table: returning it skips the copy below, the only allocation the
	// commonest tag shape would otherwise pay here.
	if script == "" && region == "" {
		return lang, 0, 0
	}
	var b [maxCanonBytes]byte
	n := copy(b[:], lang)
	if script != "" {
		b[n] = '-'
		scriptAt = uint8(n + 1) //nolint:gosec // n stays under maxCanonBytes
		n += 1 + copy(b[n+1:], script)
	}
	if region != "" {
		b[n] = '-'
		regionAt = uint8(n + 1) //nolint:gosec // n stays under maxCanonBytes
		n += 1 + copy(b[n+1:], region)
	}
	return string(b[:n]), scriptAt, regionAt
}

// isPrivateUse reports whether a primary language subtag falls in the
// BCP 47 private-use range qaa through qtz. Such a tag is meaningful only
// inside the system that assigned it, so it can never justify a substitution.
func isPrivateUse(base string) bool {
	return len(base) == 3 && base[0] == 'q' && base[1] >= 'a' && base[1] <= 't'
}

// MustParse is [Parse] for identifiers fixed at compile time. It panics when
// raw does not name a language, so it belongs in package-level tables and
// tests, never on a path that handles input.
func MustParse(raw string) Tag {
	t, r := parse(raw)
	if !r.ok() {
		panic(r.err(raw))
	}
	return t
}

// Valid reports whether raw names a language. Intended for validating
// configuration at load time, so that a typo fails loudly at startup instead
// of silently matching nothing forever.
func Valid(raw string) bool {
	_, ok := Parse(raw)
	return ok
}

// String returns the canonical BCP 47 form, or the empty string for the zero
// Tag. It is the storage key, and it is not a tag to hand back to x/text:
// language.Make and language.Parse both lose a script whose id is above 255,
// so re-parsing "sv-Zmth" with either gives Swahili (golang/go#83581). For
// localized component names, pass [Tag.LanguageSubtag], [Tag.StatedScript] and
// [Tag.Region] to a display package separately.
func (t Tag) String() string { return t.canon }

// IsZero reports whether t names no language. Every comparison involving a
// zero Tag yields [TierNone].
func (t Tag) IsZero() bool { return t.canon == "" }

// Language returns the primary language subtag after macrolanguage folding:
// "no" for both nob and nor, "zh" for both cmn and zho. Two tags share a
// language exactly when this value matches. It is the right key for a
// per-language cache or a learned-preference map, because it does not
// fragment across the code systems that name one language several ways.
func (t Tag) Language() string { return t.macroBase }

// LanguageSubtag returns the tag's own primary language subtag, before
// macrolanguage folding: "nb" for nb-NO, where [Tag.Language] is "no". It is
// "" for the zero Tag.
func (t Tag) LanguageSubtag() string {
	own, _, _ := strings.Cut(t.canon, "-")
	return own
}

// Script returns the ISO 15924 script code. When the tag states none it is
// CLDR's likely script for the tag's language and region, read from a table
// generated from a pinned CLDR release, or "Zzzz" when CLDR gives none. It is
// "" for the zero Tag.
func (t Tag) Script() string { return t.script }

// StatedScript returns the script subtag the canonical form states, or ""
// when it states none.
func (t Tag) StatedScript() string {
	if t.scriptAt == 0 {
		return ""
	}
	return t.canon[t.scriptAt : t.scriptAt+4]
}

// WithResolvedScript returns t with the script [Tag.Script] reports written
// out: en-Latn for en, zh-Hant-TW for zh-TW. Use it for a stored key whose
// meaning must not move when a later CLDR release gives the language another
// likely script. A tag that states a script comes back unchanged, and so does
// one whose script is unknown ("Zzzz").
//
// The result is another tag, so match with t itself: sr covers sr-Latn, and
// sr-Cyrl does not.
func (t Tag) WithResolvedScript() Tag {
	if t.IsZero() || t.scriptAt != 0 || t.script == unknownScript {
		return t
	}
	t.canon, t.scriptAt, t.regionAt = canonical(t.LanguageSubtag(), t.script, t.Region())
	return t
}

// Region returns the region subtag the canonical form states ("BR", "419"),
// or "" when it states none.
func (t Tag) Region() string {
	if t.regionAt == 0 {
		return ""
	}
	return t.canon[t.regionAt:]
}

// HasKnownRegion reports whether t states a region and not a placeholder. It is
// false without a region, for ZZ, CLDR's unknown region, and for a user-assigned
// code CLDR places nowhere, such as AA. [Tag.CoversRegion] and [TierOtherRegion]
// read such a tag as one that states no region. A withdrawn code that [Parse]
// still reads, such as FQ, counts as a region.
func (t Tag) HasKnownRegion() bool { return statesRegion(t.Region()) }

// MultiScript reports whether CLDR writes the tag's language in a script
// that varies by region: the script table holds a region row for the tag's
// own subtag or for its [Tag.Language] (kmr through ku). For such a language
// a tag stating a region but no script leaves the script to that region.
func (t Tag) MultiScript() bool { return t.multiScript }

// ISO3 returns the ISO 639-3 code of the tag's own language subtag, before
// macrolanguage folding: "fra" for fr-CA, "nob" for nb, "nor" for no. An ISO 639-2
// collection code, such as ber, has no ISO 639-3 code and comes back as it is. ISO3
// is "" for the zero Tag.
func (t Tag) ISO3() string {
	own := t.LanguageSubtag()
	if len(own) == 3 {
		return own
	}
	return iso3OfAlpha2()[own]
}

// ISO1 returns the tag's own language subtag, before macrolanguage folding,
// when it has two letters: "fr" for fr-CA and fra, "nb" for nob. Parse writes
// a language that has an ISO 639-1 code in that code, so ISO1 is "" for a
// three-letter subtag, such as cmn or yue, and for the zero Tag.
func (t Tag) ISO1() string {
	own := t.LanguageSubtag()
	if len(own) == 2 {
		return own
	}
	return ""
}

// iso3OfAlpha2 maps every canonical two-letter language subtag to its
// Base.ISO3. x/text builds a two-letter code's answer by concatenation, one
// allocation per call, so ISO3 reads this table to stay allocation-free like
// every other accessor. A canonical three-letter subtag is its own ISO3
// (TestISO3MatchesXText pins both facts against x/text).
var iso3OfAlpha2 = sync.OnceValue(func() map[string]string {
	codes := make(map[string]string, 200)
	for a := byte('a'); a <= 'z'; a++ {
		for b := byte('a'); b <= 'z'; b++ {
			code := string([]byte{a, b})
			if base, err := language.ParseBase(code); err == nil {
				codes[code] = base.ISO3()
			}
		}
	}
	return codes
})
