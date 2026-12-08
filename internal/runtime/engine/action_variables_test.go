package engine

import (
	"testing"

	checkpkg "syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/valuetest"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

func TestMemoActionVariables(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.ActionVariableCases {
		t.Run(c.Name, func(t *testing.T) {
			for _, disable := range []bool{false, true} {
				prog := mustCompile(t, c.Src, checkpkg.Options{DisableMemo: disable})
				if vars := prog.ByName["r"].Vars; len(vars) != 1 || vars[0] != "x" {
					t.Errorf("r variable dependencies: %v", vars)
				}
				for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
					for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
						opts := ParseOptions{Backend: backend, Unit: unit}
						input := c.Inputs[0]
						n, err := prog.ParseWith("main", input, opts)
						if err != nil || !n.IsValid() || nodes.D(nodes.Stored(n)).Len() != 1 || valuetest.Field(valuetest.At(nodes.D(nodes.Stored(n)).Elem(0)), "N") != 4 {
							t.Errorf("memo disabled=%v, %v/%v: got %v, %v; want N=4", disable, backend, unit, n, err)
						}
						doc, err := prog.NewDocumentWith("main", input, opts)
						if err != nil {
							t.Fatal(err)
						}
						for i := 0; i < 2; i++ {
							n, err := doc.Parse()
							if err != nil || !n.IsValid() || nodes.D(nodes.Stored(n)).Len() != 1 || valuetest.Field(valuetest.At(nodes.D(nodes.Stored(n)).Elem(0)), "N") != 4 {
								t.Errorf("Document parse %d, memo disabled=%v, %v/%v: got %v, %v; want N=4", i, disable, backend, unit, n, err)
							}
						}
					}
				}
			}
		})
	}
}

func TestDocumentActionVariableEdit(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `type V = { N int }
var n int
rule main = text:[a-z]+ #atomic {n := len($text)} r
rule r = "!" => V{N: n}`)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			doc, err := prog.NewDocumentWith("main", "a!", ParseOptions{Backend: backend, Unit: unit})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := doc.Parse(); err != nil {
				t.Fatal(err)
			}
			if err := doc.Edit(0, 1, "bb"); err != nil {
				t.Fatal(err)
			}
			n, err := doc.Parse()
			if err != nil || !n.IsValid() || valuetest.Field(valuetest.At(nodes.D(nodes.Stored(n)).Elem(1)), "N") != 2 {
				t.Errorf("%v/%v: got %v, %v; want edited N=2", backend, unit, n, err)
			}
		}
	}
}
