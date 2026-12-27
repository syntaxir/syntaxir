package state_test

import (
	"errors"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/internal/testing/statetest"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// assertTurnedHot checks that a run site turned hot since turns, when the threshold of tune is
// short.
func assertTurnedHot(t *testing.T, name string, turns int64, tune state.Tuning) {
	t.Helper()
	if tune.RunHotSpan() <= 2 && tune.Stats.RunHotTurns.Load() == turns {
		t.Errorf("%s: no run site turned hot", name)
	}
}

// TestRunSitesMatchPlainRepetitions checks that the repetitions of run sites that build values
// give the same trees and errors as plain repetitions (a program compiled without run sites) and
// as walks without records, on every backend.
func TestRunSitesMatchPlainRepetitions(t *testing.T) {
	t.Parallel()
	statetest.AtHotSpans(t, runSitesMatchPlainRepetitions)
}

func runSitesMatchPlainRepetitions(t *testing.T, tune state.Tuning) {
	rng := rand.New(rand.NewSource(113))
	for _, g := range codegentest.RunValueGrammars {
		prog := enginetest.MustCompile(t, g.Src)
		if prog.NumRunSites == 0 {
			t.Errorf("%s: no run sites", g.Name)
		}
		plain := compileWithout(t, g.Src, check.Options{NoRunSites: true})
		inputs := append(codegentest.SkipRunInputs(g.Alphabet, 300, rng), codegentest.RunValueInputs[g.Name]...)
		turns := tune.Stats.RunHotTurns.Load()
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			if diffs := skipRunMismatches(t, prog, inputs, b, tune); len(diffs) > 0 {
				t.Errorf("%s, %s: %d parses differ without records, first:\n%s", g.Name, b, len(diffs), diffs[0])
			}
			for _, in := range inputs {
				for _, exp := range []bool{true, false} {
					o := engine.ParseOptions{Backend: b, Expectations: exp, Tune: tune}
					n, err := prog.ParseWith("main", in, o)
					wn, werr := plain.ParseWith("main", in, o)
					if got, want := skipDump(t, n, err), skipDump(t, wn, werr); got != want {
						t.Fatalf("%s, %s: input %q\n got  %s\n want %s", g.Name, b, in, got, want)
					}
				}
			}
		}
		assertTurnedHot(t, g.Name, turns, tune)
	}
}

// TestRunSitesOfLoadedPrograms checks that a program loaded from a compiled grammar keys the
// records of its run sites as the compiled program does: parses and Document parses of the grammars
// of codegentest.RunValueGrammars, many of whose sites are keyed by the environment, give the results of plain
// repetitions, in parses and in Documents of the plain program, on the bytecode backends, which run
// loaded programs.
func TestRunSitesOfLoadedPrograms(t *testing.T) { statetest.AtHotSpans(t, runSitesOfLoadedPrograms) }

func runSitesOfLoadedPrograms(t *testing.T, tune state.Tuning) {
	rng := rand.New(rand.NewSource(115))
	for _, g := range codegentest.RunValueGrammars {
		plain := compileWithout(t, g.Src, check.Options{NoRunSites: true})
		inputs := append(codegentest.SkipRunInputs(g.Alphabet, 300, rng), codegentest.RunValueInputs[g.Name]...)
		turns := tune.Stats.RunHotTurns.Load()
		for _, mode := range []engine.CompiledMode{engine.CompiledParse, engine.CompiledDocument} {
			data, err := enginetest.MustCompile(t, g.Src).Marshal("", mode)
			if err != nil {
				t.Fatalf("%s: %v", g.Name, err)
			}
			loaded, _, err := engine.LoadProgram(data)
			if err != nil {
				t.Fatalf("%s: %v", g.Name, err)
			}
			for _, b := range []engine.Backend{engine.Bytecode, engine.BytecodeIterative} {
				for _, in := range inputs {
					o := engine.ParseOptions{Backend: b, Expectations: true, Tune: tune}
					wn, werr := plain.ParseWith("main", in, o)
					want := skipDump(t, wn, werr)
					if mode == engine.CompiledDocument {
						// A Document runs its own passes, so the Document of the plain program is the
						// reference.
						document := func(p *engine.Program) string {
							d, err := p.NewDocumentWith("main", in, o)
							if err != nil {
								t.Fatalf("%s: %v", g.Name, err)
							}
							n, err := d.Parse()
							return skipDump(t, n, err)
						}
						if got, want := document(loaded), document(plain); got != want {
							t.Fatalf("%s, %s, document of a loaded program: input %q\n got  %s\n want %s", g.Name, b, in, got, want)
						}
						continue
					}
					n, err := loaded.ParseWith("main", in, o)
					if got := skipDump(t, n, err); got != want {
						t.Fatalf("%s, %s, loaded program: input %q\n got  %s\n want %s", g.Name, b, in, got, want)
					}
				}
			}
		}
		assertTurnedHot(t, g.Name, turns, tune)
	}
}

