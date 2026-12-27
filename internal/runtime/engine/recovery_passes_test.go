//go:build !sxir_budget_controls_reference

package engine_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/limits"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// The tests of the passes of a parse with recovery enabled (spec/runtime/parsing.md#recovery-passes)
// on the closure backend: a parse whose strict pass succeeds returns the strict parse (R1, R2), and
// a parse whose strict pass fails returns the recovering parse that the passes replace, with the
// units of both passes and, when both fail, the strict error (R3). Each check runs under the
// mutants of the driver (state.Tuning.PassMut), which it must catch.

// passOutcome is what a parse returns: its value, its error and its compute units, in total and by
// pass.
type passOutcome struct {
	node, err string
	syntax    bool // the error is a *value.SyntaxError
	recovered bool // the error is a value.SyntaxErrors, beside the value
	limit     bool // the error is the stop at the missing-token limit, which only the reference returns
	units     runtime.ComputeReport
}

func (o passOutcome) String() string {
	return fmt.Sprintf("node %s, error %q, units %d (strict %d, recovery %d)", o.node, o.err, o.units.Units, o.units.StrictUnits, o.units.RecoveryUnits)
}

// sameResult reports whether o and w return the same value and error.
func (o passOutcome) sameResult(w passOutcome) bool { return o.node == w.node && o.err == w.err }

func outcomeOf(n value.Node, err error, units runtime.ComputeReport) passOutcome {
	data, jerr := json.Marshal(n)
	if jerr != nil {
		panic(jerr)
	}
	o := passOutcome{node: string(data), units: units}
	if err != nil {
		o.err = err.Error()
		var se *value.SyntaxError
		var limit *state.MissingLimitStop
		o.recovered = isSyntaxErrors(err)
		o.syntax = errors.As(err, &se) && !o.recovered
		o.limit = errors.As(err, &limit)
	}
	return o
}

func isSyntaxErrors(err error) bool {
	var errs value.SyntaxErrors
	return errors.As(err, &errs)
}

// passEntry is an entry point of a batch parse that runs the passes.
type passEntry struct {
	name string
	run  func(p *engine.Parser, input string, opts ...engine.ParseOption) passOutcome
}

func withUnits(units *runtime.ComputeReport, opts []engine.ParseOption) []engine.ParseOption {
	return append(append([]engine.ParseOption(nil), opts...), engine.Use(runtime.WithComputeReport(units)))
}

var passEntries = []passEntry{
	{"parse", func(p *engine.Parser, input string, opts ...engine.ParseOption) passOutcome {
		var u runtime.ComputeReport
		n, err := p.Parse(input, withUnits(&u, opts)...)
		return outcomeOf(n, err, u)
	}},
	{"recognize", func(p *engine.Parser, input string, opts ...engine.ParseOption) passOutcome {
		var u runtime.ComputeReport
		err := p.Recognize(input, withUnits(&u, opts)...)
		return outcomeOf(value.Node{}, err, u)
	}},
	{"reader", func(p *engine.Parser, input string, opts ...engine.ParseOption) passOutcome {
		var u runtime.ComputeReport
		n, err := p.ParseReader(&smallReads{s: input}, withUnits(&u, opts)...)
		return outcomeOf(n, err, u)
	}},
	{"reader at", func(p *engine.Parser, input string, opts ...engine.ParseOption) passOutcome {
		var u runtime.ComputeReport
		n, err := p.ParseReaderAt(strings.NewReader(input), int64(len(input)), withUnits(&u, opts)...)
		return outcomeOf(n, err, u)
	}},
	{"prefix", func(p *engine.Parser, input string, opts ...engine.ParseOption) passOutcome {
		var u runtime.ComputeReport
		r, err := p.ParsePrefix(p.Start(), input, withUnits(&u, opts)...)
		o := outcomeOf(r.Node, err, u)
		o.node += fmt.Sprintf(" consumed %d/%d", r.Consumed, r.ConsumedBytes)
		return o
	}},
}

// smallReads yields its string two bytes at a time.
type smallReads struct{ s string }

func (r *smallReads) Read(b []byte) (int, error) {
	if r.s == "" {
		return 0, io.EOF
	}
	n := copy(b[:min(len(b), 2)], r.s)
	r.s = r.s[n:]
	return n, nil
}

