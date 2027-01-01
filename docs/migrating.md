# Migrating

Each section names one change, newest first, and what to do about it. The input changes are written for a developer whose database, cache or preference map is keyed on `Tag.String()` or `Tag.Language()`.

To list the steps between the version you pin and the one you are moving to, run `git diff <old tag>..<new tag> -- docs/migrating.md`.

## The module has a new name

langtag has moved to the organisation escarcelle, and its module is `go.escarcelle.dev/langtag` now. Its versions begin again at v1.0.0, so no `/v3` stands behind the name. The list of names is `go.escarcelle.dev/langtag/names`.

- **Replace `github.com/cplieger/langtag/v3` with `go.escarcelle.dev/langtag`** in every import, run `go get go.escarcelle.dev/langtag@latest` and then `go mod tidy`. From the newest version under the old name, nothing else in your code changes. From an older one, follow the sections below as well.
- **Change all imports of one program at once.** To Go the two names are two modules, so a value of one has another type than a value of the other.

## `Parse` reads 16 more languages and 13 more scripts

`Parse` refused 16 languages and 13 scripts that entered IANA's registry after `x/text`'s copy of it was made. It now reads them:

- the languages `cls`, `dyl`, `hnm`, `isv`, `lfb`, `luh`, `oak`, `olb`, `osd`, `rrm`, `scz`, `sjc`, `tvg`, `vsn`, `ynb` and `zhk`, also after their Prefix, as in `zh-hnm`
- the scripts `Berf`, `Chis`, `Gara`, `Gukh`, `Hntl`, `Krai`, `Onao`, `Seal`, `Sidt`, `Tayo`, `Todr`, `Tols` and `Tutg`

What `Parse` read before gives the same tag. `Tag.WithResolvedScript` writes the script out for `och` and `xsd`, with and without a region, which it returned unchanged.

Steps:

1. If your app keeps the raw text of a tag `Parse` refuses, as a key for example, look for one of these. It now has a tag. `hnm` and `zh-hnm` are both `hnm`, and `cls` shares its `Tag.Language`, `sa`, with Sanskrit, so put the entries together that now have one key.
2. If your app stores keys made with `Tag.WithResolvedScript`, write the keys that begin with `och` or `xsd` and state no script anew: `och` is `och-Seal`, `och-CN` is `och-Seal-CN` and `xsd` is `xsd-Sidt`.
3. If your app shows the name of a language, show `Tag.String` when `names.English` answers `false`, as it does for the new ones.

## `ParseTier` refuses a blank inside a name

`ParseTier` dropped every space and tab, so it read `iden tical` as `identical`. It now drops them only around the name. It reads upper case and `same_language` as before.

Steps:

1. If your app takes a tier from its settings, look for a value with a blank inside it, such as `same - language`, and write it as `same-language`. `ParseTier` now returns `false` for it, so your app does what it does for any unknown value. If it falls back to a wider tier, tracks match that did not match before, so write `identical` to keep exact matching.

## `ValidateFallbacks` reports an entry that can never match

langtag looks an entry up by the name `Tag.Language` returns. An entry that writes a language in another way, such as `nob` for `no` or `zh-Hant` for `zh`, was accepted and never matched. `ValidateFallbacks` now reports it with the name `Tag.Language` returns, and `WithFallbacks` drops it.

Steps:

1. Call `ValidateFallbacks` on your own table. langtag has never applied an entry reported this way, so remove the entry if you do not miss it.
2. To make the entry work, write the reported name and call `ValidateFallbacks` again, because it reports one side of an entry at a time. A side that names no language has no such name. Check first that you mean the whole language: `zh` covers every Chinese track, where `zh-Hant` named Traditional Chinese alone.

## `names.English` writes square brackets inside brackets

The English name of a tag for Myanmar was "English (Myanmar (Burma))". It is now "English (Myanmar [Burma])", as Unicode's rule for nested brackets asks. The Cocos (Keeling) Islands are the only other region whose name changes.

Steps:

