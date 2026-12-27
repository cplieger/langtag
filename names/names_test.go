package names

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/cplieger/langtag/v3"
	"github.com/cplieger/langtag/v3/internal/cldr"
)

func TestEnglish(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ tag, want string }{
		{"sr-Latn", "Serbian (Latin)"},
		{"pt-BR", "Portuguese (Brazil)"},
		{"zh-Hant", "Chinese (Traditional)"},
		{"zh-Hant-HK", "Chinese (Traditional, Hong Kong SAR China)"},
		{"nn", "Norwegian Nynorsk"},
		{"nb", "Norwegian Bokmål"},
		{"no", "Norwegian"},
		// CLDR 49 en does not name cnr; the ISO 639-2 file does.
		{"cnr", "Montenegrin"},
		{"zh", "Chinese"},
		// Only stated subtags are named: zh-TW resolves to Hant but states none.
		{"zh-TW", "Chinese (Taiwan)"},
		{"es-419", "Spanish (Latin America)"},
		{"en-MM", "English (Myanmar [Burma])"},
		{"ms-Arab-CC", "Malay (Arabic, Cocos [Keeling] Islands)"},
		// A subtag CLDR en does not name is written as its code.
		{"es-AA", "Spanish (AA)"},
		{"sr-Qaaa", "Serbian (Qaaa)"},
		{"sr-Qaaa-AA", "Serbian (Qaaa, AA)"},
	} {
		t.Run(tc.tag, func(t *testing.T) {
			t.Parallel()
			got, ok := English(langtag.MustParse(tc.tag))
			if !ok || got != tc.want {
				t.Errorf("English(%s) = %q, %v; want %q, true", tc.tag, got, ok, tc.want)
			}
		})
	}
}

func TestComposeFillsOnce(t *testing.T) {
	t.Parallel()
	if got, want := compose(localePattern, "{1}", "x"), "{1} (x)"; got != want {
		t.Errorf("compose with a placeholder in a name = %q, want %q", got, want)
	}
}

func TestEnglishUnnamed(t *testing.T) {
	t.Parallel()
	for name, tag := range map[string]langtag.Tag{
		"zero": {},
		// cmn parses and keeps its own subtag; the registry contributes sign languages alone, so no source the generator reads names cmn.
		"cmn": langtag.MustParse("cmn"),
		"hnm": langtag.MustParse("hnm"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got, ok := English(tag); ok || got != "" {
				t.Errorf("English(%q) = %q, %v; want \"\", false", tag, got, ok)
			}
		})
	}
}

func TestLanguagesReturnsCopy(t *testing.T) {
	t.Parallel()
	first := Languages()
	want := slices.Clone(first)
	for i := range first {
		first[i] = Language{"xx", "Mutated"}
	}
	if got := Languages(); !slices.Equal(got, want) {
		t.Errorf("Languages after mutating an earlier result differs from the first result")
	}
}

func TestLanguages(t *testing.T) {
	t.Parallel()
	got := Languages()
	byCode := func(l Language, code string) int { return strings.Compare(l.Code, code) }
	for _, want := range []Language{
		{"nb", "Norwegian Bokmål"},
		{"nn", "Norwegian Nynorsk"},
		{"no", "Norwegian"},
		{"cnr", "Montenegrin"},
		{"fil", "Filipino"},
		{"zh", "Chinese"},
		// Codes Parse canonicalizes to another keep their own names.
		{"tl", "Tagalog"},
		{"sh", "Serbo-Croatian"},
	} {
		i, found := slices.BinarySearchFunc(got, want.Code, byCode)
		if !found || got[i] != want {
			t.Errorf("Languages lacks %v", want)
		}
	}
	if !slices.IsSortedFunc(got, func(a, b Language) int { return strings.Compare(a.Code, b.Code) }) {
		t.Error("Languages is not sorted by code")
	}
}

func TestFromName(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, want string }{
		{"French", "fr"},
		{"FRENCH", "fr"},
		{" \tfrench\r\n", "fr"},
		{"\v\fFrench\f\v", "fr"},
		// Both ends of the alphabet fold.
		{"afrikaans", "af"},
		{"zulu", "zu"},
		{"Norwegian Bokmål", "nb"},
		{"NORWEGIAN BOKMåL", "nb"},
		// The ISO 639-2 file names cnr, and the registry names bfi.
		{"Montenegrin", "cnr"},
		{"British Sign Language", "bfi"},
		{"Tagalog", "fil"},
		{"Serbo-Croatian", "sr-Latn"},
		{"Bihari languages", "bih"},
		// Names that spell a code: ga is also Irish's code.
		{"fon", "fon"},
		{"ga", "gaa"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := FromName(tc.name)
			if !ok || got.String() != tc.want {
				t.Errorf("FromName(%q) = %q, %v; want %q, true", tc.name, got, ok, tc.want)
			}
		})
	}
}

