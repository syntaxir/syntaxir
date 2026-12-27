package complexitytest

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"sync"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/internal/testing/starttest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// The slope gate holds the classifier to what it says against measured cost. It writes random
// grammars from fixed seeds, classifies each and measures it on every backend on inputs made of
// repeated fragments. A grammar of the class Linear whose cost grows faster than the input fails the
// gate, and so does a polynomial one that grows clearly faster than its degree, or that has reasons
// for the class unknown, which leave its cost open. The default tier runs a few seeds and those of
// slopeCaught; the tag sxir_long runs many more. The gate holds the classifier only where its
// grammars reach: some checks (the cut of a choice in what an expression surely consumes, counted
// rules off every cycle, the repetition depth of nesting) are held by the class tests and controls
// instead.

const (
	slopeSize   = 150 // the first of the doubling sizes of an input
	slopeCap    = 40_000_000
	slopeMargin = 0.45 // what a slope can pass the degree by at these sizes
)

var (
	slopeLiterals = []string{`"a"`, `"a"`, `"b"`, `"c"`, `" "`, `"ab"`, `"aa"`, `"ba"`, `"a"i`}
	slopeClasses  = []string{`[a]`, `[ab]`, `[^a]`, `[a-c]`, `[ ]`, `[^ ]`, `[b]`, `[ac]`}
	slopeInputs   = []string{"a", "b", "c", " ", "ab", "aa", "aab", "a ", "ab ", "abc", "ba", "ca", "a b", "cab"}
)

// slopeGrammar writes one random grammar.
type slopeGrammar struct {
	r     *rand.Rand
	rules []string
}

func (g *slopeGrammar) actionExpr() string {
	switch g.r.IntN(15) {
	case 0, 1, 2, 3, 4:
		return slopeLiterals[g.r.IntN(len(slopeLiterals))]
	case 5, 6, 7, 8:
		return slopeClasses[g.r.IntN(len(slopeClasses))]
	case 9:
		return "."
	}
	return g.rules[g.r.IntN(len(g.rules))]
}

func (g *slopeGrammar) expr(depth int) string {
	if depth <= 0 {
		return g.actionExpr()
	}
	sub := func() string { return g.expr(depth - 1) }
	list := func(sep string) string {
		parts := []string{sub(), sub()}
		if g.r.IntN(2) == 0 {
			parts = append(parts, sub())
		}
		return "(" + strings.Join(parts, sep) + ")"
	}
	switch n := g.r.IntN(30); {
	case n < 4:
		return g.actionExpr()
	case n < 10:
		return list(" ")
	case n < 15:
		return list(" / ")
	case n < 18:
		return "(" + sub() + ")*"
	case n < 20:
		return "(" + sub() + ")+"
	case n < 22:
		return "(" + sub() + ")?"
	case n < 24:
		return "!(" + sub() + ")"
	case n < 25:
		return "&(" + sub() + ")"
	case n < 26:
		return "(" + sub() + " #recover(skip=" + g.actionExpr() + "+))"
	case n < 27:
		return "$$"
	case n < 28:
		return "((" + sub() + ") #repeat(," + strconv.Itoa(1+g.r.IntN(3)) + "))"
	}
	return "(" + sub() + " #cut " + sub() + " / " + sub() + ")"
}

// leftRecursive writes a body that calls rule before it consumes input.
func (g *slopeGrammar) leftRecursive(rule string, depth int) string {
	sub := func() string { return g.expr(depth) }
	switch g.r.IntN(4) {
	case 0:
		return rule + " " + sub() + " / " + sub()
	case 1:
		return "(" + sub() + ")? (" + rule + " / " + sub() + ") " + sub()
	case 2:
		return "!(" + sub() + ") " + rule + " " + sub() + " / " + sub()
	}
	return "(" + rule + " " + sub() + " / " + sub() + ")*"
}

// oneOf picks one of the choices.
func (g *slopeGrammar) oneOf(choices ...string) string { return choices[g.r.IntN(len(choices))] }

