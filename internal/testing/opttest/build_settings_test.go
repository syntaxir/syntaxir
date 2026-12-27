package opttest

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// TestBuildSettingsKeepTheEngines checks the optimizations that a build decides on the engines: those
// of the build of the Core IR (pass.KindBuild), those of the Action module that act on the engines
// (pass.KindActionPass) and those of the build of an engine's parser (pass.KindBackend): with each
// turned off, the closure engine and both VMs parse, recognize and parse as a Document every input
// of the corpus with the result and the units of the default build. The generated parsers are compared with the engine under each flag by the tests of
// the generators (TestOptimizationDisabledParity and TestOptimizationDisabledTSParity).
func TestBuildSettingsKeepTheEngines(t *testing.T) {
	t.Parallel()
	var flags []pass.Flag
	for _, f := range pass.Flags() {
		if f.Kind == pass.KindBuild || (f.Kind == pass.KindActionPass || f.Kind == pass.KindBackend) && f.Backends&pass.Engines != 0 {
			flags = append(flags, f)
		}
	}
	if len(flags) == 0 {
		t.Fatal("no optimization of kind build or backend is registered")
	}
	cases := Corpus()
	defaults := make([]string, len(cases))
	for i, c := range cases {
		defaults[i] = engineRuns(t, c, pass.Settings{})
	}
	for _, f := range flags {
		t.Run(f.Name, func(t *testing.T) {
			t.Parallel()
			s, err := pass.Settings{}.With(f.Name, 0)
			if err != nil {
				t.Fatal(err)
			}
			for i, c := range cases {
				if got := engineRuns(t, c, s); got != defaults[i] {
					t.Errorf("%s: with %s off the engines differ from the default build\n default %s\n off     %s", c.Name, f.Name, defaults[i], got)
				}
			}
		})
	}
}

// engineRuns returns the results and the units of every engine on every input of the case, compiled
// with the settings s, of a traced parse with the number of its events, and of a Document on every
// engine with its statistics, before and after an edit.
func engineRuns(t *testing.T, c codegentest.Case, s pass.Settings) string {
	t.Helper()
	prog := compileCase(t, c, s)
	var out []byte
	for _, in := range c.Inputs {
		for _, b := range enginesRun {
			for _, run := range engineRun(prog, in, b) {
				out = fmt.Appendf(out, "\n%q %v %s", in, b, run)
			}
		}
	}
	return string(out)
}

// enginesRun lists the engines whose results engineRuns returns.
var enginesRun = []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative}

// compileCase compiles the grammar of c under s.
func compileCase(t *testing.T, c codegentest.Case, s pass.Settings) *engine.Program {
	t.Helper()
	g, err := compiletest.Parse(c.Src)
	if err != nil {
		t.Fatalf("%s: %v", c.Name, err)
	}
	prog, err := entry.Compile(g, entry.Options{Settings: s})
	if err != nil {
		t.Fatalf("%s: %v", c.Name, err)
	}
	return prog
}

// engineRun returns what engineRuns records of one input on one engine: a line for each parse.
func engineRun(prog *engine.Program, in string, b engine.Backend) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	for _, recognize := range []bool{false, true} {
		var units sxirruntime.ComputeReport
		n, err := prog.ParseWith("", in, engine.ParseOptions{Backend: b, Expectations: true, Recognize: recognize, ComputeReport: &units})
		add("recognize=%t: %s units=%d", recognize, codegentest.ResultJSON(n, err), units.Units)
	}
	var units sxirruntime.ComputeReport
	events := 0
	n, err := prog.ParseWith("", in, engine.ParseOptions{Backend: b, Expectations: true, ComputeReport: &units, Trace: func(engine.TraceEvent) { events++ }})
	add("traced: %s units=%d events=%d", codegentest.ResultJSON(n, err), units.Units, events)
	d, err := prog.NewDocumentWith("", in, engine.ParseOptions{Backend: b})
	if err != nil {
		add("document: %v", err)
		return out
	}
	n, err = d.Parse()
	add("document: %s %+v", codegentest.ResultJSON(n, err), d.Stats())
	if err := d.Edit(0, 0, in); err == nil {
		n, err := d.Parse()
		add("document edited: %s %+v", codegentest.ResultJSON(n, err), d.Stats())
	}
	return out
}
