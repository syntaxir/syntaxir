package print

import (
	"fmt"
	"maps"
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
)

// A function that may suspend prints as a frame class and a step function (resumable rule frames,
// docs/design/implementation/resumable-rule-frames.md). stepLower turns the structured body of such a
// function into the states of its step function; the printers print the states.

// The operations that the states of a step function end with. They are not operations of any module:
// the lowering makes them and the printers of step functions print them.
const (
	// stepGoto sets the state to its immediate, a state of the function, and goes on with the dispatch.
	stepGoto = "step.goto"
	// stepSuspend stores the fields live after the suspension of its immediate (*stepSusp), sets the
	// state to its resume state, pushes the frame of the callee and answers a call; with a demand, it
	// answers the units of input that the stream lacks.
	stepSuspend = "step.suspend"
)

// stepSusp is a suspension of a step function.
type stepSusp struct {
	// call is the suspending call, with arguments that do not suspend.
	call *code.Call
	// dst is the place the result is assigned to, or nil.
	dst []code.Place
	// resume is the resume state, which loads the fields of live and assigns the result to dst.
	resume int
	// live holds the locals live after the suspension, apart from dst: the fields it stores.
	live []string
	// tail reports that the resume state only returns the result: the frame of the callee replaces the
	// frame of the function.
	tail bool
}

// stepState is a state of a step function: the code that runs from it to a jump, a suspension or a return.
type stepState struct {
	stmts []code.Stmt
	// resume is the suspension the state resumes from, or nil for the entry and for a jump target.
	resume *stepSusp
	// protected reports that the state lies in the body of the function's protected statement.
	protected bool
}

// stepFunc is a function lowered to the states of its step function.
type stepFunc struct {
	f      *code.Func
	states []*stepState
	susps  []*stepSusp
	// fields are the parameters and the locals live after some suspension, in the order of their
	// declaration: the fields of the frame after its state.
	fields []string
	// finally is the cleanup of the protected statement, or nil.
	finally *code.Block
	// lets are the declarations that the states hold, not nested in another statement, in the order of
	// the function, and hoisted those of them whose locals another state or the frame reads: a state holds
	// such a declaration as an assignment, and the step method declares its locals on entry.
	lets    []*code.Let
	hoisted map[*code.Let]bool
}

// stepTarget is what the lowering needs to know of the functions and operations a function calls.
type stepTarget struct {
	// suspends reports whether the call suspends: a call of a function that may suspend, or a demand of input.
	suspends func(c *code.Call) bool
	// pair returns the local whose value stands for the local name, which is name itself unless it is
	// the bool of a packed pair, which its handle stands for.
	pair func(name string) string
}

// stepLower lowers f to the states of its step function.
func stepLower(f *code.Func, t *stepTarget) (*stepFunc, error) {
	l := &stepLowerer{t: t, sf: &stepFunc{f: f, hoisted: map[*code.Let]bool{}}, labels: map[string]*stepLabel{}}
	l.cur = l.state(false)
	body := l.norm(f.Body.Stmts)
	if f.Body.Label != "" {
		body = []code.Stmt{&code.Block{Label: f.Body.Label, Stmts: body}}
	}
	l.stmts(body)
	if !l.dead {
		l.emit(&code.Return{})
	}
	if l.err != nil {
		return nil, fmt.Errorf("step function of %s: %v", f.Name, l.err)
	}
	l.liveness()
	l.hoistLets()
	if l.err != nil {
		return nil, fmt.Errorf("step function of %s: %v", f.Name, l.err)
	}
	return l.sf, nil
}

// hoistLets makes the declarations whose locals a state other than their own, the cleanup or the frame reads
// or assigns assignments (stepFunc.hoisted).
func (l *stepLowerer) hoistLets() {
	sf := l.sf
	field := map[string]bool{}
	for _, n := range sf.fields {
		field[n] = true
	}
	var cleanup []code.Stmt
	if sf.finally != nil {
		cleanup = sf.finally.Stmts
	}
	for i, st := range sf.states {
		for j, s := range st.stmts {
			let, ok := s.(*code.Let)
			if !ok {
				continue
			}
			hoist := sf.hoisted[let]
			for _, n := range let.Names {
				if n == "" {
					continue
				}
				if field[l.t.pair(n)] || reads(cleanup, n) || assigns(cleanup, n) {
					hoist = true
				}
				for k, other := range sf.states {
					if k != i && (reads(other.stmts, n) || assigns(other.stmts, n) || stepAssignsResult(other, n)) {
						hoist = true
					}
				}
			}
			if !hoist {
				continue
			}
			sf.hoisted[let] = true
			dst := make([]code.Place, len(let.Names))
			for i, n := range let.Names {
				dst[i] = code.Place{Name: n}
			}
			st.stmts[j] = &code.Set{Dst: dst, Values: []code.Expr{let.Value}}
		}
	}
}

