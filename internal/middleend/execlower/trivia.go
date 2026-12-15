package execlower

import (
	"fmt"
	"strconv"

	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/flow"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/pass/pipe"
)

// TriviaSkipsName is the name of the step TriviaSkips.
const TriviaSkipsName = "trivia-skips"

// TriviaSkips is the required step TriviaSkipsName of the backends that print the functions of a
// table: it realizes each guard through trivia (runtime.triviaSkips, the primitive of
// flow.triviaSkips) in the primitives that the guard is made of, in place, so that the printed parser
// runs the guard without a call of the library. The Flow IR of every target holds the operation, and
// the VM runs it as one instruction; a printed parser decides at generation time what the VM decides
// at run time: its functions of a build with Documents test whether the parse is a Document's, those
// of a table that inserts missing tokens whether the parse inserts, and the traced copies, which an
// observed parse runs, keep no guard through trivia (flowplan.Guarded). Without logical units the
// realization counts no units, as the other operations of such a table do not.
var TriviaSkips = pipe.New(pipe.Def[*plandata.Table[code.Exec], *plandata.Table[code.Exec]]{
	Decl: pipe.Decl{Name: TriviaSkipsName, Required: true, After: []string{Name},
		Obligation: "Every guard through trivia runs as the primitives it is made of, making the events of flow.triviaSkips."},
	In: plandata.ExecTable, Out: plandata.ExecTable,
	Run: func(c *pipe.Ctx[*plandata.Table[code.Exec]], t *plandata.Table[code.Exec]) (*plandata.Table[code.Exec], pass.PreservedSet, error) {
		var opts lowerdata.Options
		if t.IR != nil {
			opts = t.IR.Opts
		}
		if err := realizeTrivia(t.Module.Module(), opts.Logical, opts.Inserts, cancel.New(c.Context())); err != nil {
			return t, pass.PreserveNone(), err
		}
		return t, pass.PreserveNone(), nil
	},
})

// realizeTrivia realizes the guards through trivia of the functions of the module m at the Exec
// stage (TriviaSkips), whose functions are lowered with logical units if logical and insert missing
// tokens if inserts, polling control, which may be nil, for each statement.
func realizeTrivia(m *code.Module, logical, inserts bool, control *cancel.Control) error {
	tables := prim.TablesOf(m)
	for _, f := range m.Funcs {
		r := &triviaRealizer{f: f, a: prim.AttrsOf(f), tables: tables, logical: logical, inserts: inserts, control: control}
		if r.a == nil {
			continue
		}
		r.n = freshSuffix(f)
		r.block(f.Body)
		if hasTrivia(f.Body) {
			return fmt.Errorf("%s: %s: a guard through trivia that is not the condition of a branch that leaves a block", TriviaSkipsName, f.Name)
		}
	}
	return nil
}

// triviaRealizer realizes the guards through trivia of the function f.
type triviaRealizer struct {
	f       *code.Func
	a       *prim.Attrs
	tables  *prim.Tables
	logical bool
	inserts bool
	control *cancel.Control
	// n numbers the locals and labels the realization makes, from past every number of a local or a
	// label of f.
	n int
}

// freshSuffix returns a number past the number at the end of every local and every label of f, so
// that names made from a prefix and a larger number are new in f.
func freshSuffix(f *code.Func) int {
	n := 0
	note := func(name string) {
		i := len(name)
		for i > 0 && name[i-1] >= '0' && name[i-1] <= '9' {
			i--
		}
		if k, err := strconv.Atoi(name[i:]); err == nil && k > n {
			n = k
		}
	}
	for _, l := range f.Locals {
		note(l.Name)
	}
	for _, p := range f.Params {
		note(p.Name)
	}
	code.Walk(f.Body, func(s code.Stmt) {
		switch s := s.(type) {
		case *code.Block:
			note(s.Label)
		case *code.Loop:
			note(s.Label)
		}
	}, nil)
	return n
}

