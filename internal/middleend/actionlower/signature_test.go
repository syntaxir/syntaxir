package actionlower

import (
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec"
	"syntaxir.dev/sxir/internal/ir/core"
)

// TestLoweredActionHasTheSignatureOfAction holds the definition of a lowered action expression to the callable type Action, which
// is what an application of an action expression runs: the lowered function takes the context and returns the value and the
// failure. The negative controls change the function by one parameter or result and must be rejected.
func TestLoweredActionHasTheSignatureOfAction(t *testing.T) {
	l, err := Lower(&core.Const{Value: 1}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := checkActionSignature(l.Module, l.Func); err != nil {
		t.Fatalf("the lowered action expression does not have the signature of Action: %v", err)
	}
	if len(l.Func.Params) != 1 || l.Func.Params[0].Name != CtxParam {
		t.Fatalf("params = %v, want the context %s", l.Func.Params, CtxParam)
	}
	act, datum, fail := code.THandle(action.Act), code.THandle(exec.Datum), code.THandle(action.Fail)
	for _, c := range []struct {
		name    string
		params  []code.Param
		results []code.Type
	}{
		{"no context", nil, []code.Type{datum, fail}},
		{"a second parameter", []code.Param{code.P("c", act), code.P("x", datum)}, []code.Type{datum, fail}},
		{"a parameter of another type", []code.Param{code.P("c", datum)}, []code.Type{datum, fail}},
		{"no failure", []code.Param{code.P("c", act)}, []code.Type{datum}},
		{"a third result", []code.Param{code.P("c", act)}, []code.Type{datum, fail, fail}},
		{"results in the other order", []code.Param{code.P("c", act)}, []code.Type{fail, datum}},
	} {
		f := &code.Func{Name: "action", Params: c.params, Results: c.results}
		err := checkActionSignature(l.Module, f)
		if err == nil || !strings.Contains(err.Error(), "signature of Action") {
			t.Errorf("%s: err = %v, want the signature of Action to be reported", c.name, err)
		}
	}
}

// TestActionChecksItsSignature goes through Lower itself: when the callable type Action declares another signature than
// the function that Lower lowers, lowering fails, so a lowering that dropped the check would pass for any change to
// the signature. The test changes the handle type of the shared base module of action expressions and restores it.
func TestActionChecksItsSignature(t *testing.T) {
	m, err := actionModule()
	if err != nil {
		t.Fatal(err)
	}
	h := m.HandleType(action.Action)
	saved := h.Callable
	defer func() { h.Callable = saved }()
	for _, c := range []struct {
		name string
		sig  code.Signature
	}{
		{"a second parameter", code.Signature{Params: append(slices.Clone(saved.Params), saved.Params[0]), Results: saved.Results}},
		{"one result", code.Signature{Params: saved.Params, Results: saved.Results[:1]}},
		{"no parameter", code.Signature{Results: saved.Results}},
	} {
		h.Callable = &c.sig
		_, err := Lower(&core.Const{Value: 1}, Options{})
		if err == nil || !strings.Contains(err.Error(), "signature of Action") {
			t.Errorf("%s: err = %v, want the signature of Action to be reported", c.name, err)
		}
	}
	h.Callable = saved
	if _, err := Lower(&core.Const{Value: 1}, Options{}); err != nil {
		t.Errorf("with the declared signature: %v", err)
	}
}

// TestHullTakesGatheredElements holds the elements that hull takes over to those that action.elemsAbove returned,
// which is what lets val.seq take them over as they are: a lowered list and tuple pass, and the negative controls,
// which hand hull the elements of another value or reassign the local of the elements, are rejected.
func TestHullTakesGatheredElements(t *testing.T) {
	one := &core.Const{Value: 1}
	for _, x := range []core.ActionExpr{
		&core.Builtin{Func: "list", Args: []core.ActionExpr{one, one}},
		&core.Tuple{Elems: []core.ActionExpr{one, one}},
	} {
		l, err := Lower(x, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := checkHullKids(l.Func); err != nil {
			t.Fatalf("%s: %v", core.ActionExprString(x), err)
		}
		kids := hullKidsLet(t, l.Func)
		saved := kids.Value
		kids.Value = code.C("seq.items", code.L(CtxParam))
		if err := checkHullKids(l.Func); err == nil || !strings.Contains(err.Error(), "action.elemsAbove") {
			t.Errorf("%s with the elements of another value: err = %v, want it rejected", core.ActionExprString(x), err)
		}
		kids.Value = saved
		stmts := l.Func.Body.Stmts
		l.Func.Body.Stmts = append(slices.Clone(stmts), &code.Set{Dst: []code.Place{{Name: kids.Names[0]}}, Values: []code.Expr{saved}})
		if err := checkHullKids(l.Func); err == nil || !strings.Contains(err.Error(), "action.elemsAbove") {
			t.Errorf("%s with the elements reassigned: err = %v, want it rejected", core.ActionExprString(x), err)
		}
		// A second reader of the gathered elements: two values would take over one slice.
		l.Func.Body.Stmts = append(slices.Clone(stmts), &code.Let{Names: []string{"again"}, Value: code.L(kids.Names[0])})
		if err := checkHullKids(l.Func); err == nil || !strings.Contains(err.Error(), "2 times") {
			t.Errorf("%s with the elements read twice: err = %v, want it rejected", core.ActionExprString(x), err)
		}
		// val.seq called directly, not through hull.
		l.Func.Body.Stmts = append(slices.Clone(stmts), &code.Let{Names: []string{"direct"}, Value: code.C(action.OpValSeq, code.L(CtxParam), code.BoolC(false), code.L(kids.Names[0]))})
		if err := checkHullKids(l.Func); err == nil || !strings.Contains(err.Error(), "other than through hull") {
			t.Errorf("%s with a direct %s: err = %v, want it rejected", core.ActionExprString(x), action.OpValSeq, err)
		}
		l.Func.Body.Stmts = stmts
		// The elements gathered inline, in the argument of hull.
		h := hullCall(t, l.Func)
		arg := h.Args[len(h.Args)-1]
		h.Args[len(h.Args)-1] = saved
		if err := checkHullKids(l.Func); err == nil || !strings.Contains(err.Error(), "inline") {
			t.Errorf("%s with the elements gathered inline: err = %v, want it rejected as inline", core.ActionExprString(x), err)
		}
		h.Args[len(h.Args)-1] = arg
		if err := checkHullKids(l.Func); err != nil {
			t.Fatalf("%s restored: %v", core.ActionExprString(x), err)
		}
	}
}

// hullCall returns the one call of hull in f.
func hullCall(t *testing.T, f *code.Func) *code.Call {
	t.Helper()
	var h *code.Call
	code.Walk(f.Body, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && c.Callee == "hull" {
			h = c
		}
	})
	if h == nil {
		t.Fatalf("%s calls no hull", f.Name)
	}
	return h
}

// hullKidsLet returns the let of the local that the one call of hull in f takes its elements from.
func hullKidsLet(t *testing.T, f *code.Func) *code.Let {
	t.Helper()
	lets := map[string]*code.Let{}
	var kids *code.Let
	code.Walk(f.Body, func(s code.Stmt) {
		if s, ok := s.(*code.Let); ok && len(s.Names) == 1 {
			lets[s.Names[0]] = s
		}
	}, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && c.Callee == "hull" {
			if k, ok := c.Args[2].(*code.Local); ok {
				kids = lets[k.Name]
			}
		}
	})
	if kids == nil {
		t.Fatalf("%s calls no hull with a local", f.Name)
	}
	return kids
}

// TestLowerChecksHull lowers action expressions that make a list and a tuple: each lowers, which, with the
// check of lowerFunc (checkHullKids), holds that their values take over the elements gathered for them.
// TestHullCheckMutants fails it with a lowering that gathers them inline.
func TestLowerChecksHull(t *testing.T) {
	one := &core.Const{Value: 1}
	for _, x := range []core.ActionExpr{
		&core.Builtin{Func: "list", Args: []core.ActionExpr{one, one}},
		&core.Tuple{Elems: []core.ActionExpr{one, one}},
	} {
		if _, err := Lower(x, Options{}); err != nil {
			t.Fatalf("%s: %v", core.ActionExprString(x), err)
		}
	}
}