// stepAssignsResult reports whether the state st resumes from a suspension that assigns the local name.
func stepAssignsResult(st *stepState, name string) bool {
	if st.resume == nil {
		return false
	}
	for _, d := range st.resume.dst {
		if !d.Reg && d.Name == name {
			return true
		}
	}
	return false
}

// stepLabel is where the jumps to a label of a split statement go.
type stepLabel struct {
	// exit is the state after the statement (an exit or a break), and next the state of the next
	// iteration of a loop (a continue), or -1.
	exit, next int
	// protected reports that the label is inside the protected body.
	protected bool
}

type stepLowerer struct {
	t      *stepTarget
	sf     *stepFunc
	cur    int
	dead   bool
	labels map[string]*stepLabel
	// protected reports that the statements being lowered are in the protected body.
	protected bool
	temps     int
	err       error
}

func (l *stepLowerer) fail(format string, args ...any) {
	if l.err == nil {
		l.err = fmt.Errorf(format, args...)
	}
}

// state adds a state and returns it.
func (l *stepLowerer) state(protected bool) int {
	l.sf.states = append(l.sf.states, &stepState{protected: protected})
	return len(l.sf.states) - 1
}

// at continues lowering at the state s.
func (l *stepLowerer) at(s int) {
	l.cur, l.dead = s, false
}

func (l *stepLowerer) emit(s code.Stmt) {
	if l.dead {
		return
	}
	st := l.sf.states[l.cur]
	st.stmts = append(st.stmts, s)
}

// jumpTo ends the current state with a jump to the state s.
func (l *stepLowerer) jumpTo(s int) {
	l.emit(stepJump(s))
	l.dead = true
}

func stepJump(s int) code.Stmt {
	return &code.Do{Call: &code.Call{Callee: stepGoto, Imm: s}}
}

// suspends reports whether the statements contain a suspending call.
func (l *stepLowerer) suspends(ss ...code.Stmt) bool {
	found := false
	code.Walk(&code.Block{Stmts: ss}, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && l.t.suspends(c) {
			found = true
		}
	})
	return found
}

func (l *stepLowerer) exprSuspends(x code.Expr) bool {
	return x != nil && l.suspends(&code.Assert{Cond: x})
}

// temp returns a new local for a value that normalization takes apart.
func (l *stepLowerer) temp() string {
	l.temps++
	return fmt.Sprintf("st%d", l.temps)
}

// norm returns the statements ss with every suspending call a statement of its own (stepLower):
// a Set of at most one place or a Do, whose call's arguments do not suspend.
func (l *stepLowerer) norm(ss []code.Stmt) []code.Stmt {
	var out []code.Stmt
	for _, s := range ss {
		out = append(out, l.normStmt(s)...)
	}
	return out
}

func (l *stepLowerer) normBlock(b *code.Block) *code.Block {
	if b == nil {
		return nil
	}
	return &code.Block{Label: b.Label, Stmts: l.norm(b.Stmts)}
}

