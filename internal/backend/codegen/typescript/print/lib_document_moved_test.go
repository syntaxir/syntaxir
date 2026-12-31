package print

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestLibDocumentMovedValues checks what a Document parse takes for one value: a stored node at one
// distance, whichever pass or parse copied it, and that a pass copies it there once and counts the copy
// toward the memory limit. A Document that cannot have a recovery pass keeps no record of the nodes that it
// moves, and a pass copies a node by a shift once. Each of the mutants fails it.
func TestLibDocumentMovedValues(t *testing.T) {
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
		path := filepath.Join(t.TempDir(), "moved_values.ts")
		if err := os.WriteFile(path, []byte(string(helpers)+lib+movedValuesTypeScriptTest), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := tooltest.NodeCombinedOutput(t, node, filepath.Dir(path), filepath.Base(path))
		return string(out), err
	}
	if out, err := run(string(source)); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	for _, m := range []struct{ name, from, to string }{
		{"the distance does not add up", "this.distance = at.distance + this.shift;", "this.distance = this.shift;"},
		{"copies of different passes differ", "x.id === y.id && x.distance === y.distance", "false"},
		{"any two distances are one value", "x.id === y.id && x.distance === y.distance", "x.id === y.id"},
		{"every read copies", "      if (done !== undefined) return done;\n      const c: Node", "      const c: Node"},
		{"the copies are not counted", "    p.alloc(nodeBytes + 2 * mapEntryBytes", "    void (nodeBytes + 2 * mapEntryBytes"},
		{"a Document without a recovery pass keeps the places", "&& recovers) {\n      nodes = {", "&& (recovers || true)) {\n      nodes = {"},
	} {
		if strings.Count(string(source), m.from) != 1 {
			t.Fatalf("%s: the library has %d of %q, want 1", m.name, strings.Count(string(source), m.from), m.from)
		}
		if out, err := run(strings.Replace(string(source), m.from, m.to, 1)); err == nil {
			t.Errorf("the library where %s passes:\n%s", m.name, out)
		}
	}
}

const movedValuesTypeScriptTest = `

const memo = new DocumentMemo(true), plainMemo = new DocumentMemo(false);
const g = mkGrammar(100_000, true, false);
const control = new BudgetControl({ signal: null, budget: 0, memory: 2 ** 30, profiles: [] } as any);
const pass = (c: BudgetControl | null = null, m = memo): DocumentParser => {
  const p = new DocumentParser(g, "", CodePoints, 1, 100, c);
  p.memoState = m;
  p.storedNodes = m.storedNodes;
  return p;
};
const leaf = new Node("string", "", 1, 2, "a", noNodes, noFields, false, true);
const root = new Node("tuple", "", 0, 2, "", [leaf, leaf], noFields, false, false);
const strict = pass(control), recovery = pass(), later = pass();
const eq = (a: Node, b: Node) => recovery.nodesEqual(a, b, { n: 0 });
const before = control.mem;
const s3 = strict.movedValue(root, 3)!;
const counted = control.mem - before;
const again = strict.movedValue(root, 3)!;
const r3 = recovery.movedValue(root, 3)!;
const r5 = recovery.movedValue(root, 5)!;
const l5 = later.movedValue(s3, 2)!;
const plain = pass(null, plainMemo);
const p3 = plain.movedValue(root, 3)!;
const cases: [string, unknown, unknown][] = [
  ["a Document without a recovery pass has no places", plainMemo.storedNodes, null],
  ["its copy moves", p3.start + " " + p3.children[0]!.end, "3 5"],
  ["a leaf held twice is one copy there", p3.children[0] === p3.children[1], true],
  ["a second move by the shift returns the copy there", plain.movedValue(root, 3) === p3, true],
  ["the start of the copy", s3.start, 3],
  ["the end of the leaf in the copy", s3.children[0]!.end, 5],
  ["the start of the copy of the copy", l5.start, 5],
  ["the stored node", root.start, 0],
  ["a leaf held twice is one copy", s3.children[0] === s3.children[1], true],
  ["a second read returns the copy", again === s3, true],
  ["a read of a node inside a copied one returns its copy", strict.movedValue(leaf, 3) === s3.children[0], true],
  ["the copies of two passes are one value", eq(s3, r3), true],
  ["their leaves are one value", eq(s3.children[0]!, r3.children[0]!), true],
  ["a copy of a copy is the value at the sum", eq(l5, r5), true],
  ["two distances are two values", eq(r3, r5), false],
  ["the stored node is another value than its copy", eq(root, s3), false],
  ["the copies count", counted >= 2 * nodeBytes, true],
];
for (const [name, got, want] of cases) {
  if (got !== want) throw new Error(name + ": " + String(got) + ", want " + String(want));
}
`
