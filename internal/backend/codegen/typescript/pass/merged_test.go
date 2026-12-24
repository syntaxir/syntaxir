package pass

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/typescript/tsprim"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/middleend/execlower/execdata"
)

// mergedFunc returns a function whose body sets the locals far and ids from the unisolation of its
// handle m, merges them, and then runs the statements after (if any).
func mergedFunc(after func(b *code.Builder)) *execdata.Lowered {
	m := code.NewModule("t")
	f := m.AddFunc("f", []code.Param{code.P("m", code.THandle(prim.TExpMark))}, nil, nil, func(b *code.Builder) {
		b.Do(prim.OpMergeExpected, code.L("far"), code.L("ids"))
		if after != nil {
			after(b)
		}
	})
	set := &code.Set{Dst: []code.Place{{Name: "far"}, {Name: "ids"}},
		Values: []code.Expr{&code.Call{Callee: prim.OpUnisolate, Args: []code.Expr{code.L("m")}}}}
	f.Body.Stmts = append([]code.Stmt{set}, f.Body.Stmts...)
	return &execdata.Lowered{Module: m, Func: f}
}

// TestMergedRecordsDropsLocalsOnlyWhenMergeReadsThem checks that the end of a record and its merge become one
// operation when the two locals the end sets are read by the merge alone, and that a later read of either keeps
// the end and the merge as they are, since the operation keeps no local.
func TestMergedRecordsDropsLocalsOnlyWhenMergeReadsThem(t *testing.T) {
	t.Run("merge alone", func(t *testing.T) {
		l := mergedFunc(nil)
		mergedRecords(l)
		if n := len(l.Func.Body.Stmts); n != 1 {
			t.Fatalf("body has %d statements, want the one merge operation", n)
		}
		if do, ok := l.Func.Body.Stmts[0].(*code.Do); !ok || do.Call.Callee != tsprim.MergeOp {
			t.Fatalf("body is %#v, want the merge operation", l.Func.Body.Stmts[0])
		}
	})
	for _, name := range []string{"far", "ids"} {
		t.Run("later read of "+name, func(t *testing.T) {
			l := mergedFunc(func(b *code.Builder) { b.Do(prim.OpMergeExpected, code.L(name), code.L(name)) })
			mergedRecords(l)
			if _, ok := l.Func.Body.Stmts[0].(*code.Set); !ok {
				t.Fatalf("the end of the record was rewritten although %s is read later: %#v", name, l.Func.Body.Stmts)
			}
		})
	}
}
