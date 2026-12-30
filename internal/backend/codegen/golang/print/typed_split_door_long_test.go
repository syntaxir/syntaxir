//go:build sxir_long

package print_test

import (
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// The library has the statements of a call in several functions, so each anchor of splitDoorMutants spans text
// that only the split memo door has.
const (
	// splitDoorFind is where CallMemoBegin looks for an entry, up to the conditions of its reuse.
	splitDoorFind = "\t\treturn seed.val, true, true\n\t}\n" +
		"\te := p.memoGet(r.Id, start, 0, env, (r.DocMemo && !r.Memo && !r.Leader && !p.insertsRule(r.Rule)))\n" +
		"\tfound := e != nil\n" +
		"\tif found && e.vgen() != p.gen && !p.advanceEntry(e.withExt(&p.memoSides), p.edits) {\n\t\tfound = false\n\t}\n" +
		"\tif !found && p.strictTyped != nil {\n" +
		"\t\te, found = p.strictLookup(r.Rule, e, start, 0, env, (r.DocMemo && !r.Memo && !r.Leader && !p.insertsRule(r.Rule)))\n\t}\n" +
		"\tif found && "
	// splitDoorStore is where CallMemoEnd decides how to store the result.
	splitDoorStore = "\t\tp.ResetMissing(st.missing)\n\t}\n" +
		"\tfar, inner := p.Unisolate(m)\n\tkept := p.Keep(inner)\n\tstore := p.ctxPop(&c)\n"
)

// splitDoorMutants break the protocol of a call in one half of the split memo door alone. Each must make a
// difference on its case.
var splitDoorMutants = []struct {
	name string
	edit mutanttest.Edit
	c    codegentest.Case
}{
	{"a memo hit drops the recovered errors", mutanttest.Edit{File: "pkg/runtime/libgo/call_exec.go",
		Old: "\t\tp.RecAdd(e.recs())\n\t\treturn e.val, true, true\n", New: "\t\treturn e.val, true, true\n"}, splitMemoErrors},
	{"a context hit drops the recovered errors", mutanttest.Edit{File: "pkg/runtime/libgo/call_exec.go",
		Old: "\t\t\t\tp.RecAdd(held.errs)\n\t\t\t}\n\t\t\treturn held.val, true, true\n", New: "\t\t\t}\n\t\t\treturn held.val, true, true\n"}, splitContextErrors},
	{"a call reuses a result evaluated in a lookahead", mutanttest.Edit{File: "pkg/runtime/libgo/call_exec.go",
		Old: splitDoorFind + "c.memoAllows(e.presentSet()) && (!e.silent || p.Silent > 0)", New: splitDoorFind + "c.memoAllows(e.presentSet())"}, splitLookahead},
	{"a call in a context ignores the growths present", mutanttest.Edit{File: "pkg/runtime/libgo/call_exec.go",
		Old: splitDoorFind + "c.memoAllows(e.presentSet()) && ", New: splitDoorFind}, splitGrowths},
	{"an entry of the memo counts no unit for the recovered errors it takes", mutanttest.Edit{File: "pkg/runtime/libgo/call_exec.go",
		Old: splitDoorStore, New: splitDoorStore + "\tif store == storeMemo {\n\t\tp.Units -= uint64(len(p.Recovered) - rec)\n\t}\n"}, splitMemoErrors},
	{"a result kept in a context counts no unit for the recovered errors it takes", mutanttest.Edit{File: "pkg/runtime/libgo/call_exec.go",
		Old: splitDoorStore, New: splitDoorStore + "\tif store == storeCtx {\n\t\tp.Units -= uint64(len(p.Recovered) - rec)\n\t}\n"}, splitContextErrors},
	{"a result that read a growing seed is stored in the memo", mutanttest.Edit{File: "pkg/runtime/libgo/call_exec.go",
		Old: splitDoorStore, New: splitDoorStore + "\tstore = storeMemo\n"}, splitContextHits},
}

// TestSplitDoorMutants checks that the comparisons of the typed parse with the engine notice a split memo door that
// breaks the protocol of a call: that of its compute units (TestTypedLowering) or that of its values and errors
// (TestTypedLoweringValues). Those tests run the same cases with the door as it is. The records of the examined end have their mutants in examinedMutants. Expectations
// that a hit does not merge have none: the evaluation that made the entry merged the same ones into the record of
// the parse.
func TestSplitDoorMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := "go"
	for _, m := range splitDoorMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			applied := false
			lib := codegentest.LibCopyWith(t, func(name, src string) string {
				if name != filepath.Base(m.edit.File) {
					return src
				}
				out, err := m.edit.Apply(src)
				if err != nil {
					t.Fatal(err)
				}
				applied = true
				return out
			}, nil)
			if !applied {
				t.Fatalf("the library has no file %s", m.edit.File)
			}
			cases, on := []codegentest.Case{m.c}, common.GenOptions{Opt: typedLoweringOn}
			if len(codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases, on, nil)) == 0 &&
				len(codegentest.GeneratedTypesMismatchesTypedWithLib(t, goBin, lib, cases, on, codegentest.ConvertRoute(), len(cases))) == 0 {
				t.Errorf("%s: the mutant agrees with the engine", m.c.Name)
			}
		})
	}
}