1. If you store or compare such names, store the tag instead, or write the stored names anew.

## langtag supports Linux only

langtag is built and tested for Linux only, as are its maintainer's other libraries. The table generator's publisher and two tests drop the branches they kept for Windows. The public API and its results are unchanged.

Steps:

1. Build your app for Linux.

## `Parse` follows the registry's Preferred-Value and adds no region

`Parse` answers the IANA registry's Preferred-Value for a language subtag the registry deprecates, and keeps no region the input does not state. These inputs change, with any stated script or region kept:

| Input | Before | After |
| --- | --- | --- |
| `bh`, `bih` | `bh`, `ISO1` `bh` | `bih`, `ISO1` empty, `Language` stays `bho` |
| `dek` | `dek`, `Script` `Zzzz` | `sqm`, `Script` `Latn` |
| `mrd` | `mrd`, `Script` `Zzzz` | `mgp`, `Script` `Deva` |
| `nte` | `nte`, `Script` `Zzzz` | `eko`, `Script` `Latn` |
| `shl` | `shl`, `Script` `Zzzz` | `mrh`, `Script` `Latn` |
| `yol` | `yol`, `Script` `Zzzz`, no English name | `enm`, `Script` `Latn`, "Middle English" |
| `mo`, `mol` | `ro-MD`, `Region` `MD`, "Romanian (Moldova)" | `ro`, no region, "Romanian" |

`Tag.Language` changes for `dek`, `mrd`, `nte`, `shl` and `yol` to the new subtag, and stays `ro` for `mo`. `Compare` follows: `dek` and `sqm` were `TierNone` and are now `TierIdentical`, and `mo` and `ro` were `TierSameLanguage` and are now `TierIdentical`. `names.FromName("Bihari languages")` gives `bih`. No API changes.

### What to do

- A store keyed on `Tag.String()` that refuses a key that is not canonical: a key holding `bh`, `dek`, `mrd`, `nte`, `shl` or `yol`, alone or with a script or region, no longer parses to itself. Raise the store's format version in the same change as the langtag bump, so it resets the keyed data on first open instead of reading those keys as corrupt. Keep a copy of the old file if your store does not make one.
- Do not rewrite such keys in place: a `dek` key and an `sqm` key would collide.
- Configuration or input that names one of those six codes, alone or with a script or region: write the new spelling, such as `sqm-CM` for `dek-CM`.
- A preference map keyed on `Tag.Language()`: an entry under `dek`, `mrd`, `nte`, `shl` or `yol` is no longer that language's key. A lookup that also tries the code as the source sent it still finds the entry for that spelling, and another spelling misses it until the preference is learned again. When both keys hold an entry, keep the one under the new key.
- A key under `ro-MD` still parses to itself. A source that sends `mo` or `mol` now reads `ro`.

## `Fallback.Both` is removed

An entry's `Kind` alone decides its direction: an `Intelligible` entry applies both ways and a `SharedLiteracy` entry one way.

- Delete `Both:` from every `Fallback` literal you write.
- An entry whose `Both` disagreed with its `Kind` was dropped before, and `ValidateFallbacks` reported it. It now applies by its `Kind`, so check any such entry before upgrading: an `Intelligible` entry without `Both: true` now runs both ways, and a `SharedLiteracy` entry with `Both: true` now runs one way.

## `Parse` checks the whole tag against RFC 5646

`Parse` now checks its whole input against the RFC 5646 grammar before `x/text` sees it, caps its input and maps the tags that `x/text` read as the wrong language. [Parsing language tags](parsing.md) describes the new rules.

### What to do

Re-derive every stored key from the source tag it was parsed from: the tag in the media file, or the value Plex or a provider sent. Never re-derive a key by re-parsing the stored key. A stored key is `lang[-Script][-Region]`. Most stored keys parse to themselves under this release even when their source no longer does: `en-USA` was stored as `usa`, which still parses as `usa`, though `en-USA` is now refused. Only a rebuild from the source finds those rows.

