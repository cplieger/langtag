package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/cplieger/langtag/v3/internal/cldr"
)

type release struct {
	TagName    string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

// A fakeGitHub whose latest is "" fails the test if the latest release is read.
type fakeGitHub struct {
	t        *testing.T
	latest   string
	releases []release
	status   int

	mu    sync.Mutex
	auths []string
}

func (f *fakeGitHub) serve() github {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.auths = append(f.auths, r.Header.Get("Authorization"))
		f.mu.Unlock()
		if f.status != 0 {
			w.WriteHeader(f.status)
			return
		}
		switch r.URL.Path {
		case "/repos/unicode-org/cldr/releases/latest":
			if f.latest == "" {
				f.t.Error("read the latest CLDR release, want the -release tag used")
			}
			_ = json.NewEncoder(w).Encode(release{TagName: f.latest})
		case "/repos/unicode-org/cldr-json/releases":
			page, err := strconv.Atoi(r.URL.Query().Get("page"))
			if err != nil || r.URL.Query().Get("per_page") != strconv.Itoa(perPage) {
				f.t.Errorf("listed %s, want per_page=%d and a page number", r.URL, perPage)
			}
			lo := min((page-1)*perPage, len(f.releases))
			_ = json.NewEncoder(w).Encode(f.releases[lo:min(lo+perPage, len(f.releases))])
		default:
			http.NotFound(w, r)
		}
	}))
	f.t.Cleanup(srv.Close)
	return github{base: srv.URL, token: "test-token"}
}

// nextMajor is the CLDR major release after the pin, so a test that needs a
// newer release still has one after a refresh moves the pin.
var nextMajor = func() int {
	major, err := strconv.Atoi(strings.Split(cldr.Release, "-")[1])
	if err != nil {
		panic(fmt.Sprintf("cldr.Release %q: %v", cldr.Release, err))
	}
	return major + 1
}()

// next is the CLDR release tag after the pin.
var next = fmt.Sprintf("release-%d", nextMajor)

// nextJSON is the cldr-json tag <nextMajor>.<rest>, a release packaging next
// when rest is 0.<patch>.
func nextJSON(rest string) string { return fmt.Sprintf("%d.%s", nextMajor, rest) }

func published(tags ...string) []release {
	out := make([]release, len(tags))
	for i, tag := range tags {
		out[i] = release{TagName: tag}
	}
	return out
}

type fakeGo struct {
	report string
	writes map[string][]string
	fail   string
	calls  []string
}