// TestRunSitesMatchParsesWithoutRecords checks that the records of run sites change no result:
// values and syntax errors with their expectations, on every backend.
func TestRunSitesMatchParsesWithoutRecords(t *testing.T) {
	t.Parallel()
	statetest.AtHotSpans(t, runSitesMatchWithoutRecords)
}

func runSitesMatchWithoutRecords(t *testing.T, tune state.Tuning) {
	rng := rand.New(rand.NewSource(112))
	for _, g := range codegentest.RunSiteGrammars {
		prog := enginetest.MustCompile(t, g.Src)
		inputs := codegentest.SkipRunInputs(g.Alphabet, 300, rng)
		turns := tune.Stats.RunHotTurns.Load()
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			if diffs := skipRunMismatches(t, prog, inputs, b, tune); len(diffs) > 0 {
				t.Errorf("%s, %s: %d parses differ, first:\n%s", g.Name, b, len(diffs), diffs[0])
			}
		}
		assertTurnedHot(t, g.Name, turns, tune)
	}
	for _, c := range codegentest.GenCorpus(t) {
		g, err := enginetest.Parse(c.Src)
		if err != nil {
			t.Fatalf("corpus %s: %v", c.Name, err)
		}
		prog, err := entry.Compile(g, entry.Options{Compile: check.Options{SourceInfo: true}})
		if err != nil {
			t.Fatalf("corpus %s: %v", c.Name, err)
		}
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			if diffs := skipRunMismatches(t, prog, c.Inputs, b, tune); len(diffs) > 0 {
				t.Errorf("corpus %s, %s: %d parses differ, first:\n%s", c.Name, b, len(diffs), diffs[0])
			}
		}
	}
}

// TestRunSitesAreMarked checks that the grammars of TestRunSitesMatchParsesWithoutRecords have run
// sites, so that the comparison does not pass for want of any.
func TestRunSitesAreMarked(t *testing.T) {
	t.Parallel()
	for _, g := range codegentest.RunSiteGrammars {
		prog := enginetest.MustCompile(t, g.Src)
		if n := prog.NumRunSites; n == 0 {
			t.Errorf("%s: no run sites", g.Name)
		}
	}
}

// TestRunSitesAreRestartable checks which repetitions are marked: a repetition that no iteration
// reaches is reached once by a derivation and is not a site, and one in the element of another
// repetition, in a rule that element calls, or in a rule that calls itself is.
func TestRunSitesAreRestartable(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, src string
		sites     int
	}{
		{"a list parsed once", "rule main = item* $$\nrule item = \"a\"", 0},
		{"a list in a called rule", "rule main = list $$\nrule list = \"(\" item* \")\"\nrule item = \"a\"", 0},
		{"a list in a bounded repetition", "rule main = (\"(\" item* \")\") #repeat(0, 1) $$\nrule item = \"a\"", 0},
		{"a list in the element of a repetition", "rule main = (\"(\" item* \")\")* $$\nrule item = \"a\"", 1},
		{"a repetition inside a repetition", "rule main = (item+)* $$\nrule item = \"a\" \"b\"", 1},
		{"a list in a rule that an iteration calls", "rule main = group* $$\nrule group = \"(\" item* \")\"\nrule item = \"a\"", 1},
		{"a list in a right recursion", "rule main = t $$\nrule t = \"(\" item* \")\" t / \"\"\nrule item = \"a\"", 1},
	} {
		if n := enginetest.MustCompile(t, c.src).NumRunSites; n != c.sites {
			t.Errorf("%s: %d run sites, want %d", c.name, n, c.sites)
		}
	}
}

