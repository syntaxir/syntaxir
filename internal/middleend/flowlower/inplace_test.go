package flowlower_test

import (
	"maps"
	"regexp"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/commitsites"
	"syntaxir.dev/sxir/internal/frontend"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/flow"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/checkfacts"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/middleend/flowlower"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
)

// inPlaceModule returns the Core module that the default settings build of src, with each rule that can
// be evaluated in place marked.
func inPlaceModule(t *testing.T, src string) *core.Module {
	t.Helper()
	g, err := parser.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	res, err := frontend.RunDefault(g, checkfacts.Source{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m, err := commitsites.Executed(res, nil)
	if err != nil {
		t.Fatal(err)
	}
	elaborate.DecideInPlace(m, nil)
	return m
}

// ruleNames returns the names of the rules of m with the IDs of set, sorted.
func ruleNames(m *core.Module, set map[int]bool) []string {
	var names []string
	for id := range maps.Keys(set) {
		names = append(names, m.Rules[id].Name)
	}
	slices.Sort(names)
	return names
}

// chainSrc is a grammar of a chain of rules, each called once: main calls a, a calls b, b calls c and d.
const chainSrc = "@start\nrule main = x:a $$\nrule a = \"(\" y:b \")\"\nrule b = c / d\nrule c = z:\"1\" w:\"2\"\nrule d = v:\"3\" u:\"4\""

// TestInPlace checks which functions evaluate rules in place: the function of a rule that is not in
// place holds the whole chain below it, and the function of a rule in place calls its rules, so that each
// body is lowered at most twice.
func TestInPlace(t *testing.T) {
	t.Parallel()
	m := inPlaceModule(t, chainSrc)
	opts := lowerdata.Options{Logical: true, InPlace: true}
	in := flowlower.InPlace(m, opts)
	if got, want := ruleNames(m, in), []string{"a", "b", "c", "d"}; !slices.Equal(got, want) {
		t.Fatalf("the rules in place are %v, want %v", got, want)
	}
	units, calls := regexp.MustCompile(`flow\.callUnits\(`), regexp.MustCompile(`flow\.callRule\(`)
	for _, r := range m.Rules {
		if r == nil || r.Policy.NoValue {
			continue
		}
		f, err := flowlower.Lower(m, r, r.Name, opts)
		if err != nil {
			t.Fatalf("%s: %v", r.Name, err)
		}
		text := code.FuncStringIn(f, flow.FuncOf(f))
		want := map[string][2]int{"main": {4, 0}, "a": {0, 1}, "b": {0, 2}, "c": {0, 0}, "d": {0, 0}}[r.Name]
		if got := [2]int{len(units.FindAllString(text, -1)), len(calls.FindAllString(text, -1))}; got != want {
			t.Errorf("%s has %d rules in place and %d calls, want %d and %d:\n%s", r.Name, got[0], got[1], want[0], want[1], text)
		}
	}
}

// TestInPlaceOptions checks that only the functions of ordinary typed parses evaluate rules in place,
// and that a rule that can run in a committed frame is called.
func TestInPlaceOptions(t *testing.T) {
	t.Parallel()
	m := inPlaceModule(t, chainSrc)
	for name, opts := range map[string]lowerdata.Options{
		"without the option": {},
		"Node":               {InPlace: true, Node: true},
		"Documents":          {InPlace: true, Document: true},
		"traced":             {InPlace: true, Traced: true},
		"observed":           {InPlace: true, Observe: true},
		"insertion":          {InPlace: true, Inserts: true},
	} {
		if in := flowlower.InPlace(m, opts); len(in) != 0 {
			t.Errorf("%s: the rules %v are in place", name, ruleNames(m, in))
		}
	}
	frames := make([]bool, len(m.Rules))
	for _, r := range m.Rules {
		if r != nil {
			frames[r.ID] = r.Name == "b"
		}
	}
	in := flowlower.InPlace(m, lowerdata.Options{InPlace: true, Commits: &corepass.Commits{Frames: frames}})
	if got, want := ruleNames(m, in), []string{"a", "c", "d"}; !slices.Equal(got, want) {
		t.Errorf("with b in a committed frame the rules in place are %v, want %v", got, want)
	}
}

// TestInPlaceUnmarked checks that a rule that the build does not mark is called, and that the rules
// below it are in place in its own function.
func TestInPlaceUnmarked(t *testing.T) {
	t.Parallel()
	m := inPlaceModule(t, chainSrc)
	for _, r := range m.Rules {
		if r != nil && r.Name == "a" {
			r.Policy.InPlace = false
		}
	}
	opts := lowerdata.Options{Logical: true, InPlace: true}
	units := regexp.MustCompile(`flow\.callUnits\(`)
	for _, r := range m.Rules {
		if r == nil || r.Policy.NoValue || r.Name != "main" && r.Name != "a" {
			continue
		}
		f, err := flowlower.Lower(m, r, r.Name, opts)
		if err != nil {
			t.Fatalf("%s: %v", r.Name, err)
		}
		want := map[string]int{"main": 0, "a": 3}[r.Name]
		if got := len(units.FindAllString(code.FuncStringIn(f, flow.FuncOf(f)), -1)); got != want {
			t.Errorf("%s has %d rules in place, want %d", r.Name, got, want)
		}
	}
}

// TestInPlaceUnmarkedStep checks that a growth loop that evaluates a step rule without the mark calls the
// rules of the step, which the step rule's own function evaluates in place, and that with the mark the loop
// holds them.
func TestInPlaceUnmarkedStep(t *testing.T) {
	t.Parallel()
	const src = "@start\nrule main = v:a $$\nrule a = x:s / \"y\"\nrule s = l:a \"+\" r:t\nrule t = z:\"1\" w:\"2\""
	callT := regexp.MustCompile(`flow\.callRule\(`)
	for _, marked := range []bool{true, false} {
		m := inPlaceModule(t, src)
		elaborate.DecideLoops(m, nil)
		opts := lowerdata.Options{Logical: true, InPlace: true, Loops: true}
		if n := len(flowlower.Loops(m, opts)); n != 1 {
			t.Fatalf("%d growth loops, want 1", n)
		}
		var fs []lowerdata.Func
		for _, r := range m.Rules {
			switch {
			case r == nil || r.Policy.NoValue:
			case r.Name == "a":
				fs = append(fs, lowerdata.Func{Form: lowerdata.Loop, Rule: r, Name: r.Name})
			case r.Name == "s":
				r.Policy.InPlace = marked
				fs = append(fs, lowerdata.Func{Form: lowerdata.Flat, Rule: r, Name: r.Name})
			}
		}
		out, err := flowlower.LowerUnit(lowerdata.Unit{Module: m, Opts: opts, Funcs: fs})
		if err != nil {
			t.Fatal(err)
		}
		if err := flowlower.Verify(out); err != nil {
			t.Fatal(err)
		}
		for _, f := range out.Funcs {
			// The left call of s's own function is a call; the loop reads the result instead.
			want := map[string]int{"a": 0, "s": 1}[f.Name]
			if marked == (f.Name == "s") {
				want++
			}
			if text := code.FuncStringIn(out, f); len(callT.FindAllString(text, -1)) != want {
				t.Errorf("marked %v: %s has %d calls, want %d:\n%s", marked, f.Name, len(callT.FindAllString(text, -1)), want, text)
			}
		}
	}
}
