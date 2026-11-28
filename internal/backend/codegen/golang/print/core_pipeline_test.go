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

// The pipeline runs on the typed rules of every grammar of the corpus in every mode, and the module
// verifies after every pass and gives the same Core IR with or without verification between the passes
// (verification only reads).
func TestCorePipelineVerifiesEveryPass(t *testing.T) {
	t.Parallel()
	modes := []struct {
		name string
		opts common.GenOptions
	}{
		{"lean", common.GenOptions{NoLimitControls: true, Types: true, TypedOnly: true}},
		{"lean observable", common.GenOptions{NoLimitControls: true, Types: true, TypedOnly: true, Observability: true}},
		{"logical", common.GenOptions{Types: true, TypedOnly: true}},
		{"controlled document", common.GenOptions{Types: true, Document: true}},
		{"lean boxed", common.GenOptions{NoLimitControls: true, Types: true, TypedOnly: true, NoOpt: []string{"text-dispatch", "field-compare"}}},
		{"lean without guarded classes", common.GenOptions{NoLimitControls: true, Types: true, TypedOnly: true, NoOpt: []string{"guarded-classes"}}},
		{"lean without terminals", common.GenOptions{NoLimitControls: true, Types: true, TypedOnly: true, NoOpt: []string{"terminals"}}},
		{"document", common.GenOptions{NoLimitControls: true, Types: true, Document: true}},
	}
	cases := append(codegentest.CorpusWithParsers(t), codegentest.CoreExtraGrammars...)
	compared := 0
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.GOMAXPROCS(0))
	for _, mode := range modes {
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
				compared++
				mu.Unlock()
			})
		}
	}
	wg.Wait()
	if compared < 500 {
		t.Fatalf("compared %d modules", compared)
	}
}
