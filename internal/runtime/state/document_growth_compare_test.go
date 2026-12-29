package state_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

var engineBackends = []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative}

// documentFirstUnits returns the units of the first parse of a Document of text and of a parse of text
// from scratch, on backend b with the tuning tune and at most missing inserted tokens.
func documentFirstUnits(t *testing.T, src, text string, b engine.Backend, tune state.Tuning, missing int) (doc, fresh uint64) {
	t.Helper()
	prog := enginetest.MustCompile(t, src)
	d, err := prog.NewDocumentWith("main", text, engine.ParseOptions{Backend: b, Tune: tune, MissingTokens: missing})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.ParseWith(engine.ParseOptions{Backend: b, Tune: tune, MissingTokens: missing, ComputeReport: &doc}); err != nil {
		t.Fatalf("Document: %v", err)
	}
	if _, err := prog.ParseWith("", text, engine.ParseOptions{Backend: b, Tune: tune, MissingTokens: missing, ComputeReport: &fresh}); err != nil {
		t.Fatalf("from scratch: %v", err)
	}
	return doc, fresh
}

// TestDocumentGrowthComparesByValue checks that the first Document parse of the witnesses
// (codegentest.GrowthCompareWitnesses) counts at most
// the units of a parse from scratch on every engine backend, the same on each, and that the touches of
// the ranges a reuse compared count no units: the parse without them counts the same. The controls compare
// growing results or outcomes with their ranges again and count more than the parse from scratch on the
// witness that shows each. The witness m2 shows the outcomes only where a result computed inside a lookahead
// does not answer the calls outside it, as in a parse with missing-token insertion.
func TestDocumentGrowthComparesByValue(t *testing.T) {
	t.Parallel()
	for _, w := range codegentest.GrowthCompareWitnesses {
		t.Run(w.Name, func(t *testing.T) {
			t.Parallel()
			var first uint64
			for _, b := range engineBackends {
				doc, fresh := documentFirstUnits(t, w.Grammar, w.Text, b, state.Tuning{}, 0)
				if doc > fresh {
					t.Errorf("%s: the Document counted %d units, from scratch %d", b, doc, fresh)
				}
				if first == 0 {
					first = doc
				} else if doc != first {
					t.Errorf("%s: %d units, %s counted %d", b, doc, engineBackends[0], first)
				}
				if untouched, _ := documentFirstUnits(t, w.Grammar, w.Text, b, state.Tuning{MemoMut: state.CtxNoCompareTouch}, 0); untouched != doc {
					t.Errorf("%s: %d units without the touches of compared ranges, %d with them", b, untouched, doc)
				}
			}
		})
	}
	for _, c := range []struct {
		name, witness string
		mutation      int
		missing       int
	}{
		{"growing results with ranges", "m1", state.CtxSeedRanges, 0},
		{"outcomes with ranges", "m3", state.CtxOutcomeRanges, 0},
		{"outcomes with ranges and missing tokens", "m2", state.CtxOutcomeRanges, 1},
	} {
		t.Run("control comparing "+c.name, func(t *testing.T) {
			t.Parallel()
			for _, w := range codegentest.GrowthCompareWitnesses {
				if w.Name != c.witness {
					continue
				}
				grammar := w.Grammar
				if c.missing > 0 {
					grammar = codegentest.WithMissingTokens(grammar)
					if doc, fresh := documentFirstUnits(t, grammar, w.Text, engine.Closure, state.Tuning{}, c.missing); doc > fresh {
						t.Errorf("without the mutation the Document counted %d units, from scratch %d", doc, fresh)
					}
				}
				if doc, fresh := documentFirstUnits(t, grammar, w.Text, engine.Closure, state.Tuning{MemoMut: c.mutation}, c.missing); doc <= fresh {
					t.Errorf("the Document counted %d units, from scratch %d: the mutation changed nothing", doc, fresh)
				}
			}
		})
	}
}