// recoveryCase is a grammar with recovery and its inputs.
type recoveryCase struct {
	name, grammar, start string
	inputs               []string
}

// recovering are the options of a parse with recovery enabled.
var recovering = []engine.ParseOption{engine.WithMissingTokens(8), engine.WithExpectations()}

// strictValidDiffs returns the differences between the parse with recovery enabled and the strict
// parse (WithoutRecovery) of the inputs that the strict parse accepts, under the setting mut of the
// driver, for each entry point: they must return the same value, no errors and the same units. It
// reports in checked how many inputs the strict parse accepted.
func strictValidDiffs(t *testing.T, c recoveryCase, mut int) (diffs []string, checked int) {
	t.Helper()
	p, err := compileTestSource(c.grammar, c.start)
	if err != nil {
		t.Fatal(err)
	}
	p = p.OnBackend(engine.Closure)
	tuned := p.WithTuning(state.Tuning{PassMut: mut})
	for _, input := range c.inputs {
		for _, e := range passEntries {
			strict := e.run(p, input, append(recovering, engine.WithoutRecovery())...)
			if strict.err != "" {
				continue
			}
			checked++
			if got := e.run(tuned, input, recovering...); got != strict {
				diffs = append(diffs, fmt.Sprintf("%s %s %q: got %v, the strict parse %v", c.name, e.name, input, got, strict))
			}
		}
	}
	return diffs, checked
}

// invalidDiffs returns the differences of the parse with recovery enabled of the inputs that the
// strict parse rejects from what the passes define, under the setting mut of the driver: the value
// and the errors of the recovering parse that the passes replace (PassRecoveryOnly), or the strict
// error when that fails with a syntax error, and the units of the strict parse plus those of the
// recovering parse, which the report splits by pass. It reports in checked how many inputs the strict parse rejected, and in both
// how many of them the recovering parse rejected too.
func invalidDiffs(t *testing.T, c recoveryCase, mut int) (diffs []string, checked, both int) {
	t.Helper()
	p, err := compileTestSource(c.grammar, c.start)
	if err != nil {
		t.Fatal(err)
	}
	p = p.OnBackend(engine.Closure)
	tuned := p.WithTuning(state.Tuning{PassMut: mut})
	alone := p.WithTuning(state.Tuning{PassMut: state.PassRecoveryOnly})
	for _, input := range c.inputs {
		for _, e := range passEntries {
			strict := e.run(p, input, append(recovering, engine.WithoutRecovery())...)
			if !strict.syntax {
				continue
			}
			checked++
			today := e.run(alone, input, recovering...)
			want := today
			// The strict pass counts what the strict parse counts, and the recovery pass what the
			// recovering parse counts, which runs as one pass of its own and reports it as strict.
			want.units = runtime.ComputeReport{Units: strict.units.Units + today.units.Units, StrictUnits: strict.units.Units, RecoveryUnits: today.units.Units}
			switch {
			case today.syntax || today.limit:
				both++
				want = passOutcome{node: strict.node, err: strict.err, syntax: true, units: want.units}
				if today.syntax {
					// The failed recovery pass builds no final error, an event of one unit.
					want.units.Units--
					want.units.RecoveryUnits--
				}
			case today.recovered:
				// The strict error leads, and the first recovered error equal to it is left out after it.
				lines := strings.Split(today.err, "\n")
				if i := slices.Index(lines, strict.err); i >= 0 {
					lines = slices.Delete(lines, i, i+1)
				}
				want.err = strings.Join(append([]string{strict.err}, lines...), "\n")
			case today.err == "":
				want.err, want.recovered = strict.err, true
			}
			if got := e.run(tuned, input, recovering...); !got.sameResult(want) || got.units != want.units {
				diffs = append(diffs, fmt.Sprintf("%s %s %q: got %v, want %v (strict %v, recovering %v)", c.name, e.name, input, got, want, strict, today))
			}
		}
	}
	return diffs, checked, both
}

