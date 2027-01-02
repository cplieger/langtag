package langtag_test

import (
	"cmp"
	"slices"
	"strings"
	"testing"

	"go.escarcelle.dev/langtag"
	"go.escarcelle.dev/langtag/internal/cldr"
	"golang.org/x/text/language"
)

func TestParse(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		raw      string
		canon    string
		language string
	}{
		// The ISO 639-2 duplicate pairs: one language, two published code
		// systems. Every pair must land on one canonical tag.
		"bibliographic german":   {"ger", "de", "de"},
		"terminological german":  {"deu", "de", "de"},
		"bibliographic czech":    {"cze", "cs", "cs"},
		"terminological czech":   {"ces", "cs", "cs"},
		"bibliographic chinese":  {"chi", "zh", "zh"},
		"terminological chinese": {"zho", "zh", "zh"},
		"bibliographic welsh":    {"wel", "cy", "cy"},
		"terminological welsh":   {"cym", "cy", "cy"},

		// Deprecated subtags still appear in old files.
		"deprecated indonesian": {"in", "id", "id"},
		"deprecated hebrew":     {"iw", "he", "he"},
		"deprecated yiddish":    {"ji", "yi", "yi"},

		// The reported bug: two spellings of Norwegian that must resolve to one
		// language even though they keep distinct canonical tags.
		"norwegian umbrella three letter": {"nor", "no", "no"},
		"norwegian bokmal three letter":   {"nob", "nb", "no"},
		"norwegian umbrella two letter":   {"no", "no", "no"},
		"norwegian bokmal two letter":     {"nb", "nb", "no"},
		"norwegian nynorsk":               {"nno", "nn", "nn"},

		// Macrolanguage members that fold onto the umbrella, because they are
		// the dominant variety.
		"mandarin":        {"cmn", "cmn", "zh"},
		"standard arabic": {"arb", "arb", "ar"},
		"coastal swahili": {"swh", "swh", "sw"},
		"filipino":        {"fil", "fil", "fil"},
		"tagalog":         {"tl", "fil", "fil"},

		// Macrolanguage members that do NOT fold, because they are not the
		// dominant variety.
		"cantonese":       {"yue", "yue", "yue"},
		"egyptian arabic": {"arz", "arz", "arz"},

		// Script and region subtags survive canonicalization.
		"simplified chinese":     {"zh-Hans", "zh-Hans", "zh"},
		"traditional chinese":    {"zh-Hant", "zh-Hant", "zh"},
		"brazilian portuguese":   {"pt-BR", "pt-BR", "pt"},
		"european portuguese":    {"pt-PT", "pt-PT", "pt"},
		"latin american spanish": {"es-419", "es-419", "es"},
		"serbian latin":          {"sr-Latn", "sr-Latn", "sr"},

		// Input hygiene: case and surrounding whitespace are not errors.
		"uppercase":        {"ENG", "en", "en"},
		"mixed case":       {"Pt-br", "pt-BR", "pt"},
		"leading space":    {"  fra", "fr", "fr"},
		"trailing newline": {"jpn\n", "ja", "ja"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := langtag.Parse(tc.raw)
			if !ok {
				t.Fatalf("Parse(%q) returned ok=false, want a valid tag", tc.raw)
			}
			if got.String() != tc.canon {
				t.Errorf("Parse(%q).String() = %q, want %q", tc.raw, got.String(), tc.canon)
			}
			if got.Language() != tc.language {
				t.Errorf("Parse(%q).Language() = %q, want %q", tc.raw, got.Language(), tc.language)
			}
		})
	}
}

