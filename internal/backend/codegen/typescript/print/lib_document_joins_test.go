package print

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestDocumentMemoJoins checks the entries that a deletion leaves of those at its start and at its end in
// the memo of a TypeScript Document against the rule of memo.splice.
func TestDocumentMemoJoins(t *testing.T) {
	node := tooltest.RequireNode(t)
	var source []byte
	for _, name := range []string{"budget.ts", tsLibFileName} {
		data, err := os.ReadFile(filepath.Join(libDir, name))
		if err != nil {
			t.Fatal(err)
		}
		source = append(source, data...)
	}
	path := filepath.Join(t.TempDir(), "document_joins.ts")
	if err := os.WriteFile(path, append(source, []byte(documentJoinsTypeScriptTest)...), 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := tooltest.NodeCombinedOutput(t, node, filepath.Dir(path), filepath.Base(path)); err != nil {
		t.Fatalf("node: %v\n%s", err, output)
	}
}

const documentJoinsTypeScriptTest = `

// JoinMemo moves an entry as the printed memoAdvance does an entry that examined no input.
class JoinMemo extends DocumentMemo {
  override advanceEntry(e: MemoEntry, pos: number, log: DocumentEdit[]): boolean {
    let at = pos;
    for (let i = log.length - 1; i >= e.vgen; i--) {
      const { start, end, delta } = log[i]!;
      if (at > end + delta) at -= delta;
      else if (at > start) return false;
    }
    const moved = pos - at;
    e.pos += moved;
    e.end += moved;
    e.from += moved;
    e.examined += moved;
    e.far += moved;
    e.vgen = log.length;
    return true;
  }
}

let seed = 1;
const rnd = (n: number): number => { seed = (Math.imul(seed, 1103515245) + 12345) >>> 0; return (seed >>> 8) % n; };
const chain = (m: DocumentMemo, pos: number): MemoEntry[] => {
  const all: MemoEntry[] = [];
  for (let e = m.slots.at(pos) as MemoEntry | null; e !== null; e = e.next) all.push(e);
  return all;
};
const put = (m: DocumentMemo, pos: number, rule: number, env: Binding[] | null): MemoEntry => {
  const e = newEntry(null, true, pos, false, null);
  e.rule = rule;
  e.env = env;
  e.pos = e.from = e.examined = pos;
  m.slots.need(pos, 10000);
  e.next = m.slots.at(pos) as MemoEntry | null;
  m.slots.set(pos, e);
  m.entries++;
  return e;
};

// Random entries at the two ends of a deletion, few and many on each side, whose keys hold strings and
// assignments of strings; every third time all the keys have one hash.
const sizes = [0, 1, 5, memoScan, memoScan + 1, 90];
const assignments = [1, 2].map((stamp) => new Map<string, Assigned>());
let joined = 0;
for (let step = 0; step < 400; step++) {
  const start = 3, end = 8;
  const m = new JoinMemo();
  type Copy = { far: number; silent: boolean; present: number };
  const sides = [new Map<string, Copy>(), new Map<string, Copy>()];
  const names = new Map<MemoEntry, string>();
  sides.forEach((side, i) => {
    for (const n = sizes[rnd(sizes.length)]!; side.size < n;) {
      const rule = rnd(4), text = "a".repeat(40) + rnd(20), stamp = rnd(3), name = rule + "/" + text + "/" + stamp;
      if (side.has(name)) continue;
      let v: Binding = text;
      if (stamp !== 0) {
        const of = assignments[stamp - 1]!;
        if (!of.has(text)) of.set(text, new Assigned(text, stamp * 1000 + of.size));
        v = of.get(text)!;
      }
      const e = put(m, i === 0 ? start : end, rule, [v]);
      const c = { far: 100 * (i + 1), silent: rnd(2) === 0, present: rnd(4) };
      e.far = c.far;
      e.silent = c.silent;
      e.present = c.present;
      if (step % 3 === 0) e.hash = 1;
      side.set(name, c);
      names.set(e, name);
    }
  });
  const want = new Map(sides[0]);
  for (const [name, c] of sides[1]!) {
    const a = want.get(name);
    let b = { ...c, far: c.far + start - end };
    if (a !== undefined) {
      joined++;
      const present = a.present | b.present;
      b = { ...(b.silent && !a.silent ? a : b), present };
    }
    want.set(name, b);
  }
  m.edit({ start, end, delta: start - end, shift: start - end } as DocumentEdit);
  const got = chain(m, start);
  if (got.length !== want.size || m.entries !== want.size) throw new Error("step " + step + ": " + got.length + " entries, counted " + m.entries + ", of " + want.size + " keys");
  for (const e of got) {
    const w = want.get(names.get(e)!)!;
    if (e.far !== w.far || e.silent !== w.silent || e.present !== w.present || e.pos !== start || e.end !== start) {
      throw new Error("step " + step + ": " + names.get(e) + " is " + JSON.stringify([e.far, e.silent, e.present, e.pos, e.end]) + ", want " + JSON.stringify(w));
    }
  }
}
if (joined < 1000) throw new Error(joined + " pairs met");

// Deletions at one position without a parse between them leave one entry of each key there, which keeps
// the hash of its key for the next of them.
{
  const m = new JoinMemo(), text = 200, rules = 3;
  for (let pos = 0; pos < text; pos++) for (let rule = 0; rule < rules; rule++) put(m, pos, rule, ["a"]);
  for (let k = 1; k < 128; k++) {
    m.edit({ start: 0, end: 1, delta: -1, shift: -1 } as DocumentEdit);
    const got = chain(m, 0);
    if (got.length !== rules || m.entries !== rules * (text - k)) throw new Error("deletion " + k + ": " + got.length + " entries of " + rules + " rules, " + m.entries + " in all");
    if (got.some((e) => e.hash !== m.secret().key(e.rule, e.min, e.env))) throw new Error("deletion " + k + ": an entry does not keep the hash of its key");
  }
}
`
