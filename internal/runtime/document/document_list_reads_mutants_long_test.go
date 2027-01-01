//go:build sxir_long

package document_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestDocumentListReadsMutants is the proof that TestDocumentListReads and TestDocumentRepeatedFailures pin the reads of a
// list that take no more than the elements they count: with an engine in which one of them writes the whole list out,
// they fail for that read.
func TestDocumentListReadsMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	// The reader of the list argument of map, filter, foldl and foldr places every element before the first visit.
	writeOut := mutanttest.Edit{File: "internal/runtime/state/action_exec.go",
		Old: "\titems, ok := openReader(v)\n\tif ok {\n",
		New: "\titems, ok := openReader(v)\n\tif ok {\n\t\titems = ElemReader{elems: p.appendReader(nil, items)}\n"}
	mutants := []struct {
		name string
		edit mutanttest.Edit
		read string // the read that fails
	}{
		{"an index materializes the elements", mutanttest.Edit{File: "internal/runtime/state/action_value.go",
			Old: "e, ed := D(l.list).Elem(i)\n\treturn p.shift(e, l.dist+ed)",
			New: "return p.appendReader(nil, readerOf(p.shift(l.list, l.dist)))[i]"}, "index/"},
		{"a cast materializes the elements", mutanttest.Edit{File: "internal/runtime/state/action_exec.go",
			Old: "\tr := readerOf(n)\n\tcount := r.Size()\n\tfor ",
			New: "\tr := ElemReader{elems: p.appendReader(nil, readerOf(n))}\n\tcount := r.Size()\n\tfor "}, "cast ended by the first/"},
		{"a cast to []_ materializes the elements", mutanttest.Edit{File: "internal/runtime/state/action_exec.go",
			Old: "actionElemsConform(t *program.FieldType, n *valueimpl.Node) bool {\n",
			New: "actionElemsConform(t *program.FieldType, n *valueimpl.Node) bool {\n\tp.appendReader(nil, readerOf(n))\n"}, "cast to []_/"},
		{"map writes the list out first", writeOut, "map failed by the first/"},
		{"filter writes the list out first", writeOut, "filter failed by the first/"},
		{"foldl writes the list out first", writeOut, "foldl failed by the first/"},
		{"foldr writes the list out first", writeOut, "foldr failed by the first/"},
		{"map writes the list out for each result of a rule", writeOut, "closure, parse 5: "},
		{"concat copies each argument before it checks the next", mutanttest.Edit{File: "internal/middleend/actionlower/action.go",
			Old: "\t\t\t\tlists[i] = l.items(b, \"concat\", v)\n\t\t\t}\n\t\t\tbase := b.Let(l.local(\"tm\"), code.C(action.OpActionKids))\n\t\t\tfor _, items := range lists {\n\t\t\t\tb.Do(\"act.pushAll\", code.L(CtxParam), items)\n",
			New: "\t\t\t\tlists[i] = v\n\t\t\t}\n\t\t\tbase := b.Let(l.local(\"tm\"), code.C(action.OpActionKids))\n\t\t\tfor _, v := range lists {\n\t\t\t\tb.Do(\"act.pushAll\", code.L(CtxParam), l.items(b, \"concat\", v))\n"}, "concat with an argument that is no list/"},
	}
	var batch []mutanttest.Mutant
	for _, m := range mutants {
		path := filepath.Join(codegentest.ModuleRoot(), filepath.FromSlash(m.edit.File))
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		mutated, err := m.edit.Apply(string(src))
		if err != nil {
			t.Fatal(err)
		}
		batch = append(batch, mutanttest.Mutant{Replace: map[string]string{path: mutated}, Pkgs: []string{"./internal/runtime/document"}, Run: "^TestDocument(ListReads|RepeatedFailures)$"})
	}
	b := mutanttest.NewBatch(t, codegentest.ModuleRoot(), append(os.Environ(), childexec.ModuleGoFlags()), nil, batch)
	for i, m := range mutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			out, err := b.Test(i)
			if err == nil {
				t.Fatalf("the test passes with the mutant %q:\n%s", m.name, out)
			}
			found := false
			for line := range strings.Lines(string(out)) {
				found = found || strings.Contains(line, m.read) && (strings.Contains(line, " reads place ") || strings.Contains(line, " a read allocates ") || strings.Contains(line, " elements placed, "))
			}
			if !found {
				t.Fatalf("the mutant %q does not fail %s:\n%s", m.name, m.read, out)
			}
		})
	}
}