func TestParseRejects(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"empty":                     "",
		"whitespace only":           "   ",
		"undetermined":              "und",
		"no linguistic content":     "zxx",
		"multiple languages":        "mul",
		"uncoded":                   "mis",
		"private use lower bound":   "qaa",
		"private use upper bound":   "qtz",
		"unknown three letter":      "pob",
		"not a tag":                 "Norwegian Bokmål",
		"digits":                    "123",
		"punctuation":               "--",
		"subtag over eight letters": strings.Repeat("a", 64),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := langtag.Parse(raw)
			if ok {
				t.Errorf("Parse(%q) = (%q, true), want ok=false", raw, got.String())
			}
			if !got.IsZero() {
				t.Errorf("Parse(%q) returned non-zero Tag %q on failure, want the zero Tag", raw, got.String())
			}
		})
	}
}

// TestParseDoneWhen pins the cases the hardening's acceptance list names,
// then the identity cases, each value from the IANA registry's
// Preferred-Value or CLDR's languageAlias; "" means refused.
func TestParseDoneWhen(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"sh": "sr-Latn", "i-klingon": "tlh", "zh-min-nan": "nan", "sgn-BE-FR": "sfb",
		"de_DE": "de-DE", "de-CH-abcde": "de-CH", "de-CH-1996": "de-CH",
		"en-USA": "", "i-default": "", "de-CH-newvariant": "", "en-US-u": "",

		"sgn-US": "ase", "sgn-GB": "bfi", "sgn-NO": "nsl", "sgn-US-x-foo": "ase",
		"sgn-840": "ase", "sgn-UK": "bfi", "sgn-DD": "gsg", "sgn-Latn-US": "ase-Latn",
		"hy-arevmda": "hyw", "arm-arevmda": "hyw", "hye-arevmda": "hyw", "hy-AM-arevmda": "hyw-AM",
		"aa-saaho": "ssy", "no-bokmal": "nb", "nor-bokmal": "nb", "nor-nynorsk": "nn",
		"sv-aaland": "sv-AX", "sv-FI-aaland": "sv-FI", "chi-yue": "yue", "zho-yue": "yue",
		"art-lojban-x-foo": "jbo", "zh-min-nan-TW": "nan-TW", "zh-min-nan-x-foo": "nan",
		"zh-min-TW": "", "zh-min-x-foo": "", "no-bok-x-foo": "", "no-nyn-x-foo": "",
		"zh-hakka-TW": "", "art-lojban-US": "", "pt-BRA": "",
	}
	for raw, want := range cases {
		t.Run(raw, func(t *testing.T) {
			t.Parallel()
			got, ok := langtag.Parse(raw)
			if want == "" {
				if ok {
					t.Errorf("Parse(%q) = %q, want refused", raw, got)
				}
				return
			}
			if !ok || got.String() != want {
				t.Errorf("Parse(%q) = (%q, %v), want %q", raw, got, ok, want)
			}
		})
	}
	american, british := langtag.MustParse("sgn-US"), langtag.MustParse("sgn-GB")
	if tier := langtag.Prefer(american).Compare(british); tier != langtag.TierNone {
		t.Errorf("Prefer(sgn-US).Compare(sgn-GB) = %v, want %v: two sign languages", tier, langtag.TierNone)
	}
}

// TestParseCapCountsRawBytes pins that the 255-byte cap counts the input as
// given, whitespace included, so it runs before the trim.
func TestParseCapCountsRawBytes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		raw  string
		want string
	}{
		{"en" + strings.Repeat(" ", 253), "en"},
		{"en" + strings.Repeat(" ", 254), ""},
		{privateUsePadded(255), "en-US"},
		{privateUsePadded(256), ""},
	}
	for _, tc := range cases {
		got, ok := langtag.Parse(tc.raw)
		if tc.want == "" {
			if ok {
				t.Errorf("Parse(%d bytes) = %q, want refused over the cap", len(tc.raw), got)
			}
			continue
		}
		if !ok || got.String() != tc.want {
			t.Errorf("Parse(%d bytes) = (%q, %v), want %q", len(tc.raw), got, ok, tc.want)
		}
	}
}

