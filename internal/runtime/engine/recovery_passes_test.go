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
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// The tests of the passes of a parse with recovery enabled (spec/runtime/parsing.md#strict-first-recovery)
// on the closure backend, on both bytecode VMs and on a program loaded from a compiled grammar, each
// of which must also return what the closure backend returns: a parse whose strict pass succeeds
// returns the strict parse (R1, R2), and a parse whose strict pass fails returns the recovering
// parse that the passes replace, with the units of both passes and, when both fail, the strict
// error (R3). Each check runs under the mutants of the driver (state.Tuning.PassMut), which it must
// catch.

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

// passVariant is a backend that runs the passes: parsers returns the parser of each entry point
// (passEntries) for the parser p of a grammar.
type passVariant struct {
	name    string
	parsers func(t *testing.T, p *engine.Parser) map[string]*engine.Parser
}

// onBackend returns the parsers of the backend b.
func onBackend(b engine.Backend) func(*testing.T, *engine.Parser) map[string]*engine.Parser {
	return func(_ *testing.T, p *engine.Parser) map[string]*engine.Parser {
		ps := map[string]*engine.Parser{}
		for _, e := range passEntries {
			ps[e.name] = p.OnBackend(b)
		}
		return ps
	}
}

// loadedParsers returns the parsers loaded from the compiled grammars of p, which run on the bytecode
// backend: one in recognize mode for recognition and one in parse mode for the other entry points.
// Their strict passes run the strict module of the file when it has one.
func loadedParsers(t *testing.T, p *engine.Parser) map[string]*engine.Parser {
	t.Helper()
	load := func(mode engine.CompiledMode) *engine.Parser {
		data, err := p.Marshal(mode)
		if err != nil {
			t.Fatal(err)
		}
		q, err := engine.LoadParser(data)
		if err != nil {
			t.Fatal(err)
		}
		return q
	}
	parse, recognize := load(engine.CompiledParse), load(engine.CompiledRecognize)
	ps := map[string]*engine.Parser{}
	for _, e := range passEntries {
		ps[e.name] = parse
	}
	ps["recognize"] = recognize
	return ps
}