// template writes a left-recursive rule around a scan that can fail late, the shape in which a call
// is a left call on one path and an ordinary call on another. Random grammars reach it too rarely
// to find a false class in a few seeds.
func (g *slopeGrammar) template() string {
	g.rules = []string{"r", "w"}
	lead := g.oneOf(`[ab]?`, `"a"?`, `[a]*`, `"ab"?`, `("a" #cut "b")?`, `!"q"`, `&[ab]`, `("q" #recover(skip=[ab]+))?`, `(!"a" "b")?`)
	other := g.oneOf(`[a-c]`, `[ab]`, `"a"`, `.`, `"b"`, `w`)
	scan := g.oneOf(`w`, `w [ ]`, `w [ ] [b]`, `w "q"`, `&w`, `!w`, `(w #recover(skip=[ab]+))`, `(w "q" / "a")`, `(w #cut "q" / "b")`)
	end := g.oneOf(`[^a]*`, `[ab]*`, `"a"*`, `[^ ]*`, `[ab]+`, `(. .)*`)
	stop := g.oneOf(`$$`, `"q"`, `[ ]`, `"c"`, `!.`, ``)
	var body, calls string
	switch g.r.IntN(7) {
	case 0:
		body = fmt.Sprintf("%s (r / %s) (%s)", lead, other, scan)
	case 1:
		body = fmt.Sprintf("(%s (r / %s) (%s))*", lead, other, scan)
	case 2:
		body = fmt.Sprintf("%s r %s / %s", lead, scan, other)
	case 3:
		body = fmt.Sprintf("(r %s %s / %s)*", g.oneOf(`[ab]`, `"a"`, `.`), scan, other)
	case 4:
		body = fmt.Sprintf("%s (r %s / %s) / %s", lead, scan, other, g.expr(1))
	default:
		// The alternative that begins with the call of r is behind one or two calls, and what can
		// match nothing before it is in a rule of its own or not.
		if g.r.IntN(2) == 0 {
			calls = fmt.Sprintf("rule p = %s\n", lead)
			lead = "p"
		}
		if g.r.IntN(2) == 0 {
			calls += fmt.Sprintf("rule f = r / %s\n", other)
		} else {
			calls += fmt.Sprintf("rule f = g / %s\nrule g = r\n", other)
		}
		body = fmt.Sprintf("%s f (%s)", lead, scan)
		if g.r.IntN(3) == 0 {
			body = fmt.Sprintf("(%s)*", body)
		}
	}
	rules := fmt.Sprintf("rule r = %s\n%s", body, calls)
	if calls != "" && g.r.IntN(3) == 0 {
		// The leader of the cycle is the rule declared first on it.
		rules = calls + fmt.Sprintf("rule r = %s\n", body)
	}
	return fmt.Sprintf("rule main = %s\n%srule w = %s %s\n", g.oneOf(`r $$`, `r* $$`, `(r / "a")* $$`), rules, end, stop)
}

func (g *slopeGrammar) source() string {
	if g.r.IntN(3) == 0 {
		return g.template()
	}
	g.rules = nil
	count := 2 + g.r.IntN(4)
	for i := range count {
		g.rules = append(g.rules, "r"+strconv.Itoa(i))
	}
	var b strings.Builder
	if g.r.IntN(2) == 0 {
		fmt.Fprintf(&b, "rule main = (%s)* $$\n", g.expr(3))
	} else {
		fmt.Fprintf(&b, "rule main = %s $$\n", g.expr(3))
	}
	for i, r := range g.rules {
		switch {
		case i == count-1 && g.r.IntN(5) == 0:
			fmt.Fprintf(&b, "rule %s = #operators {\n  skip %s\n  operand %s\n  level add { infix left %s }\n  level neg { prefix %s }\n}\n",
				r, g.expr(1), g.expr(1), slopeLiterals[g.r.IntN(len(slopeLiterals))], slopeLiterals[g.r.IntN(len(slopeLiterals))])
		case g.r.IntN(4) == 0:
			fmt.Fprintf(&b, "rule %s = %s\n", r, g.leftRecursive(r, 1+g.r.IntN(2)))
		default:
			fmt.Fprintf(&b, "rule %s = %s\n", r, g.expr(2+g.r.IntN(2)))
		}
	}
	return b.String()
}