// TestRunSitesReuseRecords checks that the records of run sites are reused on every backend: a
// parse that restarts a scan at each position of the input fits a budget that is linear in the
// input with records, and exceeds it without them.
func TestRunSitesReuseRecords(t *testing.T) {
	t.Parallel()
	if !state.BudgetControlsEnabled {
		t.Skip("budget controls are unavailable in the reference build")
	}
	// Long enough that the quadratic parse without records exceeds the budget under compute units,
	// which count the input and the calls of each restarted scan, and not its iterations.
	in := strings.Repeat("x", 1000) + "z"
	for _, g := range codegentest.RunSiteGrammars[:2] {
		prog := enginetest.MustCompile(t, g.Src)
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			o := engine.ParseOptions{Backend: b, Limits: runtime.Limits{Compute: 200_000}}
			if _, err := prog.ParseWith("main", in, o); errors.Is(err, runtime.ErrLimit) {
				t.Errorf("%s, %s: the parse with records exceeds the budget", g.Name, b)
			}
			o.Tune.SkipOff = true
			if _, err := prog.ParseWith("main", in, o); !errors.Is(err, runtime.ErrLimit) {
				t.Errorf("%s, %s: the parse without records fits the budget", g.Name, b)
			}
		}
	}
}

// TestRunSitesBoundValueControls checks that the controls whose repetitions build values (no
// action in the grammar), among them one with two callers of a repetition and one whose walks start
// in a new environment at each position, fit a budget that is linear in the input on every backend,
// and exceed it with plain repetitions.
func TestRunSitesBoundValueControls(t *testing.T) {
	t.Parallel()
	if !state.BudgetControlsEnabled {
		t.Skip("budget controls are unavailable in the reference build")
	}
	cases := []struct{ Name, Src, Input string }{
		{"E1", "rule main = (a / \"a\")* $$\nrule a = \"a\"* \"c\"\n", strings.Repeat("a", 1000)},
		{"E7", "rule main = (a / \"a\")* $$\nrule a = (b / \"a\")* \"c\"\nrule b = \"a\"* \"d\"\n", strings.Repeat("a", 100)},
		{"rebindings around a site free of the environment", "var m int\nrule main = (a / \"x\")* [xyz]* $$\nrule a = { m := 0 } w \"!\" / { m := 1 } w \"?\" / { m := 2 } w \"#\"\nrule w = (\"x\" / \"yy\")*\n", strings.Repeat("x", 500) + strings.Repeat("yy", 500)},
		{"two callers", "@start\nrule main = (\"(\" b \")!\" / \"(\" b \")?\" / \"(\")+ \"(\"*\nrule b = (\"(\" c \")!\" / \"(\")* $$\nrule c = \"(\" c / \"x\"\n", strings.Repeat("(", 1000)},
	}
	for _, c := range cases {
		prog := enginetest.MustCompile(t, c.Src)
		plain := compileWithout(t, c.Src, check.Options{NoRunSites: true})
		// A loaded program keeps which sites are free of the environment.
		data, err := prog.Marshal("", engine.CompiledParse)
		if err != nil {
			t.Fatal(err)
		}
		loaded, _, err := engine.LoadProgram(data)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			o := engine.ParseOptions{Backend: b, Limits: runtime.Limits{Compute: 150 * uint64(len(c.Input))}}
			if _, err := prog.ParseWith("main", c.Input, o); errors.Is(err, runtime.ErrLimit) {
				t.Errorf("%s, %s: the parse with records exceeds the budget", c.Name, b)
			}
			if _, err := loaded.ParseWith("main", c.Input, o); b != engine.Closure && errors.Is(err, runtime.ErrLimit) {
				t.Errorf("%s, %s: the parse of the loaded program exceeds the budget", c.Name, b)
			}
			// (The closure backend does not charge the iterations of plain loops over literals, so
			// only the bytecode backends show that the control is quadratic without records; the
			// controls of internal/testing/complexitytest measure it on all three.)
			if _, err := plain.ParseWith("main", c.Input, o); b != engine.Closure && !errors.Is(err, runtime.ErrLimit) {
				t.Errorf("%s, %s: the parse with plain repetitions fits the budget", c.Name, b)
			}
		}
	}
}

