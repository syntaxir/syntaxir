package parser_test

import (
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/diagnostic"
	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/syntax/fmt"
	"syntaxir.dev/sxir/internal/testing/starttest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

func TestExpressionSourceRoundTrip(t *testing.T) {
	for _, src := range []string{
		`rule main = [0-9]+ {x := 1} {x < 10} => ...`,
		`rule main = [^a-zA-Z\)\#]`,
		`package demo; rule main = "a"; type A = { X A; Y A }; rule next = "b"`,
		"rule main = (\n    \"a\"\n    / \"b\"\n)\nrule next = \"c\"",
		`rule main = #operators { skip " "*; operand num; level { infix left "+" => ...; postfix "!" }; level power { infix right "^" } }`,
		"rule main = #operators {\n    operand \"a\"\n} => ...",
		"rule main = #operators {\n    operand \"a\"\n} => ...",
		`rule main = (a => A{}) / (b => B{}) => C{}`,
		`rule main = (a => A{}) => C{}`,
		`rule main = (a => ...)`,
		`rule main = a:a => foldl($a, 0, (acc, item) => acc + item)`,
	} {
		t.Run(src, func(t *testing.T) {
			g, err := parser.Parse(src)
			if err != nil {
				t.Fatal(err)
			}
			formatted := fmt.Format(g)
			g2, err := parser.Parse(formatted)
			if err != nil {
				t.Fatalf("formatted source invalid: %v\n%s", err, formatted)
			}
			if again := fmt.Format(g2); again != formatted {
				t.Fatalf("format is not stable:\n%s\n%s", formatted, again)
			}
			data, err := ast.MarshalJSON(g)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := ast.UnmarshalJSON(data)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := parser.Parse(fmt.Format(decoded)); err != nil {
				t.Fatalf("JSON format invalid: %v", err)
			}
		})
	}
}

func TestExpressionSourceBoundaries(t *testing.T) {
	for _, src := range []string{
		`rule a = "a" rule b = "b"`,
		"rule a = \"a\"\n/ \"b\"",
		"rule a = \"a\"\n\u00a0\"b\"",
		"rule a = \"a\"\n/*comment*/ \"b\"",
		"rule a = \"(\"\n\"x\"",
		"rule a = \"{\"\n\"x\"",
		"rule a = (\"(\" )\n\"x\"",
		`type A = { X A Y A }`,
		"rule a = #operators { operand \"a\" }\n=> ...",
		"rule a = #operators { operand \"a\" } =>\n...",
		`rule a = a => A{} => B{}`,
		`rule a = a => (B => C)`,
		`#atomic rule a = "a"`,
	} {
		t.Run(src, func(t *testing.T) {
			if _, err := parser.Parse(src); err == nil {
				t.Fatal("accepted invalid source")
			}
		})
	}
}

func TestExpressionSourceInlineActionsCompile(t *testing.T) {
	for _, src := range []string{
		`rule main = ("a" => ...)`,
		`rule main = x:("a" => "x")`,
		`rule main = ("a" => "x")*`,
		`rule main = "a" #recover(skip=("b" => ...))`,
	} {
		g, err := parser.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Compile(starttest.MarkAll(g), entry.Options{}); err != nil {
			t.Fatalf("inline action in %s: %v", src, err)
		}
	}
}

func TestExpressionSourceHeaderComments(t *testing.T) {
	for _, src := range []string{
		`rule /*header*/ main = "a"`,
		`type /*header*/ A = { Text string }; rule main = "a"`,
		`package /*header*/ demo; rule main = "a"`,
		`var /*header*/ x int; rule main = "a"`,
		`var x /*header*/ int; rule main = "a"`,
		`rule main = #operators { operand "a"; level /*header*/ { infix left "+" } }`,
		`rule main = #operators { operand "a"; level { infix /*header*/ left "+" } }`,
	} {
		g, err := parser.Parse(src)
		if err != nil {
			t.Fatalf("parsing should preserve header comments: %v", err)
		}
		if len(g.File.HeaderComments) != 1 {
			t.Fatalf("header comments: %d", len(g.File.HeaderComments))
		}
		formatted := fmt.Format(g)
		again, parseErr := parser.Parse(formatted)
		if parseErr != nil {
			t.Fatalf("header format no longer parses: %v\n%s", parseErr, formatted)
		}
		if len(again.File.HeaderComments) == 0 {
			t.Fatalf("formatter removed header placement error:\n%s", formatted)
		}
		if _, err := entry.Compile(starttest.MarkAll(again), entry.Options{}); err == nil {
			t.Fatal("formatted header became compilable")
		}
		_, err = entry.Compile(starttest.MarkAll(g), entry.Options{})
		if err == nil || !strings.Contains(err.Error(), "comments are not allowed inside statement headers") {
			t.Fatalf("expected positioned semantic rejection, got %v", err)
		}
	}
	valid := `type N = { Value int }
var x int
/*before body*/
/*inside*/
/*predicate*/
/*after body*/
/*before action*/
/*argument*/
rule main = v1:"a" "b" {x := 1} => N{Value: len($v1)} /*after action*/`
	g, err := parser.Parse(valid)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.File.HeaderComments) != 0 {
		t.Fatal("expression comments marked as headers")
	}
	if _, err := entry.Compile(starttest.MarkAll(g), entry.Options{}); err != nil {
		t.Fatal(err)
	}
}

