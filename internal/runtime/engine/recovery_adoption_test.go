//go:build !sxir_budget_controls_reference

package engine_test

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
)

// The tests of what the recovery pass of a batch parse takes from the strict memo, call by call
// (spec/runtime/parsing.md#pass-independent-rules): at each call it leaves the memo, the first-call
// records and the state of the repetitions as the pass that reads no strict entry does, and counts
// that pass's units less those of the evaluations that the strict memo replaced. A run that makes each
// replaced evaluation too, and counts it (state.Tuning.ShareMeasure), gives the units exactly.

// adoptionCase is a grammar with recovery and an input that its strict pass rejects. taken, when not
// negative, is the number of evaluations that the strict memo replaces in the parse of the input as a
// string with its values.
type adoptionCase struct {
	name, grammar, input string
	taken                int
}

// lookaheadGrammar is a grammar whose rule a calls the memoized rule k, so that an answer for a would
// hide the entry that its evaluation stores for k outside a lookahead, which the skip of item reads
// inside one and outside. The action makes every call of k value-free, so that all are of one rule.
// end is the end of the last alternative of stmt.
func lookaheadGrammar(end string) string {
	return `rule prog = (pre / item)* $$
rule pre = "@" #recover(skip=&k k ";")
rule item = stmt #recover(skip="+" &k k [^;]* ";")
rule stmt = a "!" ";" / a "?" ";" / w ` + end + `
rule a = ("+" k / "-") => 1
rule k = w "_"?
rule w = [a-z]+`
}

// walkRules returns the rules of a statement spine with a rule lone that walks the letters of a name itself, so that
// an answer for name would hide a walk that turns the repetition of w hot in the recovery pass.
// insert follows the closing parenthesis of a call.
func walkRules(insert string) string {
	return `
rule item = stmt #recover(skip=[^;]* ";")
rule stmt = call / assign / lone
rule call = name "(" expr ")"` + insert + ` ";"
rule assign = name "=" expr ";"
rule lone = w "?" ";"
rule name = w "_"?
rule w = [a-z]+
rule expr = term ("+" term)*
rule term = name / [0-9]+`
}

// keyedGrammar calls the adoptable rule k at one position with n values of the string variable that it
// reads, so that the position holds n entries of k.
func keyedGrammar(n int) string {
	var b strings.Builder
	b.WriteString("var v string\nrule main = item* $$\nrule item = (")
	for i := range n {
		if i > 0 {
			b.WriteString(" / ")
		}
		end := "!"
		if i == n-1 {
			end = ";"
		}
		fmt.Fprintf(&b, "{v := \"%d\"} k \"%s\"", i, end)
	}
	b.WriteString(") #recover(skip=[^;]* \";\")\nrule k = l [0-9] {v != \"x\"}\nrule l = [a-z]")
	return b.String()
}

// twiceGrammar calls the adoptable rule k twice at each position, and uses its value.
const twiceGrammar = `rule main = item* $$
rule item = (k "." / k ";") #recover(skip=[^;]* ";")
rule k = l [0-9]
rule l = [a-z]`

// silentCase calls k in a lookahead and then twice outside at each position. The strict memo holds
// the results of the calls outside. The recovery pass answers the first call, which is deferred, and
// the second, and at each later position the call in the lookahead, whose entry then does not answer
// the first call outside, so that it is evaluated: 2 calls of the first item and 1 of each of the two
// others and of the item in error.
var silentCase = adoptionCase{"entry of a lookahead", `rule main = item* $$
rule item = (&(k "!") k / k "." / k ";") #recover(skip=[^;]* ";") => 1
rule k = l [0-9]
rule l = [a-z]`, "a1;b2;c3;1;", 5}

// The strict pass of the statement in error of deferredCase and cycleCase stores a failure of k. The
// recovery pass takes one result for each of the four items, and one more for the deferred first call
// of the first item, unless the grammar has a left-recursion cycle, even in a rule that nothing calls,
// as here, and the call has a value.
var (
	deferredCase = adoptionCase{"deferred", twiceGrammar, "a1;b2;c3;1;", 5}
	cycleCase    = adoptionCase{"deferred, left recursion", twiceGrammar + "\nrule e = e \"+\" k / k", "a1;b2;c3;1;", 4}
)

