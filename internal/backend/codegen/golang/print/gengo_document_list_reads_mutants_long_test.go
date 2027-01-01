//go:build sxir_long

package print_test

import (
	"path"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestDocumentListReadsMutants is the proof that TestDocumentListReads pins the reads of a list that take no
// more than one element, and the single descent of a cast that examines them all: with a library in which one of them
// writes the whole list out, or descends for each element, it fails for that read, with the results of a Node parse and
// with typed ones.
func TestDocumentListReadsMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	goBin := skipRunsGoBin(t)
	for _, m := range []struct {
		name string
		edit mutanttest.Edit
		read string // the read that fails
		// chunked is whether the library builds long lists as chunks.
		chunked bool
	}{
		{"an index materializes the elements", mutanttest.Edit{File: "pkg/runtime/libgo/action_value.go",
			Old: "e, ed := D(l.list).Elem(i)\n\treturn p.shift(e, l.dist+ed)",
			New: "items, _ := p.valItems(p.shift(l.list, l.dist))\n\treturn items[i]"}, "index/", false},
		{"a cast materializes the elements", mutanttest.Edit{File: "pkg/runtime/libgo/action_exec.go",
			Old: "\tr := readerOf(n)\n\tcount := r.size()\n\tfor ", New: "\titems, _ := p.valItems(n)\n\tr := elemReader{flat: items}\n\tcount := r.size()\n\tfor "}, "cast ended by the first/", false},
		{"a cast to []_ materializes the elements", mutanttest.Edit{File: "pkg/runtime/libgo/action_exec.go",
			Old: "actionElemsConform(t *FieldType, n *valueimpl.Node) bool {\n", New: "actionElemsConform(t *FieldType, n *valueimpl.Node) bool {\n\tp.valItems(n)\n"}, "cast to []_/", false},
		{"a cast descends from the root for each element", mutanttest.Edit{File: "pkg/runtime/libgo/action_value.go",
			Old: "\tif i != r.next {\n", New: "\tif i >= 0 {\n"}, "cast of every element/", true},
	} {
		t.Run(m.name, func(t *testing.T) {
			codegentest.EachMode(t, func(t *testing.T) {
				applied := false
				problems, report := generatedListReads(t, goBin, m.chunked, func(name, src string) string {
					if name != path.Base(m.edit.File) {
						return src
					}
					out, err := m.edit.Apply(src)
					if err != nil {
						t.Fatal(err)
					}
					applied = true
					return out
				})
				if !applied {
					t.Fatalf("the library has no %s", m.edit.File)
				}
				for _, form := range []string{", nodes", ", typed"} {
					found := false
					for _, p := range problems {
						found = found || strings.HasPrefix(p, m.read) && strings.Contains(p, form)
					}
					if !found {
						t.Errorf("no read %s%s fails:\n%s", m.read, form, strings.Join(report, "\n"))
					}
				}
			})
		})
	}
}
