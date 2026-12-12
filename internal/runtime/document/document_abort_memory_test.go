//go:build !sxir_budget_controls_reference

package document_test

import (
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime"
)

// TestDocumentDepthAbortMemory checks that a Document parse that stops at the nesting limit deep in
// the frames of the VM stack leaves nothing that a later parse of the Document counts or reads: the
// next parse gives the result and the Memory count of the same Document edited without the aborted
// parse.
func TestDocumentDepthAbortMemory(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = nested $$
rule nested = "(" nested ")" / "a"`)
	nest := func(n int) string { return strings.Repeat("(", n) + "a" + strings.Repeat(")", n) }
	const depth = 40
	deep, fixed := nest(depth+10), nest(depth-10)
	for _, b := range []Backend{Bytecode, BytecodeIterative} {
		t.Run(b.String(), func(t *testing.T) {
			limits := func(mem uint64) ParseOptions {
				return ParseOptions{Backend: b, Limits: runtime.Limits{Depth: depth, Memory: mem}}
			}
			parseAfterAbort := func(mem uint64) (string, error) {
				d, err := prog.NewDocumentWith("main", deep, limits(0))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := d.Parse(); err == nil || !strings.Contains(err.Error(), "nesting too deep") {
					t.Fatalf("parse of the deep input: %v, want the nesting limit", err)
				}
				if err := d.Edit(0, len(deep), fixed); err != nil {
					t.Fatal(err)
				}
				n, err := d.ParseWith(limits(mem))
				return resultJSON(n, err), err
			}
			// The same Document and edit without the aborted parse, so that what the edit keeps
			// counts on both sides.
			parseFresh := func(mem uint64) (string, error) {
				d, err := prog.NewDocumentWith("main", deep, limits(0))
				if err != nil {
					t.Fatal(err)
				}
				if err := d.Edit(0, len(deep), fixed); err != nil {
					t.Fatal(err)
				}
				n, err := d.ParseWith(limits(mem))
				return resultJSON(n, err), err
			}
			got, err := parseAfterAbort(0)
			if err != nil {
				t.Fatalf("parse after the abort: %v", err)
			}
			if want, _ := parseFresh(0); got != want {
				t.Fatalf("parse after the abort: %s; fresh %s", got, want)
			}
			after := minDocumentMemory(t, func(mem uint64) error { _, err := parseAfterAbort(mem); return err })
			fresh := minDocumentMemory(t, func(mem uint64) error { _, err := parseFresh(mem); return err })
			if after != fresh {
				t.Fatalf("Memory after the abort %d, fresh %d", after, fresh)
			}
		})
	}
}
