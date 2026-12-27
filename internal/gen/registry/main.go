// Command registry writes langtag's registry table, registrytable.go, from
// the IANA Language Subtag Registry and CLDR's supplementalMetadata.xml at
// the pins internal/cldr holds, and testdata/variant-prefixes.txt, the
// registry's raw variant Prefix fields, which the parser's tests replay.
//
//	go -C internal/gen run ./registry
//
// go generate runs it through doc.go.
package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/cplieger/langtag/v3/internal/cldr"
	"github.com/cplieger/langtag/v3/internal/gen/iana"
	"github.com/cplieger/langtag/v3/internal/gen/publish"
	"github.com/cplieger/langtag/v3/internal/gen/source"
	"golang.org/x/text/language"
)

const (
	tableFile  = "registrytable.go"
	prefixFile = "testdata/variant-prefixes.txt"
)

// The Type of a registry language and script record.
const (
	languageType = "language"
	scriptType   = "script"
)

// addedSince is the Added date from which a language or script is listed for the
// parser. x/text v0.45.0's copy of the registry holds every one entered before it.
// A fixed date keeps a row in the list once x/text learns it too.
const addedSince = "2023-10-16"

// RFC 5646 §2.1 fixes both grandfathered lists.
const (
	wantIrregular = 17
	wantRegular   = 9
)

func main() {
	root := flag.String("root", source.Root, "langtag's module root")
	flag.Parse()
	if err := run(context.Background(), *root, source.Reader(*root)); err != nil {
		fmt.Fprintln(os.Stderr, "registry:", err)
		os.Exit(1)
	}
}

// readFunc returns a file at the pin, refusing other bytes; source.Reader
// outside tests.
type readFunc func(ctx context.Context, f cldr.File) ([]byte, error)

// run writes dir's table and raw prefix list from the pinned inputs.
func run(ctx context.Context, dir string, read readFunc) error {
	reg, err := read(ctx, cldr.Registry)
	if err != nil {
		return err
	}
	meta, err := read(ctx, cldr.SupplementalMetadata)
	if err != nil {
		return err
	}
	t, err := build(reg, meta)
	if err != nil {
		return err
	}
	pin := cldr.Pinned()
	table, err := render(t, reg, meta, pin)
	if err != nil {
		return err
	}
	g, ok := cldr.GeneratedFile(prefixFile)
	if !ok {
		return fmt.Errorf("%s is not one of cldr.GeneratedFiles(), so a half-finished regeneration would leave it unnoticed", prefixFile)
	}
	return publish.Write(ctx, dir, []publish.Output{{Path: tableFile, Body: table}, {Path: prefixFile, Body: renderPrefixes(t, g)}})
}

type supplementalMetadata struct {
	Aliases []languageAlias `xml:"metadata>alias>languageAlias"`
	Scripts []scriptAlias   `xml:"metadata>alias>scriptAlias"`
}

type languageAlias struct {
	Type        string `xml:"type,attr"`
	Replacement string `xml:"replacement,attr"`
	Reason      string `xml:"reason,attr"`
}

type scriptAlias struct {
	Type        string `xml:"type,attr"`
	Replacement string `xml:"replacement,attr"`
}

// regularRow is one regular grandfathered tag and the language it names;
// source is the CLDR row it came from when the registry gives none.
type regularRow struct {
	tag, language, source string
}

// newLanguage is one language entered since addedSince and the macrolanguage
// CLDR folds it into, itself without one.
type newLanguage struct {
	own, macro string
}

// rawPrefix is one registry Prefix field of a variant, lowercased and
// unrewritten.
type rawPrefix struct {
	variant, prefix string
}

// tables is everything registrytable.go holds.
type tables struct {
	extlang     map[string]string
	spellings   map[string]string
	variants    map[string][]string
	sgn         map[string]string
	aliases     map[string]string
	regions     map[string]string
	scripts     map[string]string
	preferred   map[string]string
	fileDate    string
	languages   []newLanguage
	newScripts  []string
	irregular   []string
	regular     []regularRow
	tails       []string
	rawPrefixes []rawPrefix
}

