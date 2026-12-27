package print

import (
	"fmt"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// A scan loop (common.ScanLoop) reads one character at a time with the library's peek, and each of its
// iterations checks the counter of compute units, stores the position and the count of units, and counts
// the character. The stretch of the loop, at the beginning of its body, matches a run of characters over
// the code points that the parse reads in place (Parser.inPlace), and stores the position and the counts
// once, after the run. It ends
//
//   - at the first character that the test of the loop ends the scan on, where it ends the loop as the
//     loop does;
//   - before a character whose iteration would call Parser.pollUnits (Parser.inPlaceEnd), so that every
//     poll is made at the count and the position at which the loop makes it; and
//   - before the character whose iteration crosses the hot span of a scan site (common.ScanCross).
//
// In the last two cases, and at the end of the input, the iteration that follows runs as without the
// stretch. A parse that reads no code points in place skips the stretch at its first test.

// tsStretch is a scan loop that a stretch may match characters of, with the locals that count them.
type tsStretch struct {
	common.ScanShape
	counts  []string
	advance bool
}

// scanStretch returns the stretch of the loop s, or reports false if s has none: the loop must be a scan
// loop whose iteration, after its test, only advances by the size of the character and adds one to
// locals, which a run of characters does at once.
func (p *bodyPrinter) scanStretch(s *code.Loop) (tsStretch, bool) {
	shape, ok := common.ScanLoop(s)
	if !ok {
		return tsStretch{}, false
	}
	x := tsStretch{ScanShape: shape}
	for _, st := range shape.Rest {
		switch st := st.(type) {
		case *code.Do:
			if st.Call.Callee != prim.OpAdvance || x.advance || len(st.Call.Args) != 1 {
				return tsStretch{}, false
			}
			if l, ok := st.Call.Args[0].(*code.Local); !ok || l.Name != shape.Peek.Dst[1].Name {
				return tsStretch{}, false
			}
			x.advance = true
		case *code.Set:
			name, ok := increment(st)
			if !ok {
				return tsStretch{}, false
			}
			if !p.st.Removed[st] && p.read(name) {
				x.counts = append(x.counts, name)
			}
		}
	}
	return x, x.advance
}

// increment returns the local that s adds one to, or reports false if s is another assignment.
func increment(s *code.Set) (string, bool) {
	if len(s.Dst) != 1 || s.Dst[0].Reg || s.Dst[0].Name == "" || len(s.Values) != 1 {
		return "", false
	}
	add, ok := s.Values[0].(*code.Binary)
	if !ok || add.Op != "+" {
		return "", false
	}
	l, ok := add.X.(*code.Local)
	if !ok || l.Name != s.Dst[0].Name {
		return "", false
	}
	one, ok := add.Y.(*code.Const)
	return l.Name, ok && one.Type == code.TInt && one.Value == int64(1)
}

// stretch prints the stretch x at the beginning of the body of its loop.
func (p *bodyPrinter) stretch(x tsStretch) {
	ch, size, ok := x.Peek.Dst[0].Name, x.Peek.Dst[1].Name, x.Peek.Dst[2].Name
	most := "at.length"
	if c := x.Cross; c != nil {
		most = fmt.Sprintf("%s < %d ? %d - %[1]s : at.length", c.Count, c.At, c.At-1)
	}
	var b strings.Builder
	b.WriteString("const at = p.inPlace, from = p.pos;\n")
	fmt.Fprintf(&b, "const end = p.inPlaceEnd(%s);\n", most)
	b.WriteString("let i = from;\nwhile (i < end) {\n")
	if p.read(ch) {
		fmt.Fprintf(&b, "  %s = at[i]!;\n", ch)
	}
	fmt.Fprintf(&b, "  if (%s) break;\n  i++;\n}\n", p.expr(x.Stop))
	b.WriteString("p.pos = i;\n")
	if p.t.Units {
		b.WriteString("p.units += i - from;\n")
	}
	for _, c := range x.counts {
		fmt.Fprintf(&b, "%s += i - from;\n", c)
	}
	// The loop ends here as after a read of the character, whose size and presence it leaves in the locals.
	exit := p.scoped(func() {
		for _, set := range [][2]string{{size, "1"}, {ok, "true"}} {
			if p.read(set[0]) {
				p.write(set[0] + " = " + set[1] + ";\n")
			}
		}
		p.stmts(x.Exit.Stmts)
	})
	p.dead = false
	b.WriteString("if (i < end) {\n" + indentTS(exit) + "}\n")
	p.write("if (p.pos < p.inPlace.length) {\n" + indentTS(b.String()) + "}\n")
}

// directRead is a site of common.DirectReads: the number of the scan loop or the guard of a literal among
// those that the printer decided.
type directRead int

// directRead reports whether the scan loop or the guard of a literal that the printer prints next, a site
// of its own, reads its characters in place (Params.Decide).
func (g *Generator) directRead() bool {
	if !g.Params.DirectReads {
		return false
	}
	g.reads++
	return g.Params.Decide(common.DirectReads, directRead(g.reads))
}
