package langtag_test

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"go.escarcelle.dev/langtag"
)

// TestIntelligibleFloorAdmitsNoSharedLiteracy pins that a shared-literacy claim
// can never appear on the intelligible floor: the intelligible tier promises
// interchangeability, not that a population happens to be literate in a
// second language, and a mislabeled entry would defeat that from the type
// alone rather than the reason text.
func TestIntelligibleFloorAdmitsNoSharedLiteracy(t *testing.T) {
	t.Parallel()
	for _, f := range langtag.Fallbacks() {
		if f.Kind != langtag.SharedLiteracy {
			continue
		}
		want, have := langtag.MustParse(f.Want), langtag.MustParse(f.Have)
		if langtag.Prefer(want).Match(have, langtag.TierIntelligible) {
			t.Errorf("Prefer(%q).Match(%q, intelligible) = true, want false; %q is a shared-literacy entry and must need its own opt-in",
				f.Want, f.Have, f.Want+"->"+f.Have)
		}
		if !langtag.Prefer(want).Match(have, langtag.TierSharedLiteracy) {
			t.Errorf("Prefer(%q).Match(%q, shared-literacy) = false, want true", f.Want, f.Have)
		}
	}
}

// TestKindDecidesDirection pins that an entry's Kind alone decides whether it
// is reciprocated. Interchangeability is symmetric, because that is what the
// claim says. Shared literacy is not: a minority-language population reads the
// majority language and the majority population does not reciprocate.
func TestKindDecidesDirection(t *testing.T) {
	t.Parallel()
	t.Run("caller table", func(t *testing.T) {
		t.Parallel()
		table := []langtag.Fallback{
			{Want: "sv", Have: "no", Kind: langtag.Intelligible, Reason: "two-way"},
			{Want: "ca", Have: "es", Kind: langtag.SharedLiteracy, Reason: "one-way"},
		}
		if errs := langtag.ValidateFallbacks(table); errs != nil {
			t.Errorf("ValidateFallbacks = %v, want nil", errs)
		}
		c := langtag.WithFallbacks(table)
		sv, no := langtag.MustParse("sv"), langtag.MustParse("no")
		ca, es := langtag.MustParse("ca"), langtag.MustParse("es")
		cases := []struct {
			want, have langtag.Tag
			tier       langtag.Tier
		}{
			{sv, no, langtag.TierIntelligible},
			{no, sv, langtag.TierIntelligible},
			{ca, es, langtag.TierSharedLiteracy},
			{es, ca, langtag.TierNone},
		}
		for _, tc := range cases {
			if got := c.Prefer(tc.want).Compare(tc.have); got != tc.tier {
				t.Errorf("Prefer(%v).Compare(%v) = %v, want %v", tc.want, tc.have, got, tc.tier)
			}
		}
		if got, _ := c.Prefer(no).Reason(sv); got != "two-way" {
			t.Errorf("Prefer(no).Reason(sv) = %q, want %q", got, "two-way")
		}
	})
	t.Run("built-in table", func(t *testing.T) {
		t.Parallel()
		for _, f := range langtag.Fallbacks() {
			want, have := langtag.MustParse(f.Want), langtag.MustParse(f.Have)
			var reverse langtag.Tier
			switch f.Kind {
			case langtag.Intelligible:
				reverse = langtag.TierIntelligible
			case langtag.SharedLiteracy:
				reverse = langtag.TierNone
			default:
				t.Errorf("entry %s->%s has unknown Kind %d", f.Want, f.Have, f.Kind)
				continue
			}
			if got := langtag.Prefer(have).Compare(want); got != reverse {
				t.Errorf("%v entry %s->%s: Prefer(%s).Compare(%s) = %v, want %v",
					f.Kind, f.Want, f.Have, f.Have, f.Want, got, reverse)
			}
		}
	})
}

