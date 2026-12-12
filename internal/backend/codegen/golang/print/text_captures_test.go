package print_test

import (
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestTextCapturesUnits compares the generated Go parsers with the engine on the text-capture cases
// (codegentest.TextCaptureCases): the results, expectations and compute units of the node parse, the
// typed parse, the recognition and, for the stream grammar, the stream parse; the same with
// missing-token insertion, which runs on the tables with insertion; and the typed values, of the
// typed parsers and of the route that converts the Node results. A text capture calls the twin of
// the rule whose value it builds on every backend, so every count is the engine's.
func TestTextCapturesUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := codegentest.TextCaptureCases()
	// A positive limit of missing tokens is a configuration error for a grammar without #missing, so
	// only the grammars with #missing are compared with one; "configuration error" checks that the
	// others reject it.
	var inserting, others []codegentest.Case
	for _, c := range cases {
		if codegentest.InsertsMissing(t, c) {
			inserting = append(inserting, c)
		} else {
			others = append(others, c)
		}
	}
	t.Run("units", func(t *testing.T) {
		t.Parallel()
		for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{}, nil) {
			t.Error(m)
		}
	})
	t.Run("insertion", func(t *testing.T) {
		t.Parallel()
		for _, m := range codegentest.GeneratedParsersInsertionMismatches(t, goBin, inserting, common.GenOptions{Types: true}, 2, nil) {
			t.Error(m)
		}
	})
	t.Run("configuration error", func(t *testing.T) {
		t.Parallel()
		// The engine ignores the limit for a grammar without #missing, so every input differs in
		// both position units, and each difference must be the generated parser's configuration error.
		const msg = "the grammar of this parser has no #missing: a positive missing token limit needs a grammar that uses #missing"
		inputs := 0
		for _, c := range others {
			inputs += len(c.Inputs)
		}
		ms := codegentest.GeneratedParsersInsertionMismatches(t, goBin, others, common.GenOptions{}, 2, nil)
		if inputs == 0 || len(ms) != 2*inputs {
			t.Errorf("%d differences for %d inputs of grammars without #missing, want one for each in each position unit", len(ms), inputs)
		}
		for _, m := range ms {
			if !strings.Contains(m, msg) {
				t.Errorf("a grammar without #missing took a positive limit: %s", m)
			}
		}
	})
	t.Run("types", func(t *testing.T) {
		t.Parallel()
		for _, m := range codegentest.GeneratedTypesMismatches(t, goBin, cases, codegentest.ConvertRoute(), nil, len(cases)) {
			t.Error(m)
		}
		for _, m := range codegentest.GeneratedTypesInsertionMismatches(t, goBin, inserting, codegentest.ConvertRoute(), 2, len(inserting)) {
			t.Error(m)
		}
	})
}

// TestTextCapturesAreNoSetting checks that text captures are semantics, not an optimization: the
// generation of codegentest.TextCaptures, with the bisection limit before every decision, asks no
// decision of text-captures, and its typed parser still holds the ranges of the text captures and
// reads their text (p.Text).
func TestTextCapturesAreNoSetting(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	g, err := parser.Parse(codegentest.TextCaptures)
	if err != nil {
		t.Fatal(err)
	}
	limit := 0
	var log strings.Builder
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Types: true, TypedOnly: true, Debug: common.Debug{OptBisectLimit: &limit, Output: &log}})
	if err != nil {
		t.Fatal(err)
	}
	if d := regexp.MustCompile(`opt-bisect: \d+ (run|skip) [\w-]+/text-captures\b.*`).FindString(log.String()); d != "" {
		t.Errorf("the generation decides text-captures: %s", d)
	}
	if !strings.Contains(log.String(), "opt-bisect: ") {
		t.Fatal("the generation logs no decision, so the log proves nothing")
	}
	if n := strings.Count(string(code), "p.Text("); n == 0 {
		t.Error("the typed parser with every optimization off reads no range as text")
	}
}