// The ways in which recovery changed the outcome of a valid input (R1): leaders that insertion or the
// calls of a skip add, ordered choice taking an inserting alternative, a #recover that takes over
// from a later alternative, and a #recover in a lookahead.
var r1Cases = []recoveryCase{
	{"leaders", "rule a = s \"x\" / a \"w\" / \"a\"\n@start rule s = &\"(\" \"(\" #missing s / a", "s", []string{"axw", "ax", "a", "(ax"}},
	{"skip leaders", "rule a = s \"x\" / a \"w\" / \"a\"\n@start rule s = \"(\" #recover(skip=s \"z\") / a", "s", []string{"axw", "ax", "a"}},
	{"lookahead", `rule s = !("a" #recover(skip="b")) "b" $$`, "s", []string{"b"}},
	{"ordered choice", `rule main = ("x" ";" #missing / "x" "y") $$`, "main", []string{"xy", "x;"}},
	{"recover takes over", `rule main = (("a" ";") #recover(skip=[^;]* ";") / "b" "c" ";") $$`, "main", []string{"bc;", "a;"}},
}

// TestRecoveryPassesValidReproductions checks R1: on each of the three reproductions, the parse with
// recovery enabled returns the strict parse, which the recovering parse that the passes replace
// does not, nor a driver whose strict pass recovers or runs the insertion program.
func TestRecoveryPassesValidReproductions(t *testing.T) {
	t.Parallel()
	for _, c := range r1Cases {
		diffs, checked := strictValidDiffs(t, c, 0)
		for _, d := range diffs {
			t.Error(d)
		}
		if checked == 0 {
			t.Errorf("%s: the strict parse accepts no input", c.name)
		}
	}
	// On the first input of each reproduction, the recovering parse differs from the strict one.
	for _, c := range r1Cases {
		c.inputs = c.inputs[:1]
		if diffs, _ := strictValidDiffs(t, c, state.PassRecoveryOnly); len(diffs) == 0 {
			t.Errorf("%s: the recovering parse returns the strict parse on %q", c.name, c.inputs[0])
		}
	}
	for name, mut := range map[string]int{"leaders": state.PassStrictInsertionProgram, "recover takes over": state.PassStrictRecovers, "skip leaders": state.PassStrictPlainProgram} {
		for _, c := range r1Cases {
			if c.name == name {
				if diffs, _ := strictValidDiffs(t, c, mut); len(diffs) == 0 {
					t.Errorf("%s: mutant %d not caught", name, mut)
				}
			}
		}
	}
}

// corpusGrammars is how many grammars of testdata/grammars the corpus of the grammar of SyntaxIR
// takes, in path order; the long tier takes all of them.
var corpusGrammars = 6

// corpusCases returns the recovering grammars of testdata/recovery with the valid inputs that their
// invalid inputs were made from (valid) or with those invalid inputs, and the grammar of SyntaxIR,
// which inserts with #missing and recovers with #recover, with the grammars of the repository as its
// valid inputs and their mutations as invalid ones.
func corpusCases(t *testing.T, valid bool) []recoveryCase {
	t.Helper()
	var cases []recoveryCase
	for _, name := range []string{"json", "cel"} {
		dir := "../../../testdata/recovery"
		src, err := os.ReadFile(filepath.Join(dir, name+".sxir"))
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, name+".txt"))
		if err != nil {
			t.Fatal(err)
		}
		c := recoveryCase{name: name, grammar: string(src)}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			var in struct{ Input, Base string }
			if err := json.Unmarshal([]byte(line), &in); err != nil {
				t.Fatal(err)
			}
			if valid {
				c.inputs = append(c.inputs, in.Base)
			} else {
				c.inputs = append(c.inputs, in.Input)
			}
		}
		cases = append(cases, c)
	}
	self, err := os.ReadFile("../../../sxir.sxir")
	if err != nil {
		t.Fatal(err)
	}
	c := recoveryCase{name: "sxir", grammar: string(self)}
	files, err := filepath.Glob("../../../testdata/grammars/*/*.sxir")
	if err != nil || len(files) == 0 {
		t.Fatal("no grammars", err)
	}
	if len(files) > corpusGrammars {
		files = files[:corpusGrammars]
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if valid {
			c.inputs = append(c.inputs, text)
			continue
		}
		// Mutations: a rule without its expression, a dropped closing parenthesis and a truncation.
		if i := strings.Index(text, "= "); i >= 0 {
			c.inputs = append(c.inputs, text[:i+1]+"\n"+text[i+2:])
		}
		if i := strings.Index(text, ")"); i >= 0 {
			c.inputs = append(c.inputs, text[:i]+text[i+1:])
		}
		c.inputs = append(c.inputs, text[:len(text)/2])
	}
	return append(cases, c)
}

