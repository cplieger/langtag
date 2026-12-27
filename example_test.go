package langtag_test

import (
	"fmt"

	"github.com/cplieger/langtag/v3"
)

// One language spelled two ways is one language.
func ExampleParse() {
	for _, raw := range []string{"ger", "deu", "de", "nob", "nor"} {
		tag, _ := langtag.Parse(raw)
		fmt.Printf("%-4s -> tag %-3s language %s\n", raw, tag, tag.Language())
	}
	// Output:
	// ger  -> tag de  language de
	// deu  -> tag de  language de
	// de   -> tag de  language de
	// nob  -> tag nb  language no
	// nor  -> tag no  language no
}

// LanguageSubtag keeps the languages apart that Language folds into one.
func ExampleTag_LanguageSubtag() {
	for _, raw := range []string{"nob-NO", "nor", "cmn-Hant", "zh"} {
		tag := langtag.MustParse(raw)
		fmt.Printf("%-8s -> %-3s of %s\n", raw, tag.LanguageSubtag(), tag.Language())
	}
	// Output:
	// nob-NO   -> nb  of no
	// nor      -> no  of no
	// cmn-Hant -> cmn of zh
	// zh       -> zh  of zh
}

// WithResolvedScript writes the likely script out, so that a stored key keeps its
// meaning.
func ExampleTag_WithResolvedScript() {
	for _, raw := range []string{"en", "zh-TW", "sr-Latn-RS", "cnr"} {
		fmt.Printf("%-10s -> %s\n", raw, langtag.MustParse(raw).WithResolvedScript())
	}
	// Output:
	// en         -> en-Latn
	// zh-TW      -> zh-Hant-TW
	// sr-Latn-RS -> sr-Latn-RS
	// cnr        -> cnr
}

// HasKnownRegion tells a country from a placeholder.
func ExampleTag_HasKnownRegion() {
	for _, raw := range []string{"pt-BR", "es-419", "pt", "pt-ZZ"} {
		fmt.Printf("%-6s -> %v\n", raw, langtag.MustParse(raw).HasKnownRegion())
	}
	// Output:
	// pt-BR  -> true
	// es-419 -> true
	// pt     -> false
	// pt-ZZ  -> false
}

// ISO3 names the tag's own language in three letters, for an API keyed on
// ISO 639-3 codes.
func ExampleTag_ISO3() {
	for _, raw := range []string{"fr-CA", "pt-BR", "nb", "no", "yue"} {
		fmt.Printf("%-5s -> %s\n", raw, langtag.MustParse(raw).ISO3())
	}
	// Output:
	// fr-CA -> fra
	// pt-BR -> por
	// nb    -> nob
	// no    -> nor
	// yue   -> yue
}

// ISO1 names the tag's own language in two letters, for an API keyed on
// ISO 639-1 codes, and is empty for a language that has none.
func ExampleTag_ISO1() {
	for _, raw := range []string{"fr-CA", "fra", "nob", "yue"} {
		fmt.Printf("%-5s -> %q\n", raw, langtag.MustParse(raw).ISO1())
	}
	// Output:
	// fr-CA -> "fr"
	// fra   -> "fr"
	// nob   -> "nb"
	// yue   -> ""
}

// Compare grades the distance rather than answering yes or no.
func ExamplePreference_Compare() {
	p := langtag.Prefer(langtag.MustParse("nob"))
	for _, raw := range []string{"nob", "nor", "nn", "sv"} {
		have := langtag.MustParse(raw)
		fmt.Printf("a viewer wanting nob, offered %-4s: %s\n", raw, p.Compare(have))
	}
	// Output:
	// a viewer wanting nob, offered nob : identical
	// a viewer wanting nob, offered nor : same-language
	// a viewer wanting nob, offered nn  : intelligible
	// a viewer wanting nob, offered sv  : none
}

// Cross-language relationships are directed, because shared literacy usually
// runs one way: Catalan readers read Spanish, and Spanish readers do not read
// Catalan. The Preference carries the direction: whoever was named in Prefer
// is the one doing the choosing.
func ExamplePreference_Compare_directed() {
	ca, es := langtag.MustParse("ca"), langtag.MustParse("es")
	fmt.Println("wanting ca, offered es:", langtag.Prefer(ca).Compare(es))
	fmt.Println("wanting es, offered ca:", langtag.Prefer(es).Compare(ca))
	// Output:
	// wanting ca, offered es: shared-literacy
	// wanting es, offered ca: none
}

// Best selects from a caller's own type and returns every candidate at the
// closest tier, leaving the final choice to whatever the caller ranks by.
func ExamplePreference_Best() {
	type subtitle struct {
		file  string
		codec string
		lang  langtag.Tag
	}
	available := []subtitle{
		{"ep2.eng.srt", "srt", langtag.MustParse("eng")},
		{"ep2.nor.ass", "ass", langtag.MustParse("nor")},
		{"ep2.nor.srt", "srt", langtag.MustParse("nor")},
		{"ep2.swe.srt", "srt", langtag.MustParse("swe")},
	}
	want := langtag.Prefer(langtag.MustParse("nob")) // the viewer chose Bokmål on episode 1

	matches, tier, ok := want.Best(available,
		func(s subtitle) langtag.Tag { return s.lang },
		langtag.TierSameLanguage)
	if !ok {
		fmt.Println("no usable subtitle")
		return
	}
	fmt.Printf("matched at tier %s:\n", tier)
	for _, m := range matches {
		fmt.Printf("  %s (%s)\n", m.file, m.codec)
	}
	// Output:
	// matched at tier same-language:
	//   ep2.nor.ass (ass)
	//   ep2.nor.srt (srt)
}

// A floor keeps a caller from reaching further than it intends.
func ExamplePreference_Match() {
	p := langtag.Prefer(langtag.MustParse("zh-Hans"))
	have := langtag.MustParse("zh-Hant")
	fmt.Println("at same-language:", p.Match(have, langtag.TierSameLanguage))
	fmt.Println("at other-script: ", p.Match(have, langtag.TierOtherScript))
	// Output:
	// at same-language: false
	// at other-script:  true
}

// Reason explains a cross-language substitution, so a surprised user can be
// told why.
func ExamplePreference_Reason() {
	reason, ok := langtag.Prefer(langtag.MustParse("nb")).Reason(langtag.MustParse("da"))
	fmt.Println(ok)
	fmt.Println(reason)
	// Output:
	// true
	// Written Bokmål derives from Danish and the two remain close on the page. This is a written-language claim only; the spoken languages are much further apart.
}

// A deployment that disagrees with a shipped judgment replaces the table
// instead of forking the package. Passing nil disables both cross-language tiers.
func ExampleWithFallbacks() {
	strict := langtag.WithFallbacks(nil)
	nb, nn := langtag.MustParse("nb"), langtag.MustParse("nn")
	fmt.Println("built-in:", langtag.Prefer(nb).Compare(nn))
	fmt.Println("no table:", strict.Prefer(nb).Compare(nn))
	// Output:
	// built-in: intelligible
	// no table: none
}
