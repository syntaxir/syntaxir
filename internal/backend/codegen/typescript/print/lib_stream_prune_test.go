package print

import (
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// runStreamPruneLib runs the checks of the prunes as runStreamLib runs its checks, in a node process of their own and not
// in the pool: what node counts needs V8 without its optimizing compilers, whose code leaves out the calls that it
// inlines from a moment that differs between runs, and that and the coverage hold for the whole process.
func runStreamPruneLib(t *testing.T, node string, mutate func(string) string) (string, bool) {
	t.Helper()
	path := writeStreamLib(t, streamPruneLibTest, mutate)
	cmd := childexec.Command(node, "--no-opt", "--no-maglev", "--disable-warning=ExperimentalWarning", filepath.Base(path))
	cmd.Dir = filepath.Dir(path)
	out, err := cmd.CombinedOutput()
	return string(out), err != nil
}

// TestStreamPrune checks the prunes of a TypeScript stream: a prune counts what a walk over every holder of a
// key, a list of errors or an error counts, and all prunes take steps for the input committed and what they drop,
// none for what stays. The steps are those that the prunes return, and the parts of the library that they run, as
// node counts them, so that a walk which returns no steps fails too.
func TestStreamPrune(t *testing.T) {
	node := tooltest.RequireNode(t)
	if out, failed := runStreamPruneLib(t, node, nil); failed {
		t.Fatalf("node:\n%s", out)
	}
}

// TestStreamPruneMutants is the negative control of TestStreamPrune.
func TestStreamPruneMutants(t *testing.T) {
	node := tooltest.RequireNode(t)
	for _, m := range []struct{ name, old, new, want string }{
		{"a replaced entry stays a holder", "this.holds.dropEntry(replaces ? x : e);", "", "holders:"},
		{"a dropped entry stays a holder", "if (holds !== null) holds.dropEntry(e);", "", "holders:"},
		{"a dropped record stays a holder", "if (this.holds !== null) this.holds.drop(r.errs);", "", "holders:"},
		{"a record stored over stays a holder", "if (old !== undefined) this.holds.drop(old.errs);", "", "holders:"},
		{"a removed list keeps what it holds", "for (const x of o.entries) this.drop(x);", "", "holders:"},
		{"a new table tells nothing", "      s.holds = this.holds;\n", "", "holders:"},
		{"the slots move at each prune", "if (end >= stay) {", "if (true) {", "steps:"},
		{"the marks move at each prune", "if (2 * k >= marks.length) {", "if (true) {", "steps:"},
		{"the commits move at each prune", "if (2 * n >= this.retired.length) {", "if (true) {", "steps:"},
		{"the scan records are walked", "if (size < pos - floor) {", "if (true) {", "steps:"},
		{"the profile is walked", "if (floor !== null && pos - floor <= this.seen.size) {", "if (false) {", "steps:"},
		{"a new store makes the slots received", "    return i + 1;\n", "    return Math.max(i + 1, this.n + 1 - this.memoFloor);\n", "storage:"},
		{"the keys of a hash are walked", "    if (t.next !== null) t.next.prev = t.prev;\n",
			"    for (let x = this.recs.get(t.h) ?? null; x !== null && x !== t; x = x.next) if (x.h < 0) return;\n    if (t.next !== null) t.next.prev = t.prev;\n", "visits:"},
		{"a walk that returns no steps", "    if (c !== null) c.mem -= freed;\n",
			"    if (c !== null) c.mem -= freed;\n    for (const x of this.slots) if (x === undefined) return 0;\n", "visits:"},
		{"the holdings count nothing", "return super.heldBytes() + (this.holds === null ? 0 : this.holds.heldBytes());", "return super.heldBytes();", "own:"},
		{"the slots never move", "if (end >= stay) {", "if (stay === 0) {", "storage:"},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			out, failed := runStreamPruneLib(t, node, func(s string) string { return strings.Replace(s, m.old, m.new, 1) })
			if !failed || !strings.Contains(out, m.want) {
				t.Fatalf("the mutant does not fail the check %q:\n%s", m.want, out)
			}
		})
	}
}

