package complexity

import (
	"reflect"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/testing/starttest"
)

// strictInput returns the classifier input of src, with every rule a start rule, and the classifier
// of its default start rule.
func strictInput(t *testing.T, src string) (*classifierInput, *classifier) {
	t.Helper()
	g, err := parser.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	in, err := checkedInput(starttest.MarkAll(g), nil)
	if err != nil {
		t.Fatal(err)
	}
	k, err := in.classifier("", nil, newViewClassifier)
	if err != nil {
		t.Fatal(err)
	}
	return in, k
}

// TestClassifyStrictProgram checks the classification of a start rule whose strict pass runs other
// leaders than the grammar. In the example of the strict-first proof, the skip of s makes s a second
// leader of the cycle {a, s}, of which it is a member in the strict analysis: the strict program is
// classified too, and the classification is that of the grammar combined with it (withStrict).
// The mutant that skips the strict classification (strictClassificationOn) classifies the grammar alone.
func TestClassifyStrictProgram(t *testing.T) {
	const src = "rule a = s \"x\" / a \"w\" / \"a\"\nrule s = \"(\" #recover(skip=s \"z\") / a\n"
	in, k := strictInput(t, src)
	if !k.needsStrict() {
		t.Fatal("the strict program of a grammar whose skip closes a cycle is not classified")
	}
	grammar := k.classify()
	strict := in.strictClassifier(k, k.start, nil).classify()
	// Both leaders of the grammar are memoized; in the strict program a leads, and s, a member,
	// takes the memo of a member that is not transient.
	if !grammar.Memoized["a"] || !grammar.Memoized["s"] || !strict.Memoized["a"] {
		t.Errorf("memoized %v in the grammar and %v in the strict program", grammar.Memoized, strict.Memoized)
	}
	want := grammar.withStrict(strict).written(in.names)
	got, err := in.classify("", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("classification %+v, want that of both programs %+v", got, want)
	}

	strictClassificationOn = false
	defer func() { strictClassificationOn = true }()
	if _, k := strictInput(t, src); k.needsStrict() {
		t.Error("mutant not caught: the strict program is classified with the strict classification off")
	}
}

// TestClassifyStrictProgramLinear checks the example of the strict-first proof whose rule r only a
// rule and a skip call: the strict program memoizes r as the grammar does, no left call of a skip is
// on a cycle, so the strict program needs no classification of its own, and the grammar is Linear.
func TestClassifyStrictProgramLinear(t *testing.T) {
	const src = "rule main = (p / \"q\")* e $$\nrule p = q r \"!\"\nrule q = \"q\" q / \"\"\nrule r = z \"?\"\n" +
		"rule z = zz*\nrule zz = \"z\" @error(\"zed\")\nrule e = \".\" #recover(skip=r \"y\")\n"
	_, k := strictInput(t, src)
	if k.needsStrict() {
		t.Error("the strict program of a grammar without left calls in skips is classified on its own")
	}
	if c := classifySource(t, src); c.Class != ClassLinear || !c.Memoized["r"] {
		t.Errorf("class %v, r memoized %v; want Linear with r memoized\ncauses %v\nreasons %v", c.Class, c.Memoized["r"], c.Causes, c.Reasons)
	}
}
