package langtag

import (
	"bufio"
	"cmp"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/langtag/v3/internal/cldr"
	"golang.org/x/text/language"
)

// grammarRows are the pre-tokenizer's classes, each with inputs and the
// canonical form RFC 5646 §2.1, RFC 6067, RFC 6497, the IANA registry or
// CLDR gives it; "" means refused.
var grammarRows = map[string]map[string]string{
	"separator":                           {"de_DE": "de-DE", "de-DE_1996": "de-DE", "zh_Hant_TW": "zh-Hant-TW", "i_klingon": "tlh"},
	"empty subtag":                        {"-en": "", "en-": "", "en__US": "", "en-_US": ""},
	"subtag over eight characters":        {"de-CH-newvariant": "", strings.Repeat("a", 64): ""},
	"primary of two or three letters":     {"en": "en", "ger": "de", "sgn": "sgn"},
	"primary of four or more letters":     {"abcd": "", "root": "", "abcde": ""},
	"primary with a digit or a singleton": {"123": "", "e1": "", "a-foo": "", "i-foo": ""},
	"private use alone":                   {"x-private": "", "x": "", "x-": ""},
	"extlang after its prefix": {
		"zh-yue": "yue", "ar-arz": "arz", "sgn-ase": "ase", "kok-gom": "gom", "ZH-YUE": "yue", "zh_yue": "yue",
	},
	"extlang after an ISO 639-2 spelling of its prefix": {
		"zho-yue": "yue", "chi-yue": "yue", "chi-yue-TW": "yue-TW", "zho-yue-Hant-TW": "yue-Hant-TW",
		"ara-arz": "arz", "msa-zsm": "zsm", "may-zsm": "zsm", "swa-swc": "swc", "lav-ltg": "ltg",
		"uzb-uzs": "uzs", "zho-cmn-Hans": "cmn-Hans", "chi-cmn-US": "cmn-US",
	},
	"three letters after a primary that is not their prefix": {
		"en-USA": "", "pt-BRA": "", "fr-FRA": "", "de-DEU": "", "en-yue": "", "en-fra": "",
		"en-und": "", "en-Lat": "", "gom-knn": "", "arb-arz": "",
	},
	"second extlang": {"zh-yue-yue": ""},
	"script":         {"zh-Hant": "zh-Hant", "en-Qaaa": "en-Qaaa", "en-Qaai": "en-Zinh"},
	// x/text's compact core packs a script id into eight bits
	// (GetCompactCore), so its own Parse answers "en" for emi-Zmth, "st" for
	// aa-Zmth-saaho and "sw-AX" for sv-Zmth-aaland. The write is an |=, so an
	// id above 255 also keeps the language when the language id is odd and
	// only loses the script: pa is 925 and ozm is 924, so x/text answers
	// "pa-Arab" for both pa-Zzzz and ozm-Zzzz. ISO 15924 registers Zmth and
	// Zzzz, the registry gives taglish the prefixes en, tl and fil, and CLDR
	// replaces aa-saaho by ssy, hy-arevmda by hyw and aaland by the region AX.
	"script above the dependency's eight-bit field": {
		"emi-Zmth-taglish": "", "aa-Zmth-saaho": "ssy-Zmth", "sv-Zmth-aaland": "sv-Zmth-AX",
		"hy-Zmth-arevmda": "hyw-Zmth", "emi-Zmth": "emi-Zmth", "sv-Zmth-AX": "sv-Zmth-AX",
		"zh-cmn-Zmth-TW": "cmn-Zmth-TW", "sgn-Zmth-US": "ase-Zmth",
		"ozm-Zzzz": "ozm-Zzzz", "pa-Zzzz": "pa-Zzzz", "pan-Zzzz": "pa-Zzzz",
		"ozm-Zzzz-US": "ozm-Zzzz-US",
	},
	"region":                       {"pt-BR": "pt-BR", "es-419": "es-419", "en-999": "en-ZZ", "en-UK": "en-GB"},
	"three letters after a script": {"en-Latn-USA": ""},
	"registered variant after its prefix": {
		"de-CH-1996": "de-CH", "ca-valencia": "ca", "sl-rozaj-biske": "sl", "sl-IT-rozaj-biske": "sl-IT",
		"ja-Latn-JP-hepburn-heploc": "ja-Latn-JP", "ger-1996": "de", "pt-076-abl1943": "pt-BR", "sh-ekavsk": "sr-Latn",
	},
	"registered variant after its prefix in extlang form": {
		"zh-cmn-Latn-pinyin": "cmn-Latn", "zh-cmn-Latn-wadegile": "cmn-Latn", "zh-cmn-Latn-tongyong": "cmn-Latn",
		"zho-cmn-Latn-pinyin": "cmn-Latn", "cmn-Latn-pinyin": "cmn-Latn", "zh-yue-Latn-pinyin": "yue-Latn",
		"yue-Latn-pinyin": "yue-Latn", "lv-ltg-vecdruka": "ltg", "ltg-vecdruka": "ltg",
		"uz-uzn-baku1926": "uzn", "uzn-baku1926": "uzn", "bo-Latn-pinyin": "bo-Latn",
	},
	"registered variant x/text does not know": {
		"sgn-ase-blasl": "ase", "ase-blasl": "ase", "nan-Latn-pehoeji": "nan-Latn", "zh-min-nan-Latn-pehoeji": "nan-Latn",
		"uz-uzn-Latn-1995": "uzn-Latn", "uz-Latn-1995": "uz-Latn", "tl-taglish": "fil", "fil-taglish": "fil", "en-taglish": "en",
	},
	"registered variant without its prefix": {
		"en-heploc": "", "fr-1996": "", "es-valencia": "", "grc-polyton": "", "zh-pinyin": "", "ja-hepburn": "",
		"sl-1994": "", "pt-PT-abl1943": "", "sl-biske-rozaj": "", "zh-cmn-pinyin": "", "zh-yue-pinyin": "",
		"cmn-pinyin": "", "nan-pehoeji": "", "hyw-arevmda": "", "en-fonipa-1996": "", "sl-fonipa-biske": "",
	},
	"registered variant with no prefix": {"en-fonipa": "en", "de-1996-fonipa": "de", "de-fonipa-1996": "de"},
	"variant repeated":                  {"de-1996-1996": ""},
	"unregistered variant": {
		"de-CH-abcde": "de-CH", "en-12345": "en", "en-1abc": "en", "en-1234": "en", "el-polytoni": "el", "en-US-POSIX": "en-US",
	},
	"regular tag's final subtag as a variant": {
		"zh-min-nan-xiang": "", "zh-min-nan-hakka": "", "zh-TW-hakka": "", "zh-Hant-guoyu": "", "en-lojban": "",
	},
	"variant with a CLDR language alias": {
		"hy-arevmda": "hyw", "arm-arevmda": "hyw", "hye-arevmda": "hyw", "hy-AM-arevmda": "hyw-AM",
		"aa-saaho": "ssy", "aar-saaho": "ssy", "no-bokmal": "nb", "nor-bokmal": "nb", "no-nynorsk": "nn", "nor-nynorsk": "nn",
	},
	"variant with a CLDR region alias": {
		"sv-aaland": "sv-AX", "en-aaland": "en-AX", "sv-FI-aaland": "sv-FI",
		"mo-aaland": "ro-AX", "mo-Latn-aaland": "ro-Latn-AX", "mo-MD-aaland": "ro-MD", "mo": "ro",
	},
	// x/text refuses the first: its variant loop stops at the first variant
	// out of its index order past the eighth. RFC 5646 caps neither count
	// nor order, so both parse.
	"nine registered variants": {
		"en-basiceng-boont-cornu-emodeng-oxendict-scotland-scouse-fonipa-alalc97": "en",
		"en-basiceng-boont-cornu-emodeng-oxendict-scotland-scouse-alalc97-fonipa": "en",
	},
	"forty-two unregistered variants":             {"en" + fiveDigitVariants(42): "en"},
	"fifty unregistered variants":                 {"en" + fourDigitVariants(50): "en"},
	"four characters, neither script nor variant": {"en-a1b2": "", "en-US-Latn": ""},
	"extension": {
		"en-u-ca-gregory": "en", "de-DE-u-co-phonebk": "de-DE", "en-u-abc": "en", "en-u-c1-abc": "en",
		"de-t-en": "de", "ja-t-it": "ja", "en-t-en-US": "en", "en-t-h0-hybrid": "en", "en-i-foo": "en", "en-0-abc": "en", "en-a-bc": "en",
	},
	"-t- extension x/text refuses": {
		"en-t-ja-m0-ungegn": "en", "und-Cyrl-t-und-latn-m0-ungegn-2007": "", "en-t-en-h0-hybrid-m0-ungegn": "en", "en-t-zz": "en",
	},
	"-t- extension malformed": {
		"en-t": "", "en-t-ja-m0": "", "en-t-ja-m0-ungegn-m0-abc": "", "ja-t-i-ami": "", "en-t-abcde": "",
		"en-t-h0": "", "en-t-h0-hybrid-h0-hybrid": "", "en-t-00-abc": "",
	},
	"-t- source not canonical": {
		"en-t-zh-hakka": "", "en-t-en-USA-m0-ungegn": "", "en-t-zh-cmn": "", "en-t-hak": "en", "en-t-cmn-m0-ungegn": "en",
		"en-t-en-GB-oed": "", "en-t-sgn-BE-FR": "", "en-t-en-GB-oed-m0-ungegn": "", "en-t-no-bok": "",
		// The source's subtags are checked for shape, not for a registry
		// replacement, so a deprecated spelling stays (iw, which alone is he).
		"en-t-iw-m0-ungegn": "en",
	},
	"-t- source variant repeated": {"en-t-de-abcde-ABCDE": "", "en-t-de-1996-1996": "", "de-1996-t-de-1996": "de"},
	"-t- m0 date": {
		"en-t-ja-m0-2007": "", "en-t-ja-m0-ungegn-123": "", "en-t-ja-m0-ungegn-2007-extra": "",
		"en-t-ja-m0-ungegn-2007": "en", "en-t-ja-m0-ungegn-2007-x-foo": "en", "en-t-ja-m0-ungegn-200712": "en",
		"en-t-ja-m0-ungegn-200713": "", "en-t-ja-m0-ungegn-20080229": "en", "en-t-ja-m0-ungegn-20070229": "",
		"en-t-ja-m0-ungegn-2007-h0-hybrid": "en", "en-t-ja-m0-abc-1234567": "",
		"en-t-m0-2007": "", "en-t-m0-2007-ungegn": "", "en-t-m0-ungegn-123": "", "en-t-m0-ungegn-2007-extra": "",
		"en-t-m0-ungegn-20070230": "", "en-t-m0-ungegn-2007": "en", "en-t-m0-ungegn-20080229": "en",
		"en-t-m0-ungegn-200701": "en", "en-t-m0-ungegn-20070101": "en", "en-t-es-419-m0-ungegn": "en",
	},
	"-u- key with no type": {"en-u-ca": "", "en-u-12": "", "en-u-abc-ca": "", "en-u-ca-gregory-nu": ""},
	"-u- key repeated": {
		"en-u-ca-gregory-ca-buddhist": "", "en-u-CA-gregory-ca-buddhist": "", "en-u-ca-gregory-ca-gregory": "",
	},
	"singleton repeated": {
		"en-u-ca-gregory-u-nu-latn": "", "en-u-nu-latn-U-ca-gregory": "", "en-a-bbb-a-ccc": "", "en-0-abc-0-def": "",
		"en-a-bbb-b-ccc-a-ddd": "", "en-1-abc-1-def": "",
	},
	"singleton repeated inside private use": {"en-a-bbb-x-a-ccc": "en"},
	"extension with no subtag":              {"en-US-u": "", "en-US-u-": "", "en-US-t": "", "en-u-c": "", "tlh-a-b-foo": ""},
	"private use after a langtag":           {"en-US-x-twain": "en-US", "en-x-i-default": "en", "en-x-abcdefgh": "en"},
	"private use malformed":                 {"en-x": "", "en-x-": "", "en-x-abcdefghi": ""},
	"irregular tag": {
		"i-klingon": "tlh", "I_KLINGON": "tlh", "sgn-BE-FR": "sfb", "en-GB-oed": "en-GB", "i-mingo": "see", "i-enochian": "",
	},
	"i-default":                       {"i-default": "", "I_DEFAULT": ""},
	"irregular tag with more subtags": {"i-klingon-US": "", "i-ami-x-foo": "", "en-GB-oed-x-foo": "", "sgn-BE-FR-x-foo": ""},
	"regular tag whole": {
		"art-lojban": "jbo", "cel-gaulish": "xtg", "no-bok": "nb", "no-nyn": "nn", "zh-guoyu": "cmn",
		"zh-hakka": "hak", "zh-min": "nan", "zh-min-nan": "nan", "zh-xiang": "hsn",
	},
	"zh-min-nan decorated": {
		"zh-min-nan-TW": "nan-TW", "zh-min-nan-Hant-TW": "nan-Hant-TW", "zh-min-nan-x-foo": "nan", "zh-min-nan-u-ca-gregory": "nan",
	},
	"zh-min, no-bok, no-nyn decorated": {
		"zh-min-TW": "", "zh-min-Hant": "", "zh-min-Hant-TW": "", "zh-min-x-foo": "", "zh-min-u-ca-gregory": "",
		"no-bok-NO": "", "no-bok-Latn": "", "no-bok-x-foo": "", "no-bok-u-ca-gregory": "", "no-nyn-NO": "", "no-nyn-x-foo": "",
	},
	"regular tag before three letters": {
		"zh-min-yue": "", "zh-min-nan-yue": "", "no-bok-nyn": "", "no-nyn-bok": "", "zh-guoyu-yue": "",
		"zh-hakka-yue": "", "art-lojban-jbo": "",
	},
	"variant-tailed regular tag before a script or region": {
		"zh-hakka-TW": "", "zh-guoyu-TW": "", "zh-hakka-Hant-TW": "", "zh-guoyu-Hant": "", "zh-xiang-CN": "",
		"art-lojban-US": "", "cel-gaulish-FR": "",
	},
	"variant-tailed regular tag before variants or extensions": {
		"art-lojban-x-foo": "jbo", "art-lojban-u-ca-gregory": "jbo", "art-lojban-fonipa": "jbo", "cel-gaulish-x-foo": "xtg",
		"zh-hakka-x-foo": "hak", "zh-guoyu-u-ca-gregory": "cmn", "zh-xiang-x-foo": "hsn",
	},
	"registered variant after a regular tag, prefix not met": {"zh-guoyu-pinyin": ""},
	"redundant tag": {
		"zh-cmn-Hans": "cmn-Hans", "zh-cmn-Hans-x-foo": "cmn-Hans", "zh-Hant-TW-x-foo": "zh-Hant-TW",
		"az-Arab-x-foo": "az-Arab", "de-CH-1996-x-foo": "de-CH",
	},
	"sgn with a sign-language region": {
		"sgn-US": "ase", "SGN-840": "ase", "sgn-US-x-foo": "ase", "sgn-UK": "bfi", "sgn-826": "bfi",
		"sgn-DD": "gsg", "sgn-276": "gsg", "sgn-FX": "fsl", "sgn-Latn-US": "ase-Latn", "sgn-IT": "ise",
		"sgn-US-blasl": "ase", "sgn-GB-blasl": "",
	},
	"sgn with another region":             {"sgn": "sgn", "sgn-AU": "sgn-AU", "sgn-BE": "sgn-BE"},
	"variant with a region in its prefix": {"en-CA-newfound": "en-CA", "en-US-newfound": "", "en-newfound": ""},
	"non-ASCII byte":                      {"\u00a0en": "", "\u0130d": "", "i-ami\x00": "", "i-am\u0169": ""},
}