// TestRecoveryPassesStrictValid checks R2: on the valid inputs of the corpora and the reproductions,
// the parse with recovery enabled returns the strict parse, units included, which the recovering
// parse that the passes replace does not.
func TestRecoveryPassesStrictValid(t *testing.T) {
	t.Parallel()
	cases := append(corpusCases(t, true), r1Cases...)
	total := 0
	for _, c := range cases {
		diffs, checked := strictValidDiffs(t, c, 0)
		for _, d := range diffs {
			t.Error(d)
		}
		total += checked
		if checked == 0 {
			t.Errorf("%s: the strict parse accepts no input", c.name)
		}
	}
	t.Logf("%d valid parses", total)
	caught := 0
	for _, c := range cases {
		if diffs, _ := strictValidDiffs(t, c, state.PassRecoveryOnly); len(diffs) > 0 {
			caught++
		}
	}
	if caught == 0 {
		t.Error("the recovering parse returns the strict parse on every valid input")
	}
}

// r3Cases are invalid inputs beside the corpora: one that both passes reject, with a strict error
// that differs from the recovering one, one that only insertion accepts, one that recovers only in a
// lookahead, which keeps no error, and one that the missing-token limit stops.
var r3Cases = []recoveryCase{
	{"both fail", `rule main = ("a" ";") #recover(skip="b"+) "!" $$`, "main", []string{"bb?", "ac"}},
	{"inserts", `rule main = "x" ";" #missing "y" $$`, "main", []string{"xy", "x", "xz"}},
	{"recovers", `rule main = (("a" ";") #recover(skip=[^;]* ";"))* $$`, "main", []string{"a;b;a;", "x"}},
	{"lookahead recovers", `rule main = &("a" #recover(skip="b")) "b" $$`, "main", []string{"b"}},
	{"recovers the strict error", `rule main = ("a" ";") #recover(skip="b"+) $$`, "main", []string{"bb"}},
	{"limit", `rule main = ("x" ";" #missing)* "y" $$`, "main", []string{"xxxxxxxxxxy"}},
	{"equal insertions", "@start rule main = l $$\nrule l = \"[\" l? \"]\" #missing", "main", []string{"[[", "[[]", "[[["}},
}

// TestRecoveryPassesInvalid checks R3: on the invalid inputs, the parse with recovery enabled returns
// the value and errors of the recovering parse that the passes replace, or the strict error when
// that parse fails too, with the units of both. A driver that returns the recovery pass's error or
// drops the units of the strict pass is caught.
func TestRecoveryPassesInvalid(t *testing.T) {
	t.Parallel()
	cases := append(corpusCases(t, false), r3Cases...)
	total, totalBoth := 0, 0
	for _, c := range cases {
		diffs, checked, both := invalidDiffs(t, c, 0)
		for _, d := range diffs {
			t.Error(d)
		}
		total, totalBoth = total+checked, totalBoth+both
		if checked == 0 {
			t.Errorf("%s: the strict parse rejects no input", c.name)
		}
	}
	if totalBoth == 0 {
		t.Error("no input fails both passes")
	}
	t.Logf("%d invalid parses, %d failing both passes", total, totalBoth)
	for _, mut := range []int{state.PassRecoveryError, state.PassRecoveryUnits, state.PassRecoveryLimitError, state.PassRecoveryNoStrictDiagnostic, state.PassRecoveryErrorBuilt, state.PassRecoveryDuplicateStrict, state.PassSwapped, state.PassReportAllStrict} {
		caught := false
		for _, c := range r3Cases {
			if diffs, _, _ := invalidDiffs(t, c, mut); len(diffs) > 0 {
				caught = true
			}
		}
		if !caught {
			t.Errorf("mutant %d not caught", mut)
		}
	}
}

// starts counts the calls of the start rule at depth 1 that a parse with the options opts makes:
// one per pass.
func starts(t *testing.T, p *engine.Parser, input string, opts ...engine.ParseOption) (int, error) {
	t.Helper()
	n := 0
	_, err := p.Parse(input, append(opts, engine.WithTrace(func(e engine.TraceEvent) {
		if e.Kind == engine.TraceEnter && e.Depth == 1 {
			n++
		}
	}))...)
	return n, err
}

