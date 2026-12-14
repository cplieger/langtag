// Package source reads the files langtag's generators build from, each at
// the pin internal/cldr holds.
package source

import (
	"context"

	"github.com/cplieger/langtag/v3/internal/cldr"
	"github.com/cplieger/langtag/v3/internal/gen/fetch"
)

// Root is langtag's module root from this module's directory, where
// go -C internal/gen runs a generator; each generator's -root flag
// defaults to it.
const Root = "../.."

// Reader returns a function that reads a file at the pin, refusing a body
// whose SHA-256 is not the pinned one: a versioned file fetched from its
// release, an unversioned one from its copy under root, langtag's module
// root.
func Reader(root string) func(ctx context.Context, f cldr.File) ([]byte, error) {
	return func(ctx context.Context, f cldr.File) ([]byte, error) {
		if !f.Versioned() {
			return cldr.ReadCopy(root, f)
		}
		b, err := Get(ctx, f, cldr.Pinned())
		if err != nil {
			return nil, err
		}
		if err := cldr.Check(f, b); err != nil {
			return nil, err
		}
		return b, nil
	}
}

// Get returns f at p without checking its SHA-256: the bytes of a release
// not pinned yet, or an unversioned file's live copy.
func Get(ctx context.Context, f cldr.File, p cldr.Pin) ([]byte, error) {
	return fetch.Get(ctx, f.URL(p), nil, f.Limit())
}