var (
	lookaheadCase = adoptionCase{"lookahead", lookaheadGrammar(`";"`), "zz;-?;+abcdefgh%;", 0}
	walkCase      = adoptionCase{"walk", `rule prog = (item "!" / item)* $$` + walkRules(""),
		strings.Repeat("a", 24) + "=1;x=;" + strings.Repeat("b", 1000) + "?;", 0}
	streamWalkCase = adoptionCase{"walk in a stream grammar", "rule prog = block* #stream $$\nrule block = \"{\" item* \"}\"" + walkRules(""),
		"{" + strings.Repeat("a", 24) + "?;x=;" + strings.Repeat("b", 1000) + "?;}", -1}
	keyedCase = adoptionCase{"40 values of a variable", keyedGrammar(40), "a1;b2;c3;1;d4;", -1}
)

// adoptionCases are the counterexamples of the ways of sharing that take more than the recovery pass
// may, with variants whose recovery pass inserts, where more rules are adoptable.
var adoptionCases = []adoptionCase{
	lookaheadCase,
	{"lookahead, insertion", lookaheadGrammar(`";" #missing`), "zz;-?;+abcdefgh%;", -1},
	walkCase,
	{"walk, insertion", `rule prog = (item "!" / item)* $$` + walkRules(" #missing"), walkCase.input, -1},
	streamWalkCase,
	{"recovered result", `rule prog = (item ";")* $$
rule item = "(" body ")"
rule body = k #recover(skip=[^)]*)
rule k = l [0-9]
rule l = [a-z]`, "(a1);(b2);(9);(c3);", -1},
	silentCase,
	deferredCase,
	cycleCase,
	keyedCase,
}

// adoptionRun is a parse with recovery enabled: its outcome, what its recovery pass took and the state
// that the pass left.
type adoptionRun struct {
	out   passOutcome
	stats state.HandoffStats
	state string
}

func runAdoption(p *engine.Parser, e passEntry, input string, t state.Tuning) (r adoptionRun) {
	t.Handoff = &r.stats
	t.PassEnd = func(p *state.Parser, _ error) { r.state = p.PassState() } // the last pass's
	r.out = e.run(p.WithTuning(t), input, recovering...)
	return r
}

// adoptionDiffs returns the differences of the parse of the case c from what the strict memo may
// change, under the setting mut of Tuning.ShareMut, on every backend and entry point.
func adoptionDiffs(t *testing.T, c adoptionCase, mut int) (diffs []string) {
	t.Helper()
	compiled, err := compileTestSource(c.grammar, "")
	if err != nil {
		t.Fatalf("%s: %v", c.name, err)
	}
	return adoptionDiffsOf(t, compiled, c, mut, passEntries)
}

// adoptionDiffsOf is adoptionDiffs with the compiled grammar of the case and the entry points entries,
// the first of them "parse".
func adoptionDiffsOf(t *testing.T, compiled *engine.Parser, c adoptionCase, mut int, entries []passEntry) (diffs []string) {
	t.Helper()
	for _, b := range sharingBackends {
		p := compiled.OnBackend(b)
		var first *adoptionRun
		for _, e := range entries {
			diff := func(format string, args ...any) {
				diffs = append(diffs, fmt.Sprintf("%s, %v, %s: %s", c.name, b, e.name, fmt.Sprintf(format, args...)))
			}
			alone := runAdoption(p, e, c.input, state.Tuning{ShareMut: state.ShareOff})
			got := runAdoption(p, e, c.input, state.Tuning{ShareMut: mut})
			both := runAdoption(p, e, c.input, state.Tuning{ShareMut: mut, ShareMeasure: true})
			if alone.out.err == "" {
				t.Fatalf("%s, %v, %s: no recovery pass ran: %v", c.name, b, e.name, alone.out)
			}
			if !got.out.sameResult(alone.out) {
				diff("got %v, want %v", got.out, alone.out)
			}
			if both.stats.Unlike != "" {
				diff("a replaced evaluation differs from its strict entry: %s", both.stats.Unlike)
			}
			if both.out.units != alone.out.units {
				diff("%d units with the replaced evaluations, %d without strict entries", both.out.units, alone.out.units)
			}
			if got.out.units+both.stats.Replaced != both.out.units {
				diff("%d units and %d of replaced evaluations, want %d in all", got.out.units, both.stats.Replaced, both.out.units)
			}
			if got.state != alone.state {
				diff("the recovery pass leaves another state: %s", firstLineDiff(got.state, alone.state))
			}
			switch e.name {
			case "parse":
				if c.taken >= 0 && both.stats.Taken != c.taken {
					diff("the strict memo replaces %d evaluations, want %d", both.stats.Taken, c.taken)
				}
				first = &both
			case "reader", "reader at":
				if first != nil && (both.stats.Taken != first.stats.Taken || both.out.units != first.out.units) {
					diff("%d evaluations replaced, %d units, the string parse %d and %d", both.stats.Taken, both.out.units, first.stats.Taken, first.out.units)
				}
			case "stream":
				if more := streamTakesMore[c.name]; first != nil && both.stats.Taken != first.stats.Taken+more {
					diff("%d evaluations replaced, by the string parse %d; want %d more", both.stats.Taken, first.stats.Taken, more)
				}
			}
		}
	}
	return diffs
}

