package langtag

import "fmt"

// Comparer holds the fallback table a [Preference] is judged against. Use one
// when the built-in cross-language judgments do not suit the deployment: build
// it with [WithFallbacks], then bind a wanted language to it with
// [Comparer.Prefer]. [Prefer] binds against the built-in table.
//
// A Comparer is immutable after construction and safe for concurrent use.
type Comparer struct {
	// fallbacks maps a wanted language subtag to every language that may stand
	// in for it, flattened from the directed table at construction so a lookup
	// is one map hit rather than a scan. The value carries the tier the entry
	// produces alongside its reason, because the two kinds of entry land on
	// different tiers.
	fallbacks map[string]map[string]fallbackHit
}

// fallbackHit is what a table lookup yields: which tier the substitution sits
// at, and the argument for it.
type fallbackHit struct {
	reason string
	tier   Tier
}

// defaultComparer carries the built-in table. Built once at init because the
// flattening is pure and the result is read-only.
var defaultComparer = WithFallbacks(builtinFallbacks)

// Default returns the Comparer backed by the built-in table.
func Default() *Comparer { return defaultComparer }

// WithFallbacks returns a Comparer using f instead of the built-in
// cross-language table; nil or empty disables both cross-language tiers.
// Entries name languages as [Tag.Language] reports them ("no", not "nb").
// A malformed entry is dropped, so a mistake removes a substitution instead
// of licensing one: no language on a side, one language on both, a side that is
// not what [Tag.Language] returns, or an unset or unknown Kind. An entry's Kind
// decides its direction: an [Intelligible] entry also applies from Have to Want,
// a [SharedLiteracy] entry does not.
// [ValidateFallbacks] reports which entries were dropped and why. Two entries
// for one ordered pair keep the farther tier, and the earlier entry's reason on
// a tie.
func WithFallbacks(f []Fallback) *Comparer {
	c := &Comparer{fallbacks: make(map[string]map[string]fallbackHit, len(f))}
	add := func(want, have, reason string, tier Tier) {
		if c.fallbacks[want] == nil {
			c.fallbacks[want] = make(map[string]fallbackHit, 2)
		}
		// Two entries can name one ordered pair, most easily when a symmetric
		// entry's reciprocal direction collides with an explicit one-way entry
		// for the same pair. Keep the FARTHER tier, so a later entry can only
		// ever narrow what a floor accepts. Overwriting would let table order
		// decide how close a pair is, and would silently promote a declared
		// shared-literacy claim onto the intelligible tier.
		if prev, exists := c.fallbacks[want][have]; exists && prev.tier >= tier {
			return
		}
		c.fallbacks[want][have] = fallbackHit{reason: reason, tier: tier}
	}
	for _, e := range f {
		if fallbackError(e) != "" {
			continue
		}
		tier := e.Kind.Tier()
		add(e.Want, e.Have, e.Reason, tier)
		if e.Kind == Intelligible {
			add(e.Have, e.Want, e.Reason, tier)
		}
	}
	return c
}

// ValidateFallbacks reports why each rejected entry in f was rejected, in
// order, and returns nil when every entry is usable. [WithFallbacks] drops the
// same entries silently, because a table is configuration rather than a
// runtime input; this is the way to find out what it dropped.
func ValidateFallbacks(f []Fallback) []error {
	var errs []error
	for i, e := range f {
		if msg := fallbackError(e); msg != "" {
			errs = append(errs, fmt.Errorf("fallback %d (%q -> %q): %s", i, e.Want, e.Have, msg))
		}
	}
	return append(errs, conflictingPairs(f)...)
}

// conflictingPairs reports ordered pairs that more than one entry in f claims at
// different tiers. Such a table is order-dependent, so the conflict is surfaced
// rather than resolved silently, even though WithFallbacks resolves it
// conservatively.
func conflictingPairs(f []Fallback) []error {
	type claim struct {
		tier  Tier
		index int
	}
	seen := make(map[[2]string]claim, len(f)*2)
	var errs []error
	record := func(want, have string, tier Tier, index int) {
		key := [2]string{want, have}
		if prev, exists := seen[key]; exists && prev.tier != tier {
			errs = append(errs, fmt.Errorf(
				"fallbacks %d and %d both claim %q -> %q, at %v and %v; the farther tier wins",
				prev.index, index, want, have, prev.tier, tier,
			))
			return
		}
		seen[key] = claim{tier: tier, index: index}
	}
	for i, e := range f {
		if fallbackError(e) != "" {
			continue
		}
		record(e.Want, e.Have, e.Kind.Tier(), i)
		if e.Kind == Intelligible {
			record(e.Have, e.Want, e.Kind.Tier(), i)
		}
	}
	return errs
}

// fallbackError returns the reason an entry is unusable, or the empty string
// when it is fine. The rules are enforced here rather than only asserted in a
// test, so a caller-supplied table is held to the same contract as the
// built-in one.
func fallbackError(e Fallback) string {
	switch {
	case e.Want == "" || e.Have == "":
		return "both sides must name a language"
	case e.Want == e.Have:
		// Identical languages already match at TierIdentical or
		// TierSameLanguage, so such an entry could only ever be noise.
		return "both sides name the same language"
	case e.Kind == KindUnset:
		return "Kind must be set"
	case e.Kind != Intelligible && e.Kind != SharedLiteracy:
		return "unknown Kind"
	}
	if msg := keyError("Want", e.Want); msg != "" {
		return msg
	}
	return keyError("Have", e.Have)
}

