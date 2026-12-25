//go:build !sxir_budget_controls_reference

package engine

import (
	"strings"
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/internal/runtime/program"
)

// TestDocumentLookaheadEntriesCountTheirExpectations checks that the memory count of a Document parse
// includes the expectations that the entries of its calls inside lookaheads keep, as the entries of calls
// outside them do (spec/runtime/parsing.md, Memory Limit): k is called only inside `&(k "!")`, and its
// entries keep the alternating sets {"b", "c"} and {"e", "f"}, which a Document recording no
// expectations does not keep. The smallest memory limit under which the Document parses with
// expectations exceeds the one without by at least the identifiers of those sets.
func TestDocumentLookaheadEntriesCountTheirExpectations(t *testing.T) {
	prog := mustCompile(t, "rule main = s* $$\nrule s = &(k \"!\") \"z\" / [a-f]+ \"?\"\n"+
		"rule k = x:((\"a\" (\"b\" / \"c\")*) / (\"d\" (\"e\" / \"f\")*)) => $x")
	const pairs = 1000
	text := strings.Repeat("ab?de?", pairs)
	for _, back := range []Backend{Closure, Bytecode, BytecodeIterative} {
		t.Run(back.String(), func(t *testing.T) {
			need := func(expectations bool) uint64 {
				return minMemory(t, func(mem uint64) error {
					o := ParseOptions{Backend: back, Expectations: expectations}
					o.Limits.Memory = mem
					d, err := prog.NewDocumentWith("main", text, o)
					if err != nil {
						return err
					}
					_, err = d.ParseWith(o)
					return err
				})
			}
			with, without := need(true), need(false)
			// Two sets of two identifiers per pair of entries.
			ids := uint64(4*pairs) * uint64(unsafe.Sizeof(program.ExpID(0)))
			t.Logf("memory with expectations %d, without %d, the kept identifiers %d", with, without, ids)
			if with < without+ids {
				t.Errorf("the Document counts %d bytes with expectations and %d without, less than the %d bytes of the sets its entries keep", with, without, ids)
			}
		})
	}
}