const streamPruneLibTest = `
// The counts of what runs start before the first function of the library is compiled, as V8 counts the blocks of
// functions compiled after that only.
const inspector = await import("node:inspector" as string);
const session = new inspector.Session();
session.connect();
session.post("Profiler.enable");
session.post("Profiler.startPreciseCoverage", { callCount: true, detailed: true });
const noRecord = { end: 0, far: 0, exp: [], from: 0, examined: 0, list: false, bind: null, kids: null, ki: 0 };
// skip stores a skip record at pos in the table of the site n.
function skip(p: StreamParser, n: number, pos: number, k: WalkKey, errs: Errs): void {
  p.skips[p.skipN++] = { table: n, slots: p.skipTables[n] } as any;
  p.skipSlot(pos, k, { ...noRecord, errs });
  p.skipN--;
}
// walk is what recountMemoHeld counts, by a walk over every holder.
function walk(p: StreamParser): number {
  const met = new Set<object>();
  let bytes = 0;
  const add = (x: Errs): void => {
    if (x === null || met.has(x)) return;
    if (x instanceof ErrList) {
      met.add(x);
      bytes += errListBytes(x);
      for (const y of x.entries) add(y);
    } else if (p.tail !== null) {
      met.add(x);
      bytes += syntaxErrorBytes(x);
    }
  };
  for (const head of p.slots) {
    for (let e = head || null; e; e = e.next) {
      add(e.errs);
      if (e.env !== null && !met.has(e.env)) {
        met.add(e.env);
        bytes += arrayBytes(e.env.length);
      }
    }
  }
  for (const s of p.skipTables) {
    for (const first of s?.recs.values() ?? []) {
      for (let t: KeyRecords | null = first; t !== null; t = t.next) for (const r of t.at.values()) add(r.errs);
    }
  }
  for (const x of p.recovered) add(x);
  return bytes;
}

// holders: the count of a prune is that of a walk, after stores that add holders, replace them and share
// what they hold.
for (let seed = 1; seed <= 60 && failures.length === 0; seed++) {
  let state = seed * 7919;
  const rnd = (n: number): number => {
    state = (Math.imul(state, 1103515245) + 12345) & 0x7fffffff;
    return (state >>> 8) % n;
  };
  const p = stream(seed % 2 * 4);
  p.streamStart();
  const errs: RecEntry[] = [];
  const envs: Value[][] = [];
  const some = (): RecEntry => {
    const n = rnd(4);
    if (errs.length === 0 || n === 0) errs.push(p.makeError(errs.length, [], true));
    else if (n < 3) errs.push(new ErrList(Array.from({ length: 1 + rnd(3) }, () => errs[rnd(errs.length)]!)));
    else return errs[rnd(errs.length)]!;
    return errs[errs.length - 1]!;
  };
  let base = 0, settled = 0;
  for (let prune = 0; prune < 12; prune++) {
    p.n = base + 6000;
    for (let i = 0; i < 60; i++) {
      const pos = base + rnd(4000);
      const n = rnd(4);
      if (n < 2) {
        let env: Value[] | null = null;
        if (rnd(2) === 0) {
          if (envs.length === 0 || rnd(3) > 0) envs.push([rnd(3), 1]);
          env = envs[rnd(envs.length)]!;
        }
        const e = entry(rnd(2) === 0 ? some() : null, null);
        e.silent = rnd(3) === 0;
        p.memoStore(rnd(2), pos, 0, env, e);
      } else if (n === 2) {
        const site = rnd(prune > 2 ? 3 : 2); // the site 2 gets its table after the first prunes
        skip(p, site, pos, site !== 1 ? noKey : { vals: [rnd(3)], h: rnd(2) }, rnd(2) === 0 ? some() : null);
      } else {
        if (p.recovered.length > settled && rnd(3) === 0) p.recovered.length = settled + rnd(p.recovered.length - settled);
        p.recovered.push(some());
      }
    }
    base += 1024 + rnd(1500);
    p.chargeHeld(1); // something was charged, as every store of a list or key charges
    p.streamDropRecords(base);
    p.memoPrune(base);
    const want = walk(p);
    if (p.memoHeld !== want) {
      fail("holders", "seed " + seed + ", prune " + prune + ": the holders keep " + p.memoHeld + " bytes, a walk counts " + want);
      break;
    }
    for (const s of p.skipTables) {
      for (const first of s?.recs.values() ?? []) {
        for (let t: KeyRecords | null = first; t !== null; t = t.next) {
          for (const at of t.at.keys()) if (at < base) fail("holders", "the record at " + at + " stays after the prune at " + base);
        }
      }
    }
    settled = p.recovered.length;
    if (p.tail !== null) {
      p.streamSettleErrors();
      settled = 0;
    }
  }
}

// steps: each structure holds records at every position of n, and the prunes follow one another, 1024 positions
// apart. All of them take at most most steps for each position, and one takes no more when twice as many stay.
const cases: { name: string; most: number; fill: (p: StreamParser, n: number) => (pos: number) => number }[] = [
  { name: "slots", most: 4, fill: (p, n) => {
    for (let pos = 0; pos < n; pos++) put(p, pos, null, 0);
    return (pos) => p.memoPrune(pos);
  } },
  { name: "scan records", most: 2, fill: (p, n) => {
    for (let pos = 0; pos < n; pos++) {
      put(p, pos, null, 0);
      p.scanStore(0, pos, { end: n, count: 1, examined: 0, kids: null });
    }
    return (pos) => {
      const steps = p.streamDropRecords(pos);
      p.memoPrune(pos);
      return steps;
    };
  } },
  { name: "skip records", most: 4, fill: (p, n) => {
    for (let pos = 0; pos < n; pos++) skip(p, 0, pos, noKey, null);
    return (pos) => p.streamDropRecords(pos);
  } },
  { name: "keyed skip records", most: 5, fill: (p, n) => {
    for (let pos = 0; pos < n; pos++) skip(p, 0, pos, { vals: [pos], h: pos }, null);
    return (pos) => p.streamDropRecords(pos);
  } },
  { name: "retired bytes", most: 2, fill: (p, n) => {
    for (let pos = 0; pos < n; pos++) p.retired.push({ bytes: 1, high: pos });
    return (pos) => p.releaseRetired(pos);
  } },
  { name: "held errors and keys", most: 12, fill: (p, n) => {
    for (let pos = 0; pos < n; pos++) {
      put(p, pos, new ErrList([p.makeError(pos, [], true)]), 1);
      p.recovered.push(p.makeError(pos, [], true));
    }
    return (pos) => p.memoPrune(pos);
  } },
  // Each key costs a walk of the chain when it is stored, so there is one each 16 positions.
  { name: "keys of one hash", most: 5, fill: (p, n) => {
    for (let pos = 0; pos < n; pos += 16) skip(p, 0, pos, { vals: [pos], h: 7 }, null);
    return (pos) => p.streamDropRecords(pos);
  } },
  { name: "slots of a stream received ahead", most: 2, fill: (p) => {
    return (pos) => {
      put(p, pos - 1, null, 0);
      return p.memoPrune(pos);
    };
  } },
  { name: "profile", most: 4, fill: (_, n) => {
    const r = new ProfileRecorder(new Profile(), () => 0, {});
    for (let pos = 0; pos < n; pos++) {
      const e = { rule: "a", depth: 1, pos, end: pos, level: 0, matched: true, memo: false, evals: 1, examined: pos };
      r.record({ ...e, kind: "enter" } as any);
      r.record({ ...e, kind: "exit" } as any);
    }
    return (pos) => r.discard(pos);
  } },
];
// visited returns how often the functions and blocks of this module ran since it was last called, where a block that
// ran as often as the one around it counts once with it.
function visited(): number {
  let sum = 0;
  session.post("Profiler.takePreciseCoverage", (err: unknown, r: any) => {
    if (err) throw err;
    for (const s of r.result) {
      if (s.url !== import.meta.url) continue;
      for (const f of s.functions) for (const x of f.ranges) sum += x.count;
    }
  });
  return sum;
}
for (const c of cases) {
  let ran = 0;
  const run = (n: number): [number, number] => {
    const p = stream(0);
    p.n = n;
    p.streamStart();
    const prune = c.fill(p, n);
    let all = 0, one = 0;
    visited();
    for (let pos = 1024; pos <= n; pos += 1024) {
      const steps = prune(pos);
      all += steps;
      if (pos > 1024 && pos < n / 4) one = Math.max(one, steps);
    }
    ran = visited();
    return [all, one];
  };
  const n = 32 * 1024;
  const [all, one] = run(n), once = ran;
  const [twice, oneOfTwice] = run(2 * n);
  if (once < n / 2 || ran > 2.2 * once) fail("visits", c.name + ": the prunes of " + n + " and " + 2 * n + " positions run " + once + " and " + ran + " blocks");
  if (all > c.most * n || twice > c.most * 2 * n) fail("steps", c.name + ": the prunes of " + n + " and " + 2 * n + " positions take " + all + " and " + twice + " steps");
  if (oneOfTwice > one) fail("steps", c.name + ": a prune takes " + one + " steps, and " + oneOfTwice + " with twice the records");
  if (all < n / 1024) fail("steps", c.name + ": the prunes count " + all + " steps");
}

// own: the memory count holds the holdings themselves, from the first prune on.
{
  const p = stream(0);
  p.streamStart();
  for (let pos = 0; pos < 2000; pos++) {
    put(p, pos, new ErrList([p.makeError(pos, [], true)]), 1);
    p.recovered.push(p.makeError(pos, [], true));
  }
  const before = p.heldBytes();
  p.memoPrune(1000);
  // 1000 lists and as many keys, and the working lists.
  const own = p.heldBytes() - before, least = 2000 * mapEntryBytes;
  if (own < least || own > least + 8 * 4000) fail("own", "the holdings add " + own + " bytes, want " + least + " and some for the working lists");
}

// storage: the first store makes no slots for input that was received ahead.
{
  const p = stream(0);
  p.n = 100_000;
  p.streamStart();
  put(p, 0, null, 0);
  if (p.slots.length > 1) fail("storage", "a store at the first position makes " + p.slots.length + " slots");
}

// storage: the slots that prunes drop are used again.
{
  const p = stream(0);
  p.streamStart();
  p.n = 0;
  const span = 3000;
  let most = 0;
  for (let pos = 0; pos < 60000; pos++) {
    p.n = pos + span;
    put(p, pos + span, null, 0);
    if (pos - p.memoFloor >= 1024) p.memoPrune(pos);
    if (p.memoGet(0, pos + span, 0, null) === null) fail("storage", "the entry at " + (pos + span) + " is missing");
    most = Math.max(most, p.slots.length);
    if (failures.length > 5) break;
  }
  if (most > 4 * (span + 1025)) fail("storage", "a span of " + span + " positions holds " + most + " slots");
}
`