func (g *fakeGo) run(_ context.Context, root string, stdout io.Writer, env []string, args ...string) error {
	call := strings.Join(append(slices.Clone(env), args...), " ")
	g.calls = append(g.calls, call)
	if args[0] == "-C" {
		args = args[2:]
	}
	step := args[0]
	if args[0] == "run" {
		step = args[1]
	}
	if step == g.fail {
		return fmt.Errorf("go %s: exit status 1", strings.Join(args, " "))
	}
	if step == "./likely" {
		_, err := io.WriteString(stdout, g.report)
		return err
	}
	for _, path := range g.writes[step] {
		content := []byte("new " + path)
		if path == cldr.Registry.CopyPath() {
			var err error
			if content, err = os.ReadFile(args[slices.Index(args, "-registry-file")+1]); err != nil {
				return err
			}
		}
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(path)), content, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// atThePin returns a body for path whose header names the pin, which is
// what a finished regeneration leaves. A generated file carrying no header
// keeps a plain body, since nothing in it names a release.
func atThePin(path string) []byte {
	g, ok := cldr.GeneratedFile(path)
	if !ok {
		return []byte("old " + path)
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s Code generated; DO NOT EDIT.\n\n", g.Comment)
	for _, line := range g.HeaderLines() {
		b.WriteString(line + "\n")
	}
	fmt.Fprintf(&b, "\nold %s\n", path)
	return b.Bytes()
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, path := range generated {
		p := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		content := atThePin(path)
		if path == cldr.Registry.CopyPath() {
			var err error
			if content, err = pinnedRegistry(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(p, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	iso, err := cldr.ReadCopy("../../..", cldr.ISO6392)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(cldr.ISO6392.CopyPath())), iso, 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func movingGo() *fakeGo {
	return &fakeGo{
		report: "### Script table: changed rows (1)\n",
		writes: map[string][]string{
			"./pin":    {"internal/cldr/cldr.go"},
			"generate": {"scripttable.go", "names/table.go"},
			"test":     {"names/testdata/names.golden"},
		},
	}
}

// pinnedRegistry publishes the registry the pin names.
func pinnedRegistry(context.Context) ([]byte, error) {
	return cldr.ReadCopy("../../..", cldr.Registry)
}

func readOut(t *testing.T, dir string) (title, body string) {
	t.Helper()
	tb, err := os.ReadFile(filepath.Join(dir, "title"))
	if err != nil {
		t.Fatal(err)
	}
	bb, err := os.ReadFile(filepath.Join(dir, "body.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(tb), string(bb)
}

func readProposal(t *testing.T, dir string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "proposal.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Changes []string `json:"changes"`
	}
	if err := json.Unmarshal(b, &manifest); err != nil || manifest.Changes == nil {
		t.Fatalf("proposal.json = %q (%v), want a changes list", b, err)
	}
	return manifest.Changes
}

func assertNoOut(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("wrote %v to -out, want nothing", entries)
	}
}

func TestRunAtThePinChangesNothing(t *testing.T) {
	t.Parallel()
	api := (&fakeGitHub{t: t, latest: cldr.Release, releases: published(cldr.JSONVersion, "47.0.0")}).serve()
	root, out, g := moduleRoot(t), t.TempDir(), movingGo()
	var w bytes.Buffer
	if err := run(t.Context(), &w, request{root: root, out: out}, api, pinnedRegistry, g.run); err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("no change: the pin already names %s (cldr-json %s)\n", cldr.Release, cldr.JSONVersion); w.String() != want {
		t.Errorf("printed %q, want %q", w.String(), want)
	}
	if len(g.calls) != 0 {
		t.Errorf("ran %q, want no go command", g.calls)
	}
	if changes := readProposal(t, out); len(changes) != 0 {
		t.Errorf("proposal.json lists %q, want no change", changes)
	}
	entries, err := os.ReadDir(out)
	if err != nil || len(entries) != 1 {
		t.Errorf("-out holds %v (%v), want proposal.json alone", entries, err)
	}
}

// TestRunResumesAnUnfinishedRegeneration checks a tree whose pin already
// names the release while one generated output does not is finished rather
// than reported as no change, the state an interrupted regeneration leaves
// with no stale lock and no filesystem error to show for it. Every output
// the regeneration writes is a case, because one the staleness check cannot
// see is one a refresh reports clean.
func TestRunResumesAnUnfinishedRegeneration(t *testing.T) {
	t.Parallel()
	for _, g := range cldr.GeneratedFiles() {
		t.Run(g.Path, func(t *testing.T) {
			t.Parallel()
			api := (&fakeGitHub{t: t, latest: cldr.Release, releases: published(cldr.JSONVersion, "47.0.0")}).serve()
			root, out, fake := moduleRoot(t), t.TempDir(), movingGo()
			behind := bytes.Replace(atThePin(g.Path), []byte(g.Inputs[0].SHA256()), []byte("not the pinned digest"), 1)
			if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(g.Path)), behind, 0o600); err != nil {
				t.Fatal(err)
			}
			var w bytes.Buffer
			if err := run(t.Context(), &w, request{root: root, out: out}, api, pinnedRegistry, fake.run); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(w.String(), "resumed the regeneration at "+cldr.Release) || !strings.Contains(w.String(), g.Path) {
				t.Errorf("printed %q, want the resumed regeneration naming %s", w.String(), g.Path)
			}
			want := []string{"generate ./...", "UPDATE_GOLDEN=1 test -count=1 -run ^TestNamesGolden$ ./names"}
			if !slices.Equal(fake.calls, want) {
				t.Errorf("ran %q, want %q: the resume regenerates at the pin the tree already names and never moves it", fake.calls, want)
			}
			if changes := readProposal(t, out); !slices.Contains(changes, "scripttable.go") {
				t.Errorf("proposal.json lists %q, want the paths the regeneration rewrote", changes)
			}
			title, body := readOut(t, out)
			if !strings.HasPrefix(title, "fix: finish regenerating the CLDR data at "+cldr.Release) {
				t.Errorf("title = %q, want it naming the regeneration it finished", title)
			}
			if !strings.Contains(body, g.Path) {
				t.Errorf("body = %q, want it naming the generated file that did not name the pin", body)
			}
		})
	}
}

func TestRunMovesThePin(t *testing.T) {
	t.Parallel()
	fake := &fakeGitHub{t: t, latest: next, releases: []release{
		{TagName: nextJSON("0.3"), Draft: true},
		{TagName: nextJSON("0.2"), Prerelease: true},
		{TagName: nextJSON("1.0")},
		{TagName: nextJSON("0.1")},
		{TagName: nextJSON("0.0-BETA4"), Prerelease: true},
		{TagName: nextJSON("0.0")},
		{TagName: cldr.JSONVersion},
	}}
	api := fake.serve()
	root, out, g := moduleRoot(t), t.TempDir(), movingGo()
	var w bytes.Buffer
	if err := run(t.Context(), &w, request{root: root, out: out}, api, pinnedRegistry, g.run); err != nil {
		t.Fatal(err)
	}
	wantCalls := []string{
		"-C internal/gen run ./likely -diff " + next,
		"-C internal/gen run ./pin -release " + next + " -json " + nextJSON("0.1"),
		"generate ./...",
		"UPDATE_GOLDEN=1 test -count=1 -run ^TestNamesGolden$ ./names",
	}
	if !slices.Equal(g.calls, wantCalls) {
		t.Errorf("ran %q, want %q", g.calls, wantCalls)
	}
	wantOut := fmt.Sprintf("moved the pin from %s (cldr-json %s) to %s (cldr-json %s)\n", cldr.Release, cldr.JSONVersion, next, nextJSON("0.1")) +
		"changed internal/cldr/cldr.go\nchanged scripttable.go\nchanged names/table.go\nchanged names/testdata/names.golden\n"
	if w.String() != wantOut {
		t.Errorf("printed %q, want %q", w.String(), wantOut)
	}
	gotTitle, gotBody := readOut(t, out)
	if want := fmt.Sprintf("feat: update the CLDR data to %s (cldr-json %s)\n", next, nextJSON("0.1")); gotTitle != want {
		t.Errorf("title = %q", gotTitle)
	}
	if want := body(change{from: cldr.Pinned(), to: cldr.Pin{Release: next, JSONVersion: nextJSON("0.1")}}, g.report); gotBody != want {
		t.Errorf("body.md = %q, want %q", gotBody, want)
	}
	wantChanges := []string{"internal/cldr/cldr.go", "scripttable.go", "names/table.go", "names/testdata/names.golden"}
	if changes := readProposal(t, out); !slices.Equal(changes, wantChanges) {
		t.Errorf("proposal.json lists %q, want %q", changes, wantChanges)
	}
	for _, path := range generated {
		b, err := os.ReadFile(filepath.Join(out, "files", filepath.FromSlash(path)))
		switch {
		case slices.Contains(wantChanges, path) && (err != nil || string(b) != "new "+path):
			t.Errorf("files/%s = %q, %v; want its regenerated content", path, b, err)
		case !slices.Contains(wantChanges, path) && !errors.Is(err, fs.ErrNotExist):
			t.Errorf("files/%s exists (%v), want only changed paths", path, err)
		}
	}
	for _, auth := range fake.auths {
		if auth != "Bearer test-token" {
			t.Errorf("a GitHub read sent Authorization %q, want the token", auth)
		}
	}
}

func TestRunTakesTheReleaseFlag(t *testing.T) {
	t.Parallel()
	api := (&fakeGitHub{t: t, releases: published("49.0.0", "48.2.3", "48.2.0", "48.1.0", cldr.JSONVersion)}).serve()
	root, g := moduleRoot(t), movingGo()
	var w bytes.Buffer
	if err := run(t.Context(), &w, request{root: root, release: "release-48-2"}, api, pinnedRegistry, g.run); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(g.calls, "-C internal/gen run ./pin -release release-48-2 -json 48.2.3") {
		t.Errorf("ran %q, want the pin moved to release-48-2 at cldr-json 48.2.3", g.calls)
	}
}

func TestRunRefuses(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		latest, release string
		releases        []release
		status          int
		fail            string
		wantErr         string
		wantCalls       int
	}{
		"cldr-json lacks the release": {
			latest: next, releases: published("48.2.3", cldr.JSONVersion),
			wantErr: fmt.Sprintf("cldr-json has published no release of CLDR %s yet; the pin stays at %s (cldr-json %s)", next, cldr.Release, cldr.JSONVersion),
		},
		"only a pre-release of it": {
			latest: next, releases: []release{{TagName: nextJSON("0.0"), Prerelease: true}},
			wantErr: "no release of CLDR " + next,
		},
		"a malformed latest tag":  {latest: "release-49-beta1", wantErr: `CLDR release tag "release-49-beta1"`},
		"a malformed release tag": {release: "release-49/../x", wantErr: "want release-<major>"},
		"the API refuses":         {status: http.StatusForbidden, wantErr: "403"},
		"the report fails": {
			latest: next, releases: published(nextJSON("0.0")), fail: "./likely",
			wantErr: "report the script table's change", wantCalls: 1,
		},
		"the pin fails": {
			latest: next, releases: published(nextJSON("0.0")), fail: "./pin",
			wantErr: "move the pin", wantCalls: 2,
		},
		"the tables fail": {
			latest: next, releases: published(nextJSON("0.0")), fail: "generate",
			wantErr: "regenerate the tables: go generate ./...: exit status 1; the names generator also reads ISO-639-2_utf-8.txt", wantCalls: 3,
		},
		"the tables fail on a pinned copy": {
			latest: next, releases: published(nextJSON("0.0")), fail: "generate",
			wantErr: "restore an edited copy with git checkout, or fetch the file again and move its pin with go -C internal/gen run ./pin -iso for ISO 639-2 or -registry for the registry", wantCalls: 3,
		},
		"the golden fails": {
			latest: next, releases: published(nextJSON("0.0")), fail: "test",
			wantErr: "regenerate the names golden", wantCalls: 4,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			latest := c.latest
			if c.release != "" {
				latest = ""
			}
			api := (&fakeGitHub{t: t, latest: latest, releases: c.releases, status: c.status}).serve()
			out, g := t.TempDir(), movingGo()
			g.fail = c.fail
			err := run(t.Context(), io.Discard, request{root: moduleRoot(t), release: c.release, out: out}, api, pinnedRegistry, g.run)
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("run = %v, want an error containing %q", err, c.wantErr)
			}
			if len(g.calls) != c.wantCalls {
				t.Errorf("ran %q, want %d go commands", g.calls, c.wantCalls)
			}
			assertNoOut(t, out)
		})
	}
}

func TestTagsReadsEveryPage(t *testing.T) {
	t.Parallel()
	secondPage := make([]release, perPage, perPage+1)
	for i := range secondPage {
		secondPage[i] = release{TagName: fmt.Sprintf("49.0.0-ALPHA%d", i), Prerelease: true}
	}
	secondPage = append(secondPage, release{TagName: "47.0.0"})
	lastPage := slices.Repeat([]string{"48.0.0"}, perPage*maxPages-1)
	for name, c := range map[string]struct {
		releases []release
		want     []string
	}{
		"the one release on the second page": {secondPage, []string{"47.0.0"}},
		"every release up to the cap":        {published(lastPage...), lastPage},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			api := (&fakeGitHub{t: t, releases: c.releases}).serve()
			tags, err := api.tags(t.Context(), "unicode-org/cldr-json")
			if err != nil || !slices.Equal(tags, c.want) {
				t.Errorf("tags = %d tags, %v; want %d", len(tags), err, len(c.want))
			}
		})
	}
}