// TestMalformedFallbacksAreDropped pins that Kind has no usable zero value: an
// entry that forgot to set it must not inherit the stronger of the two
// curated tiers. A malformed entry removes a substitution rather than
// licensing an unintended one.
func TestMalformedFallbacksAreDropped(t *testing.T) {
	t.Parallel()
	cases := map[string]langtag.Fallback{
		"kind unset":            {Want: "sv", Have: "no", Reason: "r"},
		"unknown kind":          {Want: "sv", Have: "no", Reason: "r", Kind: langtag.Kind(9)},
		"blank want":            {Want: "", Have: "no", Reason: "r", Kind: langtag.Intelligible},
		"blank have":            {Want: "sv", Have: "", Reason: "r", Kind: langtag.Intelligible},
		"same language on both": {Want: "sv", Have: "sv", Reason: "r", Kind: langtag.Intelligible},
	}
	sv, no := langtag.MustParse("sv"), langtag.MustParse("no")
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := langtag.WithFallbacks([]langtag.Fallback{f})
			if got := c.Prefer(sv).Compare(no); got != langtag.TierNone {
				t.Errorf("Prefer(sv).Compare(no) with a malformed entry = %v, want %v", got, langtag.TierNone)
			}
			if errs := langtag.ValidateFallbacks([]langtag.Fallback{f}); len(errs) != 1 {
				t.Errorf("ValidateFallbacks returned %d errors, want 1: %v", len(errs), errs)
			}
		})
	}
}

// TestValidateFallbacksNamesAnUnreachableSide checks that an entry whose side is not
// what Tag.Language returns is reported with that side, and that WithFallbacks does not
// read it as an entry for the wider language.
func TestValidateFallbacksNamesAnUnreachableSide(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ want, have, err string }{
		"another code for the wanted language": {"nob", "sv", `fallback 0 ("nob" -> "sv"): Want never matches: Tag.Language returns "no" for it`},
		"a script on the wanted side":          {"zh-Hant", "en", `fallback 0 ("zh-Hant" -> "en"): Want never matches: Tag.Language returns "zh" for it`},
		"upper case on the offered side":       {"ta", "EN", `fallback 0 ("ta" -> "EN"): Have never matches: Tag.Language returns "en" for it`},
		"no language on the offered side":      {"ta", "und", `fallback 0 ("ta" -> "und"): Have names no language`},
		"a blank wanted side":                  {"", "sv", `fallback 0 ("" -> "sv"): both sides must name a language`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			table := []langtag.Fallback{{Want: tc.want, Have: tc.have, Kind: langtag.SharedLiteracy, Reason: "a test entry"}}
			errs := langtag.ValidateFallbacks(table)
			if len(errs) != 1 || errs[0].Error() != tc.err {
				t.Errorf("ValidateFallbacks = %v, want [%s]", errs, tc.err)
			}
			want, _ := langtag.Parse(tc.want)
			have, _ := langtag.Parse(tc.have)
			if got := langtag.WithFallbacks(table).Prefer(want).Compare(have); got != langtag.TierNone {
				t.Errorf("WithFallbacks applies the entry: Compare = %v, want %v", got, langtag.TierNone)
			}
		})
	}
}

func TestValidateFallbacksAcceptsTheBuiltInTable(t *testing.T) {
	t.Parallel()
	if errs := langtag.ValidateFallbacks(langtag.Fallbacks()); errs != nil {
		t.Errorf("ValidateFallbacks(Fallbacks()) = %v, want nil; the shipped table must satisfy its own contract", errs)
	}
}

