package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/langtag/v3/internal/cldr"
	"github.com/cplieger/langtag/v3/internal/gen/iana"
	"github.com/cplieger/langtag/v3/internal/gen/source"
)

// irregular17 and regular9 are RFC 5646 §2.1's two grandfathered lists.
var (
	irregular17 = []string{
		"en-GB-oed", "i-ami", "i-bnn", "i-default", "i-enochian", "i-hak", "i-klingon", "i-lux", "i-mingo",
		"i-navajo", "i-pwn", "i-tao", "i-tay", "i-tsu", "sgn-BE-FR", "sgn-BE-NL", "sgn-CH-DE",
	}
	regular9 = map[string]string{
		"art-lojban": "jbo", "cel-gaulish": "", "no-bok": "nb", "no-nyn": "nn", "zh-guoyu": "cmn",
		"zh-hakka": "hak", "zh-min": "", "zh-min-nan": "nan", "zh-xiang": "hsn",
	}
)

// registryFixture returns a small registry: two extlangs, the 26
// grandfathered tags, some variants and two sgn-XX records, plus extra.
func registryFixture(extra string) []byte {
	var b strings.Builder
	b.WriteString("File-Date: 2026-11-18\n%%\nType: language\nSubtag: hy\nDescription: Armenian\n%%\n")
	b.WriteString("Type: language\nSubtag: tl\nDescription: Tagalog\n%%\n")
	b.WriteString("Type: extlang\nSubtag: yue\nDescription: Yue Chinese\nPrefix: zh\n%%\n")
	b.WriteString("Type: extlang\nSubtag: ase\nDescription: American Sign\n  Language\nPrefix: sgn\n%%\n")
	for _, tag := range irregular17 {
		b.WriteString("Type: grandfathered\nTag: " + tag + "\nDescription: x\n%%\n")
	}
	for _, tag := range slices.Sorted(maps.Keys(regular9)) {
		b.WriteString("Type: grandfathered\nTag: " + tag + "\nDescription: x\n")
		if pv := regular9[tag]; pv != "" {
			b.WriteString("Preferred-Value: " + pv + "\n")
		}
		b.WriteString("%%\n")
	}
	b.WriteString("Type: variant\nSubtag: heploc\nPrefix: ja-Latn-hepburn\n%%\n")
	b.WriteString("Type: variant\nSubtag: blasl\nPrefix: ase\nPrefix: sgn-ase\n%%\n")
	b.WriteString("Type: variant\nSubtag: taglish\nPrefix: en\nPrefix: tl\nPrefix: fil\n%%\n")
	b.WriteString("Type: variant\nSubtag: hognorsk\nPrefix: nb\n%%\n")
	b.WriteString("Type: variant\nSubtag: fonipa\nDescription: IPA\n%%\n")
	b.WriteString("Type: variant\nSubtag: arevmda\nPrefix: hy\n%%\n")
	b.WriteString("Type: redundant\nTag: sgn-US\nPreferred-Value: ase\n%%\n")
	b.WriteString("Type: redundant\nTag: sgn-NO\nPreferred-Value: nsl\n%%\n")
	b.WriteString("Type: redundant\nTag: zh-Hant\n%%\n")
	b.WriteString(extra)
	return []byte(b.String())
}

// metaFixture is a supplementalMetadata.xml holding the rows each table
// selects or excludes.
var metaFixture = metaDoc(langAliasRows + "\n" + `<scriptAlias type="Qaai" replacement="Zinh" reason="deprecated"/>`)

