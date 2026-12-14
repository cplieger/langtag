package cldr

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// moduleRoot is the module root relative to this package's directory, which
// is where the documented generator commands run.
const moduleRoot = "../.."

// copyModule copies the module tree into a new directory and returns it,
// leaving out the version control data, so a recovery test can put a whole
// tree into a partly generated state.
func copyModule(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	src, err := filepath.Abs(moduleRoot)
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); rel != "." && (name == ".git" || name == ".worktrees") {
				return fs.SkipDir
			}
			return os.MkdirAll(filepath.Join(root, rel), 0o750)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(root, rel), body, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// runGo runs one go command in root and returns its combined output, with
// the module graph taken from root alone: a workspace file outside it would
// point the build back at the tree this copy was made from.
func runGo(t *testing.T, root string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// TestGenerateDirectiveSurvivesAMissingTable checks go generate still names
// the generator of a table the tree no longer holds. Go finds a directive by
// scanning source, so one living in a generated file disappears with the
// file.
func TestGenerateDirectiveSurvivesAMissingTable(t *testing.T) {
	t.Parallel()
	for _, table := range []struct{ path, generator string }{
		{"registrytable.go", "go -C internal/gen run ./registry"},
		{"scripttable.go", "go -C internal/gen run ./likely"},
		{"regiontable.go", "go -C internal/gen run ./containment"},
	} {
		t.Run(table.path, func(t *testing.T) {
			tree := copyModule(t)
			if err := os.Remove(filepath.Join(tree, table.path)); err != nil {
				t.Fatal(err)
			}
			out, err := runGo(t, tree, "generate", "-n", "./...")
			if err != nil {
				t.Fatalf("go generate -n without %s = %v:\n%s", table.path, err, out)
			}
			if !strings.Contains(out, table.generator) {
				t.Errorf("go generate -n without %s names %q, want %q: the directive went with the file it wrote", table.path, out, table.generator)
			}
		})
	}
}
