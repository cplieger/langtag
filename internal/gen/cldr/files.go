// Package cldr is the one pin langtag's table generators read: the CLDR
// release, its cldr-json release and the SHA-256 of every input file, held
// in cldr.go, which go run ./internal/gen/pin writes. Every generator reads
// its inputs through Reader, so every table comes from one release.
//
// WriteFiles publishes a generated set so that every previous body survives
// a failure or an interruption, and six defects in that guarantee have had
// one shape: a predicate or a cleanup step read an error it could not
// interpret as a benign answer, so a missing fsync counted as durability,
// an absent destination as nothing to adopt, a fixed backup name as free to
// overwrite, a failed restore as a completed one and a failed lstat as no
// backup held. A call added to the publication path reports an error it
// cannot interpret, and never answers it as an absence.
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
	"slices"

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
	// publication refuses under its lock unless Path still holds those
	// bytes, which is what stops a generator whose update came from the
	// compiled tables from restoring a value another run has moved.
	Was []byte
}

// The filesystem calls the publication path makes, as package variables so
// that WriteFiles' failure tests can fail one call at one destination and
// read the state that error return leaves. A test that swaps one does not
// run in parallel.
var (
	rename    = os.Rename
	remove    = os.Remove
	lstat     = os.Lstat
	openRead  = os.Open
	readFile  = os.ReadFile
	createNew = os.OpenFile
	chmod     = os.Chmod
	link      = os.Link
	syncDir   = persistDir
)

// lockFile is the publication lock's name under the root.
const lockFile = ".generate.lock"

// The steps syncDir persists the entries of, each named in its refusal and
// the name a failure test fails that sync under.
const (
	stepLocked     = "taking the lock"
	stepKept       = "keeping the destinations aside"
	stepInstalled  = "installing the set"
	stepDropped    = "dropping the backups"
	stepRolledBack = "rolling the publication back"
	stepUnlocked   = "releasing the lock"
)

// WriteFiles writes outs under root as one publication, and two cannot
// interleave.
//
// Every destination is validated before any is replaced and kept in place
// while its previous bytes are reachable under a second name, so an error
// or an interruption leaves each one holding a whole body and the tree it
// belongs to compiling. A rollback restores what it replaced and names
// what it could not. Every rename is persisted before it is relied on.
func WriteFiles(root string, outs []Output) (err error) {
	unlock, err := lockRoot(root)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	dests, held, err := destinations(root, outs)
	if err != nil {
		return err
	}
	err = sweepStaged(dests)
	if err != nil {
		return err
	}
	staged, err := stageAll(dests, outs)
	defer func() {
		for _, tmp := range staged {
			_ = remove(tmp)
		}
	}()
	if err != nil {
		return err
	}
	return publish(dests, held, staged)
}

// destinations returns each out's path under root and whether a regular
// file already holds it, refusing one that is neither absent nor a regular
// file this process can read, and one holding bytes other than those its
// update was built from, before any destination is replaced.
func destinations(root string, outs []Output) (dests []string, held []bool, err error) {
	dests = make([]string, len(outs))
	held = make([]bool, len(outs))
	for i, o := range outs {
		dests[i] = filepath.Join(root, filepath.FromSlash(o.Path))
		there, err := replaceable(dests[i], o.Was)
		if err != nil {
			return nil, nil, err
		}
		held[i] = there
	}
	return dests, held, nil
}

// stageAll writes every body beside its destination and returns the staged
// paths, those written before a failure included, for the caller to remove.
func stageAll(dests []string, outs []Output) ([]string, error) {
	staged := make([]string, 0, len(outs))
	for i, o := range outs {
		tmp, err := stage(dests[i], o.Body)
		if err != nil {
			return staged, err
		}
		staged = append(staged, tmp)
	}
	return staged, nil
}

