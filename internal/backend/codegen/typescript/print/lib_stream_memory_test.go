package print

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// runStreamMemoryLib runs the checks of the memory count of a stream on the TypeScript library, with
// its source changed by mutate if not nil, and returns the output of node and whether it failed.
func runStreamMemoryLib(t *testing.T, node string, mutate func(string) string) (string, bool) {
	t.Helper()
	return runStreamLib(t, node, streamMemoryLibTest, mutate)
}

// runStreamLib runs the checks script, which streamLibHelpers precedes, as runStreamMemoryLib does.
func runStreamLib(t *testing.T, node, script string, mutate func(string) string) (string, bool) {
	t.Helper()
	source, err := os.ReadFile(filepath.Join(libDir, tsLibFileName))
	if err != nil {
		t.Fatal(err)
	}
	helpers, err := os.ReadFile(filepath.Join(libDir, "budget.ts"))
	if err != nil {
		t.Fatal(err)
	}
	profile, err := os.ReadFile(filepath.Join(libDir, "profile.ts"))
	if err != nil {
		t.Fatal(err)
	}
	lib := string(helpers) + string(source) + string(profile)
	if mutate != nil {
		changed := mutate(lib)
		if changed == lib {
			t.Fatal("the mutant changes nothing")
		}
		lib = changed
	}
	path := filepath.Join(t.TempDir(), "stream_memory.ts")
	if err := os.WriteFile(path, []byte(lib+streamLibHelpers+script+streamLibEnd), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := tooltest.NodeCombinedOutput(t, node, filepath.Dir(path), filepath.Base(path))
	return string(out), err != nil
}

// TestStreamMemoryHeld checks that the memory count of a TypeScript stream returns no storage that the
// parse still references (spec/runtime/streaming.md, Memory): the values built before the #stream
// repetition stay counted for the whole stream; a commit returns the values of its elements only at a
// memo prune that discards every memo entry and skip record stored by then, since those may reference
// them; and the recovered errors that memo entries, skip records or the record hold stay counted until
// a prune recounts what the holders that remain reach, whatever the diagnostic tail retains. It also counts the
// steps of the prunes over the entries and indexes that stay.
func TestStreamMemoryHeld(t *testing.T) {
	node := tooltest.RequireNode(t)
	if out, failed := runStreamMemoryLib(t, node, nil); failed {
		t.Fatalf("node:\n%s", out)
	}
}

// TestStreamMemoryHeldMutants is the negative control of TestStreamMemoryHeld: a library that returns
// storage that is still referenced, on each path, fails it.
func TestStreamMemoryHeldMutants(t *testing.T) {
	node := tooltest.RequireNode(t)
	mutants := []struct{ name, old, new, want string }{
		{"prefix", "  streamStart(): void {\n    this.values = 0;\n    this.trailFloor = this.trail.length;\n    this.frameFloor = this.frameTop;\n  }", "  streamStart(): void {}", "prefix:"},
		{"release at commit", "if (this.values > 0) this.retired.push({ bytes: this.values, high: this.memoHigh });",
			"if (this.control !== null) this.control.mem -= this.values;", "retire:"},
		{"release past holders", "this.retired[n]!.high < pos", "true", "retire:"},
		{"skip record holders", "if (r !== null && pos > this.memoHigh) this.memoHigh = pos;", "", "retire:"},
		{"settle", "    this.memoHeld += this.errs;\n    this.errs = 0;\n", "    this.control!.mem -= this.errs;\n    this.errs = 0;\n", "held:"},
		{"recount memo", "return 1 + this.hold(e.errs);", "return 1;", "held:"},
		{"tail", "if (c !== null) c.mem += syntaxErrorBytes(e) - (dropped === null ? 0 : syntaxErrorBytes(dropped));",
			"if (c !== null && dropped !== null) c.mem -= syntaxErrorBytes(dropped);", "tail:"},
		{"record over a record", "return made + (old === undefined ? skipRecordBytes() : 0);", "return made + skipRecordBytes();", "skip:"},
		{"record beside one with values", "values records it, and never after.\n      return made;", "values records it, and never after.\n      return made + skipRecordBytes();", "skip:"},
		{"places of threshold entries", "      few.delete(at);\n", "", "few:"},
		{"count of the places of threshold entries", "      bytes += mapEntryBytes;\n", "", "few:"},
		{"errors of threshold entries", "this.memoFew === null ? this.slots : this.memoFew.values()", "this.slots", "few:"},
		{"entries that stay", "k < few.size", "false", "ahead:"},
		{"window over a few entries", "k < few.size", "true", "ahead:"},
		{"indexes of threshold entries", "      if (this.memoIndex !== null) this.memoIndex.delete(at);\n", "", "ahead:"},
		{"table of a key", "    if (t.at.size === 0) {\n      free(mapBytes);\n", "    if (t.at.size === 0) {\n", "skip:"},
		{"tables by hash", "      made = mapBytes;\n", "      made = t.next === null ? mapBytes : 0;\n", "shared:"},
		{"empty table kept", "    if (t.prev !== null) t.prev.next = t.next;\n", "    if (t.prev !== null) void 0;\n", "shared:"},
		{"emptied slots", "(stay === 0 ? 0 : arrayBytes(stay))", "arrayBytes(stay)", "slots:"},
	}
	for _, m := range mutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			out, failed := runStreamMemoryLib(t, node, func(s string) string { return strings.Replace(s, m.old, m.new, 1) })
			if !failed {
				t.Fatalf("the mutant passes:\n%s", out)
			}
			if !strings.Contains(out, m.want) {
				t.Fatalf("the mutant fails another check than %q:\n%s", m.want, out)
			}
		})
	}
}