// block realizes the guards in the statements of b and of the blocks it holds.
func (r *triviaRealizer) block(b *code.Block) {
	if b == nil {
		return
	}
	for i, s := range b.Stmts {
		r.control.Poll()
		switch s := s.(type) {
		case *code.Block:
			r.block(s)
		case *code.Loop:
			r.block(s.Body)
		case *code.Protect:
			r.block(s.Body)
			r.block(s.Finally)
		case *code.If:
			if g, leave, ok := triviaTest(s); ok {
				b.Stmts[i] = r.guard(g, leave)
				continue
			}
			r.block(s.Then)
			r.block(s.Else)
		}
	}
}

// triviaPrim is the name of the primitive of flow.triviaSkips.
var triviaPrim = Prim(flow.OpTriviaSkips)

// triviaTest returns the guard of the branch s if s leaves a block or a loop exactly when the guard
// through trivia g skips its alternative: `if runtime.triviaSkips(g) { exit L }`.
func triviaTest(s *code.If) (g prim.TriviaGuard, leave code.Stmt, ok bool) {
	c, isCall := s.Cond.(*code.Call)
	if !isCall || c.Callee != triviaPrim || s.Init != nil || s.Else != nil || s.Then == nil || len(s.Then.Stmts) != 1 {
		return g, nil, false
	}
	switch s.Then.Stmts[0].(type) {
	case *code.Exit, *code.Break:
	default:
		return g, nil, false
	}
	g, ok = c.Imm.(prim.TriviaGuard)
	return g, s.Then.Stmts[0], ok
}

// hasTrivia reports whether the body b calls the primitive of flow.triviaSkips.
func hasTrivia(b *code.Block) bool {
	found := false
	code.Walk(b, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && c.Callee == triviaPrim {
			found = true
		}
	})
	return found
}

// local declares a new local of the type t, named from prefix.
func (r *triviaRealizer) local(prefix string, t prim.Type) string {
	r.n++
	name := prefix + strconv.Itoa(r.n)
	r.f.Locals = append(r.f.Locals, code.P(name, prim.CodeType(t)))
	r.a.Vars = append(r.a.Vars, name)
	return name
}

// label returns a new label of a block.
func (r *triviaRealizer) label() string {
	r.n++
	return "L" + strconv.Itoa(r.n)
}

// loopLabel returns a new label of a loop, which the printers number (prim.UnnamedLabel).
func (r *triviaRealizer) loopLabel() string {
	r.n++
	return prim.UnnamedLabel(r.n)
}

// primCall returns a call of the primitive of the Flow operation op.
func primCall(op string, imm any, args ...code.Expr) *code.Call {
	return &code.Call{Callee: Prim(op), Args: args, Imm: imm}
}

func primDo(op string, imm any, args ...code.Expr) code.Stmt {
	return &code.Do{Call: primCall(op, imm, args...)}
}

func setPos(x code.Expr) code.Stmt {
	return &code.Set{Dst: []code.Place{{Name: prim.Pos, Reg: true}}, Values: []code.Expr{x}}
}

// demand returns the demand of one character before a read, in a function of a suspended stream.
func (r *triviaRealizer) demand() []code.Stmt {
	if !r.a.Suspend {
		return nil
	}
	return []code.Stmt{primDo(flow.OpInputDemand, prim.Demand{Char: true})}
}

