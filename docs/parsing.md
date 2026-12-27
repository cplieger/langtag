# Parsing language tags

This page covers what `Parse` accepts, how it canonicalizes a tag and what it rejects, for a developer who feeds it identifiers from media files, transcoders or third-party APIs.

## What Parse accepts

`Parse` accepts ISO 639-1, ISO 639-2 in its bibliographic or terminological form, ISO 639-3 and BCP 47 tags. It ignores ASCII letter case and accepts `_` as a separator wherever `-` may stand. It returns `ok == false` instead of an error, because the only recovery from a malformed tag is to ignore it.

`Parse` refuses input longer than 255 bytes, counted before trimming, and never reads past the count. [RFC 5646 §4.4.1](https://www.rfc-editor.org/rfc/rfc5646#section-4.4.1) sets no maximum, and extensions and private use make well-formed tags longer, so the cap sits at the top of the 64 to 255 range. Input over 255 bytes returns at once. For shorter input the cap bounds tokenizing, the duplicate checks and prefix matching, and `x/text` receives at most the 11-byte core, so the cap bounds work rather than judging validity. An over-cap input is refused whole, never cut short.

`Parse` trims the six ASCII whitespace bytes from both ends: tab, line feed, vertical tab, form feed, carriage return and space. Any other byte that is not an ASCII letter, digit, `-` or `_` refuses the input, non-ASCII spaces such as U+00A0 included.

`Valid` gives the same answer as a bool. Use it to check configuration when it loads, so a typo fails at startup.

`MustParse` panics on input that names no language, and its message quotes the input and says why. Over the cap it gives only the input's length, so the raw bytes are not copied into the panic. When the byte scan or the grammar refuses, it also names the subtag or byte and its offset in the input. It belongs in package-level tables and tests, never on a path that handles input.

## ASCII only

[RFC 5646 §2.1](https://www.rfc-editor.org/rfc/rfc5646#section-2.1) defines every subtag as ASCII letters and digits. `Parse` accepts only those and folds letter case with ASCII arithmetic, never with a Unicode fold. That has two effects you can rely on:

- `Parse` gives the same answers when the Go toolchain moves to a new Unicode version. Its accept set and every canonical form measured byte-identical on Unicode 15 and 17, while `strings.EqualFold` changed its answer for three rune pairs.
- A rune that a Unicode fold maps onto ASCII cannot pose as a subtag. `İd` is not Indonesian and `ſk` is not Slovak, though a Unicode-aware comparison calls both equal to the real code.

## Canonicalization

`Parse` maps the code systems that spell one language several ways onto one BCP 47 tag:

| Input | Canonical | Language |
| --- | --- | --- |
| `ger`, `deu`, `de` | `de` | `de` |
| `chi`, `zho`, `zh` | `zh` | `zh` |
| `iw` | `he` | `he` |
| `nor`, `no` | `no` | `no` |
| `nob`, `nb` | `nb` | `no` |
| `cmn` | `cmn` | `zh` |

`Tag.Language` reports the primary subtag after macrolanguage folding. A macrolanguage is an umbrella code, such as `no` for Norwegian, and folding maps its dominant variety onto it. So `nob` and `nor` share the language `no` while keeping distinct tags. Use `Language` as the key for a cache or a learned-preference map, because it does not split across spellings.

Only the dominant variety folds. `nob` folds onto `no` and `cmn` onto `zh`, while `nno` for Nynorsk and `yue` for Cantonese keep their own language.

`Tag.Script` reports the ISO 15924 script. When a tag states none, it reports the likely script that [CLDR](https://cldr.unicode.org), the Unicode Consortium's shared locale data, gives the language in that region, so a bare `zh` compares as `zh-Hans`, `zh-TW` as `zh-Hant` and a bare `sr` as `sr-Cyrl`. A language CLDR gives no script, such as `cnr`, reports `Zzzz`, the code for an unknown script. The answer comes from a table generated from a pinned CLDR release, never from `x/text`, as [Data sources](data-sources.md) describes.

`Tag.StatedScript` and `Tag.Region` report the script and region subtags the canonical form states, and the empty string when it states none. `Tag.MultiScript` reports whether CLDR writes the language in a script that varies by region, as it does for Chinese, Serbian and Kurdish.

`Tag.LanguageSubtag` reports the language as the canonical form names it, before macrolanguage folding: `nb` for `nob-NO`, where `Tag.Language` is `no`. `Tag.HasKnownRegion` reports whether the tag states a region and not a placeholder, so it is false for `pt` and for `pt-ZZ`.

`Tag.WithResolvedScript` returns the tag with the script `Tag.Script` reports written out: `en-Latn` for `en` and `zh-Hant-TW` for `zh-TW`. A stored key in that form keeps its meaning when a later CLDR release gives the language another likely script. A tag comes back unchanged if it states a script or if its script is unknown. The result is another tag, so use it as the key and keep the original for matching: `sr` covers `sr-Latn`, and `sr-Cyrl` does not.

`Tag.ISO3` reports the ISO 639-3 code of the tag's own language subtag, before macrolanguage folding: `fra` for `fr-CA`, `nob` for `nb` and `nor` for `no`. Use it for an API that keys on three-letter codes. An ISO 639-2 collection code, such as `ber` for the Berber languages, has no ISO 639-3 code and comes back as it is. `Tag.ISO1` reports the same subtag when it has two letters, `fr` for `fr-CA` and `fra`. `Parse` writes a language that has an ISO 639-1 code in that code, so use `ISO1` for an API that keys on two-letter codes. Both are empty for the zero `Tag`, and `ISO1` is empty for a three-letter subtag, such as `cmn` or `yue`.

## Grammar

`Parse` checks the whole input against the language-tag grammar of [RFC 5646 §2.1](https://www.rfc-editor.org/rfc/rfc5646#section-2.1) before it hands anything to `x/text`, and refuses an input with any subtag that fits no production at its position. It keeps the language, extlang, script and region subtags, and syntax-checks then drops every variant, extension and private-use subtag, registered or not.

`x/text` canonicalizes the kept language and region, and validates the script on its own, apart from the newer languages and scripts [below](#aliases). `Parse` itself checks the structure of the rest, the Prefixes of registered variants, and builds the canonical form. A variant can change the language only through one of the aliases below (`hy-arevmda` is `hyw`), which apply before the variants are dropped. The canonical form is built from the kept subtags only, so it survives a round trip and works as a stored key.

A stated script never travels to `x/text` inside a tag. Its compact core packs a script id into eight bits ([`GetCompactCore`](https://go.googlesource.com/text/+/refs/tags/v0.44.0/internal/language/compact.go)), so a script id above 255 loses its top bit into the language field. `language.Parse("emi-Zmth")` answers `en` and `language.Parse("sv-Zmth")` answers `sw`. `language.Parse("ozm-Zzzz")` answers `pa-Arab`, which states a script the input never named.

`Parse` therefore carries the language, the stated script and the region as separate values through the prefix check, the aliases and the canonical form. `emi-Zmth`, `sv-Zmth`, `ssy-Zmth` and `ozm-Zzzz` keep their language and their script.

| Part | Accepted | Refused |
| --- | --- | --- |
| Language | 2 or 3 letters | 4 letters, 5 to 8 letters, digits |
| Extlang | 3 letters after the language the registry names as its Prefix, through any ISO 639-2 spelling of it (`zho-yue`) | an extlang after another language (`en-yue`), a second extlang |
| Script, region | 4 letters; 2 letters or 3 digits | a second script or region, either after a variant |
| Variant | 5 to 8 letters and digits, or a digit then 3 | a repeated variant; a registered variant none of whose registered Prefixes matches the tag (`en-heploc`, `ja-hepburn`, `fr-1996`) |
| Extension | a singleton then subtags of 2 to 8; `-u-` per [RFC 6067](https://www.rfc-editor.org/rfc/rfc6067); `-t-` per [RFC 6497](https://www.rfc-editor.org/rfc/rfc6497), its source a 2- or 3-letter language, an optional script and region, and unique variants, each checked for shape and free to keep a deprecated spelling (`en-t-iw-m0-ungegn` gives `en`) | a singleton used twice; a `-u-` key used twice (RFC 6067 §2.1), and a `-u-` key with no type, which RFC 6067 allows and langtag refuses; a `-t-` field with no subtags, or used twice; a `-t-` source that is a grandfathered tag (`en-t-en-GB-oed`, `en-t-no-bok`), or has an extlang, a repeated variant or a grandfathered tag's final subtag (`en-t-zh-hakka`); an `m0` digit subtag that is not a date `YYYY`, `YYYYMM` or `YYYYMMDD` ending the field after a mechanism |
| Private use | `-x-` then subtags of 1 to 8, to the end | `x-…` alone, which names no language |

A registered variant passes when one of its Prefixes matches the canonical language, script, region and earlier variants, read as [RFC 4647](https://www.rfc-editor.org/rfc/rfc4647#section-3.3.2) extended filtering does, so `sl-IT-rozaj` meets the Prefix `sl`. An extlang-form language also meets a Prefix through its own Prefix, so `cmn-Latn-pinyin` meets `zh-Latn`. `sgn` with a region the registry names a sign language for meets a Prefix as that sign language with no region, so `sgn-US-blasl` meets `ase` and gives `ase`.

The registry's grandfathered tags are matched whole, letter case folded. The 17 irregular tags, such as `i-klingon` and `sgn-BE-FR`, are recognised only as the whole input. Of the 9 regular tags, `zh-min`, `no-bok` and `no-nyn` are recognised only whole.

`zh-min-nan` may lead a script, region, variants and extensions. `art-lojban`, `cel-gaulish`, `zh-guoyu`, `zh-hakka` and `zh-xiang` may lead only variants, extensions and private use. `i-default` is refused, because it marks a default for negotiation and names no language. `i-enochian` is refused too: the registry gives it no Preferred-Value, so it names no language `x/text` knows.

## Aliases

After `x/text` canonicalizes the kept core, `Parse` applies three kinds of alias, generated from pinned data as [Data sources](data-sources.md#language-subtag-registry) describes:

- The registry's 19 redundant `sgn-XX` tags, whose region names one sign language: `sgn-US` is `ase` and `sgn-GB` is `bfi`. A stated script is kept (`sgn-Latn-US` is `ase-Latn`). The region is read after `x/text` canonicalizes it, so any region spelling it folds onto one of the 19 takes the alias too: `sgn-UK` and `sgn-826` are `bfi`, `sgn-DD` is `gsg` and `sgn-FX` is `fsl`.
- CLDR's language-changing variant aliases from `supplementalMetadata.xml`: `hy-arevmda` is `hyw` and `nor-bokmal` is `nb`, keeping the script and region. When an input carries two of these variants, the first one written decides, so `no-bokmal-nynorsk` is `nb` and `no-nynorsk-bokmal` is `nn`.
- CLDR's `aaland` region alias: `sv-aaland` is `sv-AX`, while a region the input states wins, so `sv-FI-aaland` is `sv-FI`.

Before those aliases, `Parse` applies three rules from the pinned registry, which `x/text`'s older data misses for some inputs:

- A language subtag the registry deprecates with a Preferred-Value is that value ([RFC 5646 §4.5](https://www.rfc-editor.org/rfc/rfc5646#section-4.5)). `bh` and `bih` are `bih`, `dek` is `sqm`, `mrd` is `mgp`, `nte` is `eko`, `shl` is `mrh` and `yol` is `enm`, each keeping a stated script and region. `Tag.Language` of `bih` is `bho`, the language CLDR folds both codes onto.
- Any other language or script the registry has entered since 16 October 2023 is read from langtag's own list, such as `hnm`, Hainanese, and `Seal`, Small Seal Script. After its Prefix a new language reads as itself, so `zh-hnm` is `hnm`. `Tag.Language` of `cls`, Classical Sanskrit, is `sa`, since CLDR folds it into Sanskrit. The others stand alone, so `hnm` and `zh` are two languages, as `yue` and `zh` are.
- `Parse` keeps no region the input does not state. `x/text` reads `mo` and `mol` as `ro-MD`. The registry's Preferred-Value for `mo` is `ro`, and CLDR 49 maps both `mo` and `mol` to `ro`, so both are `ro`. `mo-MD` stays `ro-MD`. The two exceptions are the region the `aaland` alias names (`mo-aaland` is `ro-AX`) and the region of an irregular grandfathered tag's Preferred-Value (`en-GB-oed` is `en-GB`).

No other CLDR alias is applied, except CLDR's one script alias, `Qaai` to `Zinh`, which `Parse` applies to a stated script itself (`en-Qaai` is `en-Zinh`). An irregular grandfathered tag takes the registry's Preferred-Value through `x/text`, where the registry gives it one. A regular one takes its Preferred-Value from the registry table, or for `zh-min` and `cel-gaulish`, which the registry leaves without one, the language CLDR gives them (`nan` and `xtg`).

The registry gives `i-mingo` no Preferred-Value, so it specifies no identity for it. `x/text` answers `see-x-i-mingo`, and `Parse` drops the private-use subtags, so `i-mingo` and `see` share one stored key. That identity is langtag's own, not the registry's.

## What Parse rejects

`Parse` returns `ok == false` and the zero `Tag` for these inputs:

- the empty string, or ASCII whitespace alone
- input over 255 bytes, or holding a byte other than an ASCII letter, digit, `-` or `_`
- input the grammar above refuses
- the placeholder subtags that name no language, which are `und`, `zxx`, `mul` and `mis`
- private-use subtags, `qaa` through `qtz`
- a language, script or region subtag that neither `x/text`'s copy of the IANA Language Subtag Registry nor langtag's list of newer ones holds

## The zero Tag

The zero `Tag` matches nothing at any tier, including another zero `Tag`. Two tracks both labelled undetermined are not known to share a language.
