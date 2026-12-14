package cldr

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Generated is one file a regeneration writes whose header names the pin
// its inputs were read at: Path relative to the module root, Comment the
// marker its format writes a header line with, TagLine the header line
// naming the release, and Inputs the files it reads.
type Generated struct {
	Path    string
	Comment string
	TagLine string
	Inputs  []File
}

// GeneratedFiles lists every file a regeneration writes. One regeneration
// writes them all from one pin, so a header naming anything else is a
// regeneration that did not finish. refresh's own list of generated paths
// is held equal to this one, so an output cannot join the regeneration
// without the header that makes a half-finished run visible.
func GeneratedFiles() []Generated {
	cldrTag := "CLDR tag: " + Release
	jsonTag := "cldr-json tag: " + JSONVersion
	names := []File{Languages, Scripts, Territories, LocaleDisplayNames, ISO6392, Registry}
	return []Generated{
		{"scripttable.go", "//", "// " + cldrTag, []File{LikelySubtags}},
		{"regiontable.go", "//", "// " + cldrTag, []File{SupplementalData, LanguageInfo}},
		{"registrytable.go", "//", "// " + cldrTag, []File{Registry, SupplementalMetadata}},
		{"testdata/variant-prefixes.txt", "#", "# " + cldrTag, []File{Registry}},
		{"names/table.go", "//", "// " + jsonTag, names},
		{"names/testdata/names.golden", "#", "# " + jsonTag, names},
	}
}

// GeneratedFile returns the entry for the generated file at path, Go's
// comma-ok form: a generator asking for its own output's header knows the
// path it writes.
func GeneratedFile(path string) (Generated, bool) {
	for _, g := range GeneratedFiles() {
		if g.Path == path {
			return g, true
		}
	}
	return Generated{}, false
}

// Stale returns the generated files under root whose header does not name
// the pin: one absent, one naming another release, or one naming another
// digest for an input it reads. A file it could not read is an error rather
// than a stale one, because nothing follows from bytes nobody saw.
func Stale(root string) ([]string, error) {
	var stale []string
	for _, g := range GeneratedFiles() {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(g.Path)))
		if errors.Is(err, fs.ErrNotExist) {
			stale = append(stale, g.Path)
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(g.Missing(b)) > 0 {
			stale = append(stale, g.Path)
		}
	}
	return stale, nil
}

// Header returns src's header lines: the leading run of comment and blank
// lines, where a generator writes the pin. The first line that is neither
// ends it, so a Go table's header ends at the package clause and a text
// file's at its first row.
func (g Generated) Header(src []byte) []string {
	var header []string
	for line := range strings.Lines(string(src)) {
		line = strings.TrimRight(line, "\r\n")
		if line != "" && !strings.HasPrefix(line, g.Comment) {
			break
		}
		header = append(header, line)
	}
	return header
}

// Missing returns the header lines g's file has to carry and src does not:
// the tag line, and one per input whose SHA-256 the header leaves out. Each
// generator renders its own header, so only those are required of every
// format, and a file written at the pin is missing none.
func (g Generated) Missing(src []byte) []string {
	header := g.Header(src)
	var missing []string
	if !slices.Contains(header, g.TagLine) {
		missing = append(missing, g.TagLine)
	}
	joined := strings.Join(header, "\n")
	for _, f := range g.Inputs {
		if !strings.Contains(joined, f.SHA256()) {
			missing = append(missing, g.digestLine(f))
		}
	}
	return missing
}

// HeaderLines returns the header a generator with no richer one of its own
// writes for g, which Missing reads back line for line.
func (g Generated) HeaderLines() []string {
	lines := make([]string, 0, 1+len(g.Inputs))
	lines = append(lines, g.TagLine)
	for _, f := range g.Inputs {
		lines = append(lines, g.digestLine(f))
	}
	return lines
}

func (g Generated) digestLine(f File) string {
	return g.Comment + " " + f.Base() + " SHA-256: " + f.SHA256()
}
