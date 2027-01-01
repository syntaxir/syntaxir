package tval

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// checkStacks checks the use of the scratch stacks in the function f of m, the function of a rule, on every way through it:
//
//   - no mark or range is read after a cut below it, or where some way did not assign it;
//   - the parts of each list that an action makes follow each other on the stack, with no other element between;
//   - f leaves each stack at the height that it had at the entry, where it fails and where it succeeds, except that a
//     function that returns a range leaves the elements of the range above that height, and nothing else.
//
// With each function checked, a call of a rule changes a stack only by the range that it returns, which is what the
// check takes of a call. The height of a stack is known only by its order with the marks and ranges that the locals
// hold, so the check keeps that order (heights). A height whose order it does not know, such as one read from a
// register, is an error where an operation takes it.
func checkStacks(m *code.Module, f *code.Func) error {
	s := stacksOf(m, f)
	if len(s) == 0 {
		return nil
	}
	c := &stackChecker{module: m, lists: map[string]string{}, leave: map[string]stacks{}}
	for _, p := range slices.Concat(f.Params, f.Locals) {
		if p.Type.Kind == code.KMark || p.Type.Kind == code.KRange {
			c.lists[p.Name] = p.Type.Handle
		}
	}
	if a := prim.AttrsOf(f); a != nil {
		c.result = a.Result
	}
	label := f.Body.Label
	for _, st := range f.Body.Stmts {
		s = c.stmt(st, s)
	}
	c.atEntry(c.leave[label], "fails", "")
	c.atEntry(s, "succeeds", c.result)
	return errors.Join(c.errs...)
}

// stacksOf returns the stacks that f uses, at the height of the entry: those of the marks and the ranges that it
// holds, of the operations that name a list type and of the calls of the rules that return a range.
func stacksOf(m *code.Module, f *code.Func) stacks {
	s := stacks{}
	use := func(list string) { s[list] = heights{entry: 0, top: 0} }
	for _, p := range slices.Concat(f.Params, f.Locals) {
		if p.Type.Kind == code.KMark || p.Type.Kind == code.KRange {
			use(p.Type.Handle)
		}
	}
	code.Walk(f.Body, nil, func(e code.Expr) {
		c, ok := e.(*code.Call)
		if !ok {
			return
		}
		switch imm := c.Imm.(type) {
		case Type:
			if c.Callee == OpMark || c.Callee == OpPush {
				use(string(imm))
			}
		case Eval:
			for _, p := range slices.Concat(imm.Lists...) {
				use(p.List)
			}
		case prim.RuleCall:
			if list := rangeOf(m, imm); list != "" {
				use(list)
			}
		}
	})
	return s
}

// rangeOf returns the list type whose range the rule call c returns, or "" if it returns another value.
func rangeOf(m *code.Module, c prim.RuleCall) string {
	if t := m.Static(c.Static); t != nil && t.IsList() {
		return c.Static
	}
	return ""
}

// item is a height that a state orders: the start or the end of the mark or range that a local holds, the
// height at the entry of the function, or that of the stack.
type item struct {
	local string
	end   bool
}

var entry, top = item{}, item{end: true}

// heights orders the heights of one stack: the items with lower numbers are at most as high, and those
// with equal numbers are equal. The entry is the lowest and the top the highest. A local that is not in it
// holds no height that may be read.
type heights map[item]int

// stacks holds the heights of each stack by its list type; nil is the state of a point that no way reaches.
type stacks map[string]heights

func (s stacks) clone() stacks {
	if s == nil {
		return nil
	}
	out := stacks{}
	for list, h := range s {
		out[list] = maps.Clone(h)
	}
	return out
}

// grow puts elements on the stack of h: its top is above every other item.
func (h heights) grow() {
	for i, n := range h {
		if i != top && n == h[top] {
			h[top]++
			return
		}
	}
}

// cut cuts the stack of h to the height n.
func (h heights) cut(n int) {
	maps.DeleteFunc(h, func(i item, at int) bool { return i != top && at > n })
	h[top] = n
}

// meet returns the order that holds in both of x and y: an item that only one has, or that the two order
// differently, goes, and two items are equal where both say so.
func (h heights) meet(y heights) heights {
	type at struct {
		i    item
		x, y int
	}
	var all []at
	for i, n := range h {
		if m, ok := y[i]; ok {
			all = append(all, at{i, n, m})
		}
	}
	slices.SortFunc(all, func(a, b at) int {
		return cmp.Or(cmp.Compare(a.x, b.x), cmp.Compare(a.y, b.y), cmp.Compare(a.i.local, b.i.local), compareBool(a.i.end, b.i.end))
	})
	var kept []at
	for _, a := range all {
		if a.i == top || a.y <= y[top] && !slices.ContainsFunc(kept, func(b at) bool { return b.y > a.y }) {
			kept = append(kept, a)
		}
	}
	out, n := heights{}, 0
	for k, a := range kept {
		if k > 0 && (a.x != kept[k-1].x || a.y != kept[k-1].y) {
			n++
		}
		out[a.i] = n
	}
	return out
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	}
	return 1
}

