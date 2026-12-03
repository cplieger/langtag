package cldr

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"slices"
	"strings"
	"testing"
)

// pathCall is one call the publication path makes, registered at the use
// site TestEveryPublicationPathCallIsRegistered matches against the
// package's source: in is the function holding it, call the callee as the
// source writes it. Exactly one of the verdict fields says what its error
// is, so a call reaching the path without a verdict fails that test rather
// than leaving the fault table a row short.
type pathCall struct {
	in, call string
	// builds pins a fragment of the message an error constructor writes,
	// since two calls of one name in one function are told apart by their
	// position alone and the fragment is what ties each to its own refusal.
	builds string
	// rows names the cases of errReturns that fail this call; perDest
	// marks one reached once per destination, whose rows must cross the
	// first destination with a later one.
	rows    []string
	perDest bool
	// One of these holds instead, checked by TestEveryPathCallHasOneVerdict.
	// delegates names the walked function whose entries hold the error,
	// which for a closure is the function returning it rather than the
	// variable it is called through.
	delegates string // the error is that function's own, registered under it
	wraps     string // an error constructor over the call it names
	noSeam    string // fallible, with no seam a test can fail
	discarded string // fallible, its error dropped by design
	noError   bool   // returns no error
}

// pathSite is one call the walk found in the source: the callee as the
// source writes it, and its arguments as source text, which is what a
// registered builds fragment is checked against.
type pathSite struct{ callee, args string }

// errorConstructors write their own message rather than passing on a
// failing call's, so every entry registering one pins a fragment of what it
// writes and no entry registering anything else does. A spelling missing
// here is caught by the rule that every wrapping entry pins a fragment,
// whatever its callee.
var errorConstructors = map[string]bool{"fmt.Errorf": true, "errors.New": true}

// purePathCalls cannot fail: path arithmetic, the file-mode accessors, the
// two comparisons and the two error helpers that only inspect or combine.
// Every other callee, the error constructor included, needs a
// publicationPath entry, which is what makes a refusal the code constructs
// itself a registered error return rather than an invisible one.
var purePathCalls = map[string]bool{
	"filepath.Join":       true,
	"filepath.FromSlash":  true,
	"filepath.Dir":        true,
	"filepath.Base":       true,
	"errors.Is":           true,
	"errors.Join":         true,
	"bytes.Equal":         true,
	"slices.Contains":     true,
	"fi.Mode":             true,
	"fi.Mode().IsRegular": true,
}

