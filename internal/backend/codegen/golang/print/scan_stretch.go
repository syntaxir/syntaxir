package print

import (
	"strings"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/flow"
)

// A scan loop reads one character at a time with the peek and stops at the first character that
// its test ends the loop on (a class). Its ASCII stretch is the run of ASCII bytes in place that the
// test does not end: a loop in place of the reads, which does the same statements, with the
// character the byte, and without a call per character. The loop that follows it reads the
// character that ends the run, the end of the input, or a non-ASCII character, as before, so the
// stretch needs no other case.
//
// A scan loop of a parse that counts logical units checks the counter at each iteration, counts a
// unit for each character, and at a scan site stops at the hot span for the records of the site. Its
// stretch is a call of the library (Parser.ClassRun, Parser.SiteRun), which takes the characters of the
// class up to the next iteration that would check the counter or reach the hot span, so the
// characters, the units, the checks and the records are those of the loop (countedLoop).

// scanShape is the shape of a scan loop that its stretch replaces: the peek of the character (the
// places it sets), the condition that ends the loop on a character (the test, without the end of
// the input), and the statements of an iteration after the test.
type scanShape struct {
	peek *code.Set
	stop code.Expr
	rest []code.Stmt
}

// scanLoop reports whether s has the shape of a scan loop: no init, condition or post statement;
// a body of a peek of one character, a test that breaks the loop when the character is not ok or
// ends the scan, and statements that do not jump. The test must be "not ok or stop", with ok the
// peek's last place.
func scanLoop(s *code.Loop) (scanShape, bool) {
	if s.Init != nil || s.Cond != nil || s.Post != nil || s.Body == nil || len(s.Body.Stmts) < 3 {
		return scanShape{}, false
	}
	peek, ok := s.Body.Stmts[0].(*code.Set)
	if !ok || len(peek.Values) != 1 || len(peek.Dst) != 3 {
		return scanShape{}, false
	}
	for _, d := range peek.Dst {
		if d.Name == "" || d.Reg {
			return scanShape{}, false
		}
	}
	call, ok := peek.Values[0].(*code.Call)
	if !ok || call.Callee != prim.OpPeek {
		return scanShape{}, false
	}
	test, ok := s.Body.Stmts[1].(*code.If)
	if !ok || test.Init != nil || test.Else != nil || test.Then == nil {
		return scanShape{}, false
	}
	if len(test.Then.Stmts) != 2 {
		return scanShape{}, false
	}
	if br, ok := test.Then.Stmts[1].(*code.Break); !ok || br.Label != s.Label {
		return scanShape{}, false
	}
	or, ok := test.Cond.(*code.Binary)
	if !ok || or.Op != "||" {
		return scanShape{}, false
	}
	not, ok := or.X.(*code.Unary)
	if !ok || not.Op != "!" {
		return scanShape{}, false
	}
	if l, ok := not.X.(*code.Local); !ok || l.Name != peek.Dst[2].Name {
		return scanShape{}, false
	}
	rest := s.Body.Stmts[2:]
	for _, st := range rest {
		switch st.(type) {
		case *code.Set, *code.Do:
		default:
			return scanShape{}, false
		}
	}
	return scanShape{peek: peek, stop: or.Y, rest: rest}, true
}

// stretch prints the ASCII stretch of the scan loop with the shape x: while the position is in the
// input read in place and holds an ASCII byte, the character is that byte, and the loop stops
// when the test ends the scan on it, leaving the byte to the loop that follows. The statements
// after the test run as they do in the loop, with the character and its size one unit.
func (p *execPrinter) stretch(x scanShape) {
	var b strings.Builder
	dst := p.places(x.peek)
	b.WriteString("for uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80 {\n")
	b.WriteString(strings.Join(dst[:2], ", ") + ", " + dst[2] + " = rune(p.Src[p.Pos]), 1, true\n")
	b.WriteString("if " + p.expr(x.stop, 0) + " {\nbreak\n}\n")
	p.b.WriteString(b.String())
	p.stmts(&code.Block{Stmts: x.rest})
	p.always("}\n")
}

// countedShape is the shape of a scan loop that counts logical units: the test of its class, the local
// that counts its characters ("" for none), and the statement that takes the count from the records of
// its scan site at the hot span (nil for a loop that is no walk of a scan site).
type countedShape struct {
	class *code.Call
	count string
	reach *code.If
}