// TestVariableHeaderCommentRejected checks that a comment in the header of a
// variable declaration after its name, before its type or its "=", is a header
// comment on each frontend: the compiler rejects it at the keyword of the header
// with the header diagnostic.
func TestVariableHeaderCommentRejected(t *testing.T) {
	for _, tt := range []struct {
		src       string
		line, col int
	}{
		{"var x /* c */ int\nrule main = \"a\"\n", 1, 1},
		{"var x /* c */ = 1\nrule main = \"a\"\n", 1, 1},
		{"var x int /* c */ = 1\nrule main = \"a\"\n", 1, 1},
		{"var x /* c */ int = 1\nrule main = \"a\"\n", 1, 1},
		{"var x /* c */ (int)\nrule main = \"a\"\n", 1, 1},
	} {
		for _, frontend := range []struct {
			name  string
			parse func(string) (*ast.Grammar, error)
		}{{"generated", parser.Parse}, {"reference", parser.ParseReference}} {
			g, err := frontend.parse(tt.src)
			if err != nil {
				t.Errorf("%s %q: %v", frontend.name, tt.src, err)
				continue
			}
			if n := len(g.File.HeaderComments); n != 1 {
				t.Errorf("%s %q: %d header comments", frontend.name, tt.src, n)
			}
			_, err = entry.Compile(starttest.MarkAll(g), entry.Options{})
			want := (&diagnostic.Error{Pos: ast.Pos{Line: tt.line, Col: tt.col}, Msg: "this var header contains a comment: comments are not allowed inside statement headers"}).Error()
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s %q: want %q, got %v", frontend.name, tt.src, want, err)
			}
		}
	}
}

func TestExpressionSourceDefaultCST(t *testing.T) {
	var trees []string
	for _, src := range []string{`rule main = "a" "b"`, `rule main = "a" "b" => ...`} {
		g, err := parser.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		p, err := entry.Compile(starttest.MarkAll(g), entry.Options{})
		if err != nil {
			t.Fatal(err)
		}
		n, err := p.Parse("main", "ab")
		if err != nil {
			t.Fatal(err)
		}
		trees = append(trees, n.String())
	}
	if trees[0] != trees[1] || trees[0] != `("a" "b")` {
		t.Fatalf("default CST differs: %v", trees)
	}
}

