package common_test

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// scanParts are the parts of a scan loop that a case of TestScanLoop changes: the test that ends the loop on
// a character, the block that runs when it ends, the statements after the test and the crossing.
type scanParts struct {
	stop code.Expr
	exit []code.Stmt
	rest []code.Stmt
	at   code.Stmt
}

// TestScanLoop checks that ScanLoop accepts the scan loops that the lowering writes, and refuses one whose
// test reads more than the character, which records no expectation where it ends, or which does not count
// each character once before it compares the count.
func TestScanLoop(t *testing.T) {
	t.Parallel()
	call := func(op string, imm any, args ...code.Expr) *code.Call {
		return &code.Call{Callee: op, Imm: imm, Args: args}
	}
	do := func(op string, imm any, args ...code.Expr) code.Stmt { return &code.Do{Call: call(op, imm, args...)} }
	inClass := func(x code.Expr) code.Expr { return call(prim.OpInClass, prim.ClassID(0), x) }
	inc := func(name string) code.Stmt { return code.Assign(name, code.Add(code.L(name), code.Int(1))) }
	valid := func() scanParts {
		return scanParts{
			stop: code.Not(inClass(code.L("ch"))),
			exit: []code.Stmt{do(prim.OpExpect, prim.Expectation{}, code.R(prim.Pos)), &code.Break{Label: "L"}},
			rest: []code.Stmt{do(prim.OpAdvance, nil, code.L("size")), inc("n")},
			at: &code.If{Cond: code.Bin("==", code.L("n"), code.Int(16)), Then: &code.Block{Stmts: []code.Stmt{
				code.Assign("n", call(prim.OpScanReach, prim.Site(1), code.L("start"), code.L("n")))}}},
		}
	}
	for _, c := range []struct {
		name   string
		change func(*scanParts)
		want   bool
	}{
		{"a class", func(*scanParts) {}, true},
		{"no crossing", func(p *scanParts) { p.at = nil }, true},
		{"no crossing and no count", func(p *scanParts) { p.at, p.rest = nil, p.rest[:1] }, true},
		{"a comparison of the character", func(p *scanParts) {
			p.stop = code.Bin("||", code.Bin("==", code.L("ch"), code.I32('"')), p.stop)
		}, true},
		{"a test of the count", func(p *scanParts) { p.stop = code.Bin("||", p.stop, code.Bin(">=", code.L("n"), code.Int(8))) }, false},
		{"a test of the size", func(p *scanParts) { p.stop = code.Bin("||", p.stop, code.Bin(">", code.L("size"), code.Int(1))) }, false},
		{"a test of the position", func(p *scanParts) { p.stop = code.Bin("||", p.stop, code.Bin(">=", code.R(prim.Pos), code.Int(8))) }, false},
		{"a class of another local", func(p *scanParts) { p.stop = code.Not(inClass(code.L("other"))) }, false},
		{"a test that calls another operation", func(p *scanParts) { p.stop = code.Bin("||", p.stop, call(prim.OpAtEnd, prim.Anchor(0))) }, false},
		{"an end that records no expectation", func(p *scanParts) { p.exit[0] = inc("n") }, false},
		{"an end that does not leave the loop", func(p *scanParts) { p.exit = p.exit[:1] }, false},
		{"a crossing of a count that no statement raises", func(p *scanParts) { p.rest = p.rest[:1] }, false},
		{"a crossing of a count raised twice", func(p *scanParts) { p.rest = append(p.rest, inc("n")) }, false},
		{"a crossing of a count set again", func(p *scanParts) { p.rest = append(p.rest, code.Assign("n", code.Int(0))) }, false},
		{"a crossing of a count raised by two", func(p *scanParts) { p.rest[1] = code.Assign("n", code.Add(code.L("n"), code.Int(2))) }, false},
	} {
		for _, step := range []bool{false, true} {
			p := valid()
			c.change(&p)
			var body []code.Stmt
			if step {
				body = append(body, do(prim.OpStep, nil))
			}
			body = append(body,
				&code.Set{Dst: []code.Place{{Name: "ch"}, {Name: "size"}, {Name: "ok"}}, Values: []code.Expr{call(prim.OpPeek, nil)}},
				&code.If{Cond: code.Bin("||", code.Not(code.L("ok")), p.stop), Then: &code.Block{Stmts: p.exit}})
			body = append(body, slices.Clone(p.rest)...)
			if p.at != nil {
				body = append(body, p.at)
			}
			x, ok := common.ScanLoop(&code.Loop{Label: "L", Body: &code.Block{Stmts: body}})
			if ok != c.want {
				t.Errorf("%s, with a check of the counter %t: a scan loop %t, want %t", c.name, step, ok, c.want)
				continue
			}
			if ok && (x.Step != step || x.Stop != p.stop || len(x.Rest) != len(p.rest) || (x.Cross != nil) != (p.at != nil)) {
				t.Errorf("%s, with a check of the counter %t: the shape %+v", c.name, step, x)
			}
			if ok && x.Cross != nil && *x.Cross != (common.ScanCross{Count: "n", At: 16}) {
				t.Errorf("%s: the crossing %+v", c.name, *x.Cross)
			}
		}
	}
}
