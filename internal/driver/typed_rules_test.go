package driver

import (
	"context"
	"errors"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/libsrc"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/typedlower"
	"syntaxir.dev/sxir/internal/driver/result"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/tval"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/pass/pipe"
	"syntaxir.dev/sxir/internal/testing/pipetest"
)

// redirectRule and redirectAction are steps that make the first call of a lowered table whose value is an A call
// the function of a call whose value is a B: a rule, and the typed function of an action. The types that the call
// names stay, so the module is well formed and only the check of the table against the functions that it calls
// finds the break.
var (
	redirectRule = redirectCall("test-redirect-rule", func(c, to *code.Call) bool {
		x, ok := c.Imm.(prim.RuleCall)
		y, is := to.Imm.(prim.RuleCall)
		if !ok || !is || x.Static != "A" || y.Static != "B" {
			return false
		}
		x.Rule = y.Rule
		c.Imm = x
		return true
	})
	redirectAction = redirectCall("test-redirect-action", func(c, to *code.Call) bool {
		x, ok := c.Imm.(tval.Eval)
		y, is := to.Imm.(tval.Eval)
		if !ok || !is || x.Type != "A" || y.Type != "B" {
			return false
		}
		x.Action.Action = y.Action.Action
		c.Imm = x
		return true
	})
)

// redirectCall returns the step name, which runs redirect on each pair of calls of the table until it returns true.
func redirectCall(name string, redirect func(c, to *code.Call) bool) *pipe.Pass[*plandata.Table[code.Exec], *plandata.Table[code.Exec]] {
	return pipe.New(pipe.Def[*plandata.Table[code.Exec], *plandata.Table[code.Exec]]{
		Decl: pipe.Decl{Name: name, Test: true, Obligation: "none: it breaks the table on purpose"},
		In:   plandata.ExecTable, Out: plandata.ExecTable,
		Run: func(_ *pipe.Ctx[*plandata.Table[code.Exec]], t *plandata.Table[code.Exec]) (*plandata.Table[code.Exec], pass.PreservedSet, error) {
			var calls []*code.Call
			for _, f := range t.Module.Module().Funcs {
				code.Walk(f.Body, nil, func(x code.Expr) {
					if c, ok := x.(*code.Call); ok {
						calls = append(calls, c)
					}
				})
			}
			for _, c := range calls {
				for _, to := range calls {
					if redirect(c, to) {
						// The verifier of the module does not see the break.
						return t, pass.PreserveNone(), code.ExecStage.Verify(t.Module)
					}
				}
			}
			return t, pass.PreserveNone(), errors.New("no call to redirect")
		},
	})
}

// TestTypedRulesCallsAreVerified checks that the verification after every pass finds a call in a table lowered by
// typed-rules, and in its traced copy, that does not fit the function that it calls: a rule call of a rule of
// another type, and a call of the typed function of an action of another type. The verifier of the module alone
// accepts both tables.
func TestTypedRulesCallsAreVerified(t *testing.T) {
	t.Parallel()
	p, err := checkSource(t, `type A = { X string }
type B = { Y string }
type Out = { P A; Q B }
@start
rule main Out = p:a q:b $$ => Out{P: $p, Q: $q}
rule a A = "a" => A{X: "a"}
rule b B = "b" => B{Y: "b"}
`, common.CompileOptions{}, "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := GenSettings(common.GenOptions{Opt: map[string]int{typedlower.TypedLowering: 1}})
	if err != nil {
		t.Fatal(err)
	}
	lowered := map[string]*plandata.Table[code.Exec]{}
	watch := &pipetest.Watch{Units: true, Fn: func(e pipe.Event, r *pipe.Result) {
		if x, ok := r.Unit.(*plandata.Table[code.Exec]); ok && e.Step.Name == typedlower.PassRules && len(x.Module.Module().Statics) > 0 {
			lowered[e.Label.Table] = x
		}
	}}
	tg := Target{Backend: result.Go, Gen: common.GenOptions{Module: "example.com/p", Lib: common.LibEmbed, LibGo: libsrc.FS, Types: true, TypedOnly: true, Observability: true}}
	if _, err := Compile(context.Background(), p, Options{Settings: s, Debug: common.Debug{VerifyEach: true}, Observers: []pipe.Observer{watch}}, tg); err != nil {
		t.Fatal(err)
	}
	if len(lowered) != 2 {
		t.Fatalf("typed-rules lowered %d tables, want the typed table and its traced copy", len(lowered))
	}
	for label, table := range lowered {
		for _, c := range []struct {
			step *pipe.Pass[*plandata.Table[code.Exec], *plandata.Table[code.Exec]]
			want string
		}{
			{redirectRule, "call of " + prim.OpCallRule + ": the rule "},
			{redirectAction, "call of " + tval.OpEval + ": the action "},
		} {
			_, err := pipe.Execute(context.Background(), &pipe.Run{VerifyEach: true}, pipe.Of(c.step), plandata.ExecTable.Copy(table))
			if err == nil || !strings.Contains(err.Error(), c.step.Name()) || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s: %v, want an error that names the step %s and the %s", label, err, c.step.Name(), c.want)
			}
		}
	}
}
