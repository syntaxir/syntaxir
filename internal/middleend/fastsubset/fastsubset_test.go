package fastsubset_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/fastsubset"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// recognizer returns the Core IR module of the recognizer's table of the grammar src, as the Go
// generator builds it (flowplan.TableBuild without projections), with its attributes.
func recognizer(t *testing.T, src string) *core.Module {
	t.Helper()
	m, err := elaborate.CoreDecided(compiletest.Program(t, src, check.Options{}), false, false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	core.Analyze(m)
	return m
}

// ruleID returns the ID of the rule name of m.
func ruleID(t *testing.T, m *core.Module, name string) int {
	t.Helper()
	for _, r := range m.Rules {
		if r != nil && r.Name == name && !r.Policy.NoValue {
			return r.ID
		}
	}
	t.Fatalf("no rule %s", name)
	return -1
}

// constructs returns the distinct constructs of the blockers of v, sorted.
func constructs(v fastsubset.Verdict) []string {
	var cs []string
	for _, b := range v.Blockers {
		cs = append(cs, string(b.Construct))
	}
	slices.Sort(cs)
	return slices.Compact(cs)
}

// TestFastTierCases checks the verdict of the analysis on the entry point of each case of the fast
// tier's stages F1 and F2: eligible, or exact-only by exactly the constructs that the case names.
func TestFastTierCases(t *testing.T) {
	for _, c := range slices.Concat(codegentest.FastTierCases(), codegentest.FastGrowthCases()) {
		m := recognizer(t, c.Src)
		v := fastsubset.Analyze(m).Entry(m.Starts[0])
		want := slices.Clone(c.Exact)
		slices.Sort(want)
		if got := constructs(v); !slices.Equal(got, want) {
			t.Errorf("%s: exact-only by %v, want %v (%v)", c.Name, got, want, v.Blockers)
		}
	}
}

// inPlace returns the in-place predicates of the analysis a of m as their text, each with its
// captures and how len of each is computed, sorted.
func inPlace(a *fastsubset.Analysis) []string {
	var out []string
	for p, caps := range a.InPlace {
		var cs []string
		for _, c := range caps {
			cs = append(cs, fmt.Sprintf("%s:%v", c.Name, a.Offsets[c]))
		}
		out = append(out, fmt.Sprintf("{%s} %s", core.ActionExprString(p.Action), strings.Join(cs, " ")))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// TestFragment checks, predicate by predicate, which predicates are in place, which captures they
// read and how len of each is computed: a string node by its range, a list node by its iterations,
// and nothing in place for a tuple.
func TestFragment(t *testing.T) {
	cases := []struct {
		name, src string
		want      []string // the in-place predicates (inPlace)
		why       string   // a part of the reason of the one blocker, if any
	}{
		{"texts", `rule main = a:w "=" b:w {text($a) == text($b)} $$
rule w = [a-z]+`, []string{"{(text($0:a) == text($1:b))} a:none b:none"}, ""},
		{"string node", `rule main = a:w {len($a) == 1} $$
rule w = [a-z]+ #atomic`, []string{"{(len($0:a) == 1)} a:string"}, ""},
		{"class", `rule main = a:[a-z] {len($a) == 1} $$`, []string{"{(len($0:a) == 1)} a:string"}, ""},
		{"any", `rule main = a:. {len($a) == 1} $$`, []string{"{(len($0:a) == 1)} a:string"}, ""},
		{"literal", `rule main = a:"é" {len($a) == 1} $$`, []string{"{(len($0:a) == 1)} a:string"}, ""},
		{"list node", `rule main = a:"x"* {len($a) == 1} $$`, []string{"{(len($0:a) == 1)} a:list"}, ""},
		{"list node of a rule", `rule main = a:w {len($a) == 1} $$
rule w = [a-z]+`, nil, "no repetition of the capture itself"},
		{"text of a list node of a rule", `rule main = a:w {text($a) == "x"} $$
rule w = [a-z]+`, []string{"{(text($0:a) == \"x\")} a:none"}, ""},
		{"nil test", `rule main = (a:"x" / "y") {$a != nil} $$`, []string{"{($0:a != <nil>)} a:none"}, ""},
		{"nil test of an option", `rule main = a:"x"? {$a != nil} $$`, nil, "the nil test of $a"},
		{"text of an option", `rule main = a:"x"? {text($a) == "x"} $$`, nil, "text of $a"},
		{"text of a tuple", `rule main = a:("x" "y") {text($a) == "xy"} $$`, nil, "text of $a"},
		{"text of an element", `rule main = a:e {text($a) == "x"} $$
rule e = "x" -" "`, nil, "text of $a"},
		{"captures in two alternatives", `rule main = (a:"x" / a:"yz") {len($a) == 1} $$`, []string{"{(len($0:a) == 1)} a:string a:string"}, ""},
		{"iteration scope", `rule main = (a:"x"+ {len($a) > 1})* $$`, []string{"{(len($0:a) > 1)} a:list"}, ""},
		{"captures of different kinds", `rule main = (a:"x" / a:"y"*) {len($a) == 1} $$`, nil, "differ in kind"},
		{"tuple", `rule main = a:("x" "y") {len($a) == 2} $$`, nil, "no string node or list node"},
		{"option", `rule main = a:"x"? {len($a) == 1} $$`, nil, "no string node or list node"},
		{"rule with an action", `rule main = a:w {len($a) == 1} $$
rule w = s:"x" => $s`, nil, "runs an action"},
		{"action two calls deep", `rule main = a:u {text($a) == "x"} $$
rule u = v
rule v = w
rule w = s:"x" => $s`, nil, "runs an action"},
		{"string concatenation", `rule main = a:"x" {text($a) + "y" == "xy"} $$`, nil, "operator +"},
		{"division by a capture", `rule main = a:"x"* {1 / len($a) == 1} $$`, nil, "operator /"},
		{"division by zero", `rule main = a:"x"* {len($a) / 0 == 1} $$`, nil, "operator /"},
		{"not a Boolean", `rule main = a:"x" {text($a)} $$`, nil, "not a Boolean"},
		{"rule converted to a node type", `rule main = a:w {len($a) == 1} $$
type N = node[string]
rule w N = [a-z]+ #atomic`, []string{"{(len($0:a) == 1)} a:string"}, ""},
		{"nil test of a rule converted to a node type", `rule main = (a:w / "y") {$a != nil} $$
type N = node[string]
rule w N = [a-z]+ #atomic`, []string{"{($0:a != <nil>)} a:none"}, ""},
		{"member", `rule main = a:("x" b:"y") {text($a.$b) == "y"} $$`, nil, "is not a capture"},
	}
	for _, c := range cases {
		m := recognizer(t, "@start\n"+c.src+"\n")
		a := fastsubset.Analyze(m)
		if got := inPlace(a); !slices.Equal(got, c.want) {
			t.Errorf("%s: in place %q, want %q", c.name, got, c.want)
		}
		v := a.Entry(m.Starts[0])
		switch {
		case c.why == "" && !v.Eligible():
			t.Errorf("%s: exact-only by %v", c.name, v.Blockers)
		case c.why != "" && (len(v.Blockers) != 1 || v.Blockers[0].Construct != fastsubset.Predicate || !strings.Contains(v.Blockers[0].Detail, c.why)):
			t.Errorf("%s: blockers %v, want one predicate blocker for %q", c.name, v.Blockers, c.why)
		}
	}
}

// TestUnreached checks that only the rules that the start rule reaches decide its entry point: a
// rule outside the subset that it does not call keeps none of it exact-only, and each start rule of
// a grammar has its own verdict.
func TestUnreached(t *testing.T) {
	m := recognizer(t, `var n int
@start(default)
rule main = x:"a" {text($x) == "a"} $$
@start
rule other = {n := 1} "b" $$
rule unused = "c" #cut "d"
`)
	a := fastsubset.Analyze(m)
	if v := a.Entry(ruleID(t, m, "main")); !v.Eligible() {
		t.Errorf("main: exact-only by %v", v.Blockers)
	}
	if got := constructs(a.Entry(ruleID(t, m, "other"))); !slices.Equal(got, []string{"binding"}) {
		t.Errorf("other: exact-only by %v", got)
	}
}

// TestLeaders checks the eligible leaders of a module with their step rules, the reason of the
// blocker of each other leader, and that the entry of a parse at a step rule is exact-only while the
// other entry points of the module keep their verdict.
func TestLeaders(t *testing.T) {
	for _, c := range []struct {
		name, src string
		leaders   []string // the eligible leaders, each with its step rules
		why       string   // a part of the reason of the one blocker of main, if any
	}{
		{"calculator", codegentest.CalcLR, []string{"expr add", "term mul"}, ""},
		{"step rules", "@start\nrule main = a $$\nrule a = b / a \"z\" / \"y\"\nrule b = a \"x\"\n", []string{"a b"}, ""},
		{"nullable", "@start\nrule main = a $$\nrule a = a \"x\" / \"y\"?\n", nil, "does not have the shape"},
		{"step rule that is a start rule", "@start(default)\nrule main = a $$\nrule a = b / \"y\"\n@start\nrule b = a \"x\"\n", nil, "the step rule b of the leader is a start rule"},
	} {
		m := recognizer(t, c.src)
		a := fastsubset.Analyze(m)
		var leaders []string
		for id, g := range a.Leaders {
			s := m.Rules[id].Name
			for _, b := range g.Steps {
				s += " " + m.Rules[b].Name
				if a.Steps[b] != id {
					t.Errorf("%s: the leader of the step rule %s is %d, want %d", c.name, m.Rules[b].Name, a.Steps[b], id)
				}
				if got := constructs(a.Entry(b)); !slices.Contains(got, string(fastsubset.LeftRecursion)) {
					t.Errorf("%s: the entry at the step rule %s is exact-only by %v", c.name, m.Rules[b].Name, got)
				}
			}
			leaders = append(leaders, s)
		}
		slices.Sort(leaders)
		if !slices.Equal(leaders, c.leaders) {
			t.Errorf("%s: eligible leaders %q, want %q", c.name, leaders, c.leaders)
		}
		v := a.Entry(m.Starts[0])
		switch {
		case c.why == "" && !v.Eligible():
			t.Errorf("%s: exact-only by %v", c.name, v.Blockers)
		case c.why != "" && (len(v.Blockers) != 1 || v.Blockers[0].Construct != fastsubset.LeftRecursion || !strings.Contains(v.Blockers[0].Detail, c.why)):
			t.Errorf("%s: blockers %v, want one of left recursion for %q", c.name, v.Blockers, c.why)
		}
	}
}

// TestCorpus records which entry points of the corpus grammars get the fast tier in stage F2, and
// the constructs that keep the others exact-only. XML and CSV get it.
func TestCorpus(t *testing.T) {
	want := map[string]string{
		"cel/main":        "Operators Rule",
		"csv/main":        "fast",
		"cue/main":        "Operators Rule, binding, predicate outside the in-place fragment, variable",
		"duckdb/main":     "Operators Rule, binding, predicate outside the in-place fragment, variable",
		"golang/main":     "Operators Rule, predicate outside the in-place fragment",
		"json/main":       "fast",
		"python/main":     "Operators Rule, binding, predicate outside the in-place fragment, variable",
		"typescript/main": "Operators Rule, binding, predicate outside the in-place fragment, variable",
		"xml/main":        "fast",
		"yaml/main":       "binding, predicate outside the in-place fragment, variable",
	}
	// The three predicates of XML are in place: the element type match, the reserved target of a
	// processing instruction and the count of names in mixed content.
	xmlInPlace := []string{
		`{((((((((text($0:t) != "xml") && (text($0:t) != "xmL")) && (text($0:t) != "xMl")) && (text($0:t) != "xML")) && (text($0:t) != "Xml")) && (text($0:t) != "XmL")) && (text($0:t) != "XMl")) && (text($0:t) != "XML"))} t:none`,
		"{(len($0:ns) == 0)} ns:list",
		"{(text($3:e) == text($0:n))} e:none n:none",
	}
	paths, err := filepath.Glob("../../../testdata/grammars/*/*.sxir")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range paths {
		src, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		m := recognizer(t, string(src))
		a := fastsubset.Analyze(m)
		if filepath.Base(p) == "xml.sxir" && !slices.Equal(inPlace(a), xmlInPlace) {
			t.Errorf("xml: in place %q, want %q", inPlace(a), xmlInPlace)
		}
		for _, s := range m.Starts {
			v := a.Entry(s)
			k := filepath.Base(filepath.Dir(p)) + "/" + v.Start
			got[k] = "fast"
			if !v.Eligible() {
				got[k] = strings.Join(constructs(v), ", ")
			}
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d entry points, want %d", len(got), len(want))
	}
	for k, g := range got {
		t.Logf("%s: %s", k, g)
		if w := want[k]; w != g {
			t.Errorf("%s: %s, want %q", k, g, w)
		}
	}
}