func (l *stepLowerer) normStmt(s code.Stmt) []code.Stmt {
	switch s := s.(type) {
	case *code.Set:
		return l.normSet(s)
	case *code.Let:
		if !l.exprSuspends(s.Value) {
			return []code.Stmt{s}
		}
		if c, ok := s.Value.(*code.Call); ok && !l.argsSuspend(c) {
			return []code.Stmt{s}
		}
		pre, x := l.hoist(s.Value, true)
		return append(pre, &code.Let{Names: s.Names, Value: x})
	case *code.Do:
		if !l.exprSuspends(s.Call) || !l.argsSuspend(s.Call) {
			return []code.Stmt{s}
		}
		pre, x := l.hoist(s.Call, true)
		return append(pre, &code.Do{Call: x.(*code.Call)})
	case *code.Return:
		var pre []code.Stmt
		vals := slices.Clone(s.Values)
		for i, v := range vals {
			if l.exprSuspends(v) {
				p, x := l.hoistOperands(vals, i)
				pre = append(pre, p...)
				vals[i] = x
			}
		}
		return append(pre, &code.Return{Values: vals})
	case *code.If:
		var pre []code.Stmt
		n := &code.If{Init: s.Init, Cond: s.Cond, Then: l.normBlock(s.Then), Else: l.normBlock(s.Else)}
		if s.Init != nil && l.suspends(s.Init) {
			pre = append(pre, l.normSet(s.Init)...)
			n.Init = nil
		}
		if l.exprSuspends(n.Cond) {
			p, x := l.hoist(n.Cond, false)
			pre = append(pre, p...)
			n.Cond = x
		}
		return append(pre, n)
	case *code.Loop:
		n := &code.Loop{Label: s.Label, Init: s.Init, Cond: s.Cond, Post: s.Post, Body: l.normBlock(s.Body)}
		var pre []code.Stmt
		if s.Init != nil && l.suspends(s.Init) {
			// The initialization runs once, before the loop.
			pre = l.normSet(s.Init)
			n.Init = nil
		}
		if l.exprSuspends(n.Cond) {
			// The condition is evaluated at the top of every iteration: it becomes the first statements of the
			// body, which a continue reaches through the step.
			p, x := l.hoist(n.Cond, false)
			stop := &code.If{Cond: &code.Unary{Op: "!", X: x}, Then: &code.Block{Stmts: []code.Stmt{&code.Break{Label: n.Label}}}}
			n.Body = &code.Block{Label: n.Body.Label, Stmts: append(append(p, stop), n.Body.Stmts...)}
			n.Cond = nil
			if n.Label == "" {
				l.fail("a loop whose condition suspends has no label")
			}
		}
		return append(pre, n)
	case *code.Block:
		return []code.Stmt{l.normBlock(s)}
	case *code.Protect:
		return []code.Stmt{&code.Protect{Body: l.normBlock(s.Body), Finally: s.Finally}}
	case *code.Assert:
		if l.exprSuspends(s.Cond) {
			l.fail("an assertion suspends")
		}
	}
	return []code.Stmt{s}
}

// normSet normalizes an assignment: a suspending call assigned to more than one place, or whose
// arguments suspend, is taken apart.
func (l *stepLowerer) normSet(s *code.Set) []code.Stmt {
	if !l.suspends(s) {
		return []code.Stmt{s}
	}
	if len(s.Values) == 1 {
		if c, ok := s.Values[0].(*code.Call); ok && !l.argsSuspend(c) {
			return []code.Stmt{s}
		}
		pre, x := l.hoist(s.Values[0], true)
		return append(pre, &code.Set{Dst: s.Dst, Values: []code.Expr{x}})
	}
	// All values are evaluated before any place is assigned.
	var pre []code.Stmt
	vals := slices.Clone(s.Values)
	for i := range vals {
		p, x := l.hoistOperands(vals, i)
		pre = append(pre, p...)
		vals[i] = x
	}
	return append(pre, &code.Set{Dst: s.Dst, Values: vals})
}

// argsSuspend reports whether an argument of the call suspends.
func (l *stepLowerer) argsSuspend(c *code.Call) bool {
	return slices.ContainsFunc(c.Args, l.exprSuspends) || l.exprSuspends(c.Fn)
}

// hoistOperands takes the value xs[i] apart: the values before it are taken into temporaries first,
// so that they are read where they were read, and xs[i] is replaced by an expression that does not
// suspend.
func (l *stepLowerer) hoistOperands(xs []code.Expr, i int) ([]code.Stmt, code.Expr) {
	var pre []code.Stmt
	for j := 0; j < i; j++ {
		if !stepPure(xs[j]) {
			t := l.temp()
			pre = append(pre, &code.Let{Names: []string{t}, Value: xs[j]})
			xs[j] = &code.Local{Name: t}
		}
	}
	p, x := l.hoist(xs[i], false)
	return append(pre, p...), x
}

