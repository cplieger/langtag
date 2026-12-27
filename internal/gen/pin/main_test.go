package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/langtag/v3/internal/cldr"
)

func pinnedSums() map[string]string {
	out := map[string]string{}
	for _, f := range cldr.Files() {
		out[f.Name()] = f.SHA256()
	}
	return out
}

// TestRenderIsCheckedIn checks cldr.go is exactly what this command writes
// for the values it holds, so a pin move rewrites the whole file and changes
// only those values.
func TestRenderIsCheckedIn(t *testing.T) {
	t.Parallel()
	want, err := render(cldr.Pinned(), cldr.ISOFetched, pinnedSums())
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(pinFile)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("internal/cldr/cldr.go differs from what go -C internal/gen run ./pin writes for its own pin:\n%s", want)
	}
}

// fakeGet serves "<name> at <release or cldr-json version>" as each file's
// body and counts the fetches.
type fakeGet struct {
	fetched []string
	fail    string
}

func (g *fakeGet) get(_ context.Context, f cldr.File, p cldr.Pin) ([]byte, error) {
	g.fetched = append(g.fetched, f.Base())
	if f.Base() == g.fail {
		return nil, fmt.Errorf("fetch %s: 404 Not Found", f.URL(p))
	}
	return []byte(f.Name() + " at " + p.Release + " " + p.JSONVersion), nil
}

// moduleRoot returns a tree holding the pin file this command's compiled
// values render, which is what the module root holds whenever the command
// can run at all: its update is built from those values, so the
// publication refuses a root whose pin file says anything else.
func moduleRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{filepath.Dir(pinFile), filepath.Dir(cldr.Registry.CopyPath())} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	src, err := render(cldr.Pinned(), cldr.ISOFetched, pinnedSums())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(pinFile)), src, 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestRunMovesTheCLDRPin(t *testing.T) {
	t.Parallel()
	root, g := moduleRoot(t), &fakeGet{}
	if err := run(t.Context(), root, request{release: "release-49", jsonVersion: "49.0.0", today: "2027-01-02"}, g.get); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(pinFile)))
	if err != nil {
		t.Fatal(err)
	}
	next := cldr.Pin{Release: "release-49", JSONVersion: "49.0.0"}
	want := pinnedSums()
	for _, f := range cldr.Files() {
		if f.Versioned() {
			want[f.Name()] = cldr.SHA256([]byte(f.Name() + " at release-49 49.0.0"))
		}
	}
	wantSrc, err := render(next, cldr.ISOFetched, want)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, wantSrc) {
		t.Errorf("the pin after -release release-49 -json 49.0.0 is:\n%s\nwant:\n%s", got, wantSrc)
	}
	for _, f := range []cldr.File{cldr.ISO6392, cldr.Registry} {
		if slices.Contains(g.fetched, f.Base()) {
			t.Errorf("-release fetched %v, want %s kept at its pin", g.fetched, f.Base())
		}
	}
}

func TestRunRegistryMovesOnlyTheRegistry(t *testing.T) {
	t.Parallel()
	root, g := moduleRoot(t), &fakeGet{}
	if err := run(t.Context(), root, request{registry: true, today: "2027-01-02"}, g.get); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(pinFile)))
	if err != nil {
		t.Fatal(err)
	}
	want := pinnedSums()
	want[cldr.Registry.Name()] = cldr.SHA256([]byte(cldr.Registry.Name() + " at " + cldr.Release + " " + cldr.JSONVersion))
	wantSrc, err := render(cldr.Pinned(), cldr.ISOFetched, want)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, wantSrc) {
		t.Errorf("the pin after -registry is:\n%s\nwant:\n%s", got, wantSrc)
	}
	checkCopy(t, root, cldr.Registry)
	if strings.Join(g.fetched, " ") != cldr.Registry.Base() {
		t.Errorf("-registry fetched %v, want only the registry", g.fetched)
	}
}

func TestRunISOKeepsTheCLDRPin(t *testing.T) {
	t.Parallel()
	root, g := moduleRoot(t), &fakeGet{}
	if err := run(t.Context(), root, request{iso: true, today: "2027-01-02"}, g.get); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(pinFile)))
	if err != nil {
		t.Fatal(err)
	}
	want := pinnedSums()
	want[cldr.ISO6392.Name()] = cldr.SHA256([]byte(cldr.ISO6392.Name() + " at " + cldr.Release + " " + cldr.JSONVersion))
	wantSrc, err := render(cldr.Pinned(), "2027-01-02", want)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, wantSrc) {
		t.Errorf("the pin after -iso is:\n%s\nwant:\n%s", got, wantSrc)
	}
	checkCopy(t, root, cldr.ISO6392)
	if strings.Join(g.fetched, " ") != cldr.ISO6392.Base() {
		t.Errorf("-iso fetched %v, want only the ISO 639-2 file", g.fetched)
	}
}

