package cldr

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// TestEveryFilePinned checks each input has its own name and a SHA-256 in
// cldr.go, and that the pin holds one release.
func TestEveryFilePinned(t *testing.T) {
	t.Parallel()
	hexSum := regexp.MustCompile(`^[0-9a-f]{64}$`)
	seen := map[string]bool{}
	for _, f := range Files() {
		if seen[f.Name()] {
			t.Errorf("two files are named %s", f.Name())
		}
		seen[f.Name()] = true
		if !hexSum.MatchString(f.SHA256()) {
			t.Errorf("%s is pinned to %q, want a SHA-256", f.Name(), f.SHA256())
		}
	}
	if len(sums) != len(seen) {
		t.Errorf("cldr.go pins %d files, want the %d of Files", len(sums), len(seen))
	}
	if r, err := ReleaseOf(JSONVersion); err != nil || r != Release {
		t.Errorf("JSONVersion %s packages %q (%v), want Release %s", JSONVersion, r, err, Release)
	}
}

func TestCheckRefusesUnpinned(t *testing.T) {
	t.Parallel()
	err := check(LanguageInfo, []byte("<supplementalData/>"))
	if err == nil || !strings.Contains(err.Error(), "want the pinned "+LanguageInfo.SHA256()) {
		t.Errorf("check over bytes other than the pinned file's = %v, want the pin refusal", err)
	}
}

func TestURL(t *testing.T) {
	t.Parallel()
	p := Pin{Release: "release-49", JSONVersion: "49.0.0"}
	for f, want := range map[File]string{
		LikelySubtags:        "https://raw.githubusercontent.com/unicode-org/cldr/release-49/common/supplemental/likelySubtags.xml",
		Scripts:              "https://raw.githubusercontent.com/unicode-org/cldr-json/49.0.0/cldr-json/cldr-localenames-full/main/en/scripts.json",
		ISO6392:              "https://www.loc.gov/standards/iso639-2/ISO-639-2_utf-8.txt",
		SupplementalMetadata: "https://raw.githubusercontent.com/unicode-org/cldr/release-49/common/supplemental/supplementalMetadata.xml",
		Registry:             "https://www.iana.org/assignments/language-subtag-registry/language-subtag-registry",
	} {
		if got := f.URL(p); got != want {
			t.Errorf("%s.URL = %s, want %s", f.Base(), got, want)
		}
	}
}