func TestParseGrammar(t *testing.T) {
	t.Parallel()
	for name, inputs := range grammarRows {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for raw, want := range inputs {
				checkParse(t, raw, want)
			}
		})
	}
}

// checkParse fails t unless Parse(raw) gives want, "" meaning refused.
func checkParse(t *testing.T, raw, want string) {
	t.Helper()
	got, ok := Parse(raw)
	switch {
	case want == "" && ok:
		t.Errorf("Parse(%q) = %q, want refused", raw, got)
	case want == "" && got != (Tag{}):
		t.Errorf("Parse(%q) refused with %#v, want the zero Tag", raw, got)
	case want != "" && (!ok || got.String() != want):
		t.Errorf("Parse(%q) = (%q, %v), want %q", raw, got, ok, want)
	}
}

// TestPretokenizeCoreFitsItsBound pins the bound maxInputBytes' comment and
// [Parsing language tags] state, that x/text sees at most an 11-byte core.
// The longest core the grammar builds is lang-extlang-Region (3+1+3+1+3), and
// an irregular grandfathered tag passes whole, i-enochian being the longest.
//
// [Parsing language tags]: https://github.com/cplieger/langtag/blob/main/docs/parsing.md
func TestPretokenizeCoreFitsItsBound(t *testing.T) {
	t.Parallel()
	const bound = 11
	inputs := []string{"sgn-iks-999", "i-enochian", "zh-min-nan-Hant-999"}
	for _, row := range grammarRows {
		for raw := range row {
			inputs = append(inputs, raw)
		}
	}
	longest := ""
	for _, raw := range inputs {
		s, lo := trimASCIISpace(raw)
		if s == "" {
			continue
		}
		var g tagScan
		k, _ := pretokenize(&g, raw, lo, lo+len(s))
		if len(k.core) > len(longest) {
			longest = k.core
		}
		if len(k.core) > bound {
			t.Errorf("pretokenize(%q) core = %q, %d bytes, over the %d-byte bound", raw, k.core, len(k.core), bound)
		}
	}
	if len(longest) != bound {
		t.Errorf("longest core over these inputs = %q, %d bytes, want %d: the bound is stated, so a shorter longest core means the statement is wrong", longest, len(longest), bound)
	}
}

