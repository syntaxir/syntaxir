package check

import (
	"testing"

	"syntaxir.dev/sxir/internal/diagnostic"
	"syntaxir.dev/sxir/internal/frontend/desugar"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/internal/testing/starttest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// checkedValueTypes returns the value types of the rules of src and the errors of their actions,
// with the rules of inline actions. When the checker rejects src, the errors are those it reports.
func checkedValueTypes(t *testing.T, src string) (map[string]types.Ty, diagnostic.ErrorList) {
	t.Helper()
	g, err := parseTest(src)
	if err != nil {
		t.Fatalf("%q: %v", src, err)
	}
	p, err := compileStatic(g, Options{}, nil)
	if list, ok := err.(diagnostic.ErrorList); ok {
		return nil, list
	}
	if err != nil {
		t.Fatalf("%q: %v", src, err)
	}
	return ValueTypes(p.Checker(), nil)
}

// The checker rejects each grammar whose values would leave their types, or whose actions would
// raise a run-time error that spec/proofs/type-soundness.md does not list: a node that locates its
// captures like another but holds captures of other types, an element of a typed list with a part
// of the type that is not known inside a node, the tuple node of an operator without an action with
// such a part where the rule's declared type is more specific, a capture read by a predicate that
// runs before it may be made, and a comparison of values that may be of different kinds.
func TestTypeSoundnessRejections(t *testing.T) {
	const g = "rule g = (\"(\" x:g \")\" => list(list($x[0]))) / (\"a\" => list(1))\n"
	for _, tc := range []struct{ name, src, want string }{
		{"a foldl accumulator with captures of another type",
			"rule s node[string] = i:(&(k:\"x\") \"x\") xs:(&(k:n) [0-9])* => foldl($i, $xs, (acc, e) => e).$k\nrule n = [0-9] => 1",
			"rule s produces node[string] | int, which is not assignable to node[string]"},
		{"a foldl accumulator with a capture of a type that is not known",
			"rule s node[string] = i:(&(k:\"x\") \"x\") xs:(&(k:g) \"a\")* => foldl($i, $xs, (acc, e) => e).$k\n" + g,
			"cannot use unknown as node[string] in result of rule s: the type of the value is not known; convert it with a cast, as in value.(node[string])"},
		{"a join of nodes whose captures differ only in type",
			"rule s int = x:(a / b) => $x.$k\nrule a = &(k:n) [0-9]\nrule b = &(k:\"s\") \"s\"\nrule n = [0-9] => 1",
			"rule s produces int | node[string], which is not assignable to int"},
		{"a typed list of nodes with a part that is not known",
			"rule s []node[(node[string], node[string])] = x:(\"q\" g) => []node[(node[string], node[string])]{$x}\n" + g,
			"cannot use node[(node[string], g)] as node[(node[string], node[string])] in list constructor: the type of the value is not known; convert it with a cast, as in value.(node[(node[string], node[string])])"},
		{"the tuple node of an operator with a part that is not known",
			"rule s = e\nrule e node[(_, node[string], _)] = #operators {\n    operand \"x\" \"y\" \"z\"\n    level { infix left g }\n}\n" + g,
			`cannot use node[(node[(_, node[string], _)], g, node[(_, node[string], _)]), {"lhs": 0, "op": 1, "rhs": 2}] as node[(_, node[string], _)] in result of rule e: the type of the value is not known; convert it with a cast, as in value.(node[(_, node[string], _)])`},
		{"the tuple node of an operator converted to a named node type",
			"type N = node[(_, node[string], _)]\nrule s = x:e => text($x.Value[1])\nrule e N = #operators {\n    operand atom\n    level { infix left g }\n}\nrule atom N = \"x\" \"y\" \"z\"\n" + g,
			`cannot use node[(N, g, N), {"lhs": 0, "op": 1, "rhs": 2}] as node[(_, node[string], _)] in result of rule e: the type of the value is not known; convert it with a cast, as in value.(node[(_, node[string], _)])`},
		// A predicate runs before the captures that follow it, and after a failed alternative or a
		// recovered expression has undone its own.
		{"a predicate before the capture it reads",
			"rule s = (x:\"a\")? &{$x.Start >= 0} x:\"b\"",
			"cannot access .Start of *node[string]: the value may be nil"},
		{"a predicate after a failed alternative",
			"rule s = x:\"a\" \"z\" / &{$x.Start >= 0} \"b\"",
			"cannot access .Start of *node[string]: the value may be nil"},
		{"a predicate after a capture made in only one alternative",
			"rule s = (x:\"a\" / \"b\") &{$x.Start >= 0} \"c\"",
			"cannot access .Start of *node[string]: the value may be nil"},
		{"a predicate after a recovered expression",
			"rule s = (x:\"a\" \"b\") #recover(skip=\"z\") &{$x.Start >= 0} \"c\"",
			"cannot access .Start of *node[string]: the value may be nil"},
		{"a predicate inside the operand of the capture it reads",
			"rule s = x:(\"a\" &{$x.Start >= 0})",
			"cannot access .Start of *node[(node[string],)]: the value may be nil"},
		// == and != compare values that may be of different kinds only when one is nil.
		{"a comparison of a join of a node and an int",
			"rule s = x:(n / \"s\") => $x == 1\nrule n = [0-9] => 1",
			"invalid operands int | node[string] and int for ==: nodes and other structured values cannot be compared; use text(x), or .Start and .End"},
		{"a comparison of an optional node",
			"rule s = x:\"e\"? => $x != \"e\"",
			"invalid operands *node[string] and string for !=: nodes and other structured values cannot be compared; use text(x), or .Start and .End"},
		{"a comparison of an optional int with a string",
			"rule s = x:n? => $x == \"s\"\nrule n = [0-9] => 1",
			"invalid operands *int and string for =="},
		{"a comparison of a recovered string node",
			"rule s = x:(\"a\" #recover(skip=\"b\")) => $x == \"a\"",
			"invalid operands node[string] | error and string for ==: nodes and other structured values cannot be compared; use text(x), or .Start and .End"},
		{"a comparison of a recovered int",
			"rule s = x:(n #recover(skip=\"b\")) => $x == 1\nrule n = [0-9] => 1",
			"invalid operands int | error and int for ==: nodes and other structured values cannot be compared; use text(x), or .Start and .End"},
		{"a comparison of a join of scalars",
			"rule s = x:(n / m) => $x == 1\nrule n = [0-9] => 1\nrule m = \"m\" => \"m\"",
			"invalid operands int | string and int for =="},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, errs := checkedValueTypes(t, tc.src)
			for _, e := range errs {
				if e.Msg == tc.want {
					return
				}
			}
			t.Errorf("want error %q, got %v", tc.want, errs)
		})
	}
}

