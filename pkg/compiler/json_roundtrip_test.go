package compiler_test

import (
	"fmt"
	"reflect"
	"testing"

	"syntaxir.dev/sxir/pkg/compiler"
	"syntaxir.dev/sxir/pkg/grammar"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	"syntaxir.dev/sxir/pkg/runtime"
)

// jsonRoundTripCases are grammars whose AST, encoded as JSON and decoded, must compile to a parser
// that parses as the parser of the AST itself (Grammar JSON, Source-Only AST Nodes). share, when
// it is not -1, makes item to of the body of the first rule the same node as item share, so that
// the AST shares a subtree that the decoded AST copies; the source text gives the AST with
// copies.
var jsonRoundTripCases = []struct {
	src       string
	share, to int
	inputs    []string
}{
	// A #missing literal shared at two places that insert at one position: each place is a site
	// of its own.
	{"@start\nrule main = (\"a\" #missing) (\"a\" #missing) \"b\" $$", 0, 1, []string{"b", "ab", "aab", "c"}},
	{"@start\nrule main = (\"a\" #missing) \"b\" (\"a\" #missing) $$", 0, 2, []string{"b", "ab", "aba", "ba", ""}},
	{"@start\nrule main = (\"a\" #missing)? \"b\" (\"a\" #missing)? $$", 0, 2, []string{"b", "ab", "ba", "c"}},
	// A repetition shared at two places: each is a run site and a scan site of its own.
	{"@start\nrule main = (\"a\" / \"c\")* \",\" (\"a\" / \"c\")* $$", 0, 2, []string{",", "a,c", "ac,ca", "x"}},
	{"@start\nrule main = &(\"a\" \"b\") \"a\" &(\"a\" \"b\") \"ab\" $$", 0, 2, []string{"aab", "ab", "aabb"}},
	// A capture shared at two places names one capture twice, which compilation rejects as the
	// source does.
	{"@start\nrule main = x:(\"a\"+) \",\" y:(\"a\"+) $$", 0, 2, []string{"a,a"}},
	// Comments and layout, which JSON keeps only as owned comments, change nothing.
	{"// The grammar.\n@start\nrule main = /* a */ xs:( \"a\" /* x */ / \"b\" )* $$ /* e */ => $xs // t\n", -1, -1, []string{"", "ab", "ba", "c"}},
	// A comment in a statement header, which compilation rejects as its source does: those of a
	// declaration and those of an Operators Rule level and infix operator.
	{"@start\nrule main /* r */ = /* a */ xs:( \"a\" / \"b\" )* $$ => $xs\n", -1, -1, []string{"ab"}},
	{"package /* p */ demo\ntype /* t */ T = { A string }\nvar /* v */ x int\n@start\nrule main = \"a\"\n", -1, -1, []string{"a"}},
	{"@start\nrule main = #operators {\n    operand \"a\"\n    level /* l */ {\n        infix /* i */ left \"+\"\n    }\n}\n", -1, -1, []string{"a+a"}},
}

// TestJSONRoundTripKeepsParser compiles the AST of each case, the AST decoded from its JSON, the AST
// of its source text, which copies what the AST of a case shares, and both with every nil list and
// map made empty, and requires the same compile errors and the same parses with and without the
// insertion of missing tokens.
func TestJSONRoundTripKeepsParser(t *testing.T) {
	for _, c := range jsonRoundTripCases {
		load := func() *ast.Grammar {
			g, err := grammar.Load(grammar.FromString("g.sxir", c.src))
			if err != nil {
				t.Fatalf("%q: %v", c.src, err)
			}
			return g
		}
		shared := func() *ast.Grammar {
			g := load()
			if c.share >= 0 {
				seq := g.File.Decls[0].(*ast.RuleDef).Expr.(*ast.Seq)
				seq.Items[c.to] = seq.Items[c.share]
			}
			return g
		}
		g := shared()
		data, err := ast.MarshalJSON(g)
		if err != nil {
			t.Fatalf("%q: %v", c.src, err)
		}
		decoded, err := ast.DecodeJSON(data)
		if err != nil {
			t.Fatalf("%q: %v", c.src, err)
		}
		names := []string{"the AST", "the decoded AST", "the source", "the source with empty collections", "the AST with empty collections"}
		empty, sharedEmpty := load(), shared()
		fillEmpty(reflect.ValueOf(empty))
		fillEmpty(reflect.ValueOf(sharedEmpty))
		var ps []runtime.Parser
		var errs []string
		for _, gg := range []*ast.Grammar{g, decoded, load(), empty, sharedEmpty} {
			p, err := compiler.CompileGrammar(gg)
			ps, errs = append(ps, p), append(errs, fmt.Sprint(err))
		}
		for i := 1; i < len(errs); i++ {
			if errs[i] != errs[0] {
				t.Errorf("%q: %s: %s; %s: %s", c.src, names[0], errs[0], names[i], errs[i])
			}
		}
		if ps[0] == nil {
			continue
		}
		for _, in := range c.inputs {
			for _, limit := range []int{0, 8} {
				var outs []string
				for _, p := range ps {
					if p == nil {
						outs = append(outs, "no parser")
						continue
					}
					n, err := p.Parse(in, runtime.WithMissingTokens(limit))
					outs = append(outs, fmt.Sprintf("%v | %v", n, err))
				}
				for i := 1; i < len(outs); i++ {
					if outs[i] != outs[0] {
						t.Errorf("%q, input %q, limit %d: %s gives %s, %s gives %s", c.src, in, limit, names[0], outs[0], names[i], outs[i])
					}
				}
			}
		}
	}
}

// fillEmpty replaces every nil slice and map below v with an empty one, which JSON writes as it
// writes the nil one.
func fillEmpty(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			fillEmpty(v.Elem())
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				fillEmpty(v.Field(i))
			}
		}
	case reflect.Slice:
		if v.IsNil() {
			if v.CanSet() {
				v.Set(reflect.MakeSlice(v.Type(), 0, 0))
			}
			return
		}
		for i := range v.Len() {
			fillEmpty(v.Index(i))
		}
	case reflect.Map:
		if v.IsNil() {
			if v.CanSet() {
				v.Set(reflect.MakeMap(v.Type()))
			}
			return
		}
		for _, k := range v.MapKeys() {
			if e := v.MapIndex(k); e.Kind() == reflect.Interface && !e.IsNil() {
				fillEmpty(e.Elem())
			}
		}
	}
}