// langAliasRows are the languageAlias rows every table that reads
// supplementalMetadata.xml needs.
const langAliasRows = `<languageAlias type="zho" replacement="zh" reason="overlong"/>
<languageAlias type="chi" replacement="zh" reason="bibliographic"/>
<languageAlias type="arb" replacement="ar" reason="macrolanguage"/>
<languageAlias type="cmn" replacement="zh" reason="macrolanguage"/>
<languageAlias type="fre" replacement="fr" reason="bibliographic"/>
<languageAlias type="tl" replacement="fil" reason="legacy"/>
<languageAlias type="bih" replacement="bho" reason="overlong"/>
<languageAlias type="nb" replacement="no" reason="macrolanguage"/>
<languageAlias type="cel_gaulish" replacement="xtg" reason="legacy"/>
<languageAlias type="zh_min" replacement="nan_x_zh_min" reason="legacy"/>
<languageAlias type="i_mingo" replacement="see_x_i_mingo" reason="legacy"/>
<languageAlias type="zh_guoyu" replacement="zh" reason="deprecated"/>
<languageAlias type="hy_arevmda" replacement="hyw" reason="deprecated"/>
<languageAlias type="und_aaland" replacement="und_AX" reason="deprecated"/>
<languageAlias type="und_arevmda" replacement="und" reason="deprecated"/>
<languageAlias type="und_hepburn_heploc" replacement="und_alalc97" reason="deprecated"/>`

// metaDoc wraps alias rows in supplementalMetadata.xml's envelope.
func metaDoc(rows string) string {
	return "<supplementalData><metadata><alias>\n" + rows + "\n</alias></metadata></supplementalData>"
}

func buildFixture(t *testing.T) *tables {
	t.Helper()
	got, err := build(registryFixture(""), []byte(metaFixture))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestParseRecords(t *testing.T) {
	t.Parallel()
	date, recs, err := iana.ParseRecords([]byte("File-Date: 2026-11-18\r\n%%\r\nType: extlang\r\nSubtag: ase\r\nDescription: American\r\n  Sign Language\r\n%%\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if date != "2026-11-18" || len(recs) != 1 || recs[0].One("Description") != "American Sign Language" {
		t.Errorf("parseRecords = %q, %v; want the date and one iana.Record with the continued description", date, recs)
	}
	for name, in := range map[string]string{
		"no file date":        "Type: language\n%%\n",
		"orphan continuation": "File-Date: 1\n%%\n  stray\n",
		"no field name":       "File-Date: 1\n%%\nstray\n",
	} {
		if _, _, err := iana.ParseRecords([]byte(in)); err == nil {
			t.Errorf("%s: parseRecords = nil, want an error", name)
		}
	}
}

func TestBuildTables(t *testing.T) {
	t.Parallel()
	got := buildFixture(t)
	if want := map[string]string{"yue": "zh", "ase": "sgn"}; !maps.Equal(got.extlang, want) {
		t.Errorf("extlang = %v, want %v", got.extlang, want)
	}
	// arb and cmn are macrolanguage rows; fre folds onto no extlang prefix.
	if want := map[string]string{"zho": "zh", "chi": "zh"}; !maps.Equal(got.spellings, want) {
		t.Errorf("spellings = %v, want %v", got.spellings, want)
	}
	if len(got.irregular) != 17 || !slices.Contains(got.irregular, "sgn-be-fr") || slices.Contains(got.irregular, "zh-min-nan") {
		t.Errorf("irregular = %v, want the 17 with sgn-be-fr and without zh-min-nan", got.irregular)
	}
	order := make([]string, len(got.regular))
	langs := map[string]string{}
	for i, r := range got.regular {
		order[i] = r.tag
		langs[r.tag] = r.language
	}
	if slices.Index(order, "zh-min-nan") > slices.Index(order, "zh-min") {
		t.Errorf("regular order = %v, want zh-min-nan before zh-min", order)
	}
	if langs["cel-gaulish"] != "xtg" || langs["zh-min"] != "nan" || langs["zh-guoyu"] != "cmn" {
		t.Errorf("regular languages = %v, want cel-gaulish xtg and zh-min nan from CLDR, zh-guoyu cmn from the registry", langs)
	}
	if want := []string{"gaulish", "guoyu", "hakka", "lojban", "xiang"}; !slices.Equal(got.tails, want) {
		t.Errorf("tails = %v, want %v", got.tails, want)
	}
	for v, want := range map[string][]string{
		"heploc":   {"ja-Latn-hepburn"},
		"blasl":    {"ase"},
		"taglish":  {"en", "fil"},
		"hognorsk": {"nb"},
		"fonipa":   nil,
	} {
		if ps := got.variants[v]; !slices.Equal(ps, want) {
			t.Errorf("variants[%s] = %v, want %v", v, ps, want)
		}
	}
	if want := map[string]string{"US": "ase", "NO": "nsl"}; !maps.Equal(got.sgn, want) {
		t.Errorf("sgn = %v, want %v", got.sgn, want)
	}
	// und_ rows, legacy rows and the grandfathered zh_guoyu are excluded.
	if want := map[string]string{"hy-arevmda": "hyw"}; !maps.Equal(got.aliases, want) {
		t.Errorf("aliases = %v, want %v", got.aliases, want)
	}
	if want := map[string]string{"aaland": "AX"}; !maps.Equal(got.regions, want) {
		t.Errorf("regions = %v, want %v", got.regions, want)
	}
	if want := map[string]string{"Qaai": "Zinh"}; !maps.Equal(got.scripts, want) {
		t.Errorf("scripts = %v, want %v", got.scripts, want)
	}
}

func TestBuildPreferredLanguages(t *testing.T) {
	t.Parallel()
	got, err := build(registryFixture("Type: language\nSubtag: iw\nDeprecated: 1989-01-01\nPreferred-Value: he\n%%\nType: language\nSubtag: bh\nDeprecated: 2026-06-14\nPreferred-Value: bih\n%%\n"), []byte(metaFixture))
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"iw": "he", "bh": "bih"}; !maps.Equal(got.preferred, want) {
		t.Errorf("preferred = %v, want %v", got.preferred, want)
	}
}

// TestBuildRefusesScriptAliases covers the script table's own rows, which
// TestBuildRefuses' registry cases cannot vary.
func TestBuildRefusesScriptAliases(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ rows, wantErr string }{
		"no scriptAlias":              {"", "no scriptAlias"},
		"replacement is not a script": {`<scriptAlias type="Qaai" replacement="Zinhh" reason="deprecated"/>`, "not a pair of script subtags"},
		"type is not title case":      {`<scriptAlias type="qaai" replacement="Zinh" reason="deprecated"/>`, "not a pair of script subtags"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := build(registryFixture(""), []byte(metaDoc(langAliasRows+"\n"+c.rows)))
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("build = %v, want an error containing %q", err, c.wantErr)
			}
		})
	}
}

