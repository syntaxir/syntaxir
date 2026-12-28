package complexity

import (
	"context"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/testing/starttest"
)

// TestHeldReads checks which joins on a recursion the classifier takes as doubling the value of the
// rule: those that hold the value of one call twice, by whatever names, indexes and members they
// read it. A join that holds it once, or the values of different calls or elements, adds a constant
// or another value on each level, and its copies cost n^2, or n^3 when it adds the text of the call.
// No case is below what the compute units of a parse of nested parentheses grow by.
func TestHeldReads(t *testing.T) {
	const main = "@start\nrule main = v:r => len($v)\n"
	const text = "@start\nrule main = v:r => $v\n"
	const outside = "@start\nrule main = \"<\" t:(\"b\")* \">\" {v := text($t)} w:r => $w\n"
	const fields = "type B = { L string; R string }\n"
	for _, c := range []struct {
		name, src string
		class     ComplexityClass
		degree    int
	}{
		{"an index and the capture inside", main + `rule r = ("(" x:(y:r ";") ")" => $x[0] + $y) / (l:"b" => text($l))` + "\n", ClassExp, 0},
		{"one index twice", main + `rule r = ("(" x:(y:r ";") ")" => $x[0] + $x[0]) / (l:"b" => text($l))` + "\n", ClassExp, 0},
		{"nested captures", main + `rule r = ("(" x:(y:r) ";" ")" => $x + $y) / (l:"b" => text($l))` + "\n", ClassExp, 0},
		{"nested captures around a choice", main + `rule r = ("(" x:(y:r / "q") ";" ")" => $x + $y) / (l:"b" => text($l))` + "\n", ClassExp, 0},
		{"one index", main + `rule r = ("(" x:(y:r ";") ")" => $x[0] + "c") / (l:"b" => text($l))` + "\n", ClassPoly, 2},
		{"an index and another match", main + `rule r = ("(" x:(y:r ";") z:"b"? ")" => $x[0] + text($z)) / (l:"b" => text($l))` + "\n", ClassPoly, 2},
		{"indexes of lists built in the action", main + `rule r = ("(" y:r ";" ")" => list($y, $y)[0] + list($y)[0]) / (l:"b" => text($l))` + "\n", ClassExp, 0},
		{"an index of a tuple", main + `rule r = ("(" y:r ";" ")" => ($y, 1)[0] + $y) / (l:"b" => text($l))` + "\n", ClassExp, 0},
		{"a join in the element that an index takes", main + `rule r = ("(" y:r ";" ")" => list($y + $y)[0]) / (l:"b" => text($l))` + "\n", ClassExp, 0},
		{"a join in another element", main + `rule r = ("(" y:r ";" ")" => list($y + $y, "c")[1]) / (l:"b" => text($l))` + "\n", ClassPoly, 2},
		{"a field", fields + main + `rule r = ("(" y:r ";" ")" => B{L: $y, R: "c"}.L + $y) / (l:"b" => text($l))` + "\n", ClassExp, 0},
		{"a join in the field that a member takes", fields + main + `rule r = ("(" y:r ";" ")" => B{L: $y + $y, R: "c"}.L) / (l:"b" => text($l))` + "\n", ClassExp, 0},
		{"an index of the node of a call", main + `rule r = ("(" x:s ")" => $x[0] + $x[0]) / (l:"b" => text($l))` + "\n" + `rule s = y:r ";"` + "\n", ClassExp, 0},
		{"an index of the list of a call", main + `rule r = ("(" x:s ")" => $x[0] + $x[0]) / (l:"b" => text($l))` + "\n" + `rule s = y:r ";" => list($y)` + "\n", ClassExp, 0},
		{"an index of the list of a call, once", main + `rule r = ("(" x:s ")" => $x[0] + "c") / (l:"b" => text($l))` + "\n" + `rule s = y:r ";" => list($y)` + "\n", ClassPoly, 2},
		{"a field of the value of a call", fields + main + `rule r = ("(" x:s ")" => $x.L + $x.L) / (l:"b" => text($l))` + "\n" + `rule s B = y:r ";" => B{L: $y, R: "c"}` + "\n", ClassExp, 0},
		{"different fields that hold one value", fields + main + `rule r = ("(" x:s ")" => $x.L + $x.R) / (l:"b" => text($l))` + "\n" + `rule s B = y:r ";" => B{L: $y, R: $y}` + "\n", ClassExp, 0},
		{"different fields that hold different values", fields + main + `rule r = ("(" x:s ")" => $x.L + $x.R) / (l:"b" => text($l))` + "\n" + `rule s B = a:r "," b:r ";" => B{L: $a, R: $b}` + "\n", ClassPoly, 2},
		{"different indexes of a sequence", main + `rule r = ("(" x:(a:r "," b:r) ";" ")" => $x[0] + $x[2]) / (l:"b" => text($l))` + "\n", ClassPoly, 2},
		{"casts of an index", main + `rule r = ("(" x:(y:r ";") ")" => $x[0].(string) + $x[0].(string)) / (l:"b" => text($l))` + "\n", ClassExp, 0},
		{"the text of an index", main + `rule r = ("(" x:(y:r ";") ")" => text($x[0]) + text($x[0])) / (l:"b" => text($l))` + "\n", ClassExp, 0},
		{"an index of the element of a fold", main + `rule r = ("(" xs:(y:r ";")+ ")" => foldl("", $xs, (a, e) => a + e[0] + e[0])) / (l:"b" => text($l))` + "\n", ClassExp, 0},
		{"an index of the element of a fold, once", main + `rule r = ("(" xs:(y:r ";")+ ")" => foldl("", $xs, (a, e) => a + e[0])) / (l:"b" => text($l))` + "\n", ClassPoly, 2},
		{"the element of a bounded fold twice", main + `rule r = ("(" x:r ";" ")" => foldl("", list($x), (a, e) => a + e + e)) / (l:"b" => text($l))` + "\n", ClassExp, 0},
		{"the element of a bounded fold, once", main + `rule r = ("(" x:r ";" ")" => foldl("", list($x), (a, e) => a + e)) / (l:"b" => text($l))` + "\n", ClassPoly, 2},
		{"a bounded fold over one value twice", main + `rule r = ("(" x:r ";" ")" => foldl("", list($x, $x), (a, e) => a + e)) / (l:"b" => text($l))` + "\n", ClassExp, 0},
		{"a bounded fold over different values", main + `rule r = ("(" a:r "," b:r ";" ")" => foldl("", list($a, $b), (s, e) => s + e)) / (l:"b" => text($l))` + "\n", ClassPoly, 2},
		{"a bounded fold over a repetition", main + `rule r = ("(" xs:(v:r ";" "k"?) #repeat(1,2) ")" => foldl("", $xs, (s, e) => s + e.$v)) / (l:"b" => text($l))` + "\n", ClassPoly, 2},
		{"a bounded fold that takes an element in two ways", main + `rule r = ("(" xs:(v:r ";" "k"?) #repeat(1,2) ")" => foldl("", $xs, (s, e) => s + e.$v + e[0])) / (l:"b" => text($l))` + "\n", ClassExp, 0},
		{"a bounded fold that doubles its accumulator", main + `rule r = ("(" a:r ";" ")" => foldl("", list($a, "c"), (s, e) => s + s + e)) / (l:"b" => text($l))` + "\n", ClassExp, 0},
		{"different alternatives", main + `rule r = ("(" x:(r / u) ";" ")" => $x + "c") / (l:"b" => text($l))` + "\n" + `rule u = "u" y:r => $y` + "\n", ClassPoly, 2},
		{"the length of a join", main + `rule r = ("(" x:(y:r ";") ")" => foldl("c", list(len($x[0] + $x[0])), (a, e) => a)) / (l:"b" => text($l))` + "\n", ClassPoly, 2},
		{"an index with a member of a node", text + `rule r string = ("(" p:q ")" => $p[0] + $p.$y) / (z:"a" => "a")` + "\n" + `rule q = y:r ";"` + "\n", ClassExp, 0},
		{"an index with a member of an element", text + `rule r string = ("(" z:(x:(y:r ";"))* ")" => $z[0].$y + $z[0].$x[0]) / (z:"a" => "a")` + "\n", ClassExp, 0},
		{"an index with a member of the node of a call in a repetition", text + `rule r string = ("(" z:q* ")" => $z[0][0] + $z[0].$y) / (z:"a" => "a")` + "\n" + `rule q = y:r ";"` + "\n", ClassExp, 0},
		{"members with an index in the node of a call", text + `rule r string = ("(" p:q ")" => $p[0].$y + $p.$x[0]) / (z:"a" => "a")` + "\n" + `rule q = x:(y:r ";") ""` + "\n", ClassExp, 0},
		{"a constant and a computed index", text + `rule r string = ("(" z:(y:r ";")* ")" => $z[0].$y + $z[len($z) - 1].$y) / (z:"a" => "a")` + "\n", ClassExp, 0},
		{"a variable that holds the call", "var v string\n" + text + `rule r string = ("(" x:(y:r ";") {v := $y} {v := v + $x[0]} ")" => v) / (z:"a" => "a")` + "\n", ClassExp, 0},
		{"a variable that holds the call, once", "var v string\n" + text + `rule r string = ("(" x:(y:r ";") {v := $y} {v := v + "c"} ")" => v) / (z:"a" => "a")` + "\n", ClassPoly, 2},
		{"the text around a call with its value", text + `rule r string = ("(" x:(y:r ";") ")" => text($x) + $y) / (z:"a" => "a")` + "\n", ClassPoly, 3},
		{"the value of a call with the text around it", text + `rule r string = ("(" x:(y:r ";") ")" => $y + text($x)) / (z:"a" => "a")` + "\n", ClassPoly, 3},
		{"the text around a call with an index", text + `rule r string = ("(" x:(y:r ";") ")" => text($x) + $x[0]) / (z:"a" => "a")` + "\n", ClassPoly, 3},
		{"the text around a call in a list", text + `rule r string = ("(" x:(y:r ";") ")" => list($y, text($x))[1] + $y) / (z:"a" => "a")` + "\n", ClassPoly, 3},
		{"a variable that reads itself", "var v string\n" + text + `rule r string = ("(" x:r ";" {v := v + $x} ")" => v) / (z:"a" => "a")` + "\n", ClassPoly, 3},
		{"a variable that a later call holds", "var v string\n" + text + `rule r string = ("(" y:r ";" {v := $y} z:r ")" => $z + $y) / ("a" => v + "c")` + "\n", ClassExp, 0},
		{"the text of an index of a repetition twice", text + `rule r string = ("(" z:(y:r ";")+ ")" => text($z[0]) + text($z[0])) / (z:"a" => "a")` + "\n", ClassPoly, 2},
		{"the text of an index of a repetition with a member", text + `rule r string = ("(" z:(y:r ";")+ ")" => text($z[0]) + $z[0].$y) / (z:"a" => "a")` + "\n", ClassPoly, 3},
		{"the parts of a list that a called rule builds from a variable", "var v string\n" + text + `rule r string = ("(" p:q ")" => $p[0] + $p[1]) / (z:"a" => "a")` + "\n" + `rule q = y:r ";" {v := $y} => list(v, v)` + "\n", ClassExp, 0},
		{"the parts of a list of a variable and its capture", "var v string\n" + text + `rule r string = ("(" p:q ")" => $p[0] + $p[1]) / (z:"a" => "a")` + "\n" + `rule q = y:r ";" {v := $y} => list(v, $y)` + "\n", ClassExp, 0},
		{"a variable in a fold over a repetition", "var v string\n" + text + `rule r string = ("(" y:r ";" {v := $y} z:(",")* ")" => foldl("", $z, (a, e) => a + v)) / (z:"a" => "a")` + "\n", ClassExp, 0},
		{"a variable in a map over a repetition", "var v string\n" + text + `rule r string = ("(" y:r ";" {v := $y} z:(",")* ")" => foldl("", map($z, (e) => v), (a, e) => a + e)) / (z:"a" => "a")` + "\n", ClassExp, 0},
		{"a capture in a fold over a repetition", "var v string\n" + text + `rule r string = ("(" y:r ";" z:(",")* ")" => foldl("", $z, (a, e) => a + $y)) / (z:"a" => "a")` + "\n", ClassExp, 0},
		{"a variable in a fold in a called rule", "var v string\n" + text + `rule r string = ("(" y:r ";" {v := $y} x:s ")" => $x) / (z:"a" => "a")` + "\n" + `rule s = z:(",")* => foldl("", $z, (a, e) => a + v)` + "\n", ClassExp, 0},
		{"a variable bound outside the recursion", "var v string\n" + outside + `rule r string = ("(" y:r ")" => $y + v) / (z:"a" => "a")` + "\n", ClassPoly, 3},
		{"a called rule that returns a variable bound outside the recursion", "var v string\n" + outside + `rule r string = ("(" y:r x:s ")" => $y + $x) / (z:"a" => "a")` + "\n" + `rule s = "" => v` + "\n", ClassPoly, 3},
		{"different members of the node of a call", text + `rule r string = ("(" p:q ")" => $p.$a + $p.$b) / (z:"a" => "a")` + "\n" + `rule q = a:r ";" b:("q" => "q")` + "\n", ClassPoly, 2},
		{"the parameter of a map twice", "var v string\n" + text + `rule r string = ("(" y:r ";" {v := $y} q:p ")" => map(list($q), (s) => s + s)[0]) / (z:"a" => "a")` + "\n" + `rule p = "" => v` + "\n", ClassExp, 0},
		{"the parameter of a map with the capture", "var v string\n" + text + `rule r string = ("(" y:r ";" {v := $y} q:p ")" => map(list($q), (s) => s + $y)[0]) / (z:"a" => "a")` + "\n" + `rule p = "" => v` + "\n", ClassExp, 0},
		{"a fold over a list that holds one value twice", "var v string\n" + text + `rule r string = ("(" y:r ";" {v := $y} q:p ")" => foldl("", list($q, $q), (a, e) => a + e)) / (z:"a" => "a")` + "\n" + `rule p = "" => v` + "\n", ClassExp, 0},
		{"the element of a fold twice", "var v string\n" + text + `rule r string = ("(" y:r ";" {v := $y} q:p ")" => foldl("", list($q), (a, e) => a + e + e)) / (z:"a" => "a")` + "\n" + `rule p = "" => v` + "\n", ClassExp, 0},
		{"the initial value and the element of a fold", "var v string\n" + text + `rule r string = ("(" y:r ";" {v := $y} q:p ")" => foldl($q, list($q), (a, e) => a + e)) / (z:"a" => "a")` + "\n" + `rule p = "" => v` + "\n", ClassExp, 0},
		{"an element of the element of a map twice", "var v string\n" + text + `rule r string = ("(" y:r ";" {v := $y} q:p ")" => map(map(list($q), (s) => list(s)), (e) => e[0] + e[0])[0]) / (z:"a" => "a")` + "\n" + `rule p = "" => v` + "\n", ClassExp, 0},
		{"a fold in the steps of a fold", "var v string\n" + text + `rule r string = ("(" y:r ";" {v := $y} q:p ")" => foldl("", list("c", "c"), (a, e) => foldl(a, list($q), (b, f) => b + f))) / (z:"a" => "a")` + "\n" + `rule p = "" => v` + "\n", ClassExp, 0},
		{"an index of the accumulator of a fold", "var v string\n" + text + `rule r string = ("(" y:r ";" {v := $y} q:p ")" => foldl(list("c"), list($q, $q), (a, e) => list(a[0] + e))[0]) / (z:"a" => "a")` + "\n" + `rule p = "" => v` + "\n", ClassUnknown, 0},
		{"the element of a fold, once", "var v string\n" + text + `rule r string = ("(" y:r ";" {v := $y} q:p ")" => foldl("", list($q), (a, e) => a + e)) / (z:"a" => "a")` + "\n" + `rule p = "" => v` + "\n", ClassPoly, 2},
		{"a parameter that holds a value from outside the recursion", "var v string\n" + outside + `rule r string = ("(" y:r q:p ")" => map(list($q), (s) => $y + s)[0]) / (z:"a" => "a")` + "\n" + `rule p = "" => v` + "\n", ClassPoly, 3},
		{"a fold over a value from outside the recursion", "var v string\n" + outside + `rule r string = ("(" y:r q:p ")" => foldl($y, list($q), (a, e) => a + e)) / (z:"a" => "a")` + "\n" + `rule p = "" => v` + "\n", ClassPoly, 3},
		{"a fold from a value from outside the recursion", "var v string\n" + outside + `rule r string = ("(" y:r q:p ")" => foldl($q, list($y), (a, e) => a + e)) / (z:"a" => "a")` + "\n" + `rule p = "" => v` + "\n", ClassPoly, 3},
		{"a variable that holds input of the level", "var v string\n" + text + `rule r string = ("(" t:("b")* {v := text($t)} y:r ")" => $y + v) / (z:"a" => "a")` + "\n", ClassPoly, 2},
		{"a variable that grows by a constant", "var v string\n" + text + `rule r string = ("(" y:r ";" {v := v + "c"} ")" => $y + v) / (z:"a" => "a")` + "\n", ClassPoly, 3},
		{"a variable that takes its value from another one", "var v string\n" + text + `rule r string = ("(" y:r ";" {v := v} ")" => $y + v) / (z:"a" => "a")` + "\n", ClassPoly, 2},
		{"a variable that doubles", "var v string\n" + text + `rule r string = ("(" y:r ";" {v := v + v} ")" => $y + v) / (z:"a" => "a")` + "\n", ClassUnknown, 0},
		{"a fold beside the text and a capture inside", text + `rule r string = ("(" x:(y:r ";") z:(",")* ")" => foldl("", $z, (a, e) => a + text(e)) + text($x) + $y) / (z:"a" => "a")` + "\n", ClassPoly, 3},
		{"a rule of the recursion that gives a value from outside on", "var v string\n" + outside + `rule r string = ("(" y:r p:q ")" => $y + $p) / (z:"a" => "a")` + "\n" + `rule q = ("[" z:r "]" => $z) / ("" => v)` + "\n", ClassPoly, 3},
		{"a fold over a value from outside that the recursion gives on", "var v string\n" + outside + `rule r string = ("(" y:r p:q ")" => foldl($y, list($p), (a, e) => a + e)) / (z:"a" => "a")` + "\n" + `rule q = ("[" z:r "]" => v) / ("" => v)` + "\n", ClassPoly, 3},
		{"an index of a list of a value from outside that the recursion gives on", "var v string\n" + outside + `rule r string = ("(" y:r p:q ")" => $y + $p[0]) / (z:"a" => "a")` + "\n" + `rule q = ("[" z:r "]" => list(v)) / ("" => list(v))` + "\n", ClassPoly, 3},
		{"a chain of calls that gives one value from outside on", "var v string\n" + outside + `rule r string = ("(" y:r ")" => $y + "c") / (z:"a" => v)` + "\n", ClassPoly, 2},
		{"a chain of values beside a call that gives a value from outside on", "var v string\n" + outside + `rule r string = ("(" y:r p:q ")" => $y + "c") / (z:"a" => "a")` + "\n" + `rule q = ("[" z:r "]" => $z) / ("" => v)` + "\n", ClassPoly, 2},
		{"a list of a call and a value from outside", "var v string\n" + outside + `rule r string = ("(" p:q ")" => $p[0] + $p[1]) / (z:"a" => "a")` + "\n" + `rule q = z:r => list($z, v)` + "\n", ClassPoly, 3},
		{"a list of a call and a value from outside that another rule gives", "var v string\n" + outside + `rule r string = ("(" p:q ")" => $p[0] + $p[1]) / (z:"a" => "a")` + "\n" + `rule q = z:r x:s => list($z, $x)` + "\n" + `rule s = "" => v` + "\n", ClassPoly, 3},
		{"a struct of a call and a value from outside", "var v string\n" + outside + `rule r string = ("(" p:q ")" => $p.A + $p.B) / (z:"a" => "a")` + "\n" + `rule q P = z:r => P{A: $z, B: v}` + "\n" + `type P = { A string; B string }` + "\n", ClassPoly, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, err := parser.Parse(c.src)
			if err != nil {
				t.Fatal(err)
			}
			got, err := ClassifyComplexity(context.Background(), starttest.MarkAll(g), "")
			if err != nil {
				t.Fatal(err)
			}
			if got.Class != c.class || got.Degree != c.degree {
				t.Errorf("class %v, degree %d, want %v, %d", got.Class, got.Degree, c.class, c.degree)
			}
		})
	}
}