// countedLoop reports whether s has the shape of a scan loop that counts logical units: no init,
// condition or post statement; a body of a check of the counter, a peek of one character, a test that
// breaks the loop when the character is not ok or not in a class, the advance over the character,
// and, if the loop counts its characters, the increment of the count and, at a scan site, the test of
// the count at the hot span.
func countedLoop(s *code.Loop) (countedShape, bool) {
	none := countedShape{}
	if s.Init != nil || s.Cond != nil || s.Post != nil || s.Body == nil {
		return none, false
	}
	b := s.Body.Stmts
	if len(b) < 4 || len(b) > 6 || !doesOp(b[0], prim.OpStep) {
		return none, false
	}
	peek, ok := b[1].(*code.Set)
	if !ok || len(peek.Values) != 1 || len(peek.Dst) != 3 {
		return none, false
	}
	if c, ok := peek.Values[0].(*code.Call); !ok || c.Callee != prim.OpPeek {
		return none, false
	}
	for _, d := range peek.Dst {
		if d.Name == "" || d.Reg {
			return none, false
		}
	}
	class, ok := classStop(b[2], s.Label, peek.Dst[0].Name, peek.Dst[2].Name)
	if !ok {
		return none, false
	}
	if !doesOp(b[3], prim.OpAdvance) || !isLocal(b[3].(*code.Do).Call.Args[0], peek.Dst[1].Name) {
		return none, false
	}
	x := countedShape{class: class}
	if len(b) == 4 {
		return x, true
	}
	if x.count, ok = increment(b[4]); !ok {
		return none, false
	}
	if len(b) == 5 {
		return x, true
	}
	if x.reach, ok = b[5].(*code.If); !ok || !reachesSpan(x.reach, x.count) {
		return none, false
	}
	return x, true
}

// doesOp reports whether st is a call of the operation op without results.
func doesOp(st code.Stmt, op string) bool {
	d, ok := st.(*code.Do)
	return ok && d.Call.Callee == op
}

// isLocal reports whether x is the local name.
func isLocal(x code.Expr, name string) bool {
	l, ok := x.(*code.Local)
	return ok && l.Name == name
}

// classStop returns the test of a class, on the character in the local ch, of the statement st: if the
// character is not ok or not in the class, it ends with a break of the loop label.
func classStop(st code.Stmt, label, ch, okName string) (*code.Call, bool) {
	test, ok := st.(*code.If)
	if !ok || test.Init != nil || test.Else != nil || test.Then == nil || len(test.Then.Stmts) == 0 {
		return nil, false
	}
	if br, ok := test.Then.Stmts[len(test.Then.Stmts)-1].(*code.Break); !ok || br.Label != label {
		return nil, false
	}
	or, ok := test.Cond.(*code.Binary)
	if !ok || or.Op != "||" {
		return nil, false
	}
	more, ok := or.X.(*code.Unary)
	if !ok || more.Op != "!" || !isLocal(more.X, okName) {
		return nil, false
	}
	not, ok := or.Y.(*code.Unary)
	if !ok || not.Op != "!" {
		return nil, false
	}
	in, ok := not.X.(*code.Call)
	if !ok || in.Callee != prim.OpInClass || !isLocal(in.Args[0], ch) {
		return nil, false
	}
	return in, true
}

// increment returns the local that st adds one to.
func increment(st code.Stmt) (string, bool) {
	s, ok := st.(*code.Set)
	if !ok || len(s.Dst) != 1 || len(s.Values) != 1 || s.Dst[0].Reg || s.Dst[0].Name == "" {
		return "", false
	}
	add, ok := s.Values[0].(*code.Binary)
	if !ok || add.Op != "+" || !isLocal(add.X, s.Dst[0].Name) || !isInt(add.Y, 1) {
		return "", false
	}
	return s.Dst[0].Name, true
}

// isInt reports whether x is the int constant v.
func isInt(x code.Expr, v int64) bool {
	c, ok := x.(*code.Const)
	return ok && c.Type.Kind == code.KInt && c.Value == any(v)
}

// reachesSpan reports whether st takes the local count from the records of a scan site when it is the
// hot span, and does nothing else.
func reachesSpan(st *code.If, count string) bool {
	eq, ok := st.Cond.(*code.Binary)
	if !ok || st.Init != nil || st.Else != nil || eq.Op != "==" || !isLocal(eq.X, count) || !isInt(eq.Y, flow.ScanHotSpan) {
		return false
	}
	if len(st.Then.Stmts) != 1 {
		return false
	}
	s, ok := st.Then.Stmts[0].(*code.Set)
	if !ok || len(s.Dst) != 1 || len(s.Values) != 1 || s.Dst[0].Reg || s.Dst[0].Name != count {
		return false
	}
	c, ok := s.Values[0].(*code.Call)
	return ok && c.Callee == prim.OpScanReach
}

// countedStretch prints the ASCII stretch of the counted scan loop with the shape x, whose class has
// the table class: where the next character is an ASCII one of the class, the library takes the run of
// them, and at a scan site the count then goes to the records as after any character. The count
// reaches the hot span only in a run that took a character, so a run that took none leaves it
// alone.
func (p *execPrinter) countedStretch(x countedShape, class string) {
	p.always("if p.ClassAhead(&%s) {\n", class)
	switch {
	case x.reach != nil:
		p.always("if n := p.SiteRun(&%s, %s); n > 0 {\n%[2]s += n\n", class, x.count)
		p.stmt(x.reach)
		p.always("}\n")
	case x.count != "":
		p.always("%s += p.ClassRun(&%s)\n", x.count, class)
	default:
		p.always("p.ClassRun(&%s)\n", class)
	}
	p.always("}\n")
}
