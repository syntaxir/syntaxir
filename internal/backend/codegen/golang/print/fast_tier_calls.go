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
// The call must be the only one, so that the body is printed once. Its outcome is where the control goes, so the
// call must be a test of a failure that leaves the statement list, whose end can go on with what the caller does
// then, or have one outcome (singleOutcomes), and nothing else may use the outcome. inlineConditions lists the
// other conditions. No rule is printed in itself: a rule on a cycle of calls in which each is the only call of its
// rule is reached from no rule outside the cycle, and so the start rule, which keeps its function, is on it.

// inlineConditions are the conditions under which a rule that is called keeps its function, each on by default. The
// variable is a test hook: without a condition the fast tier has other functions (TestFastInlinedCalls).
//   - only: several calls call the rule. The code would grow with each of them.
//   - start: the entry calls the start rule too. One call of it in the rules does not make it a memoized rule if a
//     rule on the way back to it has several calls.
//   - step: a step rule takes the result of the growth. A leader does too, and counts as a memoized rule (memoizes).
//   - scan: the first byte answers most calls of a scan rule (scanCall), and its loop stays out of the caller.
//   - use: something else than the test of the call reads the local of the outcome. The uses are counted by the name
//     of the local, which the reads of characters share, so this also keeps rules whose own outcome nothing else
//     reads.
//
// The memoized rules are the sixth. A memoized rule keeps its function, whose memo door returns from it. The parse
// memoizes rules with several references, of which only one call may be left here, where no path reaches the others.
// Without that condition the units differ, so it is one of the fastLowerings (inlineMemo).
var inlineConditions = map[string]bool{"only": true, "start": true, "step": true, "scan": true, "use": true}

// inlineCalls records for each of the functions funcs of the rules order the calls that are printed in place,
// which it rewrites to use no local for the outcome, and returns the rules that so have no function of their own.
// start is the start rule, and scans holds the scan rules, whose calls are answered at the first byte.
// known holds the outcomes of the rules.
func (g *Generator) inlineCalls(start int, order []int, funcs map[int]*fastFn, scans map[int]prim.ClassID, known map[int]outcomes) map[int]bool {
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
		inline := func(st code.Stmt) {
			set, ok := st.(*code.Set)
			test, isIf := st.(*code.If)
			if isIf && test.Init != nil && test.Else == nil && leaves(test.Then) {
				set, ok = test.Init, true
			}
			if !ok || len(set.Values) != 1 || len(set.Dst) != 2 {
				return
			}
			c, ok := set.Values[0].(*code.Call)
			if !ok || c.Callee != prim.OpCallRule {
				return
			}
			k, matched := target(c), set.Dst[1]
			callee := funcs[k]
			_, scan := scans[k]
			if calls[k] != 1 && inlineConditions["only"] || k == start && inlineConditions["start"] ||
				callee.step && inlineConditions["step"] || scan && inlineConditions["scan"] ||
				memoizes(g.RuleOf(k)) && fastLowerings["inlineMemo"] ||
				(matched.Reg || uses[matched.Name] != 0) && inlineConditions["use"] {
				return
			}
			if isIf {
				if !isLocal(negated(test.Cond), matched.Name) {
					return
				}
				test.Cond = &code.Const{Type: code.TBool, Value: false}
			} else if o := known[k]; o.matches && o.fails {
				return
			}
			set.Dst[1] = code.Place{}
			fn.inlined[c] = callee
			inside[k] = true
		}
		code.EachList(fn.l.Func.Body, func(list []code.Stmt) []code.Stmt {
			for _, st := range list {
				inline(st)
			}
			return list
		})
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
	g.fastThreshold(r, fn, x)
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
