package print

import (
	"maps"
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// Calls with one outcome in the fast tier.
//
// Some rules never fail, such as a rule that is an option or a repetition, and some never match, such as one
// that begins with the negative lookahead of a rule that never fails. What the caller does for the outcome that
// a call never has is reached by no path. It is left out before the caller is printed, because Go refuses a
// function with a local that only such code reads, and because the rules that only such code calls need no
// function.

// outcomes says which outcomes a call of a rule can have.
type outcomes struct{ matches, fails bool }

// singleOutcomes makes each call in the functions funcs that has one outcome a statement of its own, followed by
// what the caller does then, leaves out the statements that no path reaches, and returns the outcomes of each
// rule. Those of a rule follow from the ends of its body that are reached. They start as both and shrink as the
// calls in the bodies do, so a rule whose single outcome only follows from itself keeps both, which is safe.
// The outcome of a growth is not that of one evaluation of the body, so leaders and step rules keep both too.
func (g *Generator) singleOutcomes(funcs map[int]*fastFn) map[int]outcomes {
	known := map[int]outcomes{}
	for id := range funcs {
		known[id] = outcomes{matches: true, fails: true}
	}
	ids := slices.Sorted(maps.Keys(funcs))
	for changed := true; changed; {
		changed = false
		for _, id := range ids {
			fn := funcs[id]
			splitCalls(fn.l.Func, func(c *code.Call) outcomes {
				if c.Callee != prim.OpCallRule {
					return outcomes{matches: true, fails: true}
				}
				return known[g.RuleOf(c.Imm.(prim.RuleCall).Rule).ID]
			})
			if o := dropUnreachable(fn.l.Func); o != known[id] && !fn.leader && !fn.step {
				known[id] = o
				changed = true
			}
		}
	}
	return known
}

// splitCalls makes each call in the function f that has one outcome, by of, a statement of its own before what f
// does for that outcome, and leaves out what it does for the other. It leaves an If alone whose condition is not
// the outcome or its negation.
func splitCalls(f *code.Func, of func(*code.Call) outcomes) {
	code.EachList(f.Body, func(list []code.Stmt) []code.Stmt {
		var out []code.Stmt
		for _, st := range list {
			call, then, ok := split(st, of)
			if !ok {
				out = append(out, st)
				continue
			}
			out = append(out, call)
			if then != nil {
				out = append(out, then)
			}
		}
		return out
	})
}

// outcomeOf returns the place that the statement s of a call of a rule or of a literal assigns the outcome to, the
// last of its places after the end and, in the typed table, the value; or nil if s has not these places.
func outcomeOf(s *code.Set) *code.Place {
	if n := len(s.Dst); n == 2 || n == 3 {
		return &s.Dst[n-1]
	}
	return nil
}

// split returns the call that st makes in its Init and the block that runs after it, if any, if st is an If of a
// call with one outcome.
func split(st code.Stmt, of func(*code.Call) outcomes) (call *code.Set, then *code.Block, ok bool) {
	s, ok := st.(*code.If)
	if !ok || s.Init == nil || len(s.Init.Values) != 1 || outcomeOf(s.Init) == nil || outcomeOf(s.Init).Reg {
		return nil, nil, false
	}
	c, ok := s.Init.Values[0].(*code.Call)
	if !ok {
		return nil, nil, false
	}
	o := of(c)
	if o.matches && o.fails {
		return nil, nil, false
	}
	holds := o.matches
	switch matched := outcomeOf(s.Init).Name; {
	case isLocal(s.Cond, matched):
	case isLocal(negated(s.Cond), matched):
		holds = !holds
	default:
		return nil, nil, false
	}
	if holds {
		return s.Init, s.Then, true
	}
	return s.Init, s.Else, true
}

// dropUnreachable leaves out the statements of the function f that no path reaches, by the reachability of
// the printers (exec_print.go): those after a jump up to the end of its block, and after a block whose end
// is not reached and that no jump which is reached leaves. The printer prints none of them, but a function
// that holds one also has the locals that only it reads, which Go refuses, and calls that no path makes.
// It returns the outcomes of f: it fails at a jump to the label of its body and matches at the body's end, and a
// Return gives its own.
func dropUnreachable(f *code.Func) outcomes {
	var o outcomes
	left := map[string]bool{} // the blocks that a jump which is reached leaves
	// block reports whether the end of the block b is reached from the statement before it.
	var block func(b *code.Block) bool
	after := func(b *code.Block) bool { return block(b) || b.Label != "" && left[b.Label] }
	// stmt reports whether the point after the statement st, which is reached, is reached.
	stmt := func(st code.Stmt) bool {
		switch s := st.(type) {
		case *code.Block:
			return after(s)
		case *code.Loop:
			block(s.Body)
		case *code.If:
			block(s.Then)
			if s.Else != nil {
				block(s.Else)
			}
		case *code.Protect:
			end := after(s.Body)
			block(s.Finally)
			return end
		case *code.Exit:
			left[s.Label] = true
			return false
		case *code.Return:
			c, ok := s.Values[1].(*code.Const)
			o.matches = o.matches || !ok || c.Value == true
			o.fails = o.fails || !ok || c.Value == false
			return false
		case *code.Break, *code.Continue:
			return false
		}
		return true
	}
	block = func(b *code.Block) bool {
		for i, st := range b.Stmts {
			if !stmt(st) {
				b.Stmts = b.Stmts[:i+1]
				return false
			}
		}
		return true
	}
	if block(f.Body) {
		o.matches = true
	}
	if f.Body.Label != "" && left[f.Body.Label] {
		o.fails = true
	}
	return o
}
