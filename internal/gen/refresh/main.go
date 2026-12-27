// Command refresh moves langtag's CLDR pin to the latest CLDR release, or
// the one -release names, at the newest cldr-json release packaging it, and
// the pin of the IANA Language Subtag Registry to the published file, then
// regenerates every table and the names golden.
//
//	go -C internal/gen run ./refresh [-release <tag>] [-out <dir>]
//
// It prints "no change" when the pins already name both releases and the
// published registry and every generated file's header names them too; when a generated file does
// not, an earlier regeneration stopped half way and this command finishes
// it. Otherwise it prints every path it changed. With -out it also writes
// the proposal cplieger/ci's community data refresh opens a pull request
// from: proposal.json listing the changed paths (none at the pin), their
// content under files/, and the pull request's title and body.md. It fails
// when cldr-json has not published the CLDR release yet. GITHUB_TOKEN, when
// set, authenticates the GitHub API reads.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/cplieger/langtag/v3/internal/cldr"
	"github.com/cplieger/langtag/v3/internal/gen/iana"
	"github.com/cplieger/langtag/v3/internal/gen/source"
)

func main() {
	release := flag.String("release", "", "move to this CLDR release tag (default: the latest CLDR release)")
	out := flag.String("out", "", "write the proposal to this directory")
	root := flag.String("root", source.Root, "langtag's module root")
	flag.Parse()
	api := github{base: "https://api.github.com", token: os.Getenv("GITHUB_TOKEN")}
	req := request{root: *root, release: *release, out: *out}
	if err := run(context.Background(), os.Stdout, req, api, liveRegistry, goCommand); err != nil {
		fmt.Fprintln(os.Stderr, "refresh:", err)
		os.Exit(1)
	}
}

type request struct {
	root, release, out string
}

// registryFunc returns the IANA registry as it is published now: liveRegistry
// outside tests.
type registryFunc func(ctx context.Context) ([]byte, error)

func liveRegistry(ctx context.Context) ([]byte, error) {
	return source.Get(ctx, cldr.Registry, cldr.Pinned())
}

type goFunc func(ctx context.Context, root string, stdout io.Writer, env []string, args ...string) error

// pinFile is the one generated path whose staleness the pin itself answers:
// refresh compares the release it names rather than reading a header.
const pinFile = "internal/cldr/cldr.go"

// genDir is this module's directory under langtag's module root, where
// refresh runs the other generators.
const genDir = "internal/gen"

var generated = []string{
	pinFile,
	cldr.Registry.CopyPath(),
	"scripttable.go",
	"regiontable.go",
	"registrytable.go",
	"testdata/variant-prefixes.txt",
	"names/table.go",
	"names/testdata/names.golden",
}

func run(ctx context.Context, w io.Writer, req request, api github, registry registryFunc, goRun goFunc) error {
	from := cldr.Pinned()
	to, err := resolve(ctx, api, req.release, from)
	if err != nil {
		return err
	}
	m := change{from: from, to: to}
	if m.registry, m.fileDate, err = laterRegistry(ctx, req.root, registry); err != nil {
		return err
	}
	var p proposal
	var unfinished []string
	if m.empty() {
		// The pin is written before the tables are, so a pin that already
		// names the release says nothing about whether the regeneration
		// behind it finished. The headers do.
		if unfinished, err = cldr.Stale(req.root); err != nil {
			return err
		}
		if _, err = cldr.ReadCopy(req.root, cldr.ISO6392); err != nil {
			return err
		}
	}
	switch {
	case !m.empty():
		if p, err = move(ctx, req.root, m, goRun); err != nil {
			return err
		}
	case len(unfinished) > 0:
		if p, err = resume(ctx, req.root, to, unfinished, goRun); err != nil {
			return err
		}
	}
	if req.out != "" {
		err = p.write(req.out)
	}
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, m.summary(p.changed, unfinished))
	return err
}

// change is what a refresh moves: the CLDR pin from one release to another, and
// the registry's pin to the published file registry of fileDate, nil when it
// stays.
type change struct {
	from, to cldr.Pin
	fileDate string
	registry []byte
}

func (m change) empty() bool { return m.from == m.to && m.registry == nil }

