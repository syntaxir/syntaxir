package print

import (
	"fmt"
	"go/format"
	"go/token"
	"math/bits"
	"strconv"
	"strings"

	"syntaxir.dev/sxir/internal/ir/code"
)

// The resumable form of a function (design record 094) is a second printing of the same Exec IR
// function: a frame type that holds the function's state across its suspension points, and a Step
// method that runs the function from its entry or from the point where it last suspended, until it
// suspends again or returns.
//
// A suspension point is a call that Resumable.Suspends selects: instead of calling, the printed code
// saves the locals that are live across the call into the frame, records the point, pushes the
// callee's frame (Resumable.Push) and returns false to its driver. When the callee's frame has ended,
// the driver steps this frame again, which restores the locals, takes the callee's results
// (Resumable.Results) and goes on after the call. A return stores the function's results
// (Resumable.Return) and returns true.
//
// The control of the function is flattened: blocks, loops and conditionals print as labels and gotos
// in the function's one block, with every local declared at its entry, so that a goto may enter any
// resumption point. A suspending call inside an expression is hoisted into a local of its own first,
// in evaluation order: the operands evaluated before it that call or read a register are evaluated
// into locals before it, and && and || keep their short-circuit as a branch. Which locals are live
// across a suspension is found by a liveness analysis over the flattened control. Two kinds of locals
// live in the frame for the whole function instead: those of a type whose printed code takes their
// address (Resumable.Addressed), which must keep one address, and those that the cleanup of a Protect
// reads.
//
// A Protect marks the frame when its body starts: a return of the body runs the cleanup after its
// values are stored, and the frame's Cleanup method runs it when a driver unwinds a frame that a
// panic left on its stack.

// Resumable says how the resumable form of a function suspends, resumes and returns.
type Resumable struct {
	// Frame is the Go name of the frame type.
	Frame string
	// Suspends reports whether the call c is a suspension point. A call of an operation that may not
	// return (code.Op.NoReturn) may suspend too.
	Suspends func(c *code.Call) bool
	// Push returns the Go statements that push the frame of the suspending call c, given its printed
	// arguments.
	Push func(c *code.Call, args []string) string
	// Results returns the Go expressions of the results of the suspending call c, which the frame
	// reads when it resumes after the callee's frame has ended, given the types of the places that
	// take them (the types of the results, which the verifier checked).
	Results func(c *code.Call, types []code.Type) []string
	// ReadIf, if not nil, returns the Go condition under which the frame reads a result of type t of
	// the suspending call c, or "" to read it always. A typed result is read only when the call
	// succeeded (its condition is the call's success flag): a failed call leaves its typed result
	// unset, which the typed read would not accept, and the frame never reads it.
	ReadIf func(c *code.Call, t code.Type) string
	// Return is the Go places that a return of the function stores its results in, one per result.
	Return []string
	// Release, if not empty, is the Go statements of the frame's Release method, which gives the frame
	// back to its stack once it has ended or a driver unwinds it.
	Release string
	// Addressed, if not nil, reports whether the printed code takes the address of a local of type t,
	// which then lives in the frame.
	Addressed func(t code.Type) bool
}

// frameName is the receiver of the printed methods of a frame.
const frameName = "fr_"

// ResumableFunc returns the Go declarations of the resumable form of the function f of the verified
// module m, formatted: the frame type, its Step method and, if f protects its body, its Cleanup
// method. t is the target of the plain form; its receiver and parameters are the parameters of
// Step and Cleanup.
func ResumableFunc(m *code.Module, f *code.Func, t *Target, r *Resumable) (string, error) {
	if len(r.Return) != len(f.Results) {
		return "", fmt.Errorf("gogen: resumable %s: %d result places for %d results", f.Name, len(r.Return), len(f.Results))
	}
	if err := protectLast(f); err != nil {
		return "", err
	}
	c := code.CloneFunc(f)
	ts, err := code.FuncTypes(m, c)
	if err != nil {
		return "", err
	}
	rs := &resumer{m: m, t: t, r: r, f: c, types: ts, used: map[string]bool{}, index: map[string]int{}}
	rs.rename()
	rs.home()
	rs.flatten()
	rs.live()
	src := rs.print()
	out, err := format.Source([]byte(src))
	if err != nil {
		return "", fmt.Errorf("gogen: resumable %s: %v\n%s", f.Name, err, src)
	}
	return string(out), nil
}

