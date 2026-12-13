package print

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestLibNodesEqualComparesValues holds the TypeScript library's comparison of step results to the
// engine's: two trees are equal by their values, whatever their fresh flags say about whether the
// rule that made a node may still change it, and unequal where a value differs. As a negative
// control, the library whose comparison also takes fresh into account fails it.
func TestLibNodesEqualComparesValues(t *testing.T) {
	node := tooltest.RequireNode(t)
	// go test runs in the package directory, from which libDir leads to the library.
	source, err := os.ReadFile(filepath.Join(libDir, tsLibFileName))
	if err != nil {
		t.Fatal(err)
	}
	// The library calls the helpers of the budget module, which the generator places before it.
	helpers, err := os.ReadFile(filepath.Join(libDir, "budget.ts"))
	if err != nil {
		t.Fatal(err)
	}
	run := func(lib string) (string, error) {
		path := filepath.Join(t.TempDir(), "nodes_equal.ts")
		if err := os.WriteFile(path, []byte(string(helpers)+lib+nodesEqualTypeScriptTest), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := tooltest.NodeCombinedOutput(t, node, filepath.Dir(path), filepath.Base(path))
		return string(out), err
	}
	if out, err := run(string(source)); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	const cmp = "a.text !== b.text || "
	if !strings.Contains(string(source), cmp) {
		t.Fatalf("the library has no %q", cmp)
	}
	if out, err := run(strings.Replace(string(source), cmp, cmp+"a.fresh !== b.fresh || ", 1)); err == nil {
		t.Errorf("the library whose comparison takes fresh into account passes:\n%s", out)
	}
}

const nodesEqualTypeScriptTest = `

const p = new Parser(mkGrammar(100_000, true, false), "", CodePoints, 1, 100);
const term = (fresh: boolean, text = "a") => new Node("string", "", 0, 1, text, noNodes, noFields, fresh, true);
const tree = (fresh: boolean, kid: Node) => new Node("tuple", "", 0, 1, "", [kid], noFields, fresh, false);
const eq = (a: Node, b: Node) => p.nodesEqual(a, b, { n: 100 });
const cases: [string, boolean, boolean][] = [
  ["a fresh terminal and a final one", eq(term(true), term(false)), true],
  ["trees whose terminals differ in fresh only", eq(tree(false, term(true)), tree(false, term(false))), true],
  ["a fresh tree and a final one", eq(tree(true, term(true)), tree(false, term(true))), true],
  ["terminals of other texts", eq(term(false, "a"), term(false, "b")), false],
  ["trees whose terminals differ in text", eq(tree(false, term(true, "a")), tree(false, term(true, "b"))), false],
];
for (const [name, got, want] of cases) {
  if (got !== want) {
    throw new Error(name + ": nodesEqual is " + got + ", want " + want);
  }
}
`

// TestLibNodesEqualSharedListValues holds the TypeScript library's count of pairs where two results
// hold one value to the engine's (pkg/runtime/libgo TestSharedListValueCrossesCap): a list value or
// a tuple value has no identity in the language, so the comparison visits it by its parts even when
// both trees hold the same one, while a shared node costs no pair. A tuple node over one shared list
// value of 62 empty list values is 64 pairs and equal under the cap, of 63 such elements 65 pairs and
// different. As a negative control, the library that takes a shared list value as one value fails it.
func TestLibNodesEqualSharedListValues(t *testing.T) {
	node := tooltest.RequireNode(t)
	source, err := os.ReadFile(filepath.Join(libDir, tsLibFileName))
	if err != nil {
		t.Fatal(err)
	}
	helpers, err := os.ReadFile(filepath.Join(libDir, "budget.ts"))
	if err != nil {
		t.Fatal(err)
	}
	run := func(lib string) (string, error) {
		path := filepath.Join(t.TempDir(), "shared_lists.ts")
		if err := os.WriteFile(path, []byte(string(helpers)+lib+sharedListValuesTypeScriptTest), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := tooltest.NodeCombinedOutput(t, node, filepath.Dir(path), filepath.Base(path))
		return string(out), err
	}
	if out, err := run(string(source)); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	const guard = " && (a === null || a.type !== typeListValue && a.type !== typeTupleValue)"
	if !strings.Contains(string(source), guard) {
		t.Fatalf("the library has no %q", guard)
	}
	if out, err := run(strings.Replace(string(source), guard, "", 1)); err == nil {
		t.Errorf("the library that takes a shared list value as one value passes:\n%s", out)
	}
}

const sharedListValuesTypeScriptTest = `

const p = new Parser(mkGrammar(100_000, true, false), "", CodePoints, 1, 100);
const listOf = (n: number) => {
  const elems: Node[] = [];
  for (let i = 0; i < n; i++) {
    elems.push(new Node(typeListValue, "", i, i, "", noNodes, noFields, false, false));
  }
  return new Node(typeListValue, "", 0, n, "", elems, noFields, false, false);
};
const over = (kid: Node) => new Node("tuple", "", 0, 2, "", [kid], noFields, false, false);
const compare = (a: Node, b: Node): [boolean, number] => {
  const budget = { n: CANONICAL_PAIR_CAP };
  const eq = p.nodesEqual(a, b, budget);
  return [eq, CANONICAL_PAIR_CAP - budget.n];
};
const at62 = listOf(62), at63 = listOf(63);
const term = new Node("string", "", 0, 1, "a", noNodes, noFields, false, true);
const inner = new Node("tuple", "", 0, 1, "", [term], noFields, false, false);
const cases: [string, [boolean, number], boolean, number][] = [
  ["a shared list value of 62 lists", compare(over(at62), over(at62)), true, 64],
  ["a shared list value of 63 lists", compare(over(at63), over(at63)), false, 65],
  ["a shared tuple node", compare(over(inner), over(inner)), true, 1],
];
for (const [name, [eq, pairs], wantEq, wantPairs] of cases) {
  if (eq !== wantEq || pairs !== wantPairs) {
    throw new Error(name + ": nodesEqual is " + eq + " after " + pairs + " pairs, want " + wantEq + " after " + wantPairs);
  }
}
`
