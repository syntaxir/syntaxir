package elaborate_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/internal/testing/factstest"
)

// elementWiseModule elaborates src and verifies the module.
func elementWiseModule(t *testing.T, src string) *core.Module {
	t.Helper()
	prog := coreProgram(t, src)
	m, err := elaborate.CoreFrom(prog, false)
	if err != nil {
		t.Fatal(err)
	}
	core.Analyze(m)
	if err := core.Verify(m); err != nil {
		t.Fatal(err)
	}
	return m
}

func ruleNamed(t *testing.T, m *core.Module, name string) *core.Rule {
	t.Helper()
	for _, r := range m.Rules {
		if r != nil && r.Name == name {
			return r
		}
	}
	t.Fatalf("no rule %s", name)
	return nil
}

// mapsAndFilters returns the calls of map and filter in the action expressions of r, in preorder.
func mapsAndFilters(r *core.Rule) []*core.Builtin {
	var bs []*core.Builtin
	core.EachActionExpr(r, func(t core.ActionExpr) {
		core.WalkActionExpr(t, func(x core.ActionExpr) {
			if b, ok := x.(*core.Builtin); ok && (b.Func == "map" || b.Func == "filter") {
				bs = append(bs, b)
			}
		})
	})
	return bs
}

// markStrings renders the marks of the calls of map and filter in the action expressions of r, in
// preorder: the function name, then #n for an element-wise occurrence numbered n and +pos for one
// that reads positions and +range for one that reads the build range.
func markStrings(r *core.Rule) []string {
	var s []string
	for _, b := range mapsAndFilters(r) {
		x := b.Func
		if e := b.ElementWise; e.Occurrence != 0 {
			x += fmt.Sprintf("#%d", e.Occurrence)
			if e.ReadsPositions {
				x += "+pos"
			}
			if e.ReadsBuildRange {
				x += "+range"
			}
		}
		s = append(s, x)
	}
	return s
}

const elementWiseItem = "rule item = [a-z]\nrule sub = \"<\" b:item* \">\"\n" +
	"rule num int = [0-9] => 1\nrule str string = [a-z] => \"s\"\nrule flag bool = [a-z] => true\nrule none = [a-z] => nil\n"