// protectLast checks the one place where the resumable form takes a Protect: the last statement of the
// function's body, at most once. The plain form defers the cleanup there (Go's defer runs it when the
// function ends), and the resumable form marks the frame there and runs the cleanup when the frame's
// body ends, so a Protect anywhere else would give the forms different cleanups.
func protectLast(f *code.Func) error {
	n := 0
	code.Walk(f.Body, func(st code.Stmt) {
		if _, ok := st.(*code.Protect); ok {
			n++
		}
	}, nil)
	if n == 0 {
		return nil
	}
	stmts := f.Body.Stmts
	if _, last := stmts[len(stmts)-1].(*code.Protect); !last || n > 1 {
		return fmt.Errorf("gogen: resumable %s: a Protect must be the last statement of the function body, and its only one", f.Name)
	}
	return nil
}

// rvar is a local of the resumable form: a parameter, a local of the function or a temporary of the
// hoisting, under its unique Go name.
type rvar struct {
	name  string
	typ   code.Type
	param bool
	// homed reports that the local lives in the frame for the whole function.
	homed bool
	// fin reports a local of the cleanup, which its block declares.
	fin bool
}

type itemKind uint8

const (
	iStmt    itemKind = iota // a statement without control: Set, Do, Assert, Comment
	iLabel                   // a label
	iGoto                    // a jump
	iIf                      // a jump when cond holds
	iSusp                    // a suspension point
	iReturn                  // a return
	iProtect                 // the start of the body of the Protect
)

// item is an element of the flattened function.
type item struct {
	kind  itemKind
	stmt  code.Stmt
	cond  code.Expr
	label int
	call  *code.Call
	dst   []code.Place
	vals  []code.Expr
	point int // the resumption point of a suspension, from 1
	// uses and defs are the indexes of the locals the item reads and assigns (live).
	uses, defs []int
}

// target is a block or a loop that a jump may name.
type target struct {
	label      string
	exit, cont int // labels; cont is -1 for a block
}

type resumer struct {
	m     *code.Module
	t     *Target
	r     *Resumable
	f     *code.Func
	types *code.Types
	used  map[string]bool
	vars  []*rvar
	index map[string]int
	// finally is the cleanup of the Protect, if any.
	finally *code.Block
	items   []item
	labels  int
	points  int
	// saved holds, for each resumption point, the locals saved across it.
	saved map[int][]int
}

func (rs *resumer) fresh(base string) string {
	name := base
	for k := 2; rs.used[name] || token.IsKeyword(name) || name == frameName; k++ {
		name = base + "_" + strconv.Itoa(k)
	}
	rs.used[name] = true
	return name
}

func (rs *resumer) addVar(v *rvar) {
	rs.index[v.name] = len(rs.vars)
	rs.vars = append(rs.vars, v)
}

// rename gives every local of the function a Go name of its own, so that the locals of sibling blocks
// that share a name, which the flat form declares together, stay apart.
func (rs *resumer) rename() {
	for _, recv := range []string{rs.t.Recv, rs.t.Params} {
		if f := strings.Fields(recv); len(f) > 0 {
			rs.used[f[0]] = true
		}
	}
	top := map[string]string{}
	for _, p := range rs.f.Params {
		rs.used[p.Name] = true
		top[p.Name] = p.Name
		rs.addVar(&rvar{name: p.Name, typ: p.Type, param: true})
	}
	for _, l := range rs.f.Locals {
		rs.used[l.Name] = true
		top[l.Name] = l.Name
		rs.addVar(&rvar{name: l.Name, typ: l.Type})
	}
	rs.block(rs.f.Body, []map[string]string{top}, false)
}

func lookup(scopes []map[string]string, n string) string {
	for i := len(scopes) - 1; i >= 0; i-- {
		if g, ok := scopes[i][n]; ok {
			return g
		}
	}
	panic("gogen: resumable: undeclared local " + n)
}

func (rs *resumer) block(b *code.Block, scopes []map[string]string, fin bool) {
	scopes = append(scopes, map[string]string{})
	for _, st := range b.Stmts {
		rs.stmtNames(st, scopes, fin)
	}
}