// The grammars beside the rejected ones of TestTypeSoundnessRejections keep their types where the
// values fit: a capture of the join of the types it may have, a part of the type that is not known
// where the declared type has _, and a capture type the accumulator of foldl widens to.
func TestTypeSoundnessAccepted(t *testing.T) {
	const g = "rule g = (\"(\" x:g \")\" => list(list($x[0]))) / (\"a\" => list(1))\n"
	for _, tc := range []struct{ name, src, rule, want string }{
		{"a foldl accumulator widened to the captures of the elements",
			"rule s = i:(&(k:\"x\") \"x\") xs:(&(k:n) [0-9])* => foldl($i, $xs, (acc, e) => e).$k\nrule n = [0-9] => 1",
			"s", "node[string] | n"},
		{"a capture in a join of nodes that locate it alike",
			"rule s = x:(a / b) => $x.$k\nrule a = &(k:n) [0-9]\nrule b = &(k:\"s\") \"s\"\nrule n = [0-9] => 1",
			"s", "n | node[string]"},
		{"a node with a part that is not known where the list type has _",
			"rule s = x:(\"q\" g) => []node[(node[string], _)]{$x}\n" + g,
			"s", "[]node[(node[string], _)]"},
		{"a captured node of the same captures",
			"rule s = i:(&(k:\"x\") \"x\") xs:(&(k:\"y\") \"y\")* => foldl($i, $xs, (acc, e) => e).$k",
			"s", "node[string]"},
		{"a predicate after the capture it reads",
			"rule s = x:\"a\" &{$x.Start >= 0} (&{$x.End == 1} x:\"b\")? => 1",
			"s", "int"},
		{"a predicate after a capture made in every alternative",
			"rule s = (x:\"a\" / x:\"b\" \"c\") &(k:\"d\") {$x.Start == 0 && $k.Start > 0} => 1",
			"s", "int"},
		{"a predicate after a capture in its own alternative",
			"rule s = \"z\" / y:\"a\" {$y.Start == 0} \"c\" => 1",
			"s", "int"},
		{"a predicate that compares a capture not made yet with nil",
			"rule s = (x:\"a\")? &{$x == nil} x:\"b\" => 1",
			"s", "int"},
		{"a predicate in a repetition element after its capture",
			"rule s = (y:\"c\" &{$y.Start >= 0})* => 1",
			"s", "int"},
		{"a comparison of an optional int with an int",
			"rule s = x:n? => $x == 1\nrule n = [0-9] => 1",
			"s", "bool"},
		{"a comparison of a node with nil",
			"rule s = x:(n / \"s\") => $x == nil\nrule n = [0-9] => 1",
			"s", "bool"},
		{"a foldl accumulator with a capture of a type that is not known and elements with a known one",
			"rule s = i:(&(k:g) \"x\") xs:(&(k:\"y\") \"y\")* => foldl($i, $xs, (acc, e) => e).$k\n" + g,
			"s", "g | node[string]"},
		{"a comparison of a recovered value with nil",
			"rule s = x:(\"a\" #recover(skip=\"b\")) y:(n #recover(skip=\"c\")) => ($x == nil, $y != nil)\nrule n = [0-9] => 1",
			"s", "(bool, bool)"},
		{"predicates that read captures of literals that may be inserted",
			"rule s = x:\"a\" #missing &{$x.Start == 0} y:m {$y != nil && $x.End <= $y.Start} => ($x, $y)\nrule m = \"b\" #missing",
			"s", "(node[string] | missing, m)"},
		{"a comparison of a value of type _",
			"rule s = x:t => $x == 1\nrule t _ = \"t\"",
			"s", "bool"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vt, errs := checkedValueTypes(t, tc.src)
			if len(errs) > 0 {
				t.Fatalf("errors: %v", errs)
			}
			if got := vt[tc.rule]; got == nil || got.String() != tc.want {
				t.Errorf("rule %s has type %v, want %s", tc.rule, got, tc.want)
			}
		})
	}
}

