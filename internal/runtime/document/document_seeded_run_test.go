package document_test

import (
	"errors"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/middleend/corepass"
	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestDocumentResumesLeftRecursiveElements checks that a list whose elements use left recursion, but
// that lies on no left-recursion cycle, is recorded by the first parse and resumed after edits, with
// the results of parses from scratch: every statement but the edited one is reused.
func TestDocumentResumesLeftRecursiveElements(t *testing.T) {
	const statements = 40
	for _, src := range []string{
		"rule main = stmt* $$\nrule stmt = expr \";\"\nrule expr = expr \"+\" term / term\nrule term = [0-9]+",
		"rule main = stmt* $$\nrule stmt = a \";\"\nrule a = b \"+\" term / term\nrule b = a\nrule term = [0-9]+ / \"(\" a \")\"",
	} {
		prog := mustCompile(t, src)
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			opts := ParseOptions{Backend: backend}
			d, err := prog.NewDocumentWith("main", strings.Repeat("1+2+3;", statements), opts)
			if err != nil {
				t.Fatal(err)
			}
			check := func(want int) {
				t.Helper()
				if got, fresh := resultJSON(d.Parse()), resultJSON(prog.ParseWith("main", d.Text(), opts)); got != fresh {
					t.Fatalf("%s\n%s: Document %s; fresh %s", src, backend, got, fresh)
				}
				if d.Resumed() != want {
					t.Errorf("%s\n%s: resumed %d elements, want %d", src, backend, d.Resumed(), want)
				}
			}
			check(0)
			// The operand 2 of the statement in the middle, replaced by a longer and a shorter text.
			at := statements/2*6 + 2
			for _, e := range []struct {
				end  int
				text string
			}{{at + 1, "4+5"}, {at + 3, "7"}} {
				if err := d.Edit(at, e.end, e.text); err != nil {
					t.Fatal(err)
				}
				check(statements - 1)
			}
		}
	}
}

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

// TestDocumentResumesRunInGrowth checks that the first Document parse of the first input of each of
// codegentest.LeftRecursionResumedRunCases resumes a run inside the growth of the rule that holds the
// repetition, with the outcome of a parse from scratch.
func TestDocumentResumesRunInGrowth(t *testing.T) {
	for _, c := range codegentest.LeftRecursionResumedRunCases() {
		prog := mustCompile(t, c.Src)
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			opts := ParseOptions{Backend: backend}
			d, err := prog.NewDocumentWith("main", c.Inputs[0], opts)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := resultJSON(d.Parse()), resultJSON(prog.ParseWith("main", c.Inputs[0], opts)); got != want {
				t.Errorf("%s: %s: Document %s; fresh %s", c.Name, backend, got, want)
			}
			if d.Resumed() == 0 {
				t.Errorf("%s: %s: the first parse resumes no element", c.Name, backend)
			}
		}
	}
}

// TestDocumentSeededRunControl is the negative control of the static condition: one that exempts the
// repetitions whose element reaches a leader only through another rule records the runs of
// codegentest.LeftRecursionRunCases, and the first Document parse of each differs from a parse from
// scratch.
func TestDocumentSeededRunControl(t *testing.T) {
	corepass.SeededDirectOnly = true
	defer func() { corepass.SeededDirectOnly = false }()
	for _, c := range codegentest.LeftRecursionRunCases() {
		prog := mustCompile(t, c.Src)
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			opts := ParseOptions{Backend: backend}
			if got, want := firstDocumentParse(t, prog, c.Inputs[0], opts), resultJSON(prog.ParseWith("main", c.Inputs[0], opts)); got == want {
				t.Errorf("%s: %s: the Document equals the fresh parse, %s", c.Name, backend, got)
			}
		}
	}
}
