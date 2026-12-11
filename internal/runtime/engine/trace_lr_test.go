package engine

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// A wrapper can return a growing seed without examining another character.
// Its dependency range must still include the input consumed by that seed.
func TestTraceLeftRecursionSeedRange(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		`rule main = expr $$
rule expr = step / seed
rule step = expr
rule seed = "é"`,
		`rule main = expr $$
rule expr = step / seed
rule step = expr "é"
rule seed = ""`,
	} {
		prog := mustCompile(t, src)
		for _, input := range []string{"", "é", "éé", "é?"} {
			for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
				for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
					for _, recognize := range []bool{false, true} {
						o := ParseOptions{Unit: unit, Backend: backend, Recognize: recognize}
						checkTrace(t, prog, "main", input, o)
						o.Trace = func(e TraceEvent) {
							if e.Kind == TraceExit && e.Matched && e.Examined < e.End {
								t.Errorf("%v/%v %q: %s seed range ends at %d, examined %d", backend, unit, input, e.Rule, e.End, e.Examined)
							}
						}
						prog.ParseWith("main", input, o)
					}
				}
			}
			checkTraceDocument(t, prog, input)
		}
	}
}

func TestGrowingSeedDependencyBounds(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		src, input string
		behind     bool
	}{
		{`rule main = "!" expr "xy" $$
rule expr = step / seed
rule step = expr
rule seed = "é" &"xy"`, "!éxy", false},
		{`rule main = "\n" expr $$
rule expr = step / seed
rule step = expr
rule seed = ^ "é"`, "\né", true},
	} {
		prog := mustCompile(t, c.src)
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
				for _, recognize := range []bool{false, true} {
					seen := false
					o := ParseOptions{Unit: unit, Backend: backend, Recognize: recognize}
					o.Trace = func(e TraceEvent) {
						if e.Kind != TraceExit || e.Rule != "expr" || !e.Memo || !e.Matched {
							return
						}
						seed, found := state.TraceParser(e).TraceGrowingSeed(state.MemoKey{Rule: prog.ByName["expr"].ID, Pos: e.Pos})
						if !found || !seed.Growing || !seed.Ok {
							t.Fatal("successful growing seed is not available")
						}
						seen = true
						if c.behind {
							if seed.From != 0 {
								t.Errorf("line-start dependency from=%d, want 0", seed.From)
							}
						} else if int(seed.Examined) != int(e.End)+2 || int(e.Examined) != int(e.End)+2 {
							t.Errorf("lookahead dependency seed=%d, trace=%d, want %d", seed.Examined, e.Examined, e.End+2)
						}
					}
					if _, err := prog.ParseWith("main", c.input, o); err != nil {
						t.Fatal(err)
					}
					if !seen {
						t.Fatal("successful seed path was not exercised")
					}
					checkTrace(t, prog, "main", c.input, o)
				}
			}
		}
		checkTraceDocument(t, prog, c.input)
	}
}

// TestTraceGrowingSeedUnits pins the positions that TraceGrowingSeed reports: in the position unit of
// the parse, not in bytes, on a non-ASCII input whose seed "é" is two bytes and one character.
func TestTraceGrowingSeedUnits(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = "!" expr "xy" $$
rule expr = step / seed
rule step = expr
rule seed = "é" &"xy"`)
	for _, c := range []struct {
		unit             sxirinput.PositionUnit
		wantEnd, wantExa int
	}{
		{sxirinput.CodePoints, 2, 4},
		{sxirinput.Bytes, 3, 5},
	} {
		found := false
		o := ParseOptions{Unit: c.unit, Backend: Bytecode}
		o.Trace = func(e TraceEvent) {
			if e.Kind != TraceExit || e.Rule != "expr" || !e.Memo || !e.Matched {
				return
			}
			seed, ok := state.TraceParser(e).TraceGrowingSeed(state.MemoKey{Rule: prog.ByName["expr"].ID, Pos: e.Pos})
			if !ok {
				t.Fatal("no growing seed")
			}
			found = true
			if int(seed.End) != c.wantEnd || int(seed.Examined) != c.wantExa || e.Examined != c.wantExa {
				t.Errorf("%v: seed end %d examined %d, trace examined %d; want end %d examined %d",
					c.unit, seed.End, seed.Examined, e.Examined, c.wantEnd, c.wantExa)
			}
		}
		if _, err := prog.ParseWith("main", "!éxy", o); err != nil {
			t.Fatal(err)
		}
		if !found {
			t.Fatalf("%v: successful seed not traced", c.unit)
		}
	}
}