// passVariants are the backends of the tests; the closure backend is the reference of the others.
var passVariants = []passVariant{
	{"closure", onBackend(engine.Closure)},
	{"bytecode", onBackend(engine.Bytecode)},
	{"iterative", onBackend(engine.BytecodeIterative)},
	{"loaded", loadedParsers},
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
// driver, on the backend v, for each entry point: they must return the same value, no errors and
// the same units, and the strict parse must be that of the closure backend. It reports in checked
// how many inputs the strict parse accepted.
func strictValidDiffs(t *testing.T, c recoveryCase, v passVariant, mut int) (diffs []string, checked int) {
	t.Helper()
	p, err := compileTestSource(c.grammar, c.start)
	if err != nil {
		t.Fatal(err)
	}
	ref := p.OnBackend(engine.Closure)
	ps := v.parsers(t, p)
	for _, input := range c.inputs {
		for _, e := range passEntries {
			p := ps[e.name]
			strict := e.run(p, input, append(recovering, engine.WithoutRecovery())...)
			if want := e.run(ref, input, append(recovering, engine.WithoutRecovery())...); strict != want {
				diffs = append(diffs, fmt.Sprintf("%s %s %s %q: the strict parse %v, on the closure backend %v", v.name, c.name, e.name, input, strict, want))
			}
			if strict.err != "" {
				continue
			}
			checked++
			if got := e.run(p.WithTuning(state.Tuning{PassMut: mut}), input, recovering...); got != strict {
				diffs = append(diffs, fmt.Sprintf("%s %s %s %q: got %v, the strict parse %v", v.name, c.name, e.name, input, got, strict))
			}
		}
	}
	return diffs, checked
}

// invalidDiffs returns the differences of the parse with recovery enabled of the inputs that the
// strict parse rejects from what the passes define, under the setting mut of the driver: the value
// and the errors of the recovering parse that the passes replace (PassRecoveryOnly), or the strict
// error when that fails with a syntax error, and the units of the strict parse plus those of the
// recovering parse, on the backend v, which must also return what the closure backend returns. The
// report splits the units by pass. It reports in checked how many inputs the strict parse
// rejected, and in both how many of them the recovering parse rejected too.
func invalidDiffs(t *testing.T, c recoveryCase, v passVariant, mut int) (diffs []string, checked, both int) {
	t.Helper()
	p, err := compileTestSource(c.grammar, c.start)
	if err != nil {
		t.Fatal(err)
	}
	ref := p.OnBackend(engine.Closure)
	ps := v.parsers(t, p)
	for _, input := range c.inputs {
		for _, e := range passEntries {
			p := ps[e.name]
			// The recovery pass starts with an empty memo here, on the closure backend too, so that
			// its units are those of the recovering parse; the entries that the strict pass hands to
			// it change its units and nothing else (recovery_sharing_test.go).
			tuned := p.WithTuning(state.Tuning{PassMut: mut, ShareMut: state.ShareOff})
			alone := p.WithTuning(state.Tuning{PassMut: state.PassRecoveryOnly})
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
			got := e.run(tuned, input, recovering...)
			if !got.sameResult(want) || got.units != want.units {
				diffs = append(diffs, fmt.Sprintf("%s %s %s %q: got %v, want %v (strict %v, recovering %v)", v.name, c.name, e.name, input, got, want, strict, today))
			}
			if closure := e.run(ref.WithTuning(state.Tuning{ShareMut: state.ShareOff}), input, recovering...); mut == 0 && got != closure {
				diffs = append(diffs, fmt.Sprintf("%s %s %s %q: got %v, on the closure backend %v", v.name, c.name, e.name, input, got, closure))
			}
		}
	}
	return diffs, checked, both
}

// The ways in which recovery changed the outcome of a valid input (R1): leaders that insertion or the
// calls of a skip add, ordered choice taking an inserting alternative, a #recover that takes over
// from a later alternative, and a #recover in a lookahead.
var r1Cases = []recoveryCase{
	{"leaders", "rule a = s \"x\" / a \"w\" / \"a\"\nrule s = &\"(\" \"(\" #missing s / a", "s", []string{"axw", "ax", "a", "(ax"}},
	{"skip leaders", "rule a = s \"x\" / a \"w\" / \"a\"\nrule s = \"(\" #recover(skip=s \"z\") / a", "s", []string{"axw", "ax", "a"}},
	{"lookahead", `rule s = !("a" #recover(skip="b")) "b" $$`, "s", []string{"b"}},
	{"ordered choice", `rule main = ("x" ";" #missing / "x" "y") $$`, "main", []string{"xy", "x;"}},
	{"recover takes over", `rule main = (("a" ";") #recover(skip=[^;]* ";") / "b" "c" ";") $$`, "main", []string{"bc;", "a;"}},
}

// TestRecoveryPassesValidReproductions checks R1 on each backend (passVariants): on each of the
// three reproductions, the parse with recovery enabled returns the strict parse, which the
// recovering parse that the passes replace does not, nor a driver whose strict pass recovers or runs
// the insertion program.
func TestRecoveryPassesValidReproductions(t *testing.T) {
	t.Parallel()
	for _, v := range passVariants {
		for _, c := range r1Cases {
			diffs, checked := strictValidDiffs(t, c, v, 0)
			for _, d := range diffs {
				t.Error(d)
			}
			if checked == 0 {
				t.Errorf("%s %s: the strict parse accepts no input", v.name, c.name)
			}
		}
		// On the first input of each reproduction, the recovering parse differs from the strict one.
		for _, c := range r1Cases {
			c.inputs = c.inputs[:1]
			if diffs, _ := strictValidDiffs(t, c, v, state.PassRecoveryOnly); len(diffs) == 0 {
				t.Errorf("%s %s: the recovering parse returns the strict parse on %q", v.name, c.name, c.inputs[0])
			}
		}
		for name, mut := range map[string]int{"leaders": state.PassStrictInsertionProgram, "recover takes over": state.PassStrictRecovers, "skip leaders": state.PassStrictPlainProgram} {
			for _, c := range r1Cases {
				if c.name == name {
					if diffs, _ := strictValidDiffs(t, c, v, mut); len(diffs) == 0 {
						t.Errorf("%s %s: mutant %d not caught", v.name, name, mut)
					}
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

// TestRecoveryPassesStrictValid checks R2 on each backend: on the valid inputs of the corpora and
// the reproductions, the parse with recovery enabled returns the strict parse, units included,
// which the recovering parse that the passes replace does not.
func TestRecoveryPassesStrictValid(t *testing.T) {
	t.Parallel()
	cases := append(corpusCases(t, true), r1Cases...)
	for _, v := range passVariants {
		total := 0
		for _, c := range cases {
			diffs, checked := strictValidDiffs(t, c, v, 0)
			for _, d := range diffs {
				t.Error(d)
			}
			total += checked
			if checked == 0 {
				t.Errorf("%s %s: the strict parse accepts no input", v.name, c.name)
			}
		}
		t.Logf("%s: %d valid parses", v.name, total)
		caught := 0
		for _, c := range cases {
			if diffs, _ := strictValidDiffs(t, c, v, state.PassRecoveryOnly); len(diffs) > 0 {
				caught++
			}
		}
		if caught == 0 {
			t.Errorf("%s: the recovering parse returns the strict parse on every valid input", v.name)
		}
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
	{"equal insertions", "rule main = l $$\nrule l = \"[\" l? \"]\" #missing", "main", []string{"[[", "[[]", "[[["}},
}

// TestRecoveryPassesInvalid checks R3 on each backend: on the invalid inputs, the parse with
// recovery enabled returns the value and errors of the recovering parse that the passes replace, or
// the strict error when that parse fails too, with the units of both. A driver that returns the
// recovery pass's error or drops the units of the strict pass is caught.
func TestRecoveryPassesInvalid(t *testing.T) {
	t.Parallel()
	cases := append(corpusCases(t, false), r3Cases...)
	for _, v := range passVariants {
		total, totalBoth := 0, 0
		for _, c := range cases {
			diffs, checked, both := invalidDiffs(t, c, v, 0)
			for _, d := range diffs {
				t.Error(d)
			}
			total, totalBoth = total+checked, totalBoth+both
			if checked == 0 {
				t.Errorf("%s %s: the strict parse rejects no input", v.name, c.name)
			}
		}
		if totalBoth == 0 {
			t.Errorf("%s: no input fails both passes", v.name)
		}
		t.Logf("%s: %d invalid parses, %d failing both passes", v.name, total, totalBoth)
		for _, mut := range []int{state.PassRecoveryError, state.PassRecoveryUnits, state.PassRecoveryLimitError, state.PassRecoveryNoStrictDiagnostic, state.PassRecoveryErrorBuilt, state.PassSwapped, state.PassReportAllStrict} {
			caught := false
			for _, c := range r3Cases {
				if diffs, _, _ := invalidDiffs(t, c, v, mut); len(diffs) > 0 {
					caught = true
				}
			}
			if !caught {
				t.Errorf("%s: mutant %d not caught", v.name, mut)
			}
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
	for _, b := range sharingBackends {
		t.Run(fmt.Sprint(b), func(t *testing.T) {
			t.Parallel()
			p, err := compileTestSource(`rule main = (("a" ";") #recover(skip=[^;]* ";"))* $$`, "main")
			if err != nil {
				t.Fatal(err)
			}
			p = p.OnBackend(b)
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
			deep = deep.OnBackend(b)
			n, err := starts(t, deep, "((((b))))", engine.WithLimits(runtime.Limits{Depth: 2}))
			var le *runtime.LimitError
			if !errors.As(err, &le) || le.Kind != runtime.LimitDepth || n != 1 {
				t.Errorf("depth: %v after %d passes", err, n)
			}
		})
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
	for _, b := range sharingBackends {
		t.Run(fmt.Sprint(b), func(t *testing.T) {
			t.Parallel()
			p, err := compileTestSource(`rule main = (item #recover(skip=[^;]* ";"))* $$
rule item = "a" ";" #missing`, "main")
			if err != nil {
				t.Fatal(err)
			}
			p = p.OnBackend(b)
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
		})
	}
}

// TestRecoveryPassesDefaultBudget checks that the default compute limit caps each pass on its own: a
// parse whose passes each stay within the default of one pass, and together exceed it, completes,
// and a driver that keeps the default of one pass for both stops it; a parse whose strict pass spends
// little and whose recovery pass exceeds its own default stops in the recovery pass, and a driver
// that gives the recovery pass what the strict pass left of its default completes it.
func TestRecoveryPassesDefaultBudget(t *testing.T) {
	t.Parallel()
	for _, b := range sharingBackends {
		t.Run(fmt.Sprint(b), func(t *testing.T) {
			t.Parallel()
			// Each character runs a lookahead of many literals, so a pass costs about 700 units per
			// character: below the default of 1024 per character, and both passes together above it.
			look := strings.Repeat(`"a" `, 900)
			p, err := compileTestSource(`rule main = c* end
rule c = !(`+look+`"b") [a-z]
rule end = "." #recover(skip="!")`, "main")
			if err != nil {
				t.Fatal(err)
			}
			p = p.OnBackend(b)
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
			// character after it, a lookahead that reads up to 1120 characters, a little more than the
			// default of a character: the pass exceeds its default by less than the default of the strict
			// pass of every entry, which is the floor when a reader stops after its first characters.
			heavy, err := compileTestSource(`rule main = first c* $$
rule first = "x" #recover(skip="!")
rule c = !(`+strings.Repeat(`"a" `, 1120)+`"b") [a-z]`, "main")
			if err != nil {
				t.Fatal(err)
			}
			heavy = heavy.OnBackend(b)
			skipped := "!" + strings.Repeat("a", 10000)
			one = limits.DefaultBudget(uint64(len(skipped)))
			if _, err := heavy.Parse(skipped, engine.WithoutRecovery(), engine.WithLimits(runtime.Limits{Compute: runtime.Unlimited}), engine.Use(runtime.WithComputeReport(&strict))); err == nil || isSyntaxErrors(err) {
				t.Fatal("the strict parse", err)
			}
			if _, err := heavy.Parse(skipped, engine.WithLimits(runtime.Limits{Compute: runtime.Unlimited}), engine.Use(runtime.WithComputeReport(&total))); !isSyntaxErrors(err) {
				t.Fatal("no recovery", err)
			}
			if total.StrictUnits != strict.Units || total.StrictUnits+total.RecoveryUnits != total.Units || strict.Units > one/100 || total.RecoveryUnits <= one || total.RecoveryUnits >= one+limits.DefaultBudgetFloor-strict.Units {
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
		})
	}
}

// TestRecoveryEnabledPerProgram checks that whether a parse has recovery enabled is decided by the
// analysis of the recovery program it runs. The expression of the #recover calls u, which only
// insertion puts on a left-recursion cycle, so it can fail only in the insertion program: a parse
// without insertion has recovery disabled and runs one pass, and one with insertion runs two.
func TestRecoveryEnabledPerProgram(t *testing.T) {
	t.Parallel()
	for _, b := range sharingBackends {
		t.Run(fmt.Sprint(b), func(t *testing.T) {
			t.Parallel()
			p, err := compileTestSource(`rule main = u #recover(skip="!") $$
rule u = "(" #missing u "k" / ""`, "main")
			if err != nil {
				t.Fatal(err)
			}
			p = p.OnBackend(b)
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
		})
	}
}

// TestStrictErrorListsNoSkip checks that the strict error lists none of the items that only a skip
// expects: the strict pass runs no skip, and a recovery pass that fails returns the strict error.
func TestStrictErrorListsNoSkip(t *testing.T) {
	t.Parallel()
	for _, b := range sharingBackends {
		t.Run(fmt.Sprint(b), func(t *testing.T) {
			t.Parallel()
			p, err := compileTestSource(`rule main = (s ";")* $$
rule s = ("a" / "b") #recover(skip=[^;}]+)`, "main")
			if err != nil {
				t.Fatal(err)
			}
			p = p.OnBackend(b)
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
		})
	}
}

// TestRecoveryPassesMemoryPerPass checks that the memory of a parse that runs both passes is the
// larger of their peaks, not their sum (state.BudgetControl.ReleasePass): the strict pass of the
// input fails at its end, after it has built the values of the whole input, and the recovery pass
// builds them again, so the least memory limit at which the parse recovers is within 2% of the
// least at which the strict-only parse returns its syntax error. The parse reads a reader, whose
// texts are copied out of the input and counted by the control itself, which the memory of the
// strict pass's parser does not include: a recovery pass that kept the control's count of the
// strict pass needs about a tenth more.
func TestRecoveryPassesMemoryPerPass(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource("rule main = (item #recover(skip=[^;]* \";\"))* $$\nrule item = w \";\"\nrule w = [a-z]+", "main")
	if err != nil {
		t.Fatal(err)
	}
	in := strings.Repeat("abcdefghijklmnopqrstuvwxyz;", 5000) + "1;"
	for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		t.Run(b.String(), func(t *testing.T) {
			q := p.OnBackend(b)
			parse := func(memory uint64, opts ...engine.ParseOption) error {
				_, err := q.ParseReader(strings.NewReader(in), append(opts, engine.WithLimits(runtime.Limits{Memory: memory}))...)
				return err
			}
			least := func(opts ...engine.ParseOption) uint64 {
				lo, hi := uint64(1), uint64(1<<32)
				for lo < hi {
					mid := lo + (hi-lo)/2
					var le *runtime.LimitError
					if err := parse(mid, opts...); errors.As(err, &le) && le.Kind == runtime.LimitMemory {
						lo = mid + 1
					} else {
						hi = mid
					}
				}
				return hi
			}
			strict, both := least(engine.WithoutRecovery()), least()
			if both >= strict+strict/50 {
				t.Errorf("least memory: strict-only %d, both passes %d, want within 2%% of the strict-only", strict, both)
			}
			if err := parse(both); !isSyntaxErrors(err) {
				t.Errorf("at memory %d: %v, want the recovered parse", both, err)
			}
		})
	}
}

// TestRecoveryPassesDefaultBudgetGrows checks the default compute limit of a recovery pass whose
// default grows while it runs, as that of a reader of unknown length grows with the input that the
// parse demands (state.BudgetControl.Demand), and that of a lazily counted io.ReaderAt in code
// points grows from its bound to the default of its count (resolveLazy): the default of the input
// that the recovery pass reaches is added to what the strict pass spent (PassBase), as for an
// input of known length. The strict pass fails early and cheaply, within its default and below the
// bound of the lazy count, and the recovery pass reads on to the end, so both passes together spend
// more than the default of the whole input, which a recovery pass whose grown default left out what
// the strict pass spent would stop at.
func TestRecoveryPassesDefaultBudgetGrows(t *testing.T) {
	t.Parallel()
	// Each character runs a lookahead of 1,000 literals, which reads ahead up to the "!".
	p, err := compileTestSource(`rule main = c* end c* $$
rule c = !(`+strings.Repeat(`"a" `, 1000)+`"b") [a-z]
rule end = "." #recover(skip="!")`, "main")
	if err != nil {
		t.Fatal(err)
	}
	p = p.OnBackend(engine.Closure)
	const failAt = 3000
	in := strings.Repeat("a", failAt) + "!" + strings.Repeat("a", 10000)
	var strictReport, totalReport runtime.ComputeReport
	if _, err := p.Parse(in, engine.WithoutRecovery(), engine.WithLimits(runtime.Limits{Compute: runtime.Unlimited}), engine.Use(runtime.WithComputeReport(&strictReport))); err == nil || isSyntaxErrors(err) {
		t.Fatal("the strict parse", err)
	}
	if _, err := p.Parse(in, engine.WithLimits(runtime.Limits{Compute: runtime.Unlimited}), engine.Use(runtime.WithComputeReport(&totalReport))); !isSyntaxErrors(err) {
		t.Fatal("no recovery", err)
	}
	strict, total := strictReport.Units, totalReport.Units
	n := uint64(len(in))
	whole := limits.DefaultBudget(n)
	if bound, _ := state.LazyBound(n); strict >= limits.DefaultBudget(bound) || strict >= limits.DefaultBudget(failAt+1) || total <= whole || total > strict+whole {
		t.Fatalf("units: strict %d, total %d, the default of the input %d", strict, total, whole)
	}
	for _, e := range []struct {
		name  string
		parse func() error
	}{
		{"reader", func() error { _, err := p.ParseReader(&smallReads{s: in}); return err }},
		{"reader at in code points", func() error {
			_, err := p.ParseReaderAt(strings.NewReader(in), int64(len(in)), engine.WithUnit(input.CodePoints))
			return err
		}},
	} {
		if err := e.parse(); !isSyntaxErrors(err) {
			t.Errorf("%s: %v, want the recovered parse", e.name, err)
		}
	}
}