// hoist returns statements that evaluate x up to its suspending calls, in order, and the expression
// that stands for x after them. With top, x itself may stay a suspending call whose arguments do not
// suspend; otherwise every suspending call becomes a statement that assigns a temporary.
func (l *stepLowerer) hoist(x code.Expr, top bool) ([]code.Stmt, code.Expr) {
	if !l.exprSuspends(x) {
		return nil, x
	}
	switch e := x.(type) {
	case *code.Call:
		args := slices.Clone(e.Args)
		var pre []code.Stmt
		for i := range args {
			if l.exprSuspends(args[i]) {
				p, a := l.hoistOperands(args, i)
				pre = append(pre, p...)
				args[i] = a
			}
		}
		if l.exprSuspends(e.Fn) {
			l.fail("the function of a call suspends")
		}
		c := &code.Call{Callee: e.Callee, Args: args, Imm: e.Imm, Fn: e.Fn}
		if top || !l.t.suspends(c) {
			return pre, c
		}
		t := l.temp()
		return append(pre, &code.Let{Names: []string{t}, Value: c}), &code.Local{Name: t}
	case *code.Unary:
		pre, y := l.hoist(e.X, false)
		return pre, &code.Unary{Op: e.Op, X: y}
	case *code.Convert:
		pre, y := l.hoist(e.X, false)
		return pre, &code.Convert{To: e.To, X: y}
	case *code.Binary:
		if (e.Op == "&&" || e.Op == "||") && l.exprSuspends(e.Y) {
			// The right operand is evaluated only when the left one does not decide: a branch.
			pre, lx := l.hoist(e.X, false)
			t := l.temp()
			pre = append(pre, &code.Let{Names: []string{t}, Value: lx})
			py, y := l.hoist(e.Y, false)
			cond := code.Expr(&code.Local{Name: t})
			if e.Op == "||" {
				cond = &code.Unary{Op: "!", X: cond}
			}
			then := append(py, &code.Set{Dst: []code.Place{{Name: t}}, Values: []code.Expr{y}})
			pre = append(pre, &code.If{Cond: cond, Then: &code.Block{Stmts: then}})
			return pre, &code.Local{Name: t}
		}
		xs := []code.Expr{e.X, e.Y}
		var pre []code.Stmt
		for i := range xs {
			if l.exprSuspends(xs[i]) {
				p, y := l.hoistOperands(xs, i)
				pre = append(pre, p...)
				xs[i] = y
			}
		}
		return pre, &code.Binary{Op: e.Op, X: xs[0], Y: xs[1]}
	}
	l.fail("an expression %T suspends", x)
	return nil, x
}

// stepPure reports whether evaluating x reads no state that a suspension could change: a constant or a local.
func stepPure(x code.Expr) bool {
	switch x.(type) {
	case *code.Const, *code.Local, *code.Feature:
		return true
	}
	return false
}

// stmts lowers normalized statements into the states from the current one on.
func (l *stepLowerer) stmts(ss []code.Stmt) {
	for _, s := range ss {
		if l.dead {
			// The rest of the block is unreachable.
			return
		}
		l.stmt(s)
	}
}