func TestReleaseOf(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"48.0.0": "release-48", "48.2.3": "release-48-2", "49.1.0": "release-49-1"} {
		if got, err := ReleaseOf(in); err != nil || got != want {
			t.Errorf("ReleaseOf(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"49.0.0-BETA4", "48.0", "v48.0.0", ""} {
		if got, err := ReleaseOf(in); err == nil {
			t.Errorf("ReleaseOf(%q) = %q, want an error", in, got)
		}
	}
}

// TestCheckTag pins the check on a tag spliced into URLs and cldr.go.
func TestCheckTag(t *testing.T) {
	t.Parallel()
	for _, tag := range []string{"../main", "release 48", `release-48"`, "-release", "release-48\n//go:build ignore", ""} {
		if err := CheckTag(tag); err == nil {
			t.Errorf("CheckTag(%q) = nil, want a refusal", tag)
		}
	}
	for _, tag := range []string{"release-48", "release-48-2", "48.2.3"} {
		if err := CheckTag(tag); err != nil {
			t.Errorf("CheckTag(%q) = %v", tag, err)
		}
	}
}

// TestReaderReadsUnversionedCopies checks an unversioned file is read from
// its copy under the root, the checked-in one included, and a copy of
// another digest refused.
func TestReaderReadsUnversionedCopies(t *testing.T) {
	t.Parallel()
	for _, f := range []File{Registry, ISO6392} {
		if _, err := Reader(filepath.Join("..", "..", ".."))(t.Context(), f); err != nil {
			t.Errorf("reading the checked-in copy of %s: %v", f.Base(), err)
		}
	}
	root := t.TempDir()
	dest := filepath.Join(root, filepath.FromSlash(Registry.CopyPath()))
	if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte("File-Date: 2099-01-01\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Reader(root)(t.Context(), Registry); err == nil || !strings.Contains(err.Error(), "want the pinned") {
		t.Errorf("Reader over a copy of another digest = %v, want the pin refusal", err)
	}
}

// TestWriteFilesRecovers checks a failure replacing the second file leaves
// both previous files, and a retry writes both new ones. It swaps rename, so
// it does not run in parallel.
func TestWriteFilesRecovers(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a", "old a")
	write("b", "old b")
	outs := []Output{{Path: "a", Body: []byte("new a")}, {Path: "b", Body: []byte("new b")}, {Path: "c", Body: []byte("new c")}}
	rename = func(from, to string) error {
		if filepath.Base(from) == stagedBase("b") {
			return errors.New("disk full")
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { rename = os.Rename })
	if err := WriteFiles(root, outs); err == nil {
		t.Fatal("WriteFiles with a failing second replacement succeeded")
	}
	check := func(want map[string]string) {
		t.Helper()
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != len(want) {
			t.Errorf("root holds %d files, want %d: a staged file, a backup or the lock was left behind", len(entries), len(want))
		}
		for name, body := range want {
			if got, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(got) != body {
				t.Errorf("%s = (%q, %v), want %q", name, got, err, body)
			}
		}
	}
	check(map[string]string{"a": "old a", "b": "old b"})
	rename = os.Rename
	if err := WriteFiles(root, outs); err != nil {
		t.Fatal(err)
	}
	check(map[string]string{"a": "new a", "b": "new b", "c": "new c"})
	for _, name := range []string{"a", "b", "c"} {
		checkPublishedMode(t, filepath.Join(root, name), 0o644)
	}
}

// checkPublishedMode asserts name's mode where the platform has Unix
// permission bits, and on Windows, which reports 0666 for any writable
// regular file, only that the file is writable: the 0644 a publication sets
// and the 0600 its lock takes are both Unix-mode promises.
func checkPublishedMode(t *testing.T, name string, want fs.FileMode) {
	t.Helper()
	fi, err := os.Stat(name)
	if err != nil {
		t.Errorf("stat %s: %v", name, err)
		return
	}
	got := fi.Mode().Perm()
	if runtime.GOOS == "windows" {
		if got&0o200 == 0 {
			t.Errorf("%s's mode = %v, want a writable file", name, got)
		}
		return
	}
	if got != want {
		t.Errorf("%s's mode = %v, want %v: a published file every reader of the repo can read", name, got, want)
	}
}

// TestWriteFilesAdoptsOrphanedBackup checks a retry after an interruption
// that left a destination absent and its backup holding the previous bytes
// restores those bytes when the retry fails, and removes the backup when it
// succeeds. It swaps rename, so it does not run in parallel.
func TestWriteFilesAdoptsOrphanedBackup(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".a.backup", "old a")
	write("b", "old b")
	outs := []Output{{Path: "a", Body: []byte("new a")}, {Path: "b", Body: []byte("new b")}}
	rename = func(from, to string) error {
		if filepath.Base(from) == stagedBase("b") {
			return errors.New("disk full")
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { rename = os.Rename })
	if err := WriteFiles(root, outs); err == nil {
		t.Fatal("WriteFiles with a failing second replacement succeeded")
	}
	if got, err := os.ReadFile(filepath.Join(root, "a")); err != nil || string(got) != "old a" {
		t.Errorf("a = (%q, %v), want the previous %q: the orphaned backup was not put back", got, err, "old a")
	}
	rename = os.Rename
	if err := WriteFiles(root, outs); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("root holds %d files, want 2: the adopted backup was left behind", len(entries))
	}
	for name, body := range map[string]string{"a": "new a", "b": "new b"} {
		if got, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(got) != body {
			t.Errorf("%s = (%q, %v), want %q", name, got, err, body)
		}
	}
}

// TestWriteFilesIgnoresNonRegularBackup checks a backup name held by
// something other than a regular file is not adopted as a destination's
// previous bytes. It swaps rename, so it does not run in parallel.
func TestWriteFilesIgnoresNonRegularBackup(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".a.backup"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b"), []byte("old b"), 0o600); err != nil {
		t.Fatal(err)
	}
	outs := []Output{{Path: "a", Body: []byte("new a")}, {Path: "b", Body: []byte("new b")}}
	rename = func(from, to string) error {
		if filepath.Base(from) == stagedBase("b") {
			return errors.New("disk full")
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { rename = os.Rename })
	if err := WriteFiles(root, outs); err == nil {
		t.Fatal("WriteFiles with a failing second replacement succeeded")
	}
	if _, err := os.Stat(filepath.Join(root, "a")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stat a = %v, want it absent: the directory was adopted as a's previous bytes", err)
	}
	fi, err := os.Lstat(filepath.Join(root, ".a.backup"))
	if err != nil || !fi.IsDir() {
		t.Errorf("lstat .a.backup = (%v, %v), want the directory untouched", fi, err)
	}
}

// TestWriteFilesRefusesANonRegularBackupName checks a publication whose
// destination is in place refuses a backup name held by something other
// than a regular file, naming both paths, rather than reaching the link
// and failing on a bare EEXIST that names neither.
func TestWriteFilesRefusesANonRegularBackupName(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a"), []byte("old a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, ".a.backup"), 0o700); err != nil {
		t.Fatal(err)
	}
	err := WriteFiles(root, []Output{{Path: "a", Body: []byte("new a")}})
	if err == nil {
		t.Fatal("WriteFiles beside a backup name a directory holds succeeded")
	}
	for _, want := range []string{filepath.Join(root, ".a.backup"), filepath.Join(root, "a"), "cannot be kept beside it"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal = %q, want it carrying %q", err, want)
		}
	}
	if got, readErr := os.ReadFile(filepath.Join(root, "a")); readErr != nil || string(got) != "old a" {
		t.Errorf("a = (%q, %v), want the previous %q: the publication replaced it", got, readErr, "old a")
	}
}

// TestWriteFilesKeepsPreviousBytes checks that while a publication runs
// every previous body is on disk, at its destination or in its backup, so
// an interruption between two replacements leaves it recoverable. It swaps
// rename, so it does not run in parallel.
func TestWriteFilesKeepsPreviousBytes(t *testing.T) {
	root := t.TempDir()
	previous := map[string]string{"a": "old a", "b": "old b"}
	for name, body := range previous {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	recoverable := func(name, body string) bool {
		for _, at := range []string{name, "." + name + ".backup"} {
			if got, err := os.ReadFile(filepath.Join(root, at)); err == nil && string(got) == body {
				return true
			}
		}
		return false
	}
	rename = func(from, to string) error {
		err := os.Rename(from, to)
		for name, body := range previous {
			if !recoverable(name, body) {
				t.Errorf("after renaming to %s, %s's previous body is at neither %s nor .%s.backup", to, name, name, name)
			}
		}
		return err
	}
	t.Cleanup(func() { rename = os.Rename })
	if err := WriteFiles(root, []Output{{Path: "a", Body: []byte("new a")}, {Path: "b", Body: []byte("new b")}}); err != nil {
		t.Fatal(err)
	}
}

// TestWriteFilesRefusesUnreplaceableDestination checks a destination that is
// not a regular file stops the publication before anything is replaced.
func TestWriteFilesRefusesUnreplaceableDestination(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a"), []byte("old a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "b"), 0o700); err != nil {
		t.Fatal(err)
	}
	err := WriteFiles(root, []Output{{Path: "a", Body: []byte("new a")}, {Path: "b", Body: []byte("new b")}})
	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("WriteFiles onto a directory = %v, want the refusal naming it", err)
	}
	if got, err := os.ReadFile(filepath.Join(root, "a")); err != nil || string(got) != "old a" {
		t.Errorf("a = (%q, %v), want the previous %q: the first file was replaced", got, err, "old a")
	}
}

