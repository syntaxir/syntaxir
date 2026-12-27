package opttest

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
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

// TestEmptyScopesFrames checks what the setting empty-scopes trades on the engines: with it on, the
// scopes without captures share the empty frame, and with it off each evaluation of one takes a
// frame of its own from the capture-frame stack, so a parse holds more frames at once, with the same
// result and units. The engines reuse the frames that ended calls give back, so the setting changes
// what a parse allocates only where it takes frames beyond the stack's capacity. Each engine parses
// the same input with the setting on and off, and the trace reports how many frames the parse holds
// when it enters each rule.
func TestEmptyScopesFrames(t *testing.T) {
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
		var held [2]int
		var results [2]string
		for i, on := range []bool{true, false} {
			p := progs[on]
			var units sxirruntime.ComputeReport
			n, err := p.ParseWith("", in, engine.ParseOptions{Backend: b, ComputeReport: &units})
			if err != nil {
				t.Fatalf("%v on=%t: %v", b, on, err)
			}
			results[i] = fmt.Sprintf("%s units=%d", codegentest.ResultJSON(n, err), units.Units)
			if _, err := p.ParseWith("", in, engine.ParseOptions{Backend: b, Trace: func(e engine.TraceEvent) {
				if e.Kind == engine.TraceEnter {
					held[i] = max(held[i], state.TraceParser(e).FramesTaken())
				}
			}}); err != nil {
				t.Fatalf("%v on=%t, traced: %v", b, on, err)
			}
		}
		if results[0] != results[1] {
			t.Errorf("%v: the setting off changes the result or the units:\n on  %s\n off %s", b, results[0], results[1])
		}
		t.Logf("%v: at most %d frames held with empty-scopes on, %d off", b, held[0], held[1])
		if held[1] <= held[0] {
			t.Errorf("%v: at most %d frames held with the setting off, not more than the %d with it on", b, held[1], held[0])
		}
	}
}