// spent returns the cost of a parse without a memory limit, its Compute. It reports a parse that used
// up slopeCap as capped.
func spent(p *engine.Parser, input string, b engine.Backend) (cost uint64, capped bool) {
	_, err := p.Parse(input, engine.WithBackend(b), engine.WithLimits(sxirruntime.Limits{Compute: slopeCap, Memory: sxirruntime.Unlimited}),
		engine.WithTrace(func(e engine.TraceEvent) {
			if c := state.TraceParser(e).Control; c != nil {
				cost = c.Used
			}
		}))
	var le *sxirruntime.LimitError
	return cost, errors.As(err, &le)
}

// slopeHit measures one input on one backend at four doubling sizes and describes a slope above
// limit that holds at each of them, or returns "".
func slopeHit(p *engine.Parser, build func(int) string, b engine.Backend, limit float64) string {
	var costs [4]uint64
	for i := range costs {
		c, capped := spent(p, build(slopeSize<<i), b)
		if capped {
			// The cap stops the parse, so all that is known is that the cost is at least c.
			if i == 0 || math.Log2(float64(c)/float64(costs[i-1])) <= limit {
				return ""
			}
			return fmt.Sprintf("%s reaches the cap at size %d, costs %v", BackendName(b), slopeSize<<i, costs[:i])
		}
		if i == 0 && c < 3000 {
			return ""
		}
		costs[i] = c
		if i > 0 {
			if s := math.Log2(float64(c) / float64(costs[i-1])); i >= 2 && s <= limit || i == 1 && s <= limit-0.3 {
				return ""
			}
		}
	}
	return fmt.Sprintf("%s costs %v", BackendName(b), costs)
}

// ClassOf classifies the start rule main of a grammar source, with every rule marked as a start
// rule, as the controls and the slope gate do.
func ClassOf(src string) (*complexity.Complexity, error) {
	g, err := enginetest.ParseGrammar(src)
	if err != nil {
		return nil, err
	}
	return complexity.ClassifyComplexity(context.Background(), starttest.MarkAll(g), "main")
}

// slopeLimit returns the slope above which the class of the grammar is false, or 0 when the class
// makes no statement to hold it to.
func slopeLimit(src string) (limit float64, class *complexity.Complexity) {
	class, err := ClassOf(src)
	if err != nil {
		return 0, nil
	}
	switch class.Class {
	case ClassLinear, ClassLinearEnv:
		return 1 + slopeMargin, class
	case ClassPoly:
		return float64(class.Degree) + slopeMargin, class
	}
	return 0, class
}

// slopeOutcome is what the slope gate finds on the grammar of one seed.
type slopeOutcome struct {
	// Compiled reports whether the grammar compiled; one that does not, as an operand with a left
	// call does not, is skipped.
	Compiled bool
	// Class is the class of the grammar's start rule, or nil when it could not be classified.
	Class *complexity.Complexity
	// Held reports whether the class makes a statement that the gate holds it to.
	Held bool
	// Finding describes a false class, or is "".
	Finding string
}

// slopeCheck checks the grammar of one seed on random inputs and describes what it finds, or
// returns "".
func slopeCheck(seed uint64, inputs int) string { return slopeRun(seed, inputs).Finding }

