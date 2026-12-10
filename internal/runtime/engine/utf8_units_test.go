//go:build !sxir_budget_controls_reference

package engine

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// utf8UnitCases are parses of inputs with multi-byte characters and invalid bytes. Their units are
// characters: a grammar that consumes the whole input charges one unit for each character, and an invalid
// byte one unit of its own, which is what utf8.RuneCountInString counts. The offsets of the window differ
// from these counts, so a machine that charges the offset difference, or the bytes of a character, fails.
var utf8UnitCases = []struct {
	name, grammar string
	inputs        []string
	// twin is set when the grammar matches every character, so that its ASCII twin parses alike.
	twin bool
}{
	{"any character", "rule main = t:.+ $$", []string{"日本語", "é😀a", "a\xffb", "\xff\xfe", "e\u0301x"}, true},
	{"literal then any", "rule main = \"é\" t:.+ $$", []string{"éaé日", "é😀"}, false},
	{"class of non-ASCII", "rule main = t:[à-ü]+ $$", []string{"àéü", "éé"}, false},
	{"repeated literal", "rule main = (\"日\" / \"本\" / .)+ $$", []string{"日本日語", "日 x"}, false},
	{"bounded scans", "rule main = w \"-\" w $$\nrule w = .#repeat(1,3) #atomic", []string{"日本-😀a", "é-日本語"}, true},
}

// utf8UnitBackends returns, for the grammar, the string route of each engine (the closure engine and the
// two bytecode machines), as chargeRun functions with the compute limit.
func utf8UnitBackends(t *testing.T, grammar string) []chargeBackend {
	t.Helper()
	prog := mustCompile(t, grammar)
	var out []chargeBackend
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		out = append(out, chargeBackend{fmt.Sprintf("string/%s", b), func(in string, limit uint64) string {
			o := ParseOptions{Backend: b, Unit: input.CodePoints, Expectations: true, Limits: sxirruntime.Limits{Compute: limit}}
			_, err := prog.ParseWith("", in, o)
			return limitReportOf(err)
		}})
	}
	return out
}

// TestUTF8UnitsAgreeAcrossRoutes checks that every route and both engines charge a multi-byte input the
// same units as the closure engine's string route, the reference of the charge agreement tests.
func TestUTF8UnitsAgreeAcrossRoutes(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	for _, c := range utf8UnitCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			backends := utf8UnitBackends(t, c.grammar)
			for _, in := range c.inputs {
				want := chargeTotal(backends[0].run, in)
				if want == 0 {
					t.Fatalf("%s on %q: the reference parse has no units", backends[0].name, in)
				}
				for _, b := range backends[1:] {
					if got := chargeTotal(b.run, in); got != want {
						t.Errorf("%s on %q: %d units, the reference %s charges %d", b.name, in, got, backends[0].name, want)
					}
				}
			}
		})
	}
}

// TestUTF8UnitsCountCharactersNotBytes checks that the units of a grammar of classes and any-character
// steps depend on the characters of the input, not on their bytes: a multi-byte input charges the units of
// the ASCII input with the same number of characters, on every engine.
func TestUTF8UnitsCountCharactersNotBytes(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	for _, c := range utf8UnitCases {
		if !c.twin {
			continue // a literal of a multi-byte character changes the parse of its ASCII twin
		}
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			backends := utf8UnitBackends(t, c.grammar)
			for _, in := range c.inputs {
				twin := asciiTwin(in)
				want := chargeTotal(backends[0].run, twin)
				for _, b := range backends {
					if got := chargeTotal(b.run, in); got != want {
						t.Errorf("%s on %q: %d units, its ASCII twin %q charges %d", b.name, in, got, twin, want)
					}
				}
			}
		})
	}
}

// asciiTwin returns the string of one 'a' for each character of s, where an invalid byte counts as one
// character, as utf8.RuneCountInString counts it.
func asciiTwin(s string) string {
	return strings.Repeat("a", utf8.RuneCountInString(s))
}

// TestUTF8UnitsPublishCharacterPositions checks that a node over a multi-byte input begins at 0 and ends at
// its character count in the unit, on the string route of each engine.
func TestUTF8UnitsPublishCharacterPositions(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	const grammar = "rule main = t:.+ $$"
	prog := mustCompile(t, grammar)
	for _, in := range []string{"日本語", "é😀a", "a\xffb", "éx"} {
		want := utf8.RuneCountInString(in)
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			n, err := prog.ParseWith("", in, ParseOptions{Backend: b, Unit: input.CodePoints})
			if err != nil {
				t.Fatalf("%s on %q: %v", b, in, err)
			}
			tn := n.Field("t").(*value.Node)
			if tn.Start() != 0 || tn.End() != want {
				t.Errorf("%s on %q: node [%d,%d), want [0,%d)", b, in, tn.Start(), tn.End(), want)
			}
		}
	}
}

// TestUTF8UnitsStreamRoute checks the reader route: a stream of a multi-byte input charges the units of
// the string route of the same grammar, on the closure engine and on each bytecode machine.
func TestUTF8UnitsStreamRoute(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	const grammar = "rule main = (.)* #stream $$"
	prog := mustCompile(t, grammar)
	ref := chargeBackend{"string/closure", func(in string, limit uint64) string {
		_, err := prog.ParseWith("", in, ParseOptions{Backend: Closure, Unit: input.CodePoints, Expectations: true, Limits: sxirruntime.Limits{Compute: limit}})
		return limitReportOf(err)
	}}
	for _, in := range []string{"日本語", "é😀a", "a\xffb", "\xff\xfe", "e\u0301x"} {
		want := chargeTotal(ref.run, in)
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			run := func(in string, limit uint64) string {
				o := ParseOptions{Backend: b, Unit: input.CodePoints, Limits: sxirruntime.Limits{Compute: limit}}
				return limitReportOf(prog.ParseStreamWith("main", strings.NewReader(in), func(*value.Node) error { return nil }, o))
			}
			if got := chargeTotal(run, in); got != want {
				t.Errorf("reader/%s on %q: %d units, the string route charges %d", b, in, got, want)
			}
		}
	}
}
