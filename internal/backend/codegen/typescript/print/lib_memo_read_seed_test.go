package print

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestLibStoreJoinsReadSeed checks that the entry that a store keeps under a key notes a read of the seed
// of a growth (MemoEntry.readSeed) if the evaluation of either entry read one, whichever of the two it
// keeps: a Document decides by the note which runs it records. The mutant that keeps the note of each
// entry fails it.
func TestLibStoreJoinsReadSeed(t *testing.T) {
	node := tooltest.RequireNode(t)
	helpers, err := os.ReadFile(filepath.Join(libDir, "budget.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(filepath.Join(libDir, tsLibFileName))
	if err != nil {
		t.Fatal(err)
	}
	run := func(lib string) (string, error) {
		path := filepath.Join(t.TempDir(), "read_seed.ts")
		if err := os.WriteFile(path, []byte(string(helpers)+lib+readSeedTypeScriptTest), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := tooltest.NodeCombinedOutput(t, node, filepath.Dir(path), filepath.Base(path))
		return string(out), err
	}
	if out, err := run(string(source)); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	const join = "    x.readSeed = e.readSeed = x.readSeed || e.readSeed;\n"
	if n := strings.Count(string(source), join); n != 1 {
		t.Fatalf("the library has %d of %q, want 1", n, join)
	}
	if out, err := run(strings.Replace(string(source), join, "", 1)); err == nil {
		t.Errorf("the library whose store keeps the note of each entry passes:\n%s", out)
	}
}

const readSeedTypeScriptTest = `

const g = mkGrammar(100_000, true, false);
const makers: [string, () => Parser][] = [
  ["batch", () => new Parser(g, "", CodePoints, 1, 100)],
  ["document", () => {
    const p = new DocumentParser(g, "", CodePoints, 1, 100);
    p.memoState = new DocumentMemo();
    return p;
  }],
];
for (const [form, make] of makers) {
  for (const silent of [false, true]) { // whether the store keeps the entry stored before
    for (const [first, second] of [[false, false], [false, true], [true, false], [true, true]] as const) {
      const p = make();
      const before = newEntry(null, true, 1, false, null), after = newEntry(null, true, 1, silent, null);
      before.readSeed = first;
      after.readSeed = second;
      p.memoPut(1, 0, 0, null, before);
      const kept = p.memoPut(1, 0, 0, null, after);
      const at = form + ", silent " + silent + ", reads " + first + " and " + second;
      if ((kept === before) !== silent) throw new Error(at + ": the store kept the wrong entry");
      if (kept.readSeed !== (first || second)) throw new Error(at + ": the entry notes " + kept.readSeed);
    }
  }
}
`