// TestParseUndeterminedDoesNotInferEnglish pins that Parse uses Tag.Raw over
// Tag.Base: the underlying library answers "en" for the base of "und", which
// would turn every untagged track into English.
func TestParseUndeterminedDoesNotInferEnglish(t *testing.T) {
	t.Parallel()
	got, ok := langtag.Parse("und")
	if ok {
		t.Fatalf("Parse(%q) = (%q, true), want ok=false", "und", got.Language())
	}
	english := langtag.MustParse("en")
	if tier := langtag.Prefer(english).Compare(got); tier != langtag.TierNone {
		t.Errorf("Prefer(en).Compare(und) = %v, want %v", tier, langtag.TierNone)
	}
	if tier := langtag.Prefer(got).Compare(english); tier != langtag.TierNone {
		t.Errorf("Prefer(und).Compare(en) = %v, want %v", tier, langtag.TierNone)
	}
}

func TestZeroTagMatchesNothing(t *testing.T) {
	t.Parallel()
	var zero langtag.Tag
	if !zero.IsZero() {
		t.Error("langtag.Tag{}.IsZero() = false, want true")
	}
	if s := zero.String(); s != "" {
		t.Errorf("langtag.Tag{}.String() = %q, want %q", s, "")
	}
	// Two unknown tracks are not known to share a language, so even a zero Tag
	// against itself must not match.
	if tier := langtag.Prefer(zero).Compare(zero); tier != langtag.TierNone {
		t.Errorf("Prefer(zero).Compare(zero) = %v, want %v", tier, langtag.TierNone)
	}
	real := langtag.MustParse("en")
	if tier := langtag.Prefer(zero).Compare(real); tier != langtag.TierNone {
		t.Errorf("Prefer(zero).Compare(en) = %v, want %v", tier, langtag.TierNone)
	}
	if tier := langtag.Prefer(real).Compare(zero); tier != langtag.TierNone {
		t.Errorf("Prefer(en).Compare(zero) = %v, want %v", tier, langtag.TierNone)
	}
}

func TestValid(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"en": true, "nob": true, "pt-BR": true, "zh-Hant": true,
		"und": false, "zxx": false, "pob": false, "": false,
	}
	for raw, want := range cases {
		t.Run(raw, func(t *testing.T) {
			t.Parallel()
			if got := langtag.Valid(raw); got != want {
				t.Errorf("Valid(%q) = %v, want %v", raw, got, want)
			}
		})
	}
}

