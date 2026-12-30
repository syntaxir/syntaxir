package check

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/diagnostic"
	"syntaxir.dev/sxir/internal/frontend/types"
)

// The value types of rules follow the value model (spec/language/types.md).

// castRules are the rules that the cast cases of TestValueCheckerDiagnostics cast between; the
// engine's cast tests run the same rules.
const castRules = "type Num = { Text string }\ntype P = { N Num }\nrule n Num = t:([0-9]+) #atomic => Num{Text: text($t)}\nrule w = [a-z]+\nrule pair = n:n \"=\" => P{N: $n}\n"

func TestValueTypes(t *testing.T) {
	for _, tc := range []struct{ src, rule, want string }{
		// The examples of the record.
		{`rule a = "x"`, "a", `node[string]`},
		{`rule a = ("x" "y"*) #atomic`, "a", `node[string]`},
		{"rule a = b c d\nrule b = \"b\"\nrule c = \"c\"\nrule d = \"d\"", "a", `node[(b, c, d)]`},
		{"rule a = b+\nrule b = \"b\"", "a", `node[[]b]`},
		{`rule a = "a"?`, "a", `*node[string]`},
		{"rule a = b? c\nrule b = \"b\"\nrule c = \"c\"", "a", `node[(*b, c)]`},
		{"type Foo = {}\nrule a = _ => Foo{}\nrule b = a \"a\"*", "a", `Foo`},
		{"type Foo = {}\nrule a = _ => Foo{}\nrule b = a \"a\"*", "b", `node[(a, node[[]node[string]])]`},
		// Call-only rules are transparent.
		{"rule a = b\nrule b = \"b\"", "a", `b`},
		// Sequences are always tuples, and groups flatten.
		{"rule a = -ws b $$\nrule b = \"b\"\nrule ws = \" \"*", "a", `node[(b,)]`},
		{"rule a = b (c d)\nrule b = \"b\"\nrule c = \"c\"\nrule d = \"d\"", "a", `node[(b, c, d)]`},
		{"rule a = (b c) d\nrule b = \"b\"\nrule c = \"c\"\nrule d = \"d\"", "a", `node[(b, c, d)]`},
		// Valueless bodies produce the unit node.
		{`rule stub = _`, "stub", `node[()]`},
		{`rule a = &"a" !"b"`, "a", `node[()]`},
		// Captures index the tuple; a capture in a choice shares its element.
		{"rule a = x:b \"=\" y:c\nrule b = \"b\"\nrule c = \"c\"", "a", `node[(b, node[string], c), {"x": 0, "y": 2}]`},
		{"rule a = (x:b / y:c) d\nrule b = \"b\"\nrule c = \"c\"\nrule d = \"d\"", "a", `node[(b | c, d), {"x": 0, "y": 0}]`},
		{`rule a = x:"x"`, "a", `node[(node[string],), {"x": 0}]`},
		// The parts of a body that is not a sequence give the tuple of the captures: a sequence its own, and
		// any other value, nil or an error a tuple of one element. Each tuple has every capture of the rule.
		{"rule a = l:b \"-\" r:c / b\nrule b = \"b\"\nrule c = \"c\"", "a", `node[(b, node[string], c), {"l": 0, "r": 2}] | node[(b,), {"l": -, "r": -}]`},
		{"rule a = b / l:b \"-\" / x:c\nrule b = \"b\"\nrule c = \"c\"", "a", `node[(b | c,), {"l": -, "x": 0}] | node[(b, node[string]), {"l": 0, "x": -}]`},
		{"rule a = (l:b \"-\")?\nrule b = \"b\"", "a", `node[(b, node[string]), {"l": 0}] | node[(nil,), {"l": -}]`},
		{"rule a = (l:b \"-\") #recover(skip=\"!\")\nrule b = \"b\"", "a", `node[(b, node[string]), {"l": 0}] | node[(error,), {"l": -}]`},
		{"rule a = l:b \"-\" / x:b _|_ / &\"z\" / b\nrule b = \"b\"", "a", `node[(b, node[string]), {"l": 0, "x": -}] | node[(*b,), {"l": -, "x": -}]`},
		{"rule a = x:(b \"-\") / b\nrule b = \"b\"", "a", `node[(node[(b, node[string])] | b,), {"x": 0}]`},
		// A repetition element with captures is a node of its tuple, which its parts give as those of a rule do.
		{"rule a = (l:b \"-\" r:c / b)*\nrule b = \"b\"\nrule c = \"c\"", "a", `node[[](node[(b, node[string], c), {"l": 0, "r": 2}] | node[(b,), {"l": -, "r": -}])]`},
		{"rule a = _h\nrule _h = b (l:b \"-\" / b)*\nrule b = \"b\"", "a", `node[(b, node[[](node[(b, node[string]), {"l": 0}] | node[(b,), {"l": -}])])]`},
		// An operand without an action gives its tuple in the same way.
		{"rule e = #operators {\n    operand l:n \"-\" r:n / n\n    level { infix left \"+\" }\n}\nrule n = [0-9]+", "e", `node[(n, node[string], n), {"l": 0, "r": 2}] | node[(n,), {"l": -, "r": -}] | node[(e, node[string], e), {"lhs": 0, "op": 1, "rhs": 2}]`},
		{`rule a = x:(y:.)*`, "a", `node[(node[[]node[(node[string],), {"y": 0}]],), {"x": 0}]`},
		// A captured sequence is one element; captures inside it have longer paths.
		{"rule a = x:(y:b c) d\nrule b = \"b\"\nrule c = \"c\"\nrule d = \"d\"", "a", `node[(node[(b, c), {"y": 0}], d), {"x": 0, "y": 0.0}]`},
		// An optional sequence is an optional node of its tuple.
		{"rule a = (b c)? d\nrule b = \"b\"\nrule c = \"c\"\nrule d = \"d\"", "a", `node[(*node[(b, c)], d)]`},
		// A choice with a valueless alternative is optional.
		{`rule a = "a" / &"b"`, "a", `*node[string]`},
		// Recovery is an explicit union; what recovers is one element.
		{`rule a = "a" #missing`, "a", `node[string] | missing`},
		{"rule a = b (c d) #recover(skip=[^;]*) \";\"\nrule b = \"b\"\nrule c = \"c\"\nrule d = \"d\"", "a", `node[(b, node[(c, d)] | error, node[string])]`},
		// A capture in alternatives at the same position has that position.
		{"rule a = (y:b / y:d) e\nrule b = \"b\"\nrule d = \"d\"\nrule e = \"e\"", "a", `node[(b | d, e), {"y": 0}]`},
		// A capture in alternatives of different shapes has a path for each.
		{"rule a = (y:b c / y:d) e\nrule b = \"b\"\nrule c = \"c\"\nrule d = \"d\"\nrule e = \"e\"", "a", `node[(node[(b, c), {"y": 0}] | d, e), {"y": 0.0 | 0}]`},
		// A capture in a lookahead in one alternative is kept beside the tuple when that one matched.
		{"rule a = (x:b / &(-c x:d)) e\nrule b = \"b\"\nrule c = \"c\"\nrule d = \"d\"\nrule e = \"e\"", "a", `node[(*b, e), {"x": 0 | -}]`},
		// A capture in a positive lookahead has no position; its value is kept beside the tuple.
		{"rule a = &(y:b) c\nrule b = \"b\"\nrule c = \"c\"", "a", `node[(c,), {"y": -}]`},
		{"rule a = &(y:b c) d\nrule b = \"b\"\nrule c = \"c\"\nrule d = \"d\"", "a", `node[(d,), {"y": -}]`},
		{"rule a = x:(&(y:b) c) d\nrule b = \"b\"\nrule c = \"c\"\nrule d = \"d\"", "a", `node[(node[(c,), {"y": -}], d), {"x": 0, "y": -}]`},
		{"rule a = (&(y:b) / c) d\nrule b = \"b\"\nrule c = \"c\"\nrule d = \"d\"", "a", `node[(*c, d), {"y": -}]`},
		// T <= *T, and a valueless alternative makes the choice optional.
		{`rule a = ("a"? / "b") "c"`, "a", `node[(*node[string], node[string])]`},
		{`rule a = ("a" / -"b" -"c") "d"`, "a", `node[(*node[string], node[string])]`},
		{`rule a = (("a")?)? "d"`, "a", `node[(*node[string], node[string])]`},
		// Operator lines produce tuple nodes.
		{"rule e = #operators {\n    operand n\n    level { infix left \"+\" }\n    level { prefix \"-\" }\n}\nrule n = [0-9]+", "e",
			`n | node[(e, node[string], e), {"lhs": 0, "op": 1, "rhs": 2}] | node[(node[string], e), {"op": 0, "rhs": 1}]`},
		// A rule with an action has the action's type, in which a capture has the type of its value.
		{`rule a = x:"1"* => $x`, "a", `node[[]node[string]]`},
	} {
		g, err := parseTest(tc.src)
		if err != nil {
			t.Fatalf("%q: %v", tc.src, err)
		}
		p, err := compileStatic(g, Options{}, nil)
		if err != nil {
			t.Fatalf("%q: %v", tc.src, err)
		}
		if got := p.Checker().ValueTypes()[tc.rule].String(); got != tc.want {
			t.Errorf("%q: rule %s\ngot  %s\nwant %s", tc.src, tc.rule, got, tc.want)
		}
	}
}

