package print

import (
	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/tval"
)

// sized reports whether the match cell that the call c of newMatch makes keeps the width of its range: the cells of
// the rule have no range, and a len reads this one (common.RangeDemand.Widths).
func (p *primPrinter) sized(c *code.Call) bool {
	if !p.g.cellsV(p.g.Cur) || p.g.Cur == nil {
		return false
	}
	if !p.traced {
		p.traced = true
		if w := p.g.rangeDemand.Widths(p.g.Cur); w != nil {
			p.sizedCells = sizedCells(p.fn, w)
		}
	}
	return p.sizedCells[c]
}

// sizedCells returns the calls of newMatch in f whose cells the captures of w, or the result of f, may hold. It
// follows the locals that hold them back to their assignments. A capture that a frame holds is any that f stores into
// one, since the slot does not name it. If the way back ends at neither a match nor the call of a rule, every match of
// f counts.
func sizedCells(f *code.Func, w *common.Widths) map[*code.Call]bool {
	cells, all := map[*code.Call]bool{}, map[*code.Call]bool{}
	locals, called := map[string]bool{}, false
	changed := false
	var follow func(e code.Expr)
	follow = func(e code.Expr) {
		switch e := e.(type) {
		case *code.Local:
			if !locals[e.Name] {
				locals[e.Name], changed = true, true
			}
		case *code.Call:
			switch e.Callee {
			case prim.OpNewMatch:
				cells[e] = true
			case prim.OpCallRule:
				called = true
			default:
				for _, a := range e.Args {
					follow(a)
				}
			}
		}
	}
	captures := func(names []string, args []code.Expr) {
		for i, name := range names {
			if w.Captures[name] && i < len(args) {
				follow(args[i])
			}
		}
	}
	code.Walk(f.Body, nil, func(e code.Expr) {
		c, ok := e.(*code.Call)
		if !ok {
			return
		}
		switch c.Callee {
		case prim.OpNewMatch:
			all[c] = true
		case prim.OpSetCapture:
			if len(w.Captures) > 0 {
				follow(c.Args[0])
			}
		case prim.OpEval:
			captures(c.Imm.(prim.Action).Names, c.Args[1:])
		case tval.OpEval:
			captures(c.Imm.(tval.Eval).Names, c.Args[2:])
		case prim.OpPred:
			if x := c.Imm.(prim.Predicate); !x.Frame {
				captures(x.Names, c.Args)
			}
		case prim.OpBind:
			if x := c.Imm.(prim.Binding); !x.Frame {
				captures(x.Names, c.Args)
			}
		}
	})
	if a := prim.AttrsOf(f); w.Result && a != nil && a.Result != "" {
		locals[a.Result] = true
	}
	for changed = len(locals) > 0; changed; {
		changed = false
		code.Walk(f.Body, func(s code.Stmt) {
			switch s := s.(type) {
			case *code.Let:
				for _, name := range s.Names {
					if locals[name] {
						follow(s.Value)
					}
				}
			case *code.Set:
				for i, d := range s.Dst {
					if d.Reg || !locals[d.Name] {
						continue
					}
					if len(s.Values) == len(s.Dst) {
						follow(s.Values[i])
					} else {
						follow(s.Values[0])
					}
				}
			}
		}, nil)
	}
	if len(cells) == 0 && !called {
		return all
	}
	return cells
}
