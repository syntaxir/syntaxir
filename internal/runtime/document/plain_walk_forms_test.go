//go:build !sxir_budget_controls_reference

package document_test

import (
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestOrdinaryAndStreamParsesWalkWithAndWithoutValues checks that parses without a Document, of a text and
// of a stream, evaluate a rule and its value-free twin where a Document evaluates the rule alone ("Evaluations
// of Rules" in spec/runtime/parsing.md): in the cases of codegentest.SiteRecordCases that name it, a walk
// without values takes the record of a walk with values, and in those of codegentest.BelowMinimumCases
// that name it, both kinds of walk evaluate the element at one position. The sites turn hot after one
// position walked twice. The tests of the Documents of the same cases check that neither happens there.
func TestOrdinaryAndStreamParsesWalkWithAndWithoutValues(t *testing.T) {
	const head = "@start\nrule main = "
	for _, b := range siteRecordBackends {
		for _, stream := range []bool{false, true} {
			kind := "text"
			if stream {
				kind = "stream"
			}
			// parser returns a parse with a tuning, of a stream whose one element is the text if stream.
			parser := func(t *testing.T, grammar string) func(text string, tune state.Tuning) {
				if !stream {
					prog := mustCompile(t, grammar)
					return func(text string, tune state.Tuning) {
						_, _ = prog.ParseWith("main", text, ParseOptions{Backend: b, Tune: tune})
					}
				}
				if strings.Count(grammar, head) != 1 {
					t.Fatalf("the grammar does not begin its start rule with %q", head)
				}
				prog := mustCompile(t, strings.Replace(grammar, head, "@start\nrule main = whole* #stream\nrule whole = ", 1))
				return func(text string, tune state.Tuning) {
					_ = prog.ParseStreamWith("main", strings.NewReader(text), func(value.Node) error { return nil }, ParseOptions{Backend: b, Tune: tune})
				}
			}
			cases := 0
			for _, c := range codegentest.SiteRecordCases {
				if !c.Takes.ValueFree {
					continue
				}
				cases++
				t.Run(c.Name+"/"+kind+"/"+b.String(), func(t *testing.T) {
					var stats state.HotStats
					parse, text := parser(t, c.Grammar), c.Text
					parse(text, state.Tuning{RunHot: 1, Stats: &stats})
					for _, e := range c.Edits {
						text = text[:e.Start] + e.Text + text[e.End:]
						parse(text, state.Tuning{RunHot: 1, Stats: &stats})
					}
					if stats.ValueFreeHits.Load() == 0 {
						t.Error("no walk without values takes the record of a walk with values")
					}
				})
			}
			for _, c := range codegentest.BelowMinimumCases() {
				if !c.Both {
					continue
				}
				cases++
				t.Run(c.Name+"/"+kind+"/"+b.String(), func(t *testing.T) {
					visits := map[state.SkipVisitKey]int{}
					parser(t, c.Grammar)(c.Text, state.Tuning{RunHot: 1, Visits: visits})
					for k := range visits {
						k.Build = !k.Build
						if visits[k] > 0 {
							return
						}
					}
					t.Error("walks with values and walks without them evaluate no position of a site in common")
				})
			}
			if cases != 3 {
				t.Errorf("%d cases, want the two of SiteRecordCases and the one of BelowMinimumCases", cases)
			}
		}
	}
}
