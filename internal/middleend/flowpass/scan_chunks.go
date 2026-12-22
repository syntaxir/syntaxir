package flowpass

import (
	"strconv"

	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/flow"
)

// ScanCheckSpan is the span of positions of a chunk of a scan that scan-chunks checks after: a chunk reads
// characters while the position is below its start plus the span. A character advances the position by at
// least one and at most four (the bytes of UTF-8, or the two UTF-16 units of a TypeScript string), and counts
// at most as many units as it advances over (one in code points, its size in bytes). The last character of
// a chunk begins below the end of the span, so a chunk advances over at most ScanCheckSpan + 3 positions,
// and counts at most that many units: B = 4096, the chunk of a scan after which the specification asks for
// a check (spec/runtime/parsing.md#checks-and-interruptions).
const ScanCheckSpan = 4096 - 3

// scanChunks makes each scan loop of fn that checks the counter at every character (flow.step) check it
// once for each chunk of ScanCheckSpan positions: the loop
//
//	loop L { step; peek; if stop { expect; break L }; advance; rest }
//
// becomes
//
//	loop L { step; e = pos + ScanCheckSpan; loop L' while pos < e { peek; if stop { expect; break L' }; advance; rest }; if pos < e { break L } }
//
// The statements of a character are the same and count the same units; only the checks between the
// characters of a chunk are gone. The rest is statements that neither jump nor check (straight): the count of
// the characters, the commit of a stream, and the reach of a scan site, which may take a record of a walk and
// move the position past the chunk's end, counting what it moves over itself; the chunk then ends and the
// outer loop checks. A scan with a most count keeps its form.
func scanChunks(fn *code.Func, a *flow.Attrs, control *cancel.Control) {
	var stmts func(list []code.Stmt)
	block := func(b *code.Block) {
		if b != nil {
			stmts(b.Stmts)
		}
	}
	stmts = func(list []code.Stmt) {
		for i, st := range list {
			control.Poll()
			switch st := st.(type) {
			case *code.Block:
				block(st)
			case *code.Loop:
				if chunkableScan(st) {
					list[i] = chunked(fn, a, st)
					continue
				}
				block(st.Body)
			case *code.Protect:
				block(st.Body)
				block(st.Finally)
			case *code.If:
				block(st.Then)
				block(st.Else)
			}
		}
	}
	block(fn.Body)
}

// chunked returns the chunked form of the scan loop l. A Flow exit leaves only the innermost loop, so the
// character that ends the scan leaves the inner loop, and the outer loop leaves after it when the position
// is below the chunk's end: the inner loop tests a character only below it, and ends at it otherwise.
func chunked(fn *code.Func, a *flow.Attrs, l *code.Loop) *code.Loop {
	end := scanVar(fn, a)
	body := l.Body.Stmts[1:]
	// The inner loop is unnamed as the scan's own loop is, and its label is unique as that one is.
	inner := &code.Loop{Label: l.Label + ".chunk", Cond: code.Lt(pos(), code.L(end)), Body: &code.Block{Stmts: body}}
	body[1].(*code.If).Then.Stmts[1] = &code.Break{Label: inner.Label}
	l.Body.Stmts = []code.Stmt{l.Body.Stmts[0], code.Assign(end, code.Bin("+", pos(), code.Int(ScanCheckSpan))), inner,
		&code.If{Cond: code.Lt(pos(), code.L(end)), Then: &code.Block{Stmts: []code.Stmt{&code.Break{Label: l.Label}}}}}
	return l
}

// pos is the position register.
func pos() code.Expr { return code.R(prim.Pos) }

// chunkableScan reports whether l is a scan loop that checks at every character: no init, condition or
// post statement; a body of the step, the peek of one character, the test that leaves the loop when the
// character ends the scan, the advance over it, and statements that do not jump.
func chunkableScan(l *code.Loop) bool {
	if l.Init != nil || l.Cond != nil || l.Post != nil || l.Body == nil || l.Body.Label != "" || len(l.Body.Stmts) < 4 {
		return false
	}
	body := l.Body.Stmts
	if !isCall(body[0], flow.OpStep) {
		return false
	}
	peek, ok := body[1].(*code.Set)
	if !ok || len(peek.Values) != 1 {
		return false
	}
	if c, ok := peek.Values[0].(*code.Call); !ok || c.Callee != flow.OpPeek {
		return false
	}
	test, ok := body[2].(*code.If)
	if !ok || test.Init != nil || test.Else != nil || test.Then == nil || len(test.Then.Stmts) != 2 ||
		!isCall(test.Then.Stmts[0], flow.OpExpect) {
		return false
	}
	if br, ok := test.Then.Stmts[1].(*code.Break); !ok || br.Label != l.Label {
		return false
	}
	if !isCall(body[3], flow.OpAdvance) {
		return false
	}
	return straight(body[4:])
}

// straight reports whether the statements leave neither the loop nor the function and do not check: sets,
// calls other than the step, and Ifs of such statements, as the walk of a scan site takes a record after
// a number of characters.
func straight(list []code.Stmt) bool {
	for _, st := range list {
		switch st := st.(type) {
		case *code.Set:
		case *code.Do:
			if st.Call.Callee == flow.OpStep {
				return false
			}
		case *code.If:
			if st.Then == nil || st.Then.Label != "" || !straight(st.Then.Stmts) ||
				st.Else != nil && (st.Else.Label != "" || !straight(st.Else.Stmts)) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// isCall reports whether st is a statement of a call of op.
func isCall(st code.Stmt, op string) bool {
	d, ok := st.(*code.Do)
	return ok && d.Call.Callee == op
}

// scanVar makes the variable of the end of a chunk, numbered as the lowering numbers its names
// (flow.Forms.N). It belongs to no event of the lowering, so Finish places it after the variables of the
// lowering.
func scanVar(fn *code.Func, a *flow.Attrs) string {
	a.Forms.N++
	name := "x" + strconv.Itoa(a.Forms.N)
	fn.Locals = append(fn.Locals, code.P(name, prim.CodeType(prim.TypeInt)))
	a.Vars = append(a.Vars, name)
	return name
}