// TestElementWiseMarks checks each rule of element-wise occurrences (design record 081,
// Element-Wise Actions) on the rule main of a small grammar: the marks, in preorder, of the calls
// of map and filter of its action expressions.
func TestElementWiseMarks(t *testing.T) {
	for _, c := range []struct {
		name, src string
		want      []string
	}{
		{"map of a resumable capture", `rule main = " " xs:item* $$ => map($xs, (x) => 1)`, []string{"map#1"}},
		{"filter of a resumable capture", `rule main = " " xs:item* $$ => filter($xs, (x) => true)`, []string{"filter#1"}},
		{"reads Start", `rule main = " " xs:item* $$ => map($xs, (x) => x.Start)`, []string{"map#1+pos"}},
		{"reads End in a nested lambda", `rule main = " " xs:item* $$ => map($xs, (x) => map(list(x), (y) => y.End))`, []string{"map#1+pos", "map"}},
		{"text reads no position", `rule main = " " xs:item* $$ => map($xs, (x) => text(x))`, []string{"map#1"}},
		{"values built-ins and nested parameters", `rule main = " " xs:item* $$ => map($xs, (x) => foldl(len(list(x)), concat(list(x), filter(list(x), (y) => true)), (a, y) => a + len(list(x, y))))`, []string{"map#1", "filter"}},
		{"reads another capture", `rule main = f:item " " xs:item* $$ => map($xs, (x) => list(x, $f))`, []string{"map"}},
		{"reads a variable", "var depth int\n" + `rule main = " " xs:item* $$ => map($xs, (x) => depth)`, []string{"map"}},
		{"foldl, len and concat are not element-wise", `rule main = " " xs:item* $$ => list(foldl(0, $xs, (a, x) => a + 1), len($xs), concat($xs))`, nil},
		{"list made by concat", `rule main = " " xs:item* $$ => map(concat($xs), (x) => 1)`, []string{"map"}},
		{"list made by list", `rule main = " " xs:item* $$ => map(list($xs), (x) => 1)`, []string{"map"}},
		{"list read from a member", `rule main = a:sub $$ => map($a.$b, (x) => 1)`, []string{"map"}},
		{"capture bound in two alternatives", `rule main = (xs:item* "!" / xs:item* "?") $$ => map($xs, (x) => 1)`, []string{"map"}},
		{"occurrence in a fold lambda", `rule main = " " xs:item* $$ => foldl(list(), list(1), (a, k) => map($xs, (x) => 1))`, []string{"map"}},
		{"occurrence in a map lambda", `rule main = " " xs:item* $$ => map($xs, (x) => map(list(x), (y) => 1))`, []string{"map#1", "map"}},
		{"map lambda reading another capture", `rule main = " " xs:item* ys:item* $$ => map($xs, (x) => map($ys, (y) => 1))`, []string{"map", "map"}},
		{"chain", `rule main = " " xs:item* $$ => map(filter($xs, (x) => true), (x) => 1)`, []string{"map#2", "filter#1"}},
		{"chain with positions in the inner call", `rule main = " " xs:item* $$ => map(filter($xs, (x) => x.End > 1), (x) => 1)`, []string{"map#2", "filter#1+pos"}},
		{"chain broken by an impure inner lambda", `rule main = f:item " " xs:item* $$ => map(filter($xs, (x) => $f != nil), (x) => 1)`, []string{"map", "filter"}},
		{"chain on an untracked list", `rule main = " " xs:item* $$ => map(filter(concat($xs), (x) => true), (x) => 1)`, []string{"map", "filter"}},
		{"occurrences numbered in evaluation order", `rule main = " " xs:item* ys:item* $$ => list(map($xs, (x) => 1), filter($ys, (y) => true))`, []string{"map#1", "filter#2"}},
		{"projected map", `rule main = xs:("," h:item)* $$ => map($xs, (x) => x.$h)`, []string{"map#1"}},
		{"int elements read the build range", `rule main = " " xs:num* $$ => map($xs, (x) => x)`, []string{"map#1+range"}},
		{"string elements read the build range", `rule main = " " xs:str* $$ => map($xs, (x) => x)`, []string{"map#1+range"}},
		{"bool elements read the build range", `rule main = " " xs:flag* $$ => map($xs, (x) => x)`, []string{"map#1+range"}},
		{"nil elements read the build range", `rule main = " " xs:none* $$ => map($xs, (x) => x)`, []string{"map#1+range"}},
		{"optional elements read the build range", `rule main = " " xs:(num?)* $$ => map($xs, (x) => x)`, []string{"map#1+range"}},
		{"unused parameter over int elements", `rule main = " " xs:num* $$ => map($xs, (x) => 1)`, []string{"map#1+range"}},
		{"node elements do not read the build range", `rule main = " " xs:item* $$ => map($xs, (x) => 1)`, []string{"map#1"}},
		{"filter over int elements never reads the build range", `rule main = " " xs:num* $$ => filter($xs, (x) => true)`, []string{"filter#1"}},
		{"map over a filter of int elements", `rule main = " " xs:num* $$ => map(filter($xs, (x) => true), (x) => x)`, []string{"map#2+range", "filter#1"}},
		{"map over a filter of node elements", `rule main = " " xs:item* $$ => map(filter($xs, (x) => true), (x) => 1)`, []string{"map#2", "filter#1"}},
		{"nested lambda over node elements", `rule main = " " xs:item* $$ => map($xs, (x) => map(list(x), (y) => y))`, []string{"map#1", "map"}},
		{"nested lambda over int elements", `rule main = " " xs:num* $$ => map($xs, (x) => map(list(x), (y) => y))`, []string{"map#1+range", "map"}},
		{"capture of a repetition that no Document resumes", "var depth int\n" + `rule el = [a-z] {depth == 0}
rule main = " " xs:el* $$ => map($xs, (x) => 1)`, []string{"map"}},
		{"capture of a rule that returns a list", `rule items = item*
rule main = " " xs:items $$ => map($xs, (x) => 1)`, []string{"map"}},
		{"capture beside a repetition with a scope of its own", `rule main = " " xs:item* ys:(a:item)* $$ => map($xs, (x) => 1)`, []string{"map#1"}},
		{"capture in a repetition with a scope of its own", `rule main = " " ys:(a:item)* $$ => map($ys, (y) => 1)`, []string{"map#1"}},
		{"projected map reading positions", `rule main = xs:("," h:item)* $$ => map($xs, (x) => x.$h.Start)`, []string{"map#1+pos"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := elementWiseModule(t, c.src+"\n"+elementWiseItem)
			if got := markStrings(ruleNamed(t, m, "main")); !slices.Equal(got, c.want) {
				t.Errorf("marks %q, want %q", got, c.want)
			}
		})
	}
}

