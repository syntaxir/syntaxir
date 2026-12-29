package document_test

import (
	"fmt"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
)

// documentIndexVariants runs f with the options of every backend, without controls and with them.
func documentIndexVariants(t *testing.T, f func(t *testing.T, o ParseOptions)) {
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, limits := range []runtime.Limits{{}, {Memory: 1 << 40}} {
			t.Run(fmt.Sprintf("%s/memory=%d", backend, limits.Memory), func(t *testing.T) {
				if limits.Memory > 0 && !state.BudgetControlsEnabled {
					t.Skip("budget controls are unavailable in the reference build")
				}
				f(t, ParseOptions{Backend: backend, Limits: limits})
			})
		}
	}
}

// TestDocumentFindsEntriesOfACrowdedPosition checks that a reparse finds the entry of a rule that only a
// Document memoizes behind those of many others: it resumes each iteration of the recorded run once, not
// once for each level that calls the rule. No parse leaves an index in the Document.
func TestDocumentFindsEntriesOfACrowdedPosition(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, codegentest.CrowdedPositionGrammar())
	documentIndexVariants(t, func(t *testing.T, o ParseOptions) {
		for _, n := range []int{50, 100} {
			text := codegentest.CrowdedPositionText(n)
			d, err := prog.NewDocumentWith("main", text, o)
			if err != nil {
				t.Fatal(err)
			}
			for i, last := range []string{"", "y", "z"} {
				if last != "" {
					if err := d.Edit(len(text)-1, len(text), last); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := d.Parse(); err == nil {
					t.Fatal("the text matches")
				}
				if got := d.Stats().ResumedElements; got > n || i > 0 && got == 0 {
					t.Errorf("n = %d, parse %d: resumed %d elements, want some and at most %d", n, i, got, n)
				}
				if m := d.Memo(); len(m.Index) != 0 || m.IndexBytes != 0 {
					t.Errorf("n = %d, parse %d: the Document keeps %d indexes of %d bytes", n, i, len(m.Index), m.IndexBytes)
				}
			}
		}
	})
}

// TestDocumentDropsEntriesOutOfReach checks that the entries that a Document retains under the assignments
// of earlier parses do not add up: a walk of their chain removes them, though they do not lag.
func TestDocumentDropsEntriesOutOfReach(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `var v string
rule main = n:name {v := text($n)} " " late late late late $$
rule late = "x" {v != "z"}
rule name = [a-y] #atomic`)
	documentIndexVariants(t, func(t *testing.T, o ParseOptions) {
		d, err := prog.NewDocumentWith("main", "a xxxx", o)
		if err != nil {
			t.Fatal(err)
		}
		var live int
		for i := range 40 {
			if _, err := d.Parse(); err != nil {
				t.Fatal(err)
			}
			n := d.CacheStats().LiveMemoEntries
			if i == 1 {
				live = n
			}
			if i > 1 && n != live {
				t.Fatalf("parse %d retains %d entries, the second %d", i, n, live)
			}
			if err := d.Edit(0, 1, string(rune('b'+i%2))); err != nil {
				t.Fatal(err)
			}
		}
	})
}