func (rs *resumer) exprNames(x code.Expr, scopes []map[string]string) {
	code.Walk(&code.Block{Stmts: []code.Stmt{&code.Assert{Cond: x}}}, nil, func(e code.Expr) {
		if l, ok := e.(*code.Local); ok {
			l.Name = lookup(scopes, l.Name)
		}
	})
}

func (rs *resumer) setNames(s *code.Set, scopes []map[string]string) {
	if s == nil {
		return
	}
	for _, v := range s.Values {
		rs.exprNames(v, scopes)
	}
	for i, d := range s.Dst {
		if d.Name != "" && !d.Reg {
			s.Dst[i].Name = lookup(scopes, d.Name)
		}
	}
}

func (rs *resumer) stmtNames(st code.Stmt, scopes []map[string]string, fin bool) {
	switch s := st.(type) {
	case *code.Block:
		rs.block(s, scopes, fin)
	case *code.Loop:
		rs.setNames(s.Init, scopes)
		if s.Cond != nil {
			rs.exprNames(s.Cond, scopes)
		}
		rs.setNames(s.Post, scopes)
		rs.block(s.Body, scopes, fin)
	case *code.If:
		rs.setNames(s.Init, scopes)
		rs.exprNames(s.Cond, scopes)
		rs.block(s.Then, scopes, fin)
		if s.Else != nil {
			rs.block(s.Else, scopes, fin)
		}
	case *code.Let:
		rs.exprNames(s.Value, scopes)
		types := rs.types.Lets[s]
		for i, n := range s.Names {
			g := rs.fresh(n)
			scopes[len(scopes)-1][n] = g
			s.Names[i] = g
			rs.addVar(&rvar{name: g, typ: types[i], fin: fin})
		}
	case *code.Set:
		rs.setNames(s, scopes)
	case *code.Do:
		rs.exprNames(s.Call, scopes)
	case *code.Return:
		for _, v := range s.Values {
			rs.exprNames(v, scopes)
		}
	case *code.Assert:
		rs.exprNames(s.Cond, scopes)
	case *code.Protect:
		rs.finally = s.Finally
		rs.block(s.Body, scopes, fin)
		rs.block(s.Finally, scopes, true)
	}
}

// home moves into the frame the locals that must keep one place for the whole function, and names
// them through the frame wherever the function names them.
func (rs *resumer) home() {
	if rs.finally != nil {
		code.Walk(rs.finally, func(st code.Stmt) {
			if s, ok := st.(*code.Set); ok {
				for _, d := range s.Dst {
					if i, ok := rs.index[d.Name]; ok && !d.Reg && !rs.vars[i].fin {
						rs.vars[i].homed = true
					}
				}
			}
		}, func(e code.Expr) {
			if l, ok := e.(*code.Local); ok && !rs.vars[rs.index[l.Name]].fin {
				rs.vars[rs.index[l.Name]].homed = true
			}
		})
	}
	anyHomed := false
	for _, v := range rs.vars {
		if !v.fin && rs.r.Addressed != nil && rs.r.Addressed(v.typ) {
			v.homed = true
		}
		anyHomed = anyHomed || v.homed
	}
	if !anyHomed {
		return
	}
	homed := func(n string) bool {
		i, ok := rs.index[n]
		return ok && rs.vars[i].homed
	}
	// Walk visits the clauses of loops and conditionals as statements of their own.
	code.Walk(rs.f.Body, func(st code.Stmt) {
		switch s := st.(type) {
		case *code.Set:
			for i, d := range s.Dst {
				if !d.Reg && homed(d.Name) {
					s.Dst[i].Name = frameName + "." + d.Name
				}
			}
		case *code.Let:
			for i, n := range s.Names {
				if homed(n) {
					s.Names[i] = frameName + "." + n
				}
			}
		}
	}, func(e code.Expr) {
		if l, ok := e.(*code.Local); ok && homed(l.Name) {
			l.Name = frameName + "." + l.Name
		}
	})
}

