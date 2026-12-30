package golang_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang"
	"syntaxir.dev/sxir/internal/ir/code/exec/compose"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/flowplan"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
)

// The tests compare generated parsers with the engine.
func init() { enginetest.UseEngine() }

func TestMain(m *testing.M) { enginetest.Main(m) }

var lineState = common.GenOptions{Opt: map[string]int{golang.OperatorLineState: 1, golang.ReturnedOperators: 1, flowplan.PassRuleEnds: 0}}

var lineStates = []struct {
	name  string
	state compose.LineState
}{{"cut", compose.StateCut}, {"binding", compose.StateBind}, {"recovery", compose.StateRecover}, {"capture", compose.StateCapture}}

// TestOperatorLineStateMisjudged is the negative control of the judgement of each kind of state
// (StaticLine.Lacks): a parser whose lines are all judged to lack a cut, a binding or a recovery differs
// from the engine, and one whose lines with captures of their own are judged to lack them is not generated.
// A line without slots that writes the capture trail, as a repetition with a frame for each element does, has
// no control. The controls compare values, errors and units, not limits, traces or Documents. The test replaces
// the judgement, so it does not run beside another test.
func TestOperatorLineStateMisjudged(t *testing.T) {
	codegentest.NeedsBudgetControls(t)
	cases := codegentest.OperatorLineStateCases()
	of := map[compose.LineState]codegentest.Case{compose.StateCut: cases[3], compose.StateBind: cases[0], compose.StateRecover: cases[1], compose.StateCapture: cases[2]}
	for _, x := range lineStates {
		t.Run(x.name, func(t *testing.T) {
			wrong := 0
			defer golang.ReplaceLineLacks(func(_ *core.OpLine, lacks compose.LineState) compose.LineState {
				if lacks&x.state == 0 {
					wrong++
				}
				return lacks | x.state
			})()
			if x.state == compose.StateCapture {
				g, err := compiletest.Parse(of[x.state].Src)
				if err != nil {
					t.Fatal(err)
				}
				opts := lineState
				opts.Package, opts.Start = "p", "main"
				if _, err := codegentest.GenerateCode(t, g, opts); err == nil || !strings.Contains(err.Error(), "in a frame of 0 slots") {
					t.Errorf("a line with captures that is judged to have none: %v", err)
				}
			} else if m := codegentest.GeneratedParsersUnitsMismatches(t, "go", []codegentest.Case{of[x.state]}, lineState, nil); len(m) == 0 {
				t.Errorf("parsers whose lines are judged to lack a %s agree with the engine", x.name)
			}
			if wrong == 0 {
				t.Errorf("no line has a %s", x.name)
			}
		})
	}
}

// TestOperatorLineStateOfGrammars counts the lines of the Operators Rules of the grammars of the
// repository that lack each kind of state.
func TestOperatorLineStateOfGrammars(t *testing.T) {
	codegentest.NeedsBudgetControls(t)
	root := codegentest.ModuleRoot()
	for _, file := range []string{"examples/calculator/calc.sxir", "examples/minilang/minilang.sxir", "testdata/grammars/cel/cel.sxir",
		"testdata/grammars/cue/cue.sxir", "testdata/grammars/golang/golang.sxir", "testdata/grammars/python/python.sxir",
		"testdata/grammars/duckdb/duckdb.sxir", "testdata/grammars/typescript/typescript.sxir"} {
		src, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			t.Fatal(err)
		}
		g, err := compiletest.Parse(string(src))
		if err != nil {
			t.Fatal(err)
		}
		// The judgement is asked more than once for a line.
		seen := map[*core.OpLine]compose.LineState{}
		restore := golang.ReplaceLineLacks(func(l *core.OpLine, lacks compose.LineState) compose.LineState {
			seen[l] = lacks
			return lacks
		})
		opts := lineState
		opts.Package, opts.Start = "p", "main"
		_, err = codegentest.GenerateCode(t, g, opts)
		restore()
		if err != nil {
			t.Fatal(err)
		}
		var lacking [4]int
		for _, lacks := range seen {
			for i, x := range lineStates {
				if lacks&x.state != 0 {
					lacking[i]++
				}
			}
		}
		t.Logf("%s: of %d lines, %d lack a cut, %d a binding, %d a recovery, %d a capture", filepath.Base(file), len(seen), lacking[0], lacking[1], lacking[2], lacking[3])
		if len(seen) == 0 || lacking == [4]int{} {
			t.Errorf("%s: no line lacks any state", file)
		}
	}
}