func TestTagsRefusesAnEndlessListing(t *testing.T) {
	t.Parallel()
	api := (&fakeGitHub{t: t, releases: published(slices.Repeat([]string{"48.0.0"}, perPage*maxPages)...)}).serve()
	if _, err := api.tags(t.Context(), "unicode-org/cldr-json"); err == nil || !strings.Contains(err.Error(), "more than 1000 releases") {
		t.Errorf("tags of %d full pages = %v, want the cap refusal", maxPages, err)
	}
}

func TestBody(t *testing.T) {
	t.Parallel()
	from, to := cldr.Pin{Release: "release-48", JSONVersion: "48.0.0"}, cldr.Pin{Release: "release-49", JSONVersion: "49.0.1"}
	const reminder = "is corrected in this pull request.\n"
	t.Run("unchanged table", func(t *testing.T) {
		t.Parallel()
		b := body(change{from: from, to: to}, "")
		if !strings.HasPrefix(b, "Moves the CLDR pin from `release-48` (cldr-json `48.0.0`) to `release-49` (cldr-json `49.0.1`).\n\nThe script table keeps every row.\n") {
			t.Errorf("body = %q, want the move then the unchanged table", b)
		}
	})
	t.Run("cut", func(t *testing.T) {
		t.Parallel()
		var report strings.Builder
		for i := 0; report.Len() < 2*bodyLimit; i++ {
			fmt.Fprintf(&report, "| `row%d` | `Latn` | `Cyrl` |\n", i)
		}
		b := body(change{from: from, to: to}, report.String())
		if len(b) > bodyLimit {
			t.Errorf("body is %d bytes, want at most %d", len(b), bodyLimit)
		}
		before, after, ok := strings.Cut(b, cutNote)
		if !ok || !strings.HasSuffix(after, reminder) {
			t.Fatalf("body ends %q, want the cut note then the reminders", b[max(0, len(b)-400):])
		}
		last := before[strings.LastIndexByte(before[:len(before)-1], '\n')+1:]
		if !strings.HasPrefix(last, "| `row") || !strings.HasSuffix(last, "| `Cyrl` |\n") {
			t.Errorf("the report's last line before the cut is %q, want a whole row", last)
		}
	})
	// room is the longest report that fits whole.
	room := bodyLimit - (len(body(change{from: from, to: to}, "\n")) - 1)
	t.Run("at the limit", func(t *testing.T) {
		t.Parallel()
		b := body(change{from: from, to: to}, strings.Repeat("y", room-1)+"\n")
		if len(b) != bodyLimit || strings.Contains(b, cutNote) {
			t.Errorf("a body of exactly %d bytes is %d bytes, cut %v; want it whole", bodyLimit, len(b), strings.Contains(b, cutNote))
		}
	})
	t.Run("one over", func(t *testing.T) {
		t.Parallel()
		b := body(change{from: from, to: to}, strings.Repeat("y", room)+"\n")
		if len(b) > bodyLimit || !strings.Contains(b, cutNote) {
			t.Errorf("a body one byte over is %d bytes, cut %v; want it cut to fit", len(b), strings.Contains(b, cutNote))
		}
	})
}

