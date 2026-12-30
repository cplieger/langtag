# Data sources

This page names the files behind langtag's generated tables, for a developer who reviews a regeneration or checks where an answer comes from.

Every table reads one pin, [`internal/cldr/cldr.go`](../internal/cldr/cldr.go). It holds the CLDR release, the [cldr-json](https://github.com/unicode-org/cldr-json) release packaging it and the SHA-256 of every input file, and every generator reads it, so a build never mixes two CLDR versions. Each generated table's header names the release and the SHA-256 of each file it read, and `TestOnePin` fails when a header names anything else.

| Table | Inputs |
| --- | --- |
| `scripttable.go` | `common/supplemental/likelySubtags.xml` from [CLDR](https://github.com/unicode-org/cldr) |
| `regiontable.go` | `common/supplemental/supplementalData.xml` and `common/supplemental/languageInfo.xml` from CLDR |
| `registrytable.go` | the IANA [Language Subtag Registry](https://www.iana.org/assignments/language-subtag-registry/language-subtag-registry) and `common/supplemental/supplementalMetadata.xml` from CLDR |
| `names/table.go` | `languages.json`, `scripts.json`, `territories.json` and `localeDisplayNames.json` of the English locale in cldr-json, the ISO 639-2 Registration Authority's [`ISO-639-2_utf-8.txt`](https://www.loc.gov/standards/iso639-2/ISO-639-2_utf-8.txt), and the IANA Language Subtag Registry |

## Likely scripts

`scripttable.go` holds the script `Tag.Script` reports for a tag that states none. It keeps the rows of `likelySubtags.xml` keyed by a language alone and those keyed by a language and a region. It drops the `und` rows and the rows keyed by a language and a script, because a stated script needs no lookup.

A tag's script is its stated script. Otherwise it is the script of the first row keyed by the tag's language and region, its macrolanguage and region, its language, then its macrolanguage. `cmn-MY` and `zh-MY` agree because the lookup falls back from `cmn` to `zh`. A language with no row, such as `cnr`, reports `Zzzz`.

`golang.org/x/text` carries an older copy of this data that disagrees with CLDR 49. It resolves `zh-MY` to Traditional Chinese, `ku-IQ` to Latin and `ms-ID` to Arabic. langtag never reads it.

## Region containment and clusters

`regiontable.go` lists, for each region, every region group that contains it, and the regions of each cluster. The [regional standards](tiers.md#regional-standards) tier reads it three times: to find a cluster's regions, to place a region inside or outside a cluster, and to leave a pair alone when one region contains the other. The containment comes from the `territoryContainment` element of `supplementalData.xml`, and the clusters from the `matchVariable` entries of `languageInfo.xml` and the `languageMatch` rules naming them.

Every group row counts, including the grouping rows (`419`, `EU`, `UN`) and the deprecated ones (`AN` in `029`). Containment is transitive, so `MX` sits in `013`, `419`, `003`, `019` and `001`.

`golang.org/x/text` carries CLDR 32's containment, which puts `BV`, `GS` and `UM` in `QO`. langtag never reads it.

`matchVariables` in `regiontable.go` lists the regions of each cluster. The generator reads a variable's value as UTS #35 writes it: region codes joined by `+`, a union, and `-`, a set difference, read left to right, a group standing for every region it contains. A group joins the list only when every region it contains is in it, so `019` takes in `419` and `MX`.

`regionClusters` in `regiontable.go` binds each cluster to its language, and to the Traditional script for `$cnsar`, as the `languageMatch` rules do. The generator does not trust the rules' shape. It evaluates them as [UTS #35 language matching](https://www.unicode.org/reports/tr35/tr35.html#EnhancedLanguageMatching) does: the first rule matching a pair of regions gives their distance. It keeps a cluster only when every pair of regions across it is rated farther apart than every pair on one side, over every pair of placed regions where neither contains the other. Otherwise it fails and names the two pairs. CLDR 49 rates a pair on one side 3 or 4 and every pair across 5. The generator also refuses what the table cannot hold: a variable named for every language, two clusters for one language and script, and a variable no rule names.

`TestRegionTableMatchesCopy`, `TestMatchVariablesMatchCopy` and `TestRegionClustersMatchCopy` compare the table with hand copies of the rows and clusters kept in `regions_test.go`, each citing the release and lines it was copied from. `TestMultiScriptMatchesCopy` in `scripttable_test.go` and `TestResolvedScript` in `scripts_test.go` do the same for the script table. A hand edit or a regeneration that moves a row these tests copy fails them until a reviewer updates the copies. Any other hand edit shows as a diff when the tables are regenerated from the pin.

## Language Subtag Registry

`registrytable.go` holds what `Parse` checks before and after `x/text`, as [Parsing language tags](parsing.md#grammar) describes. From the registry it takes each extlang's Prefix, the 17 irregular and 9 regular grandfathered tags and each registered variant's Prefixes. It also takes the Preferred-Value of the 19 redundant `sgn-XX` tags and of each language subtag the registry deprecates, such as `bih` for `bh`, and the languages and scripts the registry has entered since 16 October 2023, which `x/text` v0.45.0 does not know. `bih` is left out, since `x/text` reads it as `bh`. From `supplementalMetadata.xml` it takes the ISO 639-2 spellings that fold onto an extlang Prefix, such as `zho` onto `zh`, and the macrolanguage of each new language, such as `sa` for `cls`.

It takes the languages of `zh-min` and `cel-gaulish` from there too, since the registry leaves both without a Preferred-Value. It also takes the variant aliases that change the language, such as `hy_arevmda` to `hyw`, and the `aaland` region alias. The last is the one script alias, `Qaai` to `Zinh`, which `Parse` applies to a stated script itself. The table's header names both sources, the registry's File-Date and the SHA-256 of each file.

The generator also writes `testdata/variant-prefixes.txt`, the registry's variant Prefix fields as written, which the parser's tests replay against `x/text`.

## English names

`names/table.go` holds the names `names.English` composes. The language, script and region names and the display pattern, `{0} ({1})` with a comma between a script and a region, come from CLDR's English locale in cldr-json. The table keeps the entries keyed by one subtag and drops the combined ones, so `pt-BR` is "Portuguese (Brazil)" and never "Brazilian Portuguese". Scripts take their in-context names ("Simplified") and regions their long names ("Hong Kong SAR China").

A language CLDR's English locale leaves unnamed takes the first English name the ISO 639-2 Registration Authority gives it. CLDR 49 names no `cnr`, so Montenegrin comes from that file. Where `Parse` turns a listed code into a subtag with no name of its own, that subtag takes the code's name.

A sign language that neither file names takes the Description the registry gives it. The generator reads the registry's redundant `sgn-XX` records, takes the Preferred-Value of each, and gives that subtag the Description of its own language record: `sgn-GB` prefers `bfi`, whose record reads "British Sign Language". CLDR 49 names `ase` alone of the nineteen and the ISO 639-2 file names none, so eighteen rows come from the registry. The generator refuses a Preferred-Value the registry describes as no language, and a registry naming no sign language for any redundant `sgn` tag.

`names/testdata/names.golden` lists every row and a set of composed names, and `TestNamesGolden` fails until it matches the compiled table.

## Regenerating

The generators live in a module of their own, `internal/gen`, so `go -C internal/gen` runs each one, and the tables' `go generate` directives do the same. An ordinary run downloads every CLDR and cldr-json file at the pinned release. It reads the two unversioned inputs, the ISO 639-2 file and the registry, from their copies in [`internal/cldr/pinned`](../internal/cldr/pinned). It refuses any file whose SHA-256 differs from the pin, then rewrites each table:

```sh
go generate ./...
```

Each generator publishes its outputs as one set through [filesafe](https://github.com/cplieger/go/tree/main/core/filesafe). It validates every destination first, then writes every body to a staging file beside its destination. Only then does it commit them, one file at a time: it syncs the staged file to disk, renames it into place and syncs its directory. A refusal or a failure before the first commit leaves the tree as it was. One rename replaces a whole file, so no destination holds part of a body. When a directory sync fails, or the volume cannot promise one, the generator still publishes the whole set, then fails and names each file filesafe could not confirm survives a crash.

A run that fails part way through those commits leaves the set half published. The tables are committed, so `git status` shows that state and `git checkout` undoes it. Run the generator again to republish the set.

A run that is killed outright removes nothing. It leaves a staged file beside each destination it had not renamed yet, named `.atomicfile-`, digits and `.tmp`. `git status` shows them as untracked. Delete them, then run the generator again.

The pin command adds one refusal of its own. Its update keeps every digest the compiled tables hold, so it refuses unless `internal/cldr/cldr.go` still holds exactly the pin that update was built from, and names the file to rebuild from. Running `-iso` and then `-registry` is safe, because the second run is refused when its update came from a pin the first run moved.

Run one pin command at a time. Two running at the same time can both pass that check before either renames, and then the file holds whichever update was renamed last. Neither command fails, so both report success while the loser's digest is back to the value it had, and only reading the file afterwards shows it.

Generate in a worktree and commit the whole output in one revision. Only the commit makes the tables a consistent set to every reader. A run that stops halfway leaves two generated files describing different releases until it is repeated.

To move to a newer CLDR release, first report how the script table changes, then move the pin and regenerate. The pin command fetches every CLDR and cldr-json file at the new release, so it fails when cldr-json has not published it, and refuses a cldr-json release that packages another CLDR release (`release-<major>-<minor>` is cldr-json `<major>.<minor>.x`):

```sh
go -C internal/gen run ./likely -diff <tag> > likely-diff.md
go -C internal/gen run ./pin -release <tag> -json <cldr-json release>
go generate ./...
UPDATE_GOLDEN=1 go test -run TestNamesGolden ./names
```

The report compares the rows of the pinned `likelySubtags.xml` with those of `<tag>`, in memory, and writes no file. It names the languages whose `Tag.MultiScript` answer changes, including those that change through their macrolanguage (`kmr` through `ku`), and every row added, removed or given another script. An unchanged table writes nothing. Errors go to standard error. The pull request then shows every script, region and name change as a diff of the generated tables to review.

The ISO 639-2 file has no versions, so moving the CLDR pin keeps its SHA-256, as it keeps the registry's. Neither publisher keeps an old version, so the bytes each pin names are committed under `internal/cldr/pinned`, and the generators read those two files from there. Every table also reads a CLDR or cldr-json file, which the generators download at the pinned release and refuse on a SHA-256 mismatch, so regenerating needs the network. To take the Registration Authority's current file, move its pin with today's fetch date. The command rewrites the copy and the pin together:

```sh
go -C internal/gen run ./pin -iso
```

To take a new registry File-Date from IANA, move the registry's pin the same way and regenerate:

```sh
go -C internal/gen run ./pin -registry
go generate ./...
```

### The monthly refresh

One command runs the steps above for the newest CLDR release and the registry IANA publishes now:

```sh
go -C internal/gen run ./refresh
```

It reads the latest CLDR release tag and the newest cldr-json release of that CLDR release, and fails when cldr-json has not published it yet. `-release <tag>` names another CLDR release. It compares the SHA-256 of the published registry with the pinned one, so a registry IANA changed starts a refresh without a new CLDR release. An older File-Date than the pinned one moves nothing. When either is new it writes the script table's report for a new CLDR release, moves the pin to the registry it compared, regenerates every table, updates the names golden and prints each path it changed.

It prints `no change` when the pin already names both releases and the published registry, and every generated file's header names that pin too. When the pin names the release and a generated file does not, an earlier regeneration stopped half way. The command finishes it and reports the paths it rewrote, rather than reporting no change over a tree holding tables from two releases.

With `-out <dir>` it also writes a proposal there: `proposal.json` lists the paths it changed, none when nothing changed, `files/` holds their new content, and `title` and `body.md`, the report included, hold the pull request's text. `GITHUB_TOKEN`, when set, authenticates its GitHub API reads. A failed regeneration names the ISO 639-2 and registry pins above. A refresh never moves the ISO 639-2 pin.

The `community-data-refresh.yaml` workflow runs this command on `dev` on the 3rd of each month, and on demand with an optional `release`. It holds no secret and uploads the proposal as an artifact. The [community data refresh](https://github.com/cplieger/ci/blob/main/docs/workflows.md#workflows-for-this-repository-only) in cplieger/ci reads that artifact and, when the proposal changes anything, opens or updates the `community-data-refresh` pull request against `dev`. The pull request needs a passing `ci / validate` and a human merge.
