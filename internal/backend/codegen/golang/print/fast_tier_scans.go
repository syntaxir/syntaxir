package print

import (
	"fmt"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// Calls of scan rules in the fast tier.
//
// A scan rule only takes the longest run of the characters of one class, such as the whitespace
// between the tokens of a grammar, and an empty run matches too, so its call never fails. Most calls of
// such a rule find no member. An ASCII character that is no member decides that at the call: the call
// counts its unit, the loop checks the counter once and ends at its first character, and nothing else
// happens, because a walk that is shorter than the hot span leaves nothing in the records of its scan
// site (prim.ScanHotSpan). The caller therefore looks at the first byte, and enters the rule only if the
// byte is a member or begins a character past ASCII, whose class only the decoded character decides, or if
// the input ends there.
//
// This holds for a rule whose call has no other event: one that is not memoized, is on no cycle of
// calls, which would check the counter and count its nesting, and takes no part in a growth.

// scanRule returns the class of the characters that r takes if r is a scan rule, by the rewritten
// function fn of its body.
func scanRule(r *common.Rule, fn *fastFn) (class prim.ClassID, ok bool) {
	if memoizes(r) || r.Rec || fn.leader || fn.step {
		return class, false
	}
	var list []code.Stmt
	var flat func(b *code.Block) bool
	flat = func(b *code.Block) bool {
		for _, st := range b.Stmts {
			if s, ok := st.(*code.Block); ok {
				if s.Label != "" || !flat(s) {
					return false
				}
				continue
			}
			if doOf(st, prim.OpExpect, "") {
				continue // the fast tier keeps no expectations
			}
			list = append(list, st)
		}
		return true
	}
	if !flat(fn.l.Func.Body) {
		return class, false
	}
	zero := map[string]bool{} // the locals that are 0 where the loop starts
	i := 0
	for ; i < len(list); i++ {
		s, isSet := list[i].(*code.Set)
		if !isSet {
			break
		}
		if !copies(s) || len(s.Dst) != len(s.Values) {
			return class, false
		}
		for j, d := range s.Dst {
			if d.Reg {
				return class, false
			}
			zero[d.Name] = isInt(s.Values[j], 0)
		}
	}
	if i == len(list) {
		return class, false
	}
	loop, isLoop := list[i].(*code.Loop)
	if !isLoop {
		return class, false
	}
	count, class, ok := classLoop(loop)
	if !ok || count != "" && !zero[count] {
		return class, false
	}
	switch rest := list[i+1:]; {
	case len(rest) == 0 && count == "":
		return class, true
	case len(rest) == 1 && count != "":
		return class, endsHot(rest[0], count)
	}
	return class, false
}

// classLoop returns the class whose members the loop s takes, if s is a scan loop: a check of the counter
// (only with logical units), the peek, the test of the class, the advance and, in a scan site, the count
// of the characters, whose local it returns, with the test that reaches the hot span.
func classLoop(s *code.Loop) (count string, class prim.ClassID, ok bool) {
	if s.Init != nil || s.Cond != nil || s.Post != nil || s.Body == nil {
		return "", class, false
	}
	body := s.Body.Stmts
	if len(body) > 0 && doOf(body[0], prim.OpStep, "") {
		body = body[1:]
	}
	if len(body) != 3 && len(body) != 5 {
		return "", class, false
	}
	peek, ok := body[0].(*code.Set)
	if !ok || len(peek.Values) != 1 || len(peek.Dst) != 3 {
		return "", class, false
	}
	if c, ok := peek.Values[0].(*code.Call); !ok || c.Callee != prim.OpPeek {
		return "", class, false
	}
	ch, size, some := peek.Dst[0].Name, peek.Dst[1].Name, peek.Dst[2].Name
	test, ok := body[1].(*code.If)
	if !ok || test.Init != nil || test.Else != nil || !doOf(body[2], prim.OpAdvance, size) {
		return "", class, false
	}
	end := test.Then.Stmts
	if len(end) == 2 && doOf(end[0], prim.OpExpect, "") {
		end = end[1:]
	}
	if len(end) != 1 {
		return "", class, false
	}
	if b, ok := end[0].(*code.Break); !ok || b.Label != s.Label {
		return "", class, false
	}
	or, ok := test.Cond.(*code.Binary)
	if !ok || or.Op != "||" || !isLocal(negated(or.X), some) {
		return "", class, false
	}
	in, ok := negated(or.Y).(*code.Call)
	if !ok || in.Callee != prim.OpInClass || !isLocal(in.Args[0], ch) {
		return "", class, false
	}
	class = in.Imm.(prim.ClassID)
	if len(body) == 3 {
		return "", class, true
	}
	count, ok = increment(body[3])
	reach, isIf := body[4].(*code.If)
	if !ok || !isIf || reach.Init != nil || reach.Else != nil {
		return "", class, false
	}
	at, ok := reach.Cond.(*code.Binary)
	return count, class, ok && at.Op == "==" && isLocal(at.X, count) && isInt(at.Y, prim.ScanHotSpan)
}

// endsHot reports whether st does nothing after a walk of count characters that is shorter than the hot
// span: the end of the walk of a scan site.
func endsHot(st code.Stmt, count string) bool {
	s, ok := st.(*code.If)
	if !ok || s.Init != nil || s.Else != nil || len(s.Then.Stmts) != 1 || !doOf(s.Then.Stmts[0], prim.OpScanEnd, "") {
		return false
	}
	c, ok := s.Cond.(*code.Binary)
	return ok && (c.Op == "<" && isInt(c.X, prim.ScanHotSpan-1) && isLocal(c.Y, count) ||
		c.Op == ">=" && isLocal(c.X, count) && isInt(c.Y, prim.ScanHotSpan))
}

// doOf reports whether st is a call of the operation op, on the local arg if that is not empty.
func doOf(st code.Stmt, op, arg string) bool {
	s, ok := st.(*code.Do)
	return ok && s.Call.Callee == op && (arg == "" || isLocal(s.Call.Args[0], arg))
}

// negated returns the operand of the negation x, or nil.
func negated(x code.Expr) code.Expr {
	if u, ok := x.(*code.Unary); ok && u.Op == "!" {
		return u.X
	}
	return nil
}

// isLocal reports whether x is the local name, and isInt whether it is the constant v.
func isLocal(x code.Expr, name string) bool {
	l, ok := x.(*code.Local)
	return ok && l.Name == name
}

func isInt(x code.Expr, v int64) bool {
	c, ok := x.(*code.Const)
	if !ok {
		return false
	}
	n, ok := c.Value.(int64)
	return ok && n == v
}

// increment returns the local that the statement st adds 1 to.
func increment(st code.Stmt) (string, bool) {
	s, ok := st.(*code.Set)
	if !ok || len(s.Dst) != 1 || len(s.Values) != 1 || s.Dst[0].Reg {
		return "", false
	}
	b, ok := s.Values[0].(*code.Binary)
	return s.Dst[0].Name, ok && b.Op == "+" && isLocal(b.X, s.Dst[0].Name) && isInt(b.Y, 1)
}

// copies reports whether s only assigns registers, locals and constants.
func copies(s *code.Set) bool {
	for _, x := range s.Values {
		switch x.(type) {
		case *code.Reg, *code.Local, *code.Const:
		default:
			return false
		}
	}
	return true
}

// scanCalls makes each call of a scan rule in the function f a statement of its own, which the printer
// answers at the first byte (scanCall), and leaves out what f does where the call fails, since it never
// does. That can leave statements that no path reaches, such as the alternatives after a call that is one by
// itself; dropUnreachable leaves them out too.
func scanCalls(f *code.Func, scan func(*code.Call) bool) {
	code.EachList(f.Body, func(list []code.Stmt) []code.Stmt {
		var out []code.Stmt
		for _, st := range list {
			s, ok := st.(*code.If)
			if !ok || s.Init == nil || len(s.Init.Values) != 1 || len(s.Init.Dst) != 2 {
				out = append(out, st)
				continue
			}
			if c, ok := s.Init.Values[0].(*code.Call); !ok || !scan(c) {
				out = append(out, st)
				continue
			}
			out = append(out, s.Init)
			matched := s.Init.Dst[1]
			if s.Else == nil && !matched.Reg && isLocal(negated(s.Cond), matched.Name) {
				continue
			}
			s.Init = nil
			out = append(out, s)
		}
		return out
	})
}

// dropUnreachable leaves out the statements of the function f that no path reaches, by the reachability of
// the printers (exec_print.go): those after a jump up to the end of its block, and after a block whose end
// is not reached and that no jump which is reached leaves. The printer prints none of them, but a function
// that holds one also has the locals that only it reads, which Go refuses, and calls that no path makes.
func dropUnreachable(f *code.Func) {
	left := map[string]bool{} // the blocks that a jump which is reached leaves
	var block func(b *code.Block) bool
	// stmt reports whether the point after the statement st, which is reached, is reached.
	stmt := func(st code.Stmt) bool {
		switch s := st.(type) {
		case *code.Block:
			return block(s)
		case *code.Loop:
			block(s.Body)
		case *code.If:
			block(s.Then)
			if s.Else != nil {
				block(s.Else)
			}
		case *code.Protect:
			end := block(s.Body)
			block(s.Finally)
			return end
		case *code.Exit:
			left[s.Label] = true
			return false
		case *code.Break, *code.Continue, *code.Return:
			return false
		}
		return true
	}
	block = func(b *code.Block) bool {
		for i, st := range b.Stmts {
			if !stmt(st) {
				b.Stmts = b.Stmts[:i+1]
				return b.Label != "" && left[b.Label]
			}
		}
		return true
	}
	block(f.Body)
}

// scanOf returns the rule that c calls and the class of its characters, if it is one of the scan rules
// scans, whose calls are answered at the first byte.
func (g *Generator) scanOf(c *code.Call, scans map[int]prim.ClassID) (*common.Rule, prim.ClassID, bool) {
	if c.Callee != prim.OpCallRule {
		return nil, 0, false
	}
	r := g.RuleOf(c.Imm.(prim.RuleCall).Rule)
	class, ok := scans[r.ID]
	return r, class, ok
}

// scanCall returns the statements of the call c of the scan rule r, which assign its end and its outcome
// to dst: the test of the first byte, the call, and the events of the call that ends at that byte, its
// unit and the check at the start of the loop.
func (fp *fastPrinter) scanCall(c *code.Call, r *common.Rule, class prim.ClassID, dst []string) string {
	empty := ""
	if dst[1] != "_" {
		empty = dst[1] + " = true\n"
	}
	empty += fp.g.fastUnit(r, "emptyUnit", "poll")
	if fp.g.Logical && fastLowerings["emptyPoll"] {
		empty += logicalPoll + "\n"
	}
	if empty != "" {
		empty = " else {\n" + empty + "}"
	}
	return fmt.Sprintf("if pos >= len(src) || %s[src[pos]] != 0 {\n%s = %s\n}%s", fp.g.enterTable(grammarClass(fp.exact.class(class))), strings.Join(dst, ", "), fp.op(c, nil), empty)
}

// enterTable returns the name of the package constant that holds, for each byte, whether a scan of the
// class e that starts there is entered: 0 if the byte is an ASCII character that is no member, 1 if it is a
// member, and 2 if it is past ASCII, declaring it on first use.
func (g *Generator) enterTable(e *ast.CharClass) string {
	bits, _ := classBits(e)
	key := fmt.Sprintf("enter%x", bits)
	if g.varNames == nil {
		g.varNames = map[string]string{}
	}
	if name := g.varNames[key]; name != "" {
		return name
	}
	name := g.Name("enter")
	g.varNames[key] = name
	var b strings.Builder
	for c := range 256 {
		v := byte('1')
		switch {
		case c >= 128 && fastLowerings["emptyWide"]:
			v = '2'
		case c >= 128 || bits[c>>6]>>(c&63)&1 == 0:
			v = '0'
		}
		b.WriteString(`\00` + string(v))
	}
	fmt.Fprintf(&g.Vars, "// %[1]s holds, for each byte, 1 if it is a member of a class, 2 if it is past ASCII and 0 if it is neither.\nconst %[1]s = \"%[2]s\"\n", name, b.String())
	return name
}

// leavesOutASCII reports whether an ASCII character is no member of the class e.
func leavesOutASCII(e *ast.CharClass) bool {
	bits, _ := classBits(e)
	return bits != [2]uint64{^uint64(0), ^uint64(0)}
}
