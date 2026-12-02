package opttest

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// operatorMemoryGrammar is an Operators Rule with one span-valued operator whose action is act.
func operatorMemoryGrammar(act string) string {
	return "type P = { L _; R _ }\nrule main = e !.\nrule e = #operators {\n    operand [0-9]\n    level { infix left \"+\" => " + act + " }\n}\n"
}

// TestOperatorTerminalsAddNoMemory checks that the setting operator-terminals adds no memory: on every
// engine and in both position units, the memory that a parse counts (the smallest Memory limit under
// which it succeeds) with the setting on is at most that with it off, for an action that reads $op and
// for one that does not, and below it on a long chain of operators for the action that does not, whose
// operators then build no node. An action that reads $op builds the node of each operator it applies
// either way: the carry of the loop selects each operator once, so no selection is repeated whose node
// the setting could save. testing.AllocsPerRun shows the
// same for the allocations of the closure engine. The engine tests compare the values themselves.
func TestOperatorTerminalsAddNoMemory(t *testing.T) {
	off, err := pass.Settings{}.With(elaborate.OperatorTerminals, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, act := range []string{"P{L: $op, R: $rhs}", "$lhs"} {
		g, err := compiletest.Parse(operatorMemoryGrammar(act))
		if err != nil {
			t.Fatal(err)
		}
		var progs [2]*engine.Program
		for k, s := range []pass.Settings{{}, off} {
			if progs[k], err = entry.Compile(g, entry.Options{Settings: s}); err != nil {
				t.Fatal(err)
			}
		}
		for _, n := range []int{8, 64, 512} {
			in := "1" + strings.Repeat("+1", n)
			for _, u := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
				for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
					var mem [2]uint64
					for k, prog := range progs {
						mem[k] = parseMemory(t, func(limit uint64) error {
							_, err := prog.ParseWith("", in, engine.ParseOptions{Backend: b, Unit: u, Limits: runtime.Limits{Compute: runtime.Unlimited, Memory: limit}})
							return err
						})
					}
					if mem[0] > mem[1] || n == 512 && act == "$lhs" && mem[0] == mem[1] {
						t.Errorf("%s, %d operators, %v, %v: memory %d with %s on, %d off", act, n, u, b, mem[0], elaborate.OperatorTerminals, mem[1])
					}
				}
			}
			var allocs [2]float64
			for k, prog := range progs {
				allocs[k] = testing.AllocsPerRun(20, func() {
					if _, err := prog.ParseWith("", in, engine.ParseOptions{Backend: engine.Closure}); err != nil {
						t.Fatal(err)
					}
				})
			}
			if allocs[0] > allocs[1] {
				t.Errorf("%s, %d operators: %v allocations with %s on, %v off", act, n, allocs[0], elaborate.OperatorTerminals, allocs[1])
			}
		}
	}
}

// parseMemory returns the smallest Memory limit under which parse succeeds, by bisection: the count of
// a parse only grows, so the parse succeeds exactly when the limit is at least its final count.
func parseMemory(t *testing.T, parse func(limit uint64) error) uint64 {
	t.Helper()
	if err := parse(runtime.Unlimited - 1); err != nil {
		t.Fatalf("parse with the largest finite limit: %v", err)
	}
	lo, hi := uint64(0), uint64(1<<40)
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if parse(mid) == nil {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}
