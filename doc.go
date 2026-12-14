// Package langtag answers whether one language track may stand in for the one
// that was asked for, and how far that substitution is.
//
// [Parse] canonicalizes ISO 639-1, 639-2 (both variants), 639-3 and BCP 47
// tags onto one BCP 47 form, so "nob" and "nor", or "ger" and "deu", compare.
// [Preference.Compare] grades a candidate as a [Tier]: tiers 0-3 come from
// standards data, [TierIntelligible] and [TierSharedLiteracy] are curated, and
// a caller's floor decides what matches. Relationships are directed; [Prefer]
// names the language the person chose.
//
// Shared literacy (Tamil readers reading English) lives at
// [TierSharedLiteracy] alone. Every cross-language entry is about reading, so
// audio matching should stop at [TierOtherScript]. There is no collation,
// formatting or content negotiation. Package names gives English names only;
// golang.org/x/text/language/display names tags in other languages.
package langtag

// The generated tables are published from here rather than from the files
// they write, because go generate finds a directive by scanning source and
// publication replaces each generated file whole.
//go:generate go -C internal/gen run ./likely
//go:generate go -C internal/gen run ./containment
//go:generate go -C internal/gen run ./registry