// summary is what a run prints: what moved, the unfinished files it completed or
// that nothing changed, then each changed path.
func (m change) summary(changed, unfinished []string) string {
	var b strings.Builder
	at := m.to
	if m.from != m.to {
		fmt.Fprintf(&b, "moved the pin from %s (cldr-json %s) to %s (cldr-json %s)\n", m.from.Release, m.from.JSONVersion, at.Release, at.JSONVersion)
	}
	if m.registry != nil {
		fmt.Fprintf(&b, "moved the registry's pin to File-Date %s\n", m.fileDate)
	}
	switch {
	case len(unfinished) > 0:
		fmt.Fprintf(&b, "resumed the regeneration at %s (cldr-json %s), which %s did not name\n", at.Release, at.JSONVersion, strings.Join(unfinished, ", "))
	case m.empty():
		fmt.Fprintf(&b, "no change: the pin already names %s (cldr-json %s)\n", at.Release, at.JSONVersion)
	}
	for _, path := range changed {
		fmt.Fprintf(&b, "changed %s\n", path)
	}
	return b.String()
}

// laterRegistry returns the published registry and its File-Date when it is a
// later file than the pinned one, or another of its day, since IANA can correct a
// file without a new date; an earlier one is a cache's. It refuses a published
// file it cannot read and a copy under root the pin does not name, which a run
// stopped between ./pin's two writes leaves.
func laterRegistry(ctx context.Context, root string, registry registryFunc) (live []byte, fileDate string, err error) {
	pinned, err := cldr.ReadCopy(root, cldr.Registry)
	if err != nil {
		return nil, "", err
	}
	was, _, err := iana.ParseRecords(pinned)
	if err != nil {
		return nil, "", err
	}
	if live, err = registry(ctx); err != nil {
		return nil, "", err
	}
	if fileDate, _, err = iana.ParseRecords(live); err != nil {
		return nil, "", fmt.Errorf("the published %s: %w", cldr.Registry.Base(), err)
	}
	if fileDate < was || bytes.Equal(live, pinned) {
		return nil, "", nil
	}
	return live, fileDate, nil
}

// proposal is what a refresh changed: the zero proposal changes nothing.
type proposal struct {
	content     map[string][]byte
	title, body string
	changed     []string
}

// move regenerates root at what m names and returns the proposal of every
// generated path that changed.
func move(ctx context.Context, root string, m change, goRun goFunc) (proposal, error) {
	before, err := snapshot(root)
	if err != nil {
		return proposal{}, err
	}
	report, err := regenerate(ctx, root, m, goRun)
	if err != nil {
		return proposal{}, err
	}
	after, err := snapshot(root)
	if err != nil {
		return proposal{}, err
	}
	p := proposal{content: after, title: title(m), body: body(m, report)}
	for _, path := range generated {
		if !bytes.Equal(before[path], after[path]) {
			p.changed = append(p.changed, path)
		}
	}
	return p, nil
}

// resume regenerates root at the pin it already names, which is what an
// interrupted regeneration needs: the pin moved and the tables behind it
// did not. unfinished names the generated files whose header disagreed.
func resume(ctx context.Context, root string, at cldr.Pin, unfinished []string, goRun goFunc) (proposal, error) {
	before, err := snapshot(root)
	if err != nil {
		return proposal{}, err
	}
	err = regenerateTables(ctx, root, goRun)
	if err != nil {
		return proposal{}, err
	}
	after, err := snapshot(root)
	if err != nil {
		return proposal{}, err
	}
	p := proposal{content: after, title: resumeTitle(at), body: resumeBody(at, unfinished)}
	for _, path := range generated {
		if !bytes.Equal(before[path], after[path]) {
			p.changed = append(p.changed, path)
		}
	}
	return p, nil
}

// releaseShape is a CLDR release tag: release-48, or release-48-2 for a
// minor release.
var releaseShape = regexp.MustCompile(`^release-\d+(?:-[1-9]\d*)?$`)

