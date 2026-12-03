package langtag

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/langtag/v3/internal/gen/cldr"
)

var (
	releaseShape = regexp.MustCompile(`\brelease-\d+(?:-\d+)?\b`)
	versionShape = regexp.MustCompile(`\b\d+\.\d+\.\d+\b`)
	sumShape     = regexp.MustCompile(`\b[0-9a-f]{64}\b`)
)

// TestOnePin checks every generated file's header names the release and
// the SHA-256 sums internal/gen/cldr pins its inputs to, so a file left
// behind by a pin move, or carrying a pin of its own, fails here.
func TestOnePin(t *testing.T) {
	t.Parallel()
	for _, table := range cldr.GeneratedFiles() {
		t.Run(table.Path, func(t *testing.T) {
			t.Parallel()
			b, err := os.ReadFile(table.Path)
			if err != nil {
				t.Fatal(err)
			}
			header := []byte(strings.Join(table.Header(b), "\n"))
			for _, line := range table.Missing(b) {
				t.Errorf("%s lacks the header line %q: run go generate ./...", table.Path, line)
			}
			for _, m := range releaseShape.FindAll(header, -1) {
				if string(m) != cldr.Release {
					t.Errorf("%s names CLDR %s, want the pinned %s: run go generate ./...", table.Path, m, cldr.Release)
				}
			}
			for _, m := range versionShape.FindAll(header, -1) {
				if string(m) != cldr.JSONVersion {
					t.Errorf("%s names cldr-json %s, want the pinned %s: run go generate ./...", table.Path, m, cldr.JSONVersion)
				}
			}
			want := map[string]bool{}
			for _, f := range table.Inputs {
				want[f.SHA256()] = true
			}
			got := map[string]bool{}
			for _, m := range sumShape.FindAll(header, -1) {
				got[string(m)] = true
			}
			if !maps.Equal(got, want) {
				t.Errorf("%s names the SHA-256 sums %v, want its inputs' pinned %v: run go generate ./...",
					table.Path, slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
			}
		})
	}
}
