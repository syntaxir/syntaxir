package print

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestMemoIndex runs the TypeScript library's memo table against a plain map, and checks that the
// budget of a lookup in a long chain does not depend on the length of the chain; and the memo of a
// Document parse, whose keys hold the assignments of strings. A memo that holds threshold entries only is
// kept by entry, and the first store of a memoized rule, at any start, gives every position its slot.
func TestMemoIndex(t *testing.T) {
	node := tooltest.RequireNode(t)
	source, err := os.ReadFile(filepath.Join(libDir, tsLibFileName))
	if err != nil {
		t.Fatal(err)
	}
	// The library calls the helpers of the budget module, which the generator places before it.
	helpers, err := os.ReadFile(filepath.Join(libDir, "budget.ts"))
	if err != nil {
		t.Fatal(err)
	}
	source = append(helpers, source...)
	path := filepath.Join(t.TempDir(), "memo_index.ts")
	if err := os.WriteFile(path, append(source, []byte(memoIndexTypeScriptTest)...), 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := tooltest.NodeCombinedOutput(t, node, filepath.Dir(path), filepath.Base(path)); err != nil {
		t.Fatalf("node: %v\n%s", err, output)
	}
}

const memoIndexTypeScriptTest = `

function parser(budget: number): Parser {
  // A counter in place of the budget control: only the units charged matter here.
  const control = budget === 0 ? null : ({ used: 0, charge(n: number) { this.used += n; }, check() {} } as any);
  const p = new Parser(mkGrammar(100_000, true, false), "abcde", CodePoints, 1, 100);
  (p as any).control = control; // after construction, which needs the budget helpers for a real control
  return p;
}
function entry(): MemoEntry {
  return { node: null, errs: [], expected: [], next: null, env: null, end: 0, far: 0, rule: 0, min: 0, ok: true } as any;
}
function keyName(rule: number, pos: number, min: number, env: Value[] | null): string {
  return [rule, pos, min, (env ?? []).map((v) => typeof v + ":" + String(v) + (Object.is(v, -0) ? "" : "")).join("|")].join("/");
}

// Random lookups and stores against a map. The keys cluster on few positions, so the chains pass
// memoScan and the index is built, extended and used for replacement.
for (const budget of [0, 2 ** 40]) {
  const p = parser(budget);
  const envs: (Value[] | null)[] = [null, [1], [0], [-0], [1n], ["a"], ["ab"], [true], [false], [null], [1.5], [{} as any]];
  for (let i = 0; i < 40; i++) envs.push([i, "s" + (i % 7)]);
  const want = new Map<string, MemoEntry>();
  let seed = 1;
  const rnd = (n: number): number => { seed = (Math.imul(seed, 1103515245) + 12345) >>> 0; return (seed >>> 8) % n; };
  for (let step = 0; step < 20000; step++) {
    const env = envs[rnd(envs.length)]!;
    const rule = rnd(4), pos = rnd(5), min = rnd(2);
    // Distinct objects are distinct keys, and -0 equals 0, as with ===.
    const name = keyName(rule, pos, min, env) + (env !== null && typeof env[0] === "object" && env[0] !== null ? "#" + (envs.indexOf(env)) : "");
    const wk = name.replace("number:-0", "number:0");
    const got = p.memoGet(rule, pos, min, env);
    const w = want.get(wk) ?? null;
    if (got !== w) throw new Error("step " + step + ": get " + wk + " differs");
    if (rnd(2) === 0) {
      const e = entry();
      p.memoPut(rule, pos, min, env, e);
      want.set(wk, e);
    }
  }
  for (let pos = 0; pos < 5; pos++) {
    let n = 0;
    for (let e = p.slots[pos] || null; e; e = e.next) n++;
    let m = 0;
    for (const k of want.keys()) if (k.split("/")[1] === String(pos)) m++;
    if (n !== m) throw new Error("budget " + budget + " position " + pos + ": chain has " + n + " entries, map " + m);
  }
}

// The cost of a lookup does not grow with the chain.
function cost(entries: number): number {
  const p = parser(2 ** 40);
  for (let i = 0; i < entries; i++) p.memoPut(1, 0, 0, [i], entry());
  p.memoGet(1, 0, 0, [-1]); // builds the index
  const control = p.control as any;
  const before = control.used;
  for (let i = 0; i < 50; i++) p.memoGet(1, 0, 0, [0]);
  return control.used - before;
}
const small = cost(100), large = cost(5000);
if (small !== large) throw new Error("lookup cost depends on the chain: " + small + " with 100 entries, " + large + " with 5000");

// Storing n entries under n keys costs linear units in n, not quadratic.
function fill(entries: number): number {
  const p = parser(2 ** 40);
  for (let i = 0; i < entries; i++) p.memoPut(1, 0, 0, [i], entry());
  return (p.control as any).used;
}
const f1 = fill(2000), f2 = fill(4000);
if (f2 > 2.5 * f1) throw new Error("storing 4000 entries costs " + f2 + " units, 2000 cost " + f1 + ": not linear");

// The index tells apart the keys of every kind of value that a variable holds: the entries stand at the
// slot of their hash or a few above it. Hashes that ignored a part of a value would put the entries that
// differ only there one behind the other, about n * n / 2 slots for n entries.
function displaced(what: string, vals: Binding[]): void {
  const p = parser(0);
  const stored = vals.map((v) => p.memoPut(1, 0, 0, [v], entry()));
  if (vals.some((v, i) => p.memoGet(1, 0, 0, [v]) !== stored[i])) throw new Error(what + ": an entry is not found");
  const ix = p.memoIndex!.get(0)!;
  let slots = 0;
  vals.forEach((v, i) => {
    for (let s = memoKeyHash(1, 0, [v]); ix.get(s) !== stored[i]; s = (s + 1) >>> 0) slots++;
  });
  if (slots > vals.length) throw new Error(what + ": " + vals.length + " entries are displaced by " + slots + " slots");
}
const numbers = Array.from({ length: 500 }, (_, i) => i);
// Ints are 64-bit: a number in the safe range and a bigint outside it (intOf). The steps set the bits of
// either half and of both, from 0, across 0 and near the least int.
for (let bit = 0; bit <= 54; bit++) {
  for (const odd of [0n, 1n]) {
    const step = (1n << BigInt(bit)) + (bit === 0 ? 0n : odd);
    for (const from of [0n, -250n * step, -(2n ** 63n)]) {
      displaced("ints from " + from + " by " + step, numbers.map((i) => intOf(from + BigInt(i) * step)));
    }
  }
}
displaced("strings that differ at the end", numbers.map((i) => "x".repeat(20) + i));
displaced("strings that differ at the start", numbers.map((i) => i + "x".repeat(20)));
displaced("strings that differ in length", numbers.map((i) => "x".repeat(i)));
displaced("strings that differ in the high byte of a unit", numbers.map((i) => String.fromCharCode((i & 0xff) << 8, i >> 8)));
for (const step of [1, 2 ** 32]) {
  displaced("assignments by " + step, numbers.map((i) => new Assigned("x", (i + 1) * step)));
}

// A Document parse as run starts it, over the memo that the parses before left, with a count of memory.
function documentParser(memo: DocumentMemo): DocumentParser {
  const control = new BudgetControl({ signal: null, budget: 0, memory: 2 ** 40, profiles: [] } as any);
  const p = new DocumentParser(mkGrammar(100_000, true, false), "abcde", CodePoints, 1, 100, control);
  p.memoState = memo;
  p.docSlots = memo.slots;
  p.memoEntries = memo.entries;
  p.reach = memo.assignments;
  return p;
}
function chain(p: Parser): number {
  let n = 0;
  for (let e = p.memoHead(0); e; e = e.next) n++;
  return n;
}
function check(ok: boolean, what: string): void {
  if (!ok) throw new Error(what);
}

// A lookup and a store under the assignments of strings, the keys of the rules that only a Document
// memoizes, find the entry however many entries stand before it, by an index whose hashes tell the
// assignments of equal strings apart. Stamps pass 32 bits.
for (const first of [0, 2 ** 32 - 50]) {
  const memo = new DocumentMemo();
  memo.assignments = first;
  const p = documentParser(memo);
  const keys = Array.from({ length: 100 }, () => p.binding("x"));
  const stored = keys.map((k) => p.memoPut(1, 0, 0, [k], entry()));
  check(keys.every((k, i) => p.memoGet(1, 0, 0, [k]) === stored[i]), "an entry past the first ones is not found");
  check(p.memoGet(1, 0, 0, [p.binding("x")]) === null, "another assignment of the string finds an entry");
  const e = p.memoPut(1, 0, 0, [keys[0]!], entry());
  check(e !== stored[0] && p.memoGet(1, 0, 0, [keys[0]!]) === e, "the store did not replace the oldest entry");
  check(chain(p) === 100 && p.memoIndex!.get(0)!.size === 100, "the chain has " + chain(p) + " entries, the index " + p.memoIndex!.get(0)!.size);
  check(new Set(keys.map((k) => memoKeyHash(1, 0, [k]))).size === 100, "the hashes of assignments collide");
}

// A parse removes the entries of earlier parses under assignments, in front of the first entries and
// behind them, before it builds an index, and returns their bytes to the count of the memory; those under
// initial values and values of other types stay. A chain that the removal makes short gets no index.
for (const kept of [40, 10]) {
  const memo = new DocumentMemo();
  const before = documentParser(memo);
  const stay = new Map<Value, MemoEntry>();
  for (let i = 0; i < 64; i++) {
    before.memoPut(1, 0, 0, [before.binding("x")], entry());
    if (i < kept - 1) stay.set(i, before.memoPut(1, 0, 0, [i], entry()));
  }
  stay.set("x", before.memoPut(1, 0, 0, ["x"], entry()));
  memo.entries = before.memoEntries;

  const p = documentParser(memo);
  check(p.memoIndex === null, "a parse starts with an index");
  const own = p.binding("x");
  const start = p.control!.mem;
  check(p.memoGet(1, 0, 0, [own]) === null, "a lookup before a store finds an entry");
  const indexed = p.memoIndex?.get(0)?.size ?? 0;
  check(chain(p) === kept && p.memoEntries === kept, "the chain has " + chain(p) + " entries, want " + kept);
  check(indexed === (kept > 32 ? kept : 0), "the index has " + indexed + " entries for a chain of " + kept);
  const index = indexed === 0 ? 0 : 2 * mapBytes + (2 + kept) * mapEntryBytes;
  const mem = p.control!.mem - start;
  check(mem === index - 64 * entryBytes, "the lookup changed the count of the memory by " + mem);
  for (const [k, e] of stay) check(p.memoGet(1, 0, 0, [k]) === e, "the entry under " + String(k) + " is lost");
  const e = p.memoPut(1, 0, 0, [own], entry());
  check(p.memoGet(1, 0, 0, [own]) === e, "the entry of this parse is not found");
}

// The two forms of the memo. The memoized rule stores at a position of its own or at the start of a
// threshold entry, which it can begin with.
for (const at of [3, 1]) {
  const same = (got: unknown, want: unknown, what: string): void => {
    if (got !== want) throw new Error("a memoized store at " + at + ": " + what + " is " + String(got) + ", want " + String(want));
  };
  const p = parser(0);
  const control = { mem: 0 };
  (p as any).memControl = control;
  p.alloc = (n: number) => { control.mem += n; };
  const stored: [number, number, MemoEntry][] = [];
  const put = (rule: number, pos: number, threshold: boolean): void => {
    stored.push([rule, pos, p.memoPut(rule, pos, 0, null, entry(), threshold)]);
  };
  put(1, 4, true);
  put(1, 1, true);
  put(2, 1, true);
  same(p.slots.length, 0, "the number of slots of a memo of threshold entries");
  same(p.memoFew?.size, 2, "the number of its positions");
  same(control.mem, 3 * entryBytes + mapBytes + 2 * mapEntryBytes, "its count");
  for (const [rule, pos, e] of stored) same(p.memoGet(rule, pos, 0, null), e, "the entry of rule " + rule + " at " + pos + " by entry");
  // A chain longer than a lookup walks has a hash index, which stays that of its position.
  for (let rule = 10; rule < 10 + 3 * memoScan; rule++) put(rule, 4, true);
  same(p.memoGet(1, 4, 0, null), stored[0]![2], "the oldest entry of the long chain");
  const index = p.memoIndex!.get(4);
  same(index !== undefined, true, "the index of the long chain");
  const before = control.mem;
  put(3, at, false);
  same(p.slots.length > 4, true, "that the slots reach the last entry");
  same(p.memoFew, null, "the map after it");
  same(p.memoIndex!.get(4), index, "the index of the long chain after it");
  same(control.mem, before + entryBytes + arrayBytes(p.slots.length) - mapBytes - 2 * mapEntryBytes, "the count after it");
  put(1, 2, true);
  same(p.memoFew, null, "the map after another threshold entry");
  for (const [rule, pos, e] of stored) same(p.memoGet(rule, pos, 0, null), e, "the entry of rule " + rule + " at " + pos);
}
`