func TestFromNameRefuses(t *testing.T) {
	t.Parallel()
	for why, name := range map[string]string{
		"empty":           "",
		"only whitespace": " \t ",
		"composed":        "Serbian (Latin)",
		"code":            "fr",
		"prefix":          "Fren",
		"inner space":     "Norwegian  Bokmål",
		"non-ASCII fold":  "NORWEGIAN BOKMÅL",
		"non-ASCII space": "\u00a0French",
		"unlisted":        "Elvish",
		"und":             "Unknown language",
		"mul":             "Multiple languages",
		"zxx":             "No linguistic content",
		"mis":             "Uncoded languages",
	} {
		t.Run(why, func(t *testing.T) {
			t.Parallel()
			if got, ok := FromName(name); ok || !got.IsZero() {
				t.Errorf("FromName(%q) = %q, %v; want the zero Tag, false", name, got, ok)
			}
		})
	}
}

// TestFromNameReadsEveryListedName holds FromName to its rule over the whole
// table: a name gives Parse of its code, of its one two-letter code
// where several share it. A shared name the rule cannot decide, because its
// codes Parse as different tags and no one of them has two letters, fails.
func TestFromNameReadsEveryListedName(t *testing.T) {
	t.Parallel()
	lower := func(s string) string {
		return strings.Map(func(r rune) rune {
			if 'A' <= r && r <= 'Z' {
				return r + 'a' - 'A'
			}
			return r
		}, s)
	}
	codes := map[string][]string{}
	for _, l := range Languages() {
		codes[lower(l.Name)] = append(codes[lower(l.Name)], l.Code)
	}
	for name, cs := range codes {
		code := cs[0]
		if two := slices.DeleteFunc(slices.Clone(cs), func(c string) bool { return len(c) != 2 }); len(two) == 1 {
			code = two[0]
		} else if !parseAlike(cs) {
			t.Errorf("%q is listed under %v, which Parse reads as different tags with no one two-letter code", name, cs)
			continue
		}
		want, wantOK := langtag.Parse(code)
		if got, ok := FromName(name); got != want || ok != wantOK {
			t.Errorf("FromName(%q) = %q, %v; Parse(%q) = %q, %v", name, got, ok, code, want, wantOK)
		}
	}
}

func parseAlike(codes []string) bool {
	first, _ := langtag.Parse(codes[0])
	for _, c := range codes[1:] {
		if tag, _ := langtag.Parse(c); tag != first {
			return false
		}
	}
	return true
}

// TestCodeOfPrefersTheTwoLetterCode pins the tie rule on a table whose
// three-letter codes sort around the two-letter one.
func TestCodeOfPrefersTheTwoLetterCode(t *testing.T) {
	t.Parallel()
	table := []entry{{"chi", "Chinese"}, {"zh", "Chinese"}, {"zho", "Chinese"}}
	if got := codeOf(table, "chinese"); got != "zh" {
		t.Errorf("codeOf(%v, \"chinese\") = %q, want zh", table, got)
	}
}

func TestFromNameCapsInputLikeParse(t *testing.T) {
	t.Parallel()
	pad := func(s string, n int) string { return strings.Repeat(" ", n-len(s)) + s }
	for _, n := range []int{255, 256} {
		// A name with a two-byte letter, so the cap counts bytes.
		_, nameOK := FromName(pad("Norwegian Bokmål", n))
		_, codeOK := langtag.Parse(pad("fr", n))
		if want := n <= 255; nameOK != want || codeOK != want {
			t.Errorf("at %d bytes FromName ok = %v and Parse ok = %v, want both %v", n, nameOK, codeOK, want)
		}
	}
}

// TestEveryLanguageReachable pins that English names every language the
// table lists that Parse accepts: a row keyed by a code Parse canonicalizes
// away is reachable only if the canonical subtag has a row too.
func TestEveryLanguageReachable(t *testing.T) {
	t.Parallel()
	for _, l := range Languages() {
		tag, ok := langtag.Parse(l.Code)
		if !ok {
			continue
		}
		if _, named := English(tag); !named {
			t.Errorf("English(Parse(%q)) = false; %s (%s) is listed but unreachable", l.Code, tag, l.Name)
		}
	}
}

