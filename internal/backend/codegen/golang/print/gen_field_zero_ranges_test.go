package print_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// fieldZeroRangeCases read fields that a constructor left unset and carry the values of fields into new
// structs, on the direct path of the typed library.
var fieldZeroRangeCases = []codegentest.Case{
	// An unset tuple field reads as the tuple of the zero values of its elements: a struct element is the
	// struct with no field set, and a list element the empty list, also inside a nested tuple and in a
	// field of an unset struct field.
	{Name: "unset tuple of a struct", Src: `type In = { A int }
type X = { T (In, int); L []In; I In }
type R = { N int; I In; J In; K *In; M int }
rule main R = x:inner => R{N: $x.T[0].A + $x.T[1], I: $x.T[0], J: $x.I, K: $x.I, M: len($x.L)}
rule inner X = "a" => X{}`, Inputs: []string{"a"}},
	{Name: "unset tuple of a list and a tuple", Src: `type X = { T ([]int, (int, string)) }
type R = { N int; L []int; S string }
rule main R = x:inner => R{N: len($x.T[0]), L: $x.T[0], S: $x.T[1][1]}
rule inner X = "a" => X{}`, Inputs: []string{"a"}},
	{Name: "unset tuples carried", Src: `type In = { A int }
type In2 = { B In; C []int; D (In, int); E *int; F string }
type X = { I In2; T (In, int); U (*int, []string); Ls [](In, int) }
type R = { N int; L []int; D (In, int); T (In, int); B In; E *int; U (*int, []string); V *int; W []string; I2 In2; Ls [](In, int) }
rule main R = x:inner => R{N: $x.I.B.A, L: $x.I.C, D: $x.I.D, T: $x.T, B: $x.I.B, E: $x.I.E, U: $x.U, V: $x.U[0], W: $x.U[1], I2: $x.I, Ls: $x.Ls}
rule inner X = "a" => X{}`, Inputs: []string{"a"}},
	// The zero value of an unset tuple field has the range of the action that reads it, which a struct made
	// of it covers; a set tuple field keeps its own.
	{Name: "range of an unset tuple", Src: `type X = { T (int, int) }
type P = { T (int, int) }
type R = { P P; Q P }
rule main R = "-" x:inner y:set "b" => R{P: P{T: $x.T}, Q: P{T: $y.T}}
rule inner X = "a" => X{}
rule set X = "c" => X{T: (1, 2)}`, Inputs: []string{"-acb"}},
	// A list carried from a field of _, of a join without an interface or of an optional list keeps the
	// range it had where it was made, as does one in an optional tuple, in an optional list element and in
	// a tuple element of type _.
	{Name: "ranges of open and optional fields", Src: `type X = { Any _; U []node[string] | node[string]; O *[]node[string] }
type P = { Any _ }
type P2 = { U []node[string] | node[string] }
type P3 = { O *[]node[string] }
type R = { P P; P2 P2; P3 P3 }
rule main R = "-" x:inner "bb" => R{P: P{Any: $x.Any}, P2: P2{U: $x.U}, P3: P3{O: $x.O}}
rule inner X = ws:word+ => X{Any: $ws.Value, U: $ws.Value, O: $ws.Value}
rule word node[string] = w:([c-z]+ #atomic) " " => $w`, Inputs: []string{"-cd ef bb", "-cd bb"}},
	{Name: "ranges of nested fields", Src: `type X = { A _; B *(int, []node[string]); C []*[]node[string]; D (_, int); L [][]int; M *(int, int) }
type P = { A _ }
type Q = { B *(int, []node[string]) }
type S = { C []*[]node[string] }
type U = { D (_, int) }
type T = { E []int }
type V = { M *(int, int) }
type R = { P P; Q Q; S S; U U; T T; V V }
rule main R = "-" x:inner "bb" => R{P: P{A: $x.A}, Q: Q{B: $x.B}, S: S{C: $x.C}, U: U{D: $x.D}, T: T{E: $x.L[1]}, V: V{M: $x.M}}
rule inner X = ws:word+ => X{A: list($ws.Value, $ws.Value), B: (1, $ws.Value), C: list($ws.Value), D: (list($ws.Value), 2), L: list(list(1), map($ws.Value, (w) => 2)), M: (1, 2)}
rule word node[string] = w:([c-z]+ #atomic) " " => $w`, Inputs: []string{"-cd ef bb"}},
}

// openJoinCases convert values to a join with an open node member, node[_], on the direct path of the
// typed library.
var openJoinCases = []codegentest.Case{
	// A string node, a list and a tuple that no other member takes are the open member's node of any
	// value, whatever the type of the value inside it, as on the converting path.
	{Name: "open node member", Src: `type Item = { V string }
type K ~ Item | node[_]
type R = { C []K }
rule main R = ks:kel* => R{C: $ks.Value}
rule kel K = item / lst / tup / str
rule item Item = "i" t:[a-z] => Item{V: text($t)}
rule lst = "[" xs:item* "]" => $xs
rule tup = "<" t:([a-z] item) ">" => $t
rule str = "'" s:[a-z] => $s`, Inputs: []string{"ia'b[ic]<did>", ""}},
}

// Unset fields read and carried fields convert on the direct path as on the converting path and as the
// engine gives them.
func TestGeneratedTypedFieldZerosAndRanges(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedTypedFieldZerosAndRanges)
}

func testGeneratedTypedFieldZerosAndRanges(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	codegentest.GeneratedTypesCorpus(t, goBin, fieldZeroRangeCases, codegentest.ConvertRoute(), len(fieldZeroRangeCases))
}

// Values of a join with an open node member convert on the direct path to the members, with the
// dynamic types, that the converting path gives them.
func TestGeneratedTypedOpenJoinMembers(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, func(t *testing.T) {
		if testing.Short() {
			t.Skip("builds generated code")
		}
		goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
		if _, err := os.Stat(goBin); err != nil {
			t.Skip("go command not found")
		}
		codegentest.GeneratedTypesCorpus(t, goBin, openJoinCases, codegentest.ConvertRoute(), len(openJoinCases))
	})
}
