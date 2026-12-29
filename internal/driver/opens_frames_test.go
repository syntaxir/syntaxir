package driver_test

import (
	"context"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/libsrc"
	tslib "syntaxir.dev/sxir/internal/backend/codegen/typescript/lib"
	"syntaxir.dev/sxir/internal/driver"
	"syntaxir.dev/sxir/internal/driver/result"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/middleend/execlower/execdata"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/internal/pass/pipe"
	"syntaxir.dev/sxir/internal/testing/pipetest"
)

// opensFramesGrammar has a rule of each kind that execdata.OpensFrames decides: caller opens no frame of
// its own although a rule it calls does, looped repeats captures, outlined holds its repetition in a part
// that the TypeScript pipeline runs as a function of its own, ops is an Operators Rule, and plain has
// neither.
const opensFramesGrammar = `@start
rule main = caller looped outlined ops plain !.
rule caller = caller "!" / looped
rule looped = looped "?" / "[" (a:"x" b:";")* "]"
rule outlined = "1" [a] [b] [c] (x:"y" z:";")* [d] [e] [f] [g] [h] "." / "2" [a] [b] [c] (x:"y" z:";")* [d] [e] [f] [g] [h] "."
rule ops = #operators {
  operand n
  level { infix left "+" => $lhs }
}
rule n = d:[0-9]+ => $d
rule plain = plain "." / "p"
`

// OpensFrames is true of a rule whose own body, with the parts that it calls outlined, opens capture
// frames, and false of one whose callees alone do: an invocation that the printers take for false marks
// no frames, so a wrong false leaves the frames of each invocation in use.
func TestOpensFrames(t *testing.T) {
	t.Parallel()
	g, err := parser.Parse(opensFramesGrammar)
	if err != nil {
		t.Fatal(err)
	}
	p, err := driver.Check(g, common.CompileOptions{}, "")
	if err != nil {
		t.Fatal(err)
	}
	speed, err := driver.GenSettings(common.GenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	gen := common.GenOptions{Module: "example.com/p", Lib: common.LibImport, LibModule: "./lib", LibGo: libsrc.FS, TSLib: tslib.FS, Types: true}
	for _, c := range []struct {
		backend driver.Backend
		table   string
	}{{result.Go, "typed"}, {result.TypeScript, "rules"}} {
		var tables *execdata.Tables
		w := &pipetest.Watch{Units: true, Fn: func(_ pipe.Event, r *pipe.Result) {
			if u, ok := r.Unit.(*execdata.Tables); ok {
				tables = u
			}
		}}
		o := driver.Options{Settings: speed, Observers: []pipe.Observer{w}}
		if _, err := driver.Compile(context.Background(), p, o, driver.Target{Backend: c.backend, Gen: gen}); err != nil {
			t.Fatal(err)
		}
		table := tables.Table(c.table)
		got := map[string]bool{}
		outlines := false
		for _, s := range table.Plan.Funcs {
			// An Operators Rule has no body of its own, only the functions of its skip and lines.
			if s.Key.Use != plandata.RuleBody && s.Key.Use != plandata.OperatorsLine {
				continue
			}
			name := s.Func.Rule.Name
			got[name] = execdata.OpensFrames(table, s.Key.Rule)
			if name == "outlined" {
				l, ok := execdata.Func(table, s.Key)
				if !ok {
					t.Fatalf("%s: no function of the body of outlined", c.backend)
				}
				direct, calls := false, false
				code.Walk(l.Func.Body, nil, func(e code.Expr) {
					if call, ok := e.(*code.Call); ok {
						direct = direct || call.Callee == prim.OpNewFrame
						calls = calls || call.Callee == prim.OpCallOutline
					}
				})
				outlines = calls && !direct
			}
		}
		want := map[string]bool{"main": false, "caller": false, "looped": true, "ops": true, "plain": false}
		// Only TypeScript outlines, and only its table keeps the captures of outlined: the typed
		// value of the rule holds none, so the typed table opens no frame for them.
		if c.backend == result.TypeScript {
			want["outlined"] = true
		}
		for name, want := range want {
			if opens, ok := got[name]; !ok || opens != want {
				t.Errorf("%s: OpensFrames of %s = %t (planned %t), want %t", c.backend, name, opens, ok, want)
			}
		}
		if c.backend == result.TypeScript && !outlines {
			t.Errorf("the body of outlined does not open its frame in an outlined part only")
		}
	}
}