func (l *stepLowerer) stmt(s code.Stmt) {
	if let, ok := s.(*code.Let); ok && !l.dead {
		l.sf.lets = append(l.sf.lets, let)
		if l.suspends(s) {
			// The resume state assigns the result.
			l.sf.hoisted[let] = true
		}
	}
	if !l.suspends(s) {
		l.emit(l.retarget(s))
		if stepJumps(s) {
			l.dead = true
		}
		return
	}
	switch s := s.(type) {
	case *code.Set:
		l.suspend(s.Values[0].(*code.Call), s.Dst)
	case *code.Let:
		dst := make([]code.Place, len(s.Names))
		for i, n := range s.Names {
			dst[i] = code.Place{Name: n}
		}
		l.suspend(s.Value.(*code.Call), dst)
	case *code.Do:
		l.suspend(s.Call, nil)
	case *code.Block:
		if s.Label == "" {
			l.stmts(s.Stmts)
			return
		}
		after := l.state(l.protected)
		l.labels[s.Label] = &stepLabel{exit: after, next: -1, protected: l.protected}
		l.stmts(s.Stmts)
		l.jumpTo(after)
		l.at(after)
	case *code.If:
		if s.Init != nil {
			l.emit(s.Init)
		}
		then := l.state(l.protected)
		join := l.state(l.protected)
		other := join
		if s.Else != nil {
			other = l.state(l.protected)
		}
		l.emit(&code.If{Cond: s.Cond, Then: &code.Block{Stmts: []code.Stmt{stepJump(then)}}, Else: &code.Block{Stmts: []code.Stmt{stepJump(other)}}})
		l.dead = true
		l.at(then)
		l.stmts(s.Then.Stmts)
		l.jumpTo(join)
		if s.Else != nil {
			l.at(other)
			l.stmts(s.Else.Stmts)
			l.jumpTo(join)
		}
		l.at(join)
	case *code.Loop:
		if s.Init != nil {
			l.emit(s.Init)
		}
		head := l.state(l.protected)
		next := head
		if s.Post != nil {
			next = l.state(l.protected)
		}
		after := l.state(l.protected)
		if s.Label != "" {
			l.labels[s.Label] = &stepLabel{exit: after, next: next, protected: l.protected}
		}
		l.jumpTo(head)
		l.at(head)
		if s.Cond != nil {
			l.emit(&code.If{Cond: &code.Unary{Op: "!", X: s.Cond}, Then: &code.Block{Stmts: []code.Stmt{stepJump(after)}}})
		}
		l.stmts(s.Body.Stmts)
		l.jumpTo(next)
		if s.Post != nil {
			l.at(next)
			l.stmt(s.Post)
			l.jumpTo(head)
		}
		l.at(after)
	case *code.Protect:
		if l.protected || l.sf.finally != nil {
			l.fail("a protected statement in a protected statement")
		}
		body := l.state(true)
		l.jumpTo(body)
		l.at(body)
		l.protected = true
		l.sf.finally = s.Finally
		l.stmts(s.Body.Stmts)
		l.protected = false
		if !l.dead {
			l.emit(&code.Block{Stmts: s.Finally.Stmts})
			l.emit(&code.Return{})
			l.dead = true
		}
	default:
		l.fail("a statement %T suspends", s)
	}
}

// stepJumps reports whether the statement s ends with a jump on every path.
func stepJumps(s code.Stmt) bool {
	switch s.(type) {
	case *code.Exit, *code.Break, *code.Continue, *code.Return:
		return true
	}
	return false
}

// suspend lowers a suspending call assigned to dst.
func (l *stepLowerer) suspend(c *code.Call, dst []code.Place) {
	if len(dst) > 2 {
		l.fail("a suspending call assigned to %d places", len(dst))
	}
	resume := l.state(l.protected)
	sp := &stepSusp{call: c, dst: dst, resume: resume}
	l.sf.susps = append(l.sf.susps, sp)
	l.sf.states[resume].resume = sp
	l.emit(&code.Do{Call: &code.Call{Callee: stepSuspend, Imm: sp}})
	l.dead = true
	l.at(resume)
}

// retarget returns the statement s, which does not suspend, with its jumps to the labels of split
// statements made jumps to their states, and the cleanup of the protected body run before those that
// leave it.
func (l *stepLowerer) retarget(s code.Stmt) code.Stmt {
	inner := map[string]bool{}
	return l.retargetIn(s, inner)
}

func (l *stepLowerer) retargetIn(s code.Stmt, inner map[string]bool) code.Stmt {
	jump := func(label string, cont bool) code.Stmt {
		if inner[label] {
			return nil
		}
		t, ok := l.labels[label]
		if !ok {
			l.fail("a jump to %s outside it", label)
			return nil
		}
		to := t.exit
		if cont {
			to = t.next
		}
		if l.protected && !t.protected {
			return &code.Block{Stmts: append(slices.Clone(l.sf.finally.Stmts), stepJump(to))}
		}
		return stepJump(to)
	}
	block := func(b *code.Block) *code.Block {
		if b == nil {
			return nil
		}
		if b.Label != "" {
			inner[b.Label] = true
		}
		out := &code.Block{Label: b.Label}
		for _, x := range b.Stmts {
			out.Stmts = append(out.Stmts, l.retargetIn(x, inner))
		}
		return out
	}
	switch s := s.(type) {
	case *code.Exit:
		if j := jump(s.Label, false); j != nil {
			return j
		}
	case *code.Break:
		if j := jump(s.Label, false); j != nil {
			return j
		}
	case *code.Continue:
		if j := jump(s.Label, true); j != nil {
			return j
		}
	case *code.Return:
		if l.protected {
			// The values are computed before the cleanup runs.
			return l.protectedReturn(s)
		}
	case *code.Block:
		return block(s)
	case *code.Loop:
		if s.Label != "" {
			inner[s.Label] = true
		}
		return &code.Loop{Label: s.Label, Init: s.Init, Cond: s.Cond, Post: s.Post, Body: block(s.Body)}
	case *code.If:
		return &code.If{Init: s.Init, Cond: s.Cond, Then: block(s.Then), Else: block(s.Else)}
	case *code.Protect:
		l.fail("a protected statement that does not suspend in a step function")
	}
	return s
}