// meetStacks returns the state of a point that the ways of x and y reach.
func meetStacks(x, y stacks) stacks {
	if x == nil {
		return y.clone()
	}
	if y == nil {
		return x.clone()
	}
	out := stacks{}
	for list, h := range x {
		out[list] = h.meet(y[list])
	}
	return out
}

// same reports whether x and y hold the same items in the same order.
func (s stacks) same(y stacks) bool {
	for list, h := range s {
		if !maps.Equal(h.meet(h), y[list].meet(y[list])) {
			return false
		}
	}
	return true
}

// held is the value of a mark, whose start is its end, or of a range as the heights of a state; its list
// is empty for any other value.
type held struct {
	list       string
	start, end int
}

type stackChecker struct {
	module *code.Module
	// lists holds the list types of the locals that hold marks and ranges, those that a let binds among
	// them, and result is the local of the result.
	lists  map[string]string
	result string
	// leave holds the state of the ways that leave a block or a loop by its label, and, under the label
	// with a suffix, of those that continue the loop.
	leave map[string]stacks
	errs  []error
}

const continued = "\x00continue"

func (c *stackChecker) fail(format string, args ...any) {
	if err := fmt.Errorf(format, args...); !slices.ContainsFunc(c.errs, func(e error) bool { return e.Error() == err.Error() }) {
		c.errs = append(c.errs, err)
	}
}

func (c *stackChecker) to(label string, s stacks) {
	if s != nil {
		c.leave[label] = meetStacks(c.leave[label], s)
	}
}

// atEntry checks that each stack is at its entry height in the state s in which the function ends as how
// says, with the elements of the range in result above it if that is the local of one.
func (c *stackChecker) atEntry(s stacks, how, result string) {
	for _, list := range slices.Sorted(maps.Keys(s)) {
		h := s[list]
		if c.lists[result] == list && result != "" {
			start, ok := h[item{result, false}]
			end, ok2 := h[item{result, true}]
			if !ok || !ok2 || start != h[entry] || end != h[top] {
				c.fail("where it %s, the range that it returns is not all that it leaves on the stack of %s", how, list)
			}
		} else if h[top] != h[entry] {
			c.fail("where it %s, it leaves elements on the stack of %s", how, list)
		}
	}
}

// expr evaluates e in the state s, which it changes, and returns its value.
func (c *stackChecker) expr(e code.Expr, s stacks) held {
	switch e := e.(type) {
	case *code.Local:
		list := c.lists[e.Name]
		if list == "" {
			return held{}
		}
		start, ok := s[list][item{e.Name, false}]
		end, ok2 := s[list][item{e.Name, true}]
		if !ok || !ok2 {
			c.fail("read of %s, whose elements some way has dropped or not put on the stack of %s", e.Name, list)
			return held{}
		}
		return held{list, start, end}
	case *code.Unary:
		c.expr(e.X, s)
	case *code.Convert:
		c.expr(e.X, s)
	case *code.Binary:
		c.expr(e.X, s)
		c.expr(e.Y, s)
	case *code.Call:
		args := make([]held, len(e.Args))
		for i, a := range e.Args {
			args[i] = c.expr(a, s)
		}
		return c.call(e, args, s)
	}
	return held{}
}

func (c *stackChecker) call(e *code.Call, args []held, s stacks) held {
	// known reports whether the state orders a, which e takes.
	known := func(a held) bool {
		if a.list == "" {
			c.fail("%s takes a height that the check does not know", e.Callee)
		}
		return a.list != ""
	}
	switch e.Callee {
	case OpMark:
		list := string(e.Imm.(Type))
		return held{list, s[list][top], s[list][top]}
	case OpPush:
		s[string(e.Imm.(Type))].grow()
	case OpRange:
		if a := args[1]; known(a) {
			return held{a.list, a.start, s[a.list][top]}
		}
	case OpEnd:
		if a := args[0]; known(a) {
			return held{a.list, a.end, a.end}
		}
	case OpCut:
		if a := args[1]; known(a) {
			s[a.list].cut(a.start)
		}
	case OpEval:
		return c.eval(e.Imm.(Eval), args)
	}
	if r, ok := e.Imm.(prim.RuleCall); ok && rangeOf(c.module, r) != "" {
		c.fail("a call of the rule %d, which returns a range, without a branch for its failure", r.Rule)
	}
	return held{}
}

// eval checks the parts of each list of the action e and returns the range of them all if the action gives it: that
// of its one list.
func (c *stackChecker) eval(e Eval, args []held) held {
	var out held
	for _, parts := range e.Lists {
		for k, p := range parts {
			i := slices.Index(e.Names, p.Name)
			if i < 0 || i+2 >= len(args) || args[i+2].list != p.List {
				c.fail("the part $%s is not a range on the stack of %s that the check knows", p.Name, p.List)
				return held{}
			}
			a := args[i+2]
			if k == 0 {
				out = a
			} else if a.list != out.list || a.start != out.end {
				c.fail("the elements of $%s do not follow those of the part before it on the stack of %s", p.Name, p.List)
			}
			out.end = a.end
		}
	}
	if c.lists[c.result] != e.Type || len(e.Lists) != 1 {
		return held{}
	}
	return out
}

