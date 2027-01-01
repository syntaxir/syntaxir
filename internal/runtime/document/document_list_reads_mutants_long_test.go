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

// TestDocumentListReadsMutants is the proof that TestDocumentListReads pins the reads of a list that take no
// more than one element: with an engine in which one of them writes the whole list out, it fails for that read.
func TestDocumentListReadsMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	mutants := []struct {
		name string
		edit mutanttest.Edit
		read string // the read that fails
	}{
		{"an index materializes the elements", mutanttest.Edit{File: "internal/runtime/state/action_value.go",
			Old: "e, ed := D(l.list).Elem(i)\n\treturn p.shift(e, l.dist+ed)",
			New: "items, _ := p.valItems(p.shift(l.list, l.dist))\n\treturn items[i]"}, "index/"},
		{"a cast materializes the elements", mutanttest.Edit{File: "internal/runtime/state/action_exec.go",
			Old: "\tr := readerOf(n)\n\tcount := r.size()\n\tfor ",
			New: "\titems, _ := p.valItems(n)\n\tr := elemReader{flat: items}\n\tcount := r.size()\n\tfor "}, "cast ended by the first/"},
		{"a cast to []_ materializes the elements", mutanttest.Edit{File: "internal/runtime/state/action_exec.go",
			Old: "actionElemsConform(t *program.FieldType, n *valueimpl.Node) bool {\n",
			New: "actionElemsConform(t *program.FieldType, n *valueimpl.Node) bool {\n\tp.valItems(n)\n"}, "cast to []_/"},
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
		batch = append(batch, mutanttest.Mutant{Replace: map[string]string{path: mutated}, Pkgs: []string{"./internal/runtime/document"}, Run: "^TestDocumentListReads$"})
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
				found = found || strings.Contains(line, m.read) && (strings.Contains(line, " reads place ") || strings.Contains(line, " a read allocates "))
			}
			if !found {
				t.Fatalf("the mutant %q does not fail %s:\n%s", m.name, m.read, out)
			}
		})
	}
}