// suspends reports whether evaluating x reaches a suspension point.
func (rs *resumer) suspends(x code.Expr) bool {
	found := false
	code.Walk(&code.Block{Stmts: []code.Stmt{&code.Assert{Cond: x}}}, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && rs.r.Suspends(c) {
			found = true
		}
	})
	return found
}

// stable reports whether evaluating x later gives the value it has now: it reads only locals and
// constants, which no call changes.
func stable(x code.Expr) bool {
	ok := true
	code.Walk(&code.Block{Stmts: []code.Stmt{&code.Assert{Cond: x}}}, nil, func(e code.Expr) {
		switch e.(type) {
		case *code.Call, *code.Reg, *code.Feature:
			ok = false
		}
	})
	return ok
}

func (rs *resumer) emit(it item) { rs.items = append(rs.items, it) }

func (rs *resumer) label() int {
	rs.labels++
	return rs.labels
}

func (rs *resumer) temp(t code.Type) *code.Local {
	n := rs.fresh("t")
	rs.addVar(&rvar{name: n, typ: t})
	return &code.Local{Name: n}
}

// typeOf returns the type of the expression x of the function, which the hoisting assigns to a local.
func (rs *resumer) typeOf(x code.Expr) code.Type {
	t, ok := rs.types.Exprs[x]
	if !ok {
		panic(fmt.Sprintf("gogen: resumable: no type for %T", x))
	}
	return t
}

// hoist returns the expressions xs, evaluated in order, with every suspending call taken out into a
// local: what comes before the last suspending call and does not stay the same is evaluated before it.
func (rs *resumer) hoist(xs []code.Expr) []code.Expr {
	last := -1
	for i, x := range xs {
		if rs.suspends(x) {
			last = i
		}
	}
	if last < 0 {
		return xs
	}
	out := make([]code.Expr, len(xs))
	for i, x := range xs {
		switch {
		case i < last:
			out[i] = rs.settle(x)
		case i == last:
			out[i] = rs.lift(x)
		default:
			out[i] = x
		}
	}
	return out
}

// settle evaluates x now: into a local, unless it stays the same.
func (rs *resumer) settle(x code.Expr) code.Expr {
	y := x
	if rs.suspends(x) {
		y = rs.lift(x)
	}
	if stable(y) {
		return y
	}
	t := rs.temp(rs.typeOf(x))
	rs.emit(item{kind: iStmt, stmt: &code.Set{Dst: []code.Place{{Name: t.Name}}, Values: []code.Expr{y}}})
	return t
}

// lift returns x, which reaches a suspending call, with its suspending calls taken out.
func (rs *resumer) lift(x code.Expr) code.Expr {
	if !rs.suspends(x) {
		return x
	}
	switch x := x.(type) {
	case *code.Call:
		c := rs.liftCall(x)
		if !rs.r.Suspends(x) {
			return c
		}
		t := rs.temp(rs.typeOf(x))
		rs.suspend(c, []code.Place{{Name: t.Name}})
		return t
	case *code.Unary:
		return &code.Unary{Op: x.Op, X: rs.lift(x.X)}
	case *code.Convert:
		return &code.Convert{To: x.To, X: rs.lift(x.X)}
	case *code.Binary:
		if (x.Op == "&&" || x.Op == "||") && rs.suspends(x.Y) {
			// The right operand runs only when the left one does not decide.
			t := rs.temp(code.TBool)
			rs.emit(item{kind: iStmt, stmt: &code.Set{Dst: []code.Place{{Name: t.Name}}, Values: []code.Expr{rs.lift(x.X)}}})
			skip := rs.label()
			var decided code.Expr = t
			if x.Op == "&&" {
				decided = &code.Unary{Op: "!", X: t}
			}
			rs.emit(item{kind: iIf, cond: decided, label: skip})
			y := rs.lift(x.Y)
			rs.emit(item{kind: iStmt, stmt: &code.Set{Dst: []code.Place{{Name: t.Name}}, Values: []code.Expr{y}}})
			rs.emit(item{kind: iLabel, label: skip})
			return t
		}
		ops := rs.hoist([]code.Expr{x.X, x.Y})
		return &code.Binary{Op: x.Op, X: ops[0], Y: ops[1]}
	}
	panic(fmt.Sprintf("gogen: resumable: expression %T", x))
}

