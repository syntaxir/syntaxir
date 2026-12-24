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
	source, err := os.ReadFile(filepath.Join(libDir, tsLibFileName))
	if err != nil {
		t.Fatal(err)
	}
	helpers, err := os.ReadFile(filepath.Join(libDir, "budget.ts"))
	if err != nil {
		t.Fatal(err)
	}
	lib := string(helpers) + string(source)
	if mutate != nil {
		changed := mutate(lib)
		if changed == lib {
			t.Fatal("the mutant changes nothing")
		}
		lib = changed
	}
	path := filepath.Join(t.TempDir(), "stream_memory.ts")
	if err := os.WriteFile(path, []byte(lib+streamMemoryLibTest), 0o600); err != nil {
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
// a prune recounts what the holders that remain reach, whatever the diagnostic tail retains.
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
		{"prefix", "  streamStart(): void {\n    this.values = 0;\n    this.trailFloor = this.trail.length;\n    this.frameFloor = this.liveFrames.length;\n  }", "  streamStart(): void {}", "prefix:"},
		{"release at commit", "if (this.values > 0) this.retired.push({ bytes: this.values, high: this.memoHigh });",
			"if (this.control !== null) this.control.mem -= this.values;", "retire:"},
		{"release past holders", "this.retired[n]!.high < pos", "true", "retire:"},
		{"skip record holders", "if (r !== null && pos > this.memoHigh) this.memoHigh = pos;", "", "retire:"},
		{"settle", "    this.memoHeld += this.errs;\n    this.errs = 0;\n", "    this.control!.mem -= this.errs;\n    this.errs = 0;\n", "held:"},
		{"recount memo", "        add(e.errs);\n", "", "held:"},
		{"tail counts its errors", "    this.tail?.add(e);\n", "    if (this.tail !== null && this.tail.add(e) === null) this.control!.mem += syntaxErrorBytes(e);\n", "tail:"},
		{"recount without the tail", "      for (const e of this.tail.retained()) add(e);\n", "", "tail:"},
		{"recount besides the errors built", "      taken = this.errs;\n", "", "tail:"},
		{"recount without the path", "        for (const t of m.path) add(t.err);\n", "", "missing:"},
		{"recount without the seeds", "          if (g.seed.ins !== null) for (const t of g.seed.ins) add(t.err);\n", "", "missing:"},
		{"memo index", "        if (c !== null) c.mem -= memoIndexBytes(ix);\n", "", "index:"},
		{"record over a record", "return made + (old === undefined ? skipRecordBytes() : 0);", "return made + skipRecordBytes();", "skip:"},
		{"record beside one with values", "values records it, and never after.\n      return made;", "values records it, and never after.\n      return made + skipRecordBytes();", "skip:"},
		{"map of a hash", "        if (recs.size === 0) {\n          s.recs.delete(h);\n          freed += mapBytes;\n        }\n", "", "skip:"},
		{"map of a shared hash", "          if (more.size === 0) {\n            s.more.delete(h);\n            freed += mapBytes;\n          }\n", "", "shared:"},
		{"uncounted map of a shared hash", "      this.more.set(h, m);\n      made += mapBytes;\n", "      this.more.set(h, m);\n", "shared:"},
		{"emptied slots", "(drop === slots.length ? 0 : arrayBytes(slots.length - drop))", "arrayBytes(slots.length - drop)", "slots:"},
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

const streamMemoryLibTest = `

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
  p.memoPut(0, pos, 0, env, entry(errs, env));
}
// slotsFreed returns the bytes of the memo slots that a prune at pos releases.
function slotsFreed(p: StreamParser, pos: number): number {
  const len = p.slots.length;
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
    p.skipSlot(1500, noKey, { end: 1600, far: 0, exp: [], from: 0, examined: 0, list: false, key: null, bind: null, kids: null, ki: 0, errs: null });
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
  p.skipSlot(1700, noKey, { end: 1700, far: 0, exp: [], from: 0, examined: 0, list: false, key: null, bind: null, kids: null, ki: 0, errs: skipOnly });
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

// tail: under a diagnostic limit each error is counted once from when it is built, whether the tail
// retains it, a memo entry holds it, or both, and a prune returns the errors that neither reaches.
{
  const p = stream(1);
  const c = p.control!;
  p.streamStart();
  let before = c.mem;
  const e1 = p.makeError(1, [], true);
  const e2 = p.makeError(2, [], true);
  const b1 = syntaxErrorBytes(e1), b2 = syntaxErrorBytes(e2);
  if (c.mem !== before + b1 + b2) fail("tail", "building two errors moves the count by " + (c.mem - before) + ", want " + (b1 + b2));
  put(p, 1500, e1, 0);
  before = c.mem;
  p.recovered.push(e1, e2);
  p.streamReport();
  // The tail retains e2 and drops e1, which the entry at 1500 still holds.
  if (c.mem !== before) fail("tail", "reporting two errors to a tail of one moves the count by " + (c.mem - before) + ", want 0");
  commit(p, 500, false);
  let freed = slotsFreed(p, 1100);
  let mid = c.mem;
  commit(p, 1100, true);
  // The prune keeps e1, which the entry holds, and e2, which the tail retains.
  if (c.mem !== mid - freed) fail("tail", "a prune that keeps both errors moves the count by " + (c.mem - mid + freed) + ", want 0");
  if (p.memoHeld !== b1 + b2 || p.errs !== 0) fail("tail", "the prune counts " + p.memoHeld + " bytes held and " + p.errs + " built, want " + (b1 + b2) + " and 0");
  // e3, built since the commit at 500, takes the place of e2 in the tail before the prune at 1200.
  const e3 = p.makeError(3, [], true);
  const b3 = syntaxErrorBytes(e3);
  p.recovered.length = 0;
  p.recovered.push(e3);
  p.streamReport();
  freed = slotsFreed(p, 1200);
  mid = c.mem;
  commit(p, 1200, true);
  // The prune returns e2, which nothing reaches now, and counts e3 once, with the holders.
  if (c.mem !== mid - freed - b2) fail("tail", "the prune after the tail dropped an error moves the count by " + (c.mem - mid + freed) + ", want -" + b2);
  if (p.memoHeld !== b1 + b3 || p.errs !== 0) fail("tail", "the prune after the tail dropped an error counts " + p.memoHeld + " bytes held and " + p.errs + " built, want " + (b1 + b3) + " and 0");
  // Past the entry at 1500 only the error that the tail retains stays counted.
  freed = slotsFreed(p, 2200) + entryBytes;
  mid = c.mem;
  commit(p, 2200, true);
  if (c.mem !== mid - freed - b1) fail("tail", "the prune past the entry moves the count by " + (c.mem - mid + freed) + ", want -" + b1);
  const tail = p.tail;
  const withTail = p.heldBytes();
  p.tail = null;
  if (withTail - p.heldBytes() !== 8) fail("tail", "the slots of a tail of one are counted as " + (withTail - p.heldBytes()) + " bytes, want 8");
  p.tail = tail;
}

// missing: under a diagnostic limit a prune counts, once, the errors that the insertions on the path and
// the seeds of the growths in progress hold, whatever the tail retains, and returns them once nothing
// holds them.
{
  const p = stream(1);
  const c = p.control!;
  p.streamStart();
  const onPath = p.makeError(1, [], true), inSeed = p.makeError(2, [], true), inTail = p.makeError(3, [], true);
  const b1 = syntaxErrorBytes(onPath), b2 = syntaxErrorBytes(inSeed), b3 = syntaxErrorBytes(inTail);
  p.missing = { limit: 10, attempts: 0, reached: 0, path: [{ site: 0, act: 0, pos: 1, err: onPath }], dropped: 0, droppedNewest: 0, ended: false, installed: new Set(), ids: [1], events: 1, label: 0, activation: 0 };
  p.gamma.push({ seed: newCtxResult(null, true, 0, false, null, 0, [], 0, 0, [{ site: 1, act: 0, pos: 2, err: inSeed }]) } as any);
  p.recovered.push(inTail);
  p.streamReport();
  commit(p, 500, false);
  let freed = slotsFreed(p, 1100);
  let mid = c.mem;
  commit(p, 1100, true);
  if (c.mem !== mid - freed) fail("missing", "a prune that keeps the errors of the insertions moves the count by " + (c.mem - mid + freed) + ", want 0");
  if (p.memoHeld !== b1 + b2 + b3) fail("missing", "the prune counts " + p.memoHeld + " bytes held, want " + (b1 + b2 + b3));
  // The path rolls back and the growth ends: only the error that the tail retains stays counted.
  p.missing.path.length = 0;
  p.gamma.length = 0;
  freed = slotsFreed(p, 2200);
  mid = c.mem;
  commit(p, 2200, true);
  if (c.mem !== mid - freed - b1 - b2) fail("missing", "the prune past the insertions moves the count by " + (c.mem - mid + freed) + ", want -" + (b1 + b2));
  if (p.memoHeld !== b3) fail("missing", "the prune past the insertions counts " + p.memoHeld + " bytes held, want " + b3);
  p.missing = null;
}

// index: a prune returns the hash index of each chain it discards as the stores counted it.
{
  const p = stream(0);
  const c = p.control!;
  p.streamStart();
  p.n = 1099; // the slots reach 1099, so the prune at 1100 empties them
  const before = c.mem;
  for (let i = 0; i < 100; i++) {
    const env: Value[] = [i];
    p.chargeHeld(arrayBytes(1));
    p.memoPut(0, 10, 0, env, entry(null, env));
  }
  p.memoGet(0, 10, 0, [-1]);
  if (p.memoIndex === null || p.memoIndex.get(10) === undefined) fail("index", "a chain of 100 entries has no index");
  commit(p, 1100, true);
  // What stays is the map of the indexes, empty now.
  if (c.mem !== before + mapBytes) fail("index", "after the prune past the chain, " + (c.mem - before) + " bytes stay counted, want the " + mapBytes + " of the map of indexes");
}

// skip: a record stored over the record of its key, or beside one with values, adds no storage, and
// dropping the records returns them with the map of their hash, leaving the table as it was made.
{
  const p = stream(0);
  const c = p.control!;
  p.streamStart();
  const rec = (list: boolean): SkipRecord => ({ end: 1600, far: 0, exp: [], from: 0, examined: 0, list, key: null, bind: null, kids: null, ki: 0, errs: null });
  p.skips[p.skipN++] = { table: 0, slots: undefined } as any;
  const before = c.mem;
  p.skipSlot(1500, noKey, rec(false));
  const made = c.mem;
  for (const list of [false, true, false, true]) p.skipSlot(1500, noKey, rec(list));
  p.skipN--;
  if (c.mem !== made) fail("skip", "storing over a record moves the count by " + (c.mem - made));
  p.streamDropRecords(2000);
  const table = objectBytes(3) + arrayBytes(0) + mapBytes;
  if (c.mem !== before + table) fail("skip", "dropping the records leaves " + (c.mem - before) + " bytes counted, want the " + table + " of the table");
}

// shared: records whose keys share a hash are counted with the map of that hash, and dropping them
// returns the records and the map, leaving only the map of the records of shared hashes.
{
  const p = stream(0);
  const c = p.control!;
  p.streamStart();
  const rec = (): SkipRecord => ({ end: 1600, far: 0, exp: [], from: 0, examined: 0, list: false, key: null, bind: null, kids: null, ki: 0, errs: null });
  p.skips[p.skipN++] = { table: 0, slots: undefined } as any;
  const before = c.mem;
  p.skipSlot(1500, { vals: [1], h: 7 }, rec());
  const one = c.mem;
  p.skipSlot(1500, { vals: [2], h: 7 }, rec());
  p.skipSlot(1500, { vals: [3], h: 7 }, rec());
  p.skipN--;
  const shared = 2 * mapBytes + 2 * skipRecordBytes();
  if (c.mem - one !== shared) fail("shared", "two records of a shared hash add " + (c.mem - one) + " bytes, want " + shared);
  p.streamDropRecords(2000);
  const table = objectBytes(3) + arrayBytes(0) + mapBytes;
  if (c.mem !== before + table + mapBytes) fail("shared", "dropping the records leaves " + (c.mem - before) + " bytes counted, want the " + (table + mapBytes) + " of the table and of its map of shared hashes");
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

if (failures.length > 0) {
  console.log(failures.join("\n"));
  process.exit(1);
}
`