// TestRunSitesNegativeControls checks that the comparisons of the hot path detect a key without the
// environment and a hit that leaves the environment as it was, on the inputs that reach them.
func TestRunSitesNegativeControls(t *testing.T) {
	for _, tc := range []struct {
		mutation int
		grammar  string
	}{
		{state.SkipIgnoreEnv, "two environments at one position"},
		{state.SkipKeepEnv, "bindings that a record restores"},
		{state.SkipKeepEnv, "a binding that the element does not read"},
		{state.SkipAnyList, "walks of a value-free twin"},
		{state.SkipAnyList, "lookahead walks before lists"},
	} {
		for _, g := range codegentest.RunValueGrammars {
			if g.Name != tc.grammar {
				continue
			}
			prog := enginetest.MustCompile(t, g.Src)
			tune := state.Tuning{RunHot: 1, SkipMut: tc.mutation}
			for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
				if diffs := skipRunMismatches(t, prog, codegentest.RunValueInputs[g.Name], b, tune); len(diffs) == 0 {
					t.Errorf("mutation %d, %s: no difference on the inputs of %s", tc.mutation, b, g.Name)
				}
			}
		}
	}
	// The sites that the compiler keys by the environment must be keyed by it: a program compiled
	// with every site free of it, or with the variables of called rules left out, gives other
	// results than a parse without records.
	defer func() { corepass.EnvFreeMutation = 0 }()
	for _, tc := range []struct {
		mutation int
		grammar  string
	}{
		{corepass.EnvFreeAll, "two environments at one position"},
		{corepass.EnvFreeAll, "bindings that a record restores"},
		{corepass.EnvFreeCalleesIgnore, "a called rule that reads a variable"},
	} {
		for _, g := range codegentest.RunValueGrammars {
			if g.Name != tc.grammar {
				continue
			}
			// (The mutation stays on while the backends build their programs.)
			corepass.EnvFreeMutation = tc.mutation
			prog := enginetest.MustCompile(t, g.Src)
			inputs := append(codegentest.SkipRunInputs(g.Alphabet, 300, rand.New(rand.NewSource(114))), codegentest.RunValueInputs[g.Name]...)
			for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
				if diffs := skipRunMismatches(t, prog, inputs, b, state.Tuning{RunHot: 1}); len(diffs) == 0 {
					t.Errorf("compile mutation %d, %s: no difference on the inputs of %s", tc.mutation, b, g.Name)
				}
			}
			corepass.EnvFreeMutation = 0
		}
	}
	// The variables that the called rules read key the records of a site whose own predicates keep
	// it from being free: a program that leaves them out of the key gives other results.
	defer func() { corepass.RunKeyMutation = 0 }()
	for _, g := range codegentest.RunValueGrammars {
		if g.Name != "a binding and a called rule that reads" {
			continue
		}
		corepass.RunKeyMutation = corepass.RunKeyNoCallees
		prog := enginetest.MustCompile(t, g.Src)
		inputs := append(codegentest.SkipRunInputs(g.Alphabet, 300, rand.New(rand.NewSource(116))), codegentest.RunValueInputs[g.Name]...)
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			if diffs := skipRunMismatches(t, prog, inputs, b, state.Tuning{RunHot: 1}); len(diffs) == 0 {
				t.Errorf("run key mutation, %s: no difference on the inputs of %s", b, g.Name)
			}
		}
		corepass.RunKeyMutation = 0
	}
}

