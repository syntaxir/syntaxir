package common_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// bindingGrammar binds string variables to values that are shorter than, longer than, equal to and
// different from the first byte on from the value held, to strings that the expression builds, to
// texts of the input, and in alternatives that fail after the binding.
const bindingGrammar = `type R = { N int; V string }
var v string
var w string
var n int
var b bool
rule main R = {v := "word"} xs:(item " "?)* $$ => R{N: len($xs), V: v}
rule item = {v := "word"} "E" / "S" {v := "wo"} / "L" {v := "wordword"} / "D" {v := "xord"} / "M" {v := "é😀"} / joined / span / undone / scalars
rule joined = "J" {v := v + "0"} {v := v + v} {w := v}
rule span = "P" t:word {v := text($t)} "," u:word {v := text($u)} {w := v}
rule undone = "U" {v := "longer than word"} "x" / "U" {v := "short"} {w := "y"} "y" / "U" {v != "short"}
rule scalars = "N" {n := n + 1} {b := n > 0}
rule word = [a-zé]+ #atomic`

var bindingInputs = []string{
	"E", "S", "L", "D", "M", "J", "Pab,ab", "Pab,cdefg", "Péé,é", "Ux", "Uy", "U", "N", "",
	"E S L D M J Pab,ab Ux Uy U N",
	// Many short bindings, so that a parse that the limit stops ends close to it.
	strings.Repeat("Pab,cdefg J ", 60),
}

// TestBindingUnitsAgree checks that a binding counts the same compute units in the engine, generated
// Go and generated TypeScript, node and typed parses alike: the bytes of the new string, whatever the
// variable holds (spec/runtime/parsing.md, Compute Units).
func TestBindingUnitsAgree(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated Go and TypeScript parsers")
	}
	codegentest.NeedsBudgetControls(t)
	actionUnitsAgree(t, "binding", bindingGrammar, bindingInputs)
}

// TestRunSiteBindingUnitsAgree checks that generated Go and TypeScript parsers count the units of the
// engine's parse where walks of a run site take records that set a string variable, and where a lookup
// compares the string that the key of a stored result holds, neither of which counts anything. The
// negative controls build the Go parsers against a library that counts the variables that a record
// sets, or the comparison of keys, and expect a difference, so the inputs reach both.
func TestRunSiteBindingUnitsAgree(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated Go and TypeScript parsers")
	}
	codegentest.NeedsBudgetControls(t)
	cases := []codegentest.Case{{
		Name: "strings that a record sets",
		Src: `var v string
rule main = (r "!" / "x")* $$
rule r = ("x" {v := "a string that a record holds"})*`,
		Inputs: []string{"x", "xx!", strings.Repeat("x", 200), strings.Repeat("x", 200) + "!" + strings.Repeat("x", 90)},
	}, {
		Name: "a string that the key of a memoized call holds",
		Src: `var v string
rule main = {v := "a string that a memo key holds"} (r "!" / r "?") $$
rule r = &{v != ""} "x"`,
		Inputs: []string{"x!", "x?"},
	}}
	const goBin = "go"
	// differs checks that the parsers built against a library with old replaced by changed in file
	// count units other than the engine's.
	differs := func(t *testing.T, file, old, changed string) {
		lib := codegentest.LibCopyWith(t, func(name, src string) string {
			if name != file {
				return src
			}
			if !strings.Contains(src, old) {
				t.Fatalf("libgo/%s has no %q", file, old)
			}
			return strings.Replace(src, old, changed, 1)
		}, nil)
		if ms := codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases, common.GenOptions{}, nil); len(ms) == 0 {
			t.Error("the library agrees with the engine")
		}
	}
	t.Run("go", func(t *testing.T) {
		t.Parallel()
		for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{}, nil) {
			t.Error(m)
		}
	})
	t.Run("go counting what a record sets", func(t *testing.T) {
		t.Parallel()
		differs(t, "skip_runs_lib.go", "func (p *Parser) bindVar(slot int, val any) { p.bind(slot, val) }",
			"func (p *Parser) bindVar(slot int, val any) { p.bindUnits(val); p.bind(slot, val) }")
	})
	t.Run("go counting the comparison of keys", func(t *testing.T) {
		t.Parallel()
		differs(t, "budget.go", "return ok && s == t\n", "return ok && len(s) == len(t) && p.compareText(s, t) == 0\n")
	})
	t.Run("typescript", func(t *testing.T) {
		node := tooltest.RequireNode(t)
		t.Parallel()
		for _, m := range codegentest.TSParsersUnitsMismatches(t, node, cases, common.GenOptions{}, nil) {
			t.Error(m)
		}
	})
}
