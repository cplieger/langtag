# Third-party notices

langtag carries data from the three sources below. [Data sources](docs/data-sources.md) names the input files of each generated table.

## Unicode CLDR

<https://github.com/unicode-org/cldr> and <https://github.com/unicode-org/cldr-json>

Data included, selected and converted. The generated tables read the release `internal/cldr/cldr.go` names, and each hand copy names its own:

- `scripttable.go`: the likely scripts of `common/supplemental/likelySubtags.xml`.
- `regiontable.go`: the region groups of `common/supplemental/supplementalData.xml` and the region clusters of `common/supplemental/languageInfo.xml`.
- `registrytable.go`: the language, variant, region and script aliases of `common/supplemental/supplementalMetadata.xml`.
- `names/table.go` and `names/testdata/names.golden`: the English names and display patterns of `cldr-localenames-full` in cldr-json.
- `fallbacks.go` and `scripts.go`: pairs of languages and scripts with their distances, from `languageInfo.xml`.
- `regions_test.go`, `scripttable_test.go` and `scripts_test.go`: hand copies of rows of the same files, which the tests compare the tables with.
- `internal/gen/`: rows of the same files in the generators' tests, and two cuts of `likelySubtags.xml` in `likely/testdata/`.

Design followed, no code included: `internal/gen/containment/match.go` rates regions as the [language matching of UTS #35](https://www.unicode.org/reports/tr35/tr35.html#EnhancedLanguageMatching) does.

The license is CLDR's `LICENSE` at `release-49`. `cldr-localenames-full` ships the same file.

```text
COPYRIGHT AND PERMISSION NOTICE

Copyright © 2001–2026 Unicode, Inc.

Unicode Technical Standard #35, Unicode Locale Data Markup Language
(LDML) made available in this repository is protected by copyright, and
permission must be obtained from Unicode, Inc. prior to any
reproduction, modification, or other use not permitted by the Unicode
Terms of Use <https://www.unicode.org/copyright.html>. Specifically, you
may make copies of this publication and may annotate and translate it
solely for personal or internal business purposes and not for public
distribution, provided that any such permitted copies and modifications
fully reproduce all copyright and other legal notices contained in the
original. You may not make copies of or modifications to this
publication for public distribution, or incorporate it in whole or in
part into any product or publication without the express written
permission of Unicode. Notwithstanding the foregoing, you may within
this repository provide comments and propose changes to this standard
and may make copies/forks solely for such purposes provided that you
reproduce this copyright notice and these terms of use in any such
copy/fork.

All other content in this repo is released under UNICODE LICENSE V3

NOTICE TO USER: Carefully read the following legal agreement. BY
DOWNLOADING, INSTALLING, COPYING OR OTHERWISE USING DATA FILES, AND/OR
SOFTWARE, YOU UNEQUIVOCALLY ACCEPT, AND AGREE TO BE BOUND BY, ALL OF THE
TERMS AND CONDITIONS OF THIS AGREEMENT. IF YOU DO NOT AGREE, DO NOT
DOWNLOAD, INSTALL, COPY, DISTRIBUTE OR USE THE DATA FILES OR SOFTWARE.

Permission is hereby granted, free of charge, to any person obtaining a
copy of data files and any associated documentation (the "Data Files") or
software and any associated documentation (the "Software") to deal in the
Data Files or Software without restriction, including without limitation
the rights to use, copy, modify, merge, publish, distribute, and/or sell
copies of the Data Files or Software, and to permit persons to whom the
Data Files or Software are furnished to do so, provided that either (a)
this copyright and permission notice appear with all copies of the Data
Files or Software, or (b) this copyright and permission notice appear in
associated Documentation.

THE DATA FILES AND SOFTWARE ARE PROVIDED "AS IS", WITHOUT WARRANTY OF ANY
KIND, EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF
MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT OF
THIRD PARTY RIGHTS.

IN NO EVENT SHALL THE COPYRIGHT HOLDER OR HOLDERS INCLUDED IN THIS NOTICE
BE LIABLE FOR ANY CLAIM, OR ANY SPECIAL INDIRECT OR CONSEQUENTIAL DAMAGES,
OR ANY DAMAGES WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS,
WHETHER IN AN ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION,
ARISING OUT OF OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THE DATA
FILES OR SOFTWARE.

Except as contained in this notice, the name of a copyright holder shall
not be used in advertising or otherwise to promote the sale, use or other
dealings in these Data Files or Software without prior written
authorization of the copyright holder.

SPDX-License-Identifier: Unicode-3.0
```

## IANA Language Subtag Registry

<https://www.iana.org/assignments/language-subtag-registry/language-subtag-registry>

Data included:

- `internal/cldr/pinned/language-subtag-registry`: the registry as published.
- `registrytable.go`, `names/table.go`, `names/testdata/names.golden` and `testdata/variant-prefixes.txt`: records selected and converted.
- Tests at the root and in `internal/gen/`: single records.

IANA and the IETF [state](https://www.iana.org/help/licensing-terms) that any rights they may have in the registry are subject to the [CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/legalcode) public domain dedication. CC0 does not ask a copy to carry its text.

## ISO 639-2 code list

<https://www.loc.gov/standards/iso639-2/ISO-639-2_utf-8.txt>, by the Library of Congress, the ISO 639-2 Registration Authority

Data included:

- `internal/cldr/pinned/ISO-639-2_utf-8.txt`: the list as published.
- `names/table.go` and `names/testdata/names.golden`: English names selected and converted.

The file carries no license text. Its [download page](https://www.loc.gov/standards/iso639-2/ascii_8bits.html) says that it may be used to load the list into a database, and names no condition. Separately, the Library publishes [the codes](https://id.loc.gov/vocabulary/iso639-2.html) through its linked data service, which it describes as [a public domain data set](https://id.loc.gov/about/).