// Every rule of the repository grammars has a value type.
func TestValueTypesOfRepositoryGrammars(t *testing.T) {
	var paths []string
	for _, pattern := range []string{"../../../examples/*/*.sxir", "../../../testdata/grammars/*/*.sxir", "../../../spec/*/*.sxir"} {
		m, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, m...)
	}
	if len(paths) < 10 {
		t.Fatalf("found only %d grammars", len(paths))
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		g, err := parseTest(string(data))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		p, err := compileStatic(g, Options{}, nil)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		p.Checker().ValueErrors() // checks every action without failing
		for _, rd := range g.Rules() {
			if v, ok := p.Checker().ValueTypes()[rd.Name]; !ok || v == nil || v == types.TyBottom {
				t.Errorf("%s: rule %s has value type %v", path, rd.Name, v)
			}
		}
	}
}

// A capture under ? is optional in the enclosing node only, not in the node it captures.
func TestValueTypesOptionalCaptures(t *testing.T) {
	g, err := parseTest("rule a = (x:b c)? d\nrule b = \"b\"\nrule c = \"c\"\nrule d = \"d\"")
	if err != nil {
		t.Fatal(err)
	}
	p, err := compileStatic(g, Options{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	outer := p.Checker().ValueTypes()["a"].(types.NodeTy)
	if len(outer.Caps) != 1 || outer.Caps[0].T.String() != "*b" {
		t.Fatalf("outer captures %+v", outer.Caps)
	}
	inner := outer.Value.(types.TupleTy).Elems[0].(types.OptTy).Elem.(types.NodeTy)
	if len(inner.Caps) != 1 || inner.Caps[0].T.String() != "b" {
		t.Fatalf("inner captures %+v", inner.Caps)
	}
}

// valueTypesOf builds src without running the type check, as a compiled grammar is rebuilt, and returns the value types of its rules and
// the errors of its actions.
func valueTypesOf(t *testing.T, src string) (map[string]types.Ty, diagnostic.ErrorList) {
	t.Helper()
	g, err := parseTest(src)
	if err != nil {
		t.Fatalf("%q: %v", src, err)
	}
	p, err := compileStatic(g, Options{}, make([]RuleFlags, len(g.Rules())))
	if err != nil {
		t.Fatalf("%q: %v", src, err)
	}
	return ValueTypes(p.Checker(), nil)
}

// Actions are typed in the value model: captures have the types of their values, and nodes expose
// .Start, .End, .Value and their captures.
func TestValueActionTypes(t *testing.T) {
	for _, tc := range []struct{ src, rule, want string }{
		{`rule a = x:"x" => $x.Value`, "a", `string`},
		{`rule a = x:"x" => $x.Start`, "a", `int`},
		{`rule a = x:"x" => $x.End - $x.Start`, "a", `int`},
		{`rule a = _ => 100`, "a", `int`},
		{`rule a = x:"x"* => $x.Value`, "a", `[]node[string]`},
		{`rule a = x:"x"* => len($x)`, "a", `int`},
		{`rule a = x:"x"* => len($x.Value)`, "a", `int`},
		// text is the input a node spans, whatever its value.
		{`rule a = x:("x" "y")* => text($x)`, "a", `string`},
		{`rule a = x:"x"? => text($x)`, "a", `string`},
		{"rule a = x:(b / c)? => text($x)\nrule b = \"b\" \"1\"\nrule c = \"c\"", "a", `string`},
		{"rule a = x:(b / c)? => len($x)\nrule b = \"b\" \"1\"\nrule c = \"c\"", "a", `int`},
		// The example of the record: map over the node of a repetition reads its elements.
		{`rule a = x:(y:.)* => map($x, (i) => i.$y)`, "a", `[]node[string]`},
		{`rule a = x:(y:.)* => map($x.Value, (i) => i.Value[0])`, "a", `[]node[string]`},
		// Captures of rules have the rules' value types.
		{"rule a = x:b => $x.Value\nrule b = \"b\"", "a", `string`},
		{"rule a = x:b => $x.$y\nrule b = y:\"b\" \"c\"", "a", `node[string]`},
		{"type Foo = { Name string }\nrule a = x:b => $x.Name\nrule b = y:\"b\" => Foo{Name: $y.Value}", "a", `string`},
		// A capture that may not match is optional; one in every alternative is not.
		{`rule a = (x:"a" / "b") => $x`, "a", `*node[string]`},
		{`rule a = (x:"a" / x:"b") => $x.Value`, "a", `string`},
		{`rule a = x:"a"? => $x`, "a", `*node[string]`},
		// .$y on a union needs every argument to capture y, and joins their capture types.
		{"rule a = x:(b / c) => $x.$y\nrule b = y:\"b\" \"1\"\nrule c = y:d \"2\"\nrule d = \"d\"", "a", `node[string] | d`},
		// A recovered value is a node with a range and no value: its .Value is nil, so on a union with one
		// it is optional; len and text accept it.
		{`rule a = x:"a" #missing => $x.Value`, "a", `*string`},
		{`rule a = x:"a" #missing => $x.Start`, "a", `int`},
		{`rule a = x:("a" #recover(skip="x")) => $x.Value`, "a", `*string`},
		{`rule a = x:("a" #recover(skip="x")) => $x.(error).Value`, "a", `nil`},
		{`rule a = x:("a" #recover(skip="x")) => $x.(missing).Value`, "a", `nil`},
		{`rule a = x:("a" #recover(skip="x")) => $x.(error).End`, "a", `int`},
		{`rule a = x:("a" #recover(skip="x")) => len($x)`, "a", `int`},
		{`rule a = x:("a" #recover(skip="x")) => text($x)`, "a", `string`},
		{`rule a = x:"a" #missing => text($x) + text($x.(missing))`, "a", `string`},
		{`rule a = x:"a" #missing => len($x.(missing))`, "a", `int`},
		// A missing token also has the string fields expected and message.
		{`rule a = x:"a" #missing => $x.(missing).expected`, "a", `string`},
		{`rule a = x:"a" #missing => $x.(missing).message`, "a", `string`},
		{`rule a = x:"a" #missing => map(list($x.(missing)), (i) => i.expected + i.message)`, "a", `[]string`},
		// Indexing a tuple with a constant reads that element.
		{"rule a = x:(b c) => $x.Value[1]\nrule b = \"b\"\nrule c = \"c\"", "a", `c`},
		{"rule a = x:(b c) => $x.Value[0]\nrule b = \"b\"\nrule c = \"c\"", "a", `b`},
		// Indexing a node indexes its Value.
		{"rule a = x:(b c) => $x[1]\nrule b = \"b\"\nrule c = \"c\"", "a", `c`},
		{`rule a = x:(y:.)* => map($x.Value, (i) => i[0])`, "a", `[]node[string]`},
		// List functions.
		{`rule a = x:"x"* => filter($x, (i) => len(i) > 0)`, "a", `[]node[string]`},
		{`rule a = x:"x"* => foldl(0, $x, (n, i) => n + len(i))`, "a", `int`},
		{`rule a = x:"x" y:"y"* => concat(list($x), $y)`, "a", `[]node[string]`},
		{`rule a = x:"x" y:"1" => list($x.Value, $y.Start)`, "a", `[](string | int)`},
		{`rule a = x:"x" => list($x, nil)`, "a", `[]*node[string]`},
		// Struct fields and constructors use the declared types, with Match a string node.
		{"type Foo = { Name node[string] }\nrule a = x:\"x\" => Foo{Name: $x}", "a", `Foo`},
		{"type Foo = { Items []node[string] }\nrule a = x:\"x\"* => Foo{Items: $x.Value}", "a", `Foo`},
		// Operators Rule actions see $lhs, $op and $rhs.
		{"rule e = #operators {\n    operand n:[0-9]+ => $n.Value\n    level { infix left \"+\" => $op }\n}", "e", `[]node[string] | node[string]`},
		// An operand that recovers has an error value, and one that holds missing tokens has a missing
		// value, both alongside the node values; a fold with them keeps the union, which node[_] would not admit.
		{"rule e = #operators {\n    operand (\"x\" #recover(skip=\"y\"))\n    level { infix left \"+\" }\n}", "e", `node[string] | error | node[(e, node[string], e), {"lhs": 0, "op": 1, "rhs": 2}]`},
		{"rule e = #operators {\n    operand (\"x\" #missing)\n    level { infix left \"+\" }\n}", "e", `node[string] | missing | node[(e, node[string], e), {"lhs": 0, "op": 1, "rhs": 2}]`},
		{"rule e = #operators {\n    operand (\"x\" #recover(skip=\"y\"))\n    level { infix left \"+\" }\n    level { postfix \"!\" => $lhs }\n}", "e", `node[string] | error | node[(e, node[string], e), {"lhs": 0, "op": 1, "rhs": 2}] | e`},
		// A declared type is the rule's type, node[_] included.
		{"type Foo = {}\nrule a Foo = _ => Foo{}", "a", `Foo`},
		{`rule a node[_] = x:"x" => $x`, "a", `node[_]`},
		{`rule a node[_] = "x" "y"`, "a", `node[_]`},
		{"type Word = { Text string }\nrule a Word = t:([a-z]+) #atomic => Word{Text: text($t)}", "a", `Word`},
		// A rule whose action depends on its own value sees it as not known.
		{"rule a = \"(\" x:b \")\" => $x.Value\nrule b = a / \"y\"", "a", `unknown`},
		// _|_ | T is T, so a _|_ alternative does not make a choice optional.
		{`rule a = x:("a" / _|_) => $x.Value`, "a", `string`},
		{`rule a = x:("a" / _|_ @error(message="m")) => $x.Value`, "a", `string`},
		{`rule a = x:("a" / _|_ #recover(skip="x")) => $x`, "a", `node[string] | error`},
		{`rule a = ("a" / _|_) "b"`, "a", `node[(node[string], node[string])]`},
		// An expression has the type _|_ by the rules of the type system: a sequence with an element
		// of that type, a choice of such alternatives, a call of a splice rule with such a body. Its
		// recovery is join(_|_, error), the error.
		{`rule a = x:("a" / "b" _|_ / -"c" (_|_ / _|_)) => $x`, "a", `node[string]`},
		// A capture in an alternative of type _|_ is never made: it reads as nil.
		{`rule a = ("a" / y:"b" _|_) => $y`, "a", `*node[string]`},
		{`rule a = x:("a" / y:"b" _|_) {$y == nil} => $x`, "a", `node[string]`},
		{`rule a = x:("a" / _|_ x:"b") => $x`, "a", `node[string]`},
		{`rule a = x:((_|_ -"a") #recover(skip="x")) => $x`, "a", `error`},
		{`rule a = x:((_|_ / -"a" _|_) @error(message="m") #recover(skip="x")) => $x`, "a", `error`},
		{"rule a = x:(_r #recover(skip=\"x\")) => $x\nrule _r = -\"a\" _|_", "a", `error`},
		// A recovery of an expression without a value, also one around _|_, has no value.
		{`rule a = x:("a" (-(_|_)) #recover(skip="x")) => $x`, "a", `node[(node[string],)]`},
		// An expression of type _|_ recovers to the error alone, whatever elements it would have.
		{`rule a = x:(("a" _|_) #recover(skip="x")) => $x`, "a", `error`},
		{`rule a = x:(("a" y:"b" _|_) #recover(skip="x")) {$y == nil} => $x`, "a", `error`},
		{`rule a = x:(("a" _|_)+ #recover(skip="x")) => $x`, "a", `error`},
		{`rule a = x:(("a" _|_) #repeat(2, 3) #recover(skip="x")) => $x`, "a", `error`},
		// A capture has the type node[T] of its operand's type T, and node[_|_] is _|_; an #atomic
		// of an expression that never matches never matches, so it has the type _|_; a call has its
		// rule's type, which is _|_ for a rule without an action or a declared type whose body has it.
		{`rule a = x:((y:_|_) #recover(skip="x")) => $x`, "a", `error`},
		{`rule a = x:((_|_ "b") #atomic #recover(skip="x")) => $x`, "a", `error`},
		{"rule a = x:(r #recover(skip=\"x\")) => $x\nrule r = -\"a\" _|_", "a", `error`},
		{"rule a = x:(r #recover(skip=\"x\")) => $x\nrule r = \"a\" r", "a", `error`},
		{"rule a = \"a\" _|_", "a", `_|_`},
		{"rule a = x:(r #recover(skip=\"x\")) => $x\nrule r = y:\"a\" _|_ => $y", "a", `r | error`},
		{`rule a = x:("a" / y:_|_ / -"b") => $x`, "a", `*node[string]`},
		// An optional expression whose operand has type _|_ is nil, of type *_|_, which is nil: one
		// element, as any optional expression with a value. Its recovery is that of nil.
		{`rule a = x:("a" (_|_)? #recover(skip="x")) => $x`, "a", `node[(node[string], *error)]`},
		{`rule a = x:("a" (_|_ "b")?) => $x`, "a", `node[(node[string], nil)]`},
		{`rule a = x:("a" (_|_ y:"b")?) => $y`, "a", `*node[string]`},
		// A repetition of _|_ is the empty list, of type []_|_; with at least one element it has
		// the type _|_. []_|_ is below every list type.
		{`rule a = x:("a" (_|_)*) => $x`, "a", `node[(node[string], node[[]_|_])]`},
		{`rule a = x:("a" (_|_ "b")*) => $x`, "a", `node[(node[string], node[[]_|_])]`},
		{`rule a = x:("a" (_|_)* #recover(skip="x")) => $x`, "a", `node[(node[string], node[[]_|_] | error)]`},
		{`rule a = x:("a" / "b" (_|_)+) => $x`, "a", `node[string]`},
		{`rule a = x:("a"* / (_|_)*) => $x`, "a", `node[[]node[string]]`},
		{`rule a = x:((_|_)* / "a"*) => $x`, "a", `node[[]node[string]]`},
		{`rule a = x:((_|_)? / "a") => $x`, "a", `*node[string]`},
		// nil joins as an optional type, and a value not known yet absorbs a union.
		{`rule a = _ => list(nil)`, "a", `[]nil`},
		{`rule a = x:"x" => list($x, nil, $x)`, "a", `[]*node[string]`},
		{`var n int
rule a = x:"x" {n := 1} => list($x, n)`, "a", `[](node[string] | int)`},
		// An action reads a capture in a positive lookahead.
		{`rule a = &(y:"y") x:"x" => $y`, "a", `node[string]`},
		{"rule a = (x:b / &(-c x:d)) => $x\nrule b = \"b\"\nrule c = \"c\"\nrule d = \"d\"", "a", `b | d`},
		// The rules of a cycle through actions are the least fixed point of their values.
		{"rule a = x:\"x\" y:b? => concat(list($x), $y)\nrule b = z:a => $z", "a", `[]node[string]`},
		// A rule type is not expanded unless an action reads into it.
		{"rule a = x:\"x\" y:b? => list($x, $y)\nrule b = z:a => $z", "a", `[]*(node[string] | b)`},
		// Rule references stay symbolic, so a recursive rule needs no expansion.
		{`rule a = x:("(" a ")")? => $x`, "a", `*node[(node[string], a, node[string])]`},
		// An error value from recovery counts as an empty list for the list arguments of foldl,
		// foldr, map and concat: the error contributes no element to the result.
		{"rule a = x:(b #recover(skip=\"y\")) => concat($x, list(\"s\"))\nrule b []string = \"b\" => list(\"b\")", "a", `[]string`},
		{"rule a = x:(b #recover(skip=\"y\")) => concat(list(\"s\"), $x, $x)\nrule b []string = \"b\" => list(\"b\")", "a", `[]string`},
		{"rule a = x:(b #recover(skip=\"y\")) => map($x, (i) => len(i))\nrule b []string = \"b\" => list(\"b\")", "a", `[]int`},
		{"rule a = x:(b #recover(skip=\"y\")) => foldl(0, $x, (n, i) => n + len(i))\nrule b []string = \"b\" => list(\"b\")", "a", `int`},
		{"rule a = x:(b #recover(skip=\"y\")) => filter($x, (i) => len(i) > 0)\nrule b []string = \"b\" => list(\"b\")", "a", `[]string`},
		{"rule a = x:(b #recover(skip=\"y\")) => foldr(0, $x, (n, i) => n + len(i))\nrule b []string = \"b\" => list(\"b\")", "a", `int`},
	} {
		types, errs := valueTypesOf(t, tc.src)
		if len(errs) > 0 {
			t.Errorf("%q: %v", tc.src, errs)
		}
		if got := types[tc.rule].String(); got != tc.want {
			t.Errorf("%q: rule %s\ngot  %s\nwant %s", tc.src, tc.rule, got, tc.want)
		}
	}
}

// Actions with type errors are reported in the value model.
func TestValueActionErrors(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{`rule a = x:"x" => $x.Source`, "the source information of a node is not accessible from actions"},
		{`rule a = x:"x" => text(1)`, "text: invalid argument int"},
		{`rule a = x:"x" => text(list($x))`, "text: invalid argument []node[string]"},
		{`rule a = x:"x" => $x.startPos`, ".startPos is removed: use .Start or .End"},
		{`rule a = x:"x" => $x.children`, ".children is removed: use .Value"},
		{`rule a = x:"x" => $x.$y`, "node[string] has no capture y"},
		{"rule a = x:(b / c) => $x.$y\nrule b = y:\"b\" \"1\"\nrule c = \"c\"", "node[string] has no capture y"},
		{`rule a = x:"x"? => $x.Value`, "cannot access .Value of *node[string]: the value may be nil"},
		{`rule a = x:"x" => $x.Value + 1`, "invalid operands string and int for +"},
		{`rule a = x:"x" => $x[0]`, "cannot index node[string]"},
		{"rule a = x:(b c) => $x[2]\nrule b = \"b\"\nrule c = \"c\"", "index 2 is out of range for (b, c)"},
		{"rule a = x:(b c) => $x.Value[2]\nrule b = \"b\"\nrule c = \"c\"", "index 2 is out of range for (b, c)"},
		{`rule a = x:"x" => map($x, (i) => i)`, "map: expected a list, got node[string]"},
		{"type Foo = { Name string }\nrule a = x:\"x\" => Foo{Name: $x}", "cannot use node[string] as string in field Name of Foo"},
		{"type Foo = { Name node[string] }\nrule a = x:\"x\" #missing => Foo{Name: $x}", "cannot use node[string] | missing as node[string] in field Name of Foo"},
		// Only a missing token has the fields expected and message.
		{`rule a = x:"x" #missing => $x.expected`, "node[string] | missing has no field expected in every member: node[string] lacks it; cast the value to a member that has it, as in x.(T).expected"},
		{`rule a = x:("x" #recover(skip="y")) => $x.(error).message`, "error has no field message"},
		{`rule a = x:"x" => $x.expected`, "node[string] has no field expected"},
		{"type Foo = {}\nrule a = x:\"x\" => []Foo{$x}", "cannot use node[string] as Foo in list constructor"},
		// A rule of a text struct type without an action does not produce one.
		{"type Word = { Text string }\nrule a Word = [a-z]+", "rule a produces node[[]node[string]], which is not assignable to Word"},
		{"type Word = { Text string }\nrule a = _ => Word{Text: 1}", `cannot use int as string in field Text of Word`},
		{"type Foo = {}\nrule a Foo = x:\"x\" => $x", "rule a produces node[string], which is not assignable to Foo"},
		{`rule a = x:"x" => filter($x.Value, (i) => i)`, "filter: expected a list, got string"},
		// A node that may be an error is not a list.
		{`rule a = x:("x" #recover(skip="y")) => filter($x, (i) => true)`, "filter: expected a list, got node[string] | error"},
		{`rule a = x:("x" #recover(skip="y")) => concat($x, list(1))`, "concat: expected a list, got node[string] | error"},
		{"rule a = x:\"x\" y:b => list($x, $y.Value)\nrule b = z:a => $z", "[]node[string] | []unknown has no field Value"},
	} {
		_, errs := valueTypesOf(t, tc.src)
		found := false
		for _, e := range errs {
			found = found || e.Msg == tc.want
		}
		if !found {
			t.Errorf("%q: want error %q, got %v", tc.src, tc.want, errs)
		}
	}
}

// The rules of a cycle of four rules through actions have the same types and errors in every
// order.
func TestValueActionCycleOrder(t *testing.T) {
	rules := []string{
		"rule r = x:a y:c \"q\" => len($x) + len($y)",
		"rule a = x:b z:r \"q\" => len($x) + len($z)",
		"rule b = x:a \"q\" => $x + 1",
		"rule c = x:b \"q\" => $x + 1",
	}
	var want string
	var permute func(k int)
	permute = func(k int) {
		if k == len(rules) {
			types, errs := valueTypesOf(t, strings.Join(rules, "\n"))
			if len(errs) == 0 {
				t.Fatal("no errors: len of an int is an error")
			}
			var msgs []string
			for _, e := range errs {
				msgs = append(msgs, e.Msg)
			}
			got := fmt.Sprintf("r=%s a=%s b=%s c=%s %v", types["r"], types["a"], types["b"], types["c"], msgs)
			if want == "" {
				want = got
			} else if got != want {
				t.Errorf("order %q:\ngot  %s\nwant %s", rules, got, want)
			}
			return
		}
		for i := k; i < len(rules); i++ {
			rules[k], rules[i] = rules[i], rules[k]
			permute(k + 1)
			rules[k], rules[i] = rules[i], rules[k]
		}
	}
	permute(0)
}

// A cycle whose values grow in every round ends with values not known.
func TestValueActionCycleWidens(t *testing.T) {
	types, errs := valueTypesOf(t, `rule a = x:"x" y:a? => list(concat(list($x), $y))`)
	if len(errs) > 0 {
		t.Errorf("errors %v", errs)
	}
	if got := types["a"].String(); !strings.Contains(got, "unknown") {
		t.Errorf("got %s", got)
	}
}

// Errors in rules computed on demand are kept, also from a lambda typed more than once, and the
// rules of a cycle through actions have the same types and errors in either order.
func TestValueActionsOnDemand(t *testing.T) {
	for _, src := range []string{
		"rule a = x:\"x\"* y:b => foldl(0, $x, (n, i) => n + len($y.Value))\nrule b = z:\"z\" => $z.Source",
		"rule b = z:\"z\" => $z.Source\nrule a = x:\"x\"* y:b => foldl(0, $x, (n, i) => n + len($y.Value))",
	} {
		if _, errs := valueTypesOf(t, src); len(errs) != 1 {
			t.Errorf("%q: errors %v", src, errs)
		}
	}
	var want string
	for _, src := range []string{
		"rule a = x:b => len($x)\nrule b = y:a => $y + \"s\"",
		"rule b = y:a => $y + \"s\"\nrule a = x:b => len($x)",
	} {
		types, errs := valueTypesOf(t, src)
		var msgs []string
		for _, e := range errs {
			msgs = append(msgs, e.Msg)
		}
		got := fmt.Sprintf("a=%s b=%s %v", types["a"], types["b"], msgs)
		if want == "" {
			want = got
		} else if got != want {
			t.Errorf("order changes the result:\n%s\n%s", want, got)
		}
		if !strings.Contains(got, "invalid operands int and string for +") {
			t.Errorf("%q: %s", src, got)
		}
	}
}

// The value checker reports the errors of actions that do not depend on values being nodes.
func TestValueCheckerDiagnostics(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{`var x int
rule main = "a" {x := (y) => 1}`, "functions can only be passed to filter, foldl, foldr, or map"},
		{`rule main = xs:"a"* => map($xs, (x, y) => x)`, "map: expected a function of 1 parameters"},
		{`rule main = xs:"a"* => filter($xs, 1)`, "filter: expected a function of 1 parameters"},
		{`rule main = xs:"a"* => foldl(nil, $xs, (a) => a)`, "foldl: expected a function of 2 parameters"},
		{"var v string\nrule main = x:\"a\" {v := $x} \"b\"", "cannot use node[string] as string in the binding of variable v"},
		{"var v int\nrule main = \"a\" {v := \"s\"} \"b\"", "cannot use string as int in the binding of variable v"},
		{`rule main = x:"a" => $x.(int)`, "cannot cast node[string] to int"},
		{`rule main = "a" => (1).(string)`, "cannot cast int to string"},
		{"rule main = x:n => $x.(P)\n" + castRules, "cannot cast Num to P"},
		{"type Int = { Text string }\nvar x int\nrule main = {x := 1} \"x\" => []Int{x}", "cannot use int as Int in list constructor"},
		{"type Int = { Text string }\nrule main = d:dyn => []Int{$d}\nrule dyn _ = ds / di\nrule ds = \"b\" => \"s\"\nrule di = _ => 1", "cannot use _ as Int in list constructor: the type of the value is not known; convert it with a cast, as in value.(Int)"},
		{"type E = { X node[string] }\nrule e E = #operators {\n    operand v1:\"1\" => E{X: $v1}\n    level { infix left \"+\" }\n}",
			"operators of e without an action produce a tuple node, which is not assignable to E"},
		{"type E = { X node[string] }\nrule e E = #operators {\n    operand \"1\"\n}", "Operators Rule e produces node[string], which is not assignable to E"},
	} {
		_, errs := valueTypesOf(t, tc.src)
		found := false
		for _, e := range errs {
			found = found || e.Msg == tc.want
		}
		if !found {
			t.Errorf("%q: want error %q, got %v", tc.src, tc.want, errs)
		}
	}
	// Casts that can succeed, variables of the allowed types and functions passed to list
	// functions are not errors.
	for _, src := range []string{
		"rule main = x:(n / w) $$ => $x.(Num)\n" + castRules,
		"rule main = x:(n+ / w) $$ => $x.([]Num)\n" + castRules,
		"rule main = x:(n / w)? $$ => $x.(*Num)\n" + castRules,
		"rule main = x:(n / w / pair) $$ => $x.(Num | P)\n" + castRules,
		"rule main = x:(pair / w) $$ => $x.(P).N\n" + castRules,
		`var v string
var n int
var b bool
rule main = x:"a" {v := text($x)} {n := len($x)} {b := n > 0} "b"`,
		`rule main = xs:"a"* => foldl(0, $xs, (a, x) => a + 1)`,
		// A list whose elements may be nil holds none when the cast succeeds.
		`rule main = xs:("a"?)* => $xs.Value.([]node[string])`,
		"type Int = { Text string }\nrule main = x:i => []Int{$x}\nrule i Int = t:\"1\" => Int{Text: text($t)}",
	} {
		if _, errs := valueTypesOf(t, src); len(errs) > 0 {
			t.Errorf("%q: unexpected errors %v", src, errs)
		}
	}
}