// resolve returns the pin for release, or for the latest CLDR release when
// release is "": the release and the newest cldr-json release packaging it.
// It refuses a release cldr-json has not packaged yet, so a pin never mixes
// two releases; pinned names the pin that stays.
func resolve(ctx context.Context, api github, release string, pinned cldr.Pin) (cldr.Pin, error) {
	if release == "" {
		latest, err := api.latest(ctx, "unicode-org/cldr")
		if err != nil {
			return cldr.Pin{}, err
		}
		release = latest
	}
	if !releaseShape.MatchString(release) {
		return cldr.Pin{}, fmt.Errorf("CLDR release tag %q: want release-<major> or release-<major>-<minor>", release)
	}
	tags, err := api.tags(ctx, "unicode-org/cldr-json")
	if err != nil {
		return cldr.Pin{}, err
	}
	newest, newestPatch := "", -1
	for _, tag := range tags {
		if packaged, err := cldr.ReleaseOf(tag); err != nil || packaged != release {
			continue
		}
		// ReleaseOf accepted <major>.<minor>.<patch>, all digits.
		patch, err := strconv.Atoi(tag[strings.LastIndexByte(tag, '.')+1:])
		if err == nil && patch > newestPatch {
			newest, newestPatch = tag, patch
		}
	}
	if newest == "" {
		return cldr.Pin{}, fmt.Errorf("cldr-json has published no release of CLDR %s yet; the pin stays at %s (cldr-json %s)", release, pinned.Release, pinned.JSONVersion)
	}
	return cldr.Pin{Release: release, JSONVersion: newest}, nil
}

// unversionedHint names the inputs a failed regeneration can blame that do
// not move with the CLDR pin.
const unversionedHint = "the names generator also reads ISO-639-2_utf-8.txt and the registry generator the IANA Language Subtag Registry, " +
	"each from its copy in internal/cldr/pinned under its own pin: a SHA-256 refusal naming one means the copy no longer matches its pin, " +
	"not a CLDR break; restore an edited copy with git checkout, or fetch the file again and move its pin with " +
	"go -C internal/gen run ./pin -iso for ISO 639-2 or -registry for the registry"

// regenerate moves root's pins as m says and rewrites every generated file,
// returning the script table's report, which it takes before the CLDR pin
// moves because the report compares the pinned release with the new one.
func regenerate(ctx context.Context, root string, m change, goRun goFunc) (string, error) {
	var report bytes.Buffer
	pin := []string{"-C", genDir, "run", "./pin"}
	if m.to != m.from {
		if err := goRun(ctx, root, &report, nil, "-C", genDir, "run", "./likely", "-diff", m.to.Release); err != nil {
			return "", fmt.Errorf("report the script table's change: %w", err)
		}
		pin = append(pin, "-release", m.to.Release, "-json", m.to.JSONVersion)
	}
	if m.registry != nil {
		// The file itself, since IANA or a cache may answer another fetch with
		// another one.
		dir, err := os.MkdirTemp("", "langtag-refresh-")
		if err != nil {
			return "", err
		}
		defer func() { _ = os.RemoveAll(dir) }()
		file := filepath.Join(dir, cldr.Registry.Base())
		if err := os.WriteFile(file, m.registry, 0o600); err != nil {
			return "", err
		}
		pin = append(pin, "-registry-file", file)
	}
	if err := goRun(ctx, root, os.Stderr, nil, pin...); err != nil {
		return "", fmt.Errorf("move the pin: %w", err)
	}
	if err := regenerateTables(ctx, root, goRun); err != nil {
		return "", err
	}
	return report.String(), nil
}

// regenerateTables rewrites every generated file from the pin root holds,
// which is the whole of a resumed regeneration and the tail of a move.
func regenerateTables(ctx context.Context, root string, goRun goFunc) error {
	if err := goRun(ctx, root, os.Stderr, nil, "generate", "./..."); err != nil {
		return fmt.Errorf("regenerate the tables: %w; %s", err, unversionedHint)
	}
	if err := goRun(ctx, root, os.Stderr, []string{"UPDATE_GOLDEN=1"}, "test", "-count=1", "-run", "^TestNamesGolden$", "./names"); err != nil {
		return fmt.Errorf("regenerate the names golden: %w", err)
	}
	return nil
}

