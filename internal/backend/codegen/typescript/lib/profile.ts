// Rule profiling; execution history belongs to each invocation. A parser generated without
// observability rejects the profile options.

/** Where a call began: its position and binding level. Generated parsers have no line information, so line and col are 0. */
export interface CallSite { pos: number; line: number; col: number; level: number }
export interface SkipReasonCount { reason: SkipReason; count: number }

/** The cost of one rule. time and selfTime are milliseconds from a monotonic clock. */
export interface RuleProfile {
  rule: string;
  entered: number;
  calls: number;
  memoHits: number;
  matched: number;
  failed: number;
  evals: number;
  reusedElements: number;
  consumed: number;
  skipped: number;
  skipReasons: SkipReasonCount[];
  examined: number;
  wasted: number;
  longestFail: number;
  longestFailAt: CallSite;
  repeats: number;
  maxEvals: number;
  maxEvalsAt: CallSite;
  time: number;
  selfTime: number;
}

/**
 * An owned copy of the counts of a Profile, rules sorted by name. Completed counters exclude unfinished
 * calls. parses counts the calls of the start rule in their strict passes.
 */
export interface ProfileSnapshot {
  parses: number;
  entered: number;
  calls: number;
  evals: number;
  memoHits: number;
  skipped: number;
  reusedElements: number;
  examined: number;
  time: number;
  rules: RuleProfile[];
  /**
   * The counts above apart for each pass of the parses: the calls of the strict passes, then those of
   * the recovery passes. The counts of the passes add up to the totals and rules above, except
   * repeats and maxEvals, which each pass counts on its own, so that the totals have the larger
   * maxEvals of the two. The parses of a pass counts the parses that ran it. The snapshots of the
   * passes have no passes of their own.
   */
  passes?: PassProfile[];
}

/** The part of a ProfileSnapshot that the calls of one pass made. */
export type PassProfile = { pass: Pass } & Omit<ProfileSnapshot, "passes">;

// A set of counts of a Profile: the totals, and a row per rule by name.
export interface ProfileTable { totals: Omit<ProfileSnapshot, "passes">; rows: Map<string, RuleProfile> }
// ProfileData holds the counts of every call, and passes those of the calls of each pass apart, in
// the order of passOrder.
export interface ProfileData extends ProfileTable { passes: [ProfileTable, ProfileTable] }
const passOrder: readonly Pass[] = ["strict", "recovery"];

function emptyTable(): ProfileTable {
  return { totals: { parses: 0, entered: 0, calls: 0, evals: 0, memoHits: 0, skipped: 0, reusedElements: 0, examined: 0, time: 0, rules: [] }, rows: new Map() };
}

// tableSnapshot returns an owned copy of the counts of t, rules sorted by name.
function tableSnapshot(t: ProfileTable): Omit<ProfileSnapshot, "passes"> {
  const rules = Array.from(t.rows.values(), row => ({ ...row,
    longestFailAt: { ...row.longestFailAt },
    maxEvalsAt: { ...row.maxEvalsAt },
    skipReasons: row.skipReasons.map(reason => ({ ...reason })).sort((a, b) => a.reason < b.reason ? -1 : a.reason > b.reason ? 1 : 0),
  })).sort((a, b) => a.rule < b.rule ? -1 : a.rule > b.rule ? 1 : 0);
  return { ...t.totals, rules };
}
// Weak keys let a discarded sink be collected; values contain only scalar rows.
export const profileData = new WeakMap<Profile, ProfileData>();

/**
 * hotspotOf returns the rule of the profile with the most repeated evaluations at one position and level
 * (maxEvals, at least 2), a tie going to more repeats and then to the smaller name; "" if there is none.
 */
export function hotspotOf(profile: Profile): string {
  let best: RuleProfile | null = null;
  for (const row of profileData.get(profile)!.rows.values()) {
    if (row.maxEvals < 2) continue;
    if (best === null || row.maxEvals > best.maxEvals ||
      row.maxEvals === best.maxEvals && (row.repeats > best.repeats || row.repeats === best.repeats && row.rule < best.rule)) best = row;
  }
  return best === null ? "" : best.rule;
}

/** Accumulates the cost of each rule over the parses it is given to, without retaining input, nodes or call history. */
export class Profile {
  constructor() {
    profileData.set(this, { ...emptyTable(), passes: [emptyTable(), emptyTable()] });
  }