// TestHeaderCommentsSerialized checks that the compiler rejects a comment in each kind of statement
// header from the header comments that the nodes hold, which JSON keeps, and not from the comment
// tokens of the source layout, which JSON omits: on each frontend, a grammar with a header comment
// and the grammar decoded from its JSON give the same error, at the keyword of the header, and so
// does a grammar without source whose nodes are given the header comments.
func TestHeaderCommentsSerialized(t *testing.T) {
	ops := func(level, infix string) string {
		return "rule main = #operators {\n    operand \"a\"\n    level " + level + "{\n        infix " + infix + "left \"+\"\n    }\n}\n"
	}
	for _, tt := range []struct {
		name, src string
		line, col int
		// keyword names the header in the error.
		keyword string
		// set gives the header comments c to the header in a grammar parsed from src without its
		// comment, and returns the position of the header's keyword.
		set func(g *ast.Grammar, c []string) ast.Pos
	}{
		{"package", "package /* c */ demo\nrule main = \"a\"\n", 1, 1, "package",
			func(g *ast.Grammar, c []string) ast.Pos {
				g.File.Pkg.HeaderComments = c
				return g.File.Pkg.Diagnostic()
			}},
		{"type", "type /* c */ A = { Text string }\nrule main = \"a\"\n", 1, 1, "type",
			func(g *ast.Grammar, c []string) ast.Pos {
				d := g.File.Decls[0].(*ast.TypeDef)
				d.HeaderComments = c
				return d.Pos
			}},
		{"alias", "type A /* c */ ~ string\nrule main = \"a\"\n", 1, 1, "type",
			func(g *ast.Grammar, c []string) ast.Pos {
				d := g.File.Decls[0].(*ast.TypeAlias)
				d.HeaderComments = c
				return d.Pos
			}},
		{"var", "var x /* c */ int\nrule main = \"a\"\n", 1, 1, "var",
			func(g *ast.Grammar, c []string) ast.Pos {
				d := g.File.Decls[0].(*ast.VarDef)
				d.HeaderComments = c
				return d.Pos
			}},
		{"rule", "@start\nrule /* c */ main = \"a\"\n", 2, 1, "rule",
			func(g *ast.Grammar, c []string) ast.Pos {
				d := g.File.Decls[0].(*ast.RuleDef)
				d.HeaderComments = c
				return d.Diagnostic()
			}},
		{"level", ops("/* c */ ", ""), 3, 5, "level",
			func(g *ast.Grammar, c []string) ast.Pos {
				l := g.File.Decls[0].(*ast.RuleDef).Expr.(*ast.OperatorsRule).Levels[0]
				l.HeaderComments = c
				return l.Pos
			}},
		{"named level", ops("sum /* c */ ", ""), 3, 5, "level", nil},
		{"infix", ops("", "/* c */ "), 4, 9, "infix",
			func(g *ast.Grammar, c []string) ast.Pos {
				o := g.File.Decls[0].(*ast.RuleDef).Expr.(*ast.OperatorsRule).Levels[0].Operators[0]
				o.HeaderComments = c
				return o.Pos
			}},
	} {
		want := (&diagnostic.Error{Pos: ast.Pos{Line: tt.line, Col: tt.col}, Msg: "this " + tt.keyword + " header contains a comment: comments are not allowed inside statement headers"}).Error()
		for _, frontend := range []struct {
			name  string
			parse func(string) (*ast.Grammar, error)
		}{{"generated", parser.Parse}, {"reference", parser.ParseReference}} {
			g, err := frontend.parse(tt.src)
			if err != nil {
				t.Errorf("%s %s: %v", tt.name, frontend.name, err)
				continue
			}
			_, srcErr := entry.Compile(starttest.MarkAll(g), entry.Options{})
			if srcErr == nil || srcErr.Error() != want {
				t.Errorf("%s %s: the source gives %v, want %q", tt.name, frontend.name, srcErr, want)
			}
			data, err := ast.MarshalJSON(g)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := ast.UnmarshalJSON(data)
			if err != nil {
				t.Fatalf("%s %s: %v", tt.name, frontend.name, err)
			}
			if len(decoded.File.HeaderComments) != 0 {
				t.Fatalf("%s %s: JSON keeps the comment tokens of the layout", tt.name, frontend.name)
			}
			_, jsonErr := entry.Compile(starttest.MarkAll(decoded), entry.Options{})
			if jsonErr == nil || jsonErr.Error() != want {
				t.Errorf("%s %s: the JSON round trip gives %v, want %q", tt.name, frontend.name, jsonErr, want)
			}
			if tt.set == nil {
				continue
			}
			// The grammar without the comment, then given header comments as a program would.
			plain, err := frontend.parse(strings.Replace(tt.src, "/* c */ ", "", 1))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := entry.Compile(starttest.MarkAll(plain), entry.Options{}); err != nil {
				t.Fatalf("%s %s: without the comment: %v", tt.name, frontend.name, err)
			}
			pos := tt.set(plain, []string{" c "})
			if pos != (ast.Pos{Line: tt.line, Col: tt.col}) {
				t.Errorf("%s %s: the header is at %v, want %d:%d", tt.name, frontend.name, pos, tt.line, tt.col)
			}
			if _, err := entry.Compile(starttest.MarkAll(plain), entry.Options{}); err == nil || err.Error() != want {
				t.Errorf("%s %s: header comments set by a program give %v, want %q", tt.name, frontend.name, err, want)
			}
			// Format writes them in the header, where the text read back has them again. The text
			// has the start attributes that MarkAll added, which move the header down its lines.
			again, err := frontend.parse(fmt.Format(plain))
			if err != nil {
				t.Fatalf("%s %s: %v", tt.name, frontend.name, err)
			}
			if _, err := entry.Compile(starttest.MarkAll(again), entry.Options{}); err == nil || !strings.HasSuffix(err.Error(), ": this "+tt.keyword+" header contains a comment: comments are not allowed inside statement headers") {
				t.Errorf("%s %s: the formatted text gives %v, want %q\n%s", tt.name, frontend.name, err, want, fmt.Format(plain))
			}
		}
	}
}

