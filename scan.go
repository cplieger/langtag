package langtag

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/language"
)

// maxInputBytes caps Parse's input, whitespace included, before any other
// work. RFC 5646 §4.4.1 sets no maximum, and private use makes well-formed
// tags longer, so the cap sits at the top of the 64-to-255 range: an input
// over it returns at once, under it the cap bounds tokenizing, the duplicate
// checks and prefix matching, and x/text sees at most the 11-byte core. The
// cap bounds work rather than judging validity, and each byte lower would
// refuse more well-formed input.
const maxInputBytes = 255

// maxSubtags bounds the subtags of an input under the cap: each is at
// least one byte and all but the last end in a separator.
const maxSubtags = (maxInputBytes + 1) / 2

// regularLeadingExtlang is the one regular grandfathered tag that leads a
// longer tag with a script, region, variants or extensions: x/text already
// reads zh-min-nan-TW as nan-TW. The variant-tailed regular tags lead only
// variants, extensions and private use; the others match only whole.
const regularLeadingExtlang = "zh-min-nan"

// defaultTagName is the grandfathered tag the registry describes as "Default
// Language", a context-negotiation marker that names no language.
const defaultTagName = "i-default"

// signLanguages is the collective code whose region the registry's
// redundant sgn-XX tags read as one sign language.
const signLanguages = "sgn"

// isASCIISpace reports the six bytes strings.TrimSpace treats as ASCII space.
func isASCIISpace(c byte) bool {
	return c == ' ' || (c >= '\t' && c <= '\r')
}

// trimASCIISpace returns s without leading and trailing ASCII whitespace and
// the number of bytes cut from the front. A non-ASCII space is kept, so the
// byte scan refuses it.
func trimASCIISpace(s string) (trimmed string, lead int) {
	start, end := 0, len(s)
	for start < end && isASCIISpace(s[start]) {
		start++
	}
	for end > start && isASCIISpace(s[end-1]) {
		end--
	}
	return s[start:end], start
}

func isAlphaByte(c byte) bool { c |= 0x20; return c >= 'a' && c <= 'z' }

func isDigitByte(c byte) bool { return c >= '0' && c <= '9' }

func isSeparator(c byte) bool { return c == '-' || c == '_' }

// foldTag lowercases s and spells its separators '-', as the registry
// writes a tag.
func foldTag(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c == '_' {
			c = '-'
		}
		b[i] = lowerByte(c)
	}
	return string(b)
}

func lowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

func allAlpha(s string) bool {
	for i := range len(s) {
		if !isAlphaByte(s[i]) {
			return false
		}
	}
	return true
}

func allDigits(s string) bool {
	for i := range len(s) {
		if !isDigitByte(s[i]) {
			return false
		}
	}
	return true
}

// asciiEqualFold is strings.EqualFold without Unicode folding.
func asciiEqualFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		if lowerByte(a[i]) != lowerByte(b[i]) {
			return false
		}
	}
	return true
}

// lowerInto writes s, a subtag of at most 8 bytes, lowercased into buf.
// Indexing a map with string(lowerInto(...)) does not allocate.
func lowerInto(buf *[8]byte, s string) []byte {
	n := copy(buf[:], s)
	for i := range n {
		buf[i] = lowerByte(buf[i])
	}
	return buf[:n]
}

// The subtag shapes of RFC 5646 §2.1, on subtags of 1 to 8 alphanumerics.
func isLanguage(s string) bool { return (len(s) == 2 || len(s) == 3) && allAlpha(s) }
func isExtlang(s string) bool  { return len(s) == 3 && allAlpha(s) }
func isScript(s string) bool   { return len(s) == 4 && allAlpha(s) }
func isRegion(s string) bool   { return (len(s) == 2 && allAlpha(s)) || (len(s) == 3 && allDigits(s)) }
func isVariant(s string) bool  { return len(s) >= 5 || (len(s) == 4 && isDigitByte(s[0])) }