// TestWriteFilesSerializesPublications checks a second publication under one
// root fails on the lock rather than interleaving its replacements. It swaps
// rename, so it does not run in parallel.
func TestWriteFilesSerializesPublications(t *testing.T) {
	root := t.TempDir()
	var inner error
	nested := false
	rename = func(from, to string) error {
		if !nested {
			nested = true
			inner = WriteFiles(root, []Output{{Path: "a", Body: []byte("other a")}})
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { rename = os.Rename })
	if err := WriteFiles(root, []Output{{Path: "a", Body: []byte("new a")}}); err != nil {
		t.Fatal(err)
	}
	if inner == nil || !strings.Contains(inner.Error(), "publication lock") {
		t.Errorf("the second publication = %v, want the lock refusal", inner)
	}
	if got, err := os.ReadFile(filepath.Join(root, "a")); err != nil || string(got) != "new a" {
		t.Errorf("a = (%q, %v), want %q", got, err, "new a")
	}
}

// TestWriteFilesRepublishesOverALeftoverBackup checks a retry after an
// interruption that left a backup beside a destination it had already
// replaced republishes the set and drops that backup. The destination holds
// a whole body either way, so the pair is the ordinary mid-publication
// state rather than one only an operator can resolve.
func TestWriteFilesRepublishesOverALeftoverBackup(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a", "new a")
	write(".a.backup", "old a")
	write("b", "old b")
	if err := WriteFiles(root, []Output{{Path: "a", Body: []byte("new a")}, {Path: "b", Body: []byte("new b")}}); err != nil {
		t.Fatalf("WriteFiles over a destination beside its own backup = %v, want the set republished", err)
	}
	for name, body := range map[string]string{"a": "new a", "b": "new b"} {
		if got, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(got) != body {
			t.Errorf("%s = (%q, %v), want the republished %q", name, got, err, body)
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("the republished root holds %v, want only a and b: the leftover backup, a staged file or the lock was left behind", names)
	}
}

// TestWriteFilesKeepsEveryDestinationInPlace checks that while a
// publication runs every destination that existed holds a whole body, its
// previous one or its new one, so a kill anywhere in the publication leaves
// a tree that still compiles and the generator that reads it can run again.
// It swaps rename and link, so it does not run in parallel.
func TestWriteFilesKeepsEveryDestinationInPlace(t *testing.T) {
	root := t.TempDir()
	whole := map[string][]string{"a": {"old a", "new a"}, "b": {"old b", "new b"}}
	for name, bodies := range whole {
		if err := os.WriteFile(filepath.Join(root, name), []byte(bodies[0]), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	inPlace := func(when string) {
		for name, bodies := range whole {
			got, err := os.ReadFile(filepath.Join(root, name))
			if err != nil || !slices.Contains(bodies, string(got)) {
				t.Errorf("%s, %s = (%q, %v), want it in place holding one of %q: a kill here leaves a tree that does not compile", when, name, got, err, bodies)
			}
		}
	}
	link = func(oldname, newname string) error {
		inPlace("before linking " + filepath.Base(newname))
		err := os.Link(oldname, newname)
		inPlace("after linking " + filepath.Base(newname))
		return err
	}
	rename = func(from, to string) error {
		inPlace("before renaming onto " + filepath.Base(to))
		err := os.Rename(from, to)
		inPlace("after renaming onto " + filepath.Base(to))
		return err
	}
	t.Cleanup(restoreSeams)
	if err := WriteFiles(root, []Output{{Path: "a", Body: []byte("new a")}, {Path: "b", Body: []byte("new b")}}); err != nil {
		t.Fatal(err)
	}
}

// TestWriteFilesRefusesAStaleUpdate checks a destination holding bytes
// other than the ones an update was built from stops the publication before
// anything is replaced, so two runs that each built their update from the
// same compiled tables cannot leave the second one's stale value behind.
func TestWriteFilesRefusesAStaleUpdate(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a", "a another run moved")
	write("b", "old b")
	outs := []Output{{Path: "a", Body: []byte("new a"), Was: []byte("old a")}, {Path: "b", Body: []byte("new b")}}
	err := WriteFiles(root, outs)
	if err == nil || !strings.Contains(err.Error(), "no longer holds the bytes this update was built from") {
		t.Fatalf("WriteFiles over a moved destination = %v, want the stale refusal", err)
	}
	if at := filepath.Join(root, "a"); !strings.Contains(err.Error(), at) {
		t.Errorf("the refusal = %q, want it naming %s", err, at)
	}
	for name, body := range map[string]string{"a": "a another run moved", "b": "old b"} {
		if got, readErr := os.ReadFile(filepath.Join(root, name)); readErr != nil || string(got) != body {
			t.Errorf("%s = (%q, %v), want %q untouched", name, got, readErr, body)
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("root holds %d files, want the 2 it began with: the refusal staged or locked", len(entries))
	}
}

// TestWriteFilesRefusesAnAbsentDestinationItsUpdateCameFrom checks an
// update built from a destination's bytes is refused when that destination
// is gone, since those bytes are no longer what the tree holds.
func TestWriteFilesRefusesAnAbsentDestinationItsUpdateCameFrom(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	outs := []Output{{Path: "a", Body: []byte("new a"), Was: []byte("old a")}}
	err := WriteFiles(root, outs)
	if err == nil || !strings.Contains(err.Error(), "is absent and this update was built from its bytes") {
		t.Fatalf("WriteFiles over an absent destination its update came from = %v, want the refusal", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "a")); !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("stat a = %v, want it still absent: the refusal published", statErr)
	}
}

// TestWriteFilesRefusesRetryUnderLeftLock checks a retry that begins with
// the lock an interrupted run left fails on it and republishes nothing, the
// precondition WriteFiles' guarantee names.
func TestWriteFilesRefusesRetryUnderLeftLock(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(lockFile, "")
	write(".a.backup", "old a")
	err := WriteFiles(root, []Output{{Path: "a", Body: []byte("new a")}})
	if err == nil || !strings.Contains(err.Error(), "publication lock") {
		t.Fatalf("the retry = %v, want the lock refusal", err)
	}
	if !strings.Contains(err.Error(), lockFile) {
		t.Errorf("the refusal = %q, want it naming %s to remove", err, lockFile)
	}
	if _, err := os.Stat(filepath.Join(root, "a")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stat a = %v, want it still absent: the retry republished under the lock", err)
	}
}

// killState is one on-disk state a kill leaves in a publication's root:
// entries is everything the root then holds, and existed names what each
// destination held before the publication began.
type killState struct {
	name    string
	entries map[string]string
	existed map[string]string
}

// TestWriteFilesSurvivesAKillAtEverySeam asserts WriteFiles' guarantee at
// every seam, over the on-disk states a kill leaves distinguishable: each
// destination that existed holds its previous or its new body, so the tree
// still compiles, and the next run republishes the set with nothing left
// beside it. Each state is written directly, since a killed process runs
// none of the deferred cleanup an error returned from a call would reach.
func TestWriteFilesSurvivesAKillAtEverySeam(t *testing.T) {
	t.Parallel()
	outs := []Output{{Path: "a", Body: []byte("new a")}, {Path: "b", Body: []byte("new b")}, {Path: "c", Body: []byte("new c")}}
	// a and b are published over previous bodies, c is new. The second group
	// moves the destination absent before the publication to the first slot,
	// where keep() takes no backup.
	twoHeld := map[string]string{"a": "old a", "b": "old b"}
	firstNew := map[string]string{"b": "old b", "c": "old c"}
	for _, s := range []killState{{
		name:    "after the lock",
		entries: map[string]string{lockFile: "", "a": "old a", "b": "old b"},
		existed: twoHeld,
	}, {
		name:    "the first body written, not yet synced",
		entries: map[string]string{lockFile: "", "a": "old a", "b": "old b", ".a.staged": "new"},
		existed: twoHeld,
	}, {
		name:    "the first body staged",
		entries: map[string]string{lockFile: "", "a": "old a", "b": "old b", ".a.staged": "new a"},
		existed: twoHeld,
	}, {
		name:    "a later body staged",
		entries: map[string]string{lockFile: "", "a": "old a", "b": "old b", ".a.staged": "new a", ".b.staged": "new b"},
		existed: twoHeld,
	}, {
		name:    "every body staged",
		entries: map[string]string{lockFile: "", "a": "old a", "b": "old b", ".a.staged": "new a", ".b.staged": "new b", ".c.staged": "new c"},
		existed: twoHeld,
	}, {
		name:    "the first destination kept aside",
		entries: map[string]string{lockFile: "", "a": "old a", ".a.backup": "old a", "b": "old b", ".a.staged": "new a", ".b.staged": "new b", ".c.staged": "new c"},
		existed: twoHeld,
	}, {
		name:    "every destination kept aside",
		entries: map[string]string{lockFile: "", "a": "old a", ".a.backup": "old a", "b": "old b", ".b.backup": "old b", ".a.staged": "new a", ".b.staged": "new b", ".c.staged": "new c"},
		existed: twoHeld,
	}, {
		name:    "the first destination replaced",
		entries: map[string]string{lockFile: "", "a": "new a", ".a.backup": "old a", "b": "old b", ".b.backup": "old b", ".b.staged": "new b", ".c.staged": "new c"},
		existed: twoHeld,
	}, {
		name:    "a later destination replaced",
		entries: map[string]string{lockFile: "", "a": "new a", ".a.backup": "old a", "b": "new b", ".b.backup": "old b", ".c.staged": "new c"},
		existed: twoHeld,
	}, {
		name:    "every destination replaced",
		entries: map[string]string{lockFile: "", "a": "new a", ".a.backup": "old a", "b": "new b", ".b.backup": "old b", "c": "new c"},
		existed: twoHeld,
	}, {
		name:    "the backups partly removed",
		entries: map[string]string{lockFile: "", "a": "new a", "b": "new b", ".b.backup": "old b", "c": "new c"},
		existed: twoHeld,
	}, {
		name:    "before the unlock",
		entries: map[string]string{lockFile: "", "a": "new a", "b": "new b", "c": "new c"},
		existed: twoHeld,
	}, {
		name:    "an absent first destination staged",
		entries: map[string]string{lockFile: "", "b": "old b", "c": "old c", ".a.staged": "new a", ".b.staged": "new b", ".c.staged": "new c"},
		existed: firstNew,
	}, {
		name:    "an absent first destination replaced",
		entries: map[string]string{lockFile: "", "a": "new a", "b": "old b", "c": "old c", ".b.staged": "new b", ".c.staged": "new c"},
		existed: firstNew,
	}} {
		t.Run(s.name, func(t *testing.T) {
			root := t.TempDir()
			for name, body := range s.entries {
				if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			guarantee := func(when string) {
				checkPreviousBytes(t, when, root, outs, s.existed, nil)
			}
			guarantee("at the kill")
			if err := WriteFiles(root, outs); err == nil || !strings.Contains(err.Error(), lockFile) {
				t.Fatalf("a run under the lock the kill left = %v, want the refusal naming %s", err, lockFile)
			}
			guarantee("under the lock the kill left")
			if err := os.Remove(filepath.Join(root, lockFile)); err != nil {
				t.Fatal(err)
			}
			err := WriteFiles(root, outs)
			if err != nil {
				t.Fatalf("the retry = %v, want it to republish the set", err)
			}
			for _, o := range outs {
				if got, err := os.ReadFile(filepath.Join(root, o.Path)); err != nil || string(got) != string(o.Body) {
					t.Errorf("%s = (%q, %v), want the republished %q", o.Path, got, err, o.Body)
				}
			}
			left, err := os.ReadDir(root)
			if err != nil {
				t.Fatal(err)
			}
			if len(left) != len(outs) {
				names := make([]string, 0, len(left))
				for _, e := range left {
					names = append(names, e.Name())
				}
				t.Errorf("the republished root holds %v, want only the %d published files: the kill's staged files, a backup or the lock were left beside them", names, len(outs))
			}
		})
	}
}

// errInjected is what a fault returns, so a test can tell it from a real
// filesystem failure.
var errInjected = errors.New("injected failure")

// fault fails one filesystem call the publication path makes: call names
// the seam, to the path the call acts on relative to the publication's
// root, and from the path it moves away from, or the publication step a
// directory sync persists, "" for a call that names one path alone.
type fault struct{ call, from, to string }

// arm swaps the publication path's filesystem seams so that each of faults
// fails its one call and every other call runs, restoring them when the
// test ends. Paths are matched relative to root, so a row names the file it
// fails at and "." names the root's own directory entries. The seams are
// package variables, so an arming test does not run in parallel.
func arm(t *testing.T, root string, faults ...fault) {
	t.Helper()
	rel := func(name string) string {
		if r, err := filepath.Rel(root, name); err == nil {
			return r
		}
		return name
	}
	// at is the path the injected error names, which a recovery acts on.
	fail := func(call, from, to, at string) error {
		for _, f := range faults {
			if call == f.call && to == f.to && (f.from == "" || from == f.from) {
				return &fs.PathError{Op: call, Path: at, Err: errInjected}
			}
		}
		return nil
	}
	rename = func(from, to string) error {
		if err := fail("rename", rel(from), rel(to), to); err != nil {
			return err
		}
		return os.Rename(from, to)
	}
	remove = func(name string) error {
		if err := fail("remove", "", rel(name), name); err != nil {
			return err
		}
		return os.Remove(name)
	}
	lstat = func(name string) (fs.FileInfo, error) {
		if err := fail("lstat", "", rel(name), name); err != nil {
			return nil, err
		}
		return os.Lstat(name)
	}
	openRead = func(name string) (*os.File, error) {
		if err := fail("open", "", rel(name), name); err != nil {
			return nil, err
		}
		return os.Open(name)
	}
	readFile = func(name string) ([]byte, error) {
		if err := fail("read", "", rel(name), name); err != nil {
			return nil, err
		}
		return os.ReadFile(name)
	}
	createNew = func(name string, flag int, perm fs.FileMode) (*os.File, error) {
		if err := fail("create", "", rel(name), name); err != nil {
			return nil, err
		}
		return os.OpenFile(name, flag, perm)
	}
	chmod = func(name string, mode fs.FileMode) error {
		if err := fail("chmod", "", rel(name), name); err != nil {
			return err
		}
		return os.Chmod(name, mode)
	}
	link = func(oldname, newname string) error {
		if err := fail("link", rel(oldname), rel(newname), newname); err != nil {
			return err
		}
		return os.Link(oldname, newname)
	}
	syncDir = func(dir, step string) error {
		// The injected error names the step, so a row that fails one
		// directory sync can require the error to carry that sync and no
		// other: every sync of one root is otherwise the same path.
		if err := fail("syncdir", step, rel(dir), dir); err != nil {
			return &fs.PathError{Op: "syncdir(" + step + ")", Path: dir, Err: errInjected}
		}
		return persistDir(dir, step)
	}
	t.Cleanup(restoreSeams)
}

func restoreSeams() {
	rename, remove, lstat, openRead, createNew, chmod = os.Rename, os.Remove, os.Lstat, os.Open, os.OpenFile, os.Chmod
	readFile, link, syncDir = os.ReadFile, os.Link, persistDir
}

// errReturn is one error-returning call in the publication path, failed at
// one destination: entries is what the root holds before the publication,
// dirs the destinations it holds as directories, existed what each
// destination held before it, was the bytes each destination's update was
// built from, names the paths under the root the error must name because a
// recovery acts on them, says the fragments it must carry where a path does
// not tell the failed call apart from another, and landed whether the set
// is published despite the error.
type errReturn struct {
	name    string
	entries map[string]string
	dirs    []string
	existed map[string]string
	was     map[string]string
	faults  []fault
	names   []string
	says    []string
	landed  bool
}

// errReturnOuts is the set every error-return case publishes: three
// destinations, so a first and a later one are both reachable.
var errReturnOuts = []Output{{Path: "a", Body: []byte("new a")}, {Path: "b", Body: []byte("new b")}, {Path: "c", Body: []byte("new c")}}

// outs returns the set c publishes, carrying the Was of each destination c
// names bytes for.
func (c errReturn) outs() []Output {
	outs := make([]Output, len(errReturnOuts))
	copy(outs, errReturnOuts)
	for i := range outs {
		if body, ok := c.was[outs[i].Path]; ok {
			outs[i].Was = []byte(body)
		}
	}
	return outs
}

// errReturns is the fault table: every error return in the publication
// path crossed with the destination layouts it reaches, one row per case
// of TestWriteFilesKeepsPreviousBytesAtEveryErrorReturn. publicationPath
// owns which rows each error return has, the reason the eight it cannot
// reach have none (stage's Write, Sync, Close and remove, persistDir's Sync
// and Close, lockRoot's Close, WriteFiles' remove), and the count
// TestFaultTableComesFromThePublicationPath derives and logs, so a
// crossing nobody wrote fails rather than quietly shrinking it.
func errReturns() []errReturn {
	// Each layout puts a destination that did not exist before in a
	// different slot, so a rollback's remove arm is reached at the first
	// destination and at a later one.
	twoHeld := map[string]string{"a": "old a", "b": "old b"}
	firstNew := map[string]string{"b": "old b", "c": "old c"}
	middleNew := map[string]string{"a": "old a", "c": "old c"}
	// The adopted layouts put a destination absent beside the backup an
	// interrupted earlier publication left, so keep adopts it where it
	// otherwise takes one.
	allHeld := map[string]string{"a": "old a", "b": "old b", "c": "old c"}
	firstAdopted := map[string]string{".a.backup": "old a", "b": "old b", "c": "old c"}
	middleAdopted := map[string]string{"a": "old a", ".b.backup": "old b", "c": "old c"}
	held := func(extra map[string]string) map[string]string {
		entries := map[string]string{"a": "old a", "b": "old b"}
		maps.Copy(entries, extra)
		return entries
	}
	return []errReturn{{
		name:    "taking the lock",
		entries: held(map[string]string{lockFile: ""}),
		existed: twoHeld,
		names:   []string{lockFile},
	}, {
		name:    "releasing the lock",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "remove", to: lockFile}},
		names:   []string{lockFile},
		landed:  true,
	}, {
		name:    "persisting the lock",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "syncdir", from: stepLocked, to: "."}},
		says:    []string{"syncdir(" + stepLocked + ")"},
	}, {
		name:    "persisting the lock's removal",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "syncdir", from: stepUnlocked, to: "."}},
		says:    []string{"syncdir(" + stepUnlocked + ")"},
		landed:  true,
	}, {
		name:    "validating the first destination",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "lstat", to: "a"}},
		names:   []string{"a"},
	}, {
		name:    "validating a later destination",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "lstat", to: "b"}},
		names:   []string{"b"},
	}, {
		name:    "refusing the first absent destination its update came from",
		entries: map[string]string{"b": "old b", "c": "old c"},
		existed: firstNew,
		was:     map[string]string{"a": "old a"},
		names:   []string{"a"},
	}, {
		name:    "refusing a later absent destination its update came from",
		entries: map[string]string{"a": "old a", "c": "old c"},
		existed: middleNew,
		was:     map[string]string{"b": "old b"},
		names:   []string{"b"},
	}, {
		name:    "refusing the first destination as a non-regular file",
		entries: map[string]string{"b": "old b"},
		existed: map[string]string{"b": "old b"},
		dirs:    []string{"a"},
		names:   []string{"a"},
	}, {
		name:    "refusing a later destination as a non-regular file",
		entries: map[string]string{"a": "old a"},
		existed: map[string]string{"a": "old a"},
		dirs:    []string{"b"},
		names:   []string{"b"},
	}, {
		name:    "reading the first destination",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "read", to: "a"}},
		names:   []string{"a"},
	}, {
		name:    "reading a later destination",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "read", to: "b"}},
		names:   []string{"b"},
	}, {
		name:    "refusing the first destination its update did not come from",
		entries: held(nil),
		existed: twoHeld,
		was:     map[string]string{"a": "a the update came from"},
		names:   []string{"a"},
	}, {
		name:    "refusing a later destination its update did not come from",
		entries: held(nil),
		existed: twoHeld,
		was:     map[string]string{"b": "b the update came from"},
		names:   []string{"b"},
	}, {
		name:    "reading the first destination's backup name",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "lstat", to: ".a.backup"}},
		names:   []string{"a", ".a.backup"},
	}, {
		name:    "reading a later destination's backup name",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "lstat", to: ".b.backup"}},
		names:   []string{"b", ".b.backup"},
	}, {
		name:    "sweeping the first destination's staged leftover",
		entries: held(map[string]string{".a.staged": "stale a"}),
		existed: twoHeld,
		faults:  []fault{{call: "remove", to: ".a.staged"}},
		names:   []string{".a.staged"},
	}, {
		name:    "sweeping a later destination's staged leftover",
		entries: held(map[string]string{".b.staged": "stale b"}),
		existed: twoHeld,
		faults:  []fault{{call: "remove", to: ".b.staged"}},
		names:   []string{".b.staged"},
	}, {
		name:    "staging the first body",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "create", to: ".a.staged"}},
		names:   []string{".a.staged"},
	}, {
		name:    "staging a later body",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "create", to: ".b.staged"}},
		names:   []string{".b.staged"},
	}, {
		name:    "setting the first staged file's mode",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "chmod", to: ".a.staged"}},
		names:   []string{".a.staged"},
	}, {
		name:    "setting a later staged file's mode",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "chmod", to: ".b.staged"}},
		names:   []string{".b.staged"},
	}, {
		name:    "replacing the first destination's leftover backup",
		entries: held(map[string]string{".a.backup": "kept a"}),
		existed: twoHeld,
		faults:  []fault{{call: "remove", to: ".a.backup"}},
		names:   []string{".a.backup"},
	}, {
		name:    "replacing a later destination's leftover backup",
		entries: held(map[string]string{".b.backup": "kept b"}),
		existed: twoHeld,
		faults:  []fault{{call: "remove", to: ".b.backup"}},
		names:   []string{".b.backup"},
	}, {
		name:    "refusing the first destination's non-regular backup",
		entries: held(nil),
		existed: twoHeld,
		dirs:    []string{".a.backup"},
		names:   []string{"a", ".a.backup"},
	}, {
		name:    "refusing a later destination's non-regular backup",
		entries: held(nil),
		existed: twoHeld,
		dirs:    []string{".b.backup"},
		names:   []string{"b", ".b.backup"},
	}, {
		name:    "keeping the first destination aside",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "link", from: "a", to: ".a.backup"}},
		names:   []string{".a.backup"},
	}, {
		name:    "keeping a later destination aside",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "link", from: "b", to: ".b.backup"}},
		names:   []string{".b.backup"},
	}, {
		name:    "persisting the kept backups",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "syncdir", from: stepKept, to: "."}},
		says:    []string{"syncdir(" + stepKept + ")"},
	}, {
		name:    "installing the first staged file",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "rename", from: ".a.staged", to: "a"}},
		names:   []string{"a"},
	}, {
		name:    "installing a later staged file",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "rename", from: ".b.staged", to: "b"}},
		names:   []string{"b"},
	}, {
		name:    "persisting the installed set",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "syncdir", from: stepInstalled, to: "."}},
		says:    []string{"syncdir(" + stepInstalled + ")"},
	}, {
		name:    "restoring the first destination during rollback",
		entries: firstAdopted,
		existed: allHeld,
		faults:  []fault{{call: "rename", from: ".b.staged", to: "b"}, {call: "rename", from: ".a.backup", to: "a"}},
		names:   []string{"a", ".a.backup"},
	}, {
		name:    "restoring a later destination during rollback",
		entries: middleAdopted,
		existed: allHeld,
		faults:  []fault{{call: "rename", from: ".c.staged", to: "c"}, {call: "rename", from: ".b.backup", to: "b"}},
		names:   []string{"b", ".b.backup"},
	}, {
		name:    "dropping the first restored destination's backup name",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "rename", from: ".b.staged", to: "b"}, {call: "remove", to: ".a.backup"}},
		names:   []string{"a", ".a.backup"},
	}, {
		name:    "dropping a later restored destination's backup name",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "rename", from: ".c.staged", to: "c"}, {call: "remove", to: ".b.backup"}},
		names:   []string{"b", ".b.backup"},
	}, {
		name:    "removing the first destination during rollback",
		entries: map[string]string{"b": "old b", "c": "old c"},
		existed: firstNew,
		faults:  []fault{{call: "rename", from: ".b.staged", to: "b"}, {call: "remove", to: "a"}},
		names:   []string{"a"},
	}, {
		name:    "removing a later destination during rollback",
		entries: map[string]string{"a": "old a", "c": "old c"},
		existed: middleNew,
		faults:  []fault{{call: "rename", from: ".c.staged", to: "c"}, {call: "remove", to: "b"}},
		names:   []string{"b"},
	}, {
		name:    "persisting the rollback",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "rename", from: ".b.staged", to: "b"}, {call: "syncdir", from: stepRolledBack, to: "."}},
		says:    []string{"syncdir(" + stepRolledBack + ")"},
	}, {
		name:    "dropping the first destination's backup",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "remove", to: ".a.backup"}},
		names:   []string{".a.backup"},
		landed:  true,
	}, {
		name:    "dropping a later destination's backup",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "remove", to: ".b.backup"}},
		names:   []string{".b.backup"},
		landed:  true,
	}, {
		name:    "persisting the dropped backups",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "syncdir", from: stepDropped, to: "."}},
		says:    []string{"syncdir(" + stepDropped + ")"},
		landed:  true,
	}, {
		name:    "opening a directory to persist its entries",
		entries: held(nil),
		existed: twoHeld,
		faults:  []fault{{call: "open", to: "."}},
		says:    []string{"a crash loses what " + stepLocked + " wrote in it"},
	}}
}

