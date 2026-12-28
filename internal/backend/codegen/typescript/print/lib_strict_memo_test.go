package print

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestLibStrictMemoPrune checks what a prune of the strict memo of a recovering stream leaves: the entries
// from the position on, and the bytes of a memo made of these, with the values as a whole until the last
// entry goes. A key that entries share goes with the last of them, and an index with its position. Each of
// the mutants fails it.
func TestLibStrictMemoPrune(t *testing.T) {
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
		path := filepath.Join(t.TempDir(), "strict_memo.ts")
		if err := os.WriteFile(path, []byte(string(helpers)+lib+strictMemoTypeScriptTest), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := tooltest.NodeCombinedOutput(t, node, filepath.Dir(path), filepath.Base(path))
		return string(out), err
	}
	if out, err := run(string(source)); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	for _, m := range []struct{ name, from, to string }{
		{"a shared key goes with its first entry", "        if (n > 0) continue;\n", ""},
		{"an index stays counted", "    if (keys !== null) m.bytes -= strictIndexBytes(ix);\n", ""},
		{"the slots stay counted", "    if (keys !== null) m.bytes -= arrayBytes(m.slots.length) - arrayBytes(slots.length);\n", ""},
		{"the entries before the position stay", "    m.slots[m.low] = null;\n", ""},
		{"the base stays", "    m.base += m.low;\n", ""},
	} {
		if n := strings.Count(string(source), m.from); n != 1 {
			t.Fatalf("%s: the library has %d of %q, want 1", m.name, n, m.from)
		}
		if out, err := run(strings.Replace(string(source), m.from, m.to, 1)); err == nil {
			t.Errorf("the library where %s passes:\n%s", m.name, out)
		}
	}
}

const strictMemoTypeScriptTest = `

const cases: [string, unknown, unknown][] = [];
const shared: Binding[] = ["x"];
// chains makes the chains of the positions 10 to 17, with one entry at each and two at 14; those at 11, 13
// and 15 share a key and that at 16 has expectations.
const chains = (): (MemoEntry | null)[] => {
  const out: (MemoEntry | null)[] = [];
  for (let pos = 10; pos < 18; pos++) {
    const e = newEntry(null, true, pos + 1, false, null);
    e.pos = pos;
    if (pos === 11 || pos === 13 || pos === 15) e.env = shared;
    if (pos === 16) e.expected = [1, 2, 3];
    if (pos === 14) e.next = newEntry(null, false, pos, false, null);
    out.push(e);
  }
  return out;
};
const values = 1000;
const m = strictMemoOf(chains(), 10, true, values);
const all = m.bytes;
let freed = 0;
for (const at of [12, 14]) {
  const ix = new Map([[1, strictChain(m, at)!], [2, strictChain(m, at)!]]);
  m.index.set(at, ix);
  m.bytes += strictIndexBytes(ix);
}
const index = (m.bytes - all) / 2;
// The slots go once half of them are empty: at 10 + 4, and then at 14 + 2.
for (const [pos, base] of [[9, 10], [10, 10], [11, 10], [13, 10], [14, 14], [15, 14], [16, 16], [17, 17]] as const) {
  freed += pruneStrict(m, pos);
  const slots = chains().slice(pos < 10 ? 0 : pos - 10);
  const left = strictMemoOf(slots, Math.max(pos, 10), true, values);
  const want = left.bytes - arrayBytes(slots.length) + arrayBytes(18 - base) + (pos <= 12 ? index : 0) + (pos <= 14 ? index : 0);
  cases.push(["the bytes left at " + pos, m.bytes, want]);
  for (let at = 8; at < 20; at++) {
    const e = strictChain(m, at);
    cases.push(["the entry at " + at + " after a prune at " + pos, e === null ? -1 : e.pos, at < pos || at < 10 || at > 17 ? -1 : at]);
  }
  cases.push(["empty at " + pos, m.slots.length === 0, false]);
}
freed += pruneStrict(m, 18);
cases.push(["the bytes of the empty memo", m.bytes, 0], ["the bytes freed", freed, all + 2 * index], ["empty", m.slots.length === 0, true]);
for (const [name, got, want] of cases) {
  if (got !== want) throw new Error(name + ": got " + String(got) + ", want " + String(want));
}
`
