// Package cldr is the one pin langtag's table generators read: the CLDR
// release, its cldr-json release and the SHA-256 of every input file, held
// in cldr.go, which go run ./internal/gen/pin writes. Every generator reads
// its inputs through Reader, so every table comes from one release.
package cldr

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/cplieger/langtag/v3/internal/gen/fetch"
)

// Pin is a CLDR release tag and the cldr-json release packaging it.
type Pin struct {
	Release, JSONVersion string
}

// Pinned returns the pin cldr.go holds.
func Pinned() Pin { return Pin{Release: Release, JSONVersion: JSONVersion} }

// origin is where a File is published.
type origin int

const (
	fromCLDR origin = iota
	fromCLDRJSON
	fromISO
	fromIANA
)

// File is one input a generator reads.
type File struct {
	// name is the file's path in its repository, which cldr.go keys its
	// SHA-256 by.
	name   string
	origin origin
	// limit bounds the download: each is several times the file's size at
	// release-48.
	limit int
}

// The inputs, each read by one generator.
var (
	LikelySubtags        = File{"common/supplemental/likelySubtags.xml", fromCLDR, 16 << 20}
	SupplementalData     = File{"common/supplemental/supplementalData.xml", fromCLDR, 4 << 20}
	LanguageInfo         = File{"common/supplemental/languageInfo.xml", fromCLDR, 4 << 20}
	Languages            = File{"cldr-json/cldr-localenames-full/main/en/languages.json", fromCLDRJSON, 1 << 20}
	Scripts              = File{"cldr-json/cldr-localenames-full/main/en/scripts.json", fromCLDRJSON, 1 << 20}
	Territories          = File{"cldr-json/cldr-localenames-full/main/en/territories.json", fromCLDRJSON, 1 << 20}
	LocaleDisplayNames   = File{"cldr-json/cldr-localenames-full/main/en/localeDisplayNames.json", fromCLDRJSON, 1 << 20}
	ISO6392              = File{"ISO-639-2_utf-8.txt", fromISO, 1 << 20}
	SupplementalMetadata = File{"common/supplemental/supplementalMetadata.xml", fromCLDR, 4 << 20}
	Registry             = File{"language-subtag-registry", fromIANA, 4 << 20}
)

// Files lists every input in the order cldr.go pins them.
func Files() []File {
	return []File{LikelySubtags, SupplementalData, LanguageInfo, Languages, Scripts, Territories, LocaleDisplayNames, ISO6392, SupplementalMetadata, Registry}
}

// Name returns f's path in its repository: common/supplemental/languageInfo.xml.
func (f File) Name() string { return f.name }

// Base returns f's file name: languageInfo.xml.
func (f File) Base() string { return path.Base(f.name) }

// Versioned reports whether f moves with the CLDR pin. The ISO 639-2 file
// and the IANA Language Subtag Registry are published without versions, so
// each keeps its own SHA-256 and moves only when asked.
func (f File) Versioned() bool { return f.origin == fromCLDR || f.origin == fromCLDRJSON }

// URL returns where f is published at p.
func (f File) URL(p Pin) string {
	switch f.origin {
	case fromCLDR:
		return "https://raw.githubusercontent.com/unicode-org/cldr/" + p.Release + "/" + f.name
	case fromCLDRJSON:
		return "https://raw.githubusercontent.com/unicode-org/cldr-json/" + p.JSONVersion + "/" + f.name
	case fromIANA:
		return "https://www.iana.org/assignments/language-subtag-registry/" + f.name
	default:
		return "https://www.loc.gov/standards/iso639-2/" + f.name
	}
}

// SHA256 returns the SHA-256 cldr.go pins f to.
func (f File) SHA256() string { return sums[f.name] }

// CopyPath returns where, under the module root, the copy of f the pin
// holds lives. Only an unversioned file has one: its publisher keeps no
// past version, so a clean checkout could not regenerate from the live one.
func (f File) CopyPath() string { return "internal/gen/cldr/pinned/" + f.Base() }

// Reader returns a function that reads a file at the pin, refusing a body
// whose SHA-256 is not the pinned one: a versioned file fetched from its
// release, an unversioned one from its copy under root, the module root.
func Reader(root string) func(ctx context.Context, f File) ([]byte, error) {
	return func(ctx context.Context, f File) ([]byte, error) {
		var b []byte
		var err error
		if f.Versioned() {
			b, err = Get(ctx, f, Pinned())
		} else {
			b, err = os.ReadFile(filepath.Join(root, filepath.FromSlash(f.CopyPath())))
		}
		if err != nil {
			return nil, err
		}
		if err := check(f, b); err != nil {
			return nil, err
		}
		return b, nil
	}
}

