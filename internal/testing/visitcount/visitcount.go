// Package visitcount counts the statements of a package that a test runs, for the tests of a bound on work that
// must not rest on the steps the code itself returns: a walk that returns none runs its body as often as any
// other. A loop inside one call of the runtime or of another package, such as clear, copy or a function of slices,
// is one statement however long it runs, and a loop with an empty body counts nothing for its rounds: both need a
// check of their own.
package visitcount

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// Workload is a test whose statements are counted, in the packages counted.
type Workload struct{ tests mutanttest.Tests }

// New returns the workload of the test named name of pkg, after it has passed. dir is the root of the module.
func New(t testing.TB, dir, pkg, name string, counted ...string) *Workload {
	t.Helper()
	w := &Workload{mutanttest.Tests{Dir: dir, Env: append(os.Environ(), "GOTOOLCHAIN=local", "GOWORK=off", childexec.ModuleGoFlags()),
		Pkg: pkg, Names: []string{name}, Args: []string{"-covermode=count", "-coverpkg=" + strings.Join(counted, ",")}}}
	w.tests.Check(t)
	return w
}

// Statements runs the test with env added to its environment, and with the edit of a mutant if it is not nil, and
// returns how many statements of the packages counted it ran.
func (w *Workload) Statements(t testing.TB, edit *mutanttest.Edit, env ...string) (sum uint64) {
	t.Helper()
	profile := filepath.Join(t.TempDir(), "count.out")
	x := w.tests
	x.Env, x.Args = slices.Concat(x.Env, env), slices.Concat(x.Args, []string{"-coverprofile=" + profile})
	if edit == nil {
		x.Check(t)
	} else if out, err := x.Mutated(t, overlayOf(t, x.Dir, *edit)).CombinedOutput(); err != nil {
		t.Fatalf("the workload does not pass with the mutant (%v):\n%s", err, out)
	}
	f, err := os.Open(profile)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		// file:from,to statements count
		fields := strings.Fields(lines.Text())
		if len(fields) != 3 {
			continue // the mode
		}
		n, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			t.Fatalf("%q: %v", lines.Text(), err)
		}
		times, err := strconv.ParseUint(fields[2], 10, 64)
		if err != nil {
			t.Fatalf("%q: %v", lines.Text(), err)
		}
		sum += n * times
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	return sum
}

// overlayOf returns the overlay file of the module at dir with the edit e.
func overlayOf(t testing.TB, dir string, e mutanttest.Edit) string {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(e.File))
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := e.Apply(string(src))
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	file, overlay := filepath.Join(tmp, filepath.Base(path)), filepath.Join(tmp, "overlay.json")
	data, err := json.Marshal(map[string]map[string]string{"Replace": {path: file}})
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string][]byte{file: []byte(changed), overlay: data} {
		if err := os.WriteFile(name, text, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return overlay
}