// publicationPath registers every call WriteFiles' publication path makes,
// in the order the source makes them, and is the fault table's source: the
// rows named here are the cases errReturns has to hold, and their total is
// the enumeration's count.
var publicationPath = []pathCall{
	{in: "WriteFiles", call: "lockRoot", delegates: "lockRoot"},
	{in: "WriteFiles", call: "unlock", delegates: "lockRoot"},
	{in: "WriteFiles", call: "destinations", delegates: "destinations"},
	{in: "WriteFiles", call: "sweepStaged", delegates: "sweepStaged"},
	{in: "WriteFiles", call: "stageAll", delegates: "stageAll"},
	{in: "WriteFiles", call: "remove", discarded: "the staged file it removes holds a body that was never published, and the next publication sweeps what is left"},
	{in: "WriteFiles", call: "publish", delegates: "publish"},

	{in: "lockRoot", call: "createNew", rows: []string{"taking the lock"}},
	{in: "lockRoot", call: "fmt.Errorf", builds: "publication lock", wraps: "createNew"},
	{in: "lockRoot", call: "f.Close", discarded: "the lock's body is empty and the lock file exists from the create, which is what the next run refuses under"},
	{in: "lockRoot", call: "remove", rows: []string{"releasing the lock"}},
	{in: "lockRoot", call: "fmt.Errorf", builds: "the next generator run refuses under it", wraps: "remove"},
	{in: "lockRoot", call: "syncDir", rows: []string{"persisting the lock's removal"}},
	{in: "lockRoot", call: "syncDir", rows: []string{"persisting the lock"}},
	{in: "lockRoot", call: "release", delegates: "lockRoot"},

	{in: "destinations", call: "replaceable", delegates: "replaceable"},

	{in: "replaceable", call: "lstat", perDest: true, rows: []string{"validating the first destination", "validating a later destination"}},
	{in: "replaceable", call: "fmt.Errorf", builds: "is absent and this update was built from its bytes", perDest: true, rows: []string{"refusing the first absent destination its update came from", "refusing a later absent destination its update came from"}},
	{in: "replaceable", call: "fmt.Errorf", builds: "is not a regular file", perDest: true, rows: []string{"refusing the first destination as a non-regular file", "refusing a later destination as a non-regular file"}},
	{in: "replaceable", call: "readFile", perDest: true, rows: []string{"reading the first destination", "reading a later destination"}},
	{in: "replaceable", call: "fmt.Errorf", builds: "no longer holds the bytes this update was built from", perDest: true, rows: []string{"refusing the first destination its update did not come from", "refusing a later destination its update did not come from"}},

	{in: "sweepStaged", call: "remove", perDest: true, rows: []string{"sweeping the first destination's staged leftover", "sweeping a later destination's staged leftover"}},
	{in: "sweepStaged", call: "stagedName", noError: true},

	{in: "stageAll", call: "stage", delegates: "stage"},

	{in: "stage", call: "stagedName", noError: true},
	{in: "stage", call: "createNew", perDest: true, rows: []string{"staging the first body", "staging a later body"}},
	{in: "stage", call: "f.Write", noSeam: "a method on the handle createNew returned, not one of the package seams arm swaps"},
	{in: "stage", call: "chmod", perDest: true, rows: []string{"setting the first staged file's mode", "setting a later staged file's mode"}},
	{in: "stage", call: "f.Sync", noSeam: "a method on the handle createNew returned, not one of the package seams arm swaps"},
	{in: "stage", call: "f.Close", noSeam: "a method on the handle createNew returned, not one of the package seams arm swaps"},
	{in: "stage", call: "remove", discarded: "it removes the staged file this failure abandoned, and the next publication sweeps what is left"},

	{in: "publish", call: "keep", delegates: "keep"},
	{in: "publish", call: "putBack", delegates: "putBack"},
	{in: "publish", call: "persistAll", delegates: "persistAll"},
	{in: "publish", call: "putBack", delegates: "putBack"},
	{in: "publish", call: "rename", perDest: true, rows: []string{"installing the first staged file", "installing a later staged file"}},
	{in: "publish", call: "putBack", delegates: "putBack"},
	{in: "publish", call: "persistAll", delegates: "persistAll"},
	{in: "publish", call: "putBack", delegates: "putBack"},
	{in: "publish", call: "dropBackups", delegates: "dropBackups"},
	{in: "publish", call: "persistAll", delegates: "persistAll"},

	{in: "keep", call: "heldBackup", delegates: "heldBackup"},
	{in: "keep", call: "backupName", noError: true},
	{in: "keep", call: "fmt.Errorf", builds: "cannot be kept beside it", perDest: true, rows: []string{"refusing the first destination's non-regular backup", "refusing a later destination's non-regular backup"}},
	{in: "keep", call: "remove", perDest: true, rows: []string{"replacing the first destination's leftover backup", "replacing a later destination's leftover backup"}},
	{in: "keep", call: "link", perDest: true, rows: []string{"keeping the first destination aside", "keeping a later destination aside"}},

	{in: "heldBackup", call: "backupName", noError: true},
	{in: "heldBackup", call: "lstat", perDest: true, rows: []string{"reading the first destination's backup name", "reading a later destination's backup name"}},
	{in: "heldBackup", call: "fmt.Errorf", builds: "which republishing would destroy", wraps: "lstat"},

	{in: "putBack", call: "remove", perDest: true, rows: []string{"removing the first destination during rollback", "removing a later destination during rollback"}},
	{in: "putBack", call: "rename", perDest: true, rows: []string{"restoring the first destination during rollback", "restoring a later destination during rollback"}},
	{in: "putBack", call: "fmt.Errorf", builds: "still holds", wraps: "rename"},
	{in: "putBack", call: "remove", perDest: true, rows: []string{"dropping the first restored destination's backup name", "dropping a later restored destination's backup name"}},
	{in: "putBack", call: "fmt.Errorf", builds: "a second name for", wraps: "remove"},
	{in: "putBack", call: "persistAll", delegates: "persistAll"},

	{in: "dropBackups", call: "remove", perDest: true, rows: []string{"dropping the first destination's backup", "dropping a later destination's backup"}},
	{in: "dropBackups", call: "fmt.Errorf", builds: "the set is published", wraps: "remove"},

	{in: "persistAll", call: "parents", noError: true},
	{in: "persistAll", call: "syncDir", rows: []string{"persisting the kept backups", "persisting the installed set", "persisting the dropped backups", "persisting the rollback"}},

	{in: "persistDir", call: "openRead", rows: []string{"opening a directory to persist its entries"}},
	{in: "persistDir", call: "fmt.Errorf", builds: "a crash loses what", wraps: "openRead"},
	{in: "persistDir", call: "f.Sync", noSeam: "a method on the handle openRead returned, not one of the package seams arm swaps"},
	{in: "persistDir", call: "f.Close", noSeam: "a method on the handle openRead returned, not one of the package seams arm swaps"},
	{in: "persistDir", call: "fmt.Errorf", builds: "entries are not persisted after", wraps: "f.Sync"},
}

