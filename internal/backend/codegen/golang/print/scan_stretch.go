package print

import (
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/ir/code"
)

// A scan loop reads one character at a time with the peek and stops at the first character that
// its test ends the loop on (common.ScanLoop). Its ASCII stretch is the run of ASCII bytes in place that the
// test does not end: a loop in place of the reads, which does the same statements, with the
// character the byte, and without a call per character. The loop that follows it reads the
// character that ends the run, the end of the input, or a non-ASCII character, as before, so the
// stretch needs no other case.

// scanLoop returns the shape of the scan loop s if a stretch may replace its reads: an iteration that
// checks the counter of compute units, or that crosses a scan site, has none.
func scanLoop(s *code.Loop) (common.ScanShape, bool) {
	x, ok := common.ScanLoop(s)
	return x, ok && !x.Step && x.Cross == nil
}

// stretch prints the ASCII stretch of the scan loop with the shape x: while the position is in the
// input read in place and holds an ASCII byte, the character is that byte, and the loop stops
// when the test ends the scan on it, leaving the byte to the loop that follows. The statements
// after the test run as they do in the loop, with the character and its size one unit.
func (p *execPrinter) stretch(x common.ScanShape) {
	var b strings.Builder
	dst := p.places(x.Peek)
	b.WriteString("for uint(p.Pos) < uint(len(p.Src)) && p.Src[p.Pos] < 0x80 {\n")
	b.WriteString(strings.Join(dst[:2], ", ") + ", " + dst[2] + " = rune(p.Src[p.Pos]), 1, true\n")
	b.WriteString("if " + p.expr(x.Stop, 0) + " {\nbreak\n}\n")
	p.b.WriteString(b.String())
	p.stmts(&code.Block{Stmts: x.Rest})
	p.always("}\n")
}
