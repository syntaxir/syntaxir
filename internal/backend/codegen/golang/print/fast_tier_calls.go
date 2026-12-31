package print

import (
	"fmt"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// Rules that the fast tier prints in their caller.
//
// A rule that one call of the fast tier's functions calls is printed in place of the call: the events of the
// call, the body with locals of its own, which are zero at each start as those of a function are, and at each
// end of the body the end of the call. The events are the same statements in the same order as in a function of
// the rule, so the counter, the nesting count and the position are the same at each of them. The code does not
// grow, since the rule has no function of its own beside it.
//
// The call must be the only one, so that the body is printed once, and it must be a test of a failure that leaves
// the statement list, so that the end of a failure can go on with what the caller does then. The outcome of the
// call is then where the control goes, and nothing else may use it. A memoized rule keeps its function, whose
// memo door returns from it; the parse memoizes only rules with several references, so this leaves out next to
// none. A left-recursion leader and its step rules keep their functions, which take the result of the growth. The start rule keeps its function, which the entry calls. No rule is printed in itself: a
// rule on a cycle of calls in which each is the only call of its rule is reached from no rule outside the cycle,
// and so not from the start rule either.

// inlineCalls records for each of the functions funcs of the rules order the calls that are printed in place,
// which it rewrites to use no local for the outcome, and returns the rules that so have no function of their own.
// start is the start rule, and scans holds the scan rules, whose calls are answered at the first byte.
func (g *Generator) inlineCalls(start int, order []int, funcs map[int]*fastFn, scans map[int]prim.ClassID) map[int]bool {
	inside := map[int]bool{}
	if !fastLowerings["growBase"] {
		return inside // a mutant whose growth takes the function of each rule that it calls
	}
	target := func(c *code.Call) int { return g.RuleOf(c.Imm.(prim.RuleCall).Rule).ID }
	calls := map[int]int{}
	for _, id := range order {
		code.Walk(funcs[id].l.Func.Body, nil, func(e code.Expr) {
			if c, ok := e.(*code.Call); ok && c.Callee == prim.OpCallRule {
				calls[target(c)]++
			}
		})
	}
	for _, id := range order {
		fn := funcs[id]
		fn.inlined = map[*code.Call]*fastFn{}
		uses := map[string]int{} // the uses of each local that are not the test right after an assignment
		code.Walk(fn.l.Func.Body, nil, func(e code.Expr) {
			if l, ok := e.(*code.Local); ok {
				uses[l.Name]++
			}
		})
		code.EachList(fn.l.Func.Body, func(list []code.Stmt) []code.Stmt {
			for i := range list {
				testedAfter(list[i:], func(name string) { uses[name]-- })
			}
			return list
		})
		code.Walk(fn.l.Func.Body, func(st code.Stmt) {
			s, ok := st.(*code.If)
			if !ok || s.Init == nil || s.Else != nil || len(s.Init.Values) != 1 || len(s.Init.Dst) != 2 || !leaves(s.Then) {
				return
			}
			c, ok := s.Init.Values[0].(*code.Call)
			if !ok || c.Callee != prim.OpCallRule {
				return
			}
			k, matched := target(c), s.Init.Dst[1]
			callee := funcs[k]
			if _, scan := scans[k]; scan || k == start || calls[k] != 1 || callee.leader || callee.step || memoizes(g.RuleOf(k)) {
				return
			}
			if matched.Reg || !isLocal(negated(s.Cond), matched.Name) || uses[matched.Name] != 0 {
				return
			}
			s.Init.Dst[1] = code.Place{}
			s.Cond = &code.Const{Type: code.TBool, Value: false}
			fn.inlined[c] = callee
			inside[k] = true
		}, nil)
	}
	return inside
}

// inlineCall is the Target.Inline of the fast tier: the statements of the rule that the call c calls, if it is
// printed in place of the call.
func (fp *fastPrinter) inlineCall(c *code.Call, label func(string) string) (text, done string, fails, ok bool) {
	fn := fp.inlined[c]
	if fn == nil {
		return "", "", false, false
	}
	g := fp.g
	r := g.RuleOf(c.Imm.(prim.RuleCall).Rule)
	cur := g.Cur
	g.Cur = r
	defer func() { g.Cur = cur }()
	x := &fastExits{r: r, begin: freshLocal(fn.l.Func, "begin"), inline: true, done: label("matched")}
	body := g.fastPrinter(fn, fp.steps, fp.scans).function(fn, x, label)
	enter := ""
	if fastLowerings["nesting"] {
		enter = enterRec(r)
	}
	text = fmt.Sprintf("{ // %s\n%s%s%s}\n", r.Name, g.fastUnit(r, "inlineUnit", "inlinePoll"), enter, body)
	fp.texts = append(fp.texts, text)
	if x.jumps > 0 {
		done = x.done
	}
	return text, done, x.fails, true
}