// slopeRun checks the grammar of one seed on random inputs.
func slopeRun(seed uint64, inputs int) slopeOutcome {
	r := rand.New(rand.NewPCG(seed, 7))
	src := (&slopeGrammar{r: r}).source()
	p, err := Compile(src)
	if err != nil {
		return slopeOutcome{}
	}
	limit, class := slopeLimit(src)
	out := slopeOutcome{Compiled: true, Class: class}
	if class != nil && class.Class == ClassPoly && len(class.Reasons) > 0 {
		out.Held = true
		out.Finding = fmt.Sprintf("seed %d: polynomial of degree %d with %d reasons for the class unknown\n%s", seed, class.Degree, len(class.Reasons), src)
		return out
	}
	if limit == 0 {
		return out
	}
	out.Held = true
	for range inputs {
		frag := func(p int) string {
			if r.IntN(p) == 0 {
				return slopeInputs[r.IntN(len(slopeInputs))]
			}
			return ""
		}
		before, x, y, after := frag(2), slopeInputs[r.IntN(len(slopeInputs))], frag(2), frag(2)
		build := func(n int) string {
			return before + strings.Repeat(x, n) + strings.Repeat(y, n) + after
		}
		for _, b := range Backends {
			if hit := slopeHit(p, build, b, limit); hit != "" {
				out.Finding = fmt.Sprintf("seed %d: %v of degree %d, but %s on %q (%q)^n (%q)^n %q\n%s", seed, class.Class, class.Degree, hit, before, x, y, after, src)
				return out
			}
		}
	}
	return out
}

// SlopeInputs is the number of random inputs on which the slope gate measures each grammar.
const SlopeInputs = 8

// SlopeReport is the outcome of the slope gate over a set of seeds.
type SlopeReport struct {
	// Seeds are the seeds of the grammars, in the order given.
	Seeds []uint64
	// Inputs is the number of random inputs measured per grammar.
	Inputs int
	// Compiled counts the grammars that compiled; the others are skipped.
	Compiled int
	// Classes counts the compiled grammars by the class of their start rule ("unclassified" when
	// the classifier gave none).
	Classes map[string]int
	// Checked counts the grammars whose class the gate holds to a slope: Linear, Linear with
	// environment, and polynomial; Passed those of them with no finding.
	Checked, Passed int
	// Linear counts the grammars classified Linear or Linear with environment, and LinearPassed
	// those of them with no finding.
	Linear, LinearPassed int
	// Findings describe every false class found, in the order of Seeds.
	Findings []string
}

// SlopeGate runs the slope gate on the grammars of the seeds, inputs random inputs each, on up to
// workers grammars at a time.
func SlopeGate(seeds []uint64, inputs, workers int) SlopeReport {
	outs := make([]slopeOutcome, len(seeds))
	next := make(chan int)
	var wg sync.WaitGroup
	for range max(workers, 1) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				outs[i] = slopeRun(seeds[i], inputs)
			}
		}()
	}
	for i := range seeds {
		next <- i
	}
	close(next)
	wg.Wait()
	rep := SlopeReport{Seeds: seeds, Inputs: inputs, Classes: map[string]int{}}
	for _, o := range outs {
		if !o.Compiled {
			continue
		}
		rep.Compiled++
		name := "unclassified"
		if o.Class != nil {
			name = o.Class.Class.String()
		}
		rep.Classes[name]++
		linear := o.Class != nil && (o.Class.Class == ClassLinear || o.Class.Class == ClassLinearEnv)
		if o.Held {
			rep.Checked++
		}
		if linear {
			rep.Linear++
		}
		if o.Finding != "" {
			rep.Findings = append(rep.Findings, o.Finding)
			continue
		}
		if o.Held {
			rep.Passed++
		}
		if linear {
			rep.LinearPassed++
		}
	}
	return rep
}

// SlopeSeeds returns the seeds of a slope gate over n grammars: 0 to n-1, and the seeds that once
// found a false class under a negative control, when n does not already include them.
func SlopeSeeds(n uint64) []uint64 {
	var s []uint64
	for seed := range n {
		s = append(s, seed)
	}
	for _, seed := range slopeCaught {
		if seed >= n {
			s = append(s, seed)
		}
	}
	return s
}

// slopeCaught lists seeds beyond the seeds of the default tier that found a false class under a
// negative control: 508 when the check of a unit after input in its own rule was taken out, and 609
// when a call after input no longer made its callee start growths (startsGrowth).
var slopeCaught = []uint64{508, 609}
