package engine

import (
	"encoding/binary"
	"hash/crc32"
	"strings"
	"testing"

	checkpkg "syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/valuetest"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// constructorGrammar builds text structs in typed list constructors, through an alias too.
const constructorGrammar = `type Int = { Text string }
type Alias ~ Int
type Values = { Items []Int; Nested [][]Int; Maybe []*Int; Default Int; Empty []Int }
rule main Values = v1:"😀" => Values{Items: []Int{Int{Text: "0"}, Alias{Text: text($v1)}}, Nested: [][]Int{[]Int{}, []Int{Int{Text: "1"}}}, Maybe: []*Int{nil, Int{Text: "2"}}, Default: Int{Text: "0"}, Empty: []Int{}}
`

func TestTypedNodeConstructors(t *testing.T) {
	t.Parallel()
	const source = constructorGrammar
	g, err := parseTest(source)
	if err != nil {
		t.Fatal(err)
	}
	data, err := ast.MarshalJSON(g)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := ast.DecodeJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []*ast.Grammar{g, decoded} {
		p, err := Compile(input, checkpkg.Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			var want string
			for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
				n, err := p.ParseWith("main", "😀", ParseOptions{Backend: backend, Unit: unit})
				if err != nil {
					t.Fatal(err)
				}
				got := codegentest.ResultJSON(n, nil)
				if want == "" {
					want = got
				} else if got != want {
					t.Fatalf("%s/%s differs: %s / %s", backend, unit, got, want)
				}
				items := n.Field("Items")
				if items.Len() != 2 || items.Elem(0).Kind() != value.KindStruct || items.Elem(0).Field("Text").Value() != "0" || items.Elem(1).Field("Text").Value() != "😀" || items.Elem(1).Type() != "Int" {
					t.Fatal(got)
				}
				end := int32(1)
				if unit == sxirinput.Bytes {
					end = 4
				}
				if nodes.D(nodes.Stored(items)).Start != 0 || nodes.D(nodes.Stored(items)).End != end || nodes.D(valuetest.At(nodes.D(nodes.Stored(items)).Elem(0))).Start != 0 || nodes.D(valuetest.At(nodes.D(nodes.Stored(items)).Elem(0))).End != end {
					t.Fatal(got)
				}
				maybe := n.Field("Maybe")
				if nodes.D(nodes.Stored(maybe)).Len() != 2 || valuetest.At(nodes.D(nodes.Stored(maybe)).Elem(0)) != nil {
					t.Fatal(got)
				}
				empty := n.Field("Empty")
				if !empty.IsValid() || nodes.D(nodes.Stored(empty)).Len() != 0 || nodes.D(nodes.Stored(empty)).Start != 0 || nodes.D(nodes.Stored(empty)).End != 0 {
					t.Fatal(got)
				}
			}
		}
		unchanged, err := ast.MarshalJSON(input)
		if err != nil || string(unchanged) != string(data) {
			t.Fatalf("constructor compilation changed AST: %v", err)
		}
	}
}

func TestNodeConstructorCompiledVersions(t *testing.T) {
	t.Parallel()
	for _, mode := range valueModes {
		p := mustCompile(t, constructorGrammar)
		data, err := p.Marshal("main", mode)
		if err != nil || data[isaOffset] != bytecode.ISAVersion {
			t.Fatalf("constructor ISA: %v", err)
		}
		loaded, _, err := LoadProgram(data)
		if err != nil {
			t.Fatal(err)
		}
		for _, backend := range []Backend{Bytecode, BytecodeIterative} {
			for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
				opts := ParseOptions{Backend: backend, Unit: unit}
				if got, want := codegentest.ResultJSON(loaded.ParseWith("main", "😀", servedBy(mode, opts))), codegentest.ResultJSON(p.ParseWith("main", "😀", opts)); got != want {
					t.Fatalf("loaded constructors: %s / %s", got, want)
				}
			}
		}
		data[isaOffset] = bytecode.ISAVersion - 1
		binary.LittleEndian.PutUint32(data[len(data)-4:], crc32.ChecksumIEEE(data[:len(data)-4]))
		if _, _, err := LoadProgram(data); err == nil || !strings.Contains(err.Error(), "compile the grammar again") {
			t.Fatalf("wrong ISA accepted: %v", err)
		}
		module := *p.Module()
		module.Actions = cloneActions(module.Actions)
		mutated := false
		for i := range module.Actions {
			if x := module.Actions[i].Structs; len(x) > 0 {
				x[0].Type = module.Rules[0].Name // a rule, not a struct type
				mutated = true
				break
			}
		}
		if !mutated {
			t.Fatal("no struct literal in the action code")
		}
		if err := program.ValidateModule(&module); err == nil || !strings.Contains(err.Error(), "is not a struct type") {
			t.Fatalf("invalid struct literal type accepted: %v", err)
		}
	}
	for _, source := range []string{`rule main = "x"`, `rule main = v1:"x" => []node[string]{$v1}`} {
		p := mustCompile(t, source)
		data, err := p.MarshalBinary("main")
		if err != nil || data[isaOffset] != bytecode.ISAVersion {
			t.Fatalf("unchanged/list-only ISA: %v", err)
		}
	}
}