// TestRunSitesKeyedByEnvironment checks which sites the compiler keys by the environment: those
// whose element reads or binds a variable, or calls a rule that reads one, directly or indirectly.
// A binding in a called rule is undone when it returns and keys nothing, and a skip-run site never
// reads or binds one.
func TestRunSitesKeyedByEnvironment(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, src string
		keyed     bool
	}{
		{"no variables", "rule main = (r \"!\" / [xy])* $$\nrule r = (\"x\" / \"yy\")*", false},
		{"a rebinding outside the site", "var m int\nrule main = ({ m := 1 } r \"!\" / [xy])* $$\nrule r = (\"x\" / \"yy\")*", false},
		{"a predicate that reads in the element", "var m int\nrule main = (r \"!\" / [xy])* $$\nrule r = (\"x\" { m == 0 } / \"yy\")*", true},
		{"a binding in the element", "var m int\nrule main = (r \"!\" / [xy])* $$\nrule r = (\"x\" { m := 1 } / \"yy\")*", true},
		{"a called rule that reads", "var m int\nrule main = (r \"!\" / [xy])* $$\nrule r = e*\nrule e = \"x\" { m == 0 } / \"yy\"", true},
		{"a rule called indirectly that reads", "var m int\nrule main = (r \"!\" / [xy])* $$\nrule r = e*\nrule e = f / \"yy\"\nrule f = \"x\" { m == 0 }", true},
		{"a called rule that binds", "var m int\nrule main = (r \"!\" / [xy])* $$\nrule r = e*\nrule e = \"x\" { m := 1 } / \"yy\"", false},
	} {
		prog := enginetest.MustCompile(t, c.src)
		if prog.NumRunSites != 1 {
			t.Fatalf("%s: %d run sites, want 1", c.name, prog.NumRunSites)
		}
		site := prog.NumSkipSites + 1
		if got := !prog.EnvFree(site); got != c.keyed {
			t.Errorf("%s: keyed by the environment %v, want %v", c.name, got, c.keyed)
		}
	}
	prog := enginetest.MustCompile(t, "var m int\nrule main = (({ m := 1 } \"a\" \"b\") #recover(skip=[^;]* \";\"))* $$")
	for site := 1; site <= prog.NumSkipSites; site++ {
		if !prog.EnvFree(site) {
			t.Errorf("skip-run site %d is keyed by the environment", site)
		}
	}
	if prog.NumSkipSites == 0 {
		t.Errorf("no skip-run site")
	}
}

// TestRunSitesTurnHotAtTheEngineThreshold checks, at the threshold of the engine, that a site that
// starts cold and turns hot in the middle of a long parse gives the results of a parse without run
// sites, with and without values, on every backend.
func TestRunSitesTurnHotAtTheEngineThreshold(t *testing.T) {
	t.Parallel()
	if span := new(state.Tuning).RunHotSpan(); span != 64 {
		t.Fatalf("threshold %d", span)
	}
	in := strings.Repeat("x", 300) + "z" + strings.Repeat("x", 200) + "!"
	for _, g := range append(codegentest.RunSiteGrammars[:2:2], codegentest.RunValueGrammars[0]) {
		tune := state.Tuning{Stats: new(state.HotStats)}
		prog := enginetest.MustCompile(t, g.Src)
		plain := compileWithout(t, g.Src, check.Options{NoRunSites: true})
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			for _, exp := range []bool{true, false} {
				o := engine.ParseOptions{Backend: b, Expectations: exp, Tune: tune}
				turns := tune.Stats.RunHotTurns.Load()
				n, err := prog.ParseWith("main", in, o)
				wn, werr := plain.ParseWith("main", in, o)
				if got, want := skipDump(t, n, err), skipDump(t, wn, werr); got != want {
					t.Fatalf("%s, %s: results differ\n got  %s\n want %s", g.Name, b, got, want)
				}
				if tune.Stats.RunHotTurns.Load() == turns {
					t.Errorf("%s, %s: no run site turned hot", g.Name, b)
				}
			}
		}
	}
}