// seamOf maps a registered callee to the name arm fails it under, so a row
// can be checked to fail the call it is filed against.
var seamOf = map[string]string{
	"rename":    "rename",
	"remove":    "remove",
	"lstat":     "lstat",
	"link":      "link",
	"openRead":  "open",
	"readFile":  "read",
	"createNew": "create",
	"chmod":     "chmod",
	"syncDir":   "syncdir",
}

// goBuiltins are the builtin calls the walk skips, since none reaches the
// filesystem or returns an error.
var goBuiltins = map[string]bool{
	"append": true, "cap": true, "clear": true, "close": true, "copy": true,
	"delete": true, "len": true, "make": true, "max": true, "min": true,
	"new": true, "panic": true, "print": true, "println": true, "recover": true,
}

// walkPublicationPath parses the package's non-test files and returns, for
// every function reachable from WriteFiles, the call sites it holds in
// source order, skipping builtins, immediately called function literals and
// purePathCalls. The function names come back in the order the walk reaches
// them. Only a function this package declares with no receiver is walked,
// so a path step added as a method has no walked body and fails the
// delegation check rather than hiding its own calls. A call through a
// package-level variable the package initialises to one of its own
// functions walks that function, so a seam's implementation enumerates its
// calls like any other step.
func walkPublicationPath(t *testing.T) (order []string, calls map[string][]pathSite) {
	t.Helper()
	fset := token.NewFileSet()
	decls := map[string]*ast.FuncDecl{}
	seams := map[string]string{}
	sources, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range sources {
		name := src.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Body != nil {
				decls[fd.Name.Name] = fd
			}
			if gd, ok := d.(*ast.GenDecl); ok && gd.Tok == token.VAR {
				collectSeams(gd, seams)
			}
		}
	}
	if decls["WriteFiles"] == nil {
		t.Fatal("the package declares no WriteFiles, so the publication path has no entry point to walk")
	}
	calls = map[string][]pathSite{}
	seen := map[string]bool{}
	var walk func(string)
	walk = func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		order = append(order, name)
		calls[name] = []pathSite{}
		next := []string{}
		ast.Inspect(decls[name].Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if _, lit := call.Fun.(*ast.FuncLit); lit {
				return true
			}
			callee := types.ExprString(call.Fun)
			if id, ident := call.Fun.(*ast.Ident); ident {
				target := id.Name
				if decls[target] == nil {
					target = seams[id.Name]
				}
				if decls[target] != nil {
					next = append(next, target)
				} else if goBuiltins[id.Name] {
					return true
				}
			}
			if !purePathCalls[callee] {
				args := make([]string, 0, len(call.Args))
				for _, a := range call.Args {
					args = append(args, types.ExprString(a))
				}
				calls[name] = append(calls[name], pathSite{callee: callee, args: strings.Join(args, ", ")})
			}
			return true
		})
		for _, n := range next {
			walk(n)
		}
	}
	walk("WriteFiles")
	return order, calls
}

// collectSeams records every package-level variable the declaration
// initialises to a bare identifier, the shape a swappable seam over one of
// the package's own functions takes.
func collectSeams(gd *ast.GenDecl, seams map[string]string) {
	for _, spec := range gd.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok || len(vs.Names) != len(vs.Values) {
			continue
		}
		for i, name := range vs.Names {
			if id, ok := vs.Values[i].(*ast.Ident); ok {
				seams[name.Name] = id.Name
			}
		}
	}
}