// TestTablesSorted pins lookup's precondition: a table out of order or
// holding a code twice makes the binary search miss names it holds.
func TestTablesSorted(t *testing.T) {
	t.Parallel()
	for name, table := range map[string][]entry{"languages": languages[:], "scripts": scripts[:], "regions": regions[:]} {
		for i := 1; i < len(table); i++ {
			if table[i-1].code >= table[i].code {
				t.Errorf("%s: %q precedes %q, want strictly increasing codes", name, table[i-1].code, table[i].code)
			}
		}
	}
}

// TestNoInitWork pins that importing the package costs no init work: an
// import-only program run with GODEBUG=inittrace=1 reports no init for it.
// The program's own map literal is the control proving the trace is on.
func TestNoInitWork(t *testing.T) {
	t.Parallel()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	goVersion := goDirective(t, filepath.Join(root, "go.mod"))
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod":  "module initprobe\n\ngo " + goVersion + "\n",
		"go.work": "go " + goVersion + "\n\nuse (\n\t.\n\t" + strconv.Quote(root) + "\n)\n",
		"main.go": "package main\n\nimport (\n\t\"fmt\"\n\n\t_ \"" + namesPath + "\"\n)\n\n" +
			"var control = map[string]int{\"x\": 1}\n\nfunc main() { fmt.Println(len(control)) }\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(dir, "initprobe")
	build := exec.CommandContext(t.Context(), goBin, "build", "-o", bin, ".")
	build.Dir = dir
	// An ambient -mod=mod is refused in workspace mode.
	build.Env = append(os.Environ(), "GOWORK="+filepath.Join(dir, "go.work"), "GOFLAGS=")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build of the import-only program: %v\n%s", err, out)
	}
	probe := exec.CommandContext(t.Context(), bin)
	probe.Env = append(os.Environ(), "GODEBUG=inittrace=1")
	out, err := probe.CombinedOutput()
	if err != nil {
		t.Fatalf("running the import-only program: %v\n%s", err, out)
	}
	trace := string(out)
	if !strings.Contains(trace, "init main @") {
		t.Fatalf("no inittrace line for the program's own map, so the trace is off:\n%s", trace)
	}
	if strings.Contains(trace, "init "+namesPath+" @") {
		t.Errorf("importing %s does init work, want none:\n%s", namesPath, trace)
	}
}

const namesPath = "github.com/cplieger/langtag/v3/names"

// goDirective returns the go line's version from the go.mod at path.
func goDirective(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "go "); ok {
			return v
		}
	}
	t.Fatalf("%s has no go line", path)
	return ""
}

const namesGolden = "testdata/names.golden"

// namesGoldenPath is the golden's path from the module root, which is how
// cldr.GeneratedFiles names it.
const namesGoldenPath = "names/" + namesGolden

// composedCorpus holds the composed names the golden records beside the
// table rows.
var composedCorpus = []string{
	"cnr", "es-419", "es-AA", "es-ES", "fil", "fr-CA", "fr-FR", "nb", "nn", "no",
	"pt", "pt-BR", "pt-PT", "sr-Cyrl", "sr-Latn", "sr-Latn-RS", "sr-Qaaa",
	"yue", "zh", "zh-Hans", "zh-Hant", "zh-Hant-HK", "zh-TW",
}

func goldenText(t *testing.T) []byte {
	t.Helper()
	g, ok := cldr.GeneratedFile(namesGoldenPath)
	if !ok {
		t.Fatal("the golden is not one of cldr.GeneratedFiles(), so cldr.Stale never checks it")
	}
	var b bytes.Buffer
	b.WriteString("# langtag English names, generated from CLDR en, the ISO 639-2 file and the IANA Language Subtag Registry, which contributes sign-language names alone.\n")
	b.WriteString("# Regenerate with UPDATE_GOLDEN=1 go test -run TestNamesGolden ./names\n")
	for _, line := range g.HeaderLines() {
		b.WriteString(line + "\n")
	}
	for _, table := range []struct {
		kind string
		rows []entry
	}{{"language", languages[:]}, {"script", scripts[:]}, {"region", regions[:]}} {
		for _, e := range table.rows {
			b.WriteString(table.kind + " " + e.code + " " + e.name + "\n")
		}
	}
	for _, tag := range composedCorpus {
		name, ok := English(langtag.MustParse(tag))
		if !ok {
			t.Fatalf("English(%s) names nothing", tag)
		}
		b.WriteString("composed " + tag + " " + name + "\n")
	}
	return b.Bytes()
}