A source that is now refused gives no key. Treat it as a track with no known language, as `Parse` did for any refused input before.

### Input limits

- **Byte cap.** Input over 255 bytes, counted before trimming, is refused whole. It was parsed at any length before.
- **ASCII-only trim.** Only the six ASCII whitespace bytes are trimmed: tab, line feed, vertical tab, form feed, carriage return and space. A non-ASCII space at either end, such as U+00A0 or U+3000, was trimmed before and now refuses the input: `"\u00a0en"` and `"en\u3000"` gave `en` and are refused. Any other byte outside ASCII letters, digits, `-` and `_` refuses too: `"i-ami\x00"` gave `ami`.

### Changed classes

Every old and new value below was produced by running the v3.2.0 and the new `Parse` at `golang.org/x/text` v0.44.0 over the same 65,701 inputs. The input list covers these axes:

- every test input, fuzz seed and spoof pair of both versions;
- every 2- and 3-letter code, and `sgn` with every registry script and every region;
- every registry extlang, variant, grandfathered and redundant tag in their decorated forms;
- every CLDR variant alias;
- a cross of `-t-` sources, fields and `m0` digit subtags with and without a source, and every grandfathered tag as a `-t-` source;
- every pair of a 2- or 3-letter code and a registry script whose script `x/text`'s own `Parse` does not answer, with `-US` as its control;
- every one of those pairs with each registry region that loses the stated script as well;
- every key or grammar core either `Parse` produced.

The registry's private-use ranges are expanded rather than skipped, so `Qaaa` through `Qabx`, `QM` through `QZ` and `XA` through `XZ` are inputs too. 20,447 inputs change. Each belongs to exactly one of 27 classes, and the rows column counts them. The result column lists every outcome that class's rows reach, separated by semicolons, so a class whose rows end differently lists each of their endings. Every count on this page comes from running the two versions side by side over these inputs and the alias family below.