// snapshot returns the content of each generated file under root, nil for
// one that does not exist.
func snapshot(root string) (map[string][]byte, error) {
	out := make(map[string][]byte, len(generated))
	for _, path := range generated {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		out[path] = b
	}
	return out, nil
}

func title(m change) string {
	if m.to == m.from {
		return "feat: update the languages and scripts to IANA's registry of " + m.fileDate
	}
	to := m.to
	return fmt.Sprintf("feat: update the CLDR data to %s (cldr-json %s)", to.Release, to.JSONVersion)
}

func resumeTitle(at cldr.Pin) string {
	return fmt.Sprintf("fix: finish regenerating the CLDR data at %s (cldr-json %s)", at.Release, at.JSONVersion)
}

// resumeBody returns the pull request's body for a resumed regeneration,
// naming the generated files whose header did not name at.
func resumeBody(at cldr.Pin, unfinished []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Finishes a regeneration an earlier run left unfinished at %#q (cldr-json %#q).\n\n", at.Release, at.JSONVersion)
	b.WriteString("The pins already named their inputs while these generated files did not, so a refresh would have reported no change over tables built from older ones:\n\n")
	for _, path := range unfinished {
		fmt.Fprintf(&b, "- `%s`\n", path)
	}
	b.WriteString("\nThe script table's report is not repeated here: the pin did not move, so no row changed release.\n")
	return b.String()
}

// bodyLimit keeps a body under GitHub's 65,536-character cap on a pull
// request body with room to spare; the cut falls in the report alone, whose
// every row the regenerated scripttable.go carries anyway.
const bodyLimit = 60000

const cutNote = "\nThe report is cut here; scripttable.go in this diff lists every row.\n"

// registryNote is the body's paragraph for a registry whose pin moves.
const registryNote = "Moves the pin of the IANA Language Subtag Registry to File-Date %#q. What it adds or changes is the diff of registrytable.go and internal/cldr/pinned/language-subtag-registry.\n"

// body returns the pull request's body for m, carrying report, likely -diff's
// Markdown, cut at a line to fit bodyLimit.
func body(m change, report string) string {
	if m.to == m.from {
		return fmt.Sprintf(registryNote, m.fileDate)
	}
	from, to := m.from, m.to
	head := fmt.Sprintf("Moves the CLDR pin from %#q (cldr-json %#q) to %#q (cldr-json %#q).\n\n", from.Release, from.JSONVersion, to.Release, to.JSONVersion)
	if m.registry != nil {
		head += fmt.Sprintf(registryNote, m.fileDate) + "\n"
	}
	tail := "\nThe English names change, if any, is the diff of names/testdata/names.golden.\n" +
		"If a row the hand copies in regions_test.go, scripttable_test.go, scripts_test.go or scan_test.go hold moved, those tests fail until the copies are updated by hand to the reviewed rows, with the release and lines they cite.\n" +
		"A script or region example, or a CLDR release or line citation, this makes false in README.md or docs/ is corrected in this pull request.\n"
	if report == "" {
		report = "The script table keeps every row.\n"
	}
	if room := bodyLimit - len(head) - len(tail); len(report) > room {
		cut := report[:room-len(cutNote)]
		report = cut[:strings.LastIndexByte(cut, '\n')+1] + cutNote
	}
	return head + report + tail
}

// write writes dir in the proposal format of cplieger/ci's
// docs/workflows.md, with the title and body only when something changed.
func (p proposal) write(dir string) error {
	for _, path := range p.changed {
		dest := filepath.Join(dir, "files", filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(dest, p.content[path], 0o600); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	if len(p.changed) > 0 {
		if err := os.WriteFile(filepath.Join(dir, "title"), []byte(p.title+"\n"), 0o600); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "body.md"), []byte(p.body), 0o600); err != nil {
			return err
		}
	}
	manifest, err := json.Marshal(struct {
		Changes []string `json:"changes"`
	}{Changes: append([]string{}, p.changed...)})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "proposal.json"), append(manifest, '\n'), 0o600)
}

func goCommand(ctx context.Context, root string, stdout io.Writer, env []string, args ...string) error {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout = stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go %s: %w", strings.Join(args, " "), err)
	}
	return nil
}