// fiveDigitVariants is "-00000-00001..." with n variants.
func fiveDigitVariants(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "-%05d", i)
	}
	return b.String()
}

// fourDigitVariants is "-0000-0001..." with n variants: 50 of them fit
// under the cap after "en", the most variants an input can carry.
func fourDigitVariants(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "-%04d", i)
	}
	return b.String()
}

// TestParseKeepsStatedScript holds the rule a stated script obeys for every
// script x/text knows: it changes neither the language nor the region, CLDR's
// script alias aside, and the canonical form re-parses unchanged. x/text's
// own Parse breaks the rule for a script id above 255, the field
// GetCompactCore packs one into (xtext/internal/language/compact.go): it
// answers "en" for emi-Zmth and "sw" for sv-Zmth.
func TestParseKeepsStatedScript(t *testing.T) {
	t.Parallel()
	scripts := xtextScripts()
	if len(scripts) < 200 {
		t.Fatalf("read %d script subtags from x/text, want its whole table", len(scripts))
	}
	for _, s := range scripts {
		want := s
		if alias, found := scriptAliases[s]; found {
			want = alias
		}
		for _, c := range []struct{ raw, lang, region string }{
			{"ssy-" + s, "ssy", ""},
			{"ssy-" + s + "-ER", "ssy", "ER"},
			{"emi-" + s + "-US", "emi", "US"},
		} {
			got, ok := Parse(c.raw)
			if !ok {
				t.Errorf("Parse(%q) = refused, want a tag", c.raw)
				continue
			}
			if got.Language() != c.lang || got.StatedScript() != want || got.Region() != c.region {
				t.Errorf("Parse(%q) = (language %s, script %s, region %s), want (%s, %s, %s)",
					c.raw, got.Language(), got.StatedScript(), got.Region(), c.lang, want, c.region)
			}
			if again, ok := Parse(got.String()); !ok || again != got {
				t.Errorf("Parse(%q) = (%q, %v), want the fixed point %q", got.String(), again, ok, got.String())
			}
		}
	}
}

// TestParseReadsEveryRegistrySubtag reads each language, script and region of the
// pinned registry and reads the answer back as the same tag. Refused are the
// languages that name none and the private-use ranges.
func TestParseReadsEveryRegistrySubtag(t *testing.T) {
	t.Parallel()
	preferred := registryPreferred(t)
	respelled := map[string]string{"tl": "fil", "sh": "sr", "Qaai": "Zinh"} // CLDR's aliases
	read := map[string]int{}
	for _, rec := range registryRecords(t) {
		sub, typ := rec["Subtag"], rec["Type"]
		raw := map[string]string{"language": sub, "script": "en-" + sub, "region": "en-" + sub}[typ]
		if raw == "" || strings.Contains(sub, "..") {
			continue
		}
		got, ok := Parse(raw)
		if slices.Contains([]string{"mis", "mul", "und", "zxx"}, sub) {
			if ok {
				t.Errorf("Parse(%q) = %q, want it refused: it names no language", raw, got)
			}
			continue
		}
		if again, parsed := Parse(got.String()); !ok || !parsed || again != got {
			t.Errorf("Parse(%q) = (%q, %v), and read back (%q, %v)", raw, got, ok, again, parsed)
			continue
		}
		want := cmp.Or(preferred[sub], respelled[sub], sub)
		answer := map[string]string{"language": got.LanguageSubtag(), "script": got.StatedScript(), "region": got.Region()}[typ]
		if answer != want && (typ != "region" || rec["Preferred-Value"] != answer) {
			t.Errorf("Parse(%q) answers the %s %q, want %q", raw, typ, answer, want)
		}
		read[typ]++
	}
	if read["language"] < 8200 || read["script"] < 200 || read["region"] < 300 {
		t.Errorf("read %v, want the whole registry", read)
	}
}

// TestParseReadsTheNewLanguages holds the languages x/text v0.45.0 does not know to
// the registry and CLDR 49, each on its own and after its extlang Prefix. CLDR folds
// Classical Sanskrit alone, so another later fold shows here.
func TestParseReadsTheNewLanguages(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ sub, prefix, macro, script string }{
		{"cls", "", "sa", "Deva"},
		{"dyl", "sgn", "", ""},
		{"hnm", "zh", "", "Hans"},
		{"isv", "", "", "Latn"},
		{"lfb", "", "", "Latn"},
		{"luh", "zh", "", "Hans"},
		{"oak", "", "", "Beng"},
		{"olb", "", "", "Latn"},
		{"osd", "", "", "Cyrl"},
		{"rrm", "", "", "Latn"},
		{"scz", "", "", ""},
		{"sjc", "zh", "", "Hans"},
		{"tvg", "", "", ""},
		{"vsn", "", "", ""},
		{"ynb", "", "", "Latn"},
		{"zhk", "sgn", "", ""},
	} {
		inputs := []string{c.sub, strings.ToUpper(c.sub)}
		if c.prefix != "" {
			inputs = append(inputs, c.prefix+"-"+c.sub)
		}
		for _, raw := range inputs {
			got, ok := Parse(raw)
			macro, script := cmp.Or(c.macro, c.sub), cmp.Or(c.script, unknownScript)
			if !ok || got.String() != c.sub || got.Language() != macro || got.Script() != script || got.ISO3() != c.sub || got.ISO1() != "" {
				t.Errorf("Parse(%q) = %q (%v), language %q, script %q, codes %q and %q; want %q, %q, %q, %q and none",
					raw, got, ok, got.Language(), got.Script(), got.ISO3(), got.ISO1(), c.sub, macro, script, c.sub)
			}
		}
	}
	for raw, want := range map[string]string{
		"hnm-Hans-CN": "hnm-Hans-CN", "ZH_HNM_hans_cn": "hnm-Hans-CN", "isv-Cyrl": "isv-Cyrl", "oak-BD": "oak-BD",
		"hnm-Latn-pinyin": "hnm-Latn", "hnm-CN-u-ca-chinese-x-a": "hnm-CN", "en-seal": "en-Seal", "och-Seal-CN": "och-Seal-CN",
		"en-hnm": "", "zh-dyl": "", "hnm-000": "", "hnm-QQQ": "", "hnm-Abcd": "", "hnm-pinyin": "", "hnm-yue": "",
	} {
		checkParse(t, raw, want)
	}
}