  /** Returns independent rows and nested arrays, sorted for deterministic JSON. */
  snapshot(): ProfileSnapshot {
    const data = profileData.get(this)!;
    return { ...tableSnapshot(data), passes: data.passes.map((t, i) => ({ pass: passOrder[i]!, ...tableSnapshot(t) })) };
  }
}

// Avoid a DOM or Node type dependency, and never read the clock when disabled.
export function resolveProfileClock(): (() => number) | Error {
  const host = (globalThis as { performance?: { now?: unknown } }).performance;
  const now = host?.now;
  if (typeof now !== "function") return new Error("profiling requires host performance.now()");
  return now.bind(host) as () => number;
}

// A call in progress: its row in the totals and in those of its pass (prow), its pass, when it
// began, the time excluded before it, and the time of its nested calls.
export interface ProfileFrame { row: RuleProfile; prow: RuleProfile; pass: ProfileTable; start: number; excluded: number; child: number }

// ProfileRecorder adds the events of one invocation to a Profile. The observation records each event
// before the trace functions receive it and resumes the recorder after they return, so that their
// time is not counted.
export class ProfileRecorder {
  private data: ProfileData | null;
  private clock: (() => number) | null;
  private scope: object | null;
  private lastTime: number | null = null;
  // excluded is the time of the trace functions so far, and paused when the last event was recorded.
  private excluded = 0;
  private paused: number | null = null;
  private readonly frames: ProfileFrame[] = [];
  // pass is the pass of the calls being recorded: the calls of a pass make no repeat of those of
  // another, so seen starts empty in each pass.
  private pass: Pass = "strict";
  // seen counts the evaluating calls by rule, position and level in the pass; open counts the calls in progress by rule.
  private readonly seen = new Map<string, Map<number, Map<number, number>>>();
  private readonly open = new Map<string, number>();

  constructor(profile: Profile, clock: () => number, scope: object) {
    this.data = profileData.get(profile)!;
    this.clock = clock;
    this.scope = scope;
  }

  // discard forgets the positions before pos, which a stream has discarded: no rule is evaluated there
  // again, so that the evaluation counts of a long stream stay bounded (instrument.ProfileRecorder.Discard).
  discard(pos: number): void {
    for (const positions of this.seen.values()) {
      for (const at of positions.keys()) {
        if (at < pos) positions.delete(at);
      }
    }
  }

  close(): void {
    this.data = null;
    this.clock = null;
    this.scope = null;
    this.lastTime = null;
    this.paused = null;
    truncate(this.frames, 0);
    this.seen.clear();
    this.open.clear();
  }

  private now(): number {
    try {
      const value = this.clock!();
      if (!Number.isFinite(value)) throw new Error("profiling clock must return a finite number");
      if (this.lastTime !== null && value < this.lastTime) throw new Error("profiling clock must be monotonic");
      this.lastTime = value;
      return value;
    } catch (value) { throw new TraceFailure(value, this.scope!); }
  }

  // passTable returns the table of the counts of the pass p.
  private passTable(p: Pass): ProfileTable {
    return this.data!.passes[p === "strict" ? 0 : 1];
  }

  // record adds the event e; the time of the event is when record reads the clock.
  record(e: TraceEvent): void {
    const now = this.now();
    if (e.kind !== "exit" && e.pass !== this.pass && this.frames.length === 0) {
      // A pass starts: the evaluations of the strict pass are no earlier evaluations of the
      // recovery pass.
      this.pass = e.pass;
      this.seen.clear();
    }
    switch (e.kind) {
      case "enter": {
        const data = this.data!, pt = this.passTable(e.pass);
        const row = tableRow(data, e.rule), prow = tableRow(pt, e.rule);
        if (this.frames.length === 0) {
          // Each parse runs its strict pass once, and the call of the start rule appears once in
          // each pass: the recovery pass is no parse of its own.
          if (e.pass === "strict") data.totals.parses++;
          pt.totals.parses++;
        }
        data.totals.entered++;
        pt.totals.entered++;
        row.entered++;
        prow.entered++;
        this.open.set(e.rule, (this.open.get(e.rule) ?? 0) + 1);
        this.frames.push({ row, prow, pass: pt, start: now, excluded: this.excluded, child: 0 });
        break;
      }
      case "exit":
        this.exit(e, now);
        break;
      case "skipped":
        this.skipped(e);
        break;
    }
    this.paused = now;
  }

