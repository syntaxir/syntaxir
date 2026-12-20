//go:build sxir_long

package complexity_test

import (
	"context"
	"math/rand/v2"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/internal/testing/starttest"
)

// seedGenTokens are the terminals of the generated grammars.
var seedGenTokens = []string{"x", "y", "z", "b", "c"}

// seedGenGrammar returns a grammar of the shape that the comparison with the seeds of another
// leader decides: S = U / S "t" / R, whose unit U holds a call of S that is not a left call, with
// R as the last alternative of S, and R = its seeds, R "t" and S (or S "t"), in a random order.
// The seeds are literals, sequences, lookaheads followed by text, parts that can match without
// consuming input, choices and cuts.
func seedGenGrammar(r *rand.Rand) string {
	t := func() string { return `"` + seedGenTokens[r.IntN(len(seedGenTokens))] + `"` }
	var unit string
	switch r.IntN(7) {
	case 0:
		unit = t() + " S " + t()
	case 1:
		unit = `"(" S #cut ")"`
	case 2:
		unit = `"(" &S S ")"`
	case 3:
		unit = t() + " S"
	case 4:
		unit = t() + " " + t() + " S " + t()
	case 5:
		unit = t() + " S " + t() + " " + t()
	default:
		unit = t() + " (S " + t() + " / " + t() + ")"
	}
	seed := func() string {
		switch r.IntN(14) {
		case 0, 1:
			return t()
		case 2:
			return t() + " " + t()
		case 3:
			return "&" + t() + " " + t()
		case 4:
			return "!" + t() + " " + t()
		case 5:
			return t() + "?"
		case 6:
			return t() + "*"
		case 7:
			return `""`
		case 8:
			return t() + " #cut " + t()
		case 9:
			return "(" + t() + " / " + t() + ")"
		case 10:
			return "&" + t() + " " + t() + "?"
		case 11:
			return "!" + t() + " " + t() + "*"
		case 12:
			return t() + "? " + t()
		default:
			return t() + " " + t() + "?"
		}
	}
	alts := []string{"R " + t()}
	if r.IntN(2) == 0 {
		alts = append(alts, "S")
	} else {
		alts = append(alts, "S "+t())
	}
	for range 1 + r.IntN(3) {
		alts = append(alts, seed())
	}
	r.Shuffle(len(alts), func(i, j int) { alts[i], alts[j] = alts[j], alts[i] })
	return "@start\nrule main = S $$\nrule S = " + unit + " / S " + t() + " / R\nrule R = " + strings.Join(alts, " / ") + "\n"
}

// seedGenInputs returns the inputs measured for each grammar: runs of each terminal, nestings in
// parentheses, and runs and repetitions of pairs of terminals.
func seedGenInputs() []func(n int) string {
	rep := strings.Repeat
	var in []func(n int) string
	for _, a := range seedGenTokens {
		in = append(in,
			func(n int) string { return rep(a, n) },
			func(n int) string { return rep("(", n) + a + rep(")", n) },
			func(n int) string { return rep("(", n) + a })
		for _, b := range seedGenTokens {
			if a != b {
				in = append(in,
					func(n int) string { return rep(a, n) + rep(b, n) },
					func(n int) string { return rep(a+b, n/2) })
			}
		}
	}
	return in
}

// TestReentrySeedGenerated generates grammars of the shape of TestReentryOtherLeaderSeeds and
// measures every one that the classifier classifies linear only with otherLeaderSeeds on: its
// cost is linear in each input of seedGenInputs on every backend. It requires hundreds of such
// grammars, so that the comparison with the seeds is exercised.
func TestReentrySeedGenerated(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build has no compute limit")
	}
	const grammars, wantDepending = 4000, 200
	r := rand.New(rand.NewPCG(20261221, 1))
	classify := func(src string, on bool) complexity.ComplexityClass {
		defer complexity.SetOtherLeaderSeeds(on)()
		g, err := enginetest.ParseGrammar(src)
		if err != nil {
			t.Fatalf("%v\n%s", err, src)
		}
		c, err := complexity.ClassifyComplexity(context.Background(), starttest.MarkAll(g), "main")
		if err != nil {
			t.Fatalf("%v\n%s", err, src)
		}
		return c.Class
	}
	seen := map[string]bool{}
	linear, depending := 0, 0
	for range grammars {
		src := seedGenGrammar(r)
		if seen[src] {
			continue
		}
		seen[src] = true
		if classify(src, true) != complexity.ClassLinear {
			continue
		}
		linear++
		if classify(src, false) == complexity.ClassLinear {
			continue
		}
		depending++
		g, err := enginetest.ParseGrammar(src)
		if err != nil {
			t.Fatal(err)
		}
		p, err := enginetest.Compile(starttest.MarkAll(g), "main")
		if err != nil {
			t.Fatalf("%v\n%s", err, src)
		}
		for i, in := range seedGenInputs() {
			for _, b := range complexitytest.Backends {
				s := complexitytest.Series{Sizes: []int{100, 200, 400}}
				for _, n := range s.Sizes {
					cost, err := complexitytest.StepsLenient(p, in(n), b, complexitytest.Cap)
					if err != nil {
						t.Fatalf("%s: input %d: %v\n%s", complexitytest.BackendName(b), i, err, src)
					}
					s.Costs = append(s.Costs, cost)
				}
				if got := complexitytest.Classify(s); got != complexitytest.Linear {
					t.Errorf("%s: input %d (%q...): costs %v (slopes %.2f) measured %v\n%s",
						complexitytest.BackendName(b), i, in(4), s.Costs, s.Slopes(), got, src)
				}
			}
		}
	}
	t.Logf("%d distinct grammars, %d linear, %d linear only with the comparison with the seeds", len(seen), linear, depending)
	if depending < wantDepending {
		t.Errorf("%d grammars depend on the comparison with the seeds, want at least %d", depending, wantDepending)
	}
}