// isTField is a -t- field separator, ALPHA DIGIT (RFC 6497 §2.2).
func isTField(s string) bool { return len(s) == 2 && isAlphaByte(s[0]) && isDigitByte(s[1]) }

// span bounds one subtag, as offsets into the raw input.
type span struct{ at, end uint8 }

// narrow returns i as a span bound; i is an offset into an input of at
// most maxInputBytes, which fits a byte.
func narrow(i int) uint8 { return uint8(i) } //nolint:gosec // i <= maxInputBytes (255)

// tagScan is the pre-tokenizer's walk over one input's subtags.
type tagScan struct {
	raw string
	// irregular is the input as written when it is a whole irregular
	// grandfathered tag, which x/text may read as und (i-enochian).
	irregular string
	// subtags are the input's subtags in order, n of them.
	subtags [maxSubtags]span
	// variants index the variant subtags in subtags, nv of them.
	variants [maxSubtags]uint8
	n, nv    int
	// i is the next subtag to read; coreEnd ends the kept core
	// lang[-extlang][-Script][-Region] in raw.
	i, coreEnd int
	// script bounds the stated script subtag, the zero span when the input
	// states none: a script never starts at offset 0, where the language is.
	script span
	// lang bounds the language subtag the input names: its extlang when it
	// has one, else its primary subtag.
	lang span
	// statedRegion is whether the input itself holds the core's region, the
	// only region Parse keeps from x/text's answer.
	statedRegion bool
	// listed is whether lang is one of newLanguages, which the core names und.
	listed bool
}

func (g *tagScan) at(i int) string { return g.raw[g.subtags[i].at:g.subtags[i].end] }

// cur is the subtag at g.i, or "" when none is left. Every check of a shape has to refuse "",
// which allAlpha and allDigits by themselves accept.
func (g *tagScan) cur() string {
	if g.i < g.n {
		return g.at(g.i)
	}
	return ""
}

func (g *tagScan) refuse(why reason, i int) refusal {
	return refusal{why: why, at: int(g.subtags[i].at), end: int(g.subtags[i].end)}
}

// split fills subtags from raw[lo:hi], which holds only ASCII letters,
// digits and separators, refusing an empty subtag or one over 8 bytes.
func (g *tagScan) split(raw string, lo, hi int) refusal {
	g.raw = raw
	start := lo
	for i := lo; i <= hi; i++ {
		if i < hi && !isSeparator(raw[i]) {
			continue
		}
		switch {
		case i == start:
			return refusal{why: reasonEmptySubtag, at: start, end: start}
		case i-start > 8:
			return refusal{why: reasonLongSubtag, at: start, end: i}
		}
		g.subtags[g.n] = span{narrow(start), narrow(i)}
		g.n++
		start = i + 1
	}
	return refusal{}
}

// langtag reads RFC 5646 §2.1's langtag production from the first subtag.
func (g *tagScan) langtag() refusal {
	if !isLanguage(g.at(0)) {
		// A leading "x" sits in a legal position (RFC 5646 §2.1 rule 4),
		// so the refusal is that private use alone names no language, not
		// that the subtag is misplaced.
		if len(g.at(0)) == 1 && lowerByte(g.at(0)[0]) == 'x' {
			if g.n == 1 {
				return g.refuse(reasonPrivateUse, 0)
			}
			return g.refuse(reasonPrivateUseOnly, 0)
		}
		return g.refuse(reasonSubtag, 0)
	}
	g.i, g.coreEnd, g.lang = 1, int(g.subtags[0].end), g.subtags[0]
	if r := g.extlang(); !r.ok() {
		return r
	}
	return g.fromScript()
}