// protectedReturn returns a return from the protected body: its values are taken into temporaries,
// the cleanup runs, and the temporaries are returned.
func (l *stepLowerer) protectedReturn(s *code.Return) code.Stmt {
	var out []code.Stmt
	vals := make([]code.Expr, len(s.Values))
	for i, v := range s.Values {
		if stepPure(v) {
			vals[i] = v
			continue
		}
		t := l.temp()
		out = append(out, &code.Let{Names: []string{t}, Value: v})
		vals[i] = &code.Local{Name: t}
	}
	out = append(out, slices.Clone(l.sf.finally.Stmts)...)
	return &code.Block{Stmts: append(out, &code.Return{Values: vals})}
}

// stepReads adds to set the locals that the statements read before a declaration of their own binds
// them, each as the local that stands for it: a local that a nested declaration binds is the
// statement's own, not one that reaches it from before.
func (l *stepLowerer) stepReads(set map[string]bool, ss ...code.Stmt) {
	l.readsIn(set, ss, map[string]bool{})
}

func (l *stepLowerer) readsIn(set map[string]bool, ss []code.Stmt, bound map[string]bool) {
	expr := func(x code.Expr, bound map[string]bool) {
		if x == nil {
			return
		}
		code.Walk(&code.Block{Stmts: []code.Stmt{&code.Assert{Cond: x}}}, nil, func(e code.Expr) {
			if v, ok := e.(*code.Local); ok && !bound[v.Name] {
				set[l.t.pair(v.Name)] = true
			}
		})
	}
	inner := func(b *code.Block, bound map[string]bool) {
		if b != nil {
			l.readsIn(set, b.Stmts, maps.Clone(bound))
		}
	}
	for _, s := range ss {
		switch s := s.(type) {
		case *code.Let:
			expr(s.Value, bound)
			for _, n := range s.Names {
				bound[n] = true
			}
		case *code.Set:
			for _, v := range s.Values {
				expr(v, bound)
			}
		case *code.Do:
			if sp, ok := s.Call.Imm.(*stepSusp); ok && s.Call.Callee == stepSuspend {
				expr(sp.call, bound)
			} else {
				expr(s.Call, bound)
			}
		case *code.Return:
			for _, v := range s.Values {
				expr(v, bound)
			}
		case *code.Assert:
			expr(s.Cond, bound)
		case *code.If:
			if s.Init != nil {
				l.readsIn(set, []code.Stmt{s.Init}, bound)
			}
			expr(s.Cond, bound)
			inner(s.Then, bound)
			inner(s.Else, bound)
		case *code.Loop:
			if s.Init != nil {
				l.readsIn(set, []code.Stmt{s.Init}, bound)
			}
			expr(s.Cond, bound)
			inner(s.Body, bound)
			if s.Post != nil {
				l.readsIn(set, []code.Stmt{s.Post}, maps.Clone(bound))
			}
		case *code.Block:
			inner(s, bound)
		case *code.Protect:
			inner(s.Body, bound)
			inner(s.Finally, bound)
		}
	}
}

// stepTargets returns the states that the jumps in the statements go to.
func stepTargets(ss ...code.Stmt) []int {
	var out []int
	code.Walk(&code.Block{Stmts: ss}, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && c.Callee == stepGoto {
			out = append(out, c.Imm.(int))
		}
	})
	return out
}