// build derives every table from the registry and supplementalMetadata.xml.
func build(reg, meta []byte) (*tables, error) {
	fileDate, recs, err := iana.ParseRecords(reg)
	if err != nil {
		return nil, err
	}
	var md supplementalMetadata
	if xmlErr := xml.Unmarshal(meta, &md); xmlErr != nil {
		return nil, fmt.Errorf("supplementalMetadata.xml: %w", xmlErr)
	}
	t := &tables{fileDate: fileDate}
	if t.extlang, err = extlangs(recs); err != nil {
		return nil, err
	}
	t.spellings = spellings(md.Aliases, t.extlang)
	grandfathered, err := t.grandfathered(recs, md.Aliases)
	if err != nil {
		return nil, err
	}
	if vErr := t.variantTables(recs, md.Aliases); vErr != nil {
		return nil, vErr
	}
	if t.sgn, err = iana.SignLanguages(recs); err != nil {
		return nil, err
	}
	t.aliases = variantAliases(md.Aliases, grandfathered)
	t.regions = variantRegions(md.Aliases)
	if t.scripts, err = scriptAliases(md.Scripts); err != nil {
		return nil, err
	}
	if t.languages, err = newLanguages(recs, md.Aliases); err != nil {
		return nil, err
	}
	t.newScripts = newScripts(recs)
	if t.preferred, err = preferredLanguages(recs, t.languages); err != nil {
		return nil, err
	}
	return t, nil
}

// newLanguages returns the languages entered since addedSince. It leaves out one
// x/text reads as another code: bih, which it knows as bh. It refuses one CLDR
// replaces for another reason than a macrolanguage, unless the registry replaces
// it too, which preferredLanguages answers.
func newLanguages(recs []iana.Record, aliases []languageAlias) ([]newLanguage, error) {
	alias := map[string]languageAlias{}
	for _, a := range aliases {
		alias[a.Type] = a
	}
	var out []newLanguage
	for _, r := range recs {
		if r.One("Type") != languageType || r.One("Added") < addedSince {
			continue
		}
		sub := strings.ToLower(r.One("Subtag"))
		if b, err := language.ParseBase(sub); err == nil && b.String() != sub {
			continue
		}
		n := newLanguage{own: sub, macro: sub}
		if a, found := alias[sub]; found && r.One("Preferred-Value") == "" {
			if a.Reason != "macrolanguage" || !isBareLanguage(a.Replacement) {
				return nil, fmt.Errorf("new language %q has the CLDR alias %q (%s), want a macrolanguage", sub, a.Replacement, a.Reason)
			}
			n.macro = a.Replacement
		}
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b newLanguage) int { return cmp.Compare(a.own, b.own) })
	return out, nil
}

// newScripts returns the scripts entered since addedSince, in title case.
func newScripts(recs []iana.Record) []string {
	var out []string
	for _, r := range recs {
		if r.One("Type") == scriptType && r.One("Added") >= addedSince {
			out = append(out, r.One("Subtag"))
		}
	}
	slices.Sort(out)
	return out
}

// preferredLanguages refuses a Preferred-Value the registry deprecates too,
// which RFC 5646 §3.1.7 never chains, one neither x/text nor listed knows, and
// one x/text spells as a code no row maps back to it, since Parse writes the
// canonical subtag from this table (bh to bih).
func preferredLanguages(recs []iana.Record, listed []newLanguage) (map[string]string, error) {
	isListed := func(sub string) bool {
		return slices.ContainsFunc(listed, func(n newLanguage) bool { return n.own == sub })
	}
	deprecated := deprecatedLanguages(recs)
	out := map[string]string{}
	for _, r := range recs {
		pv := strings.ToLower(r.One("Preferred-Value"))
		if r.One("Type") != languageType || pv == "" {
			continue
		}
		sub := strings.ToLower(r.One("Subtag"))
		if deprecated[pv] {
			return nil, fmt.Errorf("language %q prefers %q, which the registry deprecates too", sub, pv)
		}
		if _, err := language.ParseBase(pv); err != nil && !isListed(pv) {
			return nil, fmt.Errorf("language %q prefers %q, which x/text does not know", sub, pv)
		}
		out[sub] = pv
	}
	for sub, pv := range out {
		if b, _ := language.ParseBase(pv); b.String() != pv && out[b.String()] != pv && !isListed(pv) {
			return nil, fmt.Errorf("language %q prefers %q, which x/text spells %q", sub, pv, b)
		}
	}
	return out, nil
}

