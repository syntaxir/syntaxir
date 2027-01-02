package frontend

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/desugar"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/middleend/checkfacts"
	"syntaxir.dev/sxir/internal/middleend/corepass"
)

// TestThresholdRules checks which rules are threshold rules (corepass.ThresholdRules): the rules
// that call no rule, have a repetition without an upper bound, a #recover or are an Operators Rule,
// and are not record-covered; that a twin is one exactly when its rule is; and that a threshold rule
// is never plain. A model without memoization has none.
func TestThresholdRules(t *testing.T) {
	const head = "@start\nrule main = (a b c \"x\" / b a \".\" / c)* $$\n"
	for _, tc := range []struct {
		name, src string
		want      []string
	}{
		{"scan sites only", head + "rule a = [ ]*\nrule b = [a-z] [a-z0-9]*\nrule c = \"k\"\n", nil},
		{"a choice under a repetition", head + "rule a = ([ ]+ / \"#\" [a-z]*)*\nrule b = [ ]*\nrule c = \"k\"\n", nil},
		{"a repetition of two characters under an attribute", head + "rule a = (\"  \" @error(\"pair\"))*\nrule b = [ ]*\nrule c = \"k\"\n", []string{"a"}},
		{"an action", head + "rule a string = x:[a-z]+ => text($x)\nrule b = [ ]*\nrule c = \"k\"\n", []string{"a"}},
		{"a bounded repetition", head + "rule a = \"ab\" #repeat(0,3) \"q\"?\nrule b = [ ]*\nrule c = \"k\"\n", nil},
		{"a recovery", head + "rule a = \"ab\" #recover(skip=[^;]*)\nrule b = [ ]*\nrule c = \"k\"\n", []string{"a"}},
		{"a run site free of the environment", head + "rule a = (!\"*/\" .)*\nrule b = [ ]*\nrule c = \"k\"\n", nil},
		{"a run site with a minimum", head + "rule a = (!\"*/\" .)+\nrule b = [ ]*\nrule c = \"k\"\n", []string{"a"}},
		{"a run site with a minimum in an #atomic", head + "rule a = (((!\"*/\" .)+) #atomic)\nrule b = [ ]*\nrule c = \"k\"\n", nil},
		{"a run site with a minimum in a discard", head + "rule a = -((!\"*/\" .)+) \"q\"\nrule b = [ ]*\nrule c = \"k\"\n", nil},
		{"a run site with a minimum in a negative lookahead", head + "rule a = !((!\"*/\" .)+ \"q\") \"r\"\nrule b = [ ]*\nrule c = \"k\"\n", nil},
		{"a run site with a minimum in a positive lookahead", head + "rule a = &((!\"*/\" .)+) \"r\"\nrule b = [ ]*\nrule c = \"k\"\n", nil},
		{"a run site with a minimum beside a capture of a positive lookahead", head + "rule a = &(x:\"q\" (!\"*/\" .)+) \"q\"\nrule b = [ ]*\nrule c = \"k\"\n", []string{"a"}},
		{"a run site with a minimum in a positive lookahead beside a repetition with a capture", head + "rule a = &((x:\"q\" \"r\")* (!\"*/\" .)+) \"q\"\nrule b = [ ]*\nrule c = \"k\"\n", nil},
		{"a capture in a repetition between a value-free lookahead and a run site with a minimum", head + "rule a = &((x:(!\"*/\" .)+ \"q\")*) \"q\"\nrule b = [ ]*\nrule c = \"k\"\n", []string{"a"}},
		{"a capture outside the #atomic of a run site with a minimum", head + "rule a = x:(((!\"*/\" .)+) #atomic) \"q\"\nrule b = [ ]*\nrule c = \"k\"\n", nil},
		{"a predicate", "var n int = 0\n" + head + "rule a = [ ]* ?{n == 0}\nrule b = [ ]*\nrule c = \"k\"\n", nil},
		{"a predicate in the element of a run site", "var n int = 0\n" + head + "rule a = (\"ab\" {n == 0})*\nrule b = [ ]*\nrule c = \"k\"\n", nil},
		{"a predicate that reads the length of a capture", "var n int = 0\n" + head + "rule a = x:[ ]* {len($x) + 1 > n}\nrule b = [ ]*\nrule c = \"k\"\n", nil},
		{"a predicate that reads the text of a capture", head + "rule a = x:[ ]* {text($x) != \"  \"}\nrule b = [ ]*\nrule c = \"k\"\n", []string{"a"}},
		{"a predicate that reads the length of the text of a capture", head + "rule a = x:[ ]* {len(text($x)) > 1}\nrule b = [ ]*\nrule c = \"k\"\n", []string{"a"}},
		{"a predicate that compares a capture", head + "rule a = x:\"q\"? [ ]* {$x == nil}\nrule b = [ ]*\nrule c = \"k\"\n", []string{"a"}},
		{"a binding", "var n int = 0\n" + head + "rule a = [ ]* {n := 1}\nrule b = [ ]*\nrule c = \"k\"\n", []string{"a"}},
		{"a binding in the element of a run site", "var n int = 0\n" + head + "rule a = (\"ab\" {n := n + 1})*\nrule b = [ ]*\nrule c = \"k\"\n", []string{"a"}},
		{"a predicate and a run site with a minimum", "var n int = 0\n" + head + "rule a = (\"ab\" {n == 0})+\nrule b = [ ]*\nrule c = \"k\"\n", []string{"a"}},
		{"a rule that calls a rule", head + "rule a = (b \",\")*\nrule b = [ ]*\nrule c = \"k\"\n", nil},
	} {
		g, err := parser.Parse(tc.src)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		prog, err := Check(g, check.Options{}, nil, desugar.InlineNames{}, checkfacts.Source{}, nil)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		var got []string
		for _, r := range prog.RuleList {
			if r.Threshold {
				got = append(got, r.Name)
				if r.PlainOK {
					t.Errorf("%s: the threshold rule %s may be plain", tc.name, r.Name)
				}
			}
			if r.Twin != nil && (r.Twin.Threshold != r.Threshold || r.Threshold && r.Twin.PlainOK) {
				t.Errorf("%s: the twin of %s: threshold %v, plain %v; the rule: threshold %v", tc.name, r.Name, r.Twin.Threshold, r.Twin.PlainOK, r.Threshold)
			}
			if rt := prog.Runtime().RuleList[r.ID]; rt.Threshold != r.Threshold {
				t.Errorf("%s: the run-time rule %s: threshold %v, want %v", tc.name, r.Name, rt.Threshold, r.Threshold)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: threshold rules %v, want %v", tc.name, got, tc.want)
		}
		// A model without memoization keeps no threshold entry: none of its rules is a threshold rule,
		// so each stays a rule that a call may evaluate plainly.
		plain, err := Check(g, check.Options{DisableMemo: true}, nil, desugar.InlineNames{}, checkfacts.Source{}, nil)
		if err != nil {
			t.Fatalf("%s: without memoization: %v", tc.name, err)
		}
		for _, r := range plain.RuleList {
			if r.Threshold || r.Twin != nil && r.Twin.Threshold || plain.Runtime().RuleList[r.ID].Threshold {
				t.Errorf("%s: without memoization the rule %s is a threshold rule", tc.name, r.Name)
			}
		}
	}
}

// TestThresholdRulesOfTheCorpus checks the threshold rules of the corpus grammars against the table of
// design record 097 (Amendment: Rules Covered by Records). A grammar without one keeps no entry and no
// start table, so its parses cost what they cost without the policy.
func TestThresholdRulesOfTheCorpus(t *testing.T) {
	want := map[string][]string{
		"json": nil, "csv": nil, "xml": nil, "typescript": nil, "cel": nil,
		"golang": {"dirNum", "dirUint", "sp", "ws"},
		"python": {"bin_lit", "hex_lit", "oct_lit"},
		"yaml":   nil,
		"cue":    nil,
		"duckdb": {"quoted_ident"},
	}
	files, err := filepath.Glob("../../testdata/grammars/*/*.sxir")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, f := range files {
		name := filepath.Base(filepath.Dir(f))
		rules, ok := want[name]
		if !ok {
			t.Errorf("%s: record 097 states no threshold rules of this grammar", f)
			continue
		}
		seen[name] = true
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		g, err := parser.Parse(string(src))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		prog, err := Check(g, check.Options{}, nil, desugar.InlineNames{}, checkfacts.Source{}, nil)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		var got []string
		for _, r := range prog.RuleList {
			if r.Threshold {
				got = append(got, r.Name)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, rules) {
			t.Errorf("%s: threshold rules %v, want %v", f, got, rules)
		}
	}
	for name := range want {
		if !seen[name] {
			t.Errorf("the corpus has no grammar %s", name)
		}
	}
}

// TestThresholdRulesSeeCaptures checks that a capture between a value-free lookahead and a repetition
// counts: a test that leaves it out drops a threshold rule whose repetition builds a list. The compiler
// refuses a capture in an #atomic, a discard or a negative lookahead.
func TestThresholdRulesSeeCaptures(t *testing.T) {
	defer func() { corepass.NoCaptureBetween = false }()
	const src = "@start\nrule main = (a \"x\" / a \".\")* $$\nrule a = &((x:(!\"*/\" .)+ \"q\")*) \"q\"\n"
	for _, mutant := range []bool{false, true} {
		corepass.NoCaptureBetween = mutant
		g, err := parser.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		prog, err := Check(g, check.Options{}, nil, desugar.InlineNames{}, checkfacts.Source{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := prog.ByName["a"].Threshold; got == mutant {
			t.Errorf("without the captures %t: the rule is a threshold rule: %t", mutant, got)
		}
	}
}

// TestThresholdRulesAdmit checks that the definition refuses a rule that binds a variable and one whose
// predicate reads a capture other than by its length: with each refusal taken out, the rule is no
// threshold rule.
func TestThresholdRulesAdmit(t *testing.T) {
	defer func() { corepass.ThresholdMutation = 0 }()
	const head = "@start\nrule main = (a \"x\" / a \".\")* $$\n"
	for _, tc := range []struct {
		name, src string
		mutation  int
	}{
		{"a binding", "var n int = 0\n" + head + "rule a = (\"ab\" {n := n + 1})*\n", corepass.ThresholdAdmitBindings},
		{"the text of a capture", head + "rule a = x:[ ]* {text($x) != \"  \"}\n", corepass.ThresholdAdmitCaptures},
	} {
		for _, mutation := range []int{0, tc.mutation} {
			corepass.ThresholdMutation = mutation
			g, err := parser.Parse(tc.src)
			if err != nil {
				t.Fatal(err)
			}
			prog, err := Check(g, check.Options{}, nil, desugar.InlineNames{}, checkfacts.Source{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := prog.ByName["a"].Threshold, mutation == 0; got != want {
				t.Errorf("%s, mutation %d: the rule is a threshold rule: %t, want %t", tc.name, mutation, got, want)
			}
		}
	}
}
