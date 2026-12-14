package publish

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestWritePublishesTheSet checks every body lands at its
// destination, readable by every reader of the repo, with nothing left
// beside them.
func TestWritePublishesTheSet(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a"), []byte("old a"), 0o600); err != nil {
		t.Fatal(err)
	}
	outs := []Output{{Path: "a", Body: []byte("new a")}, {Path: "b", Body: []byte("new b")}, {Path: "sub/c", Body: []byte("new c")}}
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := Write(root, outs); err != nil {
		t.Fatal(err)
	}
	for _, o := range outs {
		at := filepath.Join(root, o.Path)
		if got, err := os.ReadFile(at); err != nil || string(got) != string(o.Body) {
			t.Errorf("%s = (%q, %v), want the published %q", o.Path, got, err, o.Body)
		}
		checkPublishedMode(t, at, 0o644)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("the published root holds %v, want a, b and sub: the temporary directory was left behind", names)
	}
}

// checkPublishedMode asserts name's mode where the platform has Unix
// permission bits, and on Windows, which reports 0666 for any writable
// regular file, only that the file is writable.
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

// TestWriteLeavesDestinationsUntouchedUntilTheFirstRename checks an
// interrupted publication, one failing at the rename that installs the
// first body, leaves every destination holding the whole body it held, not
// a part of its new one, and leaves no temporary directory behind. It swaps
// rename, so it does not run in parallel.
func TestWriteLeavesDestinationsUntouchedUntilTheFirstRename(t *testing.T) {
	root := t.TempDir()
	previous := map[string]string{"a": "old a", "b": "old b"}
	for name, body := range previous {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rename = func(from, to string) error { return errors.New("interrupted") }
	t.Cleanup(func() { rename = os.Rename })
	outs := []Output{{Path: "a", Body: []byte("new a")}, {Path: "b", Body: []byte("new b")}}
	if err := Write(root, outs); err == nil {
		t.Fatal("Write with a failing first rename succeeded")
	}
	for name, body := range previous {
		if got, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(got) != body {
			t.Errorf("%s = (%q, %v), want the whole previous %q", name, got, err, body)
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(previous) {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("the interrupted root holds %v, want only a and b: the temporary directory was left behind", names)
	}
}

// TestWriteRepublishesOverAHalfPublishedSet checks a publication that
// fails at the rename installing the second body leaves the first body
// installed and the second destination holding its previous bytes, and that
// running the publication again over that tree lands the whole set. It swaps
// rename, so it does not run in parallel.
func TestWriteRepublishesOverAHalfPublishedSet(t *testing.T) {
	root := t.TempDir()
	for name, body := range map[string]string{"a": "old a", "b": "old b"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	assertTree := func(want map[string]string) {
		t.Helper()
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != len(want) {
			names := make([]string, 0, len(entries))
			for _, e := range entries {
				names = append(names, e.Name())
			}
			t.Errorf("the root holds %v, want %d files: the temporary directory was left behind", names, len(want))
		}
		for name, body := range want {
			if got, readErr := os.ReadFile(filepath.Join(root, name)); readErr != nil || string(got) != body {
				t.Errorf("%s = (%q, %v), want %q", name, got, readErr, body)
			}
		}
	}
	outs := []Output{{Path: "a", Body: []byte("new a")}, {Path: "b", Body: []byte("new b")}, {Path: "c", Body: []byte("new c")}}
	rename = func(from, to string) error {
		if filepath.Base(to) == "b" {
			return errors.New("disk full")
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { rename = os.Rename })
	if err := Write(root, outs); err == nil {
		t.Fatal("Write with a failing second rename succeeded")
	}
	assertTree(map[string]string{"a": "new a", "b": "old b"})
	rename = os.Rename
	if err := Write(root, outs); err != nil {
		t.Fatal(err)
	}
	assertTree(map[string]string{"a": "new a", "b": "new b", "c": "new c"})
	for _, name := range []string{"a", "b", "c"} {
		checkPublishedMode(t, filepath.Join(root, name), 0o644)
	}
}

// TestWriteRefusesUnreplaceableDestination checks a destination that is
// not a regular file stops the publication before anything is replaced.
func TestWriteRefusesUnreplaceableDestination(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a"), []byte("old a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "b"), 0o700); err != nil {
		t.Fatal(err)
	}
	err := Write(root, []Output{{Path: "a", Body: []byte("new a")}, {Path: "b", Body: []byte("new b")}})
	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("Write onto a directory = %v, want the refusal naming it", err)
	}
	if at := filepath.Join(root, "b"); !strings.Contains(err.Error(), at) {
		t.Errorf("the refusal = %q, want it naming %s", err, at)
	}
	if got, err := os.ReadFile(filepath.Join(root, "a")); err != nil || string(got) != "old a" {
		t.Errorf("a = (%q, %v), want the previous %q: the first file was replaced", got, err, "old a")
	}
}

// TestWriteRefusesAStaleUpdate checks a destination holding bytes
// other than the ones an update was built from stops the publication before
// anything is replaced, so two runs that each built their update from the
// same compiled tables cannot leave the second one's stale value behind.
func TestWriteRefusesAStaleUpdate(t *testing.T) {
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
	err := Write(root, outs)
	if err == nil || !strings.Contains(err.Error(), "no longer holds the bytes this update was built from") {
		t.Fatalf("Write over a moved destination = %v, want the stale refusal", err)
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
		t.Errorf("root holds %d files, want the 2 it began with: the refusal staged", len(entries))
	}
}

// TestWriteRefusesAnAbsentDestinationItsUpdateCameFrom checks an
// update built from a destination's bytes is refused when that destination
// is gone, since those bytes are no longer what the tree holds.
func TestWriteRefusesAnAbsentDestinationItsUpdateCameFrom(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	outs := []Output{{Path: "a", Body: []byte("new a"), Was: []byte("old a")}}
	err := Write(root, outs)
	if err == nil || !strings.Contains(err.Error(), "is absent and this update was built from its bytes") {
		t.Fatalf("Write over an absent destination its update came from = %v, want the refusal", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "a")); !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("stat a = %v, want it still absent: the refusal published", statErr)
	}
}