// parseSeeds are FuzzParse's durable corpus, shared with the property tests.
// The non-ASCII seeds are one per class of Unicode 15 -> 17 change
// (documented in unicode_test.go).
var parseSeeds = []string{
	"", " ", "en", "ENG", "nob", "nor", "und", "zxx", "mul", "mis", "qaa",
	"pt-BR", "zh-Hant-HK", "es-419", "sr-Latn-RS", "x-private",
	"i-klingon", "art-lojban", "en-US-u-va-posix", "\x00", "\xff\xfe",
	"------", strings.Repeat("en-", 40), "en-" + strings.Repeat("a", 100),

	// Newly folding in Unicode 17, both members pre-existing: the only class
	// that changes strings.EqualFold for input a corpus can already hold.
	"\u0390n", "\u1FD3n", "\u03B0n", "\u1FE3n", "\uFB05k", "\uFB06k",
	// Category flips. U+0295 left Ll for Lo while already assigned, so
	// unicode.IsLower flips true -> false for real text; U+1171E left Mn
	// for Mc, the one change running the other way.
	"e\u0295", "en-\u1171Eatn",
	// Non-ASCII runes that a Unicode fold or lowercase maps onto ASCII, so
	// they impersonate a real subtag. Complete set for ASCII targets.
	"\u017Fk", "i\u017F", "\u212Ak", "\u0130d",
	// Gained a ToUpper mapping in Unicode 17 while already assigned.
	"e\u019B",
	// Newly assigned letter: unicode.IsLetter false on 15, true on 17.
	"\u105C0n",

	// Hostile and identity-changing shapes: bad-token runs x/text drops
	// quadratically, padding past the cap, extlang mis-parses, the
	// grandfathered and sgn-XX tags, aliased and wrong-prefix variants,
	// malformed extensions and private use, Unicode spaces at the ends.
	"en-!", "en-!-!-!", "en-!-US", "en-" + strings.Repeat("-!", 200), strings.Repeat(" ", 300) + "en",
	"en-USA", "pt-BRA", "fr-FRA", "gom-knn", "en-Latn-USA", "zh-yue-yue", "zho-yue", "chi-yue",
	"chi-yue-TW", "zho-yue-Hant-TW", "ara-arz", "msa-zsm", "may-zsm", "swa-swc", "lav-ltg",
	"uzb-uzs", "zho-cmn-Hans", "i-default", "I_DEFAULT", "sgn-US", "sgn-840", "sgn-UK", "sgn-DD",
	"sgn-BE-FR", "Sgn-Be-Fr", "hy-arevmda", "arm-arevmda", "nor-bokmal", "sv-aaland",
	"sv-FI-aaland", "zh-min-TW", "zh-min-x-foo", "no-bok-NO", "no-nyn-x-foo", "zh-min-nan-TW",
	"zh-min-nan-x-foo", "zh-min-nan-xiang", "zh-hakka-TW", "art-lojban-US", "zh-guoyu-Hant",
	"art-lojban-x-foo", "art-lojban-fonipa", "cel-gaulish-x-foo", "zh-cmn-Hans-x-foo",
	"de-CH-abcde", "de-CH-newvariant", "de-1996-1996", "en-heploc", "fr-1996", "sgn-ase-blasl",
	"zh-cmn-Latn-pinyin", "cmn-Latn-pinyin", "zh-cmn-pinyin", "bo-Latn-pinyin", "tl-taglish",
	"zh-min-yue", "no-bok-nyn", "en-US-u", "en-u-ca", "en-u-ca-gregory-u-nu-latn", "en-a-bbb-a-ccc",
	"en-t-ja-m0-ungegn", "en-t-en-h0-hybrid-m0-ungegn", "en-t-zz",
	"und-Cyrl-t-und-latn-m0-ungegn-2007", "sgn-Latn-US", "en-t-ja-m0", "en-x", "en-x-",
	"en-x-abcdefghi", "\u00a0en", "en\u3000", privateUsePadded(255), privateUsePadded(256),
	"x" + strings.Repeat("-a", 127), "en-x" + strings.Repeat("-a", 125),

	// Scripts x/text's compact core cannot hold losslessly, with and
	// without an identity alias, and the one script CLDR replaces.
	"emi-Zmth", "emi-Zmth-taglish", "aa-Zmth-saaho", "sv-Zmth-aaland", "hy-Zmth-arevmda",
	"sgn-Zmth-US", "zh-cmn-Zmth-TW", "en-Qaai",
}

// tagBytes are the bytes RFC 5646 §2.1 allows in a tag, with '_'.
const tagBytes = "-_0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// privateUsePadded returns en-US padded with -x- private use to n bytes.
func privateUsePadded(n int) string {
	s := "en-US-x"
	for len(s)+9 <= n {
		s += "-abcdefgh"
	}
	if len(s) < n {
		s += "-" + strings.Repeat("a", n-len(s)-1)
	}
	return s
}

// asciiUpper and asciiLower flip only ASCII letters: strings.ToUpper would
// map "ſk" to "SK" and so change what Parse is given.
func asciiUpper(s string) string { return asciiMap(s, 'a', 'z', 'A'-'a') }
func asciiLower(s string) string { return asciiMap(s, 'A', 'Z', 'a'-'A') }

func asciiMap(s string, lo, hi byte, delta int) string {
	b := []byte(s)
	for i, c := range b {
		if c >= lo && c <= hi {
			b[i] = byte(int(c) + delta)
		}
	}
	return string(b)
}

