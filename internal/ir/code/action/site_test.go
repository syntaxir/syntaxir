package action

import (
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
)

// TestMadeResult checks what the verification of a function in place of a rule's action says of its
// result: the object of a final struct, which the function neither covers nor records, is the struct
// itself; the value of a struct that the function records is a value; and a mix of the two is refused.
func TestMadeResult(t *testing.T) {
	lit := func(final bool) code.Stmt {
		return &code.Let{Names: []string{"n"}, Value: &code.Call{Callee: OpActionStruct, Imm: New{Type: "T", Final: final}}}
	}
	cover := code.Assign("first", code.C("cover", code.L("n"), code.L("v"), code.L("first")))
	record := &code.Do{Call: code.C(Made, code.L("c"), code.L("n"), code.L("first"))}
	object := code.Assign("r", code.L("n"))
	value := code.Assign("r", code.C(OpActionFromObj, code.L("n")))
	for _, tc := range []struct {
		name  string
		stmts []code.Stmt
		made  bool
		fails bool
	}{
		{"the struct", []code.Stmt{lit(true), object}, true, false},
		{"the value of a recorded struct", []code.Stmt{lit(true), cover, record, value}, false, false},
		{"another value", []code.Stmt{lit(true), cover, record, code.Assign("r", code.L("v"))}, false, false},
		{"the value of a struct that is not final", []code.Stmt{lit(false), value}, false, false},
		{"the object of a struct that is not final", []code.Stmt{lit(false), object}, false, true},
		{"a covered object", []code.Stmt{lit(true), cover, object}, false, true},
		{"a recorded object", []code.Stmt{lit(true), record, object}, false, true},
		{"the value of a struct not recorded", []code.Stmt{lit(true), value}, false, true},
	} {
		f := &code.Func{Name: "f", Body: &code.Block{Stmts: tc.stmts}}
		made, err := madeResult(f, &Site{Result: "r"})
		if made != tc.made || (err != nil) != tc.fails {
			t.Errorf("%s: made %v, error %v; want made %v, an error %v", tc.name, made, err, tc.made, tc.fails)
		}
	}
}