// checkCopy fails t unless root holds f's fetched body as its copy.
func checkCopy(t *testing.T, root string, f cldr.File) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.CopyPath())))
	if want := f.Name() + " at " + cldr.Release + " " + cldr.JSONVersion; err != nil || string(got) != want {
		t.Errorf("the copy of %s = (%q, %v), want the fetched %q", f.Base(), got, err, want)
	}
}

// TestRunRefuses checks every refusal leaves the pin as it was.
func TestRunRefuses(t *testing.T) {
	t.Parallel()
	unchanged, err := render(cldr.Pinned(), cldr.ISOFetched, pinnedSums())
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		req     request
		fail    string
		wantErr string
	}{
		"nothing to move":        {request{}, "", "nothing to move"},
		"no cldr-json release":   {request{release: "release-49"}, "", "-release needs -json"},
		"cldr-json alone":        {request{iso: true, jsonVersion: "49.0.0"}, "", "-json needs -release"},
		"another release's json": {request{release: "release-49", jsonVersion: "48.0.0"}, "", "cldr-json 48.0.0 packages CLDR release-48, not release-49"},
		"minor of a release":     {request{release: "release-49", jsonVersion: "49.1.0"}, "", "packages CLDR release-49-1"},
		"unsafe release":         {request{release: "release-49\"", jsonVersion: "49.0.0"}, "", "release tag"},
		"unsafe json":            {request{release: "release-49", jsonVersion: "49.0.0/.."}, "", "release tag"},
		"cldr-json lacks it":     {request{release: "release-49", jsonVersion: "49.0.0"}, "scripts.json", "404"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := moduleRoot(t)
			err := run(t.Context(), root, c.req, (&fakeGet{fail: c.fail}).get)
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("run = %v, want an error containing %q", err, c.wantErr)
			}
			got, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(pinFile)))
			if readErr != nil || !bytes.Equal(got, unchanged) {
				t.Errorf("%s = (%q, %v), want the pin it held, untouched: run rewrote it though it refused", pinFile, got, readErr)
			}
		})
	}
}

// TestRunRefusesAnUpdateBuiltFromAMovedPin checks the second of two runs
// that each built their update from the same compiled pin refuses rather
// than restoring the sum the first one moved. The two move different files,
// so only the pin each update was built from tells them apart.
func TestRunRefusesAnUpdateBuiltFromAMovedPin(t *testing.T) {
	t.Parallel()
	root := moduleRoot(t)
	if err := run(t.Context(), root, request{iso: true, today: "2027-01-02"}, (&fakeGet{}).get); err != nil {
		t.Fatal(err)
	}
	landed, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(pinFile)))
	if err != nil {
		t.Fatal(err)
	}
	err = run(t.Context(), root, request{registry: true, today: "2027-01-02"}, (&fakeGet{}).get)
	if err == nil || !strings.Contains(err.Error(), "no longer holds the bytes this update was built from") {
		t.Fatalf("the second run = %v, want the refusal of an update built from the pin the first run moved", err)
	}
	got, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(pinFile)))
	if readErr != nil || !bytes.Equal(got, landed) {
		t.Errorf("the pin = (%q, %v), want the first run's:\n%s\nthe second run restored the ISO 639-2 sum its own update was built from", got, readErr, landed)
	}
}

func TestRegistryFrom(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "registry")
	if err := os.WriteFile(file, []byte("from the file"), 0o600); err != nil {
		t.Fatal(err)
	}
	fetch := func(_ context.Context, f cldr.File, _ cldr.Pin) ([]byte, error) {
		return []byte("fetched " + f.Base()), nil
	}
	for _, c := range []struct {
		named string
		file  cldr.File
		want  string
	}{
		{file, cldr.Registry, "from the file"},
		{file, cldr.ISO6392, "fetched " + cldr.ISO6392.Base()},
		{"", cldr.Registry, "fetched " + cldr.Registry.Base()},
	} {
		if got, err := registryFrom(c.named, fetch)(t.Context(), c.file, cldr.Pinned()); err != nil || string(got) != c.want {
			t.Errorf("registryFrom(%q) of %s = %q, %v; want %q", c.named, c.file.Base(), got, err, c.want)
		}
	}
}