// TestWriteFilesKeepsPreviousBytesAtEveryErrorReturn asserts the guarantee
// on the axis a kill cannot reach: a call returning an error. At each of
// errReturns' cases the previous bytes must be at the destination or in its
// backup, the error must name every path a recovery acts on, and the next
// run must either republish the set or refuse naming what the operator has
// to resolve.
func TestWriteFilesKeepsPreviousBytesAtEveryErrorReturn(t *testing.T) {
	for _, c := range errReturns() {
		outs := c.outs()
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			for _, name := range c.dirs {
				if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			for name, body := range c.entries {
				if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			guarantee := func(when string) {
				checkPreviousBytes(t, when, root, outs, c.existed, c.dirs)
			}
			arm(t, root, c.faults...)
			err := WriteFiles(root, outs)
			if err == nil {
				t.Fatalf("WriteFiles with %s failing = nil, want the error that return carries", c.name)
			}
			guarantee("at the error return")
			for _, name := range c.names {
				if at := filepath.Join(root, name); !strings.Contains(err.Error(), at) {
					t.Errorf("the error = %q, want it naming %s, which a recovery acts on", err, at)
				}
			}
			for _, says := range c.says {
				if !strings.Contains(err.Error(), says) {
					t.Errorf("the error = %q, want it carrying %q: without it the case cannot tell this call's failure from another's at the same path", err, says)
				}
			}
			// Nothing after this error return removes a backup or the lock,
			// so every one still on disk has to be in the message.
			for _, o := range outs {
				at := filepath.Join(root, "."+o.Path+".backup")
				if _, left := c.entries["."+o.Path+".backup"]; left {
					continue
				}
				if _, statErr := os.Lstat(at); statErr == nil && !strings.Contains(err.Error(), at) {
					t.Errorf("the error = %q, want it naming %s, the backup it left holding %s's previous bytes", err, at, o.Path)
				}
			}
			if lock := filepath.Join(root, lockFile); c.faults != nil {
				if _, statErr := os.Lstat(lock); statErr == nil && !strings.Contains(err.Error(), lock) {
					t.Errorf("the error = %q, want it naming the lock %s it left", err, lock)
				}
			}
			if c.landed {
				for _, o := range outs {
					if got, readErr := os.ReadFile(filepath.Join(root, o.Path)); readErr != nil || string(got) != string(o.Body) {
						t.Errorf("%s = (%q, %v), want the published %q: the error came after the set landed", o.Path, got, readErr, o.Body)
					}
				}
			}
			restoreSeams()
			if err := os.Remove(filepath.Join(root, lockFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Fatal(err)
			}
			// A destination, or a backup name beside a destination that is
			// there, held by something that is not a regular file is the
			// one state only the operator can resolve: the retry must
			// refuse it naming what to act on. A destination beside its own
			// regular backup is not one, since it holds a whole body.
			blocked, blockedNames := "", []string(nil)
			for _, o := range outs {
				fi, present := os.Lstat(filepath.Join(root, o.Path))
				if present != nil {
					continue
				}
				if !fi.Mode().IsRegular() {
					blocked, blockedNames = o.Path+", which is not a regular file", []string{o.Path}
					break
				}
				backup := "." + o.Path + ".backup"
				bfi, held := os.Lstat(filepath.Join(root, backup))
				if held == nil && !bfi.Mode().IsRegular() {
					blocked, blockedNames = backup+", which is not a regular file", []string{backup}
					break
				}
			}
			// The retry carries no Was: a generator whose update came from
			// bytes another run moved rebuilds it from what the destination
			// holds now, which is what its refusal asks for.
			retry := WriteFiles(root, errReturnOuts)
			if blocked != "" {
				if retry == nil {
					t.Fatalf("the retry republished over %s", blocked)
				}
				for _, at := range blockedNames {
					if !strings.Contains(retry.Error(), filepath.Join(root, at)) {
						t.Errorf("the retry's refusal = %q, want it naming %s to remove", retry, filepath.Join(root, at))
					}
				}
				guarantee("after the retry's refusal")
				return
			}
			if retry != nil {
				t.Fatalf("the retry = %v, want it to republish the set", retry)
			}
			for _, o := range outs {
				if got, readErr := os.ReadFile(filepath.Join(root, o.Path)); readErr != nil || string(got) != string(o.Body) {
					t.Errorf("%s = (%q, %v), want the republished %q", o.Path, got, readErr, o.Body)
				}
			}
			left, readErr := os.ReadDir(root)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if len(left) != len(outs) {
				names := make([]string, 0, len(left))
				for _, e := range left {
					names = append(names, e.Name())
				}
				t.Errorf("the republished root holds %v, want only the %d published files", names, len(outs))
			}
		})
	}
}

// stagedBase is the base name stage writes beside the destination named
// dest, which a failure test fails the publication rename of.
func stagedBase(dest string) string { return filepath.Base(stagedName(dest)) }

// committed reports whether every destination under root holds its new
// body, the point after which a publication has deliberately dropped the
// previous bytes. Before it, every destination that existed must still have
// its previous bytes at the destination or in its backup.
func committed(root string, outs []Output) bool {
	for _, o := range outs {
		got, err := os.ReadFile(filepath.Join(root, o.Path))
		if err != nil || string(got) != string(o.Body) {
			return false
		}
	}
	return true
}

// checkPreviousBytes asserts WriteFiles' guarantee over root: a destination
// that did not exist is absent or holds its new body, one the root holds as
// a directory still holds it, and one that existed has its previous bytes
// at the destination or in its backup until the whole set is in place.
func checkPreviousBytes(t *testing.T, when, root string, outs []Output, existed map[string]string, dirs []string) {
	t.Helper()
	done := committed(root, outs)
	for _, name := range dirs {
		if fi, err := os.Lstat(filepath.Join(root, name)); err != nil || !fi.IsDir() {
			t.Errorf("%s, %s is no longer the directory the root held: the publication replaced what it had to refuse", when, name)
		}
	}
	for _, o := range outs {
		if slices.Contains(dirs, o.Path) {
			continue
		}
		prev, held := existed[o.Path]
		got, err := os.ReadFile(filepath.Join(root, o.Path))
		backup, backupErr := os.ReadFile(filepath.Join(root, "."+o.Path+".backup"))
		switch {
		case !held:
			if !errors.Is(err, fs.ErrNotExist) && (err != nil || string(got) != string(o.Body)) {
				t.Errorf("%s, %s = (%q, %v), want it absent or holding its new %q: it existed before the publication under no body", when, o.Path, got, err, o.Body)
			}
		case done:
		case err == nil && string(got) == prev:
		case backupErr == nil && string(backup) == prev:
		default:
			t.Errorf("%s, %s = (%q, %v) and .%s.backup = (%q, %v), want %s's previous %q at one of them: the set is not in place, so those bytes are the only copy", when, o.Path, got, err, o.Path, backup, backupErr, o.Path, prev)
		}
	}
}
