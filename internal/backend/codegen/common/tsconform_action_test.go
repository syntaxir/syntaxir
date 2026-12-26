package common_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code/exec/conform"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/internal/testing/tsconformtest"
)

// What action expressions make, of the conformance suite on the TypeScript library: the elements gathered on the
// parser's stack for lists and tuples, and the values made. The printer prints act.push, act.pushAll,
// act.made, action.kids, action.created and the two drops, and the suite runs that printed code. It prints neither
// action.elemsAbove nor action.keep: the TypeScript target of Exec IR (tsTarget.Op in
// internal/backend/codegen/typescript/print/exec_lib.go) has no implementation of them and panics on them,
// which print.OperationMethods reports as unprinted (TestTypeScriptConformancePrintedOps). The bindings run
// those two on the library's own stack methods (kids, and the stack itself).

type tsActionFamily struct {
	name   string
	ops    []string
	cases  func() []conform.Case
	random func(name string, rng *rand.Rand, n int) conform.Case
}

var tsActionFamilies = []tsActionFamily{
	{"gathered", conform.GatheredOps, conform.GatheredCases, conform.RandomGathered},
	{"made", conform.MadeOps, conform.MadeCases, conform.RandomMade},
}

func tsActionRun(r tsconformtest.Runner, fam tsActionFamily, controlled bool, lib tsConformLibrary, seeds, n int) tsConformResult {
	s := conform.Suite{Name: fmt.Sprint("typescript ", fam.name, " (controlled=", controlled, ")"), Ops: append(append([]string{}, fam.ops...), budgetOps(controlled)...), Free: tsActionFree(controlled)}
	return tsConformRunCases(r, withLibOptions(tsconformtest.Action(controlled), lib), s, fam.cases(), seeds, func(seed int) conform.Case {
		return fam.random(fmt.Sprint("random_", seed), rand.New(rand.NewPCG(uint64(seed), 13)), n)
	})
}

// tsActionFree are the operations that count no compute units: gathering and dropping the values of an
// action are no events, and the action counts the elements it builds (units.items, units.since).
func tsActionFree(controlled bool) []string {
	if !controlled {
		return nil
	}
	return []string{"act.pushAll", "action.dropKids", "action.elemsAbove", "action.keep", "action.dropCreated"}
}

func TestTypeScriptConformanceAction(t *testing.T) {
	node := tooltest.RequireNode(t)
	seeds := 300
	if testing.Short() {
		seeds = 30
	}
	for _, lib := range tsConformLibs(t) {
		for _, fam := range tsActionFamilies {
			for _, controlled := range []bool{false, true} {
				t.Run(fmt.Sprint(lib.name, "/", fam.name, "/controlled=", controlled), func(t *testing.T) {
					runner := tsconformtest.Runner{Session: tsconformtest.StartFor(t, node, lib.src, lib.settings)}
					res := tsActionRun(runner, fam, controlled, lib, seeds, 120)
					if res.ran < seeds {
						t.Fatalf("only %d cases ran", res.ran)
					}
					tsReport(t, res)
				})
			}
		}
	}
}