// publish replaces each destination with its staged file, keeping each in
// place while its previous bytes are reachable under a second name, and
// puts back what it replaced on a failure. Every backup is in place, and
// persisted, before the first destination is replaced.
func publish(dests []string, held []bool, staged []string) error {
	backups := make([]string, 0, len(dests))
	for i := range dests {
		backup, err := keep(dests[i], held[i])
		if err != nil {
			return errors.Join(err, putBack(dests[:i], backups))
		}
		backups = append(backups, backup)
	}
	// A backup's directory entry has to outlive a crash before the rename
	// that makes it the only name for a destination's previous bytes.
	if err := persistAll(dests, stepKept); err != nil {
		return errors.Join(err, putBack(dests, backups))
	}
	for i := range dests {
		if err := rename(staged[i], dests[i]); err != nil {
			return errors.Join(err, putBack(dests, backups))
		}
	}
	if err := persistAll(dests, stepInstalled); err != nil {
		return errors.Join(err, putBack(dests, backups))
	}
	if err := dropBackups(backups); err != nil {
		return err
	}
	return persistAll(dests, stepDropped)
}

// dropBackups removes the backups a landed set no longer needs, naming one
// it could not remove: a backup left behind a nil error would be replaced
// by the next publication with nothing to tell the operator it was there.
func dropBackups(backups []string) error {
	var errs []error
	for _, backup := range backups {
		if backup == "" {
			continue
		}
		if err := remove(backup); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("%w; the set is published, so remove %s before the next generator run", err, backup))
		}
	}
	return errors.Join(errs...)
}

