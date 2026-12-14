// Package publish installs the files a generator writes under langtag's
// module root.
package publish

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/cplieger/go/filesafe"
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

// commit is the publication's install step, as a package variable so that a
// test can fail it and read the state that leaves. A test that swaps it does
// not run in parallel.
var commit = (*filesafe.PendingFile).Commit

// Write writes outs under root. Every destination is validated and every
// body staged durably beside its destination before the first commit, so a
// refusal or a failure while staging leaves the tree as it was, and one
// commit replaces a whole file.
//
// A failure part way through the commits leaves the set half published,
// which git shows and git checkout undoes.
func Write(ctx context.Context, root string, outs []Output) error {
	r, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	for _, o := range outs {
		if err := checkDestination(r, root, o); err != nil {
			return err
		}
	}
	pending := make([]*filesafe.PendingFile, 0, len(outs))
	// Close removes an uncommitted staging file and does nothing after a
	// commit.
	defer func() {
		for _, p := range pending {
			_ = p.Close()
		}
	}()
	for _, o := range outs {
		p, err := filesafe.NewPendingFileInRoot(ctx, r, filepath.FromSlash(o.Path), writeOptions()...)
		if err != nil {
			return err
		}
		pending = append(pending, p)
		if _, err := p.Write(o.Body); err != nil {
			return err
		}
	}
	for _, p := range pending {
		if _, err := commit(p, ctx); err != nil {
			return err
		}
	}
	return nil
}

// writeOptions makes a published table readable by every reader of the
// repo whatever the umask; filesafe refuses a mode on Windows, whose chmod
// sets only the read-only attribute.
func writeOptions() []filesafe.WriteOption {
	if runtime.GOOS == "windows" {
		return nil
	}
	return []filesafe.WriteOption{filesafe.WithMode(0o644)}
}

// checkDestination refuses a destination that is neither absent nor a
// regular file, and one holding bytes other than the Was its update was
// built from.
func checkDestination(r *os.Root, root string, o Output) error {
	name := filepath.FromSlash(o.Path)
	dest := filepath.Join(root, name)
	fi, err := r.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		if o.Was != nil {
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
	if o.Was == nil {
		return nil
	}
	body, err := r.ReadFile(name)
	if err != nil {
		return err
	}
	if !bytes.Equal(body, o.Was) {
		return fmt.Errorf("%s no longer holds the bytes this update was built from, so another generator run moved it; rebuild and run the command again to update %s from what it holds now", dest, dest)
	}
	return nil
}