func deprecatedLanguages(recs []iana.Record) map[string]bool {
	out := map[string]bool{}
	for _, r := range recs {
		if r.One("Type") == languageType && r.One("Deprecated") != "" {
			out[strings.ToLower(r.One("Subtag"))] = true
		}
	}
	return out
}

// extlangs maps each extlang subtag to its one Prefix.
func extlangs(recs []iana.Record) (map[string]string, error) {
	out := map[string]string{}
	for _, r := range recs {
		if r.One("Type") != "extlang" {
			continue
		}
		sub := strings.ToLower(r.One("Subtag"))
		if len(r["Prefix"]) != 1 {
			return nil, fmt.Errorf("extlang %q has %d Prefix fields, want 1", sub, len(r["Prefix"]))
		}
		out[sub] = strings.ToLower(r["Prefix"][0])
	}
	if len(out) == 0 {
		return nil, errors.New("registry has no extlang records")
	}
	return out, nil
}

// spellings maps each ISO 639-2 spelling CLDR folds onto an extlang prefix
// (an overlong or bibliographic alias) to that prefix.
func spellings(aliases []languageAlias, extlang map[string]string) map[string]string {
	prefixes := map[string]bool{}
	for _, p := range extlang {
		prefixes[p] = true
	}
	out := map[string]string{}
	for _, a := range aliases {
		if (a.Reason == "overlong" || a.Reason == "bibliographic") && len(a.Type) == 3 && isLower(a.Type) && prefixes[a.Replacement] {
			out[a.Type] = a.Replacement
		}
	}
	return out
}

// grandfathered fills the irregular, regular and tail tables and returns
// every grandfathered tag, lowercased.
func (t *tables) grandfathered(recs []iana.Record, aliases []languageAlias) (map[string]bool, error) {
	legacy := map[string]string{}
	for _, a := range aliases {
		if a.Reason == "legacy" {
			legacy[strings.ReplaceAll(a.Type, "_", "-")] = a.Replacement
		}
	}
	variants := subtagsOf(recs, "variant")
	all := map[string]bool{}
	for _, r := range recs {
		if r.One("Type") != "grandfathered" {
			continue
		}
		tag := strings.ToLower(r.One("Tag"))
		if len(tag) > 11 {
			return nil, fmt.Errorf("grandfathered tag %q is over 11 bytes", tag)
		}
		if all[tag] {
			return nil, fmt.Errorf("grandfathered tag %q repeats", tag)
		}
		all[tag] = true
		if err := t.addGrandfathered(tag, r.One("Preferred-Value"), legacy[tag], variants); err != nil {
			return nil, err
		}
	}
	if len(t.irregular) != wantIrregular || len(t.regular) != wantRegular {
		return nil, fmt.Errorf("registry splits the grandfathered tags %d irregular, %d regular; want %d and %d",
			len(t.irregular), len(t.regular), wantIrregular, wantRegular)
	}
	slices.Sort(t.irregular)
	slices.Sort(t.tails)
	slices.SortFunc(t.regular, func(a, b regularRow) int {
		return cmp.Or(cmp.Compare(len(b.tag), len(a.tag)), cmp.Compare(a.tag, b.tag))
	})
	return all, nil
}