// assign gives the local name the value v in the state s.
func (c *stackChecker) assign(name string, v held, s stacks) {
	list := c.lists[name]
	if list == "" {
		return
	}
	h := s[list]
	delete(h, item{name, false})
	delete(h, item{name, true})
	if v.list != list {
		return // a read of it is an error
	}
	h[item{name, false}], h[item{name, true}] = v.start, v.end
}

func (c *stackChecker) set(st *code.Set, s stacks) stacks {
	if st == nil || s == nil {
		return s
	}
	vals := make([]held, len(st.Values))
	for i, v := range st.Values {
		vals[i] = c.expr(v, s)
	}
	for i, d := range st.Dst {
		if !d.Reg {
			v := held{}
			if len(st.Values) == len(st.Dst) {
				v = vals[i]
			}
			c.assign(d.Name, v, s)
		}
	}
	return s
}

// called returns the rule call of st and the state where it succeeded, if the call returns a range and st
// is the branch for its failure: if r, ok = call; !ok { ... }. The elements are on the stack whether a local takes the
// range or none does.
func (c *stackChecker) called(st *code.If, s stacks) (stacks, bool) {
	if st.Init == nil || len(st.Init.Values) != 1 || len(st.Init.Dst) != 2 {
		return nil, false
	}
	call, ok := st.Init.Values[0].(*code.Call)
	if !ok || call.Callee != prim.OpCallRule {
		return nil, false
	}
	list := rangeOf(c.module, call.Imm.(prim.RuleCall))
	not, ok := st.Cond.(*code.Unary)
	if list == "" || !ok || not.Op != "!" {
		return nil, false
	}
	if v, ok := not.X.(*code.Local); !ok || v.Name != st.Init.Dst[1].Name || st.Init.Dst[1].Reg {
		return nil, false
	}
	s = s.clone()
	h := s[list]
	if d := st.Init.Dst[0]; d.Reg || c.lists[d.Name] != list {
		h.grow()
		return s, true
	}
	name := st.Init.Dst[0].Name
	delete(h, item{name, false})
	delete(h, item{name, true})
	h[item{name, false}] = h[top]
	h.grow()
	h[item{name, true}] = h[top]
	return s, true
}

func (c *stackChecker) block(b *code.Block, s stacks) stacks {
	if b == nil {
		return s
	}
	var outer stacks
	if b.Label != "" {
		outer = c.leave[b.Label]
		delete(c.leave, b.Label)
	}
	for _, st := range b.Stmts {
		s = c.stmt(st, s)
	}
	if b.Label != "" {
		s = meetStacks(s, c.leave[b.Label])
		delete(c.leave, b.Label)
		c.to(b.Label, outer)
	}
	return s
}

func (c *stackChecker) stmt(st code.Stmt, s stacks) stacks {
	if s == nil {
		return nil
	}
	switch st := st.(type) {
	case *code.Block:
		return c.block(st, s)
	case *code.Loop:
		return c.loop(st, s)
	case *code.If:
		if after, ok := c.called(st, s); ok {
			c.assign(st.Init.Dst[0].Name, held{}, s)
			return meetStacks(c.block(st.Then, s), c.block(st.Else, after))
		}
		s = c.set(st.Init, s)
		c.expr(st.Cond, s)
		return meetStacks(c.block(st.Then, s.clone()), c.block(st.Else, s))
	case *code.Set:
		return c.set(st, s)
	case *code.Let:
		v := c.expr(st.Value, s)
		for _, name := range st.Names { // an operation that gives a mark or a range has no other result
			c.lists[name] = v.list
			c.assign(name, v, s)
		}
	case *code.Do:
		c.expr(st.Call, s)
	case *code.Assert:
		c.expr(st.Cond, s)
	case *code.Return:
		c.fail("a return within the function of a rule that uses scratch stacks")
		return nil
	case *code.Exit:
		c.to(st.Label, s)
		return nil
	case *code.Break:
		c.to(st.Label, s)
		return nil
	case *code.Continue:
		c.to(st.Label+continued, s)
		return nil
	case *code.Protect:
		c.fail("a protected body in a function that uses scratch stacks")
		return nil
	}
	return s
}

// loop returns the state after the loop st, entered in the state s. Each round of the search for the state
// at its head drops an item or an equality of two, so it ends.
func (c *stackChecker) loop(st *code.Loop, s stacks) stacks {
	head := c.set(st.Init, s)
	errs := c.errs
	for {
		c.errs = slices.Clip(errs) // those of the last round, whose state holds on every way, are all
		delete(c.leave, st.Label)
		delete(c.leave, st.Label+continued)
		end := head.clone()
		if st.Cond != nil {
			c.expr(st.Cond, end)
		}
		end = meetStacks(c.block(st.Body, end), c.leave[st.Label+continued])
		end = c.set(st.Post, end)
		next := meetStacks(head, end)
		if next.same(head) {
			break
		}
		head = next
	}
	after := c.leave[st.Label]
	delete(c.leave, st.Label)
	delete(c.leave, st.Label+continued)
	if st.Cond != nil {
		after = meetStacks(after, head)
	}
	return after
}
