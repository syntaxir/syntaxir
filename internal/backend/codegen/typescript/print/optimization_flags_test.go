package print_test

import (
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/driver"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// tsModes are the ways a TypeScript parser is generated, which take different routes.
var tsModes = []struct {
	name string
	opts common.GenOptions
}{
	{"plain", common.GenOptions{NoLimitControls: true}},
	{"types", common.GenOptions{NoLimitControls: true, Types: true}},
	{"observability", common.GenOptions{NoLimitControls: true, Observability: true}},
	{"limits", common.GenOptions{}},
}

// tsExperiments turns on every experiment of the TypeScript printer: the settings that are off in
// every profile until their timed run decides them.
func tsExperiments() map[string]int {
	on := map[string]int{}
	for _, f := range pass.Flags() {
		if f.Experiment && f.Backends == pass.On(pass.BackendTypeScript) {
			on[f.Name] = 1
		}
	}
	return on
}

// TestOptimizationDisabledTSParity compares TypeScript parsers generated with an optimization off,
// or with the opt-in literal sharing or an experiment on (each alone and all together), with the engine of the default settings, in every mode of
// tsModes, and in the mode with limit controls also their units.
func TestOptimizationDisabledTSParity(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	var all []string
	for _, f := range pass.Flags() {
		if f.Kind != pass.KindStorage && !f.ChangesOutput {
			all = append(all, f.Name)
		}
	}
	sets := []struct {
		name  string
		noOpt []string
		set   map[string]int
	}{
		{"guards", []string{"guards"}, nil},
		{"scans", []string{"scans"}, nil},
		{"outline", []string{"outline"}, nil},
		{"plain-calls", []string{"plain-calls"}, nil},
		{"empty-scopes", []string{"empty-scopes"}, nil},
		{"direct-left-calls", []string{"direct-left-calls"}, nil},
		{"operator-terminals", []string{"operator-terminals"}, nil},
		{"concat-fusion", []string{"concat-fusion"}, nil},
		{"text-dispatch", []string{"text-dispatch"}, nil},
		{"method-sharing", []string{"method-sharing"}, nil},
		{"sparse-memo", []string{"sparse-memo"}, nil},
		{"ts-guarded-lengths", []string{"ts-guarded-lengths"}, nil},
		{"ts-lazy-fields", nil, map[string]int{"ts-lazy-fields": 1}},
		{"ts-carry-fields", nil, map[string]int{"ts-carry-fields": 1}},
		{"ts-shared-empty-fields", []string{"ts-shared-empty-fields"}, nil},
		{"ts-frame-reuse", []string{"ts-frame-reuse"}, nil},
		{"ts-pop-shrinks", []string{"ts-pop-shrinks"}, nil},
		{"ts-deep-calls", []string{"ts-deep-calls"}, nil},
		{"ts-owned-conversion", nil, map[string]int{"ts-owned-conversion": 1}},
		{"ts-packed-failures", nil, map[string]int{"ts-packed-failures": 1}},
		{"ts-settled-limit", nil, map[string]int{"ts-settled-limit": 1}},
		{"ts-growth-in-place", nil, map[string]int{"ts-growth-in-place": 1}},
		{"all", all, nil},
		{"ts-literal-sharing", nil, map[string]int{"ts-literal-sharing": 1}},
		{"ts-experiments", nil, tsExperiments()},
	}
	// The grammars of design record 083 hold the shapes of its settings, which the parity cases lack.
	cases := append(codegentest.FlagParityCases(), codegentest.EqualUnitsCases()...)
	for _, mode := range tsModes {
		for _, s := range sets {
			t.Run(mode.name+"/"+s.name, func(t *testing.T) {
				t.Parallel()
				o := mode.opts
				o.NoOpt, o.Opt = s.noOpt, s.set
				if o.NoLimitControls {
					codegentest.TSParsersCorpus(t, node, cases, o)
					return
				}
				// With limit controls, the units of each parse must be the engine's too: a setting
				// changes no units.
				for _, m := range codegentest.TSParsersUnitsMismatches(t, node, cases, o, nil) {
					t.Error(m)
				}
			})
		}
	}
}

// TestProfilesTSParity compares TypeScript parsers generated with each profile other than speed with
// the engine, in every mode of tsModes. The profiles set no flag that acts on TypeScript output
// today, but a profile selects flag values for every target, so the parsers must agree with the
// engine whatever the values are.
func TestProfilesTSParity(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	for _, name := range driver.Profiles()[1:] {
		for _, mode := range tsModes {
			t.Run(name+"/"+mode.name, func(t *testing.T) {
				t.Parallel()
				o := mode.opts
				o.Optimize = name
				codegentest.TSParsersCorpus(t, node, codegentest.FlagParityCases(), o)
			})
		}
	}
}

// TestOptimizationDisabledTSNegativeControl shows that the comparison of the test above, the one
// of TSParsersCorpus with the engine, notices a parser that is wrong: with the guards off and a
// literal of the grammar changed in the generated code, results differ from the engine's, and
// without the change they do not.
func TestOptimizationDisabledTSNegativeControl(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	for _, mode := range tsModes {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			o := mode.opts
			o.NoOpt = []string{"guards"}
			cases := codegentest.FlagParityCases()
			if got := codegentest.TSParsersMismatches(t, node, cases, o, nil); len(got) != 0 {
				t.Fatalf("the unchanged parsers differ from the engine's results:\n%s", got[0])
			}
			var changed atomic.Bool
			mutate := func(src string) string {
				out := strings.ReplaceAll(src, `"while"`, `"whilx"`)
				if out != src {
					changed.Store(true)
				}
				return out
			}
			got := codegentest.TSParsersMismatches(t, node, cases, o, mutate)
			if !changed.Load() {
				t.Fatal(`the generated code has no literal "while" to change: the control proves nothing`)
			}
			if len(got) == 0 {
				t.Errorf("a parser with a changed literal gives the results of the engine")
			}
		})
	}
}
