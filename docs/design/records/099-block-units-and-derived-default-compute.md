# 099. Block Units and a Grammar-Derived Default Compute Limit

- **Status**: Proposed
- **Author**: @ornew
- **Date**: 2026-12-13

## Summary

A generated parser with limit controls counts compute units event by event, and a large share of what it spends on
units is that bookkeeping, not the events. This record makes two proposals.

1. **Block units.** One pass of the Exec stage plans where every tier of a generated parser counts and checks
   units. Input advanced over is not counted per terminal but derived from positions: the counter of a parse is
   always `Units + span(UnitsAt, Pos)`, and the span is folded into `Units` only where the position moves back or
   jumps. Other events are added as static deltas at the exits of blocks. Checks stay at the points that
   [Checks and Interruptions](../../../spec/runtime/parsing.md#checks-and-interruptions) requires and no others. The
   exact tier of Go, the fast tier of [record 092](092-two-tier-generated-go-parsers.md) and generated TypeScript
   all print the same plan. The VM keeps counting per event. Units, limit decisions and every outcome stay the same.
   Only `Used` of an interruption moves, within the overshoot that the specification already allows. No normative
   text changes.
2. **A grammar-derived default `Compute`.** This part evaluates replacing `max(2^20, 1024 * n)` with
   `max(2^20, 2 * c_G * n)` for grammars of the class Linear, where `c_G` is the per-unit constant of the derived
   budget of [record 079](079-derived-compute-budget.md). The constant is computable today. On the corpus, the
   proposal would loosen the default for JSON by 1.24 times, tighten it for the calculator by 3.2 times, and leave
   it equal for the left-recursive calculator. For a Linear grammar,
   the linear-cost theorem already bounds every parse below the default, so a derived default for those grammars
   cannot cut what a hostile input costs. Hostile inputs are expensive in grammars outside Linear, and the proposal
   leaves those grammars at 1024. This changes a normative default, so the owner decides. The record presents
   options and recommends keeping the default formula while adding the derived bound as a floor, so that grammars
   whose single evaluation costs more than the default are not falsely rejected. It also recommends keeping `Memory`
   at `Unlimited` by default.

## Motivation

### What the units cost today

The exact tier of a generated Go parser with limit controls prints the units of every event where the event happens.
Examples from the JSON parser (`internal/bench/parsers/json`):

- **Every terminal** that advances adds its width: `p.Pos++` then `p.Units += 1`. A character of a class adds
  `p.Units += uint64(1 + (size-1)&p.WideMask)`, so that one statement serves both position units.
- **Every call** of a rule that is not memoized adds its unit at the entry of the callee (`p.Units++`). The call
  protocol adds the unit and the key of the other calls.
- **Every iteration of every loop** tests the counter (`if p.Units > p.UnitsCheck { p.PollUnits() }`), including the
  scan of a class repetition such as JSON whitespace. The specification asks for a check only after each chunk of at
  most B = 4096 units of a scan.
- **Every skipped alternative** adds its call units through `SkipUnits`, or through `SkipCall` for a memoized rule.
  Both test the counter, though a skip is not a point where the specification requires a check.

Each of these is a load, an add and a store through the parser pointer. They split the basic blocks of the hot
paths, and the Go compiler cannot merge them, because the slow path of every terminal is a library call. The cost is
visible:

- In [Performance](../../performance.md), generated Go with finite compute limits takes 1.30–1.47× its uncontrolled
  `Parse` time and 1.47–1.61× its uncontrolled `ParseValue` time (CodePoints).
- The hand-lowered JSON parser of record 092 counts the same exact units in 44.0 instructions per byte, against 40.9
  without units. Exact units are therefore not inherently expensive: an ideal lowering pays about 8% for them. The
  rest of today's 30–61% is how they are counted.

### What the specification already allows

[Checks and Interruptions](../../../spec/runtime/parsing.md#checks-and-interruptions) already contains everything
that block units need:

- **Counting.** Units may be added "in any grouping, but never before the event happens". A block adds the units of
  its events at its exits, and a scan adds what it advanced over after the scan or after each chunk.
- **Checks.** The list of required check points:
  1. entries of rules on a cycle and steps of growths;
  2. loop back-edges, a scan after each chunk of at most B units;
  3. after sized events;
  4. before deliveries;
  5. stream demands under the default limit;
  6. the end of the parse.

  Each check first adds the pending units, so that the counter it compares is exact.
- **The decision.** `LimitCompute` holds "if and only if its total exceeds `Compute`". The decision depends only on
  the events, wherever extra checks are placed.
- **Overshoot.** At most K + B units, plus a sized event, with K = max(4096, A).

The specification permits block units and requires no change for them. The work is in the middle end and the
printers.

### The default limit

The default `Compute` is `max(2^20, 1024 * n)` ([Default Limits](../../../spec/runtime/parsing.md#default-limits)).
A normal JSON parse counts about 2.4 units per byte ([record 076](076-logical-compute-units.md)), YAML about 24 per
unit ([log 125](../../optimizations/logs/125-default-budget-cost.md)). So an input that reaches the default costs
roughly 40 to 430 times a normal parse of the same length, depending on the grammar. Record 079 derives a bound
`c * n + k` for Linear grammars and reports it without applying it. It was meant to replace the default once the
proof confirms its constants. This record examines whether that replacement serves the purpose of the default.

## Goals

- Units, the `LimitCompute` decision, `LimitDepth`, the values, errors, deliveries, Documents and streams stay as
  today on every input, backend and setting.
- One plan of units and checks, made once in the middle end. Every printing tier consumes it, so that the exact tier,
  the fast tier and TypeScript cannot drift apart.
- No per-terminal unit work on the success path. A check only where the specification requires one.
- For part 2: a default that is sound, never rejecting an input that a correct parse completes within its class
  bound, and an honest statement of what it protects against.

## Non-Goals

- Changing the unit table, the check points of the specification, K, B or the overshoot bound.
- The VM's counting ([Design](#the-vm)).
- Deciding the default limit. That is the owner's decision ([Decisions](#decisions)).
- A memory bound for missing-token insertion, which [Classification](../../../spec/runtime/parsing.md#classification)
  leaves outside every class.

## Design: Block Units

### The counter

A parser keeps the position counter `Units` and a **units anchor** `UnitsAt`, an offset into the input. Under
`CodePoints` it also keeps two counts of continuation bytes:
- `Adj`, the continuation bytes before the position;
- `AdjAt`, the value of `Adj` at the anchor.

The **counter** of the parse, the sum that every check compares, is

`Units + span`, where `span = (Pos − UnitsAt) − m · (Adj − AdjAt)`

Here `m` is 0 under `Bytes` and 1 under `CodePoints`.

**Invariant.** Between two operations, the counter equals the sum of the units of the events performed so far.

- **Advancing terminals add nothing.** A literal, a class or `.` advances `Pos`, and the span grows by exactly the
  position units it advanced over, which is the unit of [Compute Units](../../../spec/runtime/parsing.md#compute-units).
  A terminal that advances over a non-ASCII character adds `size − 1` to `Adj`, only on its multi-byte path. A literal
  that contains non-ASCII text adds its static count of continuation bytes, which is the approach of record 092. On
  ASCII input, `Adj` is never touched. Under `Bytes` it is never read.
- **A fold** adds the span to `Units` and moves the anchor to the position: `Units += span; UnitsAt = Pos; AdjAt =
  Adj`. The counter does not change.
- **The position moves only forward between folds.** Every operation that moves `Pos` without advancing over input
  folds first and then moves the anchor with the position. This covers:
  - a restore after a failure;
  - a memo answer;
  - a reuse by a Document;
  - a walk that takes a record of a skip run, a run site or a scan site;
  - a leaf reuse (record 095);
  - a threshold entry (record 097).

  Input that is advanced over again after a restore is counted again, as the unit table requires, because the
  restore folded what was advanced before it.
- **Static events** add their units as constants: calls of rules that are not memoized, the call units of skipped
  alternatives, and the syntax error of a failed parse. Within a block, the pass merges them into one delta at the
  block's exits ([The pass](#the-pass)). Events whose size is dynamic keep their place as sized events: keys, values,
  comparisons, `len`, list visits, suffix copies and texts of a stream.

Any code that needs the counter computes it: the library's checks, the call protocol's check at a recursive entry,
the check of a stream demand, and the test of leaf reuse against `UnitsCheck`. Because the counter is exact at every
point and not only at checks, the library needs no help from the generated code to see it. This is why the record
prefers this representation to pending deltas in locals ([Alternatives](#alternatives-considered)).

### The pass

A pass of the Exec stage, `block-units`, runs after the passes that shape control flow and before the language passes
and the printers. It rewrites the primitives whose contract charges units into forms that do not, and it inserts:

- `units.add(n)`, a static delta at the exit of a block;
- `units.fold`, before every move of the position that does not advance;
- `units.check`, at the check points below.

It applies only to tables with logical compute units. A table without limit controls has none of these.

- **Blocks.** A block is a region of straight-line control flow between two of the following: a fold, a check, a
  sized event, a call, or the entry and exits of a function. The delta of a block at an exit is the sum of the static
  events on the path from its entry to that exit. Different exits can have different deltas, for example the success
  and failure exits of an alternative.
- **Calls.** A call is a block boundary, but not a fold. The callee may check, and its check sees the exact counter
  through the span. The caller adds its static delta before the call when the callee can check: when the callee
  contains a check point, directly or through its calls. The call's own unit is part of that delta. A callee that
  cannot check takes the caller's delta at the caller's next exit. The unit of the call then moves from the callee's
  entry to the caller's block. Both are allowed, because the event of the call has happened when the delta is added.
- **Checks.** The pass places a check exactly at the required points 1 to 6. Point 1 lives in the call protocol,
  points 4 and 5 in the library's delivery and demand code, and point 3 with each sized event.
  - **Scans.** A scan becomes a loop over a chunk whose end is at most B position units ahead, with no test inside the
    loop, followed by a check. Under `CodePoints` the bound of a chunk is B bytes, which is at most B units.
  - **Skipped alternatives.** The call units of a skipped alternative join the delta of the block that selects the
    other path. A skip whose units exceed K becomes a sized event followed by a check. Record 095 notes that
    `Fail.Calls` can grow exponentially with the nesting of rules, and the sized-event clause of the overshoot bounds
    it.
  - **Long paths.** On a path between two checks whose static units can exceed K, the pass inserts checks, without
    ever splitting a literal, as the specification requires.
- **Memo bookkeeping of skips.** A skip that walks memoized calls (`SkipFail`, `SkipCall`) keeps the call protocol,
  with its checks, as record 095 defines it. Only its constant part joins a delta.

The pass is a transformation of the Exec stage and does not change the Flow stage, the unit table or the bytecode. It
declares its obligation: the counter at every check, at every exit of a function, and at every fold equals the sum of
the units of the events performed before it.

### Where the decision point moves, and why outcomes stay the same

The **decision**, whether a parse ends with `LimitCompute`, is defined on the total of the events. It is unchanged,
for these reasons:

- Every check compares the exact counter, a prefix sum of the same events.
- The counter only grows.
- The final check compares the total.

So a parse is stopped if and only if its total exceeds the limit.

**At the exact unit.** A limit equal to the total passes, and one unit less fails, on every tier, because the final
check compares the exact total and no earlier check can find a prefix sum above a limit that the total does not
exceed. The same holds for `WithComputeReport`: after a success it reports the total, after an interruption the
counter at the stopping check.

**What moves.** Only the check that stops the parse can change:
- The exact tier stops checking inside scans and at skips, so it stops at the next required check.
- The units counted after the counter first exceeded the limit stay within K + B plus one sized event, as
  specified.
- `Used` and the reported units of an interrupted parse can therefore differ from today's exact tier within that
  overshoot. This is the same latitude that record 092 already takes for the fast tier, and that backends already
  have between them.
- The trace of an interrupted parse may differ in that span, as the specification allows.

**Context and memory.** Observations still happen at checks once 256 units have passed since the last one. Fewer
checks inside scans delay an observation by at most B units, which stays within the latency bound of 256 + K + B.
Which interruption a parse reports when both the memory limit and the compute limit are exceeded can depend on where
the checks are. That is true today between backends, and the memory counts themselves differ by backend. The fast
tier never serves a finite `Memory` ([record 092](092-two-tier-generated-go-parsers.md#selection)).

**Documents.**
- An interruption clears the memo and the runs of a Document
  ([Interruption](../../../spec/runtime/documents.md#interruption)). The point where a parse stops therefore leaves no
  state that later units read, and the rule that units are "a function of the operations since its creation" holds.
- The work of a Document region (`budget.freeBegin` … `budget.freeEnd`) counts no event. The pass folds before such a
  region opens, and the region moves no position that the span would count.
- Reuse of a result moves the position without advancing over input, so it folds first.
- Leaf reuse tests the counter against `UnitsCheck` before it replays units. It reads the exact counter, because the
  counter is exact everywhere.

**Streams.**
- A check comes before each delivery, a commit and a callback with recovered errors, as today. The deliveries
  that an interruption exposes are those before the first check that stops the parse, the same on every tier.
- Under the default limit of a stream, check 5 compares the events before each demand with the limit before it. The
  demand is made in the library's refill path, which computes the exact counter from the span. So the check is exact
  per demand without the grouped comparison inside a literal or a chunk.
- The emission of an element observes the context before and after its callback, as today.

**Depth.** The pass does not touch depth counting. The skip guards keep their depth conditions, and the depth bail-out
of the fast tier is unchanged.

### Relation to record 092

Record 092 defines block units inside the fast tier's lowering: units added at the exits of blocks as position
differences, `adj` for `CodePoints`, the units of alternatives that dispatch does not enter, and checks at the
required points with the bound K. This record moves the definition into the shared pass. The fast tier consumes it
like any other tier:

- **The same plan.** The block deltas, the folds and the check points come from `block-units`. The fast tier keeps
  `Pos`, `UnitsAt` and `Adj` in locals and the exact tier in the parser. That is a choice of the printer, not of the
  plan.
- **Folds where the position is local.** The library computes the counter from the parser's position, and it cannot
  see a position that the tier keeps in a local. A tier that keeps the position in a local therefore folds:
  - before every check;
  - before every library call that reads the counter. These are the memo doors, the walks of run and scan sites,
    and the bookkeeping of skipped alternatives.

  After the fold, the parser's counter is exact and the span that the library computes is zero, so the library reads
  the same counter from either tier. When a library call moves the position itself, as a memo answer or the take of
  a record does, the tier sets its local position and anchor to the position that the call returns, and adds no
  units. This is the fold before a jump, with the fold made before the call.
- **What stays in the fast tier.** Dispatch decides by one byte where the exact tier evaluates in order, so the fast
  tier adds, at the selected case and at the failure exits of the selected alternative, the units of the alternatives
  it does not enter, from the failure summary of record 095. It also counts a shared leaf prefix as many times as the
  plain evaluation evaluates it. These are additions to the deltas that the plan gives, made by the dispatch lowering.
  They are the only unit logic of record 092 that is its own.
- **Amendment.** In record 092, Events and units and Checks are restated as consumers of this record. Step 3 of its
  sequence ("block units, checks") becomes the use of `block-units`. If this record is accepted after the fast
  `Recognize` lands, that tier is moved onto the pass in the stage of this record that changes the Go printer.

### TypeScript

The TypeScript printer takes the same plan. `units`, `unitsAt` and `adj` are numbers of the parser object. Under
`CodePoints` TypeScript positions count code points of its input encoding, so the span is the plain difference
whenever the printer's positions already count position units. Where they count UTF-16 units, the printer applies
the same adjustment as `Adj`.

### The VM

The VM runs bytecode lowered from the Flow stage, not the Exec stage, so it does not consume the pass. It keeps per-event
counting in its instruction handlers. The reasons:
- A handler already reads and writes the parser state, and its dispatch dominates the cost of one add.
- Moving the plan into bytecode would add instructions and change [the bytecode
  specification](../../../spec/bytecode/README.md) for a gain that is not measured.

The counter representation is independent of the plan. The VM can adopt the span invariant inside its handlers
without new instructions: advancing handlers stop adding, and restores and memo answers fold. A later record can
decide that on a measurement. The totals stay those of the unit table either way.

### The control

The pass is a mechanism of [record 080](080-optimization-management.md) with one setting, `block-units`. With the
setting off, the printers emit the per-event units of today. The parity tests compare units, decisions and outcomes
with the setting on and off, as they do for other settings, but not `Used` of an interruption. The mechanism ID, its
kind, and the log of its window are assigned when the stage that adds the setting is planned.

## Design: The Default Limits

### What the constant is

A grammar constant `K` appears in the proof as the "K from scratch", and it is tempting to read it as the constant of
the default. That `K` is not a cost constant. In [Classification](../../../spec/runtime/parsing.md#classification) and the
[theorem](../../../spec/proofs/linear-cost.md#theorem-linear-cost), `K` is the number of combinations of variable
values at one position, which is 1 for a grammar without variables. A default of `2 * K * n` would be `2n`, below the
2.4 units per byte of a normal JSON parse. The constant that bounds units per position unit is the `c` of the budget
of record 079: `c = K * Σ_r E(r) * B(r)`, with `k = c + 2`. It includes `K`. In what follows, `c_G` is that constant.

### Whether it is computable

Yes. `lint.Classify` and `sxir lint -classify` report `Budget{PerUnit: c, Fixed: k}` for every grammar of the class
Linear ([record 079](079-derived-compute-budget.md#the-report)). The shared middle end can compute it from Core IR, as
the classifier does, and the generator can store it in the module. It is absent for every other class, and for every
parse with missing-token insertion.

**It is not yet a proven bound.** The theorem gives "a constant c", not this formula. Record 079 calls its table "the
classifier's reading of the lemmas, to be confirmed", and Lemmas 4 and 5 are outlines with the open steps that the
proof lists. Applying `c_G` as a default before that confirmation is the case that record 079 rejects: a default
below the true bound rejects valid inputs.

### Values on the corpus

| Grammar | Class | `c_G` (budget per unit) | `2 * c_G` | Against today's 1024 |
|:--|:--|--:|--:|--:|
| JSON (`testdata/grammars/json`) | Linear | 634 (`k` = 636) | 1268 | looser by 1.24× |
| CSV (`testdata/grammars/csv`) | Polynomial, n³ | none | — | stays |
| XML (`testdata/grammars/xml`) | Unknown, witnessed n² | none | — | stays |
| Calculator (`examples/calculator/calc.sxir`) | Linear | 162 (`k` = 164) | 324 | tighter by 3.2× |
| Left-recursive calculator (`examples/calculator/calc_lr.sxir`) | Linear | 512 (`k` = 514) | 1024 | equal |

The figures are the output of `sxir lint -classify -g <grammar>` at the base of this record (`8c25111a5`).

Measured soundness, from record 079: the largest measured units are 0.019 of the bound for JSON. The derived bound is
loose, at 17 to 53 times the largest count, because it adds every part of every rule and takes `2K` evaluations for
each.

### What a derived default can and cannot do

- **For a Linear grammar, no input reaches the default when `c_G` is at most 1024**, provided the bound is sound: every
  parse costs at most `c_G * (n + 1)`. Lowering the default toward `2 * c_G * n` therefore stops no input that today's
  default lets through, and raising it changes nothing. The derived default only matters where `c_G > 1024`, like the
  grammar with 280 variables in record 079 that needs 6.57 million units on one character. There it raises the
  default, and prevents a false rejection.
- **The cost of hostile inputs, 40 to 430 times a normal parse before the limit stops them, comes from grammars
  outside Linear.** Among the five corpus grammars, those are CSV (polynomial) and XML (unknown). The proposal
  keeps 1024 for them. No constant of the grammar bounds their cost ([Classification](../../../spec/runtime/parsing.md#classification)),
  so a tighter default for them is a choice of headroom over measured normal costs, not a derivation.
- **A tighter derivation would not change this.** A version of record 079's bound within 2 times the measured worst
  case would still sit above every parse of the grammar, by construction.

### Options for `Compute`

- **A. Keep `max(2^20, 1024 * n)`.** It is sound for every grammar whose single evaluation fits 2^20. It does not fix
  the false rejection of record 079's example.
- **B. `max(2^20, 2 * c_G * n)` for Linear, 1024 otherwise (the proposal).**
  - It loosens JSON and changes nothing for hostile inputs.
  - It applies an unconfirmed constant.
  - It also needs `k`: on short inputs, a grammar with a large `k` is rejected by `max(2^20, …)` without it.
- **C. `max(2^20, 1024 * n, c_G * n + k_G)` for Linear, today's formula otherwise (recommended).**
  - The derived bound becomes a floor. No grammar gets a smaller limit than today, so even an unsound `c_G`
    rejects nothing that today's default accepts. A safety factor would only loosen the limit: the floor can only
    raise it, so an unsound constant fails to help but never rejects.
  - A grammar whose single evaluation costs more than 2^20 is no longer rejected.
  - It does not wait for the proof, because it can only accept more inputs, and those within a bound that the
    classifier derives.
  - Its cost is one constant per start rule in the module and the protocol, and a sentence in
    [Default Limits](../../../spec/runtime/parsing.md#default-limits).
- **D. A smaller universal constant, such as `max(2^20, 256 * n)`.**
  - It cuts the hostile exposure by 4 for every class.
  - It keeps about 10 times headroom over YAML's 24 units per unit.
  - It risks rejecting valid inputs of grammars costlier than the corpus. Only measurements support it, which record
    079 rejects as a basis for a default.
  - It can be combined with C.

### `Memory`

A finite default `Memory` cannot give the same decision on every backend, because the count depends on the backend,
the position unit and the artifact ([Memory Limit](../../../spec/runtime/parsing.md#memory-limit)). A default that
trips would make a valid input fail on one backend and pass on another, under default options.

Outside missing-token insertion, the memory of a parse is at most proportional to its cost plus the input
([Time and Memory](../../../spec/runtime/parsing.md#time-and-memory)), so the default `Compute` already bounds it. A
memory default could only add protection where cost does not bound memory. That is the parse with missing-token
insertion, which has its own insertion limit.

- **M1. Keep `Unlimited` (recommended).**
- **M2. `α_backend * Compute + β * n`.** Here `α` would be the largest bytes per unit of the backend. As long as
  `α` is sound, it never trips before `Compute` does. It is a per-backend constant that must be maintained, and it
  adds memory observations to every default parse.
- **M3. A large fixed cap**, for example 4 GiB. It is backend-dependent at the margin, and it protects only hosts
  smaller than the cap.

## Decisions

These are for the owner; the record proposes but does not decide.

1. **Block units** as designed: the span invariant, one Exec-stage pass consumed by the exact and fast tiers of Go and
   by TypeScript, and checks only at the required points. The VM is unchanged. Recommended.
2. **The VM** keeps per-event counting. Adopting the span invariant in its handlers is left to a later measured
   record. Recommended. The alternative is a Flow-stage pass that also feeds the bytecode, at the cost of new
   instructions.
3. **The default `Compute`**: options A to D. Recommended: C. D only if the owner wants a lower
   exposure for non-Linear grammars at the risk of rejecting valid inputs.
4. **The default `Memory`**: M1, M2 or M3. Recommended: M1.

## Alternatives Considered

- **Pending deltas in locals, as in record 092, for the exact tier too.** Every call would have to add the pending
  delta first, because a callee may check. The library could not see the counter at a stream demand or a leaf reuse
  inside a block, so check 5 would need the grouped comparison generalized to whole blocks. The span invariant makes
  the counter exact everywhere at the price of one fold per restore. Restores are on failure paths.
- **Counting continuation bytes at a fold** instead of keeping `Adj`. It reads the span again under `CodePoints`.
  `Adj` costs nothing on ASCII input.
- **A pass at the Flow stage**, the reserved `charge` slot of [the Flow passes](../pass-pipeline.md#the-flow-passes),
  so that the VM shares the plan. That would put the plan into bytecode, which the VM does not need for exact totals
  ([The VM](#the-vm)).
- **Fewer checks than the specification requires**, for example none on back-edges of loops that call rules. This
  would break the overshoot bound and the latency of cancellation.

## Testing

- **Parity by setting.** Every corpus grammar is generated with `block-units` on and off, and the outcomes, errors,
  unit totals, memo reports and delivered elements are compared, in both position units, for Go and TypeScript. For
  an interruption, the decision is compared, not `Used`.
- **Exact boundary.** For each grammar and input, the limit is set to the total and to the total less one. The first
  succeeds, the second fails with `LimitCompute`, on every tier.
- **Folds.**
  - `x? y`, a loop and a choice, each failing after advancing over non-ASCII input, under `CodePoints`.
  - A memo answer, a Document reuse, a run-site take and a leaf reuse right after advancing in the same block.
- **Scans.** A class repetition longer than B. A limit inside the scan: the overshoot stays within K + B.
- **Streams.** Under the default limit, a grammar and an input where the events before a demand exceed the limit
  before it in the middle of a literal and in the middle of a scan chunk, compared with the engine.
- **Large skips.** A skip whose summary has more than K call units.
- **Overshoot.** An instrumented test records the counter at every check and asserts the K + B bound between
  checks.

## Expected Effect

All figures below are **inferred, not measured**.

- **Exact tier, Go.** Removing the per-terminal adds and the per-iteration checks of scans should take most of the
  1.30–1.61× of limit controls. The estimate is from record 092's hand-lowered JSON parser, which pays about 8% for
  exact units. The remaining cost is the call units, the checks on loops that call rules, and the folds at restores.
  Estimate: 1.08–1.20× of the uncontrolled time for `Parse` and `ParseValue`, unverified.
- **Fast tier.** No change to record 092's target, because it already planned block units. The gain is one
  implementation instead of two.
- **TypeScript.** The same structure as Go, so a similar share is expected, unverified.
- **Default limit, option C.** No change on the corpus. The three Linear grammars have `c_G` of at most 634, below
  1024, and `k_G` below 2^20, and CSV and XML have no budget. It accepts only inputs that today's default falsely
  rejects, in grammars whose bound passes 1024 per unit or 2^20 in all.
- **Default limit, option B.** JSON's default would rise by 1.24 times, the calculator's would fall by 3.2 times, and
  the left-recursive calculator's would not change. No input of these Linear grammars reaches either default if the
  bound is sound. The hostile exposure of CSV and XML would not change.

## Implementation Sequence

1. This record, reviewed and the owner's decisions recorded.
2. The pass `block-units` and its verifier at the Exec stage. The library gets `UnitsAt` and `Adj`, folding jumps
   and counter-aware checks, which is a protocol bump. The Go exact tier prints the plan behind the setting.
3. The fast tier of record 092 moves onto the pass, and record 092 is amended.
4. TypeScript prints the plan.
5. The default limit as decided, with its spec text, the module constant and the protocol bump.
6. A timed window for JSON, XML and the calculator, recorded in an optimization log, with the setting's state
   decided there.

## Limitations and Open Questions

- The share of today's limit-control cost that each part removes is not measured. The window of step 6 measures it.
- How TypeScript positions relate to position units under `CodePoints` needs to be checked against its printer
  before step 4.
- The constant `c_G` is unconfirmed by the proof. Option C does not depend on it for soundness. Options B and D do.