// liftCall returns the call c with its function and arguments hoisted.
func (rs *resumer) liftCall(c *code.Call) *code.Call {
	xs := append([]code.Expr{}, c.Args...)
	if c.Fn != nil {
		xs = append([]code.Expr{c.Fn}, xs...)
	}
	xs = rs.hoist(xs)
	out := &code.Call{Callee: c.Callee, Imm: c.Imm}
	if c.Fn != nil {
		out.Fn, xs = xs[0], xs[1:]
	}
	out.Args = xs
	return out
}

func (rs *resumer) suspend(c *code.Call, dst []code.Place) {
	rs.points++
	rs.emit(item{kind: iSusp, call: c, dst: dst, point: rs.points})
}

// assign emits the assignment of the values xs to dst, or the suspension of a call whose results it
// assigns.
func (rs *resumer) assign(dst []code.Place, xs []code.Expr) {
	if c, ok := xs[0].(*code.Call); ok && len(xs) == 1 && rs.r.Suspends(c) {
		rs.suspend(rs.liftCall(c), dst)
		return
	}
	rs.emit(item{kind: iStmt, stmt: &code.Set{Dst: dst, Values: rs.hoist(xs)}})
}

func (rs *resumer) flatten() {
	rs.stmts(rs.f.Body.Stmts, nil)
	if len(rs.f.Results) == 0 {
		rs.emit(item{kind: iReturn})
	}
}

func (rs *resumer) stmts(ss []code.Stmt, scope []target) {
	for _, st := range ss {
		rs.flat(st, scope)
	}
}

func find(scope []target, l string) target {
	for i := len(scope) - 1; i >= 0; i-- {
		if scope[i].label == l {
			return scope[i]
		}
	}
	panic("gogen: resumable: jump to " + l + " outside it")
}

// jumpUnless emits the jump to label when the condition c does not hold. A condition that is a
// negation is not taken apart: the target may print an operation only under the negation (Target.Negate),
// so the jump goes around a jump on c instead.
func (rs *resumer) jumpUnless(c code.Expr, label int) {
	if u, ok := c.(*code.Unary); ok && u.Op == "!" {
		holds := rs.label()
		rs.emit(item{kind: iIf, cond: c, label: holds})
		rs.emit(item{kind: iGoto, label: label})
		rs.emit(item{kind: iLabel, label: holds})
		return
	}
	rs.emit(item{kind: iIf, cond: &code.Unary{Op: "!", X: c}, label: label})
}

func (rs *resumer) flat(st code.Stmt, scope []target) {
	switch s := st.(type) {
	case *code.Block:
		end := rs.label()
		rs.stmts(s.Stmts, append(scope, target{label: s.Label, exit: end, cont: -1}))
		rs.emit(item{kind: iLabel, label: end})
	case *code.Loop:
		if s.Init != nil {
			rs.assign(s.Init.Dst, s.Init.Values)
		}
		head, post, end := rs.label(), rs.label(), rs.label()
		rs.emit(item{kind: iLabel, label: head})
		if s.Cond != nil {
			rs.jumpUnless(rs.lift(s.Cond), end)
		}
		rs.stmts(s.Body.Stmts, append(scope, target{label: s.Label, exit: end, cont: post}))
		rs.emit(item{kind: iLabel, label: post})
		if s.Post != nil {
			rs.assign(s.Post.Dst, s.Post.Values)
		}
		rs.emit(item{kind: iGoto, label: head})
		rs.emit(item{kind: iLabel, label: end})
	case *code.If:
		if s.Init != nil {
			rs.assign(s.Init.Dst, s.Init.Values)
		}
		c := rs.lift(s.Cond)
		els, end := rs.label(), rs.label()
		rs.jumpUnless(c, els)
		rs.stmts(s.Then.Stmts, scope)
		rs.emit(item{kind: iGoto, label: end})
		rs.emit(item{kind: iLabel, label: els})
		if s.Else != nil {
			rs.stmts(s.Else.Stmts, scope)
		}
		rs.emit(item{kind: iLabel, label: end})
	case *code.Let:
		dst := make([]code.Place, len(s.Names))
		for i, n := range s.Names {
			dst[i] = code.Place{Name: n}
		}
		rs.assign(dst, []code.Expr{s.Value})
	case *code.Set:
		rs.assign(s.Dst, s.Values)
	case *code.Do:
		if rs.r.Suspends(s.Call) {
			rs.suspend(rs.liftCall(s.Call), nil)
			return
		}
		rs.emit(item{kind: iStmt, stmt: &code.Do{Call: rs.liftCall(s.Call)}})
	case *code.Exit:
		rs.emit(item{kind: iGoto, label: find(scope, s.Label).exit})
	case *code.Break:
		rs.emit(item{kind: iGoto, label: find(scope, s.Label).exit})
	case *code.Continue:
		rs.emit(item{kind: iGoto, label: find(scope, s.Label).cont})
	case *code.Return:
		rs.emit(item{kind: iReturn, vals: rs.hoist(s.Values)})
	case *code.Assert:
		rs.emit(item{kind: iStmt, stmt: &code.Assert{Cond: rs.lift(s.Cond), Msg: s.Msg}})
	case *code.Comment:
		rs.emit(item{kind: iStmt, stmt: s})
	case *code.Protect:
		rs.emit(item{kind: iProtect})
		rs.stmts(s.Body.Stmts, scope)
		if len(rs.f.Results) == 0 {
			rs.emit(item{kind: iReturn})
		}
	default:
		panic(fmt.Sprintf("gogen: resumable: statement %T", st))
	}
}

