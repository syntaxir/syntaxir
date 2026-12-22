package print

import (
	"strings"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// A scan loop reads one character at a time with the peek and stops at the first character that
// its test ends the loop on (a class). Its ASCII stretch is the run of ASCII bytes in place that the
// test does not end: a loop in place of the reads, which does the same statements, with the
// character the byte, and without a call per character. The loop that follows it reads the
// character that ends the run, the end of the input, or a non-ASCII character, as before, so the
// stretch needs no other case.

// scanShape is the shape of a scan loop that its stretch replaces: the peek of the character (the
// places it sets), the condition that ends the loop on a character (the test, without the end of
// the input), and the statements of an iteration after the test.
type scanShape struct {
	// cond is the condition of the loop, nil for none: the stretch reads only while it holds, as the
	// loop does (the chunk of a scan, flowpass.ScanCheckSpan).
	cond code.Expr
	peek *code.Set
	stop code.Expr
	rest []code.Stmt
}

// scanLoop reports whether s has the shape of a scan loop: no init or post statement, and a condition
// only if it has no effect, as the chunk of a scan bounds its loop;
// a body of a peek of one character, a test that breaks the loop when the character is not ok or
// ends the scan, and statements that do not jump or check (noJumps). The test must be "not ok or stop", with ok the
// peek's last place.
func scanLoop(s *code.Loop) (scanShape, bool) {
	if s.Init != nil || s.Post != nil || s.Body == nil || len(s.Body.Stmts) < 3 || s.Cond != nil && !pureCond(s.Cond) {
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
	if !noJumps(rest, s.Cond != nil) {
		return scanShape{}, false
	}
	return scanShape{cond: s.Cond, peek: peek, stop: or.Y, rest: rest}, true
}

// noJumps reports whether the statements are sets and calls, and with ifs also Ifs of such statements, as
// the walk of a scan site takes a record after a number of characters: none leaves the loop or checks the
// counter. Only the loop of a chunk (flowpass.ScanCheckSpan) takes a stretch with the Ifs of a scan site.
func noJumps(list []code.Stmt, ifs bool) bool {
	for _, st := range list {
		switch st := st.(type) {
		case *code.Set:
		case *code.Do:
			if st.Call.Callee == prim.OpStep {
				return false
			}
		case *code.If:
			if !ifs || st.Init != nil || st.Then == nil || st.Then.Label != "" || !noJumps(st.Then.Stmts, ifs) ||
				st.Else != nil && (st.Else.Label != "" || !noJumps(st.Else.Stmts, ifs)) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// pureCond reports whether x compares locals, registers and constants only, which a stretch may evaluate
// again before each byte.
func pureCond(x code.Expr) bool {
	switch x := x.(type) {
	case *code.Local, *code.Reg, *code.Const:
		return true
	case *code.Binary:
		return pureCond(x.X) && pureCond(x.Y)
	}
	return false
}

// stretch prints the ASCII stretch of the scan loop with the shape x: while the loop's condition holds
// and the position is in the input read in place and holds an ASCII byte, the character is that byte, and the loop stops
// when the test ends the scan on it, leaving the byte to the loop that follows. The statements
// after the test run as they do in the loop, with the character and its size one unit. In a loop with a
// condition the stretch reads only while it holds, and the loop goes on to the test of its condition after
// the stretch when it no longer holds.
func (p *execPrinter) stretch(x scanShape) {
	var b strings.Builder
	dst := p.places(x.peek)
	head := "for "
	if x.cond != nil {
		head += p.expr(x.cond, 0) + " && "
	}
	b.WriteString(head + "uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80 {\n")
	b.WriteString(strings.Join(dst[:2], ", ") + ", " + dst[2] + " = rune(p.Src[p.Pos]), 1, true\n")
	b.WriteString("if " + p.expr(x.stop, 0) + " {\nbreak\n}\n")
	p.b.WriteString(b.String())
	p.stmts(&code.Block{Stmts: x.rest})
	p.always("}\n")
	if x.cond != nil {
		// The stretch ends where the condition fails, and the loop, whose body it begins, ends there too.
		p.always("if !(%s) {\ncontinue\n}\n", p.expr(x.cond, 0))
	}
}
