// Package publish installs the files a generator writes under langtag's
// module root.
package publish

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
)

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

// Write writes outs under root. Every destination is validated and
// every body written in a temporary directory before the first rename, so a
// refusal or a failure while building leaves the tree as it was, and one
// rename replaces a whole file.
//
// A failure part way through the renames leaves the set half published,
// which git shows and git checkout undoes.
func Write(root string, outs []Output) error {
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