func TestGeneratedListsEveryOutput(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..")
	var found []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.HasPrefix(b, []byte("// Code generated by go ")) {
			rel, err := filepath.Rel(root, path)
			found = append(found, filepath.ToSlash(rel))
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := slices.DeleteFunc(slices.Clone(generated), func(p string) bool { return !strings.HasSuffix(p, ".go") })
	slices.Sort(found)
	slices.Sort(want)
	if !slices.Equal(found, want) {
		t.Errorf("the generated Go files are %q, generated lists %q", found, want)
	}
	if _, err := os.Stat(filepath.Join(root, "names", "testdata", "names.golden")); err != nil {
		t.Errorf("generated lists the names golden: %v", err)
	}
}

// TestEveryRegeneratedOutputCarriesAHeader checks every path a refresh
// rewrites, the pin and the registry's copy it hashes aside, is one cldr.Stale reads a header off, so an
// output cannot join the regeneration without the header that makes a
// half-finished run visible.
func TestEveryRegeneratedOutputCarriesAHeader(t *testing.T) {
	t.Parallel()
	checked := []string{}
	for _, g := range cldr.GeneratedFiles() {
		checked = append(checked, g.Path)
	}
	want := slices.DeleteFunc(slices.Clone(generated), func(p string) bool { return p == pinFile || p == cldr.Registry.CopyPath() })
	if !slices.Equal(checked, want) {
		t.Errorf("cldr.Stale checks %q, refresh regenerates %q", checked, want)
	}
}

func TestGoCommand(t *testing.T) {
	t.Parallel()
	t.Run("output and environment", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		if err := goCommand(t.Context(), t.TempDir(), &out, []string{"GOFLAGS=-mod=mod"}, "env", "GOFLAGS"); err != nil {
			t.Fatal(err)
		}
		if out.String() != "-mod=mod\n" {
			t.Errorf("go env GOFLAGS printed %q, want the added environment's -mod=mod", out.String())
		}
	})
	t.Run("failure", func(t *testing.T) {
		t.Parallel()
		err := goCommand(t.Context(), t.TempDir(), io.Discard, nil, "no-such-command")
		var exit interface{ ExitCode() int }
		if err == nil || !strings.HasPrefix(err.Error(), "go no-such-command: ") || !errors.As(err, &exit) {
			t.Errorf("goCommand of an unknown command = %v, want the exit error naming it", err)
		}
	})
}

