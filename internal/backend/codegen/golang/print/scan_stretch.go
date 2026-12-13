package print

import (
	"strings"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// A scan loop reads one character at a time with NextOrdinary and stops at the first character that
// its test ends the loop on (a class). Its ASCII stretch is the run of ASCII bytes in place that the
// test does not end: a loop in place of the reads, which does the same statements, with the
// character the byte, and without a call per character. The loop that follows it reads the
// character that ends the run, the end of the input, or a non-ASCII character, as before, so the
// stretch needs no other case.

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