// TestRecoveryPassesStops checks the stops of the passes: a compute limit stops the parse in the
// pass that exceeds it, counting the units of both passes; a fatal stop of the strict pass ends the
// parse without the recovery pass; and observation sees each pass as a parse of its own.
func TestRecoveryPassesStops(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(`rule main = (("a" ";") #recover(skip=[^;]* ";"))* $$`, "main")
	if err != nil {
		t.Fatal(err)
	}
	p = p.OnBackend(engine.Closure)
	const input = "a;b;a;a;"
	var total, strict runtime.ComputeReport
	if _, err := p.Parse(input, engine.Use(runtime.WithComputeReport(&total))); !isSyntaxErrors(err) {
		t.Fatal("no recovery", err)
	}
	if _, err := p.Parse(input, engine.WithoutRecovery(), engine.Use(runtime.WithComputeReport(&strict))); err == nil || isSyntaxErrors(err) {
		t.Fatal("the strict parse", err)
	}
	if strict.Units == 0 || total.Units <= strict.Units {
		t.Fatalf("units: strict %d, total %d", strict.Units, total.Units)
	}
	for _, limit := range []uint64{strict.Units - 1, strict.Units + 1, total.Units - 1} {
		var used runtime.ComputeReport
		_, err := p.Parse(input, engine.WithLimits(runtime.Limits{Compute: limit}), engine.Use(runtime.WithComputeReport(&used)))
		var le *runtime.LimitError
		if !errors.As(err, &le) || le.Kind != runtime.LimitCompute || used.Units <= limit {
			t.Errorf("limit %d (strict %d, total %d): %v, used %d", limit, strict.Units, total.Units, err, used.Units)
		}
		n, _ := starts(t, p, input, engine.WithLimits(runtime.Limits{Compute: limit}))
		if want := 1 + btoi(limit >= strict.Units); n != want {
			t.Errorf("limit %d: %d passes, want %d", limit, n, want)
		}
	}
	if _, err := p.Parse(input, engine.WithLimits(runtime.Limits{Compute: total.Units})); !isSyntaxErrors(err) {
		t.Errorf("limit %d: %v", total.Units, err)
	}
	// Observation: a valid input runs one pass, an invalid one two, and WithoutRecovery one.
	for _, c := range []struct {
		input string
		opts  []engine.ParseOption
		want  int
	}{{"a;a;", nil, 1}, {input, nil, 2}, {input, []engine.ParseOption{engine.WithoutRecovery()}, 1}} {
		if n, _ := starts(t, p, c.input, c.opts...); n != c.want {
			t.Errorf("%q: %d passes, want %d", c.input, n, c.want)
		}
	}
	// A depth limit stops the strict pass: the parse ends with it.
	deep, err := compileTestSource(`rule main = n $$ / "x"
rule n = "(" n ")" / ("a" ";") #recover(skip="b")`, "main")
	if err != nil {
		t.Fatal(err)
	}
	deep = deep.OnBackend(engine.Closure)
	n, err := starts(t, deep, "((((b))))", engine.WithLimits(runtime.Limits{Depth: 2}))
	var le *runtime.LimitError
	if !errors.As(err, &le) || le.Kind != runtime.LimitDepth || n != 1 {
		t.Errorf("depth: %v after %d passes", err, n)
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// TestWithoutRecovery checks the option that turns recovery off: it runs the strict pass alone, in
// every entry point of the engine, whatever WithMissingTokens says and in whatever order, and keeps a
// negative limit invalid.
func TestWithoutRecovery(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(`rule main = (item #recover(skip=[^;]* ";"))* $$
rule item = "a" ";" #missing`, "main")
	if err != nil {
		t.Fatal(err)
	}
	p = p.OnBackend(engine.Closure)
	for _, opts := range [][]engine.ParseOption{
		{engine.WithoutRecovery()},
		{engine.WithoutRecovery(), engine.WithMissingTokens(4)},
		{engine.WithMissingTokens(4), engine.WithoutRecovery()},
	} {
		for _, input := range []string{"a", "b;", "a;a;"} {
			n, err := p.Parse(input, opts...)
			if input == "a;a;" {
				if !n.IsValid() || err != nil {
					t.Errorf("%q: %v %v", input, n, err)
				}
				continue
			}
			var se *value.SyntaxError
			if n.IsValid() || !errors.As(err, &se) || isSyntaxErrors(err) {
				t.Errorf("%q recovered without recovery: %v %v", input, n, err)
			}
			if r, err := p.ParsePrefix("main", input, opts...); r.Consumed != 0 || isSyntaxErrors(err) {
				t.Errorf("prefix %q: %v %v", input, r, err)
			}
			if err := p.ParseStream(strings.NewReader(input), nil, opts...); err == nil || isSyntaxErrors(err) {
				t.Errorf("stream %q: %v", input, err)
			}
			d, err := p.NewDocument(input, opts...)
			if err != nil {
				t.Fatal(err)
			}
			if n, err := d.Parse(); n.IsValid() || err == nil || isSyntaxErrors(err) {
				t.Errorf("document %q: %v %v", input, n, err)
			}
		}
	}
	// The same inputs recover with recovery on.
	for _, input := range []string{"a", "b;"} {
		if _, err := p.Parse(input, engine.WithMissingTokens(4)); !isSyntaxErrors(err) {
			t.Errorf("%q does not recover: %v", input, err)
		}
	}
	if _, err := p.Parse("a;", engine.WithoutRecovery(), engine.WithMissingTokens(-1)); err == nil || !strings.Contains(err.Error(), "nonnegative") {
		t.Errorf("negative limit: %v", err)
	}
	d, err := p.NewDocument("a;", engine.WithoutRecovery())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Parse(engine.Use(func(o *runtime.ParseOptions) { o.NoRecovery = false })); err == nil || !strings.Contains(err.Error(), "recovery") {
		t.Errorf("a Document parse changed the recovery setting: %v", err)
	}
}

// TestRecoveryPassesDefaultBudget checks that the default compute limit caps each pass on its own: a
// parse whose passes each stay within the default of one pass, and together exceed it, completes,
// and a driver that keeps the default of one pass for both stops it; a parse whose strict pass spends
// little and whose recovery pass exceeds its own default stops in the recovery pass, and a driver
// that gives the recovery pass what the strict pass left of its default completes it.
func TestRecoveryPassesDefaultBudget(t *testing.T) {
	t.Parallel()
	// Each character runs a lookahead of many literals, so a pass costs about as many units per
	// character as the default allows.
	look := strings.Repeat(`"a" `, 600)
	p, err := compileTestSource(`rule main = c* end
rule c = !(`+look+`"b") [a-z]
rule end = "." #recover(skip="!")`, "main")
	if err != nil {
		t.Fatal(err)
	}
	p = p.OnBackend(engine.Closure)
	input := strings.Repeat("a", 2000) + "!"
	var strict, total runtime.ComputeReport
	if _, err := p.Parse(input, engine.WithoutRecovery(), engine.WithLimits(runtime.Limits{Compute: runtime.Unlimited}), engine.Use(runtime.WithComputeReport(&strict))); err == nil || isSyntaxErrors(err) {
		t.Fatal("the strict parse", err)
	}
	if _, err := p.Parse(input, engine.WithLimits(runtime.Limits{Compute: runtime.Unlimited}), engine.Use(runtime.WithComputeReport(&total))); !isSyntaxErrors(err) {
		t.Fatal("no recovery", err)
	}
	one := limits.DefaultBudget(uint64(len(input)))
	// The report splits the units by pass, each within the default of its pass.
	if total.StrictUnits != strict.Units || total.StrictUnits+total.RecoveryUnits != total.Units || total.StrictUnits > one || total.RecoveryUnits > one || total.Units <= one {
		t.Fatalf("units: strict parse %d, report %+v, the default of a pass %d", strict.Units, total, one)
	}
	for _, e := range passEntries {
		if got := e.run(p, input); !got.recovered {
			t.Errorf("%s: %v", e.name, got)
		}
		if got := e.run(p.WithTuning(state.Tuning{PassMut: state.PassRecoveryOneBudget}), input); !strings.Contains(got.err, "compute") || !strings.Contains(got.err, "in the recovery pass") {
			t.Errorf("%s: mutant not caught: %v", e.name, got)
		}
	}

	// The strict pass fails at the first character; the recovery pass skips it and runs, at every
	// character after it, a lookahead that reads up to 2000 characters, more than the default of a
	// character.
	heavy, err := compileTestSource(`rule main = first c* $$
rule first = "x" #recover(skip="!")
rule c = !(`+strings.Repeat(`"a" `, 2000)+`"b") [a-z]`, "main")
	if err != nil {
		t.Fatal(err)
	}
	heavy = heavy.OnBackend(engine.Closure)
	skipped := "!" + strings.Repeat("a", 10000)
	one = limits.DefaultBudget(uint64(len(skipped)))
	if _, err := heavy.Parse(skipped, engine.WithoutRecovery(), engine.WithLimits(runtime.Limits{Compute: runtime.Unlimited}), engine.Use(runtime.WithComputeReport(&strict))); err == nil || isSyntaxErrors(err) {
		t.Fatal("the strict parse", err)
	}
	if _, err := heavy.Parse(skipped, engine.WithLimits(runtime.Limits{Compute: runtime.Unlimited}), engine.Use(runtime.WithComputeReport(&total))); !isSyntaxErrors(err) {
		t.Fatal("no recovery", err)
	}
	if total.StrictUnits != strict.Units || total.StrictUnits+total.RecoveryUnits != total.Units || strict.Units > one/100 || total.RecoveryUnits <= one || total.RecoveryUnits >= 2*one-strict.Units {
		t.Fatalf("units: strict parse %d, report %+v, the default of a pass %d", strict.Units, total, one)
	}
	for _, e := range passEntries {
		if got := e.run(heavy, skipped); !strings.Contains(got.err, "compute") || !strings.Contains(got.err, "in the recovery pass") {
			t.Errorf("%s: the recovery pass past its default: %v", e.name, got)
		}
		if got := e.run(heavy.WithTuning(state.Tuning{PassMut: state.PassRecoveryCumulativeBudget}), skipped); !got.recovered {
			t.Errorf("%s: cumulative mutant not caught: %v", e.name, got)
		}
	}
}

// TestRecoveryEnabledPerProgram checks that whether a parse has recovery enabled is decided by the
// analysis of the recovery program it runs. The expression of the #recover calls u, which only
// insertion puts on a left-recursion cycle, so it can fail only in the insertion program: a parse
// without insertion has recovery disabled and runs one pass, and one with insertion runs two.
func TestRecoveryEnabledPerProgram(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(`@start rule main = u #recover(skip="!") $$
rule u = "(" #missing u "k" / ""`, "main")
	if err != nil {
		t.Fatal(err)
	}
	p = p.OnBackend(engine.Closure)
	for _, c := range []struct {
		mut, limit, want int
	}{{0, 0, 1}, {0, 8, 2}, {state.PassRecoveryBitsJoined, 0, 2}} {
		n, err := starts(t, p.WithTuning(state.Tuning{PassMut: c.mut}), "!", engine.WithMissingTokens(c.limit))
		if err == nil {
			t.Fatalf("mutant %d, limit %d: the invalid input parses", c.mut, c.limit)
		}
		if n != c.want {
			t.Errorf("mutant %d, limit %d: %d passes, want %d", c.mut, c.limit, n, c.want)
		}
	}
}

// TestStrictErrorListsNoSkip checks that the strict error lists none of the items that only a skip
// expects: the strict pass runs no skip, and a recovery pass that fails returns the strict error.
func TestStrictErrorListsNoSkip(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(`@start rule main = (s ";")* $$
rule s = ("a" / "b") #recover(skip=[^;}]+)`, "main")
	if err != nil {
		t.Fatal(err)
	}
	p = p.OnBackend(engine.Closure)
	for _, opts := range [][]engine.ParseOption{nil, {engine.WithMissingTokens(8)}, {engine.Use(runtime.WithoutRecovery())}} {
		_, err := p.Parse("a;}", append(opts, engine.WithExpectations())...)
		var se *value.SyntaxError
		if !errors.As(err, &se) || se.Pos != 2 {
			t.Fatalf("%v: want the syntax error at 2", err)
		}
		if !slices.Equal(se.Expected, []string{"end of input", `"a"`, `"b"`}) {
			t.Errorf("expected %q, want the items of the strict pass alone", se.Expected)
		}
	}
}