// streamLibHelpers make streams, store in them and commit, for the checks of the library.
const streamLibHelpers = `

const limited = { signal: null, budget: 0, memory: 2 ** 40, profiles: [] } as any;
function stream(limit: number): StreamParser {
  const p = new StreamParser(mkGrammar(100, true, false), CodePoints, 1, 100, new BudgetControl(limited), 0);
  p.n = 4000;
  if (limit > 0) p.tail = new DiagnosticTail(limit);
  return p;
}
// fail records a failure of the check what; the checks all run, and the script fails at the end.
const failures: string[] = [];
function fail(what: string, msg: string): void { failures.push(what + ": " + msg); }
function entry(errs: Errs, env: Value[] | null): MemoEntry {
  return { node: null, errs, expected: [], next: null, env, end: 0, far: 0, rule: 0, min: 0, ok: true, silent: false } as any;
}
// put stores a memo entry at pos whose key holds n values, charged as memoKey charges a key.
function put(p: StreamParser, pos: number, errs: Errs, n: number): void {
  const env = n === 0 ? null : new Array<Value>(n).fill(pos);
  if (n > 0) p.chargeHeld(arrayBytes(n));
  p.memoStore(0, pos, 0, env, entry(errs, env));
}
// slotsFreed returns the bytes of the memo slots that a prune at pos releases.
function slotsFreed(p: StreamParser, pos: number): number {
  const len = p.slots.length - (p.memoFloor - p.slotBase);
  const drop = Math.min(pos - p.memoFloor, len);
  return drop <= 0 ? 0 : arrayBytes(len) - (drop === len ? 0 : arrayBytes(len - drop));
}
// commit runs what a commit at pos does with the memory count, as streamCommit composes it.
function commit(p: StreamParser, pos: number, prune: boolean): void {
  p.streamRelease();
  if (prune) {
    p.streamDropRecords(pos);
    p.memoPrune(pos);
  }
  if (p.streamTail()) p.streamSettleErrors();
}

`

