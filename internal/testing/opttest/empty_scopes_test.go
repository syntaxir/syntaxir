package opttest

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// emptyScopes has scopes without captures that open frames on every match: the lines of an Operators
// Rule, and a left-recursion leader, whose calls go through the call protocol.
const emptyScopes = `@start
rule main = (e ";" l ";")* !.
rule e = #operators {
    operand "a"
    operand "(" e ")"
    level { infix left "+" }
}
rule l = l "b" / "b"
`

// TestEmptyScopesAllocations checks what the setting empty-scopes trades on the engines: with it on,
// the scopes without captures share the empty frame, and with it off each evaluation of one opens a
// frame of its own, so a parse allocates more, with the same result and units. Each engine parses
// the same input with the setting on and off.
func TestEmptyScopesAllocations(t *testing.T) {
	g, err := compiletest.Parse(emptyScopes)
	if err != nil {
		t.Fatal(err)
	}
	off, err := pass.Settings{}.With("empty-scopes", 0)
	if err != nil {
		t.Fatal(err)
	}
	progs := map[bool]*engine.Program{}
	for on, s := range map[bool]pass.Settings{true: {}, false: off} {
		if progs[on], err = entry.Compile(g, entry.Options{Settings: s}); err != nil {
			t.Fatal(err)
		}
	}
	in := strings.Repeat("a+(a+a)+a;bbb;", 400)
	for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		var allocs [2]float64
		var results [2]string
		for i, on := range []bool{true, false} {
			p := progs[on]
			var units uint64
			n, err := p.ParseWith("", in, engine.ParseOptions{Backend: b, ComputeReport: &units})
			if err != nil {
				t.Fatalf("%v on=%t: %v", b, on, err)
			}
			results[i] = fmt.Sprintf("%s units=%d", codegentest.ResultJSON(n, err), units)
			allocs[i] = testing.AllocsPerRun(5, func() {
				if _, err := p.ParseWith("", in, engine.ParseOptions{Backend: b}); err != nil {
					t.Fatal(err)
				}
			})
		}
		if results[0] != results[1] {
			t.Errorf("%v: the setting off changes the result or the units:\n on  %s\n off %s", b, results[0], results[1])
		}
		t.Logf("%v: %.0f allocations with empty-scopes on, %.0f off", b, allocs[0], allocs[1])
		if allocs[1] <= allocs[0] {
			t.Errorf("%v: %.0f allocations with the setting off, not more than the %.0f with it on", b, allocs[1], allocs[0])
		}
	}
}