// addGrandfathered files one lowercased grandfathered tag as irregular or
// regular, and a regular tag's variant-shaped tail.
func (t *tables) addGrandfathered(tag, preferred, legacy string, variants map[string]bool) error {
	if !isLangtag(tag) {
		t.irregular = append(t.irregular, tag)
		return nil
	}
	row, err := regular(tag, preferred, legacy)
	if err != nil {
		return err
	}
	t.regular = append(t.regular, row)
	tail := tag[strings.LastIndexByte(tag, '-')+1:]
	if !isVariant(tail) {
		return nil
	}
	if variants[tail] {
		return fmt.Errorf("the tail %q of grandfathered %q is a registered variant", tail, tag)
	}
	t.tails = append(t.tails, tail)
	return nil
}

// subtagsOf returns the lowercased Subtag of every record of type typ.
func subtagsOf(recs []iana.Record, typ string) map[string]bool {
	out := map[string]bool{}
	for _, r := range recs {
		if r.One("Type") == typ {
			out[strings.ToLower(r.One("Subtag"))] = true
		}
	}
	return out
}

// regular returns tag's row: its Preferred-Value, else the language of
// CLDR's legacy alias for it.
func regular(tag, preferred, legacy string) (regularRow, error) {
	if preferred != "" {
		if !isBareLanguage(preferred) {
			return regularRow{}, fmt.Errorf("grandfathered %q prefers %q, want one bare language", tag, preferred)
		}
		return regularRow{tag: tag, language: preferred}, nil
	}
	lang, _, _ := strings.Cut(legacy, "_")
	if !isBareLanguage(lang) {
		return regularRow{}, fmt.Errorf("grandfathered %q has no Preferred-Value and no CLDR legacy alias naming a language (%q)", tag, legacy)
	}
	return regularRow{tag: tag, language: lang, source: "CLDR supplementalMetadata.xml languageAlias " + strings.ReplaceAll(tag, "-", "_") + " " + legacy}, nil
}

// variantTables fills variants, each variant's Prefix values rewritten to
// the form x/text canonicalizes them to, and rawPrefixes.
func (t *tables) variantTables(recs []iana.Record, aliases []languageAlias) error {
	langAlias, preferred := bareLanguageAliases(aliases), replacedSubtags(recs)
	t.variants = map[string][]string{}
	for _, r := range recs {
		if r.One("Type") != "variant" {
			continue
		}
		v := strings.ToLower(r.One("Subtag"))
		var out []string
		for _, p := range r["Prefix"] {
			p = strings.ToLower(p)
			t.rawPrefixes = append(t.rawPrefixes, rawPrefix{v, p})
			canon, err := canonicalPrefix(p, t.extlang, langAlias, preferred)
			if err != nil {
				return fmt.Errorf("variant %q: %w", v, err)
			}
			if !slices.Contains(out, canon) {
				out = append(out, canon)
			}
		}
		t.variants[v] = out
	}
	return nil
}

// bareLanguageAliases maps each language CLDR replaces by a bare language
// for the alias reasons x/text applies when it canonicalizes.
func bareLanguageAliases(aliases []languageAlias) map[string]string {
	out := map[string]string{}
	for _, a := range aliases {
		switch a.Reason {
		case "deprecated", "legacy", "overlong", "bibliographic":
			if isLower(a.Type) && isBareLanguage(a.Replacement) {
				out[a.Type] = a.Replacement
			}
		}
	}
	return out
}

// replacedSubtags returns every language and region subtag the registry
// gives a Preferred-Value; extlang records, whose Preferred-Value is the
// subtag itself, are not read.
func replacedSubtags(recs []iana.Record) map[string]bool {
	out := map[string]bool{}
	for _, r := range recs {
		if typ := r.One("Type"); (typ == languageType || typ == "region") && r.One("Preferred-Value") != "" {
			out[strings.ToLower(r.One("Subtag"))] = true
		}
	}
	return out
}