// uses returns the indexes of the locals that the expressions read, without the locals of the frame.
func (rs *resumer) usesOf(xs ...code.Expr) []int {
	var out []int
	for _, x := range xs {
		if x == nil {
			continue
		}
		code.Walk(&code.Block{Stmts: []code.Stmt{&code.Assert{Cond: x}}}, nil, func(e code.Expr) {
			if l, ok := e.(*code.Local); ok {
				if i, ok := rs.index[l.Name]; ok {
					out = append(out, i)
				}
			}
		})
	}
	return out
}

func (rs *resumer) defsOf(dst []code.Place) []int {
	var out []int
	for _, d := range dst {
		if d.Reg || d.Name == "" {
			continue
		}
		if i, ok := rs.index[d.Name]; ok {
			out = append(out, i)
		}
	}
	return out
}

type bitset []uint64

func newBits(n int) bitset { return make(bitset, (n+63)/64) }

func (b bitset) set(i int)      { b[i/64] |= 1 << (i % 64) }
func (b bitset) clr(i int)      { b[i/64] &^= 1 << (i % 64) }
func (b bitset) has(i int) bool { return b[i/64]&(1<<(i%64)) != 0 }

func (b bitset) count() int {
	n := 0
	for _, w := range b {
		n += bits.OnesCount64(w)
	}
	return n
}

// live finds the locals that are live across each suspension point.
func (rs *resumer) live() {
	at := map[int]int{} // label -> item
	for i := range rs.items {
		it := &rs.items[i]
		switch it.kind {
		case iLabel:
			at[it.label] = i
		case iStmt:
			switch s := it.stmt.(type) {
			case *code.Set:
				it.uses, it.defs = rs.usesOf(s.Values...), rs.defsOf(s.Dst)
			case *code.Do:
				it.uses = rs.usesOf(s.Call)
			case *code.Assert:
				it.uses = rs.usesOf(s.Cond)
			}
		case iIf:
			it.uses = rs.usesOf(it.cond)
		case iSusp:
			it.uses, it.defs = rs.usesOf(it.call), rs.defsOf(it.dst)
		case iReturn:
			it.uses = rs.usesOf(it.vals...)
		}
	}
	n := len(rs.vars)
	in := make([]bitset, len(rs.items)+1)
	for i := range in {
		in[i] = newBits(n)
	}
	succ := func(i int) []int {
		switch it := rs.items[i]; it.kind {
		case iGoto:
			return []int{at[it.label]}
		case iIf:
			return []int{i + 1, at[it.label]}
		case iReturn:
			return nil
		}
		return []int{i + 1}
	}
	for changed := true; changed; {
		changed = false
		for i := len(rs.items) - 1; i >= 0; i-- {
			out := newBits(n)
			for _, s := range succ(i) {
				for w := range out {
					out[w] |= in[s][w]
				}
			}
			it := rs.items[i]
			for _, d := range it.defs {
				out.clr(d)
			}
			for _, u := range it.uses {
				out.set(u)
			}
			if out.count() != in[i].count() {
				in[i], changed = out, true
			}
		}
	}
	rs.saved = map[int][]int{}
	for i, it := range rs.items {
		if it.kind != iSusp {
			continue
		}
		after := in[i+1]
		var s []int
		for v := 0; v < n; v++ {
			if after.has(v) && !rs.vars[v].homed && !rs.vars[v].fin && !containsInt(it.defs, v) {
				s = append(s, v)
			}
		}
		rs.saved[it.point] = s
	}
}