// TestRunFollowsTheRegistry: a register IANA has changed starts a refresh on its
// own, and joins one a new CLDR release starts.
func TestRunFollowsTheRegistry(t *testing.T) {
	t.Parallel()
	const date = "9999-12-31" // later than every pin
	later := []byte("File-Date: " + date + "\n%%\nType: language\nSubtag: xyz\nDescription: New\nAdded: " + date + "\n%%\n")
	changed := func(context.Context) ([]byte, error) { return later, nil }
	tables := []string{"generate ./...", "UPDATE_GOLDEN=1 test -count=1 -run ^TestNamesGolden$ ./names"}
	copied := cldr.Registry.CopyPath()
	for name, c := range map[string]struct {
		latest, json, title string
		calls, changes      []string
	}{
		"alone": {
			cldr.Release, cldr.JSONVersion, "feat: update the languages and scripts to IANA's registry of " + date + "\n",
			append([]string{"-C internal/gen run ./pin -registry-file FILE"}, tables...),
			[]string{"internal/cldr/cldr.go", copied, "registrytable.go"},
		},
		"with a new CLDR release": {
			next, nextJSON("0.0"), fmt.Sprintf("feat: update the CLDR data to %s (cldr-json %s)\n", next, nextJSON("0.0")),
			append([]string{"-C internal/gen run ./likely -diff " + next, "-C internal/gen run ./pin -release " + next + " -json " + nextJSON("0.0") + " -registry-file FILE"}, tables...),
			[]string{"internal/cldr/cldr.go", copied, "registrytable.go"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			api := (&fakeGitHub{t: t, latest: c.latest, releases: published(c.json)}).serve()
			root, out := moduleRoot(t), t.TempDir()
			g := &fakeGo{report: "report\n", writes: map[string][]string{"./pin": {"internal/cldr/cldr.go", copied}, "generate": {"registrytable.go"}}}
			var w bytes.Buffer
			if err := run(t.Context(), &w, request{root: root, out: out}, api, changed, g.run); err != nil {
				t.Fatal(err)
			}
			for i, call := range g.calls {
				if before, _, found := strings.Cut(call, "-registry-file "); found {
					g.calls[i] = before + "-registry-file FILE"
				}
			}
			if !slices.Equal(g.calls, c.calls) {
				t.Errorf("ran %q, want %q", g.calls, c.calls)
			}
			if got, err := os.ReadFile(filepath.Join(out, "files", filepath.FromSlash(copied))); err != nil || !bytes.Equal(got, later) {
				t.Errorf("the proposal holds the registry %q (%v), want the one the run compared", got, err)
			}
			if want := "moved the registry's pin to File-Date " + date + "\n"; !strings.Contains(w.String(), want) {
				t.Errorf("printed %q, want %q in it", w.String(), want)
			}
			if changes := readProposal(t, out); !slices.Equal(changes, c.changes) {
				t.Errorf("proposal.json lists %q, want %q", changes, c.changes)
			}
			if title, body := readOut(t, out); title != c.title || !strings.Contains(body, "File-Date `"+date+"`") {
				t.Errorf("title %q and body %q, want the title %q and the File-Date", title, body, c.title)
			}
		})
	}
}