// growthCompareItem returns a random item of a rule of a grammar with nr rules.
func growthCompareItem(r *rand.Rand, nr, depth int, reps bool) string {
	k := r.IntN(10)
	switch {
	case k < 3:
		return fmt.Sprintf("%q", string("abc"[r.IntN(3)]))
	case k < 7:
		return fmt.Sprintf("R%d", r.IntN(nr))
	case k < 8 && depth < 2:
		return "&" + growthCompareItem(r, nr, depth+1, reps)
	case k < 9 && depth < 2:
		return "!" + growthCompareItem(r, nr, depth+1, reps)
	case reps && depth < 2:
		return "(" + growthCompareItem(r, nr, depth+1, reps) + ")" + string("*+?"[r.IntN(3)])
	default:
		return fmt.Sprintf("R%d", r.IntN(nr))
	}
}

// growthCompareGrammar returns a random grammar of two to four rules over the letters a, b and c, each
// with a last alternative of one letter. Most have cycles of left recursion, many with lookaheads.
func growthCompareGrammar(r *rand.Rand, reps bool) string {
	nr := 2 + r.IntN(3)
	var b strings.Builder
	b.WriteString("@start\nrule main = R0 !.\n")
	for i := range nr {
		var alts []string
		for range 1 + r.IntN(3) {
			var items []string
			for range 1 + r.IntN(3) {
				items = append(items, growthCompareItem(r, nr, 0, reps))
			}
			alts = append(alts, strings.Join(items, " "))
		}
		alts = append(alts, fmt.Sprintf("%q", string("abc"[r.IntN(3)])))
		fmt.Fprintf(&b, "rule R%d = %s\n", i, strings.Join(alts, " / "))
	}
	return b.String()
}

func growthCompareText(r *rand.Rand, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = "abc"[r.IntN(3)]
	}
	return string(b)
}

// growthCompareLimits keep the parses of random grammars short.
var growthCompareLimits = sxirruntime.Limits{Compute: 1 << 22, Memory: sxirruntime.Unlimited, Depth: 1 << 12}

// growthCompareSearch parses Documents of random grammars, from seed on, over a few random edits on
// backend b with the tuning tune, and returns the first parse that counts more units than a parse of its
// text from scratch or returns another result, or "".
func growthCompareSearch(t *testing.T, seed uint64, grammars int, b engine.Backend, tune state.Tuning) string {
	t.Helper()
	r := rand.New(rand.NewPCG(seed, 0))
	for range grammars {
		src := growthCompareGrammar(r, r.IntN(2) == 0)
		g, err := enginetest.Parse(src)
		if err != nil {
			continue
		}
		prog, err := entry.Compile(g, entry.Options{})
		if err != nil {
			continue
		}
		for range 4 {
			o := engine.ParseOptions{Backend: b, Tune: tune, Limits: growthCompareLimits}
			d, err := prog.NewDocumentWith("main", growthCompareText(r, r.IntN(14)), o)
			if err != nil {
				continue
			}
			log := []string{fmt.Sprintf("text %q", d.Text())}
			for range 4 {
				var u, u0 uint64
				o.ComputeReport = &u
				got, err := d.ParseWith(o)
				o.ComputeReport = &u0
				want, wantErr := prog.ParseWith("", d.Text(), o)
				a, w := codegentest.ResultJSON(got, err), codegentest.ResultJSON(want, wantErr)
				if !endedByResourceLimit(a, w) {
					if a != w {
						return fmt.Sprintf("%s\n%s\nDocument %s\nfrom scratch %s", src, strings.Join(log, "\n"), a, w)
					}
					if u > u0 {
						return fmt.Sprintf("%s\n%s\nDocument %d units, from scratch %d", src, strings.Join(log, "\n"), u, u0)
					}
				}
				cur := d.Text()
				start := r.IntN(len(cur) + 1)
				end := start + min(r.IntN(len(cur)-start+1), 3)
				text := growthCompareText(r, r.IntN(3))
				if err := d.Edit(start, end, text); err != nil {
					t.Fatal(err)
				}
				log = append(log, fmt.Sprintf("edit %d %d %q -> %q", start, end, text, d.Text()))
			}
		}
	}
	return ""
}

