//go:build sxir_long

package complexity_test

import (
	"errors"
	"flag"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// The defaults make a deterministic test; a longer search sets another seed and more grammars.
var (
	growthSeed     = flag.Uint64("growth-seed", 20261228, "seed of TestGrowthSearch and TestRuleOrder")
	growthGrammars = flag.Int("growth-grammars", 600, "grammars of each shape that TestGrowthSearch generates")
)

// growthShapes are the shapes of growthGrammar.
var growthShapes = []string{"steps", "around", "later", "reads", "leaders", "copies", "actions"}

// growthGrammar returns a small grammar with a recursion and several rules on it, in a random order,
// whose start rule is main. The shapes put together what the parser can evaluate after a unit failed
// at its position, in the first five after a growth of a left-recursion cycle:
//
//   - "steps": a rule tries an alternative that begins with one or more characters and calls the
//     rule again, and then a rule of the cycle, whose growth it enters;
//   - "around": as "steps", with a growth of another rule around the one that the path enters,
//     whose steps go on after it;
//   - "later": a rule that grows tries an alternative that scans after its left call, and then others
//     that make a left call after a lookahead, an option or a predicate;
//   - "reads": as "steps", with an alternative whose predicates read captures and whose first call
//     the path into the growth shares;
//   - "leaders": two leaders that call each other, one of which can scan and fail in its steps;
//   - "copies": the levels of a right recursion, or the steps of growths, end at one position and
//     each try a call that what follows calls too, with a predicate that copies what it matched;
//   - "actions": as "copies", with an action that copies.
//
// Except in "later", half of the grammars stay near a known quadratic one and take most of their
// parts from it: few of the others are quadratic.
func growthGrammar(r *rand.Rand, shape string) string {
	pick := func(of ...string) string { return of[r.IntN(len(of))] }
	near := r.IntN(2) == 0
	// like returns known, or one of the others where the grammar does not follow the known one.
	like := func(known string, others ...string) string {
		if other := pick(others...); !near || r.IntN(8) == 0 {
			return other
		}
		return known
	}
	var rules []string
	rule := func(name string, alts ...string) {
		rules = append(rules, "rule "+name+" = "+strings.Join(alts, " / "))
	}
	shuffled := func(alts ...string) []string {
		r.Shuffle(len(alts), func(i, j int) { alts[i], alts[j] = alts[j], alts[i] })
		return alts
	}
	main := "E $$"
	switch shape {
	case "steps":
		main = "X $$"
		tail := func() string {
			return like(`[ab]`, `"a"`, `"b"`, `[ab]`, `[ab]`, `"x"`, `"a" "b"`, `"b" "a"`, `"y"`, `[ab]?  "y"`)
		}
		seed := func() string {
			return like(`"a"`, `"a"`, `"a"`, `"b"`, `"x"`, `"a" "b"`, `"ab"`, `T "a"`, `""`, `"q"`, `&"a" .`, `!"b" [ab]`)
		}
		head := like(`"ab"`, `"ab"`, `"a" "b"`, `"a"`, `"aba"`, `"a" !"c"`, `&"a" "ab"`, `T "ab"`, `"a" [ab]`, `"a" &"b" .`, `!"b" "ab"`, `("a" / "x") "b"`)
		alts := []string{"L " + tail(), seed(), "X " + like(`"y"`, `"y"`, `"y"`, `"b"`, `"a"`)}
		switch r.IntN(4) {
		case 0:
			alts[0] = "M"
			rule("M", shuffled("L "+tail(), pick("L "+tail(), seed()))...)
		case 1:
			alts = append(alts, pick("L "+tail(), seed()))
		}
		rule("L", shuffled(alts...)...)
		rule("X", head+like(" X ", " X ", " X ", " X ", " L ")+like(`"!"`, `"!"`, `"!"`, `")"`, `"z"`),
			like("L ", "L ", "L ", "L ", "T L ")+like(`"z"`, `"z"`, `"z"`, `[ab]`, `""`))
	case "around":
		main = "L $$"
		tail := func() string { return like(`[ab]`, `"a"`, `"b"`, `[ab]`, `[ab]`, `"x"`, `[cd]`, `"b" "a"`) }
		rule("L", shuffled("L "+tail(), "X")...)
		rule("X", like(`"ab"`, `"ab"`, `"a" "b"`, `"a"`, `"aba"`, `"xb"`, `T "ab"`)+" L "+like(`"!"`, `"!"`, `")"`, `"z"`),
			"R "+like(`"a"`, `"a"`, `"a"`, `"z"`, `[ab]`, `""`))
		rule("R", shuffled("R "+like(`"b"`, `"b"`, `"b"`, `[ab]`, `"x"`), like(`"a"`, `"a"`, `"a"`, `"b"`, `"q"`), "X "+like(`"y"`, `"y"`, `"y"`, `"b"`))...)
	case "later":
		pre := func() string {
			return pick(`&"x" `, `&"x" `, `!"-" `, `!"-" `, `&"x" !"-" `, `"y"? `, "T ", `{true} `, "")
		}
		left := func() string { return pick("E ", "E ", "E ", "F ") }
		tail := func() string { return pick(`"a"`, `"a"`, `"a"`, `"b"`, `"z"`, `"a" "z"`, `"a"? "z"`) }
		// A seed before a left call ends the growth, since it matches again in each step, so the
		// seeds come last.
		alt := func() string {
			switch r.IntN(5) {
			case 0:
				return "(" + left() + `R "!" / ` + pick(`""`, "T", `&"x"`) + ") (" + left() + tail() + ` / "x")`
			case 1:
				return pre() + left() + tail() + ` / "x"`
			}
			return pre() + "(" + left() + tail() + ` / "x")`
		}
		rule("E", pick("E ", "E ", "F ")+pick("", "", `"a" `, `"b" `)+`R "!"`, alt())
		rule("F", pick("E", pre()+"E", alt()), pick(`"x"`, `"y"`))
		rule("R", pick(`R "a" / "a"`, `R [az] / "a"`, `"a" R / "a"`, `S S`))
	case "reads":
		main = `X $$ / "1" T "?" T / "2" V $$ / "3" W "?" W / "4" V $$ / "5" P "?" P`
		first := like("T", "T", "T", "P", `""`)
		pred := like(`text($c) == "-"`, `text($c) == "-"`, `text($c) == "c"`, "len(text($c)) > 0")
		if first == `""` {
			// Only a value that cannot be nil has a position.
			pred = pick("$c.End % 3 == 1", "$c.Start % 3 == 0")
		}
		decide := like(`("c" &{`+pred+`})?`, `("c" &{`+pred+`})?`, `(&{`+pred+`} "c" / T)`, `"c"?`, `("c" / "")`, `(^ "c")?`)
		unit := "c:" + first + " " + like("", "", "", "T ") + decide + ` V ")"`
		rest := like("", "", "", "T ") + `R "+"`
		if r.IntN(3) == 0 {
			rule("X", "c:"+first+" ("+decide+` V ")" / `+rest+")")
		} else {
			rule("X", unit, rest)
		}
		rule("R", shuffled(`"n"`, like("", "", "T ", "T ", "P ")+`X "*"`)...)
		rule("V", `"c" W`, like(`"b" X`, `"b" X`, `"b" X`, `"-" X`))
	case "leaders":
		main = "L $$"
		tail := func(known string) string {
			return like(known, `"a"`, `"b"`, `"c"`, `"y"`, `"z"`, `"w"`, `[ab]`, `[bc]`, `"b"?`, `"b" "z"`)
		}
		seed := func(known string) string { return like(known, `"a"`, `"a"`, `"x"`, `"c"`, `"s"`) }
		read := like("", "", "", "", "T ") + "L " + tail(`"b"`)
		if r.IntN(4) == 0 {
			read = "M"
			rule("M", "L "+tail(`"b"`), pick("Q ", "L ")+tail(`"b"`))
		}
		alts := []string{"Q " + tail(`"a"`), seed(`"z"`)}
		if r.IntN(2) == 0 {
			alts = append(alts, "L "+tail(`"w"`))
		}
		rule("L", shuffled(alts...)...)
		scan := `Q R "!"`
		alts = []string{like(scan, "Q "+tail(`"b"`)), read}
		if r.IntN(2) == 0 {
			alts = append(alts, seed(`"x"`))
		}
		if r.IntN(4) == 0 {
			alts = append(alts, like("Q "+tail(`"b"`), scan))
		}
		rule("Q", shuffled(alts...)...)
		rule("R", like(`"a" [ab]*`, `"a" [ab]*`, `"b" [ab]*`, "[ab]+", `"c"+`))
	case "copies", "actions":
		scan := like("B", "B", "B", "N", "D")
		shared := like("", "", "", ` "c"`, ` "c"`, ` "cd"`)
		main = "X " + scan + pick(shared, shared, shared, ` "c"`, "") + pick("", "", "", ` "e"`, ` "z"`) + " $$"
		text := "text($x)"
		capture := "x:" + scan
		if scan == "N" && r.IntN(2) == 0 {
			text = "text($x.$y)"
		}
		copying := like(text+` + "y"`, text+` + "y"`, text+" + "+text, text, `"y"`)
		fail := like(`"q"`, `"q"`, `"q"`, `"z"`)
		pred := "&{" + copying + pick(" == ", " == ", " == ", " != ") + fail + "}"
		pred = like(pred, pred, pred, "!("+pred+` / "")`, "("+pred+")", "&{len("+copying+") == 0}")
		end := pick("", "", "", ` "f"`, ` "z"`, " "+scan)
		var try string
		if shape == "copies" {
			try = capture + like(shared, shared, ` "c"`, ` "f"`, "") + " " + pred + end
			if r.IntN(6) == 0 {
				// The copy stands before the shared literal.
				try = capture + " " + pred + shared + end
			}
		} else {
			value := "(" + capture + shared + " => " + copying + ")"
			if r.IntN(2) == 0 {
				value = "A"
				rule("A", capture+shared+" => "+copying)
			}
			try = pick("", "z:") + value + like(` "f"`, ` "f"`, " &{false}", ` "c" "f"`, "", end)
		}
		try = pick("("+try+")?", "("+try+` / "")`, "("+try+` / "g")?`, "("+scan+` "g" / `+try+")?")
		if r.IntN(4) == 0 {
			rule("U", try)
			try = "U"
		}
		switch r.IntN(6) {
		case 0:
			// The steps of the growths copy.
			rule("X", "X "+strings.TrimSuffix(try, "?"), like(`"a" X`, `"a" X`, `"a"`), `"a"`)
		case 1:
			rule("X", `"a" Y? `+try)
			rule("Y", `"a" X? `+like("", "", try))
		default:
			rule("X", like(`"a" X? `, `"a" X? `, `"a"+ `, `"a" X `)+try)
		}
		rule("B", like("[b]+", "[b]+", "[b]*", "C+", "[bc]+"))
		rule("C", "[b]")
		rule("D", `"b"`)
		rule("N", "y:B")
	}
	rule("T", `"-"?`)
	rule("P", pick(`"c"?`, `"b"?`))
	rule("W", "S S")
	rule("S", "[-cba]*")
	r.Shuffle(len(rules), func(i, j int) { rules[i], rules[j] = rules[j], rules[i] })
	return "@start\nrule main = " + main + "\n" + strings.Join(rules, "\n") + "\n"
}

// growthInputs returns inputs of a length that n gives: repetitions of short strings, after a
// prefix and before an end, among them inputs that the shape of growthGrammar matches.
func growthInputs(shape string) []func(n int) string {
	var in []func(n int) string
	if shape == "copies" || shape == "actions" {
		// The levels, then what each of them copies.
		for _, end := range []string{"", "c", "cd", "ce", "e", "z", "f", "cf"} {
			in = append(in, func(n int) string { return strings.Repeat("a", n/2) + strings.Repeat("b", n/2) + end })
		}
		return in
	}
	for _, unit := range []string{"a", "b", "x", "ab", "az", "aba", "ax", "-", "c", "cb", "-cb", "-c", "c-"} {
		for _, prefix := range []string{"", "x", "z"} {
			for _, end := range []string{"", "z", "n", "a"} {
				in = append(in, func(n int) string { return prefix + strings.Repeat(unit, n/len(unit)) + end })
			}
		}
	}
	return in
}

// tracedCost returns the spend of one traced parse of input, which can fail with syntax errors. It
// is a little above that of an ordinary parse (complexitytest.StepsTraced).
func tracedCost(p *engine.Parser, input string) (uint64, error) {
	var used uint64
	counted := false
	_, err := p.Parse(input, engine.WithBackend(engine.Bytecode), engine.WithLimits(runtime.Limits{Compute: complexitytest.Cap}),
		engine.WithTrace(func(e engine.TraceEvent) {
			if c := state.TraceParser(e).Control; c != nil {
				used, counted = c.Used, true
			}
		}))
	var one *value.SyntaxError
	var many value.SyntaxErrors
	var limit *runtime.LimitError
	if errors.As(err, &limit) && limit.Kind == runtime.LimitCompute {
		return complexitytest.Cap, nil
	}
	if err != nil && !errors.As(err, &one) && !errors.As(err, &many) {
		return 0, err
	}
	if !counted {
		return 0, errors.New("the traced parse reports no units")
	}
	return used, nil
}

// growsFaster returns an input on which the cost of the grammar grows faster than the length, or
// "": four times the length costs more than six times as much, in a traced parse and again, at
// four times those lengths, in an ordinary one.
func growsFaster(t *testing.T, shape, src string) string {
	t.Helper()
	p, err := complexitytest.Compile(src)
	if err != nil {
		t.Fatalf("%v\n%s", err, src)
	}
	const n, factor = 60, 6
	for _, in := range growthInputs(shape) {
		var traced [2]uint64
		for i, size := range []int{n, 4 * n} {
			if traced[i], err = tracedCost(p, in(size)); err != nil {
				t.Fatalf("%v\n%s", err, src)
			}
		}
		if traced[1] <= factor*traced[0] {
			continue
		}
		var cost [2]uint64
		for i, size := range []int{4 * n, 16 * n} {
			c, err := complexitytest.StepsLenient(p, in(size), engine.Bytecode, complexitytest.Cap)
			if err != nil {
				t.Fatalf("%v\n%s", err, src)
			}
			cost[i] = c.Steps
		}
		if cost[1] > factor*cost[0] {
			return fmt.Sprintf("%q...: %d units for %d characters and %d for %d", in(12), cost[0], 4*n, cost[1], 16*n)
		}
	}
	return ""
}

func classifySearched(t *testing.T, src string) *complexity.Complexity {
	t.Helper()
	g, err := parser.Parse(src)
	if err != nil {
		t.Fatalf("%v\n%s", err, src)
	}
	return classifyParsed(t, g)
}

func classifyParsed(t *testing.T, g *ast.Grammar) *complexity.Complexity {
	t.Helper()
	c, err := complexity.ClassifyComplexityControlled(g, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// refusedLeaders is the number of refused grammars with two leaders that TestGrowthSearch measures.
const refusedLeaders = 100

// TestGrowthSearch measures the generated grammars that the classifier calls linear: the cost of
// none grows faster than its input. To show that the search finds what it looks for, it also
// measures the grammars that are called linear only without one of the rules of SetGrowthHook, in
// the shape that the rule is about, and requires some whose cost grows faster. More than one rule
// refuses the quadratic grammars with two leaders, so for that shape it measures refused grammars
// instead, and requires that the shape makes quadratic ones.
func TestGrowthSearch(t *testing.T) {
	// The search compares the units that parses count, and only budget controls count them.
	if !state.BudgetControlsEnabled {
		t.Skip("budget controls are unavailable in the reference build")
	}
	seen := map[string]bool{}
	linear, missed, found := map[string]int{}, map[string]int{}, map[string]int{}
	for i, shape := range growthShapes {
		// Each shape has its own numbers, so that another shape leaves its grammars as they are.
		r := rand.New(rand.NewPCG(*growthSeed, uint64(i)))
		for range *growthGrammars {
			src := growthGrammar(r, shape)
			if seen[src] {
				continue
			}
			seen[src] = true
			if classifySearched(t, src).Class == complexity.ClassLinear {
				linear[shape]++
				if hit := growsFaster(t, shape, src); hit != "" {
					t.Errorf("called linear, but on %s\n%s", hit, src)
				}
				continue
			}
			if shape == "leaders" {
				if missed[shape] == refusedLeaders {
					continue
				}
			} else {
				restore := complexity.SetGrowthHook(shape, false)
				class := classifySearched(t, src).Class
				restore()
				if class != complexity.ClassLinear {
					continue
				}
			}
			missed[shape]++
			if growsFaster(t, shape, src) != "" {
				found[shape]++
			}
		}
	}
	for _, shape := range growthShapes {
		t.Logf("%s: %d linear; %d refused ones measured, of which %d grow faster than the input", shape, linear[shape], missed[shape], found[shape])
		if linear[shape] < 20 || found[shape] < 3 {
			t.Errorf("%s: %d linear grammars and %d refused ones that grow faster than the input, want at least 20 and 3", shape, linear[shape], found[shape])
		}
	}
}

// reordered returns g with its rules in a random order that keeps the leader of each
// left-recursion cycle, or nil when the order drawn does not. The rules of a cycle keep their
// relative order in half of the draws, which keeps its leaders whatever else moves.
func reordered(t *testing.T, r *rand.Rand, g *ast.Grammar) *ast.Grammar {
	t.Helper()
	leaders := func(g *ast.Grammar) (map[string]bool, map[string]int) {
		cs, err := complexity.NewCostSource(g, nil)
		if err != nil {
			t.Fatal(err)
		}
		of, cycle := map[string]bool{}, map[string]int{}
		for i, rd := range cs.Rules {
			if f := &cs.Facts.Rules[i]; f.Cyclic() {
				cycle[rd.Name] = f.Cycle
				if f.Leader {
					of[rd.Name] = true
				}
			}
		}
		return of, cycle
	}
	want, cycle := leaders(g)
	var at []int
	var rules []*ast.RuleDef
	for i, d := range g.File.Decls {
		if rd, ok := d.(*ast.RuleDef); ok {
			at, rules = append(at, i), append(rules, rd)
		}
	}
	mixed := slices.Clone(rules)
	r.Shuffle(len(mixed), func(i, j int) { mixed[i], mixed[j] = mixed[j], mixed[i] })
	if r.IntN(2) == 0 {
		byCycle := map[int][]*ast.RuleDef{}
		for _, rd := range rules {
			if c, ok := cycle[rd.Name]; ok {
				byCycle[c] = append(byCycle[c], rd)
			}
		}
		for i, rd := range mixed {
			if c, ok := cycle[rd.Name]; ok {
				mixed[i], byCycle[c] = byCycle[c][0], byCycle[c][1:]
			}
		}
	}
	out := *g
	out.File.Decls = slices.Clone(g.File.Decls)
	for i, d := range at {
		out.File.Decls[d] = mixed[i]
	}
	if got, _ := leaders(&out); !maps.Equal(got, want) {
		return nil
	}
	return &out
}

// TestRuleOrder checks that the order of the rules does not change the class of a grammar, as
// long as it keeps the leader of each left-recursion cycle, of which the parse itself depends:
// the grammars of the repository and generated ones. TestGrowthSearch, whose grammars have their
// rules in a random order, measures the classes that another leader gives.
func TestRuleOrder(t *testing.T) {
	r := rand.New(rand.NewPCG(*growthSeed, 2))
	check := func(name string, parse func() *ast.Grammar, orders int) (kept int) {
		want := classifyParsed(t, parse())
		for range orders {
			g := reordered(t, r, parse())
			if g == nil {
				continue
			}
			kept++
			if got := classifyParsed(t, g); got.Class != want.Class || got.Degree != want.Degree || got.WitnessedDegree != want.WitnessedDegree {
				var names []string
				for _, rd := range g.Rules() {
					names = append(names, rd.Name)
				}
				t.Errorf("%s: class %v degree %d witnessed %d, want %v, %d and %d, with the rules in the order %v\nreasons %v\nwant %v",
					name, got.Class, got.Degree, got.WitnessedDegree, want.Class, want.Degree, want.WitnessedDegree, names, got.Reasons, want.Reasons)
				break
			}
		}
		return kept
	}
	corpus := 0
	for _, path := range corpusGrammars(t) {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := parser.Parse(string(src)); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		kept := check(path, func() *ast.Grammar { g, _ := parser.Parse(string(src)); return g }, 4)
		if kept == 0 {
			t.Errorf("%s: no order keeps its leaders", path)
		}
		corpus++
	}
	generated := 0
	for i := range 1500 {
		src := growthGrammar(r, growthShapes[i%len(growthShapes)])
		generated += check(src, func() *ast.Grammar {
			g, err := parser.Parse(src)
			if err != nil {
				t.Fatalf("%v\n%s", err, src)
			}
			return g
		}, 3)
	}
	t.Logf("%d grammars of the repository, %d orders of generated ones", corpus, generated)
}

// corpusGrammars returns the paths of the grammars of testdata/grammars.
func corpusGrammars(t *testing.T) []string {
	t.Helper()
	paths, err := filepath.Glob("../../../testdata/grammars/*/*.sxir")
	if err != nil || len(paths) == 0 {
		t.Fatalf("grammars %v, error %v", paths, err)
	}
	return paths
}
