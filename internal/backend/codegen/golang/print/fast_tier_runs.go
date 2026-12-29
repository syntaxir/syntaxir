package print

import (
	"fmt"
	"strings"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// Repetitions of the fast tier of Parse, in two forms that do the work of the general loop with less state.
//
// Byte runs. An iteration of a scan loop checks the counter, reads a character, tests its class, counts its units and
// its continuation bytes, and counts the characters of the walk. In a stretch of ASCII members of the class nothing of
// that but the test depends on the character, so each iteration of the loop first takes such a stretch with one
// look at a byte table a character, and adds its length once. The rest of the iteration is unchanged: it checks the
// counter, reads the character that ended the stretch and makes the tests of the walk's length. A stretch therefore
// ends one character before the hot span of a scan site (prim.ScanHotSpan), so that the iteration that reaches it is an
// ordinary one. It also ends where the counter passes its next check, so that each check is made at the same count of
// units, which the error of a limit reports.
//
// Repetitions that match nothing. A run site whose first item is a literal is entered only if the literal is
// there or the site is hot. Otherwise its walk is the check of the counter and the failure of its first iteration,
// which leaves nothing behind: the walk is empty, and one shorter than RunHotSpan tells the site nothing. A walk of
// a hot site reads and makes records, so it keeps the general form.

// countedScan reports the counter of the scan loop s and the class whose members it takes, if s is a scan loop
// of the fast tier (classLoop) that checks the counter. The counter of a loop that has none is empty.
func countedScan(s *code.Loop) (count string, class prim.ClassID, ok bool) {
	if s.Body == nil || len(s.Body.Stmts) == 0 || !doOf(s.Body.Stmts[0], prim.OpStep, "") {
		return "", class, false
	}
	return classLoop(s)
}

// run returns the statements that take the stretch of ASCII members before an iteration of the scan loop s, or
// nothing if s is no such loop or its class has no ASCII member.
func (np *fastNodePrinter) run(s *code.Loop) string {
	count, id, ok := countedScan(s)
	if !ok {
		return ""
	}
	class := grammarClass(np.exact.class(id))
	if bits, _ := classBits(class); bits == ([2]uint64{}) {
		return ""
	}
	table := np.g.byteTable(class)
	var b strings.Builder
	fmt.Fprintf(&b, "if pos < len(src) && %s[src[pos]] != 0 {\nroom := len(src) - pos\n", table)
	if count != "" && fastNodeLowerings["runSpan"] {
		fmt.Fprintf(&b, "if %[1]s < %[2]d {\nroom = min(room, %[3]d-%[1]s)\n}\n", count, prim.ScanHotSpan, prim.ScanHotSpan-1)
	}
	if fastNodeLowerings["runCheck"] {
		b.WriteString("if left := p.UnitsCheck - min(p.Units, p.UnitsCheck); left < uint64(room) {\nroom = int(left)\n}\n")
	}
	fmt.Fprintf(&b, "run, stretch := 0, src[pos:pos+room]\nfor run < len(stretch) && %s[stretch[run]] != 0 {\nrun++\n}\npos += run\n", table)
	if fastNodeLowerings["runUnits"] {
		b.WriteString("p.Units += uint64(run)\n")
	}
	if count != "" {
		fmt.Fprintf(&b, "%s += run\n", count)
	}
	b.WriteString("}\n")
	return b.String()
}

// byteTable returns the name of the package constant that holds, for each byte, whether it is an ASCII member of
// the class e, declaring it on first use.
func (g *Generator) byteTable(e *ast.CharClass) string {
	bits, _ := classBits(e)
	key := fmt.Sprintf("bytes%x", bits)
	if g.varNames == nil {
		g.varNames = map[string]string{}
	}
	if name := g.varNames[key]; name != "" {
		return name
	}
	name := g.Name("run")
	g.varNames[key] = name
	var b strings.Builder
	for c := range 256 {
		v := byte('0')
		if c < 128 && bits[c>>6]>>(c&63)&1 != 0 {
			v = '1'
		}
		b.WriteString(`\00` + string(v))
	}
	fmt.Fprintf(&g.Vars, "const %s = \"%s\"\n", name, b.String())
	return name
}

// emptyRuns enters each run site whose first item is a literal only if the literal is there or the site is hot, and
// otherwise makes the check of the counter alone.
func (n *fastNode) emptyRuns() {
	code.EachList(n.f.Body, func(list []code.Stmt) []code.Stmt {
		var out []code.Stmt
		for i := 0; i < len(list); i++ {
			if w, n := emptyRun(list[i:]); n > 0 {
				out = append(out, w...)
				i += n - 1
				continue
			}
			out = append(out, list[i])
		}
		return out
	})
}

// emptyRun returns the statements that replace the walk of a run site that list begins with, and the number of the
// statements that they replace, or 0 if list begins with no such walk or its first item is no literal. The walk is the
// test whether the site is hot, the start of a hot walk, assignments of the loop's variables, the loop and the end of
// the walk.
func emptyRun(list []code.Stmt) ([]code.Stmt, int) {
	set, ok := list[0].(*code.Set)
	if !ok || len(set.Dst) != 1 || len(set.Values) != 1 {
		return nil, 0
	}
	hot, ok := set.Values[0].(*code.Call)
	if !ok || hot.Callee != prim.OpRunHot {
		return nil, 0
	}
	at := 2
	for at < len(list) {
		if s, ok := list[at].(*code.Set); !ok || !copies(s) {
			break
		}
		at++
	}
	if at+1 >= len(list) {
		return nil, 0
	}
	name, walk := set.Dst[0].Name, list[:at+2]
	begin, end := onLocal(walk[1], name), onLocal(walk[at+1], name)
	loop, ok := walk[at].(*code.Loop)
	if begin == nil || end == nil || !ok || len(begin.Then.Stmts) != 1 {
		return nil, 0
	}
	if do, ok := begin.Then.Stmts[0].(*code.Do); !ok || do.Call.Callee != prim.OpRunBegin || do.Call.Imm.(prim.RunWalk).Build {
		return nil, 0 // the walk makes a list
	}
	lit, before := firstLiteral(loop, name)
	if lit == nil {
		return nil, 0
	}
	var enter code.Expr = lit
	if fastNodeLowerings["runEmpty"] {
		enter = code.Bin("||", lit, &code.Call{Callee: hot.Callee, Imm: hot.Imm})
	}
	// The variables get their values either way.
	out := append([]code.Stmt(nil), walk[2:at]...)
	enters := append([]code.Stmt{walk[0], walk[1]}, walk[at:]...)
	return append(out, &code.If{Cond: enter, Then: &code.Block{Stmts: enters}, Else: &code.Block{Stmts: before}}), len(walk)
}

// onLocal returns st if it is a condition on the local name.
func onLocal(st code.Stmt, name string) *code.If {
	s, ok := st.(*code.If)
	if !ok || s.Init != nil || !isLocal(s.Cond, name) {
		return nil
	}
	return s
}

// firstLiteral returns a copy of the test of the literal that each iteration of the loop of a run site begins with, and
// what an iteration does before it, the check of the counter and assignments; or nil if the loop begins with something
// else, or does more when the literal is not there than to restore the state of its start and end.
func firstLiteral(loop *code.Loop, hot string) (lit *code.Call, before []code.Stmt) {
	if loop.Init != nil || loop.Cond != nil || loop.Post != nil {
		return nil, nil
	}
	var body *code.Block
	steps := 0
	list := loop.Body.Stmts
	for len(list) > 0 && body == nil {
		switch s := list[0].(type) {
		case *code.If:
			if onLocal(s, hot) == nil || s.Else != nil {
				return nil, nil
			}
		case *code.Do:
			if s.Call.Callee != prim.OpStep {
				return nil, nil
			}
			steps++
			before = append(before, s)
		case *code.Set:
			if !copies(s) {
				return nil, nil
			}
			before = append(before, s)
		case *code.Block:
			body = s
		default:
			return nil, nil
		}
		list = list[1:]
	}
	if body == nil || body.Label == "" || steps != 1 || len(list) == 0 {
		return nil, nil
	}
	for i, st := range list {
		if i == len(list)-1 {
			if b, ok := st.(*code.Break); !ok || b.Label != loop.Label {
				return nil, nil
			}
		} else if s, ok := st.(*code.Set); !ok || !copies(s) {
			return nil, nil
		}
	}
	first := body.Stmts
	for len(first) > 0 {
		if s, ok := first[0].(*code.Set); ok && copies(s) {
			before = append(before, s)
			first = first[1:]
			continue
		}
		b, ok := first[0].(*code.Block)
		if !ok || b.Label != "" {
			break
		}
		first = b.Stmts
	}
	if len(first) == 0 {
		return nil, nil
	}
	test, ok := first[0].(*code.If)
	if !ok || test.Init != nil || !exits(test.Else, body.Label) {
		return nil, nil
	}
	has, ok := test.Cond.(*code.Call)
	if !ok || has.Callee != prim.OpHasLit {
		return nil, nil
	}
	return &code.Call{Callee: has.Callee, Imm: has.Imm}, before
}

// exits reports whether the first thing that b does is to leave the block label, which makes the rest of b dead.
func exits(b *code.Block, label string) bool {
	if b == nil || len(b.Stmts) == 0 {
		return false
	}
	switch s := b.Stmts[0].(type) {
	case *code.Block:
		return s.Label != label && exits(s, label)
	case *code.Exit:
		return s.Label == label
	}
	return false
}