// TestDocumentGrowthCompareRandom checks Documents of random grammars with cycles of left recursion and
// lookaheads over random edits on every engine backend: each parse returns the result of a parse of its
// text from scratch and counts at most its units. The long tier searches more grammars
// (TestDocumentGrowthCompareRandomLong).
func TestDocumentGrowthCompareRandom(t *testing.T) {
	t.Parallel()
	for _, b := range engineBackends {
		t.Run(b.String(), func(t *testing.T) {
			t.Parallel()
			if d := growthCompareSearch(t, 1, 300, b, state.Tuning{}); d != "" {
				t.Error(d)
			}
		})
	}
}

// growthCompareMutantSearch parses Documents of the random grammars of growthCompareSearch with
// missing-token insertion (codegentest.WithMissingTokens), with the mutation and without it, and returns
// the first parse that counts more units with it, or "".
func growthCompareMutantSearch(t *testing.T, seed uint64, grammars int, mutation int) string {
	t.Helper()
	r := rand.New(rand.NewPCG(seed, 0))
	for range grammars {
		src := codegentest.WithMissingTokens(growthCompareGrammar(r, r.IntN(2) == 0))
		g, err := enginetest.Parse(src)
		if err != nil {
			continue
		}
		prog, err := entry.Compile(g, entry.Options{})
		if err != nil {
			continue
		}
		for range 4 {
			text := growthCompareText(r, r.IntN(14))
			var units [2]uint64
			var results [2]string
			for i, m := range []int{0, mutation} {
				o := engine.ParseOptions{Backend: engine.Closure, Tune: state.Tuning{MemoMut: m}, Limits: growthCompareLimits, MissingTokens: 1}
				d, err := prog.NewDocumentWith("main", text, o)
				if err != nil {
					t.Fatal(err)
				}
				o.ComputeReport = &units[i]
				results[i] = codegentest.ResultJSON(d.ParseWith(o))
			}
			if endedByResourceLimit(results[0], results[1]) {
				continue
			}
			if results[0] != results[1] {
				t.Fatalf("%s\ntext %q\nwithout the mutation %s\nwith it %s", src, text, results[0], results[1])
			}
			if units[1] > units[0] {
				return fmt.Sprintf("%s\ntext %q\n%d units, without the mutation %d", src, text, units[1], units[0])
			}
		}
	}
	return ""
}

// TestDocumentGrowthCompareRandomControls checks that the search of TestDocumentGrowthCompareRandom
// detects each part of the comparison by value that changes what a Document reuses: with the part
// broken, some Document parse counts more units than the parse from scratch or returns another result.
// The random grammars seldom show the outcomes where every result of a lookahead answers the calls outside
// it, so their control searches parses with missing-token insertion, for more units than without the mutation.
// The hull of the examined ranges of equal growing results and the touch of compared ranges change
// only the ranges that the memo records, which the document package checks against a reference.
func TestDocumentGrowthCompareRandomControls(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		mutation int
	}{
		{"growing results with ranges", state.CtxSeedRanges},
		{"outcomes with ranges", state.CtxOutcomeRanges},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			search := func() string {
				return growthCompareSearch(t, 1, 300, engine.Closure, state.Tuning{MemoMut: c.mutation})
			}
			if c.mutation == state.CtxOutcomeRanges {
				search = func() string { return growthCompareMutantSearch(t, 1, 300, c.mutation) }
			}
			if d := search(); d == "" {
				t.Error("no difference: the mutation changed nothing")
			} else {
				t.Logf("detected:\n%s", d)
			}
		})
	}
}
