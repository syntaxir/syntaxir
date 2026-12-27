package complexity

import (
	"cmp"
	"reflect"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/testing/starttest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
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

// withStrictViolations returns the rules of combining the classifications of a grammar and of its
// strict program that combine breaks, on synthetic classifications: the class is the worse of the
// two, the causes and reasons that only the strict program has are marked as the strict pass's, the
// budget is the componentwise maximum of the two, and there is none when either has none.
func withStrictViolations(combine func(c, s *Complexity) *Complexity) []string {
	cause := func(line int, class ComplexityClass, msg string) ComplexityCause {
		return ComplexityCause{Class: class, Degree: 2, Rule: "r", Pos: ast.Pos{Line: line, Col: 1}, Message: msg}
	}
	linear := func(b *Budget) *Complexity {
		c := &Complexity{Budget: b}
		c.setClass()
		return c
	}
	var out []string
	shared := cause(1, ClassPoly, "shared")
	g := &Complexity{Causes: []ComplexityCause{shared}}
	g.setClass()
	s := &Complexity{Causes: []ComplexityCause{shared}, Reasons: []ComplexityCause{cause(2, ClassUnknown, "open")}}
	s.setClass()
	if got := combine(g, s); got.Class != ClassUnknown {
		out = append(out, "worse class")
	} else {
		if len(got.Causes) != 1 || got.Causes[0].Message != "shared" {
			out = append(out, "shared cause unmarked")
		}
		if len(got.Reasons) != 1 || got.Reasons[0].Message != "open (in the strict pass)" {
			out = append(out, "strict-only reason marked")
		}
	}
	g = linear(nil)
	s = &Complexity{Causes: []ComplexityCause{cause(3, ClassPoly, "square")}}
	s.setClass()
	if got := combine(g, s); got.Class != ClassPoly || len(got.Causes) != 1 || got.Causes[0].Message != "square (in the strict pass)" {
		out = append(out, "strict-only cause marked")
	}
	got := combine(linear(&Budget{PerUnit: 5, Fixed: 1, Combinations: 3}), linear(&Budget{PerUnit: 2, Fixed: 9, Combinations: 1}))
	if got.Class != ClassLinear || got.Budget == nil || *got.Budget != (Budget{PerUnit: 5, Fixed: 9, Combinations: 3}) {
		out = append(out, "maximum budget")
	}
	for _, sides := range [][2]*Budget{{nil, {PerUnit: 1}}, {{PerUnit: 1}, nil}} {
		if got := combine(linear(sides[0]), linear(sides[1])); got.Budget != nil {
			out = append(out, "no budget without both")
			break
		}
	}
	return out
}

// TestWithStrict checks withStrict against the rules of withStrictViolations, and that each of its
// mutants, one per rule, breaks its rule.
func TestWithStrict(t *testing.T) {
	if v := withStrictViolations((*Complexity).withStrict); v != nil {
		t.Errorf("withStrict breaks %v", v)
	}
	for rule, mutant := range map[string]func(c, s *Complexity) *Complexity{
		"worse class": func(c, s *Complexity) *Complexity {
			out := c.withStrict(s)
			out.Class = c.Class
			return out
		},
		"strict-only reason marked": func(c, s *Complexity) *Complexity {
			out := c.withStrict(s)
			out.Reasons = s.Reasons
			return out
		},
		"strict-only cause marked": func(c, s *Complexity) *Complexity {
			out := c.withStrict(s)
			for i := range out.Causes {
				out.Causes[i].Message = strings.TrimSuffix(out.Causes[i].Message, " (in the strict pass)")
			}
			return out
		},
		"shared cause unmarked": func(c, s *Complexity) *Complexity {
			out := c.withStrict(s)
			out.Causes = append(out.Causes, s.Causes...)
			return out
		},
		"maximum budget": func(c, s *Complexity) *Complexity {
			out := c.withStrict(s)
			if out.Budget != nil {
				out.Budget = c.Budget
			}
			return out
		},
		"no budget without both": func(c, s *Complexity) *Complexity {
			out := c.withStrict(s)
			if out.Class == ClassLinear && out.Budget == nil {
				out.Budget = cmp.Or(c.Budget, s.Budget)
			}
			return out
		},
	} {
		if v := withStrictViolations(mutant); !slices.Contains(v, rule) {
			t.Errorf("mutant of %q not caught: %v", rule, v)
		}
	}
}
