package state

import (
	"testing"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/ir/code/exec/conform"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// engineFieldType returns the type of a cast of the table as the engine declares it.
func engineFieldType(t *conform.CastType) *program.FieldType {
	f := &program.FieldType{Kind: t.Kind, Name: t.Name}
	if t.Elem != nil {
		f.Elem = engineFieldType(t.Elem)
	}
	for _, a := range t.Alts {
		f.Alts = append(f.Alts, engineFieldType(a))
	}
	return f
}

// TestEngineValueCastTable runs the cast table (conform.CastCases) on the engine's compositions conforms,
// valueConforms, elemsConform and tupleConform (actionConforms and the functions it calls, printed from Exec
// IR), through FieldConforms, which the backends call to check a cast.
func TestEngineValueCastTable(t *testing.T) {
	for _, controlled := range []bool{false, true} {
		src := "type S = { F int }\ntype T = { F int }\n@start\nrule main = \"a\"\n"
		prog := &SharedProgram{}
		InitSharedProgram(prog, compiletest.Program(t, src, check.Options{}).Runtime())
		p := &Parser{Prog: prog, Input: NewInput(conform.BuiltinInput, input.Bytes)}
		if controlled {
			p.Control = NewBudgetControl(nil, runtime.Limits{Compute: 1 << 62})
		}
		c := &EvalCtx{P: p}
		var build func(v conform.CastValue) any
		build = func(v conform.CastValue) any {
			text := func() *valueimpl.Node {
				return p.NewNode(valueimpl.NewString(valueimpl.MatchKind, 2, 4, "xyz", valueimpl.FlagTerminal))
			}
			elems := func() []*valueimpl.Node {
				var out []*valueimpl.Node
				for _, e := range v.Elems {
					if e.Kind == "nilnode" {
						out = append(out, nil)
						continue
					}
					n, err := element(c, "list", build(e))
					if err != nil {
						t.Fatal(err)
					}
					out = append(out, n)
				}
				return out
			}
			switch v.Kind {
			case "nil":
				return nil
			case "nilnode":
				return (*valueimpl.Node)(nil)
			case "int":
				return 1
			case "string":
				return "s"
			case "bool":
				return true
			case "text":
				return text()
			case "tuple":
				return p.NewNode(valueimpl.NewData(valueimpl.SeqKind, 2, 5, 0).WithElems([]*valueimpl.Node{text(), text()}))
			case "rep":
				return p.NewNode(valueimpl.NewData(valueimpl.ListKind, 2, 5, 0).WithElems([]*valueimpl.Node{text(), text()}))
			case "err":
				return p.NewNode(valueimpl.NewString(valueimpl.ErrorKind, 2, 4, "x", valueimpl.FlagTerminal))
			case "missing":
				return p.NewNode(valueimpl.NewData(valueimpl.MissingKind, 2, 2, 0))
			case "struct":
				n, err := c.NewStruct(v.Name, nil, nil)
				if err != nil {
					t.Fatal(err)
				}
				return n
			case "box":
				n, err := element(c, "list", 1)
				if err != nil {
					t.Fatal(err)
				}
				return n
			case "list":
				return c.ListNode(elems())
			case "tupleValue":
				return c.TupleNode(elems())
			}
			panic("no value " + v.Kind)
		}
		// The engine counts one unit for each element that the cast examines, the steps of the table. The
		// reference build has no budget controls to count them, so there only the results are checked.
		err := conform.RunCasts("engine", controlled && BudgetControlsEnabled, func(typ *conform.CastType, v conform.CastValue) (bool, int) {
			val := build(v)
			var before uint64
			if controlled {
				before = p.Control.Used
			}
			ok := p.FieldConforms(engineFieldType(typ), val)
			if !controlled {
				return ok, 0
			}
			return ok, int(p.Control.Used - before)
		})
		if err != nil {
			t.Errorf("controlled=%v: %v", controlled, err)
		}
	}
}
