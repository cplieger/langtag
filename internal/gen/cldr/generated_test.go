package cldr

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// atThePin returns a body for g whose header names the pin, what a finished
// regeneration leaves behind.
func atThePin(g Generated) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s Code generated; DO NOT EDIT.\n\n", g.Comment)
	for _, line := range g.HeaderLines() {
		b.WriteString(line + "\n")
	}
	b.WriteString("\nthe body whose header names the pin\n")
	return b.Bytes()
}

// writeGenerated writes every generated file under root at the pin, except
// that the one named path takes body instead, or is left out when body is
// nil. An empty path writes them all at the pin.
func writeGenerated(t *testing.T, root, path string, body []byte) {
	t.Helper()
	for _, g := range GeneratedFiles() {
		if g.Path == path && body == nil {
			continue
		}
		src := atThePin(g)
		if g.Path == path {
			src = body
		}
		at := filepath.Join(root, filepath.FromSlash(g.Path))
		if err := os.MkdirAll(filepath.Dir(at), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, src, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// TestGeneratedFilesNameEveryOutput checks the list covers every file a
// regeneration writes, since Stale reads the pin off those headers and an
// output missing from the list is never checked.
func TestGeneratedFilesNameEveryOutput(t *testing.T) {
	t.Parallel()
	got := []string{}
	for _, g := range GeneratedFiles() {
		got = append(got, g.Path)
		if len(g.Inputs) == 0 {
			t.Errorf("%s names no input, so its header pins no digest", g.Path)
		}
		if g.Comment == "" || !strings.HasPrefix(g.TagLine, g.Comment) {
			t.Errorf("%s has the comment marker %q and the tag line %q, want the line written with the marker", g.Path, g.Comment, g.TagLine)
		}
		if found, ok := GeneratedFile(g.Path); !ok || found.Path != g.Path {
			t.Errorf("GeneratedFile(%q) = (%v, %v), want the entry", g.Path, found, ok)
		}
	}
	want := []string{
		"scripttable.go", "regiontable.go", "registrytable.go",
		"testdata/variant-prefixes.txt", "names/table.go", "names/testdata/names.golden",
	}
	if !slices.Equal(got, want) {
		t.Errorf("GeneratedFiles = %v, want %v", got, want)
	}
	if found, ok := GeneratedFile("internal/gen/cldr/cldr.go"); ok {
		t.Errorf("GeneratedFile names the pin itself as %v, want it absent: the pin answers its own staleness", found)
	}
}

func TestStale(t *testing.T) {
	t.Parallel()
	entry := func(path string) Generated {
		g, ok := GeneratedFile(path)
		if !ok {
			t.Fatalf("%s is not one of GeneratedFiles()", path)
		}
		return g
	}
	for name, c := range map[string]struct {
		path string
		body []byte
		want []string
	}{
		"every file at the pin":  {"", nil, nil},
		"a table absent":         {"regiontable.go", nil, []string{"regiontable.go"}},
		"a table with no header": {"registrytable.go", []byte("package langtag\n"), []string{"registrytable.go"}},
		"a table naming another release": {
			"scripttable.go",
			bytes.Replace(atThePin(entry("scripttable.go")), []byte(Release), []byte("release-1"), 1),
			[]string{"scripttable.go"},
		},
		"a table naming another digest": {
			"regiontable.go",
			bytes.Replace(atThePin(entry("regiontable.go")), []byte(SupplementalData.SHA256()), []byte("not the pinned digest"), 1),
			[]string{"regiontable.go"},
		},
		"the prefix file naming another registry digest": {
			"testdata/variant-prefixes.txt",
			bytes.Replace(atThePin(entry("testdata/variant-prefixes.txt")), []byte(Registry.SHA256()), []byte("not the pinned digest"), 1),
			[]string{"testdata/variant-prefixes.txt"},
		},
		"the names golden naming another cldr-json release": {
			"names/testdata/names.golden",
			bytes.Replace(atThePin(entry("names/testdata/names.golden")), []byte(JSONVersion), []byte("1.0.0"), 1),
			[]string{"names/testdata/names.golden"},
		},
		"the names golden absent": {"names/testdata/names.golden", nil, []string{"names/testdata/names.golden"}},
		"a table naming the pin only below its package clause": {
			"registrytable.go",
			append([]byte("package langtag\n"), atThePin(entry("registrytable.go"))...),
			[]string{"registrytable.go"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeGenerated(t, root, c.path, c.body)
			got, err := Stale(root)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("Stale = %v, want %v", got, c.want)
			}
		})
	}
}

func TestStaleListsEveryAbsentTable(t *testing.T) {
	t.Parallel()
	got, err := Stale(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, g := range GeneratedFiles() {
		want = append(want, g.Path)
	}
	if !slices.Equal(got, want) {
		t.Errorf("Stale over an empty root = %v, want %v", got, want)
	}
}

// TestStaleReportsAnUnreadableTable checks a table Stale could not read is
// an error rather than a stale file, since nothing follows from bytes
// nobody saw.
func TestStaleReportsAnUnreadableTable(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeGenerated(t, root, "registrytable.go", nil)
	if err := os.Mkdir(filepath.Join(root, "registrytable.go"), 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := Stale(root)
	if err == nil {
		t.Fatalf("Stale over a directory named like a table = (%v, nil), want the read error", got)
	}
}