| Class | Example input | Old | New | Rows | Result for stored keys |
| --- | --- | --- | --- | --- | --- |
| `sgn` with a region that canonicalizes onto a registered sign-language region | `"sgn-DD"` | `sgn-DE` | `gsg` | 10175 | source joins an existing key: merge; stored key changes, lands on an existing key; classification: merge (one language) |
| 3 ALPHA after a primary that is not its registered prefix (extlang mis-parse) | `"de-DEU"` | `de` | refused | 6873 | old key held more than one identity; source now refused; stored key stable, source moved |
| Stated script x/text's compact core cannot carry | `"en-Zmth"` | `en` | `en-Zmth` | 2160 | old key held more than one identity; source moves to a key the old Parse did not produce; stored key stable, source moved |
| Registered variant whose prefixes do not precede it | `"fr-1996"` | `fr` | refused | 316 | old key held more than one identity; source now refused; stored key stable, source moved |
| 3 ALPHA after `zh-min-nan` | `"zh-min-nan-yue"` | `yue` | refused | 253 | old key held more than one identity; source now refused; stored key stable, source moved |
| `-t-` `m0` digit subtag that is not a final date | `"en-t-m0-123"` | `en` | refused | 225 | old key held more than one identity; source now refused; stored key stable, source moved |
| Variant repeated | `"de-1996-1996"` | `de` | refused | 112 | old key held more than one identity; source now refused; stored key stable, source moved |
| `-t-` extension x/text refuses | `"en-t-zz"` | refused | `en` | 57 | new key, no old key (joins an existing key) |
| `-t-` source tag not canonical | `"en-t-zh-cmn"` | `en` | refused | 57 | old key held more than one identity; source now refused; stored key stable, source moved |
| Registered variant x/text does not know, after its prefix | `"ase-blasl"` | refused | `ase` | 54 | new key, no old key (joins an existing key) |
| Byte outside ASCII letters, digits, `-` and `_` (Unicode space at the ends and NUL included) | `"\u00a0en"` | `en` | refused | 46 | old key held more than one identity; source now refused; stored key stable, source moved |
| Variant-tailed regular tag with variants, extensions or private use | `"zh-hakka-x-foo"` | refused | `hak` | 31 | new key, no old key (joins an existing key) |
| Variant with a CLDR language-changing alias | `"aa-saaho"` | refused | `ssy` | 22 | new key, no old key (joins an existing key); new key, no old key (joins no existing key); old key held more than one identity; source joins an existing key: merge; stored key stable, source moved |
| Two identity aliases composed | `"sgn-US-aaland"` | refused | `ase` | 17 | new key, no old key (joins an existing key) |
| Unregistered well-formed variant | `"en-1234"` | refused | `en` | 11 | new key, no old key (joins an existing key) |
| Variant with a CLDR region alias | `"sv-aaland"` | refused | `sv-AX` | 7 | new key, no old key (joins an existing key) |
| `-u-` key with no type | `"en-u-ca"` | `en` | refused | 6 | old key held more than one identity; source now refused; stored key stable, source moved |
| Over the cap | `"en-US-x-abcdefgh-abcdefgh-abcdefgh-abcd… (256 bytes)` | `en-US` | refused | 5 | old key held more than one identity; source now refused; stored key stable, source moved |
| `i-default` | `"I_DEFAULT"` | `en` | refused | 4 | old key held more than one identity; source now refused; stored key stable, source moved |
| Singleton repeated | `"en-a-bbb-a-ccc"` | `en` | refused | 4 | old key held more than one identity; source now refused; stored key stable, source moved |
| Registered variant whose prefix is the sign language an `sgn` region names | `"sgn-US-blasl"` | refused | `ase` | 4 | new key, no old key (joins an existing key) |
| `-t-` field empty, repeated or not ALPHA DIGIT | `"en-t-h0"` | `en` | refused | 3 | old key held more than one identity; source now refused; stored key stable, source moved |
| 3 ALPHA after a script | `"en-Latn-USA"` | `en-Latn-US` | refused | 1 | old key held more than one identity; source now refused; stored key stable, source moved |
| Second extlang | `"zh-yue-yue"` | `yue` | refused | 1 | old key held more than one identity; source now refused; stored key stable, source moved |
| `-u-` key repeated | `"en-u-ca-gregory-ca-gregory"` | `en` | refused | 1 | old key held more than one identity; source now refused; stored key stable, source moved |
| More than eight registered variants out of x/text's index order | `"en-basiceng-boont-cornu-emodeng-oxendic… (71 bytes)` | refused | `en` | 1 | new key, no old key (joins an existing key) |
| `-t-` source variant repeated | `"en-t-de-1996-1996"` | `en` | refused | 1 | old key held more than one identity; source now refused; stored key stable, source moved |

`ja-hepburn` may be common in media files: it gave `ja` and is refused, because `hepburn`'s Prefix is `ja-Latn`. `ja-Latn-hepburn` still gives `ja-Latn`. Six more registered variants after none of their Prefixes are refused the same way, each shown with the key it used to give:

| Source | Old key | Why it is refused | A prefixed spelling that is still accepted |
| --- | --- | --- | --- |
| `es-valencia` | `es` | `valencia`'s Prefix is `ca` | `ca-valencia` gives `ca` |
| `zh-pinyin` | `zh` | `pinyin`'s Prefixes are `zh-Latn` and `bo-Latn` | `zh-Latn-pinyin` gives `zh-Latn` |
| `grc-polyton` | `grc` | `polyton`'s Prefix is `el` | `el-polyton` gives `el` |
| `sl-1994` | `sl` | every Prefix of `1994` carries `rozaj` | `sl-rozaj-1994` gives `sl` |
| `pt-PT-abl1943` | `pt-PT` | `abl1943`'s Prefix is `pt-BR` | `pt-BR-abl1943` gives `pt-BR` |
| `sl-biske-rozaj` | `sl` | `biske`'s Prefix is `sl-rozaj`, which has to be written before the variant arrives | `sl-rozaj-biske` gives `sl` |