func containsInt(xs []int, x int) bool {
	for _, y := range xs {
		if x == y {
			return true
		}
	}
	return false
}

// reachable returns the items that control reaches from the entry or from a resumption point.
func (rs *resumer) reachable() []bool {
	at := map[int]int{}
	for i, it := range rs.items {
		if it.kind == iLabel {
			at[it.label] = i
		}
	}
	seen := make([]bool, len(rs.items)+1)
	var work []int
	push := func(i int) {
		if !seen[i] {
			seen[i] = true
			work = append(work, i)
		}
	}
	push(0)
	for len(work) > 0 {
		i := work[len(work)-1]
		work = work[:len(work)-1]
		if i >= len(rs.items) {
			continue
		}
		switch it := rs.items[i]; it.kind {
		case iGoto:
			push(at[it.label])
		case iIf:
			push(i + 1)
			push(at[it.label])
		case iReturn:
		default:
			push(i + 1) // after a suspension, the resumption point
		}
	}
	return seen
}

func (rs *resumer) print() string {
	p := &execPrinter{m: rs.m, t: rs.t, f: rs.f, labels: map[string]int{}}
	var params []string
	for _, x := range []string{rs.t.Recv, rs.t.Params} {
		if x != "" {
			params = append(params, x)
		}
	}
	sig := strings.Join(params, ", ")
	f := rs.f
	// The fields of the frame: its point, the mark of its Protect, its parameters and the locals that
	// it saves or keeps.
	field := map[int]bool{}
	for i, v := range rs.vars {
		if v.param || v.homed {
			field[i] = true
		}
	}
	for _, s := range rs.saved {
		for _, v := range s {
			field[v] = true
		}
	}
	p.always("// %s is the frame of the resumable form of %s.\n", rs.r.Frame, p.name(f.Name))
	p.always("type %s struct {\npc int32\n", rs.r.Frame)
	if rs.finally != nil {
		p.always("protected bool\n")
	}
	for i, v := range rs.vars {
		if field[i] {
			p.always("%s %s\n", v.name, p.typ(v.typ))
		}
	}
	p.always("}\n\n")

	reach := rs.reachable()
	referenced := map[int]bool{}
	for i, it := range rs.items {
		if reach[i] && (it.kind == iGoto || it.kind == iIf) {
			referenced[it.label] = true
		}
	}
	reads := map[int]bool{}
	for i, it := range rs.items {
		if reach[i] {
			for _, u := range it.uses {
				reads[u] = true
			}
		}
	}

	p.always("// Step runs the resumable form of %s from its entry or from the point where it suspended, and\n", p.name(f.Name))
	p.always("// reports whether it returned rather than suspended.\n")
	p.always("func (%s *%s) Step(%s) bool {\n", frameName, rs.r.Frame, sig)
	var decl []Var
	quiet := map[string]bool{}
	for i, v := range rs.vars {
		if v.homed || v.fin {
			continue
		}
		decl = append(decl, Var{Name: v.name, Type: p.typ(v.typ)})
		if !reads[i] {
			quiet[v.name] = true
		}
	}
	p.always("%s", VarLines(decl, nil, quiet))
	if rs.points > 0 {
		p.always("switch %s.pc {\n", frameName)
		for i, it := range rs.items {
			if it.kind != iSusp || !reach[i+1] {
				continue
			}
			p.always("case %d:\n", it.point)
			for _, v := range rs.saved[it.point] {
				p.always("%s = %s.%s\n", rs.vars[v].name, frameName, rs.vars[v].name)
			}
			if len(it.dst) > 0 {
				rs.resume(p, &it)
			}
			p.always("goto r%d\n", it.point)
		}
		p.always("}\n")
	}
	for i, v := range rs.vars {
		if v.param && !v.homed && reads[i] {
			p.always("%s = %s.%s\n", v.name, frameName, v.name)
		}
	}
	protected := false
	last := iStmt
	for i, it := range rs.items {
		if it.kind == iProtect {
			protected = true
		}
		if !reach[i] {
			continue
		}
		switch it.kind {
		case iStmt:
			p.stmt(it.stmt)
		case iLabel:
			if !referenced[it.label] {
				continue
			}
			p.always("l%d:\n", it.label)
		case iGoto:
			p.always("goto l%d\n", it.label)
		case iIf:
			p.always("if %s {\ngoto l%d\n}\n", p.expr(it.cond, 0), it.label)
		case iSusp:
			for _, v := range rs.saved[it.point] {
				p.always("%s.%s = %s\n", frameName, rs.vars[v].name, rs.vars[v].name)
			}
			p.always("%s.pc = %d\n", frameName, it.point)
			if s := rs.r.Push(it.call, p.args(it.call)); s != "" {
				p.always("%s\n", s)
			}
			p.always("return false\n")
			if reach[i+1] {
				p.always("r%d:\n", it.point)
			}
		case iReturn:
			if len(it.vals) > 0 {
				vals := make([]string, len(it.vals))
				for k, x := range it.vals {
					vals[k] = p.expr(x, 0)
				}
				p.always("%s = %s\n", strings.Join(rs.r.Return, ", "), strings.Join(vals, ", "))
			}
			if protected {
				p.always("%s.protected = false\n", frameName)
				rs.printFinally(p)
			}
			p.always("return true\n")
		case iProtect:
			p.always("%s.protected = true\n", frameName)
		}
		last = it.kind
	}
	if last != iReturn && last != iGoto {
		p.always("panic(%q)\n", "unreachable")
	}
	p.always("}\n")
	if rs.r.Release != "" {
		p.always("\n// Release gives the frame back to its stack.\n")
		p.always("func (%s *%s) Release(%s) {\n%s\n}\n", frameName, rs.r.Frame, sig, rs.r.Release)
	}
	if rs.finally != nil {
		p.always("\n// Cleanup runs the cleanup of the Protect of %s if the frame's body started and did not end.\n", p.name(f.Name))
		p.always("func (%s *%s) Cleanup(%s) {\nif %s.protected {\n%s.protected = false\n", frameName, rs.r.Frame, sig, frameName, frameName)
		rs.printFinally(p)
		p.always("}\n}\n")
	}
	return p.b.String()
}