  // resume tells the recorder that the trace functions have handled the last event recorded.
  resume(): void {
    if (this.paused !== null) {
      this.excluded += this.now() - this.paused;
      this.paused = null;
    }
  }

  private exit(e: TraceEvent, now: number): void {
    const frame = this.frames.pop();
    if (frame === undefined) return;
    const elapsed = now - frame.start - (this.excluded - frame.excluded);
    // A call of a rule within a call of the same rule counts its time once: the passes do not
    // interleave, so the calls in progress of the rule are those of the pass of the call.
    const open = this.open.get(e.rule)! - 1;
    this.open.set(e.rule, open);
    const examined = Math.max(e.examined - e.pos, 0);
    const parent = this.frames[this.frames.length - 1];
    if (parent !== undefined) parent.child += elapsed;
    // The evaluations of the call at its position and level so far in its pass, this one included.
    let n = 0;
    if (!e.memo && e.evals > 0) {
      let positions = this.seen.get(e.rule);
      if (positions === undefined) { positions = new Map(); this.seen.set(e.rule, positions); }
      let levels = positions.get(e.pos);
      if (levels === undefined) { levels = new Map(); positions.set(e.pos, levels); }
      n = (levels.get(e.level) ?? 0) + 1;
      levels.set(e.level, n);
    }
    addExit(this.data!.totals, frame.row, e, frame, elapsed, examined, parent === undefined, open === 0, n);
    addExit(frame.pass.totals, frame.prow, e, frame, elapsed, examined, parent === undefined, open === 0, n);
  }

  private skipped(e: TraceEvent): void {
    for (const t of [this.data!, this.passTable(e.pass)]) {
      const row = tableRow(t, e.rule);
      t.totals.skipped++;
      row.skipped++;
      let reason = row.skipReasons.find(x => x.reason === e.skipReason);
      if (reason === undefined) { reason = { reason: e.skipReason, count: 0 }; row.skipReasons.push(reason); }
      reason.count++;
    }
  }
}

// tableRow returns the row of the rule in t, adding it if needed.
function tableRow(t: ProfileTable, rule: string): RuleProfile {
  let row = t.rows.get(rule);
  if (row === undefined) {
    row = { rule, entered: 0, calls: 0, memoHits: 0, matched: 0, failed: 0, evals: 0, reusedElements: 0, consumed: 0, skipped: 0, skipReasons: [],
      examined: 0, wasted: 0, longestFail: 0, longestFailAt: { pos: 0, line: 0, col: 0, level: 0 },
      repeats: 0, maxEvals: 0, maxEvalsAt: { pos: 0, line: 0, col: 0, level: 0 }, time: 0, selfTime: 0 };
    t.rows.set(rule, row);
  }
  return row;
}

// addExit counts in totals, whose row of the rule is row, the exit e of the call frame, which took
// the time elapsed, examined the input examined and is the n-th evaluating call at its position and
// level in its pass (0 for one that did not evaluate). root reports the call of the start rule, and
// outer a call that no call of the same rule encloses.
function addExit(totals: Omit<ProfileSnapshot, "passes">, row: RuleProfile, e: TraceEvent, frame: ProfileFrame, elapsed: number, examined: number, root: boolean, outer: boolean, n: number): void {
  row.selfTime += elapsed - frame.child;
  if (outer) row.time += elapsed;
  if (root) {
    totals.time += elapsed;
    totals.examined += examined;
    totals.reusedElements += e.reusedElements;
  }
  row.calls++; totals.calls++;
  row.evals += e.evals; totals.evals += e.evals;
  row.reusedElements += e.reusedElements;
  row.examined += examined;
  if (e.memo) { row.memoHits++; totals.memoHits++; }
  if (e.matched) { row.matched++; row.consumed += e.end - e.pos; }
  else {
    row.failed++;
    if (!e.memo) {
      row.wasted += examined;
      if (examined > row.longestFail) { row.longestFail = examined; row.longestFailAt = { pos: e.pos, line: 0, col: 0, level: e.level }; }
    }
  }
  if (n > 1) row.repeats++;
  if (n > row.maxEvals) { row.maxEvals = n; row.maxEvalsAt = { pos: e.pos, line: 0, col: 0, level: e.level }; }
}