A variant never reaches the stored key, so an accepted prefixed spelling gives its core rather than itself.

### What happens to stored keys

**Every identity alias this release applies can put a row on a key the old `Parse` already produced, for the stored key `String()` and the cache key `Language()` alike.** A rebuild that writes the new keys in place can therefore lose a payload.

The aliases are the 19 `sgn` regions the registry names a sign language for (`sgn-US` to `ase`) and five CLDR aliases. The CLDR aliases are `hy-arevmda` to `hyw`, `aa-saaho` to `ssy`, `no-bokmal` to `nb`, `no-nynorsk` to `nn` and `aaland` to the region `AX`. Each applies in any decoration the input carried: any script, any region, any ISO 639 spelling of the language.

The `sgn` aliases also apply to any region spelling `x/text` canonicalizes onto one of the 19. A source `sgn-UK`, `sgn-DD` or `sgn-FX` moves too, to `bfi`, `gsg` and `fsl`, as does a UN M.49 spelling such as `sgn-826`. The procedure below applies to every row whose tag one of them remaps. A store meets them two ways: re-parsing a stored key moves only `sgn` keys, and rebuilding from the source tag moves the CLDR aliases too.

**Re-parsing a stored key.** Every stored key `sgn[-Script]-Region` whose region is one of the 19 regions the registry names a sign language for now parses to that sign language, keeping the stated script and dropping the region: `<lang>[-Script]`. The old `Parse` also produced every such `<lang>[-Script]` key, for the input `<lang>[-Script]` itself, so each may already hold a row. Apply the procedure below to every stored key of that shape, whatever its script.

| Old key | Now | Already existed from |
| --- | --- | --- |
| `sgn-Latn-US` | `ase-Latn` | `ase-Latn` |
| `sgn-Cyrl-GB` | `bfi-Cyrl` | `bfi-Cyrl` |
| `sgn-US` | `ase` | `ase` |
| `sgn-GB` | `bfi` | `bfi` |
| `sgn-BR` | `bzs` | `bzs` |
| `sgn-CO` | `csn` | `csn` |
| `sgn-NL` | `dse` | `dse` |
| `sgn-DK` | `dsl` | `dsl` |
| `sgn-FR` | `fsl` | `fsl` |
| `sgn-DE` | `gsg` | `gsg` |
| `sgn-GR` | `gss` | `gss` |
| `sgn-IT` | `ise` | `ise` |
| `sgn-IE` | `isg` | `isg` |
| `sgn-JP` | `jsl` | `jsl` |
| `sgn-MX` | `mfs` | `mfs` |
| `sgn-NI` | `ncs` | `ncs` |
| `sgn-NO` | `nsl` | `nsl` |
| `sgn-PT` | `psr` | `psr` |
| `sgn-ZA` | `sfs` | `sfs` |
| `sgn-ES` | `ssp` | `ssp` |
| `sgn-SE` | `swl` | `swl` |

The table shows the 19 bare regions and two scripted keys. Every other script behaves the same. Checked from the registry's tables rather than a sample.

For each of the 19 regions and each of the 260 scripts the old `Parse` keeps after `sgn`, `sgn-<Script>-<Region>` was an old key and now gives `<lang>-<Script>`. The old `Parse` gave that same key for `<lang>-<Script>`. Of the 20,517 distinct keys the old `Parse` produced over the census, 4,959 re-parse differently: the 19 bare `sgn-<Region>` keys and 4,940 `sgn-<Script>-<Region>` keys.

No stored key whose language subtag is not `sgn` can move: an old key is only a language, script and region, so none of the new rules but the `sgn` one can apply to it. An `sgn` key without one of those regions, such as `sgn`, `sgn-Latn` or `sgn-CA`, keeps its key.

**The nineteen sign languages change their English name.** `names.English` looks the language up by the canonical primary subtag, so `sgn-GB`, which gave "Sign Languages (United Kingdom)" before this release, now resolves to `bfi` and gives "British Sign Language".