// canonicalPrefix rewrites a lowercased Prefix to x/text's canonical form:
// a leading language-extlang pair collapses to the extlang (RFC 5646 §4.5),
// the language takes its CLDR bare-language alias, and each subtag takes
// its canonical case. It refuses a language or region the registry
// deprecates in favour of another, which x/text would rewrite, and a
// language x/text spells as another code (bih as bh), which the prefix check
// would never meet.
func canonicalPrefix(p string, extlang, langAlias map[string]string, preferred map[string]bool) (string, error) {
	subs := strings.Split(p, "-")
	for i, s := range subs {
		if (i == 0 || isRegion(s)) && preferred[s] {
			return "", fmt.Errorf("prefix %q names %q, which the registry replaces", p, s)
		}
	}
	if len(subs) > 1 && extlang[subs[1]] == subs[0] {
		subs = subs[1:]
	}
	named := subs[0]
	if r, ok := langAlias[subs[0]]; ok {
		subs[0] = r
	}
	if t, err := language.Parse(named); err == nil {
		if b, _, _ := t.Raw(); b.String() != subs[0] {
			return "", fmt.Errorf("prefix %q names %q, which x/text spells %q", p, named, b)
		}
	}
	for i, s := range subs[1:] {
		switch {
		case len(s) == 4 && isAlpha(s):
			subs[i+1] = strings.ToUpper(s[:1]) + s[1:]
		case isRegion(s):
			subs[i+1] = strings.ToUpper(s)
		}
	}
	return strings.Join(subs, "-"), nil
}

// variantAliases maps each CLDR deprecated lang_variant alias that names
// another language, written lang-variant, to that language.
func variantAliases(aliases []languageAlias, grandfathered map[string]bool) map[string]string {
	out := map[string]string{}
	for _, a := range aliases {
		lang, v, found := strings.Cut(a.Type, "_")
		if a.Reason != "deprecated" || !found || lang == "und" || !isBareLanguage(lang) || !isVariant(v) || !isBareLanguage(a.Replacement) {
			continue
		}
		if key := lang + "-" + v; !grandfathered[key] {
			out[key] = a.Replacement
		}
	}
	return out
}

// variantRegions maps each variant CLDR replaces by a region (und_aaland to
// und_AX) to that region.
func variantRegions(aliases []languageAlias) map[string]string {
	out := map[string]string{}
	for _, a := range aliases {
		v, ok := strings.CutPrefix(a.Type, "und_")
		region, rok := strings.CutPrefix(a.Replacement, "und_")
		if ok && rok && isVariant(v) && isRegion(region) && region == strings.ToUpper(region) {
			out[v] = region
		}
	}
	return out
}

// scriptAliases maps each script CLDR replaces to its replacement (Qaai to
// Zinh). The parser applies it to a stated script itself, because no tag
// carrying the script reaches x/text.
func scriptAliases(aliases []scriptAlias) (map[string]string, error) {
	out := map[string]string{}
	for _, a := range aliases {
		if !isScriptSubtag(a.Type) || !isScriptSubtag(a.Replacement) {
			return nil, fmt.Errorf("scriptAlias %q to %q is not a pair of script subtags", a.Type, a.Replacement)
		}
		out[a.Type] = a.Replacement
	}
	if len(out) == 0 {
		return nil, errors.New("supplementalMetadata.xml has no scriptAlias")
	}
	return out, nil
}

// isScriptSubtag reports whether s is a script subtag in the registry's
// title case (RFC 5646 §2.1.1), which is how x/text spells one.
func isScriptSubtag(s string) bool {
	return len(s) == 4 && isAlpha(s) && s == strings.ToUpper(s[:1])+strings.ToLower(s[1:])
}