// persistAll persists the directory entries each parent of dests holds
// after step, every parent once.
func persistAll(dests []string, step string) error {
	var errs []error
	for _, dir := range parents(dests) {
		if err := syncDir(dir, step); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// parents returns each distinct directory holding one of dests, in the
// order dests names them.
func parents(dests []string) []string {
	var dirs []string
	for _, dest := range dests {
		if dir := filepath.Dir(dest); !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// persistDir persists the entries dir holds after step, naming both in its
// refusal. Syncing a file does not persist the directory entry naming it,
// so without this a crash can leave a directory holding neither the name a
// rename moved away from nor the one it moved to.
func persistDir(dir, step string) error {
	f, err := openRead(dir)
	if err != nil {
		return fmt.Errorf("%w; a crash loses what %s wrote in it until its entries are persisted", err, step)
	}
	err = f.Sync()
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("%w; %s's entries are not persisted after %s, so a crash can undo it", err, dir, step)
	}
	return nil
}

// lockRoot takes root's publication lock and returns the release. A lock
// left by an interrupted run blocks the next one, which names it.
func lockRoot(root string) (func() error, error) {
	lock := filepath.Join(root, lockFile)
	f, err := createNew(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("publication lock: %w; remove %s when no generator is running", err, lock)
	}
	_ = f.Close()
	release := func() error {
		if err := remove(lock); err != nil {
			return fmt.Errorf("%w; the next generator run refuses under it, so remove %s", err, lock)
		}
		return syncDir(root, stepUnlocked)
	}
	// An unpersisted lock is one a crash removes, letting a second
	// generator replace files while this one is still publishing.
	if err := syncDir(root, stepLocked); err != nil {
		return nil, errors.Join(err, release())
	}
	return release, nil
}

// replaceable reports whether a regular file already holds dest, refusing
// one that is neither absent nor a regular file this process can read, and
// one holding bytes other than the was its update was built from, before
// any destination is replaced.
func replaceable(dest string, was []byte) (bool, error) {
	fi, err := lstat(dest)
	if errors.Is(err, fs.ErrNotExist) {
		if was != nil {
			return false, fmt.Errorf("%s is absent and this update was built from its bytes, so another generator run moved it; run the command again", dest)
		}
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !fi.Mode().IsRegular() {
		return false, fmt.Errorf("%s is not a regular file", dest)
	}
	body, err := readFile(dest)
	if err != nil {
		return false, err
	}
	if was != nil && !bytes.Equal(body, was) {
		return false, fmt.Errorf("%s no longer holds the bytes this update was built from, so another generator run moved it; rebuild and run the command again to update %s from what it holds now", dest, dest)
	}
	return true, nil
}

// stagedName is the name stage writes beside dest. A publication holds
// root's lock, so one name per destination cannot collide with another
// run's, and an interruption leaves a name the next publication knows to
// remove rather than litter beside the generated tables.
func stagedName(dest string) string {
	return filepath.Join(filepath.Dir(dest), "."+filepath.Base(dest)+".staged")
}

// sweepStaged removes the staged file an interrupted publication left
// beside each destination. It holds a body that was never published, and
// the previous bytes a recovery needs are at the destination or in its
// backup, so nothing is lost with it.
func sweepStaged(dests []string) error {
	var errs []error
	for _, dest := range dests {
		if err := remove(stagedName(dest)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// stage writes body to a new file beside dest and returns its path.
func stage(dest string, body []byte) (string, error) {
	name := stagedName(dest)
	f, err := createNew(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	_, err = f.Write(body)
	if err == nil {
		// A published generated file is readable by every reader of the
		// repo, whatever umask the generator ran under, and the mode has to
		// be in place before the sync that persists the file.
		err = chmod(name, 0o644)
	}
	if err == nil {
		// Without this the rename can publish a name whose body a crash
		// never wrote, which is neither the previous file nor the new one.
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = remove(name)
		return "", err
	}
	return name, nil
}

// backupName is the name keep links dest to, beside it.
func backupName(dest string) string {
	return filepath.Join(filepath.Dir(dest), "."+filepath.Base(dest)+".backup")
}

// keep links dest to its backup and returns the backup's path, so dest
// stays in place holding a whole body while its previous bytes are
// reachable under a second name and publish replaces dest atomically. held
// says whether a regular file is there: when none is, keep returns the
// backup an interrupted earlier publication left, that destination's only
// name for its previous bytes, and "" when nothing holds it. A backup
// beside a destination that is there is removed first, since dest holds a
// whole body and the backup is no longer the only name for anything.
func keep(dest string, held bool) (string, error) {
	stale, blocked, err := heldBackup(dest)
	if err != nil {
		return "", err
	}
	if !held {
		return stale, nil
	}
	backup := backupName(dest)
	if blocked {
		return "", fmt.Errorf("%s is not a regular file, so %s's previous bytes cannot be kept beside it; move it aside and run the command again", backup, dest)
	}
	if stale != "" {
		if err := remove(stale); err != nil {
			return "", err
		}
	}
	if err := link(dest, backup); err != nil {
		return "", err
	}
	return backup, nil
}

// heldBackup returns dest's backup when a regular file holds that name and
// "" when nothing does, and reports as blocked a name something that is not
// a regular file holds: never previous bytes to adopt, and never a name a
// publication may link over. A failed lstat is a refusal, not an absence:
// answering "no backup" there would let the publication write dest over
// the only name its previous bytes have left.
func heldBackup(dest string) (backup string, blocked bool, err error) {
	name := backupName(dest)
	fi, err := lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("%w; it may hold %s's previous bytes, which republishing would destroy", err, dest)
	}
	if !fi.Mode().IsRegular() {
		return "", true, nil
	}
	return name, false, nil
}

// putBack restores each of dests from its backup, removing a destination
// that did not exist before. The backup is a second name for the previous
// bytes, so the restore is a rename that does nothing where the
// destination still holds them, and the name it then leaves behind is
// dropped. A restore that fails leaves the destination's previous bytes in
// its backup, and the error names the backup and where the bytes belong,
// because no later step removes a backup a rollback could not consume.
func putBack(dests, backups []string) error {
	var errs []error
	for i, dest := range dests {
		if backups[i] == "" {
			if err := remove(dest); err != nil && !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, err)
			}
			continue
		}
		if err := rename(backups[i], dest); err != nil {
			errs = append(errs, fmt.Errorf("%w; %s still holds %s's previous bytes", err, backups[i], dest))
			continue
		}
		if err := remove(backups[i]); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("%w; it is a second name for %s's restored bytes, so remove %s before the next generator run", err, dest, backups[i]))
		}
	}
	// A rollback a crash can undo is not one, so it is persisted like the
	// publication it reverses.
	return errors.Join(errors.Join(errs...), persistAll(dests, stepRolledBack))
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