// nestedInCaptures returns a node type nested n deep in node types whose value is a tuple of the
// inner node type and whose capture l holds it as well, so that 2^n paths lead to leaf: through a
// capture one level shallower than through the value, as in the types the checker infers.
func nestedInCaptures(n int, leaf types.Ty) types.Ty {
	t := types.Ty(types.NodeTy{Value: leaf})
	for range n {
		t = types.NodeTy{Value: types.TupleTy{Elems: []types.Ty{t}}, Caps: []types.CapIndex{{Name: "l", Paths: [][]int{{0}}, T: t}}}
	}
	return t
}

// TestCaptureTypesSearchedOnce checks that the checks that follow the types of captures (uncertain
// and needsCast) do not follow every path to the parts of nested node types: a nesting 15 deep
// instead of 8, with 2^7 times as many paths to the innermost parts, takes at most 16 times as many
// visits of types, where every path must be searched to find nothing.
func TestCaptureTypesSearchedOnce(t *testing.T) {
	g, err := parser.Parse("rule s = \"s\"")
	if err != nil {
		t.Fatal(err)
	}
	m, err := Check(starttest.MarkAll(g), Options{}, nil, desugar.InlineNames{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	v := newValueInference(m.Checker(), nil, map[*ast.FieldAccess]bool{}, newValueRecord())
	visits := func(n int) (uncertain, needsCast int) {
		known := newKnownParts()
		if v.uncertainIn(nestedInCaptures(n, types.TyString), known) {
			t.Fatalf("depth %d: a node type of strings is uncertain", n)
		}
		uncertain = known.searched
		unknown := nestedInCaptures(n, types.TyAny)
		known = newKnownParts()
		if !v.uncertainIn(unknown, known) || v.needsCastAt(unknown, unknown, 0, known) {
			t.Fatalf("depth %d: a node type of unknown parts is not uncertain or needs a cast to itself", n)
		}
		return uncertain, known.searched
	}
	u8, n8 := visits(8)
	u15, n15 := visits(15)
	t.Logf("visits: uncertain %d and %d, needsCast %d and %d", u8, u15, n8, n15)
	if u15 > 16*u8 || n15 > 16*n8 {
		t.Errorf("visits grow from depth 8 to 15 as a walk of every path does: uncertain %d to %d, needsCast %d to %d", u8, u15, n8, n15)
	}
}