// extlang keeps a 3-letter subtag after the primary only when the registry
// names that primary, or an ISO 639-2 spelling of it, as its Prefix: x/text
// would otherwise let it replace the language (en-USA read as Usarufa).
func (g *tagScan) extlang() refusal {
	if !isExtlang(g.cur()) {
		return refusal{}
	}
	var eb, pb [8]byte
	prefix, found := extlangPrefix[string(lowerInto(&eb, g.at(g.i)))]
	primary := lowerInto(&pb, g.at(0))
	if found && (prefix == string(primary) || prefixSpellings[string(primary)] == prefix) {
		g.coreEnd, g.lang = int(g.subtags[g.i].end), g.subtags[g.i]
		g.i++
		return refusal{}
	}
	r := g.refuse(reasonSubtag, g.i)
	r.name = g.at(0)
	return r
}

// fromScript reads the optional script and region, then the rest.
func (g *tagScan) fromScript() refusal {
	if isScript(g.cur()) {
		g.script = g.subtags[g.i]
		g.coreEnd = int(g.subtags[g.i].end)
		g.i++
	}
	if isRegion(g.cur()) {
		g.coreEnd = int(g.subtags[g.i].end)
		g.statedRegion = true
		g.i++
	}
	return g.fromVariants()
}

// fromVariants reads variants, extensions and private use, and refuses a
// subtag left over.
func (g *tagScan) fromVariants() refusal {
	if r := g.scanVariants(); !r.ok() {
		return r
	}
	if r := g.scanExtensions(); !r.ok() {
		return r
	}
	if g.i < g.n {
		return g.refuse(reasonSubtag, g.i)
	}
	return refusal{}
}

// scanVariants records each variant, refusing one checkVariant refuses.
func (g *tagScan) scanVariants() refusal {
	for ; isVariant(g.cur()); g.i++ {
		if r := g.checkVariant(g.variants[:g.nv]); !r.ok() {
			return r
		}
		g.variants[g.nv] = narrow(g.i)
		g.nv++
	}
	return refusal{}
}

// checkVariant refuses the variant at g.i when it repeats one at earlier
// (RFC 5646 §2.2.5 rule 5) or is the final subtag of a regular
// grandfathered tag, which names a language a variant position would drop.
func (g *tagScan) checkVariant(earlier []uint8) refusal {
	v := g.at(g.i)
	if tag := regularTagOfTail(v); tag != "" {
		r := g.refuse(reasonGrandfatheredTail, g.i)
		r.name = tag
		return r
	}
	if g.repeats(earlier, g.i) {
		return g.refuse(reasonRepeatedVariant, g.i)
	}
	return refusal{}
}

// regularTagOfTail returns the regular grandfathered tag v ends, or "".
func regularTagOfTail(v string) string {
	var buf [8]byte
	tail := lowerInto(&buf, v)
	if _, found := regularTails[string(tail)]; !found {
		return ""
	}
	for _, rt := range regularTags {
		if t := rt.tag; len(t) > len(tail) && t[len(t)-len(tail)-1] == '-' && t[len(t)-len(tail):] == string(tail) {
			return t
		}
	}
	return ""
}

// singletonBit is c's bit in a set of singletons, c a lowercase
// alphanumeric.
func singletonBit(c byte) uint64 {
	if isDigitByte(c) {
		return 1 << (c - '0')
	}
	return 1 << (10 + c - 'a')
}

// scanExtensions reads extensions, then private use to the end, refusing a
// repeated singleton (RFC 5646 §2.2.6 rule 3) and one with no subtags.
func (g *tagScan) scanExtensions() refusal {
	var seen uint64
	for len(g.cur()) == 1 {
		c := lowerByte(g.at(g.i)[0])
		if c == 'x' {
			if g.i+1 == g.n {
				return g.refuse(reasonPrivateUse, g.i)
			}
			g.i = g.n
			return refusal{}
		}
		if seen&singletonBit(c) != 0 {
			return g.refuse(reasonRepeatedSingleton, g.i)
		}
		seen |= singletonBit(c)
		if r := g.scanExtension(c); !r.ok() {
			return r
		}
	}
	return refusal{}
}