// firstLineDiff returns the first line in which a and b differ.
func firstLineDiff(a, b string) string {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(x), len(y)) {
		if x[i] != y[i] {
			return fmt.Sprintf("got %q, want %q", x[i], y[i])
		}
	}
	return fmt.Sprintf("%d lines, want %d", len(x), len(y))
}

// TestRecoveryAdoptionExact checks that a recovery pass that takes strict entries is the pass that
// reads none, but for the units of the evaluations it did not make.
func TestRecoveryAdoptionExact(t *testing.T) {
	t.Parallel()
	for _, c := range adoptionCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for _, d := range adoptionDiffs(t, c, 0) {
				t.Error(d)
			}
		})
	}
}

// TestRecoveryAdoptionCorpus makes the check of TestRecoveryAdoptionExact over the grammars of the
// tests of the passes, on the inputs that the strict parse rejects.
func TestRecoveryAdoptionCorpus(t *testing.T) {
	t.Parallel()
	cases := append(append(append(corpusCases(t, true), corpusCases(t, false)...), r1Cases...), r3Cases...)
	cases = append(cases, spineCase, deferCase, contextCase)
	checked := 0
	for _, c := range cases {
		compiled, err := compileTestSource(c.grammar, c.start)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for _, input := range c.inputs {
			if strict := passEntries[0].run(compiled, input, append(recovering, engine.WithoutRecovery())...); !strict.syntax {
				continue
			}
			checked++
			for _, d := range adoptionDiffsOf(t, compiled, adoptionCase{name: fmt.Sprintf("%s %.40q", c.name, input), grammar: c.grammar, input: input, taken: -1}, 0, passEntries) {
				t.Error(d)
			}
		}
	}
	if checked == 0 {
		t.Error("no input reached a recovery pass")
	}
}

// TestRecoveryAdoptionMutants checks that the cases catch a recovery pass that takes more, or less,
// than it may.
func TestRecoveryAdoptionMutants(t *testing.T) {
	t.Parallel()
	for _, m := range []struct {
		name string
		mut  int
		c    adoptionCase
	}{
		{"every rule, lookahead", state.ShareEveryRule, lookaheadCase},
		{"every rule, walk", state.ShareEveryRule, walkCase},
		{"every rule, walk in a stream grammar", state.ShareEveryRule, streamWalkCase},
		{"deferred calls always", state.ShareDeferredAlways, cycleCase},
		{"over an entry of a lookahead", state.ShareOverSilent, silentCase},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			diffs := adoptionDiffs(t, m.c, m.mut)
			if len(diffs) == 0 {
				t.Fatalf("mutant %s not caught by the case %s", m.name, m.c.name)
			}
			t.Log(diffs[0])
		})
	}
}

// TestRecoveryAdoptionLongChain checks that the recovery pass of a batch parse finds a strict entry
// however many entries the position holds: with 40 values of a variable at each position, it takes
// more than a lookup that ends after 32 entries, as that of a Document does (ShareScanBound), and
// counts fewer units. TestRecoveryAdoptionExact compares the readers with the string on the same case.
func TestRecoveryAdoptionLongChain(t *testing.T) {
	t.Parallel()
	compiled, err := compileTestSource(keyedCase.grammar, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range sharingBackends {
		p := compiled.OnBackend(b)
		for _, e := range passEntries {
			got := runAdoption(p, e, keyedCase.input, state.Tuning{ShareMeasure: true})
			cut := runAdoption(p, e, keyedCase.input, state.Tuning{ShareMeasure: true, ShareMut: state.ShareScanBound})
			// Each of the items at 3 and 6 takes the 40 results of its position.
			if got.stats.Taken < 80 {
				t.Errorf("%v, %s: %d evaluations replaced, want at least 80", b, e.name, got.stats.Taken)
			}
			if cut.stats.Taken >= got.stats.Taken || cut.stats.Replaced >= got.stats.Replaced {
				t.Errorf("%v, %s: the mutant replaces %d evaluations of %d units, no fewer than %d of %d", b, e.name, cut.stats.Taken, cut.stats.Replaced, got.stats.Taken, got.stats.Replaced)
			}
		}
	}
}