// FuzzParse guards the untrusted-input boundary: language identifiers reach
// this package from Plex metadata, ffprobe output and third-party APIs.
func FuzzParse(f *testing.F) {
	for _, seed := range parseSeeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		got, ok := langtag.Parse(raw)
		if len(raw) > 255 && ok {
			t.Fatalf("Parse(%d bytes) = %q, want refused over the 255-byte cap", len(raw), got)
		}
		// ASCII case and the choice of separator never change the answer.
		for _, variant := range []string{asciiUpper(raw), asciiLower(raw), strings.ReplaceAll(raw, "-", "_")} {
			if other, otherOK := langtag.Parse(variant); other != got || otherOK != ok {
				t.Fatalf("Parse(%q) = (%q, %v) but Parse(%q) = (%q, %v), want equal", raw, got, ok, variant, other, otherOK)
			}
		}
		if !ok {
			// A rejected tag must be the zero value, and must match nothing.
			if !got.IsZero() {
				t.Fatalf("Parse(%q) = (%q, false), want the zero Tag when ok is false", raw, got.String())
			}
			if tier := langtag.Prefer(got).Compare(got); tier != langtag.TierNone {
				t.Fatalf("Prefer(zero).Compare(zero) after Parse(%q) = %v, want %v", raw, tier, langtag.TierNone)
			}
			return
		}
		// An accepted tag is non-empty, names a language, and is a fixed point:
		// re-parsing its canonical form yields the same tag. Without this the
		// canonical form could not be used as a persistence key.
		if got.IsZero() {
			t.Fatalf("Parse(%q) = (zero, true), want a non-zero Tag when ok is true", raw)
		}
		trimmed := strings.Trim(raw, " \t\n\v\f\r")
		for i := range len(trimmed) {
			if c := trimmed[i]; !strings.ContainsRune(tagBytes, rune(c)) {
				t.Fatalf("Parse(%+q) accepted byte %#02x at %d, want only ASCII letters, digits, '-' and '_'", raw, c, i)
			}
		}
		if got.Language() == "" {
			t.Fatalf("Parse(%q).Language() = %q, want a language subtag", raw, "")
		}
		again, ok2 := langtag.Parse(got.String())
		if !ok2 {
			t.Fatalf("Parse(Parse(%q).String()) = ok=false, want ok=true (canonical form must re-parse)", raw)
		}
		if again != got {
			t.Fatalf("Parse(%q) is not idempotent: first %+v, second %+v", raw, got, again)
		}
		// A tag always matches itself exactly, at every floor.
		if tier := langtag.Prefer(got).Compare(got); tier != langtag.TierIdentical {
			t.Fatalf("Prefer(x).Compare(x) for Parse(%q) = %v, want %v", raw, tier, langtag.TierIdentical)
		}
		// A stated script is the resolved one: no table row overrides it.
		if stated := got.StatedScript(); stated != "" && got.Script() != stated {
			t.Fatalf("Parse(%q): Script() = %q, StatedScript() = %q, want them equal when a script is stated",
				raw, got.Script(), stated)
		}
		// MultiScript keys on the subtag or the macrolanguage, so a variety
		// of a multi-script macrolanguage is multi-script too.
		if base, ok := langtag.Parse(got.Language()); ok && base.MultiScript() && !got.MultiScript() {
			t.Fatalf("Parse(%q).MultiScript() = false, want true: its language %q is multi-script", raw, got.Language())
		}
		// The canonical form is a persistence key, so a non-ASCII byte in it
		// would expose a consumer's comparison to Unicode folding.
		for _, out := range []string{got.String(), got.Language(), got.Script(), got.StatedScript(), got.Region()} {
			for i := range len(out) {
				if out[i] >= 0x80 {
					t.Fatalf("Parse(%+q) produced %+q, which carries a non-ASCII byte at %d", raw, out, i)
				}
			}
		}
	})
}

