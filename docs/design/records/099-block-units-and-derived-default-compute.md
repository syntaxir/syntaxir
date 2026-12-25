# 099. Block Units and a Grammar-Derived Default Compute Limit

- **Status**: Accepted
- **Author**: @ornew
- **Date**: 2026-12-13

## Summary

A generated parser with limit controls counts compute units event by event, and a large share of what it spends on
units is that bookkeeping, not the events. This record makes two proposals.

1. **Block units.** Input advanced over is not counted per terminal but derived from positions: the counter of a
   parse is always `Units + Pos − Adj`, and every move of the position that advances over no input folds its
   distance into `Units`. This representation is one setting of the whole parser, which the printer and the library
   share. Passes of the Exec stage then plan where every tier of a generated parser counts and checks units. Other
   events are added as static deltas, which are never pending at a check, a call or a demand. Checks stay at the
   points that
   [Checks and Interruptions](../../../spec/runtime/parsing.md#checks-and-interruptions) requires and no others. The
   exact tier of Go, the fast tier of [record 092](092-two-tier-generated-go-parsers.md) and generated TypeScript
   all print the same plan. The VM keeps counting per event. Units, the `Compute` decision, values, errors and
   deliveries stay the same. What depends on where a parse stops can move within the overshoot that the
   specification already allows: `Used`, the trace, `Hotspot`, and memory observations. The owner decided that
   `Hotspot` may vary like `Used`, so the only normative text is a sentence that says so.
2. **A grammar-derived default `Compute`.** This part evaluates replacing `max(2^20, 1024 * n)` with
   `max(2^20, 2 * c_G * n)` for grammars of the class Linear, where `c_G` is the per-unit constant of the derived
   budget of [record 079](079-derived-compute-budget.md). The constant is computable today. With the budget corrected
   to charge actions by what they build and memoized rules three evaluations, the proposal would loosen the default
   for JSON by 3.4 times and for the left-recursive calculator by 1.7 times, and tighten it for the calculator by 2.1
   times. JSON's bound no longer fits under today's default. Where the derived bound is sound and fits under the
   default, no parse of a Linear grammar reaches the default, so a derived default for those grammars cannot cut
   what a hostile input costs. Hostile inputs are expensive in grammars outside Linear, and the proposal
   leaves those grammars at 1024. The owner decided to keep the default formula and add the derived bound as a
   floor, so that grammars whose cost passes the default are not falsely rejected. Not counting at all on the
   default path of a Linear start rule waits until the proof confirms the bound. `Memory` stays `Unlimited` by
   default ([Decisions](#decisions)).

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
- A default limit other than the decided one ([Decisions](#decisions)).
- A memory bound for missing-token insertion, which [Classification](../../../spec/runtime/parsing.md#classification)
  leaves outside every class.

## Design: Block Units

### The counter

(Amended 2026-12-14, at implementation: the first version kept a units anchor `UnitsAt` and the value `AdjAt` of
`Adj` at it, and every fold moved both. The anchor is not needed. A fold that adds the distance of the move to
`Units` leaves the counter unchanged without one, and `Adj` then only accumulates. The counter below is the one
that the Go library implements.)

A parser keeps the counter's **base** `Units` and an accumulator `Adj` of the bytes of the input that the position
has advanced over and that count no unit. Only terminals add to `Adj`: under `CodePoints`, a terminal adds the
bytes less the position units that it advanced over. For valid UTF-8, that is the continuation bytes advanced over.
An invalid byte, which [Parsing](../../../spec/runtime/parsing.md) reads as one position holding U+FFFD, adds 0.

The **counter** of the parse, the sum that every check compares, is

`Units + Pos − Adj`

`Units` is unsigned and the sum is taken modulo 2^64, so a base below zero needs no special case. A parse starts
with `Adj` = 0 and `Units` = `Adj − Pos`, so the counter starts at 0 at any start position.

`Adj` is never read as a position:
- no mark, memo entry, record, slot or Document entry stores it;
- no jump needs or changes it;
- nothing converts a position to it.

This leaves the memo entries, the records and their `Memory` count unchanged. It does not interact with the
(byte, unit) shift of record 082 or the lazy positions of record 088. Comparisons in position units that other
mechanisms make, such as the threshold of record 097, do not use `Adj`.

**Invariant.** At every point, the counter equals the sum of the units of the events performed so far, less the
**pending delta**: the static events of the current block that are not yet added ([The pass](#the-pass)). The pending
delta is zero at every check, every call, every fold, every exit of a function and, in a parse that can demand input,
before every terminal ([Streams](#where-the-decision-point-moves-and-why-outcomes-stay-the-same)). Where no pass
merges static events, the pending delta is always zero, and the counter equals the per-event counter at every point
outside a literal that is still comparing.

- **Advancing terminals add nothing to `Units`.** A literal, a class or `.` advances `Pos`, and `Pos − Adj` grows by
  exactly the position units it advanced over, which is the unit of
  [Compute Units](../../../spec/runtime/parsing.md#compute-units).
  - A class or `.` that advances over a multi-byte character adds `size − 1` to `Adj`, only on its multi-byte path.
  - A literal adds its static count of bytes less positions, which is the approach of record 092.
  - A literal that contains U+FFFD is the exception. It can match an invalid byte, which takes one byte and one
    position, where the encoding of U+FFFD takes three bytes. So such a literal adds to `Adj` the bytes less the
    positions that it actually advanced over, computed when it matches. For example, `"x\u{FFFD}"` on the input `x`
    `0xFF` advances over 2 bytes and 2 positions, adds 0 to `Adj`, and counts 2 units.

  On ASCII input a terminal that matches never touches `Adj`.
- **A failed literal counts nothing.** A literal that fails ends at its start, as every matcher of the library does
  with either setting: its comparison moves `Pos` forward and its failure sets it back, and neither is an event, so
  the counter is that of its start and `Adj` does not change.
- **A fold** is a move of the position to a target `t` that advances over no input. It adds the distance to the base,
  `Units += Pos − t; Pos = t`, so the counter does not change. Every operation that moves `Pos` without advancing over
  input is a fold. This covers:
  - a restore after a failure, including the restores of a recovery;
  - a memo answer, and the end of a growth of left recursion that takes its grown result;
  - a reuse by a Document;
  - a walk that takes a record of a skip run, a run site or a scan site, and the steps that a run takes;
  - a level of an Operators Rule that takes a carried operand (record 087);
  - a leaf reuse (record 095);
  - a threshold entry (record 097).

  In the Go library a fold is one function, `Jump`. The library's own moves of the position call it, and the printer
  prints every Exec-stage assignment of the position as a call of it. Apart from folds, only terminals move the
  position.

  Input that is advanced over again after a restore is counted again, as the unit table requires, because the
  restore folded what was advanced before it. For example, take `("é" "x" / "é" "y")` on `éy` under `CodePoints`,
  from a counter of 0:
  - The first alternative advances over `é`, with `Pos` = 2 and `Adj` = 1, a counter of 1, and fails at `x`.
  - The restore folds 2 into `Units` and sets `Pos` to 0. The counter stays 2 + 0 − 1 = 1.
  - The second alternative advances over `é` and `y`, with `Pos` = 3 and `Adj` = 2, a counter of 2 + 3 − 2 = 3.
  - The total is 3 units, one for each terminal that advanced.
- **Static events** add their units as constants: calls of rules that are not memoized, the call units of skipped
  alternatives, and the syntax error of a failed parse. Within a block, the pass merges them into one delta, added
  where the pending delta must be zero ([The pass](#the-pass)). Events whose size is dynamic keep their place as
  sized events: keys, values, comparisons, `len`, list visits, suffix copies and texts of a stream.

Any code that needs the counter computes it: the library's checks, the call protocol's check at a recursive entry,
the check of a stream demand, and the test of leaf reuse against `UnitsCheck`. Each of them runs where the pending
delta is zero:
- the checks, by the definition of a block;
- a call, because a call is a block boundary;
- a demand, before the terminal that makes it ([Streams](#where-the-decision-point-moves-and-why-outcomes-stay-the-same)).

Leaf reuse is therefore unaffected: its test runs at the start of a call. Because the counter is exact at all these
points, the library needs no help from the generated code to see it. This is why the record prefers this
representation to pending deltas held only in locals ([Alternatives](#alternatives-considered)).

### The pass

(Amended 2026-12-14, at implementation: the first version made the whole of block units one Exec-stage pass that
also inserted the folds. The representation of the counter is now the parser-wide setting of
[The control](#the-control), and a fold is the only way to move the position without advancing, so no pass inserts
folds. The plan below is made by passes of the Exec stage under their own settings, each of which applies only to a
parser with block units. Until they land, the printer keeps the per-event placement of static events and checks,
and the counter is the per-event counter at every point.)

The passes of the Exec stage run after the passes that shape control flow and before the language passes and the
printers. They insert:

- `units.add(n)`, a static delta at the exit of a block;
- `units.check`, at the check points below.

They apply only to tables with logical compute units. A table without limit controls has none of these.

- **Blocks.** A block is a region of straight-line control flow between two of the following: a fold, a check, a
  sized event, a call, or the entry and exits of a function. The delta of a block at an exit is the sum of the static
  events on the path from its entry to that exit. Different exits can have different deltas, for example the success
  and failure exits of an alternative.
- **Calls.** A call is a block boundary, but not a fold. The caller adds its pending delta before the call, so the
  callee, and any library code it reaches, sees the exact counter. The unit of a call of a rule that
  is not memoized may be added by the caller, as part of that delta, rather than at the callee's entry.
- **Terminals in a parse that can demand input.** In a table that a stream entry reaches, a terminal can demand input,
  and the demand is a check (check 5). So the pass adds the pending delta before every terminal of such a table.
  Static events there merge only with the static events next to them. In a table that no stream entry reaches, the
  delta waits for the block's exit.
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
declares its obligation: the pending delta is zero, so the counter equals the sum of the units of the events
performed before it, at each of these points:
- every check;
- every call;
- every fold;
- every exit of a function;
- every terminal of a table that a stream entry reaches.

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

**What moves.** Only the check that stops the parse, or observes, can change. The exact tier stops checking inside
scans and at skips, so it stops at the next required check. The units counted after the counter first exceeded the
limit stay within K + B plus one sized event, as specified. Here K is the path bound of
[Checks and Interruptions](../../../spec/runtime/parsing.md#checks-and-interruptions), max(4096, A), not the
combination count K of Classification. Everything that depends on where the parse stops can differ from today's
exact tier, as it can today between backends:

- **`Used` and the reported units** of an interrupted parse, within the overshoot. The specification states this
  latitude, and record 092 already takes it for the fast tier.
- **The trace** of an interrupted parse, within the overshoot. The specification allows this.
- **`Hotspot` and the message that names it.** The profile is ranked when the limit is found exceeded, and the
  evaluations made in the overshoot can change its first rule. The specification says that every backend ranks the
  profile the same way, but not whether `Hotspot` is the same at a stop K + B units later. The owner decided that it
  may vary within the overshoot, like `Used` ([Decisions](#decisions)), and the specification states it.
- **The kind of a dual-limit interruption.** When both `Memory` and `Compute` are exceeded, the first check that
  finds either reports it. Which check that is depends on where checks and observations fall.
- **`LimitMemory` against success.** Memory is observed only at checks, once 256 units have passed since the last
  observation, and the count of a stream falls as the stream releases its window. So a peak above `Memory` between
  two observations can be missed by one placement of checks and seen by another. Fewer checks inside scans delay an
  observation by at most B units, which stays within the latency bound of 256 + K + B.

The last three are already true today between backends, and the specification ties memory decisions to
observations, not to events. The decision of `Compute`, the total, the values, the errors and the deliveries do not
move. The fast tier never serves a finite `Memory` ([record 092](092-two-tier-generated-go-parsers.md#selection)).

**Documents.**
- An interruption clears the memo and the runs of a Document
  ([Interruption](../../../spec/runtime/documents.md#interruption)). The point where a parse stops therefore leaves no
  state that later units read, and the rule that units are "a function of the operations since its creation" holds.
- The work of a Document region (`budget.freeBegin` … `budget.freeEnd`) counts no event. The region moves the position
  only by folds, which count nothing.
- Reuse of a result moves the position without advancing over input, so it folds first.
- Leaf reuse tests the counter against `UnitsCheck` before it replays units, at the start of a call, where the
  pending delta is zero, so it reads the exact counter.

**Streams.**
- A check comes before each delivery, a commit and a callback with recovered errors, as today. The deliveries
  that an interruption exposes are those before the first check that stops the parse, the same on every tier.
- Under the default limit of a stream, check 5 compares the events before each demand with the limit before it.
  The demand is made in the library's refill path. The pending delta is zero there ([The pass](#the-pass)), so the
  counter that the library computes is exact, except inside a terminal.
- A literal of a stream advances `Pos` byte by byte while it compares (the stream matcher of the Go library). A
  literal is one event, which happens when it has matched, so the bytes that it has compared are not yet an event
  at a demand inside it. A literal that then fails counts nothing. So the demand check computes the counter at the
  **start of the current terminal**, which the matcher records when it starts, and not at `Pos`.
  - For example, take the literal `"abc"` on the input `abx`, with the counter at 2^20 − 1 before the literal. The
    demand for `c` must compare 2^20 − 1 with the limit, and the literal then fails with a syntax error. Counting
    the matched `ab` would end the parse with `LimitCompute`.
  - A class or `.` demands before it advances, so its start is the position.
  - The matcher's own movement of `Pos` while it compares is internal to the terminal. It is neither a jump nor a
    fold, and `Adj` does not change while it compares. When the literal has matched, it adds its bytes less positions
    to `Adj`. When it fails, it ends at its start and adds nothing ([The counter](#the-counter)). (Amended
    2026-12-15: an earlier amendment had a failed literal add the bytes that it compared to `Adj`, because the
    case-insensitive matchers left `Pos` inside a failed literal. That broke the matchers' position contract, which
    the flow conformance checks, and the matchers now end every failed literal at its start.)
  - Inside a terminal the grouped comparison of check 5 is therefore not needed either. Every demand compares the
    events before the terminal, which are the events before the demand.
- The emission of an element observes the context before and after its callback, as today.

**Depth.** The pass does not touch depth counting. The skip guards keep their depth conditions, and the depth bail-out
of the fast tier is unchanged.

### Relation to record 092

Record 092 defines block units inside the fast tier's lowering: units added at the exits of blocks as position
differences, `adj` for `CodePoints`, the units of alternatives that dispatch does not enter, and checks at the
required points with the bound K. This record moves the definition into the shared pass. The fast tier consumes it
like any other tier:

- **The same plan.** The counter is that of `block-units`, and the block deltas and the check points come from the
  passes of [The pass](#the-pass). The fast tier keeps `Pos` and `Adj` in locals and the exact tier in the parser.
  That is a choice of the printer, not of the plan.
- **Stores where the position is local.** The library computes the counter from the parser's position, and it
  cannot see a position that the tier keeps in a local. A tier that keeps the position in a local therefore stores
  its position and `Adj` in the parser:
  - before every check;
  - before every library call that reads the counter. These are the memo doors, the walks of run and scan sites,
    and the bookkeeping of skipped alternatives.

  After the store, the library reads the same counter from either tier. When a library call moves the position
  itself, as a memo answer or the take of a record does, the library folds the move, and the tier loads the position
  that the call leaves and adds no units. (Amended 2026-12-14 with [The counter](#the-counter): the first version
  moved a local anchor instead.)
- **What stays in the fast tier.** Dispatch decides by one byte where the exact tier evaluates in order, so the fast
  tier adds, at the selected case and at the failure exits of the selected alternative, the units of the alternatives
  it does not enter, from the failure summary of record 095. It also counts a shared leaf prefix as many times as the
  plain evaluation evaluates it. These are additions to the deltas that the plan gives, made by the dispatch lowering.
  They are the only unit logic of record 092 that is its own.
- **Amendment.** In record 092, Events and units and Checks are restated as consumers of this record. Step 3 of its
  sequence ("block units, checks") becomes the use of `block-units`. If this record is accepted after the fast
  `Recognize` lands, that tier is moved onto the pass in the stage of this record that changes the Go printer.

### TypeScript

The TypeScript printer takes the same counter and plan. `units` and `adj` are numbers of the parser object. Under
`CodePoints` TypeScript positions count code points of its input encoding, so `adj` stays 0 whenever the printer's
positions already count position units. Where they count UTF-16 units, the printer applies the same adjustment as
`Adj`.

(Amended 2026-12-26, at implementation.) TypeScript positions always count position units. Under `Bytes` a
parse reads the bytes of its input and under `CodePoints` an `Int32Array` of its code points, with one element
for each invalid byte, which reads as U+FFFD. A Document parse reads the units of its text in place, and a stream
keeps absolute positions into a buffer of the same units. A terminal therefore advances the position by exactly
the units it counts, and `adj` is always 0. The TypeScript form has no `adj`, and its counter is `units + pos`:

- An advance adds to `pos` only.
- Every other move of the position folds, `units += pos − t; pos = t`. In the library this is `jump`, which
  folds only when the grammar declares block units (`G.blockUnits`), because one library serves parsers of either
  form. Every move of the position in the library calls `jump`, the written ones and those printed from Exec IR.
- The printed rule functions and templates take the form of their parser: a move prints as `p.jump(t)` and a
  check as `p.units + p.pos > p.unitsCheck`.
- Every reader of the counter in the library computes it: checks, observations, the end check and the report.

A literal that fails ends at its start, as in Go, and counts nothing. The case-sensitive literal of a stream
compares without moving the position. The case-insensitive literal and the literal with U+FFFD compare by
moving it, so the stream records the start of such a literal, and the counter inside one counts the position
only up to that start, as the Go library does.

### The VM

The VM runs bytecode lowered from the Flow stage, not the Exec stage, so it does not consume the pass. It keeps per-event
counting in its instruction handlers. The reasons:
- A handler already reads and writes the parser state, and its dispatch dominates the cost of one add.
- Moving the plan into bytecode would add instructions and change [the bytecode
  specification](../../../spec/bytecode/README.md) for a gain that is not measured.

The counter representation is independent of the plan. The VM can adopt the counter of block units inside its handlers
without new instructions: advancing handlers stop adding, and restores and memo answers fold. A later record can
decide that on a measurement. The totals stay those of the unit table either way.

### The control

Block units are mechanism G590 of [record 080](080-optimization-management.md), with one setting, `block-units`,
of the kind printer. With the setting off, the printers emit the per-event units of today. The parity tests compare
with the setting on and off, as [Testing](#testing) states. The timed window is recorded in optimization log 224.
Until that window, `block-units` is an experiment, off by default, because record 080 adopts no setting
whose time is not measured.

(Amended 2026-12-14, at implementation: the kind was left to the review.) The setting is a printer setting of the
whole parser, not a pass of the Exec stage, because the counter is a contract between all the generated code of a
parser and its library. The library's checks, memo answers, growths of left recursion, skip walks, scans and stream
demands run between the functions of every rule, read the counter as `Units + Pos − Adj`, and fold their own moves
of the position. Under record 080 a pass can be refused for one function, which for an optimization only leaves that
function slower. Refusing block units for one function would make its count wrong. A function printed per event
in a parser with block units would count its terminals twice, once in `Units` and once in the position, and a
function printed with block units in a per-event parser would not count them at all. So the printer decides the
setting once for the parser, and the generated module records it in the grammar, where the library reads it.
Bisection turns the setting off for the whole parser.

The passes of [The pass](#the-pass) that merge static events and place checks are Exec passes with their own
settings, each applying only to a parser with block units. Refusing one of them for a function only keeps the
per-event placement there, which is exact under either counter.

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
| JSON (`testdata/grammars/json`) | Linear | 1740 (`k` = 1742) | 3480 | looser by 3.40× |
| CSV (`testdata/grammars/csv`) | Polynomial, n³ | none | — | stays |
| XML (`testdata/grammars/xml`) | Unknown, witnessed n² | none | — | stays |
| Calculator (`examples/calculator/calc.sxir`) | Linear | 240 (`k` = 242) | 480 | tighter by 2.13× |
| Left-recursive calculator (`examples/calculator/calc_lr.sxir`) | Linear | 858 (`k` = 860) | 1716 | looser by 1.68× |

The figures are the output of `sxir lint -classify -g <grammar>` with the corrected budget
([Soundness](#soundness-of-the-derived-bound)), whose derivation is still under review and may move. Before the
correction they were 634, 162 and 512.

Measured soundness, from record 079: the largest measured units were 0.019 of the uncorrected bound for JSON, so
about 0.007 of the corrected one (inferred from the ratio of the constants). The derived bound is loose because it
adds every part of every rule and counts every evaluation that the lemmas allow. A normal JSON parse counts about
2.4 units per byte.

### Soundness of the derived bound

Record 079's budget, before its correction, was too small for grammars whose actions copy text. Such a grammar is rightly Linear: the copies
cost in proportion to the captures they copy. But record 079's table charged an action 1 unit, while the unit table
charges every element and byte that the action builds. The defect is that charge in the budget, not the class.

Take a grammar whose start rule is `main = a:[a-z]* $$` with an action that joins 40 copies of `text($a)` by `+`,
grouped to the left. The uncorrected classifier rates it Linear with a budget of `24 * n + 26`. Each `+` builds a string of `k * n`
bytes, for k from 2 to 40, so a parse of `n` letters counts about `819 * n` units in its action.

Measured with `sxir parse -max-compute` on an input of 1,000 letters: the least limit that completes the parse is
820,001 units. That is the same on the closure and bytecode backends, under both position units. The budget at
`n` = 1,000 is 24,026, so the parse costs 34 times its budget. It stays under today's default, because about 820 units
per letter is below 1024. With about 45 copies or more, the cost per letter passes 1024, and today's default would
reject long valid inputs of this Linear grammar.

The fix is in the budget, and it has two parts. An action is charged by the size of what it builds, as list or tuple
elements and string bytes, a multiple of the spans of the captures it reads. A memoized or start rule counts the
three evaluations per variant and binding level of Lemma 3, where the table counted two. With both, the classifier
gives the copy grammar a budget of `4947 * n + 4949`, about 6 times the measured cost on 1,000 letters, and the
corpus values in [Values on the corpus](#values-on-the-corpus) are the corrected ones. The correction is not yet
reviewed, so these values may still move, and soundness remains to be confirmed by the proof. Option C stays safe
without it, because a floor never rejects more inputs than today. Options B and E depend on the bound being sound.

### What a derived default can and cannot do

- **For a Linear grammar whose bound fits under today's default, no input reaches the default**, provided the
  bound is sound, so that every parse costs at most `c_G * n + k_G`.
  - The bound fits for every `n` exactly when `1024 * c_G + k_G ≤ 2^20`. The worst case is `n` = 1024, where the
    two parts of the default meet. Above it, the condition implies `c_G * n + k_G ≤ 1024 * n`. The condition
    `c_G ≤ 1024` alone is not enough, because `k_G` counts too.
  - The calculator gives 245,002 and the left-recursive calculator 879,452, both within 2^20 = 1,048,576. JSON
    gives 1,783,502 and does not fit: its bound passes today's default from `n` = 602 on.
  - For grammars that fit, lowering the default toward `2 * c_G * n` stops no input that today's default lets
    through, and raising it changes nothing. The derived default matters where the condition fails: JSON, and the
    grammar with 280 variables in record 079 that needs 6.57 million units on one character. There it raises the
    default to the bound. Where the condition fails, today's default is not shown to admit every valid input, and
    a valid input whose cost passes it is rejected. For JSON that is a gap in the proof, not an observed rejection:
    normal parses count about 2.4 units per byte, far below 1024.
- **When the bounds of the Linear grammars fit under the default (the condition above), the cost of hostile inputs,
  40 to 430 times a normal parse before the limit stops them, comes from grammars outside Linear.** A Linear grammar
  whose bound does not fit, like JSON, is not shown to stay below the default, but its cost is still bounded by the
  grammar. The grammars whose cost no constant bounds are, among the five corpus grammars, CSV (polynomial) and XML
  (unknown). The proposal keeps 1024 for them. No constant of the grammar bounds their cost ([Classification](../../../spec/runtime/parsing.md#classification)),
  so a tighter default for them is a choice of headroom over measured normal costs, not a derivation.
- **A tighter derivation would not change this.** A version of record 079's bound within 2 times the measured worst
  case would still sit above every parse of the grammar, by construction.

### Options for `Compute`

- **A. Keep `max(2^20, 1024 * n)`.** It can falsely reject valid inputs of every grammar whose bound does not fit under
  it (the condition above). Examples are record 079's grammar with 280 variables, whose single evaluation exceeds
  2^20, and grammars whose actions copy text at more than 1024 units per position unit
  ([Soundness](#soundness-of-the-derived-bound)). Otherwise it never stops a valid parse of a Linear grammar.
- **B. `max(2^20, 2 * c_G * n)` for Linear, 1024 otherwise (the proposal).**
  - It loosens JSON and the left-recursive calculator, and changes nothing for hostile inputs.
  - It applies an unconfirmed constant.
  - It also needs `k`: on short inputs, a grammar with a large `k` is rejected by `max(2^20, …)` without it.
- **C. `max(2^20, 1024 * n, c_G * n + k_G)` for Linear, today's formula otherwise (decided).**
  - The derived bound becomes a floor. No grammar gets a smaller limit than today, so even an unsound `c_G`
    rejects nothing that today's default accepts. A safety factor would only loosen the limit: the floor can only
    raise it, so an unsound constant fails to help but never rejects.
  - A grammar whose single evaluation costs more than 2^20 is no longer rejected.
  - It does not wait for the proof, because it can only accept more inputs, and those within a bound that the
    classifier derives.
  - Its cost is one constant per start rule in the module and the protocol, and a sentence in
    [Default Limits](../../../spec/runtime/parsing.md#default-limits).
  - **Trade-off.** Where the bound is loose and passes today's default, C raises the ceiling that a hostile input
    meets, up to `c_G * n + k_G`. That is up to `c_G / 1024` times today's ceiling for long inputs, and up to
    `k_G / 2^20` times for short ones. If the bound is sound, no input of the grammar reaches either ceiling, so
    nothing is lost. If it is not sound, an input can cost more before it is stopped than it can today.
- **D. A smaller universal constant, such as `max(2^20, 256 * n)`.**
  - It cuts the hostile exposure by 4 for every class.
  - It keeps about 10 times headroom over YAML's 24 units per unit.
  - It risks rejecting valid inputs of grammars costlier than the corpus. Only measurements support it, which record
    079 rejects as a basis for a default.
  - It can be combined with C.
- **E. No counting on the default path of a confirmed Linear grammar.** Record 092 keeps the counter "until the
  default compute limit is discharged statically".
  - When the bound is confirmed and fits under the default (the condition above), a parse that the bound covers
    cannot reach the default. Under option C the default is never below the bound, so the condition holds for every
    Linear start rule. Under A or D it holds only where `1024 * c_G + k_G ≤ 2^20`, which on the corpus excludes
    JSON. Such a parse, with the default `Compute`, no report and no context, needs no counter,
    no checks and no folds: it runs the code of a parser without limit controls.
  - **Scope.** E is decided per start rule, since the class, the budget and the fit condition belong to a start
    rule. A grammar can have E for one start rule and not for another. The bound is of the parse of a whole input
    from that start rule, so E serves only the batch entry points on a whole input of known length:
    - `Parse`, `ParseValue` and `Recognize` on a string;
    - their reader forms with a size (`ParseReaderAt`, `ParseValueReaderAt`, `RecognizeReaderAt`). These take the
      default `Compute` of the size and decide limits as for the string ([Reader
      Input](../../../spec/runtime/parsing.md#reader-input)).

    Every other parse keeps the counter:
    - an explicit `Compute`, a `WithComputeReport`, a context, or a finite `Memory`;
    - **reader parses of chunks** (`ParseReader`), which take the rules of a stream;
    - **streams.** Their default limit compares the events before each demand at `d` with the limit at `d`. E
      would need a lemma on prefixes, that the events before a demand at `d` are at most `c_G * (d + 1) + k_G`,
      which the proof does not state. Texts of a stream also cost the length of their result each time they are
      read, which is the copy problem again;
    - **Documents.** A Document parse is bound by Lemma 12 and its corollary, which are argued and not proved;
    - **parses with missing-token insertion**, which are outside every class;
    - **`ParsePrefix`** of a rule that is not a start rule, which the classification does not cover.
  - Its effect on the default path is larger than that of block units. It removes the whole cost of counting, about
    8% even in record 092's hand-lowered parser, while block units leave the counter and the checks.
  - It needs the proof to confirm the bound, and a bound that is actually sound
    ([Soundness of the derived bound](#soundness-of-the-derived-bound)). It needs two lowerings of each function, or
    the selection of record 092, which prints them. It serves only Linear grammars: three of the five on the corpus with C, and two
    (the calculators) with A or D.
  - It does not replace block units, which serve the other parses and the other classes. It can be combined with A,
    C or D.

**Other levers for the exposure of grammars outside Linear**, besides D:
- **A default by class.** A lower constant for Polynomial and Unknown grammars, for example 256, and 1024 for the
  class Linear given an environment bound. It is still a choice of headroom, but it confines the risk of rejecting a
  valid input to the classes that have no promise.
- **A default declared by the grammar.** A pragma lets the author state the default `Compute` per unit, checked by
  the classifier against the budget where there is one. The author knows the normal cost of the language.
- **Fixing the causes.** The `super-linear` hints and `@linear` already show where the cost grows. Making the
  corpus grammars Linear removes the exposure, as record 097 does for one cause.
- **A repeat limit.** A limit on the evaluations of one rule at one position and level, the measure that `Hotspot`
  ranks. It stops the polynomial causes directly and is independent of the input length. It would be a new
  normative limit with its own record.

### `Memory`

A finite default `Memory` cannot give the same decision on every backend, because the count depends on the backend,
the position unit and the artifact ([Memory Limit](../../../spec/runtime/parsing.md#memory-limit)). A default that
trips would make a valid input fail on one backend and pass on another, under default options.

Outside missing-token insertion, the memory of a parse is at most proportional to its cost plus the input
([Time and Memory](../../../spec/runtime/parsing.md#time-and-memory)), so the default `Compute` already bounds it. A
memory default could only add protection where cost does not bound memory. That is the parse with missing-token
insertion, which has its own insertion limit.

- **M1. Keep `Unlimited` (decided).**
- **M2. `α_backend * Compute + β * n`.** Here `α` would be the largest bytes per unit of the backend. As long as
  `α` is sound, it never trips before `Compute` does. It is a per-backend constant that must be maintained, and it
  adds memory observations to every default parse.
- **M3. A large fixed cap**, for example 4 GiB. It is backend-dependent at the margin, and it protects only hosts
  smaller than the cap.

## Decisions

The owner decided the questions of the proposal as recommended on 2026-12-14:

1. **Block units** as designed: the span invariant, one Exec-stage pass consumed by the exact and fast tiers of Go and
   by TypeScript, and checks only at the required points. On a `LimitCompute` interruption, `Used` and `Hotspot` may
   differ between backends and settings within the overshoot. This settles the question of `Hotspot`:
   [Interruptions](../../../spec/runtime/parsing.md#checks-and-interruptions) states it beside `Used`, and the
   conformance tests compare neither. (Amended 2026-12-14, at implementation, within this decision: the counter
   is `Units + Pos − Adj` without an anchor, and `block-units` is a printer setting of the whole parser, with the
   merging of static events and the placement of checks as Exec passes under their own settings
   ([The counter](#the-counter), [The control](#the-control)).)
2. **The VM** keeps per-event counting. Adopting the counter of block units in its handlers is left to a later measured
   record. Rejected: a Flow-stage pass that also feeds the bytecode, at the cost of new instructions.
3. **The default `Compute`** is option C now: `max(2^20, 1024 * n, c_G * n + k_G)` for a Linear start rule, today's
   formula otherwise. Option E, no counting on the default path, follows only after the proof confirms the bound and
   its soundness is shown, by its own amendment of this record. Rejected: A, which can falsely reject valid inputs of
   grammars whose bound does not fit; B, which applies an unconfirmed constant and can lower a default; D, which
   risks rejecting valid inputs on measurements alone.
4. **The default `Memory`** is M1, `Unlimited`: the default `Compute` already bounds memory outside missing-token
   insertion. Rejected: M2, a per-backend constant that adds observations to every default parse, and M3, a cap
   that depends on the backend at its margin.

## Alternatives Considered

- **Pending deltas in locals, as in record 092, for the exact tier too.** Every call would have to add the pending
  delta first, because a callee may check. The library could not see the counter at a stream demand or a leaf reuse
  inside a block, so check 5 would need the grouped comparison generalized to whole blocks. The counter of block
  units is exact at every check, call, demand and fold, at the price of one fold per restore. Restores are on failure
  paths.
- **Block units as one Exec pass that each function may refuse.** Refusing it for one function would miscount, not
  only slow that function down ([The control](#the-control)), and the library would need to know, at every check,
  which form the code around it was printed in.
- **Computing the bytes less positions of a move at a fold** instead of keeping `Adj`. It reads the input again
  under `CodePoints`, and it must decode invalid bytes as the terminals do. `Adj` costs nothing on ASCII input.
- **A pass at the Flow stage**, the reserved `charge` slot of [the Flow passes](../pass-pipeline.md#the-flow-passes),
  so that the VM shares the plan. That would put the plan into bytecode, which the VM does not need for exact totals
  ([The VM](#the-vm)).
- **Fewer checks than the specification requires**, for example none on back-edges of loops that call rules. This
  would break the overshoot bound and the latency of cancellation.

## Testing

(Amended 2026-12-14: optimization log 224 names the test of each item below that the setting has
today. The items on scans, large skips, pending deltas and the overshoot between checks belong to the
Exec passes of [The pass](#the-pass) and come with them. Amended 2026-12-26: log 224 also names the tests of
the TypeScript printer, which have no recorded pass until a run on a stated tip.)

- **Parity by setting.** Every corpus grammar is generated with `block-units` on and off, in both position units,
  for Go and TypeScript. The tests compare:
  - the outcomes, the values and the errors;
  - the unit totals and the memo reports;
  - the delivered elements;
  - for a `LimitCompute` interruption, the decision and the deliveries before it.

  They do not compare what [What moves](#where-the-decision-point-moves-and-why-outcomes-stay-the-same) allows to
  differ: `Used`, `Hotspot` and its message, the kind of a dual-limit interruption, or a `LimitMemory` decision. For
  those, they assert the bound: `Used` within K + B plus one sized event of the limit.
- **Exact boundary.** For each grammar and input, the limit is set to the total and to the total less one. The first
  succeeds, the second fails with `LimitCompute`, on every tier.
- **Folds.** Each test advances in the same block right before the jump and compares the units with the setting off.
  Every one of these moves is a fold by construction ([The counter](#the-counter)). A mutant of the library whose
  fold does not keep the counter must fail the conformance tests, and a test compares random sequences of terminals,
  folds and events with a per-event counter. The cases:
  - `x? y`, a loop and a choice, each failing after advancing over non-ASCII input, under `CodePoints`.
  - `("é" "x" / "é" "y")` on `éy`, which counts 3.
  - The restores of a recovery, after its skip and after its body fails.
  - A memo answer, and the end of a growth of left recursion that takes its grown result.
  - A Document reuse, a run-site take and the steps that a run takes.
  - A level of an Operators Rule that takes a carried operand.
  - A leaf reuse and a threshold entry.
- **U+FFFD literals.** `"x\u{FFFD}"` on `x` `0xFF` under `CodePoints` counts 2, and the same literal on valid
  `x\u{FFFD}` counts 2.
- **Pending deltas.** `A <- B "x"` in a stream under its default limit, with B's call unit pending at the demand of
  `"x"`, at the limit boundary.
- **Scans.** A class repetition longer than B. A limit inside the scan: the overshoot stays within K + B.
- **Streams.** Under the default limit, compared with the engine:
  - a grammar and an input where the events before a demand exceed the limit before it in the middle of a literal
    and in the middle of a scan chunk;
  - the literal `"abc"` on `abx` with the counter at 2^20 − 1 before it, which fails with a syntax error and not
    `LimitCompute`.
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
- **TypeScript.** The same structure as Go, so a similar share is expected, unverified. A check adds the
  position to the base and subtracts no `adj`, and no terminal touches the counter on any input.
- **Default limit, option C.** On the corpus only JSON changes. Its default rises to `1740 * n + 1742` from `n` = 602
  on, up to 1.70 times today's for long inputs. The calculators fit (`c_G` of 240 and 858, `k_G` below 2^20) and
  keep today's default, and CSV and XML have no budget. It accepts only inputs that today's default would reject
  within the bound, in grammars whose bound passes 1024 per unit or 2^20 in all.
- **Default limit, option B.** JSON's default would rise by 3.40 times and the left-recursive calculator's by 1.68
  times, and the calculator's would fall by 2.13 times. No input of these Linear grammars reaches either default if the
  bound is sound. The hostile exposure of CSV and XML would not change.

## Implementation Sequence

1. This record, reviewed and the owner's decisions recorded. The sentence on `Used` and `Hotspot` lands with step 2.
2. The setting `block-units` in the Go printer and library. The library gets the accumulator `Adj`, folds at every
   move of the position, and checks that compute the counter, which is a protocol bump. No memo entry, record, slot
   or mark gains a field ([The counter](#the-counter)). The Go exact tier prints its terminals and moves in the block
   form behind the setting, with the per-event placement of static events and checks. Then the Exec passes that
   merge static events and place checks, each with its own setting. (Amended 2026-12-14: the first version made
   all of this one pass with a verifier of folds.)
3. The fast tier of record 092 moves onto the pass, and record 092 is amended.
4. TypeScript prints the plan.
5. The default limit of option C, with its spec text in
   [Default Limits](../../../spec/runtime/parsing.md#default-limits), the constant per start rule in the module, and
   the protocol bump.
6. A timed window for JSON, XML and the calculator, recorded in an optimization log, with the setting's state
   decided there.

## Limitations and Open Questions

- The share of today's limit-control cost that each part removes is not measured. The window of step 6 measures it.
- How TypeScript positions relate to position units under `CodePoints` was checked at step 4. They count position
  units in both settings, so `adj` is 0 and the counter is `units + pos` ([TypeScript](#typescript)).
- The constant `c_G` is unconfirmed by the proof, and the correction of record 079's budget that the table uses is
  under review, so the values may move ([Soundness](#soundness-of-the-derived-bound)). Option C does not depend on
  them for soundness. Options B and E do.
- Option E waits for the proof to confirm the bound.