// TestNewLanguagesHoldNoRegionRows: the script table's report
// (internal/multiscript) reads x/text's languages alone, so a new one whose script
// varies by region would be missing from it.
func TestNewLanguagesHoldNoRegionRows(t *testing.T) {
	t.Parallel()
	for sub, n := range newLanguages {
		if hasRegionRows(n.own) || hasRegionRows(n.macro) || sub != n.own {
			t.Errorf("newLanguages[%q] = %+v, want its own subtag and no region row", sub, n)
		}
	}
}

// TestEveryLikelyScriptIsRead: Tag.WithResolvedScript writes a script of the table
// out, so Parse must read each. CLDR can name one IANA has not registered yet.
func TestEveryLikelyScriptIsRead(t *testing.T) {
	t.Parallel()
	check := func(key, script string) {
		if got, r := canonScript(script); !r.ok() || got != script {
			t.Errorf("the table gives %s the script %q, which Parse reads as %q (%v)", key, script, got, r.ok())
		}
	}
	for _, r := range languageScripts {
		check(r.language, r.script)
	}
	for _, r := range regionScripts {
		check(r.language+"-"+r.region, r.script)
	}
}

func TestUnknownRegionOfANewLanguageIsNamed(t *testing.T) {
	t.Parallel()
	want := `langtag: MustParse("zh-hnm-AB"): core "hnm-AB": x/text: language: subtag "AB" is well-formed but unknown`
	if got := mustParsePanic("zh-hnm-AB"); got != want {
		t.Errorf("MustParse(\"zh-hnm-AB\") panicked with\n%q, want\n%q", got, want)
	}
}

func TestUnknownScriptIsNamed(t *testing.T) {
	t.Parallel()
	want := `langtag: MustParse("en-Abcd"): script "Abcd": x/text: language: subtag "Abcd" is well-formed but unknown`
	if got := mustParsePanic("en-Abcd"); got != want {
		t.Errorf("MustParse(\"en-Abcd\") panicked with\n%q, want\n%q", got, want)
	}
}

// registryScripts are the script subtags the pinned IANA registry lists,
// its Qaaa..Qabx range expanded. It reads the generators' pinned copy, the
// bytes registrytable.go was generated from, so the two pinned sets this
// rule crosses are the registry's and x/text's.
func registryScripts(t *testing.T) []string {
	t.Helper()
	f, err := os.Open(cldr.Registry.CopyPath())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 64<<10)
	isScriptRecord := false
	for sc.Scan() {
		line := sc.Text()
		if line == "%%" {
			isScriptRecord = false
			continue
		}
		field, value, found := strings.Cut(line, ": ")
		if !found {
			continue
		}
		switch {
		case field == "Type":
			isScriptRecord = value == "script"
		case !isScriptRecord:
		case field == "Subtag" && !strings.Contains(value, ".."):
			out = append(out, value)
		case field == "Subtag":
			out = append(out, expandRange(t, value)...)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(out) < 200 {
		t.Fatalf("read %d script subtags from %s, want its whole set", len(out), cldr.Registry.CopyPath())
	}
	return out
}

// expandRange returns every subtag in a registry range record's Subtag,
// "Qaaa..Qabx", which the registry writes for the private-use blocks: the
// two subtags share a two-letter stem and the range runs over the last two
// letters, so Qaaa..Qabx is Qaaa to Qaaz then Qaba to Qabx.
func expandRange(t *testing.T, value string) []string {
	t.Helper()
	first, last, _ := strings.Cut(value, "..")
	if len(first) != 4 || len(last) != 4 || first[:2] != last[:2] || first > last {
		t.Fatalf("script range %q: want two 4-letter subtags over one two-letter stem", value)
	}
	var out []string
	for c := first[2]; c <= last[2]; c++ {
		lo, hi := byte('a'), byte('z')
		if c == first[2] {
			lo = first[3]
		}
		if c == last[2] {
			hi = last[3]
		}
		for d := lo; d <= hi; d++ {
			out = append(out, first[:2]+string(c)+string(d))
		}
	}
	return out
}

// xtextScripts are every 4ALPHA subtag x/text accepts as a script.
func xtextScripts() []string {
	var out []string
	for a := 'A'; a <= 'Z'; a++ {
		for b := 'a'; b <= 'z'; b++ {
			for c := 'a'; c <= 'z'; c++ {
				for d := 'a'; d <= 'z'; d++ {
					if s := string([]rune{a, b, c, d}); isKnownScript(s) {
						out = append(out, s)
					}
				}
			}
		}
	}
	return out
}

func isKnownScript(s string) bool {
	_, err := language.ParseScript(s)
	return err == nil
}

// TestParseRefusesMalformed lists inputs RFC 5646 §2.2, RFC 6067 or RFC 6497
// make malformed, and registered variants after none of their registry
// Prefixes, which langtag refuses as policy where RFC 5646 §2.2.5 only
// recommends the Prefix; TestParseKeepsPrefixedVariants is its accepted side.
func TestParseRefusesMalformed(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		"en-u-ca", "en-u-12", "en-u-ca-gregory-nu",
		"en-u-ca-gregory-ca-buddhist", "en-u-ca-gregory-ca-gregory",
		"en-u-ca-gregory-u-nu-latn", "en-a-bbb-a-ccc",
		"de-1996-1996",
		"en-heploc", "fr-1996", "zh-pinyin", "sl-biske-rozaj", "hyw-arevmda",
		"zh-min-nan-xiang", "zh-min-nan-hakka", "zh-TW-hakka",
		"en-x-abcdefghi",
		"en-t-ja-m0", "en-t-ja-m0-ungegn-m0-abc", "ja-t-i-ami",
		"zh-min-yue", "no-bok-nyn",
		"zh-hakka-TW", "zh-guoyu-Hant", "art-lojban-US", "cel-gaulish-FR",
		"zh-min-TW", "no-bok-NO", "no-nyn-x-foo",
		"zh-cmn-pinyin", "cmn-pinyin",
	} {
		checkParse(t, raw, "")
	}
}

func TestParseKeepsPrefixedVariants(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		"zh-cmn-Latn-pinyin": "cmn-Latn", "zh-cmn-Latn-wadegile": "cmn-Latn", "cmn-Latn-pinyin": "cmn-Latn",
		"zh-yue-Latn-pinyin": "yue-Latn", "bo-Latn-pinyin": "bo-Latn", "lv-ltg-vecdruka": "ltg",
		"uz-uzn-Latn-1995": "uzn-Latn", "tl-taglish": "fil", "ger-1996": "de", "pt-076-abl1943": "pt-BR",
		"sl-IT-rozaj-biske": "sl-IT",
	} {
		checkParse(t, raw, want)
	}
}