// TestRunKeepsALaterRegistry: a cache that still serves an earlier file moves
// nothing back.
func TestRunKeepsALaterRegistry(t *testing.T) {
	t.Parallel()
	api := (&fakeGitHub{t: t, latest: cldr.Release, releases: published(cldr.JSONVersion)}).serve()
	g := movingGo()
	earlier := func(context.Context) ([]byte, error) {
		return []byte("File-Date: 2023-10-16\n%%\nType: language\nSubtag: aa\n%%\n"), nil
	}
	var w bytes.Buffer
	if err := run(t.Context(), &w, request{root: moduleRoot(t)}, api, earlier, g.run); err != nil || len(g.calls) != 0 || !strings.HasPrefix(w.String(), "no change") {
		t.Errorf("run = %v, printed %q and ran %q, want no change", err, w.String(), g.calls)
	}
}

// TestRunRefusesAnUnreadableRegistry: a page in the registry's place, or none, fails
// the run before anything is written.
func TestRunRefusesAnUnreadableRegistry(t *testing.T) {
	t.Parallel()
	down := errors.New("iana.org is down")
	for name, registry := range map[string]registryFunc{
		"a page": func(context.Context) ([]byte, error) { return []byte("<html>\nmaintenance\n</html>"), nil },
		"none":   func(context.Context) ([]byte, error) { return nil, down },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			api := (&fakeGitHub{t: t, latest: cldr.Release, releases: published(cldr.JSONVersion)}).serve()
			out, g := t.TempDir(), movingGo()
			if err := run(t.Context(), io.Discard, request{root: moduleRoot(t), out: out}, api, registry, g.run); err == nil {
				t.Error("run = nil, want an error")
			}
			if len(g.calls) != 0 {
				t.Errorf("ran %q, want no go command", g.calls)
			}
			assertNoOut(t, out)
		})
	}
}

// TestRunRefusesACopyItsPinDoesNotName: a run of ./pin stopped after it wrote a copy
// and before the pin is no finished one.
func TestRunRefusesACopyItsPinDoesNotName(t *testing.T) {
	t.Parallel()
	for _, f := range []cldr.File{cldr.Registry, cldr.ISO6392} {
		t.Run(f.Base(), func(t *testing.T) {
			t.Parallel()
			api := (&fakeGitHub{t: t, latest: cldr.Release, releases: published(cldr.JSONVersion)}).serve()
			root, g := moduleRoot(t), movingGo()
			if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(f.CopyPath())), []byte("File-Date: 9999-12-31\n%%\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := run(t.Context(), io.Discard, request{root: root}, api, pinnedRegistry, g.run); err == nil || !strings.Contains(err.Error(), f.Base()) {
				t.Errorf("run = %v, want an error naming %s", err, f.Base())
			}
		})
	}
}
