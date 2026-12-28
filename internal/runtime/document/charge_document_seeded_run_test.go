//go:build !sxir_budget_controls_reference

package document_test

import (
	"errors"
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestDocumentSeededRunCosts checks the compute units of a list of statements with left-recursive
// expressions: 20 for each statement in the first parse, and a number that does not depend on the
// length of the list in the reparse after an edit of one statement. With -v it prints them with the bytes
// that the Document retains (CacheStats.EstimatedBytes) and the least memory limit that the first parse
// accepts.
func TestDocumentSeededRunCosts(t *testing.T) {
	prog := mustCompile(t, "rule main = stmt* $$\nrule stmt = expr \";\"\nrule expr = expr \"+\" term / term\nrule term = [0-9]+")
	for _, n := range []int{100, 1000, 10000} {
		text := strings.Repeat("1+2+3;", n)
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			d, err := prog.NewDocumentWith("main", text, ParseOptions{Backend: backend})
			if err != nil {
				t.Fatal(err)
			}
			units := func() (used uint64) {
				t.Helper()
				if _, err := d.ParseWithCapture(d.ParseDefaults(), func(p *state.Parser, _ value.Node, err error) error {
					used = p.Control.Used
					return err
				}); err != nil {
					t.Fatal(err)
				}
				return used
			}
			first, retained := units(), d.CacheStats().EstimatedBytes
			if err := d.Edit(n/2*6+2, n/2*6+3, "7"); err != nil {
				t.Fatal(err)
			}
			reparse := units()
			if first != uint64(20*n+6) || reparse != 20 || d.Resumed() != n-1 {
				t.Errorf("%s: %d statements: %d units, then %d with %d elements resumed, want %d, 20 and %d", backend, n, first, reparse, d.Resumed(), 20*n+6, n-1)
			}
			accepts := func(limit uint64) bool {
				opts := ParseOptions{Backend: backend, Limits: runtime.Limits{Memory: limit}}
				d, err := prog.NewDocumentWith("main", text, opts)
				if err == nil {
					_, err = d.ParseWith(opts)
				}
				if err != nil && !errors.Is(err, runtime.ErrLimit) {
					t.Fatal(err)
				}
				return err == nil
			}
			low, limit := uint64(0), uint64(1)
			for !accepts(limit) {
				low, limit = limit, 2*limit
			}
			for low+1 < limit {
				if mid := (low + limit) / 2; accepts(mid) {
					limit = mid
				} else {
					low = mid
				}
			}
			t.Logf("%d statements, %s: first parse %d units, least memory limit %d; reparse %d units; retained %d bytes", n, backend, first, limit, reparse, retained)
		}
	}
}