// TestMustParseNamesTheRefusal pins that MustParse's panic names the input,
// the subtag or byte it refused and why.
func TestMustParseNamesTheRefusal(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		strings.Repeat(" ", 300):      "langtag: MustParse: input of 300 bytes is over the 255-byte cap",
		" \t":                         `langtag: MustParse(" \t"): empty after trimming ASCII whitespace`,
		"en\u00a0":                    `langtag: MustParse("en\u00a0"): byte 0xc2 at offset 2 is not an ASCII letter, digit, '-' or '_'`,
		"en--US":                      `langtag: MustParse("en--US"): empty subtag at offset 3`,
		"de-CH-newvariant":            `langtag: MustParse("de-CH-newvariant"): subtag "newvariant" at offset 6 is longer than 8 characters`,
		"  en-USA":                    `langtag: MustParse("  en-USA"): subtag "USA" at offset 5 is not an extlang registered for "en", a script or a region`,
		"en-a1b2":                     `langtag: MustParse("en-a1b2"): subtag "a1b2" at offset 3 does not fit its position`,
		"de-1996-1996":                `langtag: MustParse("de-1996-1996"): variant "1996" at offset 8 repeats`,
		"en-u-ca-gregory-u-nu-latn":   `langtag: MustParse("en-u-ca-gregory-u-nu-latn"): singleton "u" at offset 16 repeats`,
		"zh-TW-hakka":                 `langtag: MustParse("zh-TW-hakka"): subtag "hakka" at offset 6 ends the grandfathered tag "zh-hakka" and is not a variant`,
		"en-heploc":                   `langtag: MustParse("en-heploc"): variant "heploc" at offset 3 needs the prefix "ja-Latn-hepburn"`,
		"en-u-ca":                     `langtag: MustParse("en-u-ca"): -u- key "ca" at offset 5 has no type`,
		"en-u-ca-gregory-ca-buddhist": `langtag: MustParse("en-u-ca-gregory-ca-buddhist"): -u- key "ca" at offset 16 repeats`,
		"en-t-ja-m0":                  `langtag: MustParse("en-t-ja-m0"): -t- field "m0" at offset 8 has no subtags`,
		"en-t-ja-m0-ungegn-m0-abc":    `langtag: MustParse("en-t-ja-m0-ungegn-m0-abc"): -t- field "m0" at offset 18 repeats`,
		"en-t-ja-m0-2007":             `langtag: MustParse("en-t-ja-m0-2007"): -t- m0 subtag "2007" at offset 11 is not a date YYYY, YYYYMM or YYYYMMDD ending the field after a mechanism`,
		"en-US-u":                     `langtag: MustParse("en-US-u"): extension "u" at offset 6 has no subtags`,
		"en-a-b":                      `langtag: MustParse("en-a-b"): extension "a" at offset 3 has no subtags`,
		"en-t-0a":                     `langtag: MustParse("en-t-0a"): subtag "0a" at offset 5 does not fit its position`,
		"a-b":                         `langtag: MustParse("a-b"): subtag "a" at offset 0 does not fit its position`,
		"en-x":                        `langtag: MustParse("en-x"): private use "x" at offset 3 has no subtags`,
		"x":                           `langtag: MustParse("x"): private use "x" at offset 0 has no subtags`,
		"x-private":                   `langtag: MustParse("x-private"): private use "x" at offset 0 is the whole tag, which names no language`,
		"X-PRIVATE-USE":               `langtag: MustParse("X-PRIVATE-USE"): private use "X" at offset 0 is the whole tag, which names no language`,
		"i-default":                   `langtag: MustParse("i-default"): "i-default" names no language`,
		"i-enochian":                  `langtag: MustParse("i-enochian"): "i-enochian" names no language`,
		"I_ENOCHIAN":                  `langtag: MustParse("I_ENOCHIAN"): "i-enochian" names no language`,
		"und":                         `langtag: MustParse("und"): "und" names no language`,
		"qaa":                         `langtag: MustParse("qaa"): a private-use language (qaa to qtz) names no language`,
		"esp":                         `langtag: MustParse("esp"): core "esp": x/text: language: subtag "esp" is well-formed but unknown`,
		"en-123":                      `langtag: MustParse("en-123"): core "en-123": x/text: language: subtag "" is well-formed but unknown`,
	}
	for raw, want := range cases {
		if got := mustParsePanic(raw); got != want {
			t.Errorf("MustParse(%q) panicked with\n%q, want\n%q", raw, got, want)
		}
	}
	if got := mustParsePanic(strings.Repeat("-!", 1<<19)); len(got) >= 100 {
		t.Errorf("MustParse(1 MiB) panicked with a %d-byte message, want under 100", len(got))
	}
}

func mustParsePanic(raw string) (msg string) {
	defer func() {
		if err, ok := recover().(error); ok {
			msg = err.Error()
		}
	}()
	_ = MustParse(raw)
	return ""
}

// xtextParse is the dependency's answer for s, composed from Raw like Parse,
// with the refusals Parse adds for a placeholder or private-use base.
func xtextParse(s string) (string, bool) {
	t, err := language.Parse(s)
	if err != nil {
		return "", false
	}
	base, script, region := t.Raw()
	if _, bad := nonLanguages[base.String()]; bad || isPrivateUse(base.String()) {
		return "", false
	}
	c, err := language.Compose(base, script, region)
	if err != nil {
		return "", false
	}
	return c.String(), true
}

// redundantTags are the registry's redundant tags other than the sgn-XX
// ones, from the pinned registry (File-Date 2026-11-18).
var redundantTags = []string{
	"az-Arab", "az-Cyrl", "az-Latn", "be-Latn", "bs-Cyrl", "bs-Latn", "de-1901", "de-1996",
	"de-AT-1901", "de-AT-1996", "de-CH-1901", "de-CH-1996", "de-DE-1901", "de-DE-1996", "en-boont",
	"en-scouse", "es-419", "iu-Cans", "iu-Latn", "mn-Cyrl", "mn-Mong", "sl-nedis", "sl-rozaj",
	"sr-Cyrl", "sr-Latn", "tg-Arab", "tg-Cyrl", "uz-Cyrl", "uz-Latn", "yi-Latn", "zh-cmn",
	"zh-cmn-Hans", "zh-cmn-Hant", "zh-gan", "zh-Hans", "zh-Hans-CN", "zh-Hans-HK", "zh-Hans-MO",
	"zh-Hans-SG", "zh-Hans-TW", "zh-Hant", "zh-Hant-CN", "zh-Hant-HK", "zh-Hant-MO", "zh-Hant-SG",
	"zh-Hant-TW", "zh-wuu", "zh-yue",
}

// TestParseAgreesWithXText holds Parse to x/text on every input outside the
// classes the pre-tokenizer changes, and each changed class to the registry
// or CLDR table that decides it.
func TestParseAgreesWithXText(t *testing.T) {
	t.Parallel()
	agree := func(t *testing.T, raw string) {
		t.Helper()
		want, ok := xtextParse(raw)
		if !ok {
			want = ""
		}
		checkParse(t, raw, want)
	}
	t.Run("language script region", func(t *testing.T) {
		t.Parallel()
		for _, l := range []string{"en", "de", "zh", "sr", "pt", "es", "yue", "cmn", "ar", "no", "nb", "ku", "hy", "arm", "nor"} {
			for _, s := range []string{"", "-Latn", "-Cyrl", "-Hans", "-Hant", "-Arab"} {
				for _, r := range []string{"", "-US", "-BR", "-DE", "-CN", "-TW", "-RS", "-IQ", "-UK", "-DD", "-419", "-001", "-840", "-999"} {
					agree(t, l+s+r)
				}
			}
		}
	})
	t.Run("extlang", func(t *testing.T) {
		t.Parallel()
		spellings := isoSpellings(t)
		for _, rec := range registryRecords(t) {
			if rec["Type"] != "extlang" {
				continue
			}
			ext, prefix := rec["Subtag"], rec["Prefix"]
			for _, p := range append([]string{prefix}, spellings[prefix]...) {
				for _, suffix := range []string{"", "-US", "-TW", "-Hant-TW"} {
					if _, listed := newLanguages[ext]; listed {
						checkParse(t, p+"-"+ext+suffix, ext+suffix) // RFC 5646 §4.5
						continue
					}
					agree(t, p+"-"+ext+suffix)
				}
			}
		}
	})
	t.Run("redundant", func(t *testing.T) {
		t.Parallel()
		for _, tag := range redundantTags {
			for _, suffix := range []string{"", "-x-foo", "-u-ca-gregory"} {
				agree(t, tag+suffix)
			}
		}
	})
	t.Run("irregular", func(t *testing.T) {
		t.Parallel()
		for tag := range irregularTags {
			if tag == defaultTagName {
				continue
			}
			for _, raw := range []string{tag, strings.ToUpper(tag), strings.ReplaceAll(tag, "-", "_")} {
				agree(t, raw)
			}
		}
	})
	t.Run("sgn region", func(t *testing.T) {
		t.Parallel()
		signs := map[string]string{}
		for _, rec := range registryRecords(t) {
			region, isSgn := strings.CutPrefix(rec["Tag"], "sgn-")
			if rec["Type"] != "redundant" || !isSgn || strings.Contains(region, "-") || rec["Preferred-Value"] == "" {
				continue
			}
			rg, err := language.ParseRegion(region)
			if err != nil {
				t.Fatalf("registry tag %s: %v", rec["Tag"], err)
			}
			signs[rg.String()] = rec["Preferred-Value"]
		}
		if signs["IT"] != "ise" || signs["US"] != "ase" || len(signs) < 19 {
			t.Fatalf("read %d sgn-XX Preferred-Values from the registry, sgn-IT %q, sgn-US %q", len(signs), signs["IT"], signs["US"])
		}
		for _, region := range xtextRegions() {
			raw := "sgn-" + region
			want, _ := xtextParse(raw)
			if _, canonical, found := strings.Cut(want, "-"); found {
				if sign, isSign := signs[canonical]; isSign {
					want = sign
				}
			}
			checkParse(t, raw, want)
		}
	})
	t.Run("-t- extension", testTExtension)
	t.Run("regular tag", testRegularTags)
	t.Run("variant alias", func(t *testing.T) {
		t.Parallel()
		for key, alias := range variantAliases {
			lang, variant, _ := strings.Cut(key, "-")
			for _, spelling := range spellingsOf(lang) {
				checkParse(t, spelling+"-"+variant, alias)
				checkParse(t, spelling+"-US-"+variant, alias+"-US")
			}
			// Two aliases of one language: the first variant written decides.
			for other := range variantAliases {
				if l, v, _ := strings.Cut(other, "-"); l == lang && v != variant {
					checkParse(t, lang+"-"+variant+"-"+v, alias)
					checkParse(t, lang+"-US-"+variant+"-"+v, alias+"-US")
				}
			}
		}
	})
	t.Run("variant after its prefix", testVariantPrefixes)
}

