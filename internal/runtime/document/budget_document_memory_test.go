//go:build !sxir_budget_controls_reference

package document_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

const documentMemoryGrammar = `type Pair = { K string; V string }
rule main = items:item* $$
rule item = k:key "=" v:val ";" => Pair{K: text($k) + "!", V: text($v)}
rule key = [a-z]+ #atomic
rule val = [0-9]+ #atomic / key`

func documentMemoryInput(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "k%c=%d;", 'a'+rune(i%26), i)
	}
	return b.String()
}

// minDocumentMemory returns the smallest Memory under which parse succeeds, by bisection.
func minDocumentMemory(t *testing.T, parseFn func(mem uint64) error) uint64 {
	t.Helper()
	if err := parseFn(runtime.Unlimited - 1); err != nil {
		t.Fatalf("parse with the largest finite limit: %v", err)
	}
	lo, hi := uint64(0), uint64(1<<40)
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if parseFn(mid) == nil {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}

func memoryLimitError(err error) (*runtime.LimitError, bool) {
	var le *runtime.LimitError
	return le, errors.As(err, &le) && le.Kind == runtime.LimitMemory
}

func TestDocumentMemoryLimit(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, documentMemoryGrammar)
	small := documentMemoryInput(20)
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		t.Run(b.String(), func(t *testing.T) {
			// A first parse: the final count succeeds, one less fails and reports the count.
			parseFresh := func(mem uint64) error {
				d, err := prog.NewDocumentWith("main", small, ParseOptions{Backend: b})
				if err != nil {
					t.Fatal(err)
				}
				_, err = d.ParseWith(ParseOptions{Backend: b, Limits: runtime.Limits{Memory: mem}})
				return err
			}
			m := minDocumentMemory(t, parseFresh)
			if err := parseFresh(m); err != nil {
				t.Fatalf("limit %d: %v", m, err)
			}
			if le, ok := memoryLimitError(parseFresh(m - 1)); !ok || le.Used != m || le.Limit != m-1 {
				t.Fatalf("limit %d: %+v, want used %d", m-1, le, m)
			}

			// The retained bytes count: a limit that admits them but not the parse fails.
			d, err := prog.NewDocumentWith("main", small, ParseOptions{Backend: b})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.Parse(); err != nil {
				t.Fatal(err)
			}
			r := d.RetainedBytes()
			if r == 0 {
				t.Fatal("a parsed Document retains no bytes")
			}
			// The stacks that the Document keeps for the next parse are empty, so they count nowhere,
			// whatever room they have: neither a larger child stack nor the backend's stacks add to it.
			kids, machine := d.Kids(), d.Machine()
			d.SetKids(make([]*valueimpl.Node, 0, cap(kids)+1000))
			d.SetMachine(nil)
			if got := d.RetainedBytes(); got != r {
				t.Fatalf("without the kept stacks the Document retains %d bytes, with them %d", got, r)
			}
			d.SetKids(kids)
			d.SetMachine(machine)
			if le, ok := memoryLimitError(func() error {
				_, err := d.ParseWith(ParseOptions{Backend: b, Limits: runtime.Limits{Memory: r}})
				return err
			}()); !ok || le.Used <= r {
				t.Fatalf("limit %d, the retained bytes: %+v", r, le)
			}

			// A Document whose caches alone pass the limit drops them and parses from scratch.
			large := documentMemoryInput(2000)
			d, err = prog.NewDocumentWith("main", large, ParseOptions{Backend: b})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.Parse(); err != nil {
				t.Fatal(err)
			}
			if err := d.Edit(0, len(large), small); err != nil {
				t.Fatal(err)
			}
			r = d.RetainedBytes()
			if r <= m {
				t.Fatalf("retained %d bytes, want more than %d", r, m)
			}
			n, err := d.ParseWith(ParseOptions{Backend: b, Limits: runtime.Limits{Memory: m}})
			if err != nil {
				t.Fatalf("parse after dropping the history: %v", err)
			}
			want, err := prog.ParseWith("main", small, ParseOptions{Backend: b})
			if err != nil {
				t.Fatal(err)
			}
			if n.String() != want.String() {
				t.Fatalf("tree %s, want %s", n, want)
			}
			if after := d.RetainedBytes(); after >= r {
				t.Fatalf("retained %d bytes after the parse, %d before: the history was not dropped", after, r)
			}
		})
	}
}

// A first parse of a Document counts at least what it leaves the Document for the next parse: the
// memo, the run records and the stacks it keeps are storage the parse took into use, so the least
// limit under which it completes is at least what the Document retains after it, as for generated Go
// and TypeScript. The repetition of cheap elements makes the run records most of what it retains.
func TestDocumentFirstParseCountsWhatItRetains(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, grammar, text string }{
		{"pairs", documentMemoryGrammar, documentMemoryInput(200)},
		{"cheap elements", "rule main = item* $$\nrule item = [a-z]", strings.Repeat("abcdefghij", 200)},
	} {
		prog := mustCompile(t, c.grammar)
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			t.Run(c.name+"/"+b.String(), func(t *testing.T) {
				first := minDocumentMemory(t, func(mem uint64) error {
					d, err := prog.NewDocumentWith("main", c.text, ParseOptions{Backend: b})
					if err != nil {
						t.Fatal(err)
					}
					_, err = d.ParseWith(ParseOptions{Backend: b, Limits: runtime.Limits{Memory: mem}})
					return err
				})
				d, err := prog.NewDocumentWith("main", c.text, ParseOptions{Backend: b})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := d.Parse(); err != nil {
					t.Fatal(err)
				}
				if d.CacheStats().RepetitionElements == 0 {
					t.Fatal("the parse recorded no run")
				}
				if r := d.RetainedBytes(); first < r {
					t.Fatalf("a first parse counts %d bytes, below the %d the Document retains after it", first, r)
				}
			})
		}
	}
}