// TestUnusableFloorSelectsNothing is the second half of the fail-open fix.
//
// TierNone means "no relationship", so treating it as a floor accepted every
// language as a substitute for every other. It is also what ParseTier returns
// for input it does not recognise, so a mistyped configuration value was the
// most permissive setting available rather than the least.
func TestUnusableFloorSelectsNothing(t *testing.T) {
	t.Parallel()
	ta, en := langtag.MustParse("ta"), langtag.MustParse("en")
	var zero langtag.Tag

	for _, floor := range []langtag.Tier{langtag.TierNone, langtag.Tier(99)} {
		if langtag.Prefer(ta).Match(en, floor) {
			t.Errorf("Prefer(ta).Match(en, %v) = true, want false", floor)
		}
		if langtag.Prefer(zero).Match(zero, floor) {
			t.Errorf("Prefer(zero).Match(zero, %v) = true, want false", floor)
		}
		got, tier, ok := langtag.Prefer(langtag.MustParse("ca")).Best(
			[]langtag.Tag{langtag.MustParse("es")},
			func(t langtag.Tag) langtag.Tag { return t }, floor,
		)
		if ok {
			t.Errorf("Best(Prefer(ca), [es], %v) = (%v, %v, true), want ok=false; an unusable floor must not widen to the most permissive tier",
				floor, got, tier)
		}
	}
}

// TestMistypedTierFailsClosed joins the two halves: the value ParseTier hands
// back on failure must be the least permissive floor, not the most.
func TestMistypedTierFailsClosed(t *testing.T) {
	t.Parallel()
	floor, ok := langtag.ParseTier("looose")
	if ok {
		t.Fatalf("ParseTier(%q) ok = true, want false", "looose")
	}
	if langtag.Prefer(langtag.MustParse("ta")).Match(langtag.MustParse("en"), floor) {
		t.Error("a caller that ignored ParseTier's ok value got a floor that matches everything, want one that matches nothing")
	}
}

// TestZeroPreferenceFailsClosed pins the zero value's documented contract. A
// Preference nobody constructed prefers the zero Tag, so it must answer
// TierNone everywhere, explain nothing, and select nothing — without
// panicking, because every method checks the nil table before touching it
// (the zero Tag short-circuit alone would also refuse, but the nil check is
// what makes the refusal hold for a REAL want bound to a nil table below).
func TestZeroPreferenceFailsClosed(t *testing.T) {
	t.Parallel()
	var p langtag.Preference
	en := langtag.MustParse("en")
	if got := p.Compare(en); got != langtag.TierNone {
		t.Errorf("zero Preference: Compare(en) = %v, want %v", got, langtag.TierNone)
	}
	if _, ok := p.Reason(en); ok {
		t.Error("zero Preference: Reason(en) ok = true, want false")
	}
	if p.Match(en, langtag.TierSharedLiteracy) {
		t.Error("zero Preference: Match(en, shared-literacy) = true, want false")
	}
	got, tier, ok := p.Best([]langtag.Tag{en},
		func(t langtag.Tag) langtag.Tag { return t }, langtag.TierSharedLiteracy)
	if ok {
		t.Errorf("Best(zero Preference, [en], shared-literacy) = (%v, %v, true), want ok=false", got, tier)
	}
}

// A nil *Comparer must fail CLOSED: a Preference bound to a nil table judges
// nothing acceptable, rather than silently inheriting the built-in table.
// Inheriting would be a widening — the exact direction every fail-open bug in
// this library's history took — triggered by nothing louder than a nil field.
func TestNilComparerPreferenceFailsClosed(t *testing.T) {
	t.Parallel()
	var c *langtag.Comparer
	p := c.Prefer(langtag.MustParse("nb")) // a REAL want; only the table is nil
	nn := langtag.MustParse("nn")
	if got := p.Compare(nn); got != langtag.TierNone {
		t.Errorf("nil-Comparer Preference: Compare(nn) = %v, want %v (must not inherit the built-in table, which grades nb/nn %v)",
			got, langtag.TierNone, langtag.TierIntelligible)
	}
	if _, ok := p.Reason(nn); ok {
		t.Error("nil-Comparer Preference: Reason(nn) ok = true, want false")
	}
	if p.Match(nn, langtag.TierIntelligible) {
		t.Error("nil-Comparer Preference: Match(nn, intelligible) = true, want false")
	}
}

