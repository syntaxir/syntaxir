package print_test

import (
	"runtime"
	"sync"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/driver"
	"syntaxir.dev/sxir/internal/driver/generate"
	irbuild "syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// typedCore builds the Core IR of the typed rules of the program that g prints, as the Go target
// builds the typed table (print.Decision.Sources), and runs the Core passes on it under the settings
// of g with the options o otherwise (corepass.Run).
func typedCore(g *print.Generator, o corepass.RunOptions) (*core.Module, error) {
	return typedCoreOf(checkedOf(g), settingsOf(g), o)
}

// typedCoreOf builds the Core IR of the typed rules of the checked program prog and runs the Core
// passes on it under the settings s with the options o otherwise, as typedCore does.
func typedCoreOf(prog irbuild.Program, s pass.Settings, o corepass.RunOptions) (*core.Module, error) {
	m, err := irbuild.CoreFrom(prog, true)
	if err != nil {
		return nil, err
	}
	core.Analyze(m)
	o.Settings = s
	m, _, err = corepass.Run(m, o)
	return m, err
}

// corePipelineMode is a generation form that the Core pipeline check runs the corpus under.
type corePipelineMode struct {
	name string
	opts common.GenOptions
}

// corePipelineDefault is the form that the default tier runs. The controlled document form keeps the
// limit controls and every optional pass on (no NoOpt), and so it runs the Document passes too. It
// stands for the other forms in the default tier; corePipelineLong runs those in the long tier.
var corePipelineDefault = []corePipelineMode{
	{"controlled document", common.GenOptions{Types: true, Document: true}},
}

// corePipelineLong holds the forms that only the long tier runs. With corePipelineDefault they are
// every form of the check.
var corePipelineLong = []corePipelineMode{
	{"lean", common.GenOptions{NoLimitControls: true, Types: true, TypedOnly: true}},
	{"lean observable", common.GenOptions{NoLimitControls: true, Types: true, TypedOnly: true, Observability: true}},
	{"logical", common.GenOptions{Types: true, TypedOnly: true}},
	{"lean boxed", common.GenOptions{NoLimitControls: true, Types: true, TypedOnly: true, NoOpt: []string{"text-dispatch", "field-compare"}}},
	{"lean without guarded classes", common.GenOptions{NoLimitControls: true, Types: true, TypedOnly: true, NoOpt: []string{"guarded-classes"}}},
	{"lean without terminals", common.GenOptions{NoLimitControls: true, Types: true, TypedOnly: true, NoOpt: []string{"terminals"}}},
	{"document", common.GenOptions{NoLimitControls: true, Types: true, Document: true}},
}

// TestCorePipelineVerifiesEveryPass runs the Core pipeline over the typed rules of every grammar of the
// corpus in the default form (corePipelineDefault), with the module verified after every pass, and
// checks that the verification gives the same Core IR. TestCorePipelineVerifiesEveryPassLong runs the
// other forms.
func TestCorePipelineVerifiesEveryPass(t *testing.T) {
	t.Parallel()
	verifyCorePipeline(t, corePipelineDefault)
}

// verifyCorePipeline runs the check of TestCorePipelineVerifiesEveryPass in each of the modes and logs
// the number of modules compared in each.
//
// The pipeline runs on the typed rules of every grammar of the corpus in every mode, and the module
// verifies after every pass and gives the same Core IR with or without verification between the passes
// (verification only reads).
func verifyCorePipeline(t *testing.T, modes []corePipelineMode) {
	cases := append(codegentest.CorpusWithParsers(t), codegentest.CoreExtraGrammars...)
	compared := make([]int, len(modes))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.GOMAXPROCS(0))
	for mi, mode := range modes {
		for _, c := range cases {
			wg.Go(func() {
				sem <- struct{}{}
				defer func() { <-sem }()
				pg, err := parseTest(c.Src)
				if err != nil {
					return
				}
				opts := mode.opts
				opts.Module = "example.com/p"
				settings, err := generate.Settings(opts)
				if err != nil {
					t.Fatalf("%s: %v", mode.name, err)
				}
				// The checked program that the generation compiled is what its Core steps elaborate the
				// typed table from.
				_, prog, err := generateGoChecked(pg, opts, driver.Options{}, nil)
				if err != nil {
					return
				}
				want, err := typedCoreOf(prog, settings, corepass.RunOptions{})
				if err != nil {
					t.Errorf("%s: %s: %v", mode.name, c.Name, err)
					return
				}
				if len(want.Rules) == 0 {
					return
				}
				got, err := typedCoreOf(prog, settings, corepass.RunOptions{VerifyEach: true})
				if err != nil {
					t.Errorf("%s: %s: %v", mode.name, c.Name, err)
					return
				}
				if a, b := core.Print(want, true), core.Print(got, true); a != b {
					t.Errorf("%s: %s: verifying between the passes changes the module", mode.name, c.Name)
					return
				}
				mu.Lock()
				compared[mi]++
				mu.Unlock()
			})
		}
	}
	wg.Wait()
	for mi, mode := range modes {
		t.Logf("%s: %d modules compared with the verification after every pass", mode.name, compared[mi])
		if compared[mi] == 0 {
			t.Errorf("%s: compared no module", mode.name)
		}
	}
}