// TestRunSitesDepthLimit checks that a parse with a depth limit fails or succeeds with and without
// run records on a hot site, on every backend, and gives the same result.
func TestRunSitesDepthLimit(t *testing.T) {
	t.Parallel()
	src := "@start\nrule main = (\"(\" b \")!\" / \"(\")+ \"(\"*\nrule b = (\"(\" c \")!\" / \"(\")* $$\nrule c = \"(\" c / \"x\"\n"
	in := strings.Repeat("(", 300)
	prog := enginetest.MustCompile(t, src)
	plain := compileWithout(t, src, check.Options{NoRunSites: true})
	tune := state.Tuning{Stats: new(state.HotStats)}
	turns := tune.Stats.RunHotTurns.Load()
	for _, depth := range []int{2, 5, 50, 299, 300, 301, 1000} {
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			o := engine.ParseOptions{Backend: b, Limits: runtime.Limits{Depth: uint64(depth)}, Tune: tune}
			n, err := prog.ParseWith("main", in, o)
			wn, werr := plain.ParseWith("main", in, o)
			if got, want := skipDump(t, n, err), skipDump(t, wn, werr); got != want {
				t.Errorf("depth %d, %s:\n got  %s\n want %s", depth, b, got, want)
			}
			if limited := errors.Is(err, runtime.ErrLimit); limited != (depth <= 50) {
				t.Errorf("depth %d, %s: limit error %v, err %v", depth, b, limited, err)
			}
		}
	}
	if tune.Stats.RunHotTurns.Load() == turns {
		t.Error("no run site turned hot")
	}
}