// TestHeaderCommentsFrontendParity checks that both frontends give each header the same header
// comments, in source order, and that a header with several comments gives one error, at its
// keyword: for the package clause, the declarations, an Operators Rule level, named or not, and an
// infix operator, in a rule body alone and under #ignorecase.
func TestHeaderCommentsFrontendParity(t *testing.T) {
	level := func(g *ast.Grammar) *ast.OperatorsRuleLevel {
		body := g.File.Decls[len(g.File.Decls)-1].(*ast.RuleDef).Expr
		if a, ok := body.(*ast.Attributed); ok {
			body = a.Expr
		}
		return body.(*ast.OperatorsRule).Levels[0]
	}
	headers := func(g *ast.Grammar) [][]string {
		out := [][]string{g.File.Pkg.HeaderComments}
		for _, d := range g.File.Decls {
			switch d := d.(type) {
			case *ast.TypeDef:
				out = append(out, d.HeaderComments)
			case *ast.TypeAlias:
				out = append(out, d.HeaderComments)
			case *ast.VarDef:
				out = append(out, d.HeaderComments)
			case *ast.RuleDef:
				out = append(out, d.HeaderComments)
			}
		}
		if l := level(g); l != nil {
			out = append(out, l.HeaderComments)
			for _, o := range l.Operators {
				out = append(out, o.HeaderComments)
			}
		}
		return out
	}
	for _, tt := range []struct {
		name, src string
		// want are the errors, each at the keyword of a header.
		want []string
	}{
		{"declarations", "package /* p1 */ demo /* p2 */\ntype /* t1 */ T /* t2 */ = { A string }\ntype /* a1 */ U /* a2 */ ~ string\n" +
			"var /* v1 */ x /* v2 */ int /* v3 */ = 1\nrule /* r1 */ main /* r2 */ string /* r3 */ = #operators {\n" +
			"    operand \"a\"\n    level /* l1 */ sum /* l2 */ {\n        infix /* i1 */ /* i2 */ left \"+\"\n        prefix \"-\"\n    }\n} => ...\n",
			[]string{"1:1: this package header", "2:1: this type header", "3:1: this type header", "4:1: this var header",
				"5:1: this rule header", "7:5: this level header", "8:9: this infix header"}},
		{"ignorecase", "rule main = #operators {\n    operand \"a\"\n    level /* l1 */ /* l2 */ {\n        infix /* i1 */ left \"x\"\n    }\n} #ignorecase\n",
			[]string{"3:5: this level header", "4:9: this infix header"}},
	} {
		generated, err := parser.Parse(tt.src)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		reference, err := parser.ParseReference(tt.src)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		gh, rh := headers(generated), headers(reference)
		if len(gh) != len(rh) {
			t.Fatalf("%s: %d headers, %d on the reference frontend", tt.name, len(gh), len(rh))
		}
		for i := range gh {
			if strings.Join(gh[i], "|") != strings.Join(rh[i], "|") {
				t.Errorf("%s: header %d holds %q, %q on the reference frontend", tt.name, i, gh[i], rh[i])
			}
		}
		for i, h := range gh {
			// Every header of the cases but a prefix operator's holds comments, numbered in order.
			for j, c := range h {
				if !strings.HasSuffix(strings.TrimSpace(c), strconv.Itoa(j+1)) {
					t.Errorf("%s: header %d holds %q out of order", tt.name, i, h)
				}
			}
		}
		for _, g := range []*ast.Grammar{generated, reference} {
			_, err := entry.Compile(starttest.MarkAll(g), entry.Options{})
			var got []string
			if list, ok := err.(diagnostic.ErrorList); ok {
				for _, e := range list {
					got = append(got, e.Error())
				}
			}
			if len(got) != len(tt.want) {
				t.Fatalf("%s: errors %q, want %q", tt.name, got, tt.want)
			}
			for i := range got {
				if !strings.HasPrefix(got[i], tt.want[i]+" contains a comment") {
					t.Errorf("%s: error %q, want %q", tt.name, got[i], tt.want[i])
				}
			}
		}
	}
}

// TestPrefixHeaderCommentsDefaultValue checks that header comments given to a prefix operator,
// which has no header, are rejected when compiling for default values too, where the grammar that
// is validated is the one whose inline actions keep their places.
func TestPrefixHeaderCommentsDefaultValue(t *testing.T) {
	src := "rule main = #operators {\n    operand (\"a\" => 1)\n    level {\n        prefix \"-\"\n    }\n}\n"
	for _, defaultValue := range []bool{false, true} {
		g, err := parser.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		opts := entry.Options{Compile: check.Options{DefaultValue: defaultValue}}
		if _, err := entry.Compile(starttest.MarkAll(g), opts); err != nil {
			t.Fatalf("default value %v: %v", defaultValue, err)
		}
		g.File.Decls[0].(*ast.RuleDef).Expr.(*ast.OperatorsRule).Levels[0].Operators[0].HeaderComments = []string{" c "}
		_, err = entry.Compile(starttest.MarkAll(g), opts)
		if err == nil || !strings.Contains(err.Error(), "only an infix operator has a header") {
			t.Errorf("default value %v: %v, want the prefix header rejected", defaultValue, err)
		}
	}
}