// parseCorpus adds to parseSeeds the stated-subtag shapes Parse canonicalizes:
// script only, region only, both, numeric regions and legacy forms that
// gain a script (sh) or change language (mo).
var parseCorpus = []string{
	"zh", "zh-Hans", "zh-Hant", "zh-TW", "zh-Hant-TW", "zh-419", "cmn-MY",
	"sr", "sr-Cyrl", "sr-ME", "sh", "mo", "ku-IQ", "ku-Latn-IQ", "kmr",
	"pt", "pt-PT", "pt-Latn-PT", "es-419", "en-001", "en-Zzzz", "en-ZZ",
	"nb", "no", "nn", "yue-Hans", "cnr", "cnr-ME", "ber",
}

// TestStatedSubtagsCanonical pins that StatedScript and Region read the
// canonical form, so they are "" exactly when String() states no such
// subtag, and that == stays canonical equality with the new fields.
func TestStatedSubtagsCanonical(t *testing.T) {
	t.Parallel()
	tags := make([]langtag.Tag, 0, len(parseCorpus)+len(parseSeeds))
	check := func(raw string, tag langtag.Tag) {
		tags = append(tags, tag)
		script, region := statedSubtags(tag.String())
		if got := tag.StatedScript(); got != script {
			t.Errorf("Parse(%q).StatedScript() = %q, want %q from %q", raw, got, script, tag.String())
		}
		if got := tag.Region(); got != region {
			t.Errorf("Parse(%q).Region() = %q, want %q from %q", raw, got, region, tag.String())
		}
	}
	for _, raw := range parseCorpus {
		tag, ok := langtag.Parse(raw)
		if !ok {
			t.Errorf("Parse(%q) rejected a corpus entry, want it accepted", raw)
			continue
		}
		check(raw, tag)
	}
	// Seeds include inputs Parse rejects; only the accepted ones are checked.
	for _, raw := range parseSeeds {
		if tag, ok := langtag.Parse(raw); ok {
			check(raw, tag)
		}
	}
	for _, a := range tags {
		for _, b := range tags {
			if (a == b) != (a.String() == b.String()) {
				t.Errorf("(%q == %q) = %v, want canonical equality", a, b, a == b)
			}
		}
	}
}

// TestParseRegion pins Region and the canonical form per region shape, and
// that a variant or extension after the region is dropped rather than read as
// the region (Tag.regionAt owns why).
func TestParseRegion(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		raw    string
		canon  string
		region string
	}{
		"numeric region":                  {"es-419", "es-419", "419"},
		"alpha region":                    {"pt-BR", "pt-BR", "BR"},
		"script and alpha region":         {"zh-Hant-TW", "zh-Hant-TW", "TW"},
		"latin serbian in serbia":         {"sr-Latn-RS", "sr-Latn-RS", "RS"},
		"no region":                       {"sr-Latn", "sr-Latn", ""},
		"variant after region":            {"ca-ES-valencia", "ca-ES", "ES"},
		"extension after numeric":         {"es-419-u-nu-latn", "es-419", "419"},
		"private use after region":        {"en-US-x-twain", "en-US", "US"},
		"variant after script and region": {"sr-Latn-RS-ekavsk", "sr-Latn-RS", "RS"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := langtag.Parse(tc.raw)
			if !ok {
				t.Fatalf("Parse(%q) returned ok=false, want a valid tag", tc.raw)
			}
			if got.String() != tc.canon {
				t.Errorf("Parse(%q).String() = %q, want %q", tc.raw, got.String(), tc.canon)
			}
			if got.Region() != tc.region {
				t.Errorf("Parse(%q).Region() = %q, want %q", tc.raw, got.Region(), tc.region)
			}
		})
	}
}

// statedSubtags splits a canonical lang[-Script][-Region] form.
func statedSubtags(canon string) (script, region string) {
	parts := strings.Split(canon, "-")[1:]
	if len(parts) > 0 && len(parts[0]) == 4 {
		script, parts = parts[0], parts[1:]
	}
	if len(parts) > 0 {
		region = parts[0]
	}
	return script, region
}