// TestEveryPublicationPathCallIsRegistered walks the package's non-test
// files and checks publicationPath lists every call the path makes, in
// order, that each error constructor's entry pins a fragment of the message
// that call writes and of no sibling's, and that every delegated error
// belongs to a function the walk reached. A filesystem call added to the
// path without a verdict fails here, so the fault table cannot shrink by
// omission.
func TestEveryPublicationPathCallIsRegistered(t *testing.T) {
	t.Parallel()
	order, calls := walkPublicationPath(t)
	registered := map[string][]pathCall{}
	for _, c := range publicationPath {
		registered[c.in] = append(registered[c.in], c)
	}
	for _, fn := range order {
		sites := calls[fn]
		made := make([]string, len(sites))
		for i, s := range sites {
			made[i] = s.callee
		}
		entries := registered[fn]
		if len(entries) == 0 && len(made) > 0 {
			t.Errorf("%s is in the publication path and calls %v, and publicationPath registers none of it", fn, made)
			continue
		}
		listed := make([]string, len(entries))
		for i, c := range entries {
			listed[i] = c.call
		}
		if !slices.Equal(listed, made) {
			t.Errorf("publicationPath for %s = %v, want the calls the package's source makes, %v: register every call at its use site", fn, listed, made)
			continue
		}
		for i, c := range entries {
			if c.builds == "" {
				continue
			}
			if !strings.Contains(sites[i].args, c.builds) {
				t.Errorf("%s's call to %s pins the fragment %q and writes (%s): a second call of that name in one function is told apart by position alone, so the fragment has to be the one this call builds", fn, c.call, c.builds, sites[i].args)
			}
			pinned := 0
			for _, s := range sites {
				if s.callee == c.call && strings.Contains(s.args, c.builds) {
					pinned++
				}
			}
			if pinned != 1 {
				t.Errorf("%s's call to %s pins the fragment %q, which %d of its %s calls write: an ambiguous fragment leaves those calls interchangeable, so pin one only this call builds", fn, c.call, c.builds, pinned, c.call)
			}
		}
	}
	for fn := range registered {
		if !slices.Contains(order, fn) {
			t.Errorf("publicationPath registers %s, which WriteFiles' path does not reach: delete its entries", fn)
		}
	}
	for _, c := range publicationPath {
		if c.delegates == "" {
			continue
		}
		if !slices.Contains(order, c.delegates) {
			t.Errorf("%s's call to %s delegates its error to %s, which the walk does not reach, so that function's own calls are enumerated nowhere: declare the path step as a function of this package, or file the call's rows under it", c.in, c.call, c.delegates)
			continue
		}
		if c.delegates != c.call && slices.Contains(order, c.call) {
			t.Errorf("%s's call to %s delegates its error to %s, and %s is itself a walked function whose entries hold its errors: a delegate names its own callee, which only a call the walk cannot resolve to a declaration may depart from", c.in, c.call, c.delegates, c.call)
		}
	}
}

// TestEveryPathCallHasOneVerdict checks each registered call says exactly
// one thing about its error, since a call with none is an error return
// nobody classified and a call with two is a contradiction, and that a
// pinned message fragment sits on an error constructor and nowhere else.
func TestEveryPathCallHasOneVerdict(t *testing.T) {
	t.Parallel()
	for _, c := range publicationPath {
		verdicts := []string{}
		if len(c.rows) > 0 {
			verdicts = append(verdicts, "rows")
		}
		for name, set := range map[string]string{"delegates": c.delegates, "wraps": c.wraps, "noSeam": c.noSeam, "discarded": c.discarded} {
			if set != "" {
				verdicts = append(verdicts, name)
			}
		}
		if c.noError {
			verdicts = append(verdicts, "noError")
		}
		slices.Sort(verdicts)
		if len(verdicts) != 1 {
			t.Errorf("%s's call to %s has verdicts %v, want exactly one: rows, delegates, wraps, noSeam, discarded or noError", c.in, c.call, verdicts)
		}
		if c.perDest && len(c.rows) == 0 {
			t.Errorf("%s's call to %s is marked perDest with no rows, so nothing crosses it with a destination", c.in, c.call)
		}
		if errorConstructors[c.call] && c.builds == "" {
			t.Errorf("%s's call to %s builds its own message and its entry pins no fragment of it, so another call of that name in %s could take its rows with nothing failing", c.in, c.call, c.in)
		}
		if c.wraps != "" && c.builds == "" {
			t.Errorf("%s's call to %s wraps %s's error, so it writes a message of its own and its entry pins no fragment of it: pin one whatever the constructor is spelled", c.in, c.call, c.wraps)
		}
		if !errorConstructors[c.call] && c.builds != "" {
			t.Errorf("%s's call to %s pins the message fragment %q and builds no message of its own", c.in, c.call, c.builds)
		}
	}
}

