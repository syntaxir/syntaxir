package print

import (
	"fmt"
	mbits "math/bits"
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// Stretches of the scan loops of the fast tier.
//
// A scan loop takes one character of a class in each iteration: it checks the counter, reads and tests the
// character, advances, counts the unit and, in some loops, the character. A stretch takes a run of ASCII members
// at once: it finds the end of the run by a table of the class, then adds its length to the position, the counter
// and the count of characters. The loop goes on with the character after the run, as an iteration that began
// there would.
//
// The stretch does what the iterations would do because nothing happens between two of its characters:
//   - An ASCII member is one byte long and one unit wide in both position units. Every other character, a member
//     past ASCII included, ends the run and is left to the iteration.
//   - The run is at most as long as the units that are left to UnitsCheck. The check at the start of an iteration
//     leaves the counter at UnitsCheck or below, since it stops the parse above the limit and moves the next
//     observation past the counter. A stretch at the end of an iteration, whose own unit is not checked yet, asks
//     for that itself. So the counter is not above UnitsCheck after any character of the run, and none of the
//     checks that the stretch passes over would do anything. The first one that does is made by an iteration, at
//     the same count.
//   - A loop of a scan site looks at the records of the site when it has taken as many characters as the hot span
//     (prim.ScanHotSpan). A run that starts below ends one character before that, so an iteration takes the
//     character that reaches the span. At or past the span there is no such event.
//   - Where all members are ASCII, a character that ends the run before its bound is no member, so the loop ends
//     there. The check that the next iteration would make first has nothing to do, as above.
//
// Where the stretch goes is a matter of speed alone. A class of many ASCII members, as that of the text of a
// string, takes runs from the first character. The runs of a small class, as the digits of a number, are mostly
// short, and a stretch would cost more than it takes over, so its loop has a stretch only from the hot span on,
// where the run has shown its length, and a loop that is no scan site has none.

// scanStretch is the stretch of a scan loop: the class of its characters, the local that counts them, if the loop
// has one, and whether it is a loop of a scan site, which looks at its records at the hot span.
type scanStretch struct {
	class prim.ClassID
	count string
	site  bool
	// read reports that the stretch is printed with the read of the character.
	read bool
	// late reports that the stretch is printed at the end of an iteration, after its unit.
	late bool
	// wide is the advance over the character if every character past ASCII is a member and nothing follows the
	// count: then the read of such a character ends the iteration.
	wide *code.Call
}

// stretchAlphabet is the number of ASCII members from which on the loop of a class has its stretch from the first
// character: the letters of one case are the smallest class whose runs are words.
const stretchAlphabet = 26

// stretches adds a stretch to the scan loops of the function f whose class has ASCII members, and returns the
// calls that the printer prints it for: the read of the character, or a statement that only stands for its place.
func (g *Generator) stretches(f *code.Func) map[*code.Call]scanStretch {
	out := map[*code.Call]scanStretch{}
	mark := func(x scanStretch) code.Stmt {
		c := &code.Call{Callee: prim.OpStep}
		if x.count != "" {
			c.Args = []code.Expr{code.L(x.count)}
		}
		out[c] = x
		return &code.Do{Call: c}
	}
	code.Walk(f.Body, func(st code.Stmt) {
		s, ok := st.(*code.Loop)
		if !ok {
			return
		}
		x, ok := g.stretchOf(s)
		if !ok {
			return
		}
		body := s.Body.Stmts
		at := 0
		if g.Logical {
			at = 1
		}
		e := grammarClass(g.Tables().Class(x.class))
		bits, _ := classBits(e)
		switch many := mbits.OnesCount64(bits[0])+mbits.OnesCount64(bits[1]) >= stretchAlphabet; {
		case many && !asciiMembers(e):
			x.read = true
			if _, wide := classBits(e); (e.Negated && len(wide) == 0 || !fastLowerings["stretchAll"]) && (!x.site || !fastLowerings["stretchSite"]) {
				x.wide = body[at+2].(*code.Do).Call
			}
			out[body[at].(*code.Set).Values[0].(*code.Call)] = x
		case many:
			s.Body.Stmts = slices.Insert(body, at, mark(x))
		case x.site:
			reach := body[len(body)-1].(*code.If)
			x.site, x.late = false, true
			at := reach.Cond.(*code.Binary)
			body[len(body)-1] = &code.If{Cond: code.Bin(">=", at.X, at.Y), Then: &code.Block{Stmts: []code.Stmt{
				&code.If{Cond: code.Bin("==", code.L(x.count), code.Int(prim.ScanHotSpan)), Then: reach.Then}, mark(x)}}}
		}
	}, nil)
	return out
}

// stretchOf returns the stretch of the loop s, if s is a scan loop: a check of the counter (only with logical
// units), the read of a character, the test of its class, which leaves the loop, the advance and, in some loops,
// the count of the characters, with the call at the hot span in a loop of a scan site.
func (g *Generator) stretchOf(s *code.Loop) (scanStretch, bool) {
	var x scanStretch
	if s.Init != nil || s.Cond != nil || s.Post != nil || s.Body == nil || s.Body.Label != "" {
		return x, false
	}
	body := s.Body.Stmts
	if g.Logical {
		if len(body) == 0 || !doOf(body[0], prim.OpStep, "") {
			return x, false
		}
		body = body[1:]
	}
	if len(body) < 3 || len(body) > 5 {
		return x, false
	}
	_, r := readAt(body)
	if r == nil || r.in.Callee != prim.OpInClass || r.advance == nil || body[2] != code.Stmt(r.advance) {
		return x, false
	}
	end := r.test.Then.Stmts
	if len(end) == 2 && doOf(end[0], prim.OpExpect, "") {
		end = end[1:] // the fast tier keeps no expectations
	}
	if b, ok := end[0].(*code.Break); !ok || len(end) != 1 || b.Label != s.Label {
		return x, false
	}
	x.class = r.in.Imm.(prim.ClassID)
	if bits, _ := classBits(grammarClass(g.Tables().Class(x.class))); bits == [2]uint64{} {
		return x, false
	}
	if len(body) == 3 {
		return x, true
	}
	count, ok := increment(body[3])
	if !ok || count == r.size || count == r.ch || count == r.some {
		return x, false
	}
	x.count = count
	if len(body) == 4 {
		return x, true
	}
	reach, ok := body[4].(*code.If)
	if !ok || reach.Init != nil || reach.Else != nil {
		return x, false
	}
	at, ok := reach.Cond.(*code.Binary)
	x.site = true
	return x, ok && at.Op == "==" && isLocal(at.X, count) && isInt(at.Y, prim.ScanHotSpan)
}

// stretch returns the statements of the stretch x, with those of the read of a character into the places dst if
// it is printed with it.
func (fp *fastPrinter) stretch(x scanStretch, dst []string) string {
	table := fp.g.enterTable(grammarClass(fp.exact.class(x.class)))
	member := "== 1"
	if !fastLowerings["stretchWide"] {
		member = "!= 0"
	}
	run := "run := src[pos:]\n"
	if fp.g.Logical && fastLowerings["stretchPoll"] {
		run += "if left := p.UnitsCheck - p.Units; left < uint64(len(run)) {\nrun = run[:left]\n}\n"
	}
	if x.site && fastLowerings["stretchSpan"] {
		run += fmt.Sprintf("if left := %d - %s; left >= 0 && left < len(run) {\nrun = run[:left]\n}\n", prim.ScanHotSpan-1, x.count)
	}
	run += fmt.Sprintf("n := 0\nfor n < len(run) && %s[run[n]] %s {\nn++\n}\n", table, member)
	take := "pos += n\n"
	if fp.g.Logical {
		take += "p.Units += uint64(n)\n"
	}
	if x.count != "" {
		take += x.count + " += n\n"
	}
	if x.read {
		wide := ""
		if x.wide != nil {
			wide = fmt.Sprintf(" else if pos < len(src) {\n_, %[1]s, _ = p.FastPeek(pos)\n%[2]s\n", dst[1], fp.op(x.wide, []string{dst[1]}))
			if x.count != "" {
				wide += x.count + "++\n"
			}
			wide += "continue\n}"
		}
		return fmt.Sprintf("if pos < len(src) && src[pos] < 0x80 {\nif %[1]s[src[pos]] == 0 {\nbreak\n}\n%[2]sif n > 0 {\n%[3]scontinue\n}\n%[4]s, %[5]s, %[6]s = rune(src[pos]), 1, true\n}%[7]s else {\n%[4]s, %[5]s, %[6]s = p.FastPeek(pos)\n}",
			table, run, take, dst[0], dst[1], dst[2], wide)
	}
	cond := fmt.Sprintf("pos < len(src) && %s[src[pos]] %s", table, member)
	if x.late && fp.g.Logical && fastLowerings["stretchLate"] {
		cond = "p.Units <= p.UnitsCheck && " + cond
	}
	if asciiMembers(grammarClass(fp.exact.class(x.class))) || !fastLowerings["stretchEnd"] {
		take += "if n < len(run) {\nbreak\n}\n"
	}
	return "if " + cond + " {\n" + run + take + "}"
}
