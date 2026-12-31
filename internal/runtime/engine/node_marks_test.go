package engine

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestNodeMarksAgree checks the marks of the nodes that their rules own (valueimpl.Data.Fresh) on every backend: the
// results have the same rule names and captures, which a node without its mark does not take, and no node of a result
// keeps a mark. The marks of the bytecode are those that its validation follows on its own
// (bytecode.TestModuleInstructionMarks), so the test validates the modules, and the comparison with them checks the
// marks of the closures, which no other step validates.
func TestNodeMarksAgree(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.MarkCorpus() {
		t.Run(c.Name, func(t *testing.T) {
			prog := mustCompile(t, c.Src)
			if err := program.ValidateModule(prog.Module()); err != nil {
				t.Fatal(err)
			}
			for _, in := range c.Inputs {
				checkBackends(t, prog, "main", in)
				var views string
				for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
					n, _ := prog.ParseWith("main", in, ParseOptions{Backend: b})
					if !n.IsValid() {
						t.Errorf("input %q (%v): no tree", in, b)
						continue
					}
					if v := codegentest.NodeViews(n); views == "" {
						views = v
					} else if v != views {
						t.Errorf("input %q (%v): the nodes are\n%s\nthose of the closures\n%s", in, b, v, views)
					}
					w := markWalk{seen: map[*valueimpl.Node]bool{}}
					w.node(nodes.Stored(n))
					for _, d := range w.marked {
						t.Errorf("input %q (%v): the node of the range [%d, %d) of the result keeps its mark", in, b, d.Start, d.End)
					}
				}
			}
		})
	}
}

// markWalk collects the marked nodes of a result.
type markWalk struct {
	seen   map[*valueimpl.Node]bool
	marked []*nodes.Data
}

func (w *markWalk) node(n *valueimpl.Node) {
	if n == nil || w.seen[n] {
		return
	}
	w.seen[n] = true
	d := nodes.D(n)
	if d.Fresh() {
		w.marked = append(w.marked, d)
	}
	if to := valueimpl.Target(n); to != n {
		w.node(to)
		return
	}
	if d.IsBox() {
		w.value(d.Box())
		return
	}
	for _, r := range d.All() {
		w.node(r.Node)
	}
	for _, v := range d.AllFields() {
		w.value(v)
	}
}

func (w *markWalk) value(v any) {
	if n, ok := v.(*valueimpl.Node); ok {
		w.node(n)
	}
}