func TestISO3(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"fr": "fra", "fr-CA": "fra", "de": "deu", "pt-BR": "por",
		"zh-Hant": "zho", "zh-Hant-HK": "zho", "sr-Latn": "srp",
		"nb": "nob", "no": "nor", "es-419": "spa", "nl-BE": "nld",
		"fil": "fil", "yue": "yue", "cnr": "cnr",
		"qaa": "", "": "",
	}
	for raw, want := range cases {
		tag, _ := langtag.Parse(raw)
		if got := tag.ISO3(); got != want {
			t.Errorf("Parse(%q).ISO3() = %q, want %q", raw, got, want)
		}
	}
}

func TestISO3MatchesXText(t *testing.T) {
	t.Parallel()
	codes := make([]string, 0, 26*26*27)
	for a := 'a'; a <= 'z'; a++ {
		for b := 'a'; b <= 'z'; b++ {
			codes = append(codes, string([]rune{a, b}))
			for c := 'a'; c <= 'z'; c++ {
				codes = append(codes, string([]rune{a, b, c}))
			}
		}
	}
	checked := 0
	for _, raw := range codes {
		tag, ok := langtag.Parse(raw)
		if !ok {
			continue
		}
		checked++
		own := tag.LanguageSubtag()
		want := own // what ISO 639-3 calls a language x/text does not know yet
		if base, err := language.ParseBase(own); err == nil {
			want = base.ISO3()
		}
		if got := tag.ISO3(); got != want {
			t.Errorf("Parse(%q).ISO3() = %q, want x/text's %q for %q", raw, got, want, own)
		}
	}
	if checked < 7000 {
		t.Errorf("checked %d subtags, want every ISO 639 code Parse accepts (over 7,000)", checked)
	}
}

// TestLanguageSubtag checks the subtag against what the registry calls the primary
// language: the first subtag of the canonical form.
func TestLanguageSubtag(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		"nob-NO": "nb", "nb": "nb", "nor": "no", "zh-yue-HK": "yue", "cmn-Hant-TW": "cmn", "kmr-Latn": "kmr", "": "",
	} {
		tag, _ := langtag.Parse(raw)
		if got := tag.LanguageSubtag(); got != want {
			t.Errorf("Parse(%q).LanguageSubtag() = %q, want %q", raw, got, want)
		}
	}
}

func TestHasKnownRegion(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]bool{
		"pt-BR": true, "es-419": true, "en-001": true, "sr-Latn-XK": true, "pt-Latn-BR": true, "en-FQ": true,
		"pt": false, "pt-Latn": false, "pt-ZZ": false, "en-AA": false,
	} {
		if got := langtag.MustParse(raw).HasKnownRegion(); got != want {
			t.Errorf("Parse(%q).HasKnownRegion() = %v, want %v", raw, got, want)
		}
	}
	if (langtag.Tag{}).HasKnownRegion() {
		t.Error("the zero Tag's HasKnownRegion() = true, want false")
	}
}

func TestWithResolvedScript(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		"en": "en-Latn", "zh-TW": "zh-Hant-TW", "zh-MY": "zh-Hans-MY", "sr": "sr-Cyrl", "sr-ME": "sr-Latn-ME",
		"sr-Latn-RS": "sr-Latn-RS", "zh-Zzzz": "zh-Zzzz", "och": "och-Seal", "xsd": "xsd-Sidt", "cnr": "cnr", "cnr-ME": "cnr-ME", "": "",
	} {
		tag, _ := langtag.Parse(raw)
		if got := tag.WithResolvedScript().String(); got != want {
			t.Errorf("Parse(%q).WithResolvedScript() = %q, want %q", raw, got, want)
		}
	}
}