// TestElementWiseMarksOperatorsRule checks that no action of an Operators Rule is marked, neither
// that of an operand or operator line nor the whole-rule action.
func TestElementWiseMarksOperatorsRule(t *testing.T) {
	m := elementWiseModule(t, `rule main = e:expr $$ => $e
rule expr = #operators {
    operand "[" a:item* "]" => map($a, (x) => 1)
    level { postfix "{" b:item* "}" => map($b, (x) => 1) }
} => map(list($value), (x) => 1)
`+elementWiseItem)
	if got := markStrings(ruleNamed(t, m, "expr")); !slices.Equal(got, []string{"map", "map", "map"}) {
		t.Errorf("marks %q, want none", got)
	}
}

// TestElementWiseMarksPrinted checks that the Core print shows the marks of a rule's action.
func TestElementWiseMarksPrinted(t *testing.T) {
	m := elementWiseModule(t, `rule main = " " xs:item* ys:item* $$ => list(map($xs, (x) => 1), filter($ys, (y) => y.Start > 0))`+"\n"+elementWiseItem)
	if got, want := core.Print(m, false), "=> list(map#1($0:xs, fn(x) 1), filter#2+pos($1:ys, fn(y) (param:y.Start > 0)))"; !strings.Contains(got, want) {
		t.Errorf("Print does not contain %q:\n%s", want, got)
	}
	if got := core.ActionExprString(ruleNamed(t, m, "main").Finish.Action); strings.Contains(got, "#") {
		t.Errorf("ActionExprString shows marks: %s", got)
	}
}

// TestVerifyElementWiseMarks checks that Verify rejects every mark that is not the one the rules
// give: an added mark, a dropped one, a wrong reads-positions bit, a wrong or a duplicate number.
func TestVerifyElementWiseMarks(t *testing.T) {
	for _, c := range []struct {
		name, src string
		edit      func(bs []*core.Builtin)
	}{
		{"mark on a lambda reading a capture", `rule main = f:item " " xs:item* $$ => map($xs, (x) => list(x, $f))`,
			func(bs []*core.Builtin) { bs[0].ElementWise = core.ElementWise{Occurrence: 1} }},
		{"dropped mark", `rule main = " " xs:item* $$ => map($xs, (x) => 1)`,
			func(bs []*core.Builtin) { bs[0].ElementWise = core.ElementWise{} }},
		{"reads-positions bit set", `rule main = " " xs:item* $$ => map($xs, (x) => 1)`,
			func(bs []*core.Builtin) { bs[0].ElementWise.ReadsPositions = true }},
		{"reads-positions bit cleared", `rule main = " " xs:item* $$ => map($xs, (x) => x.Start)`,
			func(bs []*core.Builtin) { bs[0].ElementWise.ReadsPositions = false }},
		{"wrong number", `rule main = " " xs:item* $$ => map($xs, (x) => 1)`,
			func(bs []*core.Builtin) { bs[0].ElementWise.Occurrence = 2 }},
		{"duplicate number", `rule main = " " xs:item* ys:item* $$ => list(map($xs, (x) => 1), filter($ys, (y) => true))`,
			func(bs []*core.Builtin) { bs[1].ElementWise.Occurrence = 1 }},
		{"build-range bit set on a node map", `rule main = " " xs:item* $$ => map($xs, (x) => 1)`,
			func(bs []*core.Builtin) { bs[0].ElementWise.ReadsBuildRange = true }},
		{"build-range bit cleared on an int map", `rule main = " " xs:num* $$ => map($xs, (x) => x)`,
			func(bs []*core.Builtin) { bs[0].ElementWise.ReadsBuildRange = false }},
		{"build-range bit set on a filter", `rule main = " " xs:num* $$ => filter($xs, (x) => true)`,
			func(bs []*core.Builtin) { bs[0].ElementWise.ReadsBuildRange = true }},
		{"bit without a number", `rule main = f:item " " xs:item* $$ => map($xs, (x) => list(x, $f))`,
			func(bs []*core.Builtin) { bs[0].ElementWise.ReadsPositions = true }},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := elementWiseModule(t, c.src+"\n"+elementWiseItem)
			c.edit(mapsAndFilters(ruleNamed(t, m, "main")))
			if err := core.Verify(m); err == nil || !strings.Contains(err.Error(), "element-wise mark") {
				t.Errorf("Verify = %v, want an element-wise mark error", err)
			}
		})
	}
}