// xtextRegions are every 2ALPHA and 3DIGIT subtag x/text accepts as a region.
func xtextRegions() []string {
	var out []string
	for a := 'A'; a <= 'Z'; a++ {
		for b := 'A'; b <= 'Z'; b++ {
			out = append(out, string([]rune{a, b}))
		}
	}
	for n := range 1000 {
		out = append(out, string([]byte{byte('0' + n/100), byte('0' + n/10%10), byte('0' + n%10)}))
	}
	kept := out[:0]
	for _, r := range out {
		if _, err := language.ParseRegion(r); err == nil {
			kept = append(kept, r)
		}
	}
	return kept
}

// spellingsOf are the 2- and 3-letter codes x/text canonicalizes to lang.
func spellingsOf(lang string) []string {
	var out []string
	for a := 'a'; a <= 'z'; a++ {
		for b := 'a'; b <= 'z'; b++ {
			two := string([]rune{a, b})
			if base, err := language.ParseBase(two); err == nil && base.String() == lang {
				out = append(out, two)
			}
			for c := 'a'; c <= 'z'; c++ {
				three := string([]rune{a, b, c})
				if base, err := language.ParseBase(three); err == nil && base.String() == lang {
					out = append(out, three)
				}
			}
		}
	}
	return out
}

// testRegularTags holds each regular grandfathered tag to its registry or
// CLDR language, whole; zh-min-nan also decorated, the variant-tailed tags
// only before variants, extensions and private use, and the other three
// only whole (RFC 5646 §2.2.8 replaces a grandfathered tag in its entirety).
func testRegularTags(t *testing.T) {
	t.Parallel()
	languageOf := map[string]string{"zh-guoyu": "zh", "no-bok": "no"}
	for _, rt := range regularTags {
		got, ok := Parse(rt.tag)
		want := languageOf[rt.tag]
		if want == "" {
			want = rt.language
		}
		if !ok || got.String() != rt.language || got.Language() != want {
			t.Errorf("Parse(%q) = (%q, %v), Language() %q, want %q with Language() %q", rt.tag, got, ok, got.Language(), rt.language, want)
		}
		_, tailed := regularTails[rt.tag[strings.LastIndexByte(rt.tag, '-')+1:]]
		for _, suffix := range []string{"-x-foo", "-u-ca-gregory", "-TW", "-Hant"} {
			want := ""
			switch {
			case rt.tag == regularLeadingExtlang && suffix == "-TW":
				want = "nan-TW"
			case rt.tag == regularLeadingExtlang && suffix == "-Hant":
				want = "nan-Hant"
			case rt.tag == regularLeadingExtlang, tailed && suffix[1] != 'T' && suffix[1] != 'H':
				want = rt.language
			}
			checkParse(t, rt.tag+suffix, want)
		}
	}
	checkParse(t, "zh-min-nan-Hant-TW", "nan-Hant-TW")
}