// TestTypeScriptConformanceActionDetectsMutants is the negative control of TestTypeScriptConformanceAction.
// The printed operations have mutants of their printed text; the library's own functions pushAll, kids and
// dropAbove have source mutants (kids is also what action.elemsAbove runs on).
func TestTypeScriptConformanceActionDetectsMutants(t *testing.T) {
	node := tooltest.RequireNode(t)
	libMutants := []tsMutant{
		{name: "pushAll pushes nothing", sig: "pushAll(items: Items)", old: "stack.push(it);", new: "void it;"},
		{name: "pushAll pushes the first element", sig: "pushAll(items: Items)", old: "for (const it of items) stack.push(it);", new: "for (const _ of items) stack.push(items[0]!);"},
		{name: "pushAll counts the elements it pushes", sig: "pushAll(items: Items)", old: "for (const it of items) stack.push(it);", new: "for (const it of items) {\n        this.p.units++;\n        stack.push(it);\n      }", charges: true, controlled: true},
		{name: "kids leaves the elements", sig: "kids(base: number): (Node | null)[]", old: "const ks = this.kidStack.slice(base);\n    this.pk.kids = truncatePeak(this.kidStack, base, this.pk.kids);", new: "const ks = this.kidStack.slice(base);"},
		{name: "kids takes one element too many", sig: "kids(base: number): (Node | null)[]", old: "const ks = this.kidStack.slice(base);\n    this.pk.kids = truncatePeak(this.kidStack, base, this.pk.kids);", new: "const ks = this.kidStack.slice(base);\n    this.pk.kids = truncatePeak(this.kidStack, Math.max(base - 1, 0), this.pk.kids);"},
		{name: "elemsAbove counts a unit for each element", sig: "elemsAbove(base: number)", old: "return this.kids(base);", new: "this.units += this.kidStack.length - base;\n    return this.kids(base);", charges: true, controlled: true},
		{name: "dropKids drops one fewer", sig: "dropAbove(values: unknown[], base: number, peak: number)", old: "truncatePeak(values, base, peak);", new: "truncatePeak(values, Math.min(base + 1, values.length), peak);"},
		{name: "dropAbove counts the values it drops", sig: "dropAbove(values: unknown[], base: number, peak: number)", old: "return truncatePeak(values, base, peak);", new: "this.units += values.length - base;\n    return truncatePeak(values, base, peak);", charges: true, controlled: true},
	}
	for _, m := range libMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			runner := tsconformtest.Runner{Session: tsconformtest.Start(t, node, tsMutate(t, m))}
			detected := false
			for _, fam := range tsActionFamilies {
				res := tsActionRun(runner, fam, m.controlled, tsConformLibs(t)[0], 150, 120)
				if len(res.fails) > 0 {
					detected = true
					t.Logf("detected: %v", strings.SplitN(res.fails[0].Error(), "\ncase:", 2)[0])
					break
				}
			}
			if !detected {
				t.Fatal("the suite did not notice")
			}
		})
	}
	printedMutants := []tsPrintedMutant{
		{name: "act.push pushes nothing", method: "op_act_push", old: "this.kidStack.push(p1);", new: "void p1;"},
		{name: "act.push pushes the null element", method: "op_act_push", old: "push(p1)", new: "push(null)"},
		{name: "action.kids is one more", method: "op_action_kids", old: "this.kidStack.length", new: "this.kidStack.length + 1"},
		{name: "act.made records nothing", method: "op_act_made", old: "this.created.push(p1);", new: "void p1;"},
		{name: "action.created is one more", method: "op_action_created", old: "this.created.length", new: "this.created.length + 1"},
		{name: "action.dropCreated is ignored", method: "op_action_dropCreated", old: "this.pk.created = this.dropAbove(this.created, p0, this.pk.created);", new: "void p0;"},
		{name: "action.dropKids is ignored", method: "op_action_dropKids", old: "this.pk.kids = this.dropAbove(this.kidStack, p0, this.pk.kids);", new: "void p0;"},
		{name: "action.dropKids drops one fewer", method: "op_action_dropKids", old: "this.kidStack, p0", new: "this.kidStack, p0 + 1"},
		{name: "act.pushAll pushes through a wrong context", method: "op_act_pushAll", old: "p0.pushAll(p1);", new: "p0.pushAll(itemsArray(p1).slice(1));"},
	}
	for _, m := range printedMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			runner := tsconformtest.Runner{Session: tsconformtest.StartSources(t, node, tsPrintedSources(t, m))}
			for _, fam := range tsActionFamilies {
				res := tsActionRun(runner, fam, false, tsConformLibs(t)[0], 150, 120)
				if len(res.fails) > 0 {
					t.Logf("detected: %v", strings.SplitN(res.fails[0].Error(), "\ncase:", 2)[0])
					return
				}
			}
			t.Fatal("the suite did not notice")
		})
	}
}
