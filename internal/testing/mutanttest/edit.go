package mutanttest

import (
	"fmt"
	"strings"
)

// An Edit is what a mutant changes in one source file: it replaces Old, which must occur Count times in File
// (exactly once when Count is 0), by New. File is slash-separated, from the module root.
//
// A table of mutants that change source files declares each change as an Edit literal whose File and Old are
// constant expressions (string literals, constants of the package, and + of them). The architecture test of the
// anchors (internal/testing/archtest, TestMutantAnchors) reads those literals from the source of every test file,
// under every build tag, and checks that each Old still occurs Count times in its File: an anchor that a change
// of the source made stale fails in the default tier, without building or running the mutants, many of which run
// only in the long tier. The test reads only literals written through the package name (mutanttest.Edit{...}).
type Edit struct {
	File, Old, New string
	Count          int `json:",omitempty"`
}

// Copies is the number of times Old must occur in File.
func (e Edit) Copies() int {
	if e.Count == 0 {
		return 1
	}
	return e.Count
}

// Apply returns src, the text of File, with every copy of Old replaced by New. It fails when Old is empty or
// does not occur exactly Copies times, so that a mutant never runs with a change other than the one it names.
func (e Edit) Apply(src string) (string, error) {
	if e.Old == "" {
		return "", fmt.Errorf("mutanttest: the edit of %s has no text to replace", e.File)
	}
	if n := strings.Count(src, e.Old); n != e.Copies() {
		return "", fmt.Errorf("mutanttest: %q occurs %d times in %s, want %d", e.Old, n, e.File, e.Copies())
	}
	return strings.ReplaceAll(src, e.Old, e.New), nil
}