// keyError returns why key, the side of an entry called side, never equals a
// [Tag.Language], which entries are looked up by, or the empty string when it can.
func keyError(side, key string) string {
	t, ok := Parse(key)
	switch {
	case !ok:
		return side + " names no language"
	case t.Language() != key:
		return fmt.Sprintf("%s never matches: Tag.Language returns %q for it", side, t.Language())
	default:
		return ""
	}
}

// Preference is the language a person chose, bound to the fallback table that
// judges substitutes for it; build one with [Prefer] or [Comparer.Prefer].
// Cross-language entries are directed (a Catalan viewer accepts Spanish, not
// the reverse), so p.Compare(have) reads as the choice judging the offer.
//
// The zero Preference, and one built from a nil *Comparer, fail closed:
// Compare answers [TierNone] for every input, Reason answers ok=false, and
// Match and Best select nothing.
type Preference struct {
	c    *Comparer
	want Tag
}

// Prefer binds want, the language a person chose, to the built-in
// cross-language table. Use [Comparer.Prefer] to judge against a custom table
// instead.
func Prefer(want Tag) Preference { return Preference{want: want, c: defaultComparer} }

// Prefer binds want, the language a person chose, to this Comparer's table.
func (c *Comparer) Prefer(want Tag) Preference { return Preference{want: want, c: c} }

// Compare reports how far the available tag have sits from the preferred
// language: the person's choice judging the offer. A Preference holding a nil
// table (possible only through a nil *Comparer, since [Prefer] binds the
// built-in one) answers [TierNone] for every input: fail closed, never widen.
func (p Preference) Compare(have Tag) Tier {
	if p.c == nil {
		return TierNone
	}
	return p.c.compare(p.want, have)
}

// Reason returns the recorded justification for the cross-language
// substitution that accepting have would be, and ok=false when the pair is not
// one. Intended for explaining a surprising choice in a log line or a
// user-facing message. A nil-table Preference answers ok=false for every
// input, matching Compare's fail-closed direction.
func (p Preference) Reason(have Tag) (string, bool) {
	if p.c == nil {
		return "", false
	}
	return p.c.reason(p.want, have)
}

// Match reports whether have is an acceptable stand-in for the preferred
// language at or within floor.
//
// [TierNone] is not a usable floor and always reports false. It means "no
// relationship", so accepting it as a floor would accept every language as a
// substitute for every other. That matters because it is also what [ParseTier]
// returns for input it does not recognise: a mistyped configuration value
// therefore matches nothing rather than everything.
func (p Preference) Match(have Tag, floor Tier) bool {
	if floor >= TierNone {
		return false
	}
	return p.Compare(have) <= floor
}

// Want returns the language this Preference was constructed with, so a caller
// holding only the Preference (the build-once idiom) can still log or display
// what was asked for.
func (p Preference) Want() Tag { return p.want }

// String renders the preference for a log line: the wanted tag's canonical
// form, or "<none>" for the zero Preference. The bound table is deliberately
// not rendered — two tables have no short faithful spelling.
func (p Preference) String() string {
	if p.want.IsZero() {
		return "<none>"
	}
	return p.want.String()
}

// Best returns every candidate at the closest tier within floor, that tier,
// and whether anything matched. Ranking within the tier (codec, flags, score)
// is the caller's; input order is preserved so a tie-break stays
// deterministic. tagOf extracts a candidate's language; a zero Tag never
// matches. A floor of [TierNone] or beyond selects nothing.
//
// Best is a generic method (Go 1.27), so it satisfies no interface; wrap it
// in a non-generic method to abstract over selection strategies.
func (p Preference) Best[T any](candidates []T, tagOf func(T) Tag, floor Tier) (out []T, tier Tier, ok bool) {
	if floor >= TierNone {
		return nil, TierNone, false
	}
	best := TierNone
	for _, cand := range candidates {
		t := p.Compare(tagOf(cand))
		if t > floor {
			continue
		}
		switch {
		case t < best:
			best = t
			clear(out) // the caller keeps the array, and a replaced candidate must not stay in it
			out = append(out[:0], cand)
		case t == best:
			out = append(out, cand)
		}
	}
	if best > floor {
		return nil, TierNone, false
	}
	return out, best, true
}

// compare reports how far the available tag have sits from the wanted tag
// want. The directional hazard the public surface exists to prevent lives
// here, in one unexported place: every exported door routes through a
// [Preference], which named the wanted Tag when it was constructed.
func (c *Comparer) compare(want, have Tag) Tier {
	// A tag that names no language cannot justify a substitution, and that
	// includes two of them: "undetermined" equals "undetermined" as a string
	// while telling us nothing about what either track contains.
	if want.IsZero() || have.IsZero() {
		return TierNone
	}
	if want.canon == have.canon {
		return TierIdentical
	}
	if want.macroBase == have.macroBase {
		// One language. Either it is written the same way and only the region
		// differs, which matters only across a CLDR cluster, or the script
		// differs, which is usually real work. Two exceptions are no barrier:
		// a language written in two scripts whose readers are taught both,
		// and an unknown script, which claims no difference.
		if want.script == have.script || want.script == unknownScript || have.script == unknownScript ||
			scriptsReadAsOne(want.macroBase, want.script, have.script) {
			if acrossCluster(want, have) {
				return TierOtherRegion
			}
			return TierSameLanguage
		}
		return TierOtherScript
	}
	if hit, ok := c.fallbacks[want.macroBase][have.macroBase]; ok {
		return hit.tier
	}
	return TierNone
}

// reason returns the recorded justification for the want -> have substitution,
// and ok=false when the pair is not a cross-language entry.
func (c *Comparer) reason(want, have Tag) (string, bool) {
	hit, ok := c.fallbacks[want.macroBase][have.macroBase]
	return hit.reason, ok
}
