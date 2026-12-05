package bench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
)

// promiseExport is the content of promise.json, the measured part of the promise section of the
// performance board: how the classifier's classes hold up against measured compute units, on the
// complexity controls and on the random grammars of the slope gate. The board's generator reads it
// with the classification table and the proof status of the specification at the same commit.
type promiseExport struct {
	Schema   int              `json:"schema"`
	Controls []promiseControl `json:"controls"`
	Random   promiseRandom    `json:"randomGrammars"`
}

// promiseControl is one complexity control: a grammar family whose growth order is known.
type promiseControl struct {
	Name   string `json:"name"`
	Family string `json:"family"`
	Source string `json:"source"`
	// Class is what the classifier says of the start rule at this commit, and Degree its degree for
	// a polynomial class.
	Class  string `json:"class"`
	Degree int    `json:"degree,omitempty"`
	// Expected is the growth order that the control is built to have.
	Expected string `json:"expected"`
	// Positive marks a linear control that guards against growth reported where there is none.
	Positive bool `json:"positive,omitempty"`
	// CapAllowed marks an exponential control whose largest input may reach the cap.
	CapAllowed bool   `json:"capAllowed,omitempty"`
	Cap        uint64 `json:"cap"`
	// InputBytes are the lengths in bytes of the inputs of the sizes n, 2n, 4n.
	InputBytes []int            `json:"inputBytes"`
	Backends   []promiseBackend `json:"backends"`
}

// promiseBackend is the series of one control on one backend.
type promiseBackend struct {
	Backend string `json:"backend"`
	// Sizes are the input sizes n, 2n, 4n of the control, and Units the exact compute units of each
	// parse: the smallest compute limit under which it finishes, searched to the unit. Capped marks a
	// parse that the cap stopped, whose units are the cap, a lower bound.
	Sizes  []int     `json:"sizes"`
	Units  []uint64  `json:"units"`
	Capped []bool    `json:"capped"`
	Slopes []float64 `json:"slopes"`
	// Measured is the growth order of the series by the bands of the complexity tests.
	Measured string `json:"measured"`
}

// promiseRandom is the slope gate over random grammars.
type promiseRandom struct {
	// Seeds is the number of grammars: seeds 0 to SXIR_PROMISE_GRAMMARS-1 and the seeds that once
	// caught a false class; Inputs the random inputs measured per grammar.
	Seeds int `json:"seeds"`
	// Generated is SXIR_PROMISE_GRAMMARS, the count of the seeds from 0.
	Generated    uint64         `json:"generated"`
	Inputs       int            `json:"inputs"`
	Compiled     int            `json:"compiled"`
	Classes      map[string]int `json:"classes"`
	Checked      int            `json:"checked"`
	Passed       int            `json:"passed"`
	Linear       int            `json:"linear"`
	LinearPassed int            `json:"linearPassed"`
	Findings     []string       `json:"findings"`
}

// TestExportPromise writes promise.json into the directory SXIR_PROMISE_OUT for the performance
// board, measuring the exact compute units of every complexity control at its full sizes on every
// backend (complexitytest.ExactSteps, not the bisection of the tests, which stops within 0.4%), and
// the slope gate on SXIR_PROMISE_GRAMMARS random grammars (default 5000, those of the long tier). A
// control that misses its order or a false class found is published as measured, not failed here:
// the tests of complexitytest hold them.
func TestExportPromise(t *testing.T) {
	out := os.Getenv("SXIR_PROMISE_OUT")
	if out == "" {
		t.Skip("set SXIR_PROMISE_OUT to the directory of promise.json")
	}
	if !state.BudgetControlsEnabled {
		t.Fatal("compute units are unavailable in the reference build")
	}
	grammars := uint64(5000)
	if s := os.Getenv("SXIR_PROMISE_GRAMMARS"); s != "" {
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil || n == 0 {
			t.Fatalf("SXIR_PROMISE_GRAMMARS=%q: want a positive count", s)
		}
		grammars = n
	}
	exp := promiseExport{Schema: 1, Controls: []promiseControl{}}
	start := time.Now()
	for _, c := range complexitytest.Controls() {
		class, err := complexitytest.ClassOf(c.Source)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		p, err := complexitytest.Compile(c.Source)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		pc := promiseControl{Name: c.Name, Family: c.Family, Source: c.Source, Class: class.Class.String(),
			Expected: c.Order.String(), Positive: c.Positive, CapAllowed: c.Capped, Cap: complexitytest.Cap}
		if class.Class == complexitytest.ClassPoly {
			pc.Degree = class.Degree
		}
		for _, n := range c.Sizes {
			pc.InputBytes = append(pc.InputBytes, len(c.Input(n)))
		}
		for _, b := range complexitytest.Backends {
			s := complexitytest.Series{Sizes: c.Sizes}
			for _, n := range c.Sizes {
				cost, err := complexitytest.ExactSteps(p, c.Input(n), b, complexitytest.Cap)
				if err != nil {
					t.Fatalf("%s on %s at %d: %v", c.Name, complexitytest.BackendName(b), n, err)
				}
				s.Costs = append(s.Costs, cost)
			}
			pb := promiseBackend{Backend: complexitytest.BackendName(b), Sizes: s.Sizes, Slopes: s.Slopes(),
				Measured: complexitytest.Classify(s).String()}
			for _, cost := range s.Costs {
				pb.Units = append(pb.Units, cost.Steps)
				pb.Capped = append(pb.Capped, cost.Capped)
			}
			pc.Backends = append(pc.Backends, pb)
		}
		exp.Controls = append(exp.Controls, pc)
	}
	t.Logf("controls measured in %v", time.Since(start).Round(time.Millisecond))
	rep := complexitytest.SlopeGate(complexitytest.SlopeSeeds(grammars), complexitytest.SlopeInputs, runtime.GOMAXPROCS(0))
	exp.Random = promiseRandom{Seeds: len(rep.Seeds), Generated: grammars, Inputs: rep.Inputs, Compiled: rep.Compiled, Classes: rep.Classes,
		Checked: rep.Checked, Passed: rep.Passed, Linear: rep.Linear, LinearPassed: rep.LinearPassed,
		Findings: append([]string{}, rep.Findings...)}
	data, err := json.MarshalIndent(exp, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "promise.json"), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d controls, %d random grammars (%d linear, %d passed)", len(exp.Controls), exp.Random.Seeds, rep.Linear, rep.LinearPassed)
}
