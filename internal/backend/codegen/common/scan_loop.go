package common

import (
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// ScanShape is the shape of a scan loop of grammar code at the Exec stage (ScanLoop): a loop that
// reads one character at a time with the peek and stops at the first character that its test ends
// the loop on (a class). The printers replace the reads of a run of such characters with a loop over
// the input in place, the stretch of the scan loop.
type ScanShape struct {
	// Step reports that an iteration begins with the check of the counter of compute units.
	Step bool
	// Peek is the read of the character: the places it sets are the character, its size and whether
	// there is one.
	Peek *code.Set
	// Stop is the condition that ends the loop on a character: the test, without the end of the input.
	Stop code.Expr
	// Exit is what the loop does when it ends: a statement, the record of the expectation, and the break.
	Exit *code.Block
	// Rest is the assignments and operations of an iteration after the test.
	Rest []code.Stmt
	// Cross, if not nil, ends an iteration of a scan site: when the count of the matched characters is
	// the number that Cross compares it with, the walk may take its rest from a record.
	Cross *ScanCross
}

// ScanCross is the end of an iteration of a scan site (ScanShape.Cross): the walk whose count in the
// local Count is At looks for the record of its start (prim.OpScanReach).
type ScanCross struct {
	Count string
	At    int64
}

// ScanLoop returns the shape of the scan loop s, or reports false if s has another shape: an init, a
// condition or a post statement, or a body that is not, in this order, an optional check of the counter,
// the peek of one character, a test "not ok or stop" with ok the peek's last place that records an
// expectation and breaks the loop, assignments and operations, and an optional crossing of a scan site.
func ScanLoop(s *code.Loop) (ScanShape, bool) {
	var x ScanShape
	if s.Init != nil || s.Cond != nil || s.Post != nil || s.Body == nil {
		return x, false
	}
	body := s.Body.Stmts
	if len(body) > 0 {
		if do, ok := body[0].(*code.Do); ok && do.Call.Callee == prim.OpStep {
			x.Step, body = true, body[1:]
		}
	}
	if len(body) < 3 {
		return x, false
	}
	var ok bool
	if x.Peek, ok = body[0].(*code.Set); !ok || len(x.Peek.Values) != 1 || len(x.Peek.Dst) != 3 {
		return x, false
	}
	for _, d := range x.Peek.Dst {
		if d.Name == "" || d.Reg {
			return x, false
		}
	}
	if call, ok := x.Peek.Values[0].(*code.Call); !ok || call.Callee != prim.OpPeek {
		return x, false
	}
	if x.Stop, x.Exit, ok = scanTest(body[1], x.Peek.Dst[2].Name, s.Label); !ok {
		return x, false
	}
	x.Rest = body[2:]
	if n := len(x.Rest); n > 1 {
		if c, ok := scanCross(x.Rest[n-1]); ok {
			x.Cross, x.Rest = c, x.Rest[:n-1]
		}
	}
	for _, st := range x.Rest {
		switch st.(type) {
		case *code.Set, *code.Do:
		default:
			return x, false
		}
	}
	return x, true
}

// scanTest returns the condition stop and the block of the test "if not ok or stop" of a scan loop with the
// label label, whose block is one statement and the break of the loop.
func scanTest(s code.Stmt, ok, label string) (code.Expr, *code.Block, bool) {
	test, is := s.(*code.If)
	if !is || test.Init != nil || test.Else != nil || test.Then == nil || len(test.Then.Stmts) != 2 {
		return nil, nil, false
	}
	if br, is := test.Then.Stmts[1].(*code.Break); !is || br.Label != label {
		return nil, nil, false
	}
	or, is := test.Cond.(*code.Binary)
	if !is || or.Op != "||" {
		return nil, nil, false
	}
	not, is := or.X.(*code.Unary)
	if !is || not.Op != "!" {
		return nil, nil, false
	}
	if l, is := not.X.(*code.Local); !is || l.Name != ok {
		return nil, nil, false
	}
	return or.Y, test.Then, true
}

// scanCross returns the crossing of a scan site that s is: "if count == at { count = the reach of the site }".
func scanCross(s code.Stmt) (*ScanCross, bool) {
	x, ok := s.(*code.If)
	if !ok || x.Init != nil || x.Else != nil || x.Then == nil || len(x.Then.Stmts) != 1 {
		return nil, false
	}
	eq, ok := x.Cond.(*code.Binary)
	if !ok || eq.Op != "==" {
		return nil, false
	}
	count, ok := eq.X.(*code.Local)
	if !ok {
		return nil, false
	}
	at, ok := eq.Y.(*code.Const)
	if !ok || at.Type != code.TInt {
		return nil, false
	}
	set, ok := x.Then.Stmts[0].(*code.Set)
	if !ok || len(set.Dst) != 1 || set.Dst[0].Reg || set.Dst[0].Name != count.Name || len(set.Values) != 1 {
		return nil, false
	}
	if call, ok := set.Values[0].(*code.Call); !ok || call.Callee != prim.OpScanReach {
		return nil, false
	}
	n, ok := at.Value.(int64)
	return &ScanCross{Count: count.Name, At: n}, ok
}
