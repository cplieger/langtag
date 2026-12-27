// Command pin writes internal/cldr/cldr.go, the one pin every langtag
// table generator reads, fetching each file it pins to record its SHA-256,
// and the copy of each unversioned file it re-pins under internal/cldr/pinned.
//
//	go -C internal/gen run ./pin -release <tag> -json <cldr-json release>  move the CLDR pin
//	go -C internal/gen run ./pin -iso                                      re-pin the ISO 639-2 file today
//	go -C internal/gen run ./pin -registry                                 re-pin the IANA Language Subtag Registry
//	go -C internal/gen run ./pin -registry-file <file>                     re-pin the registry to this file
//
// Then go generate ./... in langtag's module root regenerates the tables.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"maps"
	"os"
	"time"

	"github.com/cplieger/langtag/v3/internal/cldr"
	"github.com/cplieger/langtag/v3/internal/gen/publish"
	"github.com/cplieger/langtag/v3/internal/gen/source"
)

// pinFile is the file this command writes, relative to the module root.
const pinFile = "internal/cldr/cldr.go"

func main() {
	release := flag.String("release", "", "move the pin to this CLDR release tag")
	jsonVersion := flag.String("json", "", "with -release, the cldr-json release packaging it")
	iso := flag.Bool("iso", false, "fetch the ISO 639-2 file again and pin it at today's date")
	registry := flag.Bool("registry", false, "fetch the IANA Language Subtag Registry again and pin it")
	registryFile := flag.String("registry-file", "", "pin this file as the IANA Language Subtag Registry, without fetching it")
	root := flag.String("root", source.Root, "langtag's module root")
	flag.Parse()
	today := time.Now().UTC().Format(time.DateOnly)
	req := request{release: *release, jsonVersion: *jsonVersion, today: today, iso: *iso, registry: *registry || *registryFile != ""}
	if err := run(context.Background(), *root, req, registryFrom(*registryFile, source.Get)); err != nil {
		fmt.Fprintln(os.Stderr, "pin:", err)
		os.Exit(1)
	}
}

// request is what one run moves: the CLDR pin to release and jsonVersion
// when release is set, the ISO 639-2 pin to today when iso is, and the
// registry's pin when registry is.
type request struct {
	release, jsonVersion, today string
	iso, registry               bool
}

// moves reports whether req re-pins f, an unversioned file.
func (req request) moves(f cldr.File) bool {
	return (f == cldr.ISO6392 && req.iso) || (f == cldr.Registry && req.registry)
}

// getFunc returns a file at a pin without checking it; source.Get outside
// tests.
type getFunc func(ctx context.Context, f cldr.File, p cldr.Pin) ([]byte, error)

// registryFrom returns get, reading the registry from file when one is named.
func registryFrom(file string, get getFunc) getFunc {
	if file == "" {
		return get
	}
	return func(ctx context.Context, f cldr.File, p cldr.Pin) ([]byte, error) {
		if f == cldr.Registry {
			return os.ReadFile(file)
		}
		return get(ctx, f, p)
	}
}

// run writes root's pin file for req, and the copy of each unversioned file
// whose pin moves, fetching every file whose pin moves.
// It refuses a cldr-json release that does not package the CLDR release, a
// pin file holding anything but the compiled pin its update was built from,
// and writes nothing when any fetch fails, as when cldr-json lacks the
// release.
func run(ctx context.Context, root string, req request, get getFunc) error {
	next, err := req.pin()
	if err != nil {
		return err
	}
	fetched := cldr.ISOFetched
	compiled := make(map[string]string, len(cldr.Files()))
	for _, f := range cldr.Files() {
		compiled[f.Name()] = f.SHA256()
	}
	sums := maps.Clone(compiled)
	var outs []publish.Output
	for _, f := range cldr.Files() {
		if (f.Versioned() && req.release == "") || (!f.Versioned() && !req.moves(f)) {
			continue
		}
		b, getErr := get(ctx, f, next)
		if getErr != nil {
			return getErr
		}
		sums[f.Name()] = cldr.SHA256(b)
		if !f.Versioned() {
			outs = append(outs, publish.Output{Path: f.CopyPath(), Body: b})
		}
	}
	if req.iso {
		fetched = req.today
	}
	src, err := render(next, fetched, sums)
	if err != nil {
		return err
	}
	// Every sum this update keeps comes from the compiled pin, so the
	// publication refuses unless the pin file still holds it. Two runs
	// moving different files would otherwise each restore the other's old
	// sum, and the second would report success.
	was, err := render(cldr.Pinned(), cldr.ISOFetched, compiled)
	if err != nil {
		return err
	}
	return publish.Write(ctx, root, append(outs, publish.Output{Path: pinFile, Body: src, Was: was}))
}

// pin returns the CLDR pin req moves to, refusing a request that moves
// nothing or names a cldr-json release without its CLDR release.
func (req request) pin() (cldr.Pin, error) {
	switch {
	case req.release == "" && !req.iso && !req.registry:
		return cldr.Pin{}, errors.New("nothing to move: give -release and -json, -iso or -registry")
	case req.release == "" && req.jsonVersion != "":
		return cldr.Pin{}, errors.New("-json needs -release, the CLDR release it packages")
	case req.release == "":
		return cldr.Pinned(), nil
	}
	if err := checkRelease(req.release, req.jsonVersion); err != nil {
		return cldr.Pin{}, err
	}
	return cldr.Pin{Release: req.release, JSONVersion: req.jsonVersion}, nil
}

// checkRelease refuses a malformed tag and a cldr-json release packaging
// another CLDR release, so the pin never names two.
func checkRelease(release, jsonVersion string) error {
	if err := cldr.CheckTag(release); err != nil {
		return err
	}
	if jsonVersion == "" {
		return errors.New("-release needs -json, the cldr-json release packaging it")
	}
	if err := cldr.CheckTag(jsonVersion); err != nil {
		return err
	}
	packaged, err := cldr.ReleaseOf(jsonVersion)
	if err != nil {
		return err
	}
	if packaged != release {
		return fmt.Errorf("cldr-json %s packages CLDR %s, not %s", jsonVersion, packaged, release)
	}
	return nil
}

// render returns cldr.go's source for p, the ISO 639-2 file's fetch date and
// sums, the SHA-256 of each cldr.Files entry by name.
func render(p cldr.Pin, isoFetched string, sums map[string]string) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("// Code generated by go -C internal/gen run ./pin; DO NOT EDIT.\n\npackage cldr\n\n")
	b.WriteString("// The CLDR release every table reads, the cldr-json release packaging it,\n")
	b.WriteString("// and the day the unversioned ISO 639-2 file was fetched.\n")
	fmt.Fprintf(&b, "const (\n\tRelease = %q\n\tJSONVersion = %q\n\tISOFetched = %q\n)\n\n", p.Release, p.JSONVersion, isoFetched)
	b.WriteString("// sums holds the SHA-256 of each File by name.\n")
	b.WriteString("var sums = map[string]string{\n")
	for _, f := range cldr.Files() {
		fmt.Fprintf(&b, "\t%q: %q,\n", f.Name(), sums[f.Name()])
	}
	b.WriteString("}\n")
	return format.Source(b.Bytes())
}