// TestElementWiseMarksHandBuilt checks rules 2 and 3 on lambda bodies that no grammar of a rule
// action writes: an Operators Rule local, the parameter of a lambda the body is not in, and a
// call of a function that is no built-in on values.
func TestElementWiseMarksHandBuilt(t *testing.T) {
	foreign := &core.Lambda{Params: []string{"z"}, Body: &core.Const{Value: 1}}
	for _, c := range []struct {
		name string
		body core.ActionExpr
		want bool
	}{
		{"own parameter", nil, true},
		{"Operators Rule local", &core.Local{Kind: core.LocalLhs}, false},
		{"parameter of another lambda", &core.Local{Kind: core.LocalParam, Name: "z", Lambda: foreign}, false},
		{"unknown function", &core.Builtin{Func: "parse"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := elementWiseModule(t, `rule main = " " xs:item* $$ => map($xs, (x) => x)`+"\n"+elementWiseItem)
			r := ruleNamed(t, m, "main")
			b := mapsAndFilters(r)[0]
			if c.body != nil {
				b.Args[1].(*core.Lambda).Body = c.body
			}
			if got := core.ElementWiseMarks(r)[b].Occurrence != 0; got != c.want {
				t.Errorf("marked %v, want %v", got, c.want)
			}
		})
	}
}

// TestElementWiseMarksParamNoScalar checks that a map reads the build range unless its lambda's ParamNoScalar bit is
// set, and that a module copied by Clone or by hand, which holds the bits, verifies the same.
func TestElementWiseMarksParamNoScalar(t *testing.T) {
	for _, c := range []struct {
		name string
		src  string
		want bool
	}{
		{"node elements", `rule main = " " xs:item* $$ => map($xs, (x) => 1)`, false},
		{"int elements", `rule main = " " xs:num* $$ => map($xs, (x) => 1)`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := elementWiseModule(t, c.src+"\n"+elementWiseItem)
			r := ruleNamed(t, m, "main")
			b := mapsAndFilters(r)[0]
			l := b.Args[1].(*core.Lambda)
			if l.ParamNoScalar == c.want {
				t.Errorf("ParamNoScalar = %v", l.ParamNoScalar)
			}
			if got := core.ElementWiseMarks(r)[b].ReadsBuildRange; got != c.want {
				t.Errorf("reads the build range %v, want %v", got, c.want)
			}
			// The bit is the whole input: clearing it, as a lambda whose type is not known has it, reads the range.
			l.ParamNoScalar = false
			if got := core.ElementWiseMarks(r)[b].ReadsBuildRange; !got {
				t.Error("a lambda without ParamNoScalar does not read the build range")
			}
			l.ParamNoScalar = !c.want
			if got := core.ElementWiseMarks(r)[b].ReadsBuildRange; got != c.want {
				t.Errorf("reads the build range %v after restoring the bit, want %v", got, c.want)
			}
		})
	}
}

// TestElementWiseMarksCloneVerifies checks that the marks are a function of the module's data alone: the clone of a
// module verifies, and so does a rule whose built-in calls are copied by hand (the marks are copied with them).
func TestElementWiseMarksCloneVerifies(t *testing.T) {
	m := elementWiseModule(t, `rule main = " " xs:num* ys:item* $$ => list(map($xs, (x) => x), map($ys, (y) => 1), filter($xs, (x) => true))`+"\n"+elementWiseItem)
	if err := core.Verify(m.Clone()); err != nil {
		t.Errorf("Verify of the clone: %v", err)
	}
	var copyExpr func(x core.ActionExpr) core.ActionExpr
	copyExpr = func(x core.ActionExpr) core.ActionExpr {
		switch x := x.(type) {
		case *core.Builtin:
			y := *x
			y.Args = make([]core.ActionExpr, len(x.Args))
			for i, a := range x.Args {
				y.Args[i] = copyExpr(a)
			}
			return &y
		}
		return x
	}
	r := ruleNamed(t, m, "main")
	r.Finish.Action = copyExpr(r.Finish.Action)
	if err := core.Verify(m); err != nil {
		t.Errorf("Verify of the hand copy: %v", err)
	}
}