cldr-json 49.0.0's English `languages.json` names `ase` alone of the nineteen, and the pinned ISO 639-2 file names none of them. The other eighteen take the Description the IANA Language Subtag Registry gives each replacement subtag, read from the copy of the registry the pin already holds. The registry contributes the sign languages alone, so `names.English` still returns `("", false)` for a language none of its three sources names. A picker that omits a track whose name is empty needs the fallback anyway:

```go
name, ok := names.English(t)
if !ok {
	name = t.String()
}
```

A store holding a row under `sgn-US` with payload A and a row under `ase` with payload B rebuilds both to `ase`, and `sgn-Latn-US` and `ase-Latn` likewise meet at `ase-Latn`. An upsert by key keeps one payload and drops the other. To keep both:

1. Stage every original row id, source tag, payload and new key before replacing any key.
2. For a live store, pause writes through cutover, or stage from a consistent snapshot and replay later inserts, edits and deletes through a defined cutover point. Verify every source row id and version, then switch readers to the completed generation atomically. Make retries idempotent by source row id and version. An offline rebuild satisfies the first option.
3. Group the staged rows by new key.
4. Where several old rows map to one key, as `sgn-US` and `ase` both map to `ase`, keep all their associations and reconcile payloads A and B before publishing the `ase` row.
5. Keep the old mapping until the rebuild verifies.
6. Mark a row unresolved when its source tag is gone.

The registry gives `ase` as the Preferred-Value of `sgn-US`, so both rows name one language. That makes reconciling A and B legitimate, rather than a choice between a right and a wrong row. It does not make an in-place rebuild safe.

**Rebuilding from the source tag moves some rows without changing their stored key**, so only a rebuild finds them, and the same procedure applies:

- A source carrying `arevmda` after `hy` moves to `hyw` with its script and region kept: `hy-arevmda`, stored as `hy`, now gives `hyw`, and `hy-AM-arevmda`, stored as `hy-AM`, now gives `hyw-AM`. Both land on rows that may already be stored under `hyw` or `hyw-AM`. CLDR's alias names them one language, so their payloads are reconciled as above.
- A source carrying `saaho`, `bokmal`, `nynorsk` or `aaland` was refused before, so it had no stored row. Its new key is one the old `Parse` produced for the alias written out: `no-NO-bokmal` gives `nb-NO`, `aa-ET-saaho` gives `ssy-ET`, `sv-aaland` gives `sv-AX`. The rebuilt row arrives on an occupied key.
- An input now refused, such as `en-USA` (stored `usa`) or `i-default` (stored `en`), gives no key. Its old key still parses to itself, and a re-parse of `usa` cannot tell a row that came from `en-USA` from one that came from `usa`.
- Any other input that was refused and is now accepted, such as `art-lojban-x-foo` (`jbo`) or `art-lojban-fonipa` (`jbo`), may join an occupied key. Include it and every incumbent in the same staged group, even if the source had no old language key. Preserve every row association. Reconcile language-specific payloads only after establishing that the sources name the same language.

Checked from the tables for each CLDR alias, not from a sample. Every spelling of its language was run through both versions with each of the registry's 274 scripts and 343 regions, the private-use ranges expanded, and with neither. `aaland` is sampled after the primary spellings `sv`, `fi`, `en` and `mo`.

The family census holds 2,648,800 inputs, counted by role rather than together: 1,229,800 alias-bearing forms, 1,040,600 control cores and 378,400 destination witnesses. Every form the new `Parse` accepts gives the key the alias predicts over the form's own components, and the old `Parse` produced that key for all but 119 of them, which are the next paragraph's.

**One class is not a merge: a script this release stops losing.** `golang.org/x/text` packs a script id into the eight bits of its compact core, so a script id above 255 loses its top bit into the language field. That changes the script and often the language too: `sv-Zmth` gave `sw`, `emi-Zmth` gave `en`, `ssy-Zmth` gave `st`, and `ozm-Zzzz` gave `pa-Arab`. A row whose source stated such a script was therefore filed under another language's key, or under its own language with a script it never stated.