// stepKills returns the locals that the statement s assigns on every path through it: the places of
// an assignment and the names of a declaration. A statement that holds others kills nothing.
func (l *stepLowerer) stepKills(s code.Stmt) []string {
	var out []string
	switch s := s.(type) {
	case *code.Set:
		for _, d := range s.Dst {
			if !d.Reg && d.Name != "" {
				out = append(out, l.t.pair(d.Name))
			}
		}
	case *code.Let:
		for _, n := range s.Names {
			out = append(out, l.t.pair(n))
		}
	}
	return out
}

// liveness computes the locals live after each suspension (stepSusp.live), the fields of the frame and
// the tail calls. A structured item is one node with an exit for its end and one for each jump in it:
// the locals live after it are those live after any of its exits, it uses every local it reads, and it
// kills only what a plain assignment assigns. A suspension in the protected body has an edge to the
// cleanup, which an exception that unwinds the frame runs.
func (l *stepLowerer) liveness() {
	sf := l.sf
	in := make([]map[string]bool, len(sf.states))
	for i := range in {
		in[i] = map[string]bool{}
	}
	cleanup := map[string]bool{}
	if sf.finally != nil {
		l.stepReads(cleanup, sf.finally.Stmts...)
	}
	after := func(sp *stepSusp) map[string]bool {
		live := map[string]bool{}
		for n := range in[sp.resume] {
			live[n] = true
		}
		for _, d := range sp.dst {
			if !d.Reg && d.Name != "" {
				delete(live, l.t.pair(d.Name))
			}
		}
		if sf.states[sp.resume].protected {
			for n := range cleanup {
				live[n] = true
			}
		}
		return live
	}
	for changed := true; changed; {
		changed = false
		for i := len(sf.states) - 1; i >= 0; i-- {
			live := map[string]bool{}
			ss := sf.states[i].stmts
			for j := len(ss) - 1; j >= 0; j-- {
				s := ss[j]
				if d, ok := s.(*code.Do); ok && d.Call.Callee == stepSuspend {
					sp := d.Call.Imm.(*stepSusp)
					live = after(sp)
					l.stepReads(live, &code.Do{Call: sp.call})
					continue
				}
				for _, t := range stepTargets(s) {
					for n := range in[t] {
						live[n] = true
					}
				}
				for _, n := range l.stepKills(s) {
					delete(live, n)
				}
				l.stepReads(live, s)
			}
			if r := sf.states[i].resume; r != nil {
				// The resume state assigns the result first.
				for _, d := range r.dst {
					if !d.Reg && d.Name != "" {
						delete(live, l.t.pair(d.Name))
					}
				}
			}
			for n := range live {
				if !in[i][n] {
					in[i][n] = true
					changed = true
				}
			}
		}
	}
	used := map[string]bool{}
	for _, sp := range sf.susps {
		for n := range after(sp) {
			sp.live = append(sp.live, n)
			used[n] = true
		}
		slices.Sort(sp.live)
		st := sf.states[sp.resume]
		sp.tail = !st.protected && len(sp.live) == 0 && stepReturnsResult(st.stmts, sp.dst)
	}
	for _, x := range sf.f.Params {
		sf.fields = append(sf.fields, x.Name)
		delete(used, x.Name)
	}
	for _, x := range sf.f.Locals {
		if used[x.Name] {
			sf.fields = append(sf.fields, x.Name)
			delete(used, x.Name)
		}
	}
	for _, let := range sf.lets {
		for _, n := range let.Names {
			if used[n] {
				sf.fields = append(sf.fields, n)
				delete(used, n)
			}
		}
	}
	if len(used) > 0 {
		l.fail("live locals that nothing declares: %v", slices.Sorted(maps.Keys(used)))
	}
}

// stepReturnsResult reports whether the statements, the resume state of a suspension that assigned
// dst, return that result unchanged on every path, a failure included: a return of dst, or a test of
// the result whose every arm returns it or the failure.
func stepReturnsResult(ss []code.Stmt, dst []code.Place) bool {
	if len(dst) == 0 || len(ss) != 1 {
		return false
	}
	r, ok := ss[0].(*code.Return)
	if !ok || len(r.Values) != len(dst) {
		return false
	}
	for i, v := range r.Values {
		x, ok := v.(*code.Local)
		if !ok || dst[i].Reg || x.Name != dst[i].Name {
			return false
		}
	}
	return true
}