// isLangtag reports whether a lowercased tag matches RFC 5646 §2.1's
// langtag production up to its variants, which is how the registry's
// regular grandfathered tags differ from the irregular ones.
func isLangtag(tag string) bool {
	subs := strings.Split(tag, "-")
	l := subs[0]
	if !isAlpha(l) || len(l) < 2 || len(l) > 8 {
		return false
	}
	i := 1
	if len(l) <= 3 {
		i = skipExtlangs(subs)
	}
	if i < len(subs) && len(subs[i]) == 4 && isAlpha(subs[i]) {
		i++
	}
	if i < len(subs) && isRegion(subs[i]) {
		i++
	}
	for i < len(subs) && isVariant(subs[i]) {
		i++
	}
	return i == len(subs)
}

// skipExtlangs returns the index after the up to three extlangs that
// follow subs[0].
func skipExtlangs(subs []string) int {
	i := 1
	for i < 4 && i < len(subs) && len(subs[i]) == 3 && isAlpha(subs[i]) {
		i++
	}
	return i
}

func isVariant(s string) bool {
	if !isAlnum(s) {
		return false
	}
	return (len(s) >= 5 && len(s) <= 8) || (len(s) == 4 && s[0] >= '0' && s[0] <= '9')
}

func isRegion(s string) bool {
	return (len(s) == 2 && isAlpha(s)) || (len(s) == 3 && isDigits(s))
}

func isBareLanguage(s string) bool { return (len(s) == 2 || len(s) == 3) && isLower(s) }

func isLower(s string) bool {
	for i := range len(s) {
		if s[i] < 'a' || s[i] > 'z' {
			return false
		}
	}
	return s != ""
}

func isAlpha(s string) bool {
	for i := range len(s) {
		if c := s[i] | 0x20; c < 'a' || c > 'z' {
			return false
		}
	}
	return s != ""
}