// joinMemberRules declares the joins whose members TestMemberAccessOnJoinTypes accesses; the
// engine's member-join tests parse with the same rules.
const joinMemberRules = `type A = { F string; X int }
type B = { F int }
type C = { F string; In A }
type D = { In B }
type N = node[string]
type U ~ A | B
type S ~ A | C
type V ~ C | D
rule a = "a" => A{F: "a", X: 1}
rule b = "b" => B{F: 2}
rule c = "c" => C{F: "c", In: A{F: "ca", X: 3}}
rule d = "d" => D{In: B{F: 4}}
rule n N = [0-9]+ #atomic
rule w = [a-z]+ #atomic
rule u U = a / b
rule s S = a / c
rule v V = c / d
`

func TestMemberAccessOnJoinTypes(t *testing.T) {
	for _, tc := range []struct{ src, rule, want string }{
		{joinMemberRules + "rule main = x:s => $x.F", "main", `string`},
		{joinMemberRules + "rule main = x:u => $x.F", "main", `string | int`},
		{joinMemberRules + "rule main = x:v => $x.In", "main", `A | B`},
		{joinMemberRules + "rule main = x:v => $x.In.F", "main", `string | int`},
		{joinMemberRules + "rule main = x:(n / w) => $x.Start", "main", `int`},
		{joinMemberRules + "rule main = x:(n / w) => $x.Value", "main", `string`},
		// A cast to a member that has the field is accepted.
		{joinMemberRules + "rule main = x:u => $x.(A).X", "main", `int`},
	} {
		types, errs := valueTypesOf(t, tc.src)
		if len(errs) > 0 {
			t.Errorf("%q: %v", tc.src, errs)
			continue
		}
		if got := types[tc.rule].String(); got != tc.want {
			t.Errorf("%q: %s, want %s", tc.src, got, tc.want)
		}
	}
}