// TestRunSitesKeyedByValues checks the bounds that the linear-cost proof asks of the records of run
// sites that are not free of the environment ((R2) and (R3) in its Setting), on every backend and
// in loaded programs: the walks of such a site evaluate its element a number of times linear in the
// input for each combination of the values of its key at a position, and look a key up in constant
// steps. Each case fits a budget linear in the input, and a mutation that breaks the bound makes it
// exceed the budget:
//   - walks in environments that hold equal values but were built apart share records; keyed by the
//     environment as an object (SkipKeyEnvObject), or without records, they do not;
//   - walks in environments that differ in a variable that the element binds and does not read
//     share the records of the positions after the binding, so a key that holds that variable stays
//     linear (the walks are value-free: a walk that builds values and joins the records of another
//     key part way copies the elements of the rest of the walk, which the bound leaves out; #300);
//   - a parse that makes a new key at every position looks each up in constant steps; looked up by
//     stepping through every record of the site (SkipScanKeys), the lookups cost the square.
func TestRunSitesKeyedByValues(t *testing.T) {
	t.Parallel()
	if !state.BudgetControlsEnabled {
		t.Skip("budget controls are unavailable in the reference build")
	}
	type mutant struct {
		mutation int
		off      bool // records off
	}
	cases := []struct {
		name, src, input string
		span             int // the run-site hot span, the engine's if 0
		mutants          []mutant
	}{
		{"equal environments built apart", `var m int
rule main = (a / [xy!?])* $$
rule a = { m := 1 } { m := 0 } w "!" / { m := 1 } { m := 0 } w "?"
rule w = ("x" { m == 0 } / "yy")*`, strings.Repeat("x", 1000), 0, []mutant{{state.SkipKeyEnvObject, false}, {0, true}}},
		{"a call that binds again the value of the last", "var n int = 0\nrule main = (x / [ab])* $$\nrule x = { n := 1 } r \"!\" { n := 0 }\nrule r = e*\nrule e = \"a\" { n == 1 } / \"b\"",
			strings.Repeat("ab", 500), 0, []mutant{{state.SkipKeyEnvObject, false}, {0, true}}},
		{"another value of a variable that the element only binds", `var k int
rule main = ({ k := k + 1 } !a "x")* $$
rule a = ("x" { k := 0 } / "yy")* "!"`, strings.Repeat("x", 1000), 0, []mutant{{state.SkipKeyEnvObject, false}, {0, true}}},
		{"a new key at every position", `var k int
rule main = ({ k := k + 1 } (a / [xy]))* $$
rule a = w "!" / w "?"
rule w = ("x" { k > 0 })*`, strings.Repeat("xy", 1000), 1, []mutant{{state.SkipScanKeys, false}}},
	}
	for _, c := range cases {
		prog := enginetest.MustCompile(t, c.src)
		if site := prog.NumSkipSites + prog.NumRunSites; prog.EnvFree(site) {
			t.Fatalf("%s: the run site is free of the environment", c.name)
		}
		data, err := prog.Marshal("", engine.CompiledParse)
		if err != nil {
			t.Fatal(err)
		}
		loaded, _, err := engine.LoadProgram(data)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range append([]mutant{{}}, c.mutants...) {
			// A walk that scans the keys of the records it passes does work that no event counts
			// (spec/runtime/parsing.md#compute-units): compute units cannot see it, so the parse fits
			// the budget, as the engine's does.
			mutated := m != mutant{} && m.mutation != state.SkipScanKeys
			o := func(b engine.Backend) engine.ParseOptions {
				return engine.ParseOptions{Backend: b, Limits: sxirruntime.Limits{Compute: 150 * uint64(len(c.input))},
					Tune: state.Tuning{RunHot: c.span, SkipMut: m.mutation, SkipOff: m.off}}
			}
			for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
				for _, p := range []*engine.Program{prog, loaded} {
					if p == loaded && b == engine.Closure {
						continue
					}
					_, err := p.ParseWith("main", c.input, o(b))
					if over := errors.Is(err, sxirruntime.ErrLimit); over != mutated {
						t.Errorf("%s, %s, loaded %v, mutant %+v: over the linear budget %v (%v)", c.name, b, p == loaded, m, over, err)
					}
				}
			}
		}
	}
}

// TestRunKeysValidated checks that a module holds the key of each run site that its instructions
// key by the variables, and that a key names declared variables, by increasing site, and binds
// only variables it holds: a module that breaks one is rejected on load, not run.
func TestRunKeysValidated(t *testing.T) {
	t.Parallel()
	var src string
	for _, g := range codegentest.RunValueGrammars {
		if g.Name == "bindings that a record restores" {
			src = g.Src
		}
	}
	prog := enginetest.MustCompile(t, src)
	m := *prog.Module()
	if len(m.RunKeys) == 0 {
		t.Fatal("no run key")
	}
	if err := program.ValidateModule(&m); err != nil {
		t.Fatal(err)
	}
	k := m.RunKeys[0]
	undeclared := slices.Index(m.Strings, "main")
	for _, c := range []struct {
		name string
		keys []bytecode.RunKeyInfo
		want string
	}{
		{"no key", nil, "has no run key"},
		{"site 0", []bytecode.RunKeyInfo{{Site: 0, Vars: k.Vars, Bind: k.Bind}, k}, "invalid run key site"},
		{"sites out of order", []bytecode.RunKeyInfo{k, k}, "invalid run key site"},
		{"an undeclared variable", []bytecode.RunKeyInfo{{Site: k.Site, Vars: append(slices.Clone(k.Vars), undeclared), Bind: k.Bind}}, "is not declared"},
		{"a binding it does not hold", []bytecode.RunKeyInfo{{Site: k.Site, Bind: k.Vars}}, "does not hold"},
	} {
		m.RunKeys = c.keys
		if err := program.ValidateModule(&m); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