// scanExtension reads the extension whose singleton c is at g.i.
func (g *tagScan) scanExtension(c byte) refusal {
	singleton := g.i
	g.i++
	var r refusal
	switch c {
	case 'u':
		r = g.scanU()
	case 't':
		r = g.scanT()
	default:
		for len(g.cur()) >= 2 {
			g.i++
		}
	}
	switch {
	case !r.ok():
		return r
	case g.i > singleton+1:
		return refusal{}
	case len(g.cur()) > 1:
		return g.refuse(reasonSubtag, g.i)
	}
	return g.refuse(reasonExtension, singleton)
}

// scanU reads a -u- extension's attributes and keywords (RFC 6067 §2.1),
// refusing a key with no type and a key that appears twice.
func (g *tagScan) scanU() refusal {
	for len(g.cur()) >= 3 {
		g.i++
	}
	return g.scanKeyed(func(s string) bool { return len(s) == 2 }, reasonKeyNoType, reasonKeyRepeated, nil)
}

// scanT reads a -t- extension: an optional source tag, then fields (RFC
// 6497 §2.2).
func (g *tagScan) scanT() refusal {
	if isLanguage(g.cur()) {
		if r := g.scanTSource(); !r.ok() {
			return r
		}
	}
	return g.scanKeyed(isTField, reasonFieldNoSubtags, reasonFieldRepeated, g.checkMechanismDate)
}

// scanTSource reads the source tag, which RFC 6497 §2.2 requires in
// canonical form: no extlang (RFC 5646 §4.5), so a 3-letter subtag after
// its language is refused, and its variants held to checkVariant among
// themselves, apart from the outer tag's.
func (g *tagScan) scanTSource() refusal {
	g.i++
	if isScript(g.cur()) {
		g.i++
	}
	if isRegion(g.cur()) {
		g.i++
	}
	var variants [maxSubtags]uint8
	nv := 0
	for ; isVariant(g.cur()); g.i++ {
		if r := g.checkVariant(variants[:nv]); !r.ok() {
			return r
		}
		variants[nv] = narrow(g.i)
		nv++
	}
	return refusal{}
}

// scanKeyed reads keys, each followed by one or more 3-to-8 character
// subtags, refusing a key with none (empty), a key seen before (repeat)
// and a field checkField, when set, refuses.
func (g *tagScan) scanKeyed(isKey func(string) bool, empty, repeat reason, checkField func(key int) refusal) refusal {
	var keys [maxSubtags]uint8
	nk := 0
	for isKey(g.cur()) {
		key := g.i
		if g.repeats(keys[:nk], key) {
			return g.refuse(repeat, key)
		}
		keys[nk] = narrow(key)
		nk++
		g.i++
		for len(g.cur()) >= 3 {
			g.i++
		}
		if g.i == key+1 {
			return g.refuse(empty, key)
		}
		if checkField != nil {
			if r := checkField(key); !r.ok() {
				return r
			}
		}
	}
	return refusal{}
}

// repeats reports whether subtag i equals, ASCII case folded, one at seen.
func (g *tagScan) repeats(seen []uint8, i int) bool {
	for _, j := range seen {
		if asciiEqualFold(g.at(int(j)), g.at(i)) {
			return true
		}
	}
	return false
}

// checkMechanismDate refuses a purely numeric subtag of the m0 field at key
// unless it is a Gregorian date YYYY, YYYYMM or YYYYMMDD ending the field
// after a mechanism subtag (RFC 6497 §2.5 b).
func (g *tagScan) checkMechanismDate(key int) refusal {
	if !asciiEqualFold(g.at(key), "m0") {
		return refusal{}
	}
	for j := key + 1; j < g.i; j++ {
		if s := g.at(j); allDigits(s) && (j == key+1 || j != g.i-1 || !isDate(s)) {
			return g.refuse(reasonMechanismDate, j)
		}
	}
	return refusal{}
}