// resume prints the assignment of the results of the suspending call of it to its destinations, when the
// frame resumes. A result whose ReadIf condition is set is assigned after the others, only if the
// condition holds; the others are assigned at once.
func (rs *resumer) resume(p *execPrinter, it *item) {
	dsts := p.places(&code.Set{Dst: it.dst})
	// The types of the locals that take the results; a discarded result or a register keeps the zero
	// Type.
	types := make([]code.Type, len(it.dst))
	for i, d := range it.dst {
		if v, ok := rs.index[d.Name]; ok && !d.Reg {
			types[i] = rs.vars[v].typ
		}
	}
	reads := rs.r.Results(it.call, types)
	var now, dst []string
	var later []string
	for i, x := range reads {
		var cond string
		if rs.r.ReadIf != nil {
			cond = rs.r.ReadIf(it.call, types[i])
		}
		if cond == "" {
			now = append(now, x)
			dst = append(dst, dsts[i])
			continue
		}
		later = append(later, fmt.Sprintf("if %s {\n%s = %s\n}\n", cond, dsts[i], x))
	}
	if len(now) > 0 {
		p.always("%s = %s\n", strings.Join(dst, ", "), strings.Join(now, ", "))
	}
	for _, s := range later {
		p.always("%s", s)
	}
}

// printFinally prints the cleanup in braces, which scope its locals.
func (rs *resumer) printFinally(p *execPrinter) {
	p.always("{\n")
	p.stmts(rs.finally)
	p.always("}\n")
}