// Output is one file a generator writes, Path relative to the module root.
type Output struct {
	Path string
	Body []byte
	// Was, when not nil, is the body the generator built Body from. The
	// publication refuses unless Path still holds those bytes, which is
	// what stops a generator whose update came from the compiled tables
	// from restoring a value another run has moved.
	Was []byte
}

// rename is the publication's install step, as a package variable so that a
// test can fail it and read the state that leaves. A test that swaps it does
// not run in parallel.
var rename = os.Rename

// WriteFiles writes outs under root. Every destination is validated and
// every body written in a temporary directory before the first rename, so a
// refusal or a failure while building leaves the tree as it was, and one
// rename replaces a whole file.
//
// A failure part way through the renames leaves the set half published,
// which git shows and git checkout undoes.
func WriteFiles(root string, outs []Output) error {
	dests := make([]string, len(outs))
	for i, o := range outs {
		dests[i] = filepath.Join(root, filepath.FromSlash(o.Path))
		if err := checkDestination(dests[i], o.Was); err != nil {
			return err
		}
	}
	// The temporary directory lives under root so that every rename out of
	// it stays on one filesystem.
	dir, err := os.MkdirTemp(root, ".generate-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	staged, err := stageAll(dir, outs)
	if err != nil {
		return err
	}
	for i := range dests {
		if err := rename(staged[i], dests[i]); err != nil {
			return err
		}
	}
	return nil
}

// checkDestination refuses a destination that is neither absent nor a
// regular file, and one holding bytes other than the was its update was
// built from.
func checkDestination(dest string, was []byte) error {
	fi, err := os.Lstat(dest)
	if errors.Is(err, fs.ErrNotExist) {
		if was != nil {
			return fmt.Errorf("%s is absent and this update was built from its bytes, so another generator run moved it; run the command again", dest)
		}
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", dest)
	}
	if was == nil {
		return nil
	}
	body, err := os.ReadFile(dest)
	if err != nil {
		return err
	}
	if !bytes.Equal(body, was) {
		return fmt.Errorf("%s no longer holds the bytes this update was built from, so another generator run moved it; rebuild and run the command again to update %s from what it holds now", dest, dest)
	}
	return nil
}

// stageAll writes every body in dir, named by its index so that two
// destinations sharing a base name cannot collide, and returns the staged
// paths in outs' order.
func stageAll(dir string, outs []Output) ([]string, error) {
	staged := make([]string, len(outs))
	for i, o := range outs {
		staged[i] = filepath.Join(dir, strconv.Itoa(i))
		//nolint:gosec // G306: a generated table committed to the repo is world-readable.
		if err := os.WriteFile(staged[i], o.Body, 0o644); err != nil {
			return nil, err
		}
		// WriteFile's mode is masked by the umask the generator ran under,
		// and a published table is readable by every reader of the repo.
		if err := os.Chmod(staged[i], 0o644); err != nil {
			return nil, err
		}
	}
	return staged, nil
}

// Get returns f at p without checking its SHA-256: the bytes of a release
// not pinned yet, or an unversioned file's live copy.
func Get(ctx context.Context, f File, p Pin) ([]byte, error) {
	return fetch.Get(ctx, f.URL(p), nil, f.limit)
}

// check refuses b unless it hashes to f's pinned SHA-256.
func check(f File, b []byte) error {
	if got := SHA256(b); got != f.SHA256() {
		return fmt.Errorf("%s has SHA-256 %s, want the pinned %s", f.Base(), got, f.SHA256())
	}
	return nil
}

// SHA256 returns the hex SHA-256 of b.
func SHA256(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// tagShape keeps a release tag to what CLDR and cldr-json tags use, since a
// tag is spliced into URLs and into cldr.go.
var tagShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// CheckTag refuses a release tag outside tagShape.
func CheckTag(tag string) error {
	if !tagShape.MatchString(tag) {
		return fmt.Errorf("release tag %q: want letters, digits, '.', '_' or '-'", tag)
	}
	return nil
}

// jsonShape is a cldr-json release tag, <major>.<minor>.<patch>, where a
// patch repackages one CLDR release.
var jsonShape = regexp.MustCompile(`^(\d+)\.(\d+)\.\d+$`)

// ReleaseOf returns the CLDR release a cldr-json release packages: 48.0.0 is
// release-48 and 48.2.3 is release-48-2.
func ReleaseOf(jsonVersion string) (string, error) {
	m := jsonShape.FindStringSubmatch(jsonVersion)
	if m == nil {
		return "", fmt.Errorf("cldr-json release %q: want <major>.<minor>.<patch>", jsonVersion)
	}
	if m[2] == "0" {
		return "release-" + m[1], nil
	}
	return "release-" + m[1] + "-" + m[2], nil
}
