package state

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/ir/code/exec/conform"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestEngineValuePushTable runs the push table (conform.PushCases) on the engine's compositions push and
// pushItems (actionPush and actionPushItems, printed from Exec IR): through Push, which the backends call, and
// pushItems itself, without the step that PushElems charges for each argument of concat.
func TestEngineValuePushTable(t *testing.T) {
	for _, controlled := range []bool{false, true} {
		prog := &SharedProgram{}
		InitSharedProgram(prog, compiletest.Program(t, "@start\nrule main = \"a\"\n", check.Options{}).Runtime())
		p := &Parser{Prog: prog, Input: NewInput(conform.BuiltinInput, input.Bytes)}
		if controlled {
			p.Control = NewBudgetControl(nil, runtime.Limits{Compute: 1 << 62})
		}
		c := &EvalCtx{P: p}
		one, _ := element(c, "list", 1)
		two, _ := element(c, "list", 2)
		vals := map[string]any{
			conform.MemberNil:     nil,
			conform.MemberInt:     1,
			conform.BuiltinString: "ab",
			conform.BuiltinBool:   true,
			conform.MemberList:    c.ListNode(nil),
			conform.BuiltinPair:   c.ListNode([]*valueimpl.Node{one, two}),
			conform.BuiltinFunc:   builtinFunc{},
		}
		// The engine's pushItems counts no unit: the code of an action counts the elements that
		// concat builds itself (UNITSOF, units.items), which TestEngineLogicalUnitsActions checks. So the
		// table's units, which a target whose pushItems counts them charges, are not checked here, and
		// under limit controls the composition must count nothing.
		err := conform.RunPushes("engine", false, func(call, v string) (string, int, int) {
			base := len(p.KidStack)
			var before uint64
			if controlled {
				before = p.Control.Used
			}
			var err error
			if call == conform.CallPush {
				err = c.Push(conform.PushFn(call), vals[v])
			} else {
				err = p.actionPushItems(c, 0, conform.PushFn(call), vals[v])
			}
			if controlled {
				if units := p.Control.Used - before; units != 0 {
					t.Errorf("%s(%s): counted %d units, want 0", call, v, units)
				}
			}
			units := 0
			pushed := slices.Clone(p.KidStack[base:])
			p.DropKids(base)
			if err != nil {
				return "error: " + err.Error(), len(pushed), units
			}
			if call == conform.CallPush {
				if len(pushed) != 1 || pushed[0] == nil {
					return "nil", len(pushed), units
				}
				return engineMemberCanon(pushed[0]), len(pushed), units
			}
			return engineMemberCanon(c.ListNode(pushed)), len(pushed), units
		})
		if err != nil {
			t.Errorf("controlled=%v: %v", controlled, err)
		}
	}
}
