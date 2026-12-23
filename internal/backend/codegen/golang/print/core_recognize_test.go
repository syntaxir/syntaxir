package print_test

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	irbuild "syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// coreRecognizeCase builds the Core IR of the recognizer of the parser generated with Recognize,
// with the Core passes, verifying the module after each pass, and the decisions of the Flow passes on
// the functions of its rule table recRules (no terminal programs and no class runs there).
func coreRecognizeCase(name, mode string, g *print.Generator) (*coreGenCase, error) {
	rec, err := recognizerOf(g)
	if err != nil {
		return nil, err
	}
	c := &coreGenCase{name: name, mode: mode, table: "recRules", golden: recognizerGolden, gen: g}
	c.rules = append(append([]*common.Rule(nil), rec.View.RuleList...), rec.View.Twins...)
	m, err := irbuild.CoreFrom(rec.Elab, true)
	if err != nil {
		return nil, err
	}
	check := func(pass string, m *core.Module) {
		core.Analyze(m)
		if err := core.Verify(m); err != nil {
			c.passErrs = append(c.passErrs, fmt.Sprintf("after %s: %v", pass, err))
		}
	}
	c.origin = m.Origin
	if m, _, err = corepass.Run(m, corepass.RunOptions{Settings: settingsOf(g), Dump: check}); err != nil {
		return nil, err
	}
	c.m = m
	c.flow = flowRecordOf(g).decisions(c.table, g)
	return c, nil
}

// recognizerGenModes are the modes in which the Core IR of the recognizers is frozen.
var recognizerGenModes = []coreGenMode{
	{"lean", common.GenOptions{NoLimitControls: true, Recognize: true}},
	{"logical", common.GenOptions{Recognize: true}},
	{"controlled document", common.GenOptions{Recognize: true, Document: true}},
}

// recognizerCorpus is the corpus grammars of the recognizer freeze.
func recognizerCorpus(t *testing.T) []codegentest.Case {
	return append(append(codegentest.CorpusWithParsers(t), codegentest.CoreExtraGrammars...), recognizerKnownDifferences...)
}

// recognizerKnownDifferences are grammars where the Core IR guards differently from what the
// recognizers printed before they were printed from Flow IR: a capture that no predicate reads builds
// nothing in Core IR, so the class it captures can be a guarded class, and a rule that recovers has a
// class guard in Core IR that the printer did not write. Flow IR prints Core's guards, so the
// freeze holds them and checkCoreRecognizerDecisionsFrozen requires the guarded class.
var recognizerKnownDifferences = []codegentest.Case{
	{Name: "uncaptured class", Src: "rule main = (x:[a-z] \"1\" / \"b\") $$\n"},
	{Name: "recovering rule", Src: "rule main = x* $$\nrule x = (\"a\" \"b\") #recover(skip=[^;]*) / [0-9]\n"},
}

// checkCoreRecognizerDecisionsFrozen compares the decisions of the Core IR of the recognizers of the
// corpus with those frozen in testdata/decisions/recognizer, in each recognizer mode. The
// grammars of recognizerKnownDifferences must have a guarded class in the lean and the logical modes,
// and none in the one that charges budget steps. -update rewrites the golden (core_typed_decisions_test.go).
func checkCoreRecognizerDecisionsFrozen(t *testing.T) {
	recognizerGolden.freeze(t, recognizerGenModes, func(t *testing.T, mode coreGenMode) []*coreGenCase {
		corpus := recognizerCorpus(t)
		built := codegentest.MapParallel(len(corpus), func(i int) *coreGenCase {
			gc := corpus[i]
			gen, ok := coreGenerate(gc.Src, mode.opts)
			if !ok {
				return nil
			}
			if _, err := recognizerOf(gen); err != nil {
				return nil
			}
			c, err := coreRecognizeCase(gc.Name, mode.name, gen)
			if err != nil {
				t.Errorf("%s: %v", gc.Name, err)
				return nil
			}
			for _, known := range recognizerKnownDifferences {
				if known.Name != gc.Name {
					continue
				}
				want := 1
				if budgetForm(mode.opts) {
					want = 0
				}
				if got := len(c.flow.guarded); got != want {
					t.Errorf("%s: %d guarded classes, want %d", gc.Name, got, want)
				}
			}
			return c
		})
		var cases []*coreGenCase
		for _, c := range built {
			if c != nil {
				cases = append(cases, c)
			}
		}
		return cases
	}, func(t *testing.T, mode coreGenMode, _ []*coreGenCase, n *coreDecisionCounts) {
		lean := !budgetForm(mode.opts)
		if n.guards == 0 || n.scans == 0 || n.scopes == 0 || (n.guardedClasses > 0) != lean {
			t.Errorf("counts %+v", n)
		}
	})
}