// TestFaultTableComesFromThePublicationPath derives the enumeration from
// publicationPath: every registered row is a case of errReturns, every case
// is claimed by exactly one registered call, a per-destination call is
// crossed with the first destination and a later one, and a row with faults
// fails the call it is filed under. The count it logs is the derivation.
func TestFaultTableComesFromThePublicationPath(t *testing.T) {
	t.Parallel()
	cases := map[string]errReturn{}
	for _, c := range errReturns() {
		if _, dup := cases[c.name]; dup {
			t.Fatalf("errReturns holds two cases named %q", c.name)
		}
		cases[c.name] = c
	}
	claimed := map[string]string{}
	perPublication, crossed, crossedTwice, total := 0, 0, 0, 0
	for _, c := range publicationPath {
		if len(c.rows) == 0 {
			continue
		}
		total += len(c.rows)
		switch {
		case !c.perDest:
			perPublication += len(c.rows)
		case len(c.rows) == 2:
			crossed++
		case len(c.rows) == 4:
			crossedTwice++
		default:
			t.Errorf("%s's call to %s is reached per destination and has %d rows, want two per path it is reached on", c.in, c.call, len(c.rows))
		}
		first, later := 0, 0
		for _, row := range c.rows {
			if by, dup := claimed[row]; dup {
				t.Errorf("%q is claimed by %s's call to %s and by %s", row, c.in, c.call, by)
			}
			claimed[row] = c.in + "'s call to " + c.call
			got, ok := cases[row]
			if !ok {
				t.Errorf("%s's call to %s names the case %q, which errReturns does not hold", c.in, c.call, row)
				continue
			}
			switch {
			case strings.Contains(row, "the first"):
				first++
			case strings.Contains(row, "a later"):
				later++
			}
			if seam, swapped := seamOf[c.call]; swapped && len(got.faults) > 0 {
				if !slices.ContainsFunc(got.faults, func(f fault) bool { return f.call == seam }) {
					t.Errorf("the case %q fails %v, and it is filed under %s's call to %s, which arm fails as %q", row, got.faults, c.in, c.call, seam)
				}
			}
		}
		if c.perDest && (first != len(c.rows)/2 || later != len(c.rows)/2) {
			t.Errorf("%s's call to %s has %d rows at the first destination and %d at a later one, want %d each: it is reached once per destination", c.in, c.call, first, later, len(c.rows)/2)
		}
	}
	for name := range cases {
		if _, ok := claimed[name]; !ok {
			t.Errorf("errReturns holds the case %q, which no registered call claims: file it under the error return it fails", name)
		}
	}
	if total != len(cases) {
		t.Errorf("publicationPath names %d rows and errReturns holds %d cases, want them equal", total, len(cases))
	}
	t.Logf("the fault table is %d cases: %d error returns run once per publication and %d are crossed with the first destination and a later one, so %d + %d*2 = %d",
		len(cases), perPublication, crossed, perPublication, crossed, total)
	if crossedTwice != 0 {
		t.Logf("%d error returns are reached on two paths and crossed on both", crossedTwice)
	}
}

// TestExcludedPathCallsAreNamed checks every call the fault table cannot
// reach carries its reason, so the exclusions are read off the registry
// rather than trusted to a list.
func TestExcludedPathCallsAreNamed(t *testing.T) {
	t.Parallel()
	excluded := []string{}
	for _, c := range publicationPath {
		if c.noSeam != "" || c.discarded != "" {
			excluded = append(excluded, c.in+"'s "+c.call)
		}
	}
	want := []string{
		"WriteFiles's remove", "lockRoot's f.Close",
		"stage's f.Write", "stage's f.Sync", "stage's f.Close", "stage's remove",
		"persistDir's f.Sync", "persistDir's f.Close",
	}
	slices.Sort(excluded)
	slices.Sort(want)
	if !slices.Equal(excluded, want) {
		t.Errorf("the calls no case reaches are %v, want %v: errReturns' doc comment names that set", excluded, want)
	}
}
