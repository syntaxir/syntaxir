package flowpass

import (
	"cmp"
	"slices"

	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/flow"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/pass/pipe"
)

// finishModule ends the Flow passes on each function of the module m, whichever of them ran (finish),
// polling control, which may be nil, for each statement it visits.
func finishModule(m *code.Module, control *cancel.Control) {
	for _, fn := range m.Funcs {
		finish(fn, control)
	}
}

// finish ends the Flow passes on the lowered function fn, whichever of them ran: it splices the
// blocks of the forms (flow.Forms) into the statement lists around them, drops the variables that only
// replaced forms named, and orders the variables as the lowering would have made them had it written
// the forms the passes chose: a variable shared by the whole function (ch, size, ok) where its first
// use that is still in the function was written, and a variable a pass made at the event it belongs
// to. The function then has no forms (Attrs.Forms is nil). finish does nothing to a function without
// forms.
func finish(fn *code.Func, control *cancel.Control) {
	a := flow.AttrsOf(fn)
	if a == nil || a.Forms == nil {
		return
	}
	forms := a.Forms
	blocks := map[*code.Block]bool{}
	for _, f := range forms.Classes {
		blocks[f.Block] = true
	}
	for _, f := range forms.Regions {
		blocks[f.Block] = true
	}
	for _, f := range forms.Looks {
		blocks[f.Block] = true
	}
	splice(fn.Body, blocks, control)
	a.Forms = nil

	// Drop the variables that the statements no longer name, of those they named after the lowering.
	named := flow.NamedVars(fn.Body)
	gone := map[string]bool{}
	for _, v := range a.Vars {
		if forms.Named[v] && !named[v] {
			gone[v] = true
		}
	}

	// Order the variables: each one the lowering made at its index in forms.Order, a shared one
	// before the variable that was next when its first live use was written, a variable a pass made
	// before the variable that was next at its event. Events at one point keep their order.
	type key struct{ at, seq int }
	index := map[string]int{}
	for i, v := range forms.Order {
		index[v] = i
	}
	keys := map[string]key{}
	for i, v := range a.Vars {
		if j, ok := index[v]; ok {
			keys[v] = key{2 * j, 0}
		} else {
			keys[v] = key{2 * len(forms.Order), i} // a pass made it and placed it nowhere
		}
	}
	shared := map[string]bool{}
	for seq, e := range forms.Events {
		if e.Name != "" && !shared[e.Name] && e.Live() {
			shared[e.Name] = true
			keys[e.Name] = key{2*e.Vars - 1, seq + 1}
		}
	}
	events := map[*flow.Event]int{}
	for seq, e := range forms.Events {
		events[e] = seq + 1
	}
	for v, e := range forms.Placed {
		keys[v] = key{2*e.Vars - 1, events[e]}
	}
	var vars []string
	for _, v := range a.Vars {
		if !gone[v] {
			vars = append(vars, v)
		}
	}
	slices.SortStableFunc(vars, func(x, y string) int {
		kx, ky := keys[x], keys[y]
		if c := cmp.Compare(kx.at, ky.at); c != 0 {
			return c
		}
		return cmp.Compare(kx.seq, ky.seq)
	})
	locals := make([]code.Param, 0, len(fn.Locals))
	byName := map[string]code.Param{}
	isVar := map[string]bool{}
	for _, v := range a.Vars {
		isVar[v] = true
	}
	for _, l := range fn.Locals {
		byName[l.Name] = l
	}
	// The locals follow the variables; finish makes none, and keeps each once, so that a function
	// that a broken pass left invalid stays as invalid for the verifier to report.
	placed := map[string]bool{}
	for _, v := range vars {
		if l, ok := byName[v]; ok && !placed[v] {
			locals = append(locals, l)
			placed[v] = true
		}
	}
	for _, l := range fn.Locals {
		if !isVar[l.Name] {
			locals = append(locals, l)
		}
	}
	a.Vars, fn.Locals = vars, locals
}

// splice replaces each block of b's statements, at any depth, that is in blocks with its statements.
func splice(b *code.Block, blocks map[*code.Block]bool, control *cancel.Control) {
	if b == nil {
		return
	}
	var out []code.Stmt
	changed := false
	for _, st := range b.Stmts {
		control.Poll()
		switch st := st.(type) {
		case *code.Block:
			splice(st, blocks, control)
			if blocks[st] {
				out = append(out, st.Stmts...)
				changed = true
				continue
			}
		case *code.Loop:
			splice(st.Body, blocks, control)
		case *code.If:
			splice(st.Then, blocks, control)
			splice(st.Else, blocks, control)
		case *code.Protect:
			splice(st.Body, blocks, control)
			splice(st.Finally, blocks, control)
		}
		out = append(out, st)
	}
	if changed {
		b.Stmts = out
	}
}

// FinishName is the name of finishModule as a step of the pipeline.
const FinishName = "flow-finish"

// Finishing is finishModule as the required step FinishName that ends the Flow stage of the
// functions of a module: it runs after the Flow passes, also after one of them failed, and before
// the module leaves the Flow stage. It finishes the module in place.
var Finishing = pipe.New(pipe.Def[Unit, Unit]{
	Decl: pipe.Decl{Name: FinishName, Required: true, Obligation: "Every function has no forms: each form is spliced into its statements and its variables are placed."},
	In:   code.FlowStage, Out: code.FlowStage,
	Run: func(c *pipe.Ctx[Unit], u Unit) (Unit, pass.PreservedSet, error) {
		finishModule(u.Module(), cancel.New(c.Context()))
		for _, fn := range u.Module().Funcs {
			if err := flow.VerifyDemands(fn); err != nil {
				return u, pass.PreserveNone(), err
			}
		}
		return u, pass.PreserveNone(), nil
	},
})