// guard returns the realization of the guard through trivia g, which runs leave where g skips its
// alternative: the statements of flow.triviaSkips, in a block that it leaves where the guard does
// not skip, made of the reads, tests, expectations and units that the operation makes.
//
// It tests the run of the class from the position and the character after it, moving the position
// over the run and counting its characters if the run may be a walk of a scan site; where a term can
// begin there, it moves the position back and leaves the block. Otherwise a run of at least
// flow.ScanHotSpan characters of a scan site is walked again from the start as the scan walks it
// (flow.scanReach, flow.scanEnd), after the units of the calls on the way; a shorter run touches no
// state of the site, so the units of the calls and the position units of the run are its events.
// Either way it records the expectations where the run stops, moves the position back and runs leave.
//
// With logical units the test demands nothing: the skip counts the units of the calls before the
// evaluation reads the run, so the test reads only held input (flow.peekHeld,
// flow.guardLitHeldFails) and leaves the block where that does not decide it. The skip then makes the
// demands of the evaluation in its order: those of the run's characters as it counts them
// (flow.skipUnits, or the walk), that of the character that stops the run, which the walk makes as it
// reads that character and the short run as a class term demands it (flow.guardDemand), then those of
// the terms (flow.guardDemand). Without logical units
// no event comes before the reads, so the test demands as the evaluation would.
func (r *triviaRealizer) guard(g prim.TriviaGuard, leave code.Stmt) code.Stmt {
	try := r.label()
	out := &code.Block{Label: try}
	emit := func(s ...code.Stmt) { out.Stmts = append(out.Stmts, s...) }
	var not code.Expr
	if r.a.Document {
		not = primCall(flow.OpInDocument, nil)
	}
	if r.inserts {
		ins := primCall(flow.OpInserting, nil)
		if not == nil {
			not = ins
		} else {
			not = code.Bin("||", not, ins)
		}
	}
	if not != nil {
		emit(&code.If{Cond: not, Then: &code.Block{Stmts: []code.Stmt{&code.Exit{Label: try}}}})
	}
	start := r.local("x", prim.TypeInt)
	emit(code.Assign(start, code.R(prim.Pos)))
	var count string
	if g.Site != 0 {
		count = r.local("x", prim.TypeInt)
		emit(code.Assign(count, code.Int(0)))
	}
	ch, size, ok := r.local("x", prim.TypeRune), r.local("x", prim.TypeInt), r.local("x", prim.TypeBool)
	var held string
	if r.logical {
		held = r.local("x", prim.TypeBool)
	}
	scan := r.tables.Class(g.Scan)
	back := func() *code.Block {
		return &code.Block{Stmts: []code.Stmt{setPos(code.L(start)), &code.Exit{Label: try}}}
	}
	run := func(advance []code.Stmt, after func() []code.Stmt) *code.Loop {
		lp := &code.Loop{Label: r.loopLabel(), Body: &code.Block{}}
		var body []code.Stmt
		if after != nil && r.logical {
			body = append(body, primDo(flow.OpStep, nil))
		}
		if after == nil && held != "" {
			// The test reads the held input.
			body = append(body, &code.Set{Dst: []code.Place{{Name: ch}, {Name: size}, {Name: ok}, {Name: held}}, Values: []code.Expr{primCall(flow.OpPeekHeld, nil)}})
			body = append(body, &code.If{Cond: code.Not(code.L(held)), Then: back()})
		} else {
			body = append(body, r.demand()...)
			body = append(body, &code.Set{Dst: []code.Place{{Name: ch}, {Name: size}, {Name: ok}}, Values: []code.Expr{primCall(flow.OpPeek, nil)}})
		}
		stop := []code.Stmt{&code.Break{Label: lp.Label}}
		if after != nil {
			stop = append([]code.Stmt{primDo(flow.OpExpect, prim.Expectation{Exp: scan.Exp}, code.R(prim.Pos))}, stop...)
		}
		body = append(body, &code.If{Cond: code.Bin("||", code.Not(code.L(ok)), code.Not(primCall(flow.OpInClass, g.Scan, code.L(ch)))), Then: &code.Block{Stmts: stop}})
		if after != nil {
			body = append(body, after()...)
		} else {
			body = append(body, advance...)
		}
		lp.Body.Stmts = body
		return lp
	}
	// The test of the run, which counts the characters of a scan site's run.
	adv := []code.Stmt{setPos(code.Add(code.R(prim.Pos), code.L(size)))}
	if count != "" {
		adv = append(adv, code.Assign(count, code.Add(code.L(count), code.Int(1))))
	}
	emit(run(adv, nil))
	var tch, tmore, theld string
	for i := range g.Terms {
		t := g.Terms[i]
		var fails code.Expr
		switch {
		case t.Lit && held != "":
			fails = primCall(flow.OpGuardLitHeldFails, t)
		case t.Lit:
			emit(r.demand()...)
			fails = primCall(flow.OpGuardLitFails, t)
		default:
			if tch == "" {
				tch, tmore = r.local("x", prim.TypeRune), r.local("x", prim.TypeBool)
				if held != "" {
					theld = r.local("x", prim.TypeBool)
					emit(&code.Set{Dst: []code.Place{{Name: tch}, {Name: ""}, {Name: tmore}, {Name: theld}}, Values: []code.Expr{primCall(flow.OpPeekHeld, nil)}})
				} else {
					emit(r.demand()...)
					emit(&code.Set{Dst: []code.Place{{Name: tch}, {Name: ""}, {Name: tmore}}, Values: []code.Expr{primCall(flow.OpPeek, nil)}})
				}
			}
			fails = primCall(flow.OpGuardFails, t, code.L(tch), code.L(tmore))
			if theld != "" {
				fails = code.And(code.L(theld), fails)
			}
		}
		emit(&code.If{Cond: code.Not(fails), Then: back()})
	}
	terms := func() []code.Stmt {
		var out []code.Stmt
		for i := range g.Terms {
			out = append(out, primDo(flow.OpExpect, prim.Expectation{Exp: g.Terms[i].Exp}, code.R(prim.Pos)))
		}
		return out
	}
	// The demands of the terms where the run stops, after the walk of the run, as the evaluation reads
	// them; the test demanded them without logical units.
	demands := func() []code.Stmt {
		var out []code.Stmt
		if held == "" {
			return nil
		}
		for i := range g.Terms {
			out = append(out, primDo(flow.OpGuardDemand, g.Terms[i]))
		}
		return out
	}
	if count != "" {
		// A run of a scan site long enough to reach the records is walked as the scan walks it.
		walk := []code.Stmt{setPos(code.L(start))}
		if r.logical {
			walk = append(walk, primDo(flow.OpSkipUnits, nil, code.Int(int64(g.Calls)), code.L(start)))
		}
		walk = append(walk, code.Assign(count, code.Int(0)))
		walk = append(walk, run(nil, func() []code.Stmt {
			reach := append(r.demand(), code.Assign(count, primCall(flow.OpScanReach, prim.Site(g.Site), code.L(start), code.L(count))))
			return []code.Stmt{
				primDo(flow.OpAdvance, nil, code.L(size)),
				code.Assign(count, code.Add(code.L(count), code.Int(1))),
				&code.If{Cond: code.Bin("==", code.L(count), code.Int(flow.ScanHotSpan)), Then: &code.Block{Stmts: reach}},
			}
		}))
		walk = append(walk, primDo(flow.OpScanEnd, prim.Site(g.Site), code.L(start), code.L(count)))
		walk = append(walk, demands()...)
		walk = append(walk, terms()...)
		walk = append(walk, setPos(code.L(start)), copyLeave(leave))
		emit(&code.If{Cond: code.Bin(">=", code.L(count), code.Int(flow.ScanHotSpan)), Then: &code.Block{Stmts: walk}})
	}
	emit(primDo(flow.OpExpect, prim.Expectation{Exp: scan.Exp}, code.R(prim.Pos)))
	emit(terms()...)
	if r.logical {
		emit(primDo(flow.OpSkipUnits, nil, code.Int(int64(g.Calls)), code.L(start)))
	}
	if held != "" {
		// The scan reads the character that stops the run, as a class term does.
		emit(primDo(flow.OpGuardDemand, prim.Guard{Class: g.Scan, Exp: scan.Exp}))
	}
	emit(demands()...)
	emit(setPos(code.L(start)), leave)
	return out
}

// copyLeave returns a copy of the statement that leaves a block or a loop.
func copyLeave(s code.Stmt) code.Stmt {
	switch s := s.(type) {
	case *code.Exit:
		return &code.Exit{Label: s.Label}
	case *code.Break:
		return &code.Break{Label: s.Label}
	}
	panic(fmt.Sprintf("execlower: %T leaves no block", s))
}