func TestBuildRefuses(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		reg     []byte
		wantErr string
	}{
		"extlang with two prefixes":            {registryFixture("Type: extlang\nSubtag: cmn\nPrefix: zh\nPrefix: zho\n%%\n"), `"cmn" has 2 Prefix`},
		"extlang with no prefix":               {registryFixture("Type: extlang\nSubtag: cmn\n%%\n"), `"cmn" has 0 Prefix`},
		"no extlang":                           {[]byte("File-Date: 1\n%%\nType: language\nSubtag: en\n%%\n"), "no extlang"},
		"an 18th irregular":                    {registryFixture("Type: grandfathered\nTag: i-foo\n%%\n"), "18 irregular"},
		"repeated tag":                         {registryFixture("Type: grandfathered\nTag: I-AMI\n%%\n"), `"i-ami" repeats`},
		"tag over 11 bytes":                    {registryFixture("Type: grandfathered\nTag: i-abcdefghij\n%%\n"), "over 11 bytes"},
		"regular with no language":             {registryFixture("Type: grandfathered\nTag: zh-abcde\n%%\n"), `"zh-abcde" has no Preferred-Value`},
		"tail is a variant":                    {registryFixture("Type: variant\nSubtag: hakka\n%%\n"), `tail "hakka"`},
		"prefix language replaced":             {registryFixture("Type: language\nSubtag: iw\nPreferred-Value: he\n%%\nType: variant\nSubtag: abcde\nPrefix: iw\n%%\n"), `names "iw"`},
		"sgn value not a language":             {registryFixture("Type: redundant\nTag: sgn-ZA\nPreferred-Value: sfs-ZA\n%%\n"), `"sgn-ZA" prefers`},
		"chained preferred value":              {registryFixture("Type: language\nSubtag: iw\nPreferred-Value: he\n%%\nType: language\nSubtag: he\nDeprecated: 2020-01-01\n%%\n"), `"iw" prefers "he", which the registry deprecates too`},
		"preferred value x/text does not know": {registryFixture("Type: language\nSubtag: iw\nPreferred-Value: cls\n%%\n"), `"iw" prefers "cls", which x/text does not know`},
		"preferred value x/text respells":      {registryFixture("Type: language\nSubtag: iw\nPreferred-Value: eng\n%%\n"), `"iw" prefers "eng", which x/text spells "en"`},
		"prefix language x/text respells":      {registryFixture("Type: variant\nSubtag: abcde\nPrefix: bih\n%%\n"), `names "bih", which x/text spells "bh"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := build(c.reg, []byte(metaFixture))
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("build = %v, want an error containing %q", err, c.wantErr)
			}
		})
	}
}

func TestRenderHeader(t *testing.T) {
	t.Parallel()
	reg, meta := registryFixture(""), []byte(metaFixture)
	src, err := render(buildFixture(t), reg, meta, cldr.Pinned())
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"// Code generated by go -C internal/gen run ./registry; DO NOT EDIT.\n",
		"// IANA Language Subtag Registry File-Date: 2026-11-18\n",
		"// language-subtag-registry SHA-256: " + cldr.SHA256(reg) + "\n",
		"// CLDR tag: " + cldr.Release + "\n",
		"// supplementalMetadata.xml SHA-256: " + cldr.SHA256(meta) + "\n",
		"var extlangPrefix = map[string]string{\n",
		"\"blasl\":    {\"ase\"},\n",
		"\"fonipa\":   nil,\n",
	} {
		if !bytes.Contains(src, []byte(line)) {
			t.Errorf("render lacks %q", line)
		}
	}
}

// TestRunWritesBothFiles checks run writes the table and the raw prefix
// list from the bytes read.
func TestRunWritesBothFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "testdata"), 0o750); err != nil {
		t.Fatal(err)
	}
	read := func(_ context.Context, f cldr.File) ([]byte, error) {
		if f == cldr.Registry {
			return registryFixture(""), nil
		}
		return []byte(metaFixture), nil
	}
	if err := run(t.Context(), dir, read); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(prefixFile)))
	if err != nil {
		t.Fatal(err)
	}
	if want := "blasl sgn-ase\n"; !bytes.Contains(got, []byte(want)) {
		t.Errorf("variant-prefixes.txt = %s, want the unrewritten line %q", got, want)
	}
	for _, line := range []string{"# CLDR tag: " + cldr.Release, "# " + cldr.Registry.Base() + " SHA-256: " + cldr.Registry.SHA256()} {
		if !bytes.Contains(got, []byte(line+"\n")) {
			t.Errorf("variant-prefixes.txt = %s, want the header line %q cldr.Stale reads the pin off", got, line)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, tableFile)); err != nil {
		t.Error(err)
	}
}

// TestRawPrefixesMatchRegistry re-derives the checked-in raw prefix list
// from the pinned registry copy, independently of build: the File-Date
// header, then each Prefix field in order. A table and list written from
// different registries fail here or in TestOnePin.
func TestRawPrefixesMatchRegistry(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..")
	reg, err := source.Reader(root)(t.Context(), cldr.Registry)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	var variant string
	sc := bufio.NewScanner(bytes.NewReader(reg))
	isVariant := false
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "File-Date: ") && want == nil:
			want = append(want,
				"# IANA Language Subtag Registry File-Date: "+strings.TrimPrefix(line, "File-Date: ")+", raw Prefix fields",
				"# CLDR tag: "+cldr.Release,
				"# "+cldr.Registry.Base()+" SHA-256: "+cldr.Registry.SHA256(),
			)
		case line == "%%":
			isVariant, variant = false, ""
		case line == "Type: variant":
			isVariant = true
		case strings.HasPrefix(line, "Subtag: "):
			variant = strings.ToLower(strings.TrimPrefix(line, "Subtag: "))
		case isVariant && strings.HasPrefix(line, "Prefix: "):
			want = append(want, variant+" "+strings.ToLower(strings.TrimPrefix(line, "Prefix: ")))
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(prefixFile)))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if !slices.Equal(lines, want) {
		t.Errorf("%s holds %d lines, the pinned registry %d, or they differ: go -C internal/gen run ./registry", prefixFile, len(lines), len(want))
	}
}

// TestRunRefusesWrongDigest checks the generator, reading a registry copy
// whose bytes are not the pinned ones, fails and writes nothing.
func TestRunRefusesWrongDigest(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, d := range []string{"testdata", filepath.Dir(cldr.Registry.CopyPath())} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(d)), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(cldr.Registry.CopyPath())), registryFixture(""), 0o600); err != nil {
		t.Fatal(err)
	}
	err := run(t.Context(), dir, source.Reader(dir))
	if err == nil || !strings.Contains(err.Error(), "want the pinned "+cldr.Registry.SHA256()) {
		t.Errorf("run over a registry copy of another digest = %v, want the pin refusal", err)
	}
	if _, err := os.Stat(filepath.Join(dir, tableFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("run wrote %s though it refused (stat: %v)", tableFile, err)
	}
}

// newRow is a registry record entered on the day added.
func newRow(typ, subtag, added, fields string) string {
	return "Type: " + typ + "\nSubtag: " + subtag + "\nDescription: x\nAdded: " + added + "\n" + fields + "%%\n"
}

func TestNewLanguagesAndScripts(t *testing.T) {
	t.Parallel()
	extra := newRow("language", "ccp", "2023-10-15", "") + newRow("language", "hnm", "2023-10-16", "") + newRow("language", "cls", "2024-03-04", "") +
		newRow("language", "bih", "2026-06-14", "") + newRow("language", "bh", "2005-10-16", "Deprecated: 2026-06-14\nPreferred-Value: bih\n") +
		newRow("language", "abc", "2009-07-29", "Deprecated: 2026-06-14\nPreferred-Value: hnm\n") +
		newRow("script", "Zzyy", "2023-10-15", "") + newRow("script", "Tutg", "2025-01-02", "") + newRow("script", "Seal", "2023-10-16", "") +
		newRow("language", "tvg", "2024-03-04", "Deprecated: 2027-01-15\nPreferred-Value: hnm\n") + newRow("region", "QQ", "2025-01-02", "")
	meta := metaDoc(langAliasRows + `<languageAlias type="cls" replacement="sa" reason="macrolanguage"/><languageAlias type="tvg" replacement="hnm" reason="deprecated"/><scriptAlias type="Qaai" replacement="Zinh" reason="deprecated"/>`)
	got, err := build(registryFixture(extra), []byte(meta))
	if err != nil {
		t.Fatal(err)
	}
	// x/text reads bih as bh, so preferredLanguages alone names it.
	if want := []newLanguage{{"cls", "sa"}, {"hnm", "hnm"}, {"tvg", "tvg"}}; !slices.Equal(got.languages, want) {
		t.Errorf("languages = %v, want %v", got.languages, want)
	}
	if want := []string{"Seal", "Tutg"}; !slices.Equal(got.newScripts, want) {
		t.Errorf("newScripts = %v, want %v", got.newScripts, want)
	}
	if got.preferred["abc"] != "hnm" || got.preferred["tvg"] != "hnm" || got.preferred["bh"] != "bih" {
		t.Errorf("preferred = %v, want abc and tvg to hnm, a new language, and bh to bih", got.preferred)
	}
	src, err := render(got, nil, nil, cldr.Pinned())
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []string{"\t\"cls\": {own: \"cls\", macro: \"sa\"},\n", "\t\"seal\": \"Seal\",\n"} {
		if !strings.Contains(string(src), row) {
			t.Errorf("the table lacks the row %q", row)
		}
	}
}

// TestNewLanguageWithAnotherAliasIsRefused: CLDR would give the language another
// name, which newLanguages has no column for.
func TestNewLanguageWithAnotherAliasIsRefused(t *testing.T) {
	t.Parallel()
	for name, alias := range map[string]string{
		"another reason":   `<languageAlias type="hnm" replacement="nan" reason="deprecated"/>`,
		"more than a name": `<languageAlias type="hnm" replacement="zh_Hans" reason="macrolanguage"/>`,
	} {
		_, err := build(registryFixture(newRow("language", "hnm", "2024-03-04", "")), []byte(metaDoc(langAliasRows+alias+`<scriptAlias type="Qaai" replacement="Zinh" reason="deprecated"/>`)))
		if err == nil || !strings.Contains(err.Error(), `new language "hnm"`) {
			t.Errorf("%s: build = %v, want a refusal naming hnm", name, err)
		}
	}
}