// TestNamesGolden makes every name change a reviewed diff: a regeneration
// or a hand edit of table.go that changes a row or a composed name fails
// here until the same change updates the golden.
func TestNamesGolden(t *testing.T) {
	want := goldenText(t)
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(filepath.FromSlash(namesGolden), want, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(filepath.FromSlash(namesGolden))
	if err != nil {
		t.Fatalf("read %s: %v; regenerate with UPDATE_GOLDEN=1 go test -run TestNamesGolden ./names", namesGolden, err)
	}
	if bytes.Equal(got, want) {
		return
	}
	gotLines, wantLines := strings.Split(string(got), "\n"), strings.Split(string(want), "\n")
	for i := range max(len(gotLines), len(wantLines)) {
		g, w := lineAt(gotLines, i), lineAt(wantLines, i)
		if g != w {
			t.Errorf("%s line %d is %q, the table gives %q; review the change, then regenerate with UPDATE_GOLDEN=1 go test -run TestNamesGolden ./names", namesGolden, i+1, g, w)
			return
		}
	}
}

func lineAt(lines []string, i int) string {
	if i < len(lines) {
		return lines[i]
	}
	return "<end of file>"
}

// TestEnglishOverTheSignLanguageReplacements covers the inputs
// TestNamesGolden's composed corpus does not reach: the redundant sgn-XX
// tags whose replacement language Parse resolves. Each resolves to
// the Preferred-Value the registry gives that sgn region, and each of those
// is named, so a picker that drops a track whose name is empty shows all
// nineteen.
func TestEnglishOverTheSignLanguageReplacements(t *testing.T) {
	t.Parallel()
	replacements := []struct{ raw, key, name string }{
		{"sgn-BR", "bzs", "Brazilian Sign Language"},
		{"sgn-CO", "csn", "Colombian Sign Language"},
		{"sgn-DE", "gsg", "German Sign Language"},
		{"sgn-DK", "dsl", "Danish Sign Language"},
		{"sgn-ES", "ssp", "Spanish Sign Language"},
		{"sgn-FR", "fsl", "French Sign Language"},
		{"sgn-GB", "bfi", "British Sign Language"},
		{"sgn-GR", "gss", "Greek Sign Language"},
		{"sgn-IE", "isg", "Irish Sign Language"},
		{"sgn-IT", "ise", "Italian Sign Language"},
		{"sgn-JP", "jsl", "Japanese Sign Language"},
		{"sgn-MX", "mfs", "Mexican Sign Language"},
		{"sgn-NI", "ncs", "Nicaraguan Sign Language"},
		{"sgn-NL", "dse", "Dutch Sign Language"},
		{"sgn-NO", "nsl", "Norwegian Sign Language"},
		{"sgn-PT", "psr", "Portuguese Sign Language"},
		{"sgn-SE", "swl", "Swedish Sign Language"},
		{"sgn-US", "ase", "American Sign Language"},
		{"sgn-ZA", "sfs", "South African Sign Language"},
	}
	if len(replacements) != 19 {
		t.Fatalf("the list holds %d tags, want the 19 the registry gives a sign language for", len(replacements))
	}
	for _, c := range replacements {
		tag := langtag.MustParse(c.raw)
		if shown := tag.String(); shown != c.key {
			t.Errorf("%q parses to %q, want the stored key %q", c.raw, shown, c.key)
		}
		got, ok := English(tag)
		if !ok || got != c.name {
			t.Errorf("English(%q) = (%q, %v), want (%q, true)", tag, got, ok, c.name)
		}
	}
}

// TestLanguagesListTheRegistrySubtag: the registry replaces bh with bih, so
// the table names bih and no bh.
func TestLanguagesListTheRegistrySubtag(t *testing.T) {
	t.Parallel()
	listed := map[string]bool{}
	for _, l := range Languages() {
		listed[l.Code] = true
	}
	if !listed["bih"] || listed["bh"] {
		t.Errorf("Languages lists bih %v and bh %v, want bih only", listed["bih"], listed["bh"])
	}
}