// testVariantPrefixes holds every registered variant, after each prefix the
// registry gives it, to Parse of the same input without the variant: once
// with the generated prefixes, extlang forms included, and once with the
// registry's raw Prefix fields, so a wrong rewrite in the generator shows.
// Variants with a CLDR alias change the language and are held by the
// variant-alias group instead.
func testVariantPrefixes(t *testing.T) {
	t.Parallel()
	aliased := map[string]bool{}
	for key := range variantAliases {
		_, v, _ := strings.Cut(key, "-")
		aliased[v] = true
	}
	for v := range variantRegions {
		aliased[v] = true
	}
	check := func(prefix, variant string) {
		want, ok := Parse(prefix)
		if !ok {
			t.Errorf("Parse(%q), a registry prefix of %q, refused", prefix, variant)
			return
		}
		checkParse(t, prefix+"-"+variant, want.String())
	}
	checkInserted := func(prefix, variant string) {
		want, _ := xtextParse(prefix)
		// x/text refuses one of newLanguages; RFC 5646 §4.5 writes it without
		// its Prefix.
		if _, rest, _ := strings.Cut(prefix, "-"); newLanguages[rest[:3]].own != "" {
			want = rest
		}
		checkParse(t, prefix+"-"+variant, want)
	}
	for variant, prefixes := range variantPrefixes {
		if aliased[variant] {
			continue
		}
		for _, p := range prefixes {
			check(p, variant)
			lang, rest, _ := strings.Cut(p, "-")
			for ext, extPrefix := range extlangPrefix {
				if extPrefix == lang {
					checkInserted(strings.TrimSuffix(lang+"-"+ext+"-"+rest, "-"), variant)
				}
			}
		}
	}
	f, err := os.Open("testdata/variant-prefixes.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows := 0
	raw := map[string][]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		variant, prefix, found := strings.Cut(sc.Text(), " ")
		if !found || strings.HasPrefix(variant, "#") {
			continue
		}
		rows++
		raw[variant] = append(raw[variant], prefix)
		if !aliased[variant] {
			check(prefix, variant)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	for variant, prefixes := range raw {
		if aliased[variant] {
			continue
		}
		for _, p := range prefixes {
			for _, near := range nearPrefixes(p) {
				if _, ok := xtextParse(near); ok && !anyPrefixMatches(prefixes, near) {
					checkParse(t, near+"-"+variant, "")
				}
			}
		}
	}
	registry, err := cldr.ReadCopy(".", cldr.Registry)
	if err != nil {
		t.Fatal(err)
	}
	want := 0
	for record := range strings.SplitSeq(string(registry), "\n%%\n") {
		if strings.HasPrefix(record, "Type: variant\n") {
			want += strings.Count(record, "\nPrefix: ")
		}
	}
	if rows != want || want < 190 {
		t.Errorf("testdata/variant-prefixes.txt holds %d Prefix fields, want the registry's %d", rows, want)
	}
}

// nearPrefixes are the near misses of prefix p: another primary language,
// each subtag after the primary left out, a script or region replaced by
// another, and two adjacent variants swapped.
func nearPrefixes(p string) []string {
	subs := strings.Split(p, "-")
	join := func(parts ...[]string) string {
		var all []string
		for _, part := range parts {
			all = append(all, part...)
		}
		return strings.Join(all, "-")
	}
	other := "en"
	if subs[0] == "en" {
		other = "fr"
	}
	out := []string{join([]string{other}, subs[1:])}
	for i := 1; i < len(subs); i++ {
		out = append(out, join(subs[:i], subs[i+1:]))
		var swap string
		switch {
		case isScript(subs[i]):
			swap = map[bool]string{true: "Cyrl", false: "Latn"}[strings.EqualFold(subs[i], "Latn")]
		case isRegion(subs[i]):
			swap = map[bool]string{true: "GB", false: "US"}[strings.EqualFold(subs[i], "US")]
		}
		if swap != "" {
			out = append(out, join(subs[:i], []string{swap}, subs[i+1:]))
		}
		if i+1 < len(subs) && isVariant(subs[i]) && isVariant(subs[i+1]) {
			out = append(out, join(subs[:i], []string{subs[i+1], subs[i]}, subs[i+2:]))
		}
	}
	return out
}

// anyPrefixMatches reports whether one of prefixes, as written in the
// registry, has the primary of tag and its other subtags in tag in order
// (RFC 4647 §3.3.2 extended filtering).
func anyPrefixMatches(prefixes []string, tag string) bool {
	subs := strings.Split(tag, "-")
	for _, p := range prefixes {
		want := strings.Split(p, "-")
		if !strings.EqualFold(want[0], subs[0]) {
			continue
		}
		i := 1
		for _, s := range subs[1:] {
			if i < len(want) && strings.EqualFold(want[i], s) {
				i++
			}
		}
		if i == len(want) {
			return true
		}
	}
	return false
}

// testTExtension crosses a -t- extension's source (absent, a language,
// with a region, with a script and variant) with its fields (none, m0, h0,
// both) after an outer tag with and without a region and a variant: each
// is dropped whole, and a -t- with neither source nor field is refused
// (RFC 6497 §2.2).
func testTExtension(t *testing.T) {
	t.Parallel()
	for _, outer := range []string{"en", "en-US", "de-CH-1996", "en-fonipa"} {
		want, _ := xtextParse(strings.TrimSuffix(strings.TrimSuffix(outer, "-1996"), "-fonipa"))
		for _, source := range []string{"", "-ja", "-ja-JP", "-ja-Latn-JP-hepburn", "-und-Latn"} {
			for _, fields := range []string{"", "-m0-ungegn", "-h0-hybrid", "-h0-hybrid-m0-ungegn-2007"} {
				raw := outer + "-t" + source + fields
				if source == "" && fields == "" {
					checkParse(t, raw, "")
					continue
				}
				checkParse(t, raw, want)
				checkParse(t, raw+"-x-foo", want)
			}
		}
	}
}

// registryRecords are the pinned registry copy's records, each field to its
// first value.
func registryRecords(t *testing.T) []map[string]string {
	t.Helper()
	b, err := cldr.ReadCopy(".", cldr.Registry)
	if err != nil {
		t.Fatal(err)
	}
	var recs []map[string]string
	for block := range strings.SplitSeq(string(b), "\n%%\n") {
		rec := map[string]string{}
		for line := range strings.SplitSeq(block, "\n") {
			if name, value, found := strings.Cut(line, ": "); found && rec[name] == "" {
				rec[name] = value
			}
		}
		recs = append(recs, rec)
	}
	return recs
}

// isoSpellings maps each ISO 639-1 code to its ISO 639-2 bibliographic and
// terminological codes, from the pinned ISO 639-2 copy.
func isoSpellings(t *testing.T) map[string][]string {
	t.Helper()
	b, err := cldr.ReadCopy(".", cldr.ISO6392)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for line := range strings.SplitSeq(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		f := strings.Split(strings.TrimSuffix(line, "\r"), "|")
		if len(f) < 3 || f[2] == "" {
			continue
		}
		out[f[2]] = append(out[f[2]], f[0])
		if f[1] != "" {
			out[f[2]] = append(out[f[2]], f[1])
		}
	}
	if !slices.Equal(out["zh"], []string{"chi", "zho"}) {
		t.Fatalf("ISO 639-2 copy gives zh the codes %v, want chi and zho", out["zh"])
	}
	return out
}

// TestRegistryValuesParse holds every language and region the generated
// tables name to x/text's knowing it, or newLanguages': primaryOf and
// MustParseRegion panic on another.
func TestRegistryValuesParse(t *testing.T) {
	t.Parallel()
	var langs []string
	for _, rt := range regularTags {
		langs = append(langs, rt.language)
	}
	for _, l := range sgnRegions {
		langs = append(langs, l)
	}
	for _, l := range variantAliases {
		langs = append(langs, l)
	}
	for _, l := range langs {
		if _, listed := newLanguages[l]; listed {
			continue
		}
		if b, err := language.ParseBase(l); err != nil || b.String() != l {
			t.Errorf("language.ParseBase(%q) = (%v, %v), want %q itself", l, b, err, l)
		}
		// Parse's contract refuses und, zxx, mul, mis and qaa to qtz, and
		// both gates run before identity replaces the base from these
		// tables, so a table value in either set would be returned as a
		// language Parse promises never to answer. language.ParseBase
		// accepts und, so the ParseBase loop above would not catch it.
		if _, bad := nonLanguages[l]; bad {
			t.Errorf("generated table names %q, which nonLanguages refuses: identity would answer a language Parse promises not to", l)
		}
		if isPrivateUse(l) {
			t.Errorf("generated table names %q, a qaa-to-qtz private-use code: identity would answer a language Parse promises not to", l)
		}
	}
	// A Preferred-Value x/text spells as another code (bih as bh) still parses:
	// Parse writes it from this table, never from x/text.
	for sub, l := range preferredLanguages {
		_, err := language.ParseBase(l)
		if _, listed := newLanguages[l]; listed {
			err = nil
		}
		if _, bad := nonLanguages[l]; err != nil || bad || isPrivateUse(l) {
			t.Errorf("preferredLanguages[%q] = %q, a language Parse cannot answer (%v)", sub, l, err)
		}
	}
	for v, r := range variantRegions {
		if rg, err := language.ParseRegion(r); err != nil || rg.String() != r {
			t.Errorf("variant %q: language.ParseRegion(%q) = (%v, %v), want %q itself", v, r, rg, err, r)
		}
	}
	for r := range sgnRegions {
		if rg, err := language.ParseRegion(r); err != nil || rg.String() != r {
			t.Errorf("sgn region %q is not x/text's canonical form (%v, %v): x/text's alias would hide the row", r, rg, err)
		}
	}
}

// TestRegularTagOrder pins the regular tags' order: zh-min-nan must be tried
// before zh-min, which would otherwise match its first two subtags.
func TestRegularTagOrder(t *testing.T) {
	t.Parallel()
	at := map[string]int{}
	for i, rt := range regularTags {
		at[rt.tag] = i
	}
	if at["zh-min-nan"] > at["zh-min"] {
		t.Errorf("regularTags holds zh-min at %d before zh-min-nan at %d", at["zh-min"], at["zh-min-nan"])
	}
	if _, found := regularTails["nan"]; found {
		t.Error(`regularTails holds "nan", a 3-letter subtag with no variant shape`)
	}
}

// TestMigrationRefusalExamples pins the seven registered-variant refusals
// docs/migrating.md publishes, each with the key it used to give and the
// prefixed spelling the guide says is still accepted, so a reader acting on
// that table cannot be reading something the parser no longer does.
func TestMigrationRefusalExamples(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ refused, oldKey, accepted, key string }{
		{"ja-hepburn", "ja", "ja-Latn-hepburn", "ja-Latn"},
		{"es-valencia", "es", "ca-valencia", "ca"},
		{"zh-pinyin", "zh", "zh-Latn-pinyin", "zh-Latn"},
		{"grc-polyton", "grc", "el-polyton", "el"},
		{"sl-1994", "sl", "sl-rozaj-1994", "sl"},
		{"pt-PT-abl1943", "pt-PT", "pt-BR-abl1943", "pt-BR"},
		{"sl-biske-rozaj", "sl", "sl-rozaj-biske", "sl"},
	} {
		if got, ok := Parse(c.refused); ok {
			t.Errorf("Parse(%q) = %q, want refused: the variant follows none of its registry prefixes", c.refused, got)
		}
		if got, ok := Parse(c.oldKey); !ok || got.String() != c.oldKey {
			t.Errorf("Parse(%q) = (%q, %v), want %q: the key %q used to give still parses to itself", c.oldKey, got, ok, c.oldKey, c.refused)
		}
		if got, ok := Parse(c.accepted); !ok || got.String() != c.key {
			t.Errorf("Parse(%q) = (%q, %v), want %q", c.accepted, got, ok, c.key)
		}
	}
}

// registryPreferred maps every language subtag the pinned registry deprecates
// with a Preferred-Value to that value, read from the registry copy itself.
func registryPreferred(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, rec := range registryRecords(t) {
		if rec["Type"] == "language" && rec["Preferred-Value"] != "" {
			out[rec["Subtag"]] = rec["Preferred-Value"]
		}
	}
	if len(out) < 100 || out["iw"] != "he" || out["bh"] != "bih" {
		t.Fatalf("read %d language Preferred-Values from the registry, iw %q, bh %q", len(out), out["iw"], out["bh"])
	}
	return out
}

func everyCode() []string {
	var out []string
	for a := byte('a'); a <= 'z'; a++ {
		for b := byte('a'); b <= 'z'; b++ {
			out = append(out, string([]byte{a, b}))
			for c := byte('a'); c <= 'z'; c++ {
				out = append(out, string([]byte{a, b, c}))
			}
		}
	}
	return out
}

func TestPreferredLanguagesMatchThePin(t *testing.T) {
	t.Parallel()
	want := registryPreferred(t)
	for sub, pv := range want {
		if got := preferredLanguages[sub]; got != pv {
			t.Errorf("preferredLanguages[%q] = %q, want the registry's %q", sub, got, pv)
		}
	}
	for sub := range preferredLanguages {
		if _, found := want[sub]; !found {
			t.Errorf("preferredLanguages holds %q, which the registry does not replace", sub)
		}
	}
}

// TestParseAnswersThePreferredValue holds Parse to RFC 5646 §4.5's canonical
// form: never a language subtag the registry replaces.
func TestParseAnswersThePreferredValue(t *testing.T) {
	t.Parallel()
	preferred := registryPreferred(t)
	for sub, pv := range preferred {
		_, known := language.ParseBase(sub)
		if got, ok := Parse(sub); (ok || known == nil) && got.String() != pv {
			t.Errorf("Parse(%q) = %q, %v; want the registry's Preferred-Value %q", sub, got, ok, pv)
		}
	}
	inputs := everyCode()
	for _, rec := range registryRecords(t) {
		if rec["Type"] == "extlang" {
			inputs = append(inputs, rec["Prefix"]+"-"+rec["Subtag"])
		}
	}
	for _, raw := range inputs {
		got, ok := Parse(raw)
		own, _, _ := strings.Cut(got.String(), "-")
		if pv, replaced := preferred[own]; ok && replaced {
			t.Errorf("Parse(%q) = %q, a subtag the registry replaces with %q", raw, got, pv)
		}
	}
}

// TestParseAddsNoRegion holds Parse to the regions its input states, besides
// the one an irregular grandfathered tag's Preferred-Value names.
func TestParseAddsNoRegion(t *testing.T) {
	t.Parallel()
	for _, code := range everyCode() {
		if got, ok := Parse(code); ok && got.Region() != "" {
			t.Errorf("Parse(%q) = %q, with a region the input does not state", code, got)
		}
	}
	// RFC 5646 §2.1's irregular list; i-default and i-enochian name no language.
	irregular := []string{
		"en-GB-oed", "i-ami", "i-bnn", "i-default", "i-enochian", "i-hak", "i-klingon", "i-lux", "i-mingo",
		"i-navajo", "i-pwn", "i-tao", "i-tay", "i-tsu", "sgn-BE-FR", "sgn-BE-NL", "sgn-CH-DE",
	}
	preferred := map[string]string{}
	for _, rec := range registryRecords(t) {
		if rec["Type"] == "grandfathered" {
			preferred[rec["Tag"]] = rec["Preferred-Value"]
		}
	}
	for _, tag := range irregular {
		got, ok := Parse(tag)
		if refused := tag == "i-default" || tag == "i-enochian"; ok == refused {
			t.Errorf("Parse(%q) = %q, %v; want refused %v", tag, got, ok, refused)
			continue
		}
		region := ""
		for _, s := range strings.Split(preferred[tag], "-")[1:] {
			if len(s) == 2 {
				region = s
			}
		}
		if got.Region() != region {
			t.Errorf("Parse(%q) = %q, want the region %q its Preferred-Value %q names", tag, got, region, preferred[tag])
		}
	}
}

// TestParseReplacedLanguages pins every accessor for the inputs the registry
// replaces and x/text does not: bh (2026-06-14) and bih give bih, dek sqm,
// mrd mgp, nte eko, shl mrh and yol enm; mo and mol give ro (registry and
// CLDR 49 supplementalMetadata.xml both say ro, with no region). CLDR 49
// folds bh and bih to bho.
func TestParseReplacedLanguages(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ raw, canon, lang, script, iso1, iso3, region string }{
		{"bh", "bih", "bho", "Deva", "", "bih", ""},
		{"bih", "bih", "bho", "Deva", "", "bih", ""},
		{"BIH", "bih", "bho", "Deva", "", "bih", ""},
		{"bih-Deva-IN", "bih-Deva-IN", "bho", "Deva", "", "bih", "IN"},
		{"bih-Latn", "bih-Latn", "bho", "Latn", "", "bih", ""},
		{"bh-IN", "bih-IN", "bho", "Deva", "", "bih", "IN"},
		{"dek", "sqm", "sqm", "Latn", "", "sqm", ""},
		{"dek-CM", "sqm-CM", "sqm", "Latn", "", "sqm", "CM"},
		{"mrd", "mgp", "mgp", "Deva", "", "mgp", ""},
		{"nte", "eko", "eko", "Latn", "", "eko", ""},
		{"shl", "mrh", "mrh", "Latn", "", "mrh", ""},
		{"yol-IE", "enm-IE", "enm", "Latn", "", "enm", "IE"},
		{"mo", "ro", "ro", "Latn", "ro", "ron", ""},
		{"MO", "ro", "ro", "Latn", "ro", "ron", ""},
		{"mol", "ro", "ro", "Latn", "ro", "ron", ""},
		{"mo-Latn", "ro-Latn", "ro", "Latn", "ro", "ron", ""},
		{"mo-MD", "ro-MD", "ro", "Latn", "ro", "ron", "MD"},
		{"mo-aaland", "ro-AX", "ro", "Latn", "ro", "ron", "AX"},
		{"mo-MD-aaland", "ro-MD", "ro", "Latn", "ro", "ron", "MD"},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			t.Parallel()
			got, ok := Parse(tc.raw)
			if !ok {
				t.Fatalf("Parse(%q) refused", tc.raw)
			}
			stated := map[string]string{"bih-Deva-IN": "Deva", "bih-Latn": "Latn", "mo-Latn": "Latn"}[tc.raw]
			if got.StatedScript() != stated || got.MultiScript() {
				t.Errorf("Parse(%q): StatedScript %q, MultiScript %v; want %q, false", tc.raw, got.StatedScript(), got.MultiScript(), stated)
			}
			if got.String() != tc.canon || got.Language() != tc.lang || got.Script() != tc.script || got.ISO1() != tc.iso1 || got.ISO3() != tc.iso3 || got.Region() != tc.region {
				t.Errorf("Parse(%q) = %q: Language %q, Script %q, ISO1 %q, ISO3 %q, Region %q; want %q: %q, %q, %q, %q, %q",
					tc.raw, got, got.Language(), got.Script(), got.ISO1(), got.ISO3(), got.Region(),
					tc.canon, tc.lang, tc.script, tc.iso1, tc.iso3, tc.region)
			}
		})
	}
}

// TestReplacedLanguagesCompareIdentical: a deprecated subtag and its
// Preferred-Value name one tag, so a track in one matches a preference in the
// other at TierIdentical, both ways.
func TestReplacedLanguagesCompareIdentical(t *testing.T) {
	t.Parallel()
	for _, pair := range [][2]string{
		{"bh", "bih"}, {"mo", "ro"}, {"mol", "ro"}, {"dek", "sqm"}, {"mrd", "mgp"}, {"nte", "eko"}, {"shl", "mrh"}, {"yol", "enm"},
	} {
		a, b := MustParse(pair[0]), MustParse(pair[1])
		if got := Prefer(a).Compare(b); got != TierIdentical {
			t.Errorf("Prefer(%s).Compare(%s) = %v, want TierIdentical", pair[0], pair[1], got)
		}
		if got := Prefer(b).Compare(a); got != TierIdentical {
			t.Errorf("Prefer(%s).Compare(%s) = %v, want TierIdentical", pair[1], pair[0], got)
		}
	}
}