// isDate reports whether s, all digits, is YYYY, YYYYMM or YYYYMMDD with a
// month and day the Gregorian calendar has.
func isDate(s string) bool {
	if len(s) != 4 && len(s) != 6 && len(s) != 8 {
		return false
	}
	year, _ := strconv.Atoi(s[:4])
	if len(s) == 4 {
		return true
	}
	month, _ := strconv.Atoi(s[4:6])
	if month < 1 || month > 12 {
		return false
	}
	if len(s) == 6 {
		return true
	}
	day, _ := strconv.Atoi(s[6:])
	return day >= 1 && day <= time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// checkPrefixes refuses a registered variant when none of its registry
// prefixes precedes it (the Prefix field, RFC 5646 §2.2.5, enforced
// strictly). It reads x/text's canonical base, script and region, so every
// spelling of one core gets one verdict; a base in extlang form also tries
// its registered prefix (cmn-Latn meets pinyin's zh-Latn).
func (g *tagScan) checkPrefixes(base, script, region string) refusal {
	folded := extlangPrefix[base]
	for k := range g.nv {
		var buf [8]byte
		prefixes := variantPrefixes[string(lowerInto(&buf, g.at(int(g.variants[k]))))]
		if len(prefixes) == 0 {
			continue
		}
		matched := false
		for _, p := range prefixes {
			if g.prefixMatches(p, base, script, region, k) || (folded != "" && g.prefixMatches(p, folded, script, region, k)) {
				matched = true
				break
			}
		}
		if !matched {
			return g.refuse(reasonVariantPrefix, int(g.variants[k]))
		}
	}
	return refusal{}
}

// prefixMatches reports whether prefix p's language is base and each of
// its later subtags appears, in order, in [script, region, the variants
// before variant k] (RFC 4647 §3.3.2 extended filtering).
func (g *tagScan) prefixMatches(p, base, script, region string, k int) bool {
	lang, rest, _ := strings.Cut(p, "-")
	if lang != base {
		return false
	}
	next := 0
	for rest != "" {
		var sub string
		sub, rest, _ = strings.Cut(rest, "-")
		for next < 2+k && !asciiEqualFold(g.element(next, script, region), sub) {
			next++
		}
		if next == 2+k {
			return false
		}
		next++
	}
	return true
}

// element is position i of prefixMatches' sequence.
func (g *tagScan) element(i int, script, region string) string {
	switch i {
	case 0:
		return script
	case 1:
		return region
	}
	return g.at(int(g.variants[i-2]))
}

// variantAlias returns the language the first variant with a CLDR
// language-changing alias names after base, and the region the first
// variant with a CLDR region alias names, each "" when none does.
func (g *tagScan) variantAlias(base string) (lang, region string) {
	for k := range g.nv {
		var vb [8]byte
		v := lowerInto(&vb, g.at(int(g.variants[k])))
		var kb [16]byte
		key := append(append(append(kb[:0], base...), '-'), v...)
		if lang == "" {
			lang = variantAliases[string(key)]
		}
		if region == "" {
			region = variantRegions[string(v)]
		}
	}
	return lang, region
}

// grandfatheredKind is how matchGrandfathered matched a grandfathered tag.
type grandfatheredKind uint8

const (
	_            grandfatheredKind = iota // the zero value: no grandfathered tag
	defaultTag                            // i-default, which names no language
	irregular                             // a whole irregular tag, x/text's to answer
	regularWhole                          // a whole regular tag
	regularExt                            // zh-min-nan leading the rest
	regularVar                            // a variant-tailed regular tag leading the rest
)

// grandfathered is matchGrandfathered's result: language is a regular tag's language,
// and end and subtags bound the tag in s.
type grandfathered struct {
	language     string
	end, subtags int
	kind         grandfatheredKind
}

// matchGrandfathered matches s, ASCII case and '_' folded, against the
// registry's grandfathered tags: an irregular tag only as the whole input,
// a regular one whole or leading as regularLeadingExtlang says (RFC 5646
// §2.2.8 replaces a grandfathered tag only in its entirety).
func matchGrandfathered(s string) grandfathered {
	var buf [11]byte
	n := min(len(s), len(buf))
	for i := range n {
		buf[i] = lowerByte(s[i])
		if buf[i] == '_' {
			buf[i] = '-'
		}
	}
	if len(s) <= len(buf) {
		if string(buf[:n]) == defaultTagName {
			return grandfathered{kind: defaultTag}
		}
		if _, found := irregularTags[string(buf[:n])]; found {
			return grandfathered{kind: irregular}
		}
	}
	for _, rt := range regularTags {
		end := len(rt.tag)
		if end > n || string(buf[:end]) != rt.tag || (end < len(s) && !isSeparator(s[end])) {
			continue
		}
		m := grandfathered{language: rt.language, end: end, subtags: strings.Count(rt.tag, "-") + 1}
		_, tailed := regularTails[rt.tag[strings.LastIndexByte(rt.tag, '-')+1:]]
		switch {
		case rt.tag == regularLeadingExtlang:
			m.kind = regularExt
		case tailed:
			m.kind = regularVar
		case end == len(s):
			m.kind = regularWhole
		default:
			continue
		}
		return m
	}
	return grandfathered{}
}

// kept is what parse keeps of one input: the core x/text canonicalizes, the
// stated script, and the language the input names ("" for an irregular tag).
// The script stays out of the core because x/text's compact core packs a
// script id into eight bits (GetCompactCore, internal/language/compact.go),
// so a script id above 255 loses its top bit into the language field:
// language.Parse("emi-Zmth") answers "en".
type kept struct{ core, script, lang string }

// xtextCore returns what x/text canonicalizes: head, then the kept core
// from raw[from:], with the stated script and its separator left out. One of
// newLanguages is und there, since x/text may refuse it.
func (g *tagScan) xtextCore(head string, from int) kept {
	k := kept{core: head + g.raw[from:g.coreEnd], lang: head}
	if head == "" {
		k.lang = g.raw[g.lang.at:g.lang.end]
		var lb [8]byte
		if _, listed := newLanguages[string(lowerInto(&lb, k.lang))]; listed {
			g.listed, head, from = true, "und", int(g.lang.end)
			k.core = head + g.raw[from:g.coreEnd]
		}
	}
	if g.script.end != 0 {
		k.core = head + g.raw[from:int(g.script.at)-1] + g.raw[int(g.script.end):g.coreEnd]
		k.script = g.raw[g.script.at:g.script.end]
	}
	return k
}

// coreName is the core a refusal names: as the input writes it where the core
// holds und in place of one of newLanguages.
func (g *tagScan) coreName(k kept) string {
	if g.listed {
		return g.raw[g.lang.at:g.coreEnd]
	}
	return k.core
}

// pretokenize runs the byte scan, the grandfathered match and the grammar
// on s, raw trimmed to raw[lo:hi]. It returns what parse keeps, with g
// holding the variants.
func pretokenize(g *tagScan, raw string, lo, hi int) (kept, refusal) {
	for i := lo; i < hi; i++ {
		if c := raw[i]; !isAlphaByte(c) && !isDigitByte(c) && !isSeparator(c) {
			return kept{}, refusal{why: reasonByte, at: i, end: i + 1}
		}
	}
	s := raw[lo:hi]
	m := matchGrandfathered(s)
	switch m.kind {
	case defaultTag:
		return kept{}, refusal{why: reasonNoLanguage, name: defaultTagName}
	case irregular:
		g.irregular = s
		return kept{core: s}, refusal{}
	case regularWhole:
		return kept{core: m.language, lang: m.language}, refusal{}
	default:
		if r := g.split(raw, lo, hi); !r.ok() {
			return kept{}, r
		}
	}
	switch m.kind {
	case regularExt:
		g.i, g.coreEnd = m.subtags, lo+m.end
		if r := g.fromScript(); !r.ok() {
			return kept{}, r
		}
		return g.xtextCore(m.language, lo+m.end), refusal{}
	case regularVar:
		g.i = m.subtags
		if r := g.fromVariants(); !r.ok() {
			return kept{}, r
		}
		return kept{core: m.language, lang: m.language}, refusal{}
	default:
		if r := g.langtag(); !r.ok() {
			return kept{}, r
		}
		return g.xtextCore("", lo), refusal{}
	}
}

// regularTag is one regular grandfathered tag, lowercased, and the language
// it names (registrytable.go).
type regularTag struct {
	tag, language string
}

// reason is why parse refused an input.
type reason uint8

const (
	reasonNone reason = iota
	reasonOverCap
	reasonEmpty
	reasonByte
	reasonEmptySubtag
	reasonLongSubtag
	reasonSubtag
	reasonRepeatedVariant
	reasonRepeatedSingleton
	reasonGrandfatheredTail
	reasonVariantPrefix
	reasonKeyNoType
	reasonKeyRepeated
	reasonFieldNoSubtags
	reasonFieldRepeated
	reasonMechanismDate
	reasonExtension
	reasonPrivateUse
	reasonPrivateUseOnly
	reasonNoLanguage
	reasonPrivateLanguage
	reasonXText
	reasonXTextScript
)

// refusal is parse's verdict on a refused input, the zero value on success.
// It holds offsets rather than strings so that Parse allocates nothing to
// refuse; only MustParse formats it.
type refusal struct {
	xerr error
	// name is a whole tag, a language or a core the reason names
	// ("i-default", "und", the primary an extlang was tried against, the
	// core x/text refused).
	name string
	// at and end bound the byte or subtag the reason names, offsets into
	// the raw input; size is len(raw).
	at, end, size int
	why           reason
}

func (r refusal) ok() bool { return r.why == reasonNone }

// subtagReasons phrase each reason that names one subtag: the noun before
// the quoted subtag and the clause after its offset.
const (
	phraseRepeats   = "repeats"
	phraseNoSubtags = "has no subtags"
)

var subtagReasons = map[reason][2]string{
	reasonLongSubtag:        {"subtag", "is longer than 8 characters"},
	reasonRepeatedVariant:   {"variant", phraseRepeats},
	reasonRepeatedSingleton: {"singleton", phraseRepeats},
	reasonKeyNoType:         {"-u- key", "has no type"},
	reasonKeyRepeated:       {"-u- key", phraseRepeats},
	reasonFieldNoSubtags:    {"-t- field", phraseNoSubtags},
	reasonFieldRepeated:     {"-t- field", phraseRepeats},
	reasonMechanismDate:     {"-t- m0 subtag", "is not a date YYYY, YYYYMM or YYYYMMDD ending the field after a mechanism"},
	reasonExtension:         {"extension", phraseNoSubtags},
	reasonPrivateUse:        {"private use", phraseNoSubtags},
	reasonPrivateUseOnly:    {"private use", "is the whole tag, which names no language"},
}

// describe returns r's reason for raw, the input parse refused.
func (r refusal) describe(raw string) string {
	sub := strconv.Quote(raw[r.at:r.end])
	at := " at offset " + strconv.Itoa(r.at) + " "
	if phrase, found := subtagReasons[r.why]; found {
		return phrase[0] + " " + sub + at + phrase[1]
	}
	switch r.why {
	case reasonEmpty:
		return "empty after trimming ASCII whitespace"
	case reasonByte:
		return fmt.Sprintf("byte %#02x%sis not an ASCII letter, digit, '-' or '_'", raw[r.at], at)
	case reasonEmptySubtag:
		return "empty subtag" + strings.TrimSuffix(at, " ")
	case reasonSubtag:
		if r.name != "" {
			return "subtag " + sub + at + "is not an extlang registered for " + strconv.Quote(r.name) + ", a script or a region"
		}
		return "subtag " + sub + at + "does not fit its position"
	case reasonGrandfatheredTail:
		return "subtag " + sub + at + "ends the grandfathered tag " + strconv.Quote(r.name) + " and is not a variant"
	case reasonVariantPrefix:
		return "variant " + sub + at + "needs the prefix " + quoteJoin(variantPrefixes[strings.ToLower(raw[r.at:r.end])], " or ")
	case reasonNoLanguage:
		return strconv.Quote(foldTag(r.name)) + " names no language"
	case reasonPrivateLanguage:
		return "a private-use language (qaa to qtz) names no language"
	case reasonXText:
		return "core " + strconv.Quote(r.name) + ": x/text: " + r.xerr.Error()
	case reasonXTextScript:
		return "script " + strconv.Quote(r.name) + ": x/text: " + r.xerr.Error()
	default:
		return "not a language tag"
	}
}

func quoteJoin(ss []string, sep string) string {
	q := make([]string, len(ss))
	for i, s := range ss {
		q[i] = strconv.Quote(s)
	}
	return strings.Join(q, sep)
}

// err returns r as MustParse's error for raw. An over-cap input is not
// echoed, so the message stays short whatever raw holds.
func (r refusal) err(raw string) error {
	if r.why == reasonOverCap {
		return fmt.Errorf("langtag: MustParse: input of %d bytes is over the %d-byte cap", r.size, maxInputBytes)
	}
	return fmt.Errorf("langtag: MustParse(%q): %s", raw, r.describe(raw))
}

// canonScript returns the stated script in title case, with CLDR's script
// alias applied (Qaai is Zinh), or a refusal when neither newScripts nor
// x/text's copy of the registry holds it. The script is checked on its own
// because no tag carrying it reaches x/text.
func canonScript(stated string) (string, refusal) {
	var lb [8]byte
	s, listed := newScripts[string(lowerInto(&lb, stated))]
	if !listed {
		sc, err := language.ParseScript(stated)
		if err != nil {
			return "", refusal{why: reasonXTextScript, name: stated, xerr: err}
		}
		s = sc.String()
	}
	if alias, found := scriptAliases[s]; found {
		return alias, refusal{}
	}
	return s, refusal{}
}

// identity runs the variant prefix check, the variants' CLDR aliases and
// the sign-language region on x/text's canonical core and the stated script.
func (g *tagScan) identity(lang primary, script string, region language.Region) (primary, language.Region, refusal) {
	if g.nv > 0 {
		var r refusal
		if lang, region, r = g.variantIdentity(lang, script, region); !r.ok() {
			return lang, region, r
		}
	}
	if lang.name == signLanguages && region != (language.Region{}) {
		if sign, found := sgnRegions[region.String()]; found {
			// The region named the sign language (the registry's redundant
			// sgn-XX Preferred-Value), so it is not kept beside it.
			lang, region = primaryOf(sign), language.Region{}
		}
	}
	return lang, region, refusal{}
}

// variantIdentity checks the variants' prefixes and applies their aliases.
// A region the input states wins over a region alias, which then only drops
// its variant. A sign-language region is read as its language first, so
// sgn-US-blasl meets blasl's ase.
func (g *tagScan) variantIdentity(lang primary, script string, region language.Region) (primary, language.Region, refusal) {
	var regionS string
	if region != (language.Region{}) {
		regionS = region.String()
	}
	prefixName, prefixRegion := lang.name, regionS
	if sign, found := sgnRegions[regionS]; found && lang.name == signLanguages {
		prefixName, prefixRegion = sign, ""
	}
	if r := g.checkPrefixes(prefixName, script, prefixRegion); !r.ok() {
		return lang, region, r
	}
	aliasLang, aliasRegion := g.variantAlias(lang.name)
	if aliasLang != "" {
		lang = primaryOf(aliasLang)
	}
	if aliasRegion != "" && !g.statedRegion {
		region = language.MustParseRegion(aliasRegion)
	}
	return lang, region, refusal{}
}