func isDigits(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

func isAlnum(s string) bool {
	for i := range len(s) {
		if c := s[i]; (c < '0' || c > '9') && ((c|0x20) < 'a' || (c|0x20) > 'z') {
			return false
		}
	}
	return s != ""
}

// render returns registrytable.go's source for t, naming both inputs, their
// SHA-256 and the registry's File-Date in its header.
func render(t *tables, reg, meta []byte, p cldr.Pin) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("// Code generated by go -C internal/gen run ./registry; DO NOT EDIT.\n\n")
	fmt.Fprintf(&b, "// Source: %s\n", cldr.Registry.URL(p))
	fmt.Fprintf(&b, "// Source: %s\n", cldr.SupplementalMetadata.URL(p))
	fmt.Fprintf(&b, "// IANA Language Subtag Registry File-Date: %s\n", t.fileDate)
	fmt.Fprintf(&b, "// %s SHA-256: %s\n", cldr.Registry.Base(), cldr.SHA256(reg))
	fmt.Fprintf(&b, "// CLDR tag: %s\n", p.Release)
	fmt.Fprintf(&b, "// %s SHA-256: %s\n\n", cldr.SupplementalMetadata.Base(), cldr.SHA256(meta))
	b.WriteString("package langtag\n\n")
	b.WriteString("// extlangPrefix maps each extlang subtag to its registered Prefix.\n")
	writeStringMap(&b, "extlangPrefix", t.extlang)
	b.WriteString("// prefixSpellings maps each ISO 639-2 spelling CLDR folds onto an extlang\n// prefix (an overlong or bibliographic alias) to that prefix.\n")
	writeStringMap(&b, "prefixSpellings", t.spellings)
	b.WriteString("// irregularTags are the grandfathered tags outside RFC 5646's langtag\n// production, lowercased.\n")
	writeSet(&b, "irregularTags", t.irregular)
	b.WriteString("// regularTags are the grandfathered tags inside the langtag production,\n// lowercased, longest first, each with the one language it names.\n")
	b.WriteString("var regularTags = []regularTag{\n")
	for _, r := range t.regular {
		fmt.Fprintf(&b, "{%q, %q},", r.tag, r.language)
		if r.source != "" {
			fmt.Fprintf(&b, " // %s", r.source)
		}
		b.WriteString("\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("// regularTails are the final subtags of regularTags that have the variant\n// shape.\n")
	writeSet(&b, "regularTails", t.tails)
	b.WriteString("// variantPrefixes maps every registered variant to its Prefix values in\n// x/text's canonical form, nil for a variant with none.\n")
	b.WriteString("var variantPrefixes = map[string][]string{\n")
	for _, v := range slices.Sorted(maps.Keys(t.variants)) {
		if ps := t.variants[v]; len(ps) == 0 {
			fmt.Fprintf(&b, "%q: nil,\n", v)
		} else {
			fmt.Fprintf(&b, "%q: {%s},\n", v, quoteAll(ps))
		}
	}
	b.WriteString("}\n\n")
	b.WriteString("// sgnRegions maps each region of a redundant sgn-XX tag to the sign\n// language its Preferred-Value names.\n")
	writeStringMap(&b, "sgnRegions", t.sgn)
	b.WriteString("// variantAliases maps lang-variant to the language CLDR's deprecated alias\n// for it names.\n")
	writeStringMap(&b, "variantAliases", t.aliases)
	b.WriteString("// variantRegions maps a variant to the region CLDR's alias for it names.\n")
	writeStringMap(&b, "variantRegions", t.regions)
	b.WriteString("// scriptAliases maps a script to the script CLDR's deprecated alias for it\n// names.\n")
	writeStringMap(&b, "scriptAliases", t.scripts)
	b.WriteString("// preferredLanguages maps each language subtag the registry deprecates\n// with a Preferred-Value to that value.\n")
	writeStringMap(&b, "preferredLanguages", t.preferred)
	fmt.Fprintf(&b, "// newLanguages are the languages the registry has entered since %s, apart\n// from one x/text reads as another code (bih as bh), each with its macrolanguage\n// in CLDR, itself without one.\n", addedSince)
	b.WriteString("var newLanguages = map[string]newLanguage{\n")
	for _, n := range t.languages {
		fmt.Fprintf(&b, "%q: {own: %q, macro: %q},\n", n.own, n.own, n.macro)
	}
	b.WriteString("}\n\n")
	fmt.Fprintf(&b, "// newScripts are the scripts the registry has entered since %s, keyed in\n// lower case.\n", addedSince)
	b.WriteString("var newScripts = map[string]string{\n")
	for _, s := range t.newScripts {
		fmt.Fprintf(&b, "%q: %q,\n", strings.ToLower(s), s)
	}
	b.WriteString("}\n")
	return format.Source(b.Bytes())
}

func writeStringMap(b *bytes.Buffer, name string, m map[string]string) {
	fmt.Fprintf(b, "var %s = map[string]string{\n", name)
	for _, k := range slices.Sorted(maps.Keys(m)) {
		fmt.Fprintf(b, "%q: %q,\n", k, m[k])
	}
	b.WriteString("}\n\n")
}

func writeSet(b *bytes.Buffer, name string, keys []string) {
	fmt.Fprintf(b, "var %s = map[string]struct{}{\n", name)
	for _, k := range keys {
		fmt.Fprintf(b, "%q: {},\n", k)
	}
	b.WriteString("}\n\n")
}

func quoteAll(ss []string) string {
	q := make([]string, len(ss))
	for i, s := range ss {
		q[i] = fmt.Sprintf("%q", s)
	}
	return strings.Join(q, ", ")
}

// renderPrefixes returns variant-prefixes.txt: the pin header cldr.Stale
// reads back, then one "variant prefix" line per registry Prefix field, in
// registry order.
func renderPrefixes(t *tables, g cldr.Generated) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "# IANA Language Subtag Registry File-Date: %s, raw Prefix fields\n", t.fileDate)
	for _, line := range g.HeaderLines() {
		b.WriteString(line + "\n")
	}
	for _, p := range t.rawPrefixes {
		fmt.Fprintf(&b, "%s %s\n", p.variant, p.prefix)
	}
	return b.Bytes()
}