const streamMemoryLibTest = `
// prefix: the values built before the #stream repetition stay counted.
{
  const p = stream(0);
  const c = p.control!;
  p.allocValue(500);
  p.streamStart();
  p.allocValue(200);
  commit(p, 100, false);
  const before = c.mem;
  const freed = slotsFreed(p, 1100);
  commit(p, 1100, true);
  if (c.mem !== before - 200 - freed) fail("prefix", "a prune returns " + (before - c.mem - freed) + " bytes of values, want the 200 of the element");
}

// retire: an entry stored at 1500, by a lookahead of the element that ends at 500, before its commit,
// may reference the element's values until a prune discards it.
for (const holder of ["memo", "skip"]) {
  const p = stream(0);
  const c = p.control!;
  p.streamStart();
  if (holder === "memo") put(p, 1500, null, 0);
  else {
    p.skips[p.skipN++] = { table: 0, slots: undefined } as any;
    p.skipSlot(1500, noKey, { end: 1600, far: 0, exp: [], from: 0, examined: 0, list: false, bind: null, kids: null, ki: 0, errs: null });
    p.skipN--;
    // A memo entry stored before the element, which the first prune discards.
    put(p, 10, null, 0);
  }
  p.allocValue(640);
  let before = c.mem;
  commit(p, 500, false);
  if (c.mem !== before) fail("retire", holder + ": a commit without a prune returns " + (before - c.mem) + " bytes");
  // The prune at 1100 discards the entries before it, but the holder at 1500 remains and may
  // reference the element.
  before = c.mem;
  let freed = slotsFreed(p, 1100) + (holder === "memo" ? 0 : entryBytes);
  commit(p, 1100, true);
  if (c.mem !== before - freed) fail("retire", holder + ": a prune that keeps a holder stored before the commit returns " + (before - freed - c.mem) + " bytes of values");
  // By the prune at 2200 the holder is gone.
  before = c.mem;
  freed = slotsFreed(p, 2200) + (holder === "memo" ? entryBytes : 0);
  const recBefore = before;
  commit(p, 2200, true);
  const returned = before - c.mem - freed;
  if (holder === "memo" && returned !== 640) fail("retire", holder + ": a prune past every holder returns " + returned + " bytes of values, want 640");
  if (holder === "skip" && returned < 640) fail("retire", holder + ": a prune past every holder returns " + returned + " bytes of values, want at least 640");
  void recBefore;
}

// few: a prune of a memo that holds threshold entries only drops those before the floor with their places
// in the map, and keeps the others where a lookup finds them; the errors that they hold stay counted.
{
  const p = stream(0);
  const c = p.control!;
  p.streamStart();
  const errs = new ErrList([]);
  p.chargeHeld(errListBytes(errs));
  const kept = entry(errs, null);
  p.memoStore(0, 1500, 0, null, kept, true);
  p.memoStore(0, 10, 0, null, entry(null, null), true);
  p.memoStore(1, 10, 0, null, entry(null, null), true);
  const before = c.mem;
  commit(p, 1100, true);
  if (before - c.mem !== 2 * entryBytes + mapEntryBytes) fail("few", "a prune returns " + (before - c.mem) + " bytes, want the " + (2 * entryBytes + mapEntryBytes) + " of two entries at a position");
  if (p.memoFew?.size !== 1 || p.memoEntries !== 1) fail("few", p.memoFew?.size + " positions and " + p.memoEntries + " entries stay, want 1 and 1");
  if (p.memoGet(0, 1500, 0, null) !== kept) fail("few", "the entry past the floor is not found");
  if (p.memoGet(0, 10, 0, null) !== null) fail("few", "the entry before the floor is found");
}

// held: the lists and keys of the memo entries, the skip records and the record, and under a
// diagnostic limit the errors themselves, stay counted across a commit, and a prune replaces their
// count with what the holders that remain reach, each shared object once.
for (const limit of [0, 4]) {
  const p = stream(limit);
  const c = p.control!;
  p.streamStart();
  const built = (...pos: number[]): SyntaxError[] => pos.map(n => {
    const e = p.makeError(n, [], true);
    p.recovered.push(e);
    return e;
  });
  const e12 = built(1, 2);
  const kept = p.recSince(0) as ErrList;
  put(p, 1500, kept, 2);
  built(3, 4);
  const gone = p.recSince(1) as ErrList;
  p.recovered.length = 1;
  put(p, 100, gone, 3);
  const e56 = built(5, 6);
  const recordOnly = p.recSince(1) as ErrList;
  put(p, 1600, e56[0]!, 1);
  // skipOnly is held only by a skip record.
  const e78 = built(7, 8);
  const skipOnly = p.recSince(2) as ErrList;
  p.recovered.length = 2;
  p.skips[p.skipN++] = { table: 0, slots: undefined } as any;
  p.skipSlot(1700, noKey, { end: 1700, far: 0, exp: [], from: 0, examined: 0, list: false, bind: null, kids: null, ki: 0, errs: skipOnly });
  p.skipN--;
  const keys = arrayBytes(2) + arrayBytes(1);
  const lists = errListBytes(kept) + errListBytes(recordOnly) + errListBytes(skipOnly);
  const all = lists + errListBytes(gone) + keys + arrayBytes(3);
  if (p.memoHeld !== all) fail("held", "limit " + limit + ": the lists and keys built are counted as " + p.memoHeld + " bytes, want " + all);
  let before = c.mem;
  commit(p, 500, false);
  if (c.mem < before) fail("held", "limit " + limit + ": a commit without a prune returns " + (before - c.mem) + " bytes");
  let want = lists + keys;
  if (limit > 0) {
    // The settling at 500 emptied the record: only the memo and the skip record hold the lists kept
    // and skipOnly and the errors that remain, and the errors are counted too.
    want = keys + errListBytes(kept) + errListBytes(skipOnly);
    for (const e of [e12[0]!, e12[1]!, e56[0]!, e78[0]!, e78[1]!]) want += syntaxErrorBytes(e);
  }
  before = c.mem;
  const heldBefore = p.memoHeld;
  const freed = slotsFreed(p, 1100) + entryBytes;
  commit(p, 1100, true);
  if (p.memoHeld !== want) fail("held", "limit " + limit + ": the prune leaves " + p.memoHeld + " bytes counted, want " + want);
  if (c.mem !== before - freed - (heldBefore - want)) fail("held", "limit " + limit + ": the count moves by " + (c.mem - before) + ", not with the recount");
}

// tail: an error that the tail no longer retains stays counted while a memo entry holds it.
{
  const p = stream(1);
  const c = p.control!;
  p.streamStart();
  const e1 = p.makeError(1, [], true);
  const e2 = p.makeError(2, [], true);
  put(p, 1500, e1, 0);
  const before = c.mem;
  p.recovered.push(e1, e2);
  p.streamReport();
  if (c.mem !== before + syntaxErrorBytes(e2)) fail("tail", "reporting two errors to a tail of one moves the count by " + (c.mem - before) + ", want the " + syntaxErrorBytes(e2) + " of the error it retains");
  commit(p, 500, false);
  const freed = slotsFreed(p, 1100);
  const mid = c.mem;
  commit(p, 1100, true);
  // The prune keeps e1, which the entry at 1500 holds, and returns e2, which only the tail holds now.
  if (c.mem !== mid - freed - syntaxErrorBytes(e2)) fail("tail", "the prune moves the count by " + (c.mem - mid + freed) + ", want -" + syntaxErrorBytes(e2));
}

// skip: a record stored over the record of its key, or beside one with values, adds no storage, and
// dropping the records returns them with the table of their key, leaving the table as it was made.
{
  const p = stream(0);
  const c = p.control!;
  p.streamStart();
  const rec = (list: boolean): SkipRecord => ({ end: 1600, far: 0, exp: [], from: 0, examined: 0, list, bind: null, kids: null, ki: 0, errs: null });
  p.skips[p.skipN++] = { table: 0, slots: undefined } as any;
  const before = c.mem;
  p.skipSlot(1500, noKey, rec(false));
  const made = c.mem;
  for (const list of [false, true, false, true]) p.skipSlot(1500, noKey, rec(list));
  p.skipN--;
  if (c.mem !== made) fail("skip", "storing over a record moves the count by " + (c.mem - made));
  p.streamDropRecords(2000);
  const table = objectBytes(7) + arrayBytes(0) + mapBytes;
  if (c.mem !== before + table) fail("skip", "dropping the records leaves " + (c.mem - before) + " bytes counted, want the " + table + " of the table");
}

// shared: records are counted by their keys and positions, whether or not the keys share a hash, and
// dropping them returns what they added. The records that stay are found under their keys.
{
  const counts = [[1, 2, 3, 4], [7, 7, 7, 7], [1, 7, 1, 7]].map((hashes) => {
    const p = stream(0);
    const c = p.control!;
    p.streamStart();
    const rec = (end: number): SkipRecord => ({ end, far: 0, exp: [], from: 0, examined: 0, list: false, bind: null, kids: null, ki: 0, errs: null });
    p.skips[p.skipN++] = { table: 0, slots: undefined } as any;
    const key = (i: number): WalkKey => ({ vals: [i], h: hashes[i]! });
    const seen: number[] = [c.mem];
    const put = (pos: number, i: number): void => {
      p.skipSlot(pos, key(i), rec(pos + i));
      seen.push(c.mem);
    };
    for (let i = 0; i < 4; i++) put(1500, i);
    for (let i = 0; i < 4; i += 2) put(2500, i);
    put(1500, 3);
    const s = p.skipTables[0]!;
    const check = (from: number): void => {
      for (let i = 0; i < 4; i++) {
        for (const pos of [1500, 2500]) {
          const want = pos < from || (pos === 2500 && i % 2 === 1) ? undefined : pos + i;
          const got = s.get(pos, key(i))?.end;
          if (got !== want) fail("shared", "hashes " + hashes + ": the record of key " + i + " at " + pos + " ends at " + got + ", want " + want);
        }
      }
    };
    check(0);
    for (const pos of [2000, 3000]) {
      p.streamDropRecords(pos);
      seen.push(c.mem);
      check(pos);
    }
    if (s.recs.size !== 0) fail("shared", "hashes " + hashes + ": tables stay without records");
    p.skipN--;
    const table = objectBytes(7) + arrayBytes(0) + mapBytes;
    const want = table + 8 + 4 * (mapBytes + skipRecordBytes());
    if (seen[4]! - seen[0]! !== want) fail("shared", "hashes " + hashes + ": four records of four keys add " + (seen[4]! - seen[0]!) + " bytes, want " + want);
    return seen.join();
  });
  if (new Set(counts).size !== 1) fail("shared", "the count depends on the hashes: " + counts.join(" / "));
}

// slots: a prune that empties the memo slots returns them whole, as the store after it makes them anew.
{
  const p = stream(0);
  const c = p.control!;
  p.streamStart();
  const before = c.mem;
  for (const pos of [4001, 8002, 12003]) {
    p.n = pos - 1; // the slots reach pos - 1, so the prune at pos empties them
    put(p, pos - 1000, null, 0);
    commit(p, pos, true);
    if (c.mem !== before) fail("slots", "after the prune at " + pos + " that empties the slots, " + (c.mem - before) + " bytes stay counted");
  }
}

// ahead: a prune looks at the positions that it discards or at the entries that the memo holds, whichever are
// fewer, so its steps do not grow with the entries that a lookahead stored past it, nor with their indexes. An
// entry stands at every eighth position.
class Steps<V> extends Map<number, V> {
  steps = 0;
  override get(k: number): V | undefined { this.steps++; return super.get(k); }
  override delete(k: number): boolean { this.steps++; return super.delete(k); }
  override *keys(): MapIterator<number> { for (const k of super.keys()) { this.steps++; yield k; } }
  override *[Symbol.iterator](): MapIterator<[number, V]> { for (const e of super.entries()) { this.steps++; yield e; } }
}
for (const n of [100, 1000, 20_000]) {
  const p = stream(0);
  const few = new Steps<MemoEntry>(), index = new Steps<Map<number, MemoEntry>>();
  p.memoFew = few;
  p.memoIndex = index;
  for (let i = 0; i < n; i++) {
    const e = entry(null, null);
    few.set(8 * i, e);
    index.set(8 * i, new Map([[0, e]]));
  }
  p.memoEntries = n;
  let floor = 0;
  for (let prune = 0; prune < 5; prune++) {
    const held = few.size;
    few.steps = index.steps = 0;
    floor += 1024;
    p.memoPrune(floor);
    const left = Math.max(0, n - floor / 8);
    const most = 2 * Math.min(1024, held);
    if (few.steps > most || index.steps > most) fail("ahead", "with " + held + " positions a prune takes " + few.steps + " steps over the entries and " + index.steps + " over the indexes, want at most " + most);
    if (few.size !== left || index.size !== left || p.memoEntries !== left) fail("ahead", few.size + " positions, " + index.size + " indexes and " + p.memoEntries + " entries stay, want " + left);
    if (left > 0 && (!few.has(floor) || !index.has(floor))) fail("ahead", "the entry at the floor " + floor + " is gone");
  }
}
`

// streamLibEnd reports the failures of the checks.
const streamLibEnd = `
if (failures.length > 0) {
  console.log(failures.join("\n"));
  process.exit(1);
}
`