It now keeps its own language and script (`sv-Zmth`, `emi-Zmth`, `ssy-Zmth`, `ozm-Zzzz`), so rebuilding moves the row off the key it was filed under, which keeps whatever rows truly belong to that key. Do not reconcile the payloads of those two keys. The old key names another language: `en` for `emi-Zmth`, `st` for `ssy-Zmth`, `sw` for `sv-Zmth`, `pa` for `ozm-Zzzz`. Or it names the input's own language under a script it never stated, as `pa-Arab` does for `pa-Zzzz`. That is the defect being fixed.

The census's script axis is every pair of a 2- or 3-letter code and a registry script whose script `x/text`'s own `Parse` does not answer. It also holds every one of those pairs with each registry region whose form loses the stated script, found by that same predicate rather than inferred from the bare pair. The region is part of the key the compact core is looked up by, so a region can keep a form out of the core or expose it.

The class is therefore measured on its own language axis, not where another family reaches it. Two scripts are affected, `Zmth` and `Zzzz`. `Qaai` is the one other script `x/text` answers differently, and that is CLDR's `Qaai` to `Zinh` alias, which this release applies itself.

**`Language()` keys.** A cache or preference map keyed on `Language()` and rebuilt from source can lose a payload the same way, and the same procedure applies. The census derives both key views, the stored key `String()` and the cache key `Language()`, in both directions, over the input list and every decorated form of each alias. For `Language()` it finds 135 merges and 114 splits.

Each of the 19 sign languages gathers the rows of its own `Language()` value and the rows of `sgn`: `sgn-US` and `ase` both give `ase`, `sgn-GB` and `bfi` both give `bfi`. The CLDR alias does the same for `hyw`: `hy-arevmda` (`hy` before) and `hyw` both give `hyw`. The remaining 115 merges are the script correction above.

There the old bucket named another language, so the payloads must not be reconciled. `emi` gathers rows filed under `en`, `ssy` rows filed under `st`, `sv` rows filed under `sw`, and `ozm` rows filed under `pa`. The census's own summary of both views:

| View | Merges | Splits | Refused before, now joining an existing value |
| --- | --- | --- | --- |
| `String()` | 92916: `ase` and `sgn-US` to `ase`; `ase-Adlm` and `sgn-Adlm-US` to `ase-Adlm`; `ase-Afak` and `sgn-Afak-US` to `ase-Afak`; `ase-Aghb` and `sgn-Aghb-US` to `ase-Aghb`; 92912 more | 88314: `ak`, `ak-GH`, `am`, `am-ET`, 88310 more | 901342 rows onto 614571 values |
| `Language()` | 135: `ajg` and `ak` to `ajg`; `alt` and `am` to `alt`; `arz` and `as` to `arz`; `ase` and `sgn` to `ase`; 131 more | 114: `ak`, `am`, `as`, `be`, 110 more | 901461 rows onto 26 values |

The 114 splits lose a grouping and no row. `sgn` spreads over the 19 sign languages and `sgn` itself, since `sgn-CA` stays `sgn`. `hy` spreads over `hy`, `hyw` and `hui`, the last through `hui-Zmth`, which the old `Parse` answered as `hy`. The other 112 old values each spread over themselves and the language the script correction restores. `en` does that over `en` and `emi`, `st` over `st` and `ssy`, `sw` over `sw` and `sv`, and `pa` over `pa` and `ozm`.

A source carrying `saaho`, `bokmal`, `nynorsk` or `aaland` was refused before. It now joins a `Language()` value the old `Parse` gave other inputs, so it arrives on an occupied bucket. `aa-saaho` gives `ssy`, `no-nynorsk` gives `nn`, `sv-aaland` gives `sv` and `mo-aaland` gives `ro`. `no-bokmal` gives `no`, because the `Language()` of `nb` is its macrolanguage `no`. No other class changes the `Language()` of an input both versions accept.
