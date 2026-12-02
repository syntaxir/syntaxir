package complexitytest

import (
	"context"
	"os"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/internal/testing/starttest"
)

// classifyMain classifies the grammar src from its rule main.
func classifyMain(t *testing.T, src string) *complexity.Complexity {
	t.Helper()
	g, err := enginetest.ParseGrammar(src)
	if err != nil {
		t.Fatal(err)
	}
	c, err := complexity.ClassifyComplexity(context.Background(), starttest.MarkAll(g), "main")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestOperatorsSharedPartThatScans checks that an Operators Rule is linear when the operator parts
// after the operands of its nested levels scan outside calls that the memo answers: the levels that
// end before the "!" take the outcome of the postfix part, which scans the "ab" that follow, from the
// carry, so the part scans them once. The parse fails, since nothing after the rule consumes them, so
// it is measured with its syntax error.
func TestOperatorsSharedPartThatScans(t *testing.T) {
	t.Parallel()
	const src = "rule main = e $$\nrule e = #operators {\n    operand \"n\"\n    level a { infix right \"^\" }\n    level p { postfix \"!\" (\"ab\")* \"?\" }\n}\n"
	c := classifyMain(t, src)
	if c.Class != complexity.ClassLinear {
		t.Errorf("classified %v, want linear: %v", c.Class, c.Causes)
	}
	skipWithoutBudget(t)
	p, err := Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	input := func(n int) string { return rep("n^", n) + "n!" + rep("ab", n) }
	for _, b := range Backends {
		s := Series{Sizes: double(100)}
		for _, n := range s.Sizes {
			cost, err := StepsLenient(p, input(n), b, Cap)
			if err != nil || cost.ParseErr == nil {
				t.Fatalf("%s: size %d: %v, parse error %v", BackendName(b), n, err, cost.ParseErr)
			}
			s.Costs = append(s.Costs, cost)
		}
		if got := Classify(s); got != Linear {
			t.Errorf("%s: %v (slopes %.2f) classified %v, want linear", BackendName(b), s.Costs, s.Slopes(), got)
		}
	}
}

// TestOperatorsSharedCallPart checks the witness of the example of spec/language/operators-rule.md:
// the levels of the prefix operators that end before a "(" take the outcome of the call part from
// the carry, so its argument list walks its commas once (the control "Operators Rule call part shared
// by nested prefix operators"), and no witness names a repetition at each level. The rule stays
// unknown for the operator parts that are not committing against what follows them.
func TestOperatorsSharedCallPart(t *testing.T) {
	t.Parallel()
	c := classifyMain(t, "rule main = expr ws \"(\" [b,]* $$\n"+operatorsSpecExample)
	if c.Class != complexity.ClassUnknown || c.WitnessedDegree != 0 || len(c.Causes) != 0 {
		t.Errorf("classified %v, witnessed degree %d, witnesses %v, want unknown and no witness", c.Class, c.WitnessedDegree, c.Causes)
	}
	for _, cause := range c.Reasons {
		if strings.Contains(cause.Message, "again at each level") || strings.Contains(cause.Message, "try again") {
			t.Errorf("a reason names a repetition at each level: %s", cause.Message)
		}
	}
}

// TestOperatorsRefusedPartUnderLooserPrefix checks that an Operators Rule is linear when a prefix
// operator binds more loosely than the right operand that it starts: the right operand of the prefix
// admits "*", tries it and its right operand, which scans the "-" that follow, and refuses it; the "^"
// level around it, whose own right operand does not admit "*" by its binding level, takes the failure
// of that right operand from the carry instead of parsing it again, at every second level (the
// example of Expressions That Repeat Cost in spec/runtime/parsing.md).
func TestOperatorsRefusedPartUnderLooserPrefix(t *testing.T) {
	t.Parallel()
	const src = "rule main = e $$\nrule e = #operators {\n    operand \"a\"\n    operand \"b\"\n    level low { prefix \"-\" }\n    level mid { infix left \"*\" }\n    level high { infix right \"^\" }\n}\n"
	c := classifyMain(t, src)
	if c.Class != complexity.ClassLinear {
		t.Errorf("classified %v, want linear: %v", c.Class, c.Causes)
	}
	skipWithoutBudget(t)
	p, err := Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	input := func(n int) string { return rep("a^-", n) + "b*" + rep("-", n) + ";" }
	for _, b := range Backends {
		s := Series{Sizes: double(100)}
		for _, n := range s.Sizes {
			cost, err := StepsLenient(p, input(n), b, Cap)
			if err != nil || cost.ParseErr == nil {
				t.Fatalf("%s: size %d: %v, parse error %v", BackendName(b), n, err, cost.ParseErr)
			}
			s.Costs = append(s.Costs, cost)
		}
		if got := Classify(s); got != Linear {
			t.Errorf("%s: %v (slopes %.2f) classified %v, want linear", BackendName(b), s.Costs, s.Slopes(), got)
		}
	}
}

// TestOperatorsSharedInMinilang measures the operator parts of minilang after an operand nested in
// prefix operators or in the right operand of ?:, where each enclosing level ends at the position
// where the nested operands end: the levels take the outcome of the operator parts, and of the skip
// ws before them, from the carry, so the whitespace and the text of a comment are scanned once. The
// generated Go parser, which keeps no records of run sites, is measured with SXIR_TRIAGE_GO set.
func TestOperatorsSharedInMinilang(t *testing.T) {
	skipWithoutBudget(t)
	var path string
	for _, tg := range TriageGrammars {
		if tg.Name == "minilang" {
			path = tg.Path
		}
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := enginetest.CompileSource(string(src), "")
	if err != nil {
		t.Fatal(err)
	}
	families := []struct {
		name  string
		build func(n int) string
	}{
		{"nested negations before long whitespace", func(n int) string { return rep("-", n) + "a" + rep(" ", n) + ";" }},
		{"nested conditionals before long whitespace", func(n int) string { return rep("a?b:", n) + "a" + rep(" ", n) + ";" }},
		{"nested negations before a comment", func(n int) string { return rep("!", n) + "a //" + rep("c", n) + "\n;" }},
	}
	for _, f := range families {
		sizes := doubling(250, 3)
		var inputs []string
		var lengths []int
		for _, n := range sizes {
			inputs = append(inputs, f.build(n))
			lengths = append(lengths, len(inputs[len(inputs)-1]))
		}
		check := func(backend string, s Series) {
			if got := ClassifyLengths(s, lengths); got != Linear {
				t.Errorf("%s, %s: %v (slopes %.2f) classified %v, want linear", f.name, backend, s.Costs, s.LengthSlopes(lengths), got)
			}
		}
		for _, b := range Backends {
			s := Series{Sizes: sizes}
			for _, in := range inputs {
				cost, err := Steps(p, in, b, Cap)
				if err != nil {
					t.Fatalf("%s, %s: %v", f.name, BackendName(b), err)
				}
				s.Costs = append(s.Costs, cost)
			}
			check(BackendName(b), s)
		}
		if os.Getenv("SXIR_TRIAGE_GO") != "" {
			check("generated Go", Series{Sizes: sizes, Costs: generatedSteps(t, t, "minilang", path, inputs, false)})
		}
	}
}

// TestOperatorsNestedActivationsRepeat is the control of the carry across activations: an operand
// that ends in a call of the rule itself starts an activation of its own, which no carry passes into
// or out of, so each of the nested activations that end at one position evaluates the postfix part
// there again, and the part scans the "ab" that follow once for each. The classifier must not take
// such a rule for linear. Every backend counts the repetition, quadratic in the nesting, until the run
// site of the part turns hot and its records answer the walks (spec/runtime/parsing.md, Run Sites):
// the units more than triple when the nesting doubles, and grow by more at each step of it. The parse fails, since the "?" that ends the
// part is missing, so it is measured with its syntax error.
func TestOperatorsNestedActivationsRepeat(t *testing.T) {
	t.Parallel()
	const src = "rule main = e $$\nrule e = #operators {\n    operand \"n\"\n    operand \"-\" e\n    level p { postfix \"!\" (\"ab\")* \"?\" }\n}\n"
	c := classifyMain(t, src)
	if c.Class == complexity.ClassLinear {
		t.Errorf("classified linear, want a class that admits the repetition across activations: %v", c.Reasons)
	}
	skipWithoutBudget(t)
	p, err := Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	input := func(n int) string { return rep("-", n) + "n!" + rep("ab", n) }
	sizes := []int{8, 16, 24}
	for _, b := range Backends {
		var got []uint64
		for _, n := range sizes {
			cost, err := StepsLenient(p, input(n), b, Cap)
			if err != nil || cost.ParseErr == nil {
				t.Fatalf("%s: size %d: %v, parse error %v", BackendName(b), n, err, cost.ParseErr)
			}
			got = append(got, cost.Steps)
		}
		if got[1] <= 3*got[0] || got[2]-got[1] <= got[1]-got[0] {
			t.Errorf("%s: %v units at the nestings %v, want more than three times the units at twice the nesting, growing by more at each step", BackendName(b), got, sizes)
		}
	}
}