// TestFallbackEntriesCarryProvenance keeps the table auditable: Provenance is
// a field a reader can check, rather than a claim buried in Reason's prose.
func TestFallbackEntriesCarryProvenance(t *testing.T) {
	t.Parallel()
	for _, f := range langtag.Fallbacks() {
		if f.Provenance == "" {
			t.Errorf("entry %s->%s has an empty Provenance; a claim nobody can re-check is a claim nobody can maintain",
				f.Want, f.Have)
		}
		if f.Reason == "" {
			t.Errorf("entry %s->%s has an empty Reason", f.Want, f.Have)
		}
	}
}

// TestFallbackTablePage compares the pairs and kinds docs/fallback-table.md lists with
// the shipped table.
func TestFallbackTablePage(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("docs/fallback-table.md")
	if err != nil {
		t.Fatal(err)
	}
	var got, want []string
	for line := range strings.Lines(string(page)) {
		cells := strings.Split(strings.TrimSpace(line), "|")
		if len(cells) != 6 || !strings.Contains(cells[1], "`") {
			continue
		}
		got = append(got, fmt.Sprintf("%s to %s, %s",
			strings.Trim(cells[1], " `"), strings.Trim(cells[2], " `"), strings.TrimSpace(cells[3])))
	}
	for _, f := range langtag.Fallbacks() {
		want = append(want, fmt.Sprintf("%s to %s, %s", f.Want, f.Have, f.Kind))
	}
	if !slices.Equal(got, want) {
		t.Errorf("the page lists\n%s\nand Fallbacks returns\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestKindTier(t *testing.T) {
	t.Parallel()
	if got := langtag.Intelligible.Tier(); got != langtag.TierIntelligible {
		t.Errorf("Intelligible.Tier() = %v, want %v", got, langtag.TierIntelligible)
	}
	if got := langtag.SharedLiteracy.Tier(); got != langtag.TierSharedLiteracy {
		t.Errorf("SharedLiteracy.Tier() = %v, want %v", got, langtag.TierSharedLiteracy)
	}
	if got := langtag.Intelligible.String(); got != "intelligible" {
		t.Errorf("Intelligible.String() = %q, want %q", got, "intelligible")
	}
	if got := langtag.SharedLiteracy.String(); got != "shared-literacy" {
		t.Errorf("SharedLiteracy.String() = %q, want %q", got, "shared-literacy")
	}
	// An unset or unknown Kind lands on TierNone, the tier that licenses
	// nothing. Kind has no usable zero value, so an entry that forgot its Kind
	// can never default to either curated claim.
	if got := langtag.KindUnset.Tier(); got != langtag.TierNone {
		t.Errorf("KindUnset.Tier() = %v, want %v", got, langtag.TierNone)
	}
	if got := langtag.Kind(99).Tier(); got != langtag.TierNone {
		t.Errorf("Kind(99).Tier() = %v, want %v", got, langtag.TierNone)
	}
	if got := langtag.KindUnset.String(); got != "unset" {
		t.Errorf("KindUnset.String() = %q, want %q", got, "unset")
	}
	if got := langtag.Kind(99).String(); got != "unset" {
		t.Errorf("Kind(99).String() = %q, want %q", got, "unset")
	}
}

// TestExcludedFamilyStaysOutAtEveryFloor extends the shared-literacy exclusion
// to the loosest floor a caller can set. The 32 pairs in
// TestCompareExcludesSharedLiteracy are absent from the table, so no opt-in can
// reach them; this asserts that rather than assuming it.
func TestExcludedFamilyStaysOutAtEveryFloor(t *testing.T) {
	t.Parallel()
	pairs := [][2]string{
		{"ta", "en"},
		{"eu", "es"},
		{"gl", "es"},
		{"cy", "en"},
		{"be", "ru"},
		{"ku", "tr"},
		{"lb", "de"},
		{"br", "fr"},
		{"jv", "id"},
		{"gu", "hi"},
		{"af", "nl"},
		{"mk", "bg"},
		{"et", "fi"},
	}
	for _, floor := range []langtag.Tier{
		langtag.TierIdentical, langtag.TierSameLanguage, langtag.TierOtherRegion,
		langtag.TierOtherScript, langtag.TierIntelligible, langtag.TierSharedLiteracy,
	} {
		for _, p := range pairs {
			a, b := langtag.MustParse(p[0]), langtag.MustParse(p[1])
			if langtag.Prefer(a).Match(b, floor) {
				t.Errorf("Prefer(%q).Match(%q, %v) = true, want false; this pair is not in the table at any tier",
					p[0], p[1], floor)
			}
		}
	}
}

// TestConflictingEntriesKeepTheFartherTier pins the order-dependence that
// arises when a symmetric entry's reciprocal direction collides with an
// explicit one-way entry for the same pair. Overwriting would let table order
// decide how close a pair is, and would silently promote a declared
// shared-literacy claim onto the intelligible tier. The farther tier wins, so
// a later entry can only ever narrow what a floor accepts, and
// ValidateFallbacks names the conflict rather than hiding it.
func TestConflictingEntriesKeepTheFartherTier(t *testing.T) {
	t.Parallel()
	table := []langtag.Fallback{
		{Want: "ca", Have: "es", Kind: langtag.SharedLiteracy, Reason: "one-way claim"},
		{Want: "es", Have: "ca", Kind: langtag.Intelligible, Reason: "symmetric claim"},
	}
	for _, order := range [][]langtag.Fallback{table, {table[1], table[0]}} {
		c := langtag.WithFallbacks(order)
		ca, es := langtag.MustParse("ca"), langtag.MustParse("es")
		if got := c.Prefer(ca).Compare(es); got != langtag.TierSharedLiteracy {
			t.Errorf("Prefer(ca).Compare(es) = %v, want %v; the farther tier must win regardless of table order",
				got, langtag.TierSharedLiteracy)
		}
	}
	conflict := func(first, second int) string {
		return fmt.Sprintf(`fallbacks %d and %d both claim "ca" -> "es", at shared-literacy and intelligible; the farther tier wins`, first, second)
	}
	if errs := langtag.ValidateFallbacks(table); len(errs) != 1 || errs[0].Error() != conflict(0, 1) {
		t.Errorf("ValidateFallbacks = %v, want [%s]", errs, conflict(0, 1))
	}
	malformed := langtag.Fallback{Want: "sv", Have: "sv", Reason: "self", Kind: langtag.Intelligible}
	if errs := langtag.ValidateFallbacks(append([]langtag.Fallback{malformed}, table...)); len(errs) != 2 || errs[1].Error() != conflict(1, 2) {
		t.Errorf("ValidateFallbacks after a malformed entry = %v, want it and [%s]", errs, conflict(1, 2))
	}
}

// TestComparerMatchHonorsTheFloorContract pins that a caller using a custom
// table has Match too, not only Compare: without it a caller would
// re-implement the floor comparison and could re-introduce the fail-open bug
// Match already guards against.
func TestComparerMatchHonorsTheFloorContract(t *testing.T) {
	t.Parallel()
	c := langtag.WithFallbacks(langtag.Fallbacks())
	nob, nn := langtag.MustParse("nob"), langtag.MustParse("nn")
	ta, en := langtag.MustParse("ta"), langtag.MustParse("en")

	if !c.Prefer(nob).Match(nn, langtag.TierIntelligible) {
		t.Error("Comparer.Prefer(nob).Match(nn, intelligible) = false, want true")
	}
	if c.Prefer(nob).Match(nn, langtag.TierOtherScript) {
		t.Error("Comparer.Prefer(nob).Match(nn, other-script) = true, want false")
	}
	for _, floor := range []langtag.Tier{langtag.TierNone, langtag.Tier(99)} {
		if c.Prefer(ta).Match(en, floor) {
			t.Errorf("Comparer.Prefer(ta).Match(en, %v) = true, want false; an unusable floor must match nothing", floor)
		}
	}
}