// TestElementWiseMarksLambdaArity checks that a call is marked only with a lambda of one parameter and two
// arguments. The checker rejects other calls (check.ValueInference, "expected a function of 1 parameters"), so no
// grammar reaches them; the module is edited.
func TestElementWiseMarksLambdaArity(t *testing.T) {
	for _, c := range []struct {
		name string
		edit func(b *core.Builtin)
		want bool
	}{
		{"one parameter", func(b *core.Builtin) {}, true},
		{"two parameters", func(b *core.Builtin) { b.Args[1].(*core.Lambda).Params = []string{"x", "y"} }, false},
		{"no parameter", func(b *core.Builtin) { b.Args[1].(*core.Lambda).Params = nil }, false},
		{"a third argument", func(b *core.Builtin) { b.Args = append(b.Args, &core.Const{Value: 1}) }, false},
		{"a function that is no lambda", func(b *core.Builtin) { b.Args[1] = &core.Const{Value: 1} }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := elementWiseModule(t, `rule main = " " xs:item* $$ => map($xs, (x) => 1)`+"\n"+elementWiseItem)
			r := ruleNamed(t, m, "main")
			b := mapsAndFilters(r)[0]
			c.edit(b)
			if got := core.ElementWiseMarks(r)[b].Occurrence != 0; got != c.want {
				t.Errorf("marked %v, want %v", got, c.want)
			}
		})
	}
}

// TestElementWiseMarksTrackedSlots checks rule 1 on bodies that wrap the body of a rule whose list is
// span-tracked: in a repetition without a scope of its own, in a Nest, or with the repetition that its
// capture holds replaced by another node or made one that no Document resumes, the list is not.
func TestElementWiseMarksTrackedSlots(t *testing.T) {
	capture := func(r *core.Rule) *core.Capture {
		var c *core.Capture
		core.Walk(r.Body, func(n core.Node) {
			if x, ok := n.(*core.Capture); ok && c == nil {
				c = x
			}
		})
		if c == nil {
			t.Fatal("no capture")
		}
		return c
	}
	for _, c := range []struct {
		name string
		edit func(r *core.Rule)
		want bool
	}{
		{"unchanged", func(r *core.Rule) {}, true},
		{"capture in a repetition without a scope", func(r *core.Rule) { r.Body = &core.Repeat{Min: 0, Max: -1, Body: r.Body} }, false},
		{"capture in a Nest", func(r *core.Rule) { r.Body = &core.Nest{Rule: r.ID, Body: r.Body} }, false},
		{"capture in a repetition with a scope", func(r *core.Rule) { r.Body = &core.Repeat{Min: 0, Max: -1, Body: r.Body, Scope: []core.Slot{}} }, false},
		{"capture of a node that is no repetition", func(r *core.Rule) { c := capture(r); c.Body = &core.Opt{Body: c.Body} }, false},
		{"repetition that no Document resumes", func(r *core.Rule) { capture(r).Body.(*core.Repeat).Resume = 0 }, false},
		{"repetition that a Document resumes", func(r *core.Rule) { capture(r).Body.(*core.Repeat).Resume = 1 }, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := elementWiseModule(t, `rule main = " " xs:item* $$ => map($xs, (x) => 1)`+"\n"+elementWiseItem)
			r := ruleNamed(t, m, "main")
			if capture(r).Body.(*core.Repeat).Resume == 0 {
				t.Fatal("the repetition of the capture is not resumable")
			}
			c.edit(r)
			if got := core.ElementWiseMarks(r)[mapsAndFilters(r)[0]].Occurrence != 0; got != c.want {
				t.Errorf("marked %v, want %v", got, c.want)
			}
		})
	}
}

// TestElementWiseMarksGolden pins the element-wise occurrences of the corpus grammars: per rule
// with any, each occurrence's mark and call.
func TestElementWiseMarksGolden(t *testing.T) {
	var b strings.Builder
	for _, path := range factstest.Corpus {
		g, err := compiletest.Parse(factstest.Read(t, path))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		prog, err := compiletest.Compile(g, check.Options{})
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		m, err := elaborate.CoreFrom(prog, false)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		for _, r := range m.Rules {
			if r == nil {
				continue
			}
			for _, x := range mapsAndFilters(r) {
				if e := x.ElementWise; e.Occurrence != 0 {
					pos := ""
					if e.ReadsPositions {
						pos = "+pos"
					}
					if e.ReadsBuildRange {
						pos += "+range"
					}
					fmt.Fprintf(&b, "%s %s #%d%s %s\n", path, r.Name, e.Occurrence, pos, core.ActionExprString(x))
				}
			}
		}
	}
	factstest.GoldenFile(t, "element_wise_marks.txt", b.String())
}
