package multiscript

import (
	"regexp"
	"testing"

	"golang.org/x/text/language"
)

func TestCandidatesAreEveryLowercaseTwoAndThreeLetterString(t *testing.T) {
	t.Parallel()
	got, lower := candidates(), regexp.MustCompile(`^[a-z]{2,3}$`)
	seen := map[string]bool{}
	for _, c := range got {
		if !lower.MatchString(c) || seen[c] {
			t.Fatalf("candidates holds %q, want each lowercase two- and three-letter string once", c)
		}
		seen[c] = true
	}
	if want := 26*26 + 26*26*26; len(got) != want {
		t.Errorf("candidates returned %d strings, want %d", len(got), want)
	}
}

// TestComposeAndFoldKeepEveryBase holds the two errors Subtags drops: over
// every base language.ParseBase accepts, Compose and Macro.Canonicalize each
// answer a nil error, so neither can fold the zero Tag and leave Subtags
// naming und as a language's macro. x/text v0.44.0's Canonicalize paths:
// https://cs.opensource.google/go/x/text/+/refs/tags/v0.44.0:language/language.go
func TestComposeAndFoldKeepEveryBase(t *testing.T) {
	t.Parallel()
	bases := 0
	for _, c := range candidates() {
		base, err := language.ParseBase(c)
		if err != nil {
			continue
		}
		bases++
		composed, err := language.Compose(base)
		if err != nil {
			t.Errorf("language.Compose(%s) = %v, want a nil error: Subtags drops it", base, err)
			continue
		}
		folded, err := language.Macro.Canonicalize(composed)
		if err != nil {
			t.Errorf("language.Macro.Canonicalize(%s) = %v, want a nil error: Subtags drops it", composed, err)
			continue
		}
		if macroBase, _, _ := folded.Raw(); macroBase.String() == "und" && base.String() != "und" {
			t.Errorf("%s folds to und, which is also what a dropped error would answer", base)
		}
	}
	// Compose canonicalizes some bases it accepts (alb to sq, adp to dz),
	// so the loop holds its errors rather than the composed base's value.
	if bases < 8000 {
		t.Fatalf("the sweep accepted %d bases, want the thousands x/text knows: candidates no longer reaches them", bases)
	}
}