// TestWithResolvedScriptKeepsTheTag checks, for every language of the pinned registry
// that Parse reads, with and without a region, that writing the script out changes
// nothing but the text: Parse reads that text as the same tag, and its language,
// script and region are the ones it had.
func TestWithResolvedScriptKeepsTheTag(t *testing.T) {
	t.Parallel()
	registry, err := cldr.ReadCopy(".", cldr.Registry)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for record := range strings.SplitSeq(string(registry), "\n%%\n") {
		sub, isLanguage := strings.CutPrefix(record, "Type: language\nSubtag: ")
		if !isLanguage {
			continue
		}
		sub, _, _ = strings.Cut(sub, "\n")
		for _, region := range []string{"", "-TW", "-ME", "-419", "-ZZ"} {
			tag, ok := langtag.Parse(sub + region)
			if !ok {
				continue
			}
			checked++
			got := tag.WithResolvedScript()
			if again, _ := langtag.Parse(got.String()); again != got {
				t.Errorf("Parse(%q).WithResolvedScript() = %q, which Parse reads as another tag", sub+region, got)
			}
			if got.Language() != tag.Language() || got.Script() != tag.Script() || got.Region() != tag.Region() ||
				got.MultiScript() != tag.MultiScript() || got.WithResolvedScript() != got {
				t.Errorf("Parse(%q).WithResolvedScript() = %q changes more than the text", sub+region, got)
			}
		}
	}
	if checked < 8000*5 {
		t.Errorf("checked %d tags, want over 8,000 languages with each region", checked)
	}
}

func TestISO1(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		"fr-CA": "fr", "pt-BR": "pt", "zh-Hant-HK": "zh", "sr-Latn": "sr",
		"nob": "nb", "no": "no", "iw": "he", "es-419": "es",
		"cmn": "", "yue": "", "fil": "", "cnr": "",
	} {
		if got := langtag.MustParse(raw).ISO1(); got != want {
			t.Errorf("Parse(%q).ISO1() = %q, want %q", raw, got, want)
		}
	}
	if got := (langtag.Tag{}).ISO1(); got != "" {
		t.Errorf("the zero Tag's ISO1() = %q, want \"\"", got)
	}
}

// TestISOCodesMatchISO6392 holds ISO1 and ISO3 to the pinned ISO 639-2 file: every
// code in it gives the alpha-2 and the alpha-3 code of the row listing the subtag
// Parse reads it as, the terminology code where a row has two, and "" for a missing
// alpha-2 code. So an alias is judged by its canonical subtag's row (tl by fil's).
func TestISOCodesMatchISO6392(t *testing.T) {
	t.Parallel()
	b, err := cldr.ReadCopy(".", cldr.ISO6392)
	if err != nil {
		t.Fatal(err)
	}
	var rows [][]string
	listed := map[string][]string{}
	for line := range strings.Lines(strings.TrimPrefix(string(b), "\ufeff")) {
		row := strings.Split(strings.TrimRight(line, "\r\n"), "|")
		if len(row) != 5 {
			t.Fatalf("ISO 639-2 row %q has %d fields, want 5", line, len(row))
		}
		rows = append(rows, row)
		for _, c := range row[:3] {
			if c != "" {
				listed[c] = row
			}
		}
	}
	refused := []string{"mis", "mul", "qaa-qtz", "und", "zxx"}
	for _, row := range rows {
		for _, raw := range row[:3] {
			if raw == "" {
				continue
			}
			tag, ok := langtag.Parse(raw)
			if !ok {
				if !slices.Contains(refused, raw) {
					t.Errorf("Parse(%q) refused the ISO 639-2 code for %s", raw, row[3])
				}
				continue
			}
			own, found := listed[tag.LanguageSubtag()]
			if !found {
				t.Errorf("Parse(%q) = %q, a subtag the file does not list", raw, tag)
				continue
			}
			if got := tag.ISO1(); got != own[2] {
				t.Errorf("Parse(%q).ISO1() = %q, want %q from the file (%s)", raw, got, own[2], own[3])
			}
			if got, want := tag.ISO3(), cmp.Or(own[1], own[0]); got != want {
				t.Errorf("Parse(%q).ISO3() = %q, want %q from the file (%s)", raw, got, want, own[3])
			}
			// tl is the one code CLDR gives to another row's language, fil.
			if raw == row[2] && raw != "tl" && own[2] != raw {
				t.Errorf("Parse(%q) = %q, the language of another row (%s)", raw, tag, own[3])
			}
		}
	}
}
