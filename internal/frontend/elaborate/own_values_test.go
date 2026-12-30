package elaborate_test

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
)

// TestCoreOwnValues checks which expressions make the value of their rule or operand line
// (core.Attrs.Own): the body and what gives it its value unchanged, unless the end of the rule makes a
// tuple around it or runs an action. Where the parts of a body with captures give the tuple of the rule,
// a part whose value is wrapped in that tuple makes an element of it. A capture's value, an element of a
// sequence or of a repetition, an operator and the value of a splice rule, which memo entries, frames and
// records may hold, are not among them, so the runtimes neither mark nor write their nodes.
func TestCoreOwnValues(t *testing.T) {
	m, err := elaborate.CoreFrom(coreProgram(t, `@start
rule literal = "a"
rule sequence = "a" "b"
rule alternatives = "a" / "b" "c" / literal
rule captured = x:("a" "b") "c"
rule capture = x:"a"
rule repetition = ("a" "b")*
rule parts = x:"a" "b" / "c" / ("d" x:"e" / [0-9])
rule part = (x:"a" "b")?
rule rescued = (x:"a" "b" / "c") #recover(skip="x")
rule action = x:("a" "b") => $x
rule option = ("a" "b")?
rule call = _splice
rule spliced = "a" / _splice
rule _splice = "h" "i"
rule label = [0-9] @error(message="digit")
rule recovered = ("a" "b") #recover(skip="x")
rule inserted = "a" ";" #missing
rule stream = ("a" "b")* #stream
rule operators = #operators {
    operand [0-9]
    operand "(" operators ")"
    operand x:"y" => $x
    level { infix left o:"+" "-" }
    level { infix left "*" }
}
`), false)
	if err != nil {
		t.Fatal(err)
	}
	core.Analyze(m)
	if err := core.Verify(m); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"literal":      "Lit",
		"sequence":     "Seq",
		"alternatives": "Choice Lit Seq Call",
		"captured":     "Seq",
		"capture":      "",
		"repetition":   "Repeat",
		"parts":        "Choice Seq Choice Seq",
		"part":         "Opt Seq",
		"rescued":      "Recover Choice Seq",
		"action":       "",
		"option":       "Opt Seq",
		"call":         "",
		"spliced":      "Choice Lit",
		"_splice":      "",
		"label":        "Label ClassNode",
		"recovered":    "Recover Seq",
		"inserted":     "Seq",
		"stream":       "Stream Repeat",
		"operators":    "ClassNode Seq",
	}
	for _, r := range m.Rules {
		var own []string
		core.Walk(r.Body, func(n core.Node) {
			if n.Attrs().Own {
				own = append(own, strings.TrimPrefix(fmt.Sprintf("%T", n), "*core."))
			}
		})
		w, ok := want[r.Name]
		if got := strings.Join(own, " "); !ok || got != w {
			t.Errorf("rule %s: the expressions %q make its value, want %q", r.Name, got, w)
		}
	}
}
