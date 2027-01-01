package conform

import (
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
)

// putSuite returns the model as a suite of the cases of memo.put, with memo.put replaced by edit if it is not nil;
// run runs the operation of the model.
func putSuite(edit func(run func(args []any) []any, args []any) []any) Suite {
	op := PutModule().Op("memo.put")
	return Suite{Name: "model", Ops: PutOps, New: func(c ref.Config) Impl {
		if edit == nil {
			return modelImpl{ref.New(c)}
		}
		return mutant{modelImpl{ref.New(c)}, "memo.put", func(m *ref.Model, args []any) []any {
			return edit(func(args []any) []any { return m.Call(op, args) }, append([]any{}, args...))
		}}
	}}
}

func TestModelPassesPutCases(t *testing.T) {
	if err := code.Verify(PutCases()[0].Module); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]Suite{
		"model": putSuite(nil),
		// The contract lets a target leave every store.
		"leaves every store": putSuite(func(_ func([]any) []any, _ []any) []any { return []any{false} }),
	} {
		for _, c := range PutCases() {
			if skipped, err := Run(s, c); err != nil || skipped {
				t.Errorf("%s: %s: skipped %v, %v", name, c.Func.Name, skipped, err)
			}
		}
	}
}

// TestPutMutantsFail is the negative control of the cases of memo.put: each broken model fails one of them.
func TestPutMutantsFail(t *testing.T) {
	for name, edit := range map[string]func(run func(args []any) []any, args []any) []any{
		"swaps the end and the far position": func(run func([]any) []any, a []any) []any {
			a[6], a[9] = a[9], a[6]
			return run(a)
		},
		"ignores the present set": func(run func([]any) []any, a []any) []any {
			a[4] = &ref.CtxState{}
			return run(a)
		},
		"says that it took what it left": func(run func([]any) []any, a []any) []any {
			run(a)
			return []any{true}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := putSuite(edit)
			for _, c := range PutCases() {
				if _, err := Run(s, c); err != nil {
					return
				}
			}
			t.Error("no case detected the mutant")
		})
	}
}
