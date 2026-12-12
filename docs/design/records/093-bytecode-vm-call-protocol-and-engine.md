# 093. The Bytecode VM's Call Protocol and Engine

- **Status**: Proposed
- **Author**: @ornew
- **Date**: 2026-12-13

## Summary

The bytecode VM runs about 19 times as many instructions per input byte as an ideal generated Go parser of the same
grammar, and 7 times as many as today's generated Go. Two causes dominate. The VM dispatches 2.3 times as many
instructions as the grammar needs, and each dispatch costs about 4 times what a dispatch loop of the right shape costs.
The second cause is mostly the call protocol: every rule call leaves the dispatch loop for the generic protocol of
the parser state, through several non-inlined host calls. Each call saves and restores state that the callee cannot
change, and recurses on the host stack.

This record redesigns the VM in four stages. Each keeps the results, errors and compute units of every parse:

1. **S1, call kinds.** At load, each call instruction gets one of a few call kinds. A call of a common kind runs as a
   frame on a stack that the VM owns, inside the dispatch loop. The frame saves only what the callee can change. The
   generic protocol remains the path of every other call.
2. **S2, Flow passes shared by every backend.** Counted call guards and first-byte dispatch, leaf inlining, and the
   removal of a redundant reset after a failed call.
3. **S3, scans.** Byte-table scans of ASCII-decided classes with bulk unit counting, and lookahead and literal
   superinstructions.
4. **S4, the engine.** One iterative switch engine with compact instructions that carry their own failure targets. Its
   inner loop calls no host function. Its registers are word windows with side banks for values. The recursive
   driver retires with it.

Prototypes of the target run the JSON benchmark in 9.4 times fewer instructions than today's VM, with the same units
and error positions. That is 2.0 times the instructions of ideal generated Go.

## Motivation

### Where the Instructions Go

The counts below are instructions retired per parse on the 65,678-byte JSON benchmark input. The parse is a recognize
parse with the Bytes unit and exactly counted units, at commit `e1684b5ee`. Each count is the difference between 25
and 5 parses, divided by 20, with GOGC=400 and GOMAXPROCS=1. Repeated runs agree within 0.03%. Counts are not time.

| Engine | Instructions per byte | Dispatches per byte | Instructions per dispatch |
|:--|--:|--:|--:|
| Bytecode VM (default, recursive driver) | 1,304 | 8.01 | 163 |
| Generated Go | 189 | — | — |
| Prototype: switch VM, call-free inner loop | 139 | 3.53 | 40 |
| Prototype: ideal generated Go | 69 | — | — |

A copy of the VM with per-operation counters gives these executed frequencies per input byte:

- 1.062 rule calls: 0.800 through the plain route and 0.262 through the full protocol.
- 1.68 position saves and restores, most of which restore the position after a failed call.
- 0.324 failed returns, most of them alternatives of `value` that the next input byte already rules out.
- 0.525 calls of `ws`, a leaf rule that repeats one class.

### The Call Protocol

A call reaches its callee through this chain:

1. The dispatch loop suspends the body at the call.
2. The driver calls `state.Parser.CallPlain` or `state.Parser.Call`.
3. That calls `InvokePlain` or `invoke`.
4. That calls the rule's body closure, which enters the dispatch loop again with a new register file.

Each step is a host call that Go does not inline. The plain route saves and restores eight pieces of parser state: the
position, the recovered errors, the trail, the missing-token mark, the environment, the cut flag, the capture-frame top
and the depth. It saves them whether or not the callee can change them.

The full route adds the memo protocol. The test that defers memoization to the second call at a position is a host
call into the memo. A call of a rule that the memo serves, whose first call at a position is the common case, therefore
pays the whole protocol to learn that it runs unmemoized.

Every call also recurses on the host stack. With a frame of hundreds of bytes per nesting level, that is the stack
growth that [record 094](094-explicit-frames-for-nested-rule-calls.md) bounds for the recursive backends.

## Goals

- Units, values, errors, expectations and the nesting limit are the same as today's VM on every parse. That is
  checked by the Exec-dialect conformance suite and the differential tests.
- The calls that are common in practice run inside the dispatch loop, with no host call and no host recursion.
- Each optimization that a parse can do without is a mechanism with a setting, under
  [record 080](080-optimization-management.md). An implementation design that has no observable effect but speed and
  memory needs no setting.
- The prepared program keeps one meaning for the module. Each stage changes the instruction-set version only where it
  changes the module.

## Non-Goals

- Closure threading of a fast tier. One iterative switch engine serves every profile.
- Dropping unit counting where nothing observes the units. Units stay counted until the default limit is proved
  discharged; a parse without limit controls already skips the counter.
- Skipping the walk of hot run sites in a recognizer. The walk state is observable through units, the nesting limit
  and the hot threshold ([parsing.md](../../../spec/runtime/parsing.md)), so every engine keeps it.
- Node building in parse mode. It follows the node representation work of
  [record 091](091-node-value-representation.md).

## Design

### S1: Call Kinds

S1 is an implementation design under record 080. It has no setting, because it changes no observable event.

**Call kinds.** When the program is prepared, each rule gets a call kind from its rule information and a summary of
its Flow body:

- **Plain.** The module marks the rule plain and the program runs the inlined family: the rule has no captures and is
  never memoized outside Documents. Today this is the `CallPlain` route.
- **First-call memoized.** The rule is memoized from its second call at a position (it has a seen index), has no
  captures and is not a leader.
- **Generic.** Every other rule: leaders, step rules, left calls, rules with captures, rules whose body is the
  expression of an Operators Rule, and rules with a stream body.

A call of a plain or first-call memoized rule runs as a frame (below) when the parse is **lean**. A lean parse reads no
Document, takes no trace and inserts no missing tokens. The parse fixes this once, when its first body starts. Every
other call takes the generic protocol of package `state`, unchanged, which stays the reference of the semantics.

**Save sets.** The kind also fixes what the frame saves, from a summary of the callee:

| State | Saved when |
|:--|:--|
| Start position | always |
| Recovered errors | the callee or a rule it calls can recover an error (`#recover`) |
| Trail | the callee or a rule it calls can extend the trail |
| Environment | the callee or a rule it calls can bind a variable |
| Cut flag | the callee's body has a cut |
| Capture-frame top | the callee's body opens a capture frame |
| Depth | the rule is on a cycle of the call graph (its entries count against the nesting limit) |

A state outside the save set is unchanged by the call, so restoring it would write back the value it already has. The
summary is computed over the call graph at load, as the least fixpoint of each rule's own operations and those of the
rules it calls.

**The frame.** A frame call does what the generic route does, in the same order:

1. It charges the call unit.
2. For a first-call memoized rule, it polls the units, charges the memo key and tests the rule's seen bit at the
   position. A call that is not the first at the position goes on through the generic memo protocol.
3. It saves its save set and enters the depth for a rule on a cycle, against the same limit as `Enter`.
4. It pushes a frame and runs the callee's body.

When the body returns, the VM pops the frame. On success it builds the value as the rule's finish does. A value-free
rule outside a stream's top call builds nothing; any other rule calls the parser's finish. On failure it restores the
start position and the saved states. A committed call anchors the callee's start and runs the callee in a committed
frame, as today.

**One stack.** The VM has one stack of frames: the stack of the iterative driver. The VM machine holds it, and both
drivers share it by reference. A frame call pushes the iterative driver's frame of a Flow body, extended with the save
set, onto that stack. Each run of the iterative loop starts at the stack's current top and ends when its bottom frame
returns, so runs nest on the one stack.

In the recursive driver, a frame call starts such a run. Everything that the callee's body calls as a frame then runs
in that run. A generic call still recurses on the host, through the protocol of package `state`, and its body may start
a run of its own on top of the same stack. In the iterative driver, a frame call is one more frame of the run in
progress. Its generic calls are the iterative driver's call frames, as today.

[Record 094](094-explicit-frames-for-nested-rule-calls.md) maps onto this stack:

- Its frames for the calls of cycle rules and the levels of Operators Rules, past its threshold, are frames of the same
  stack.
- Its handover from the recursive driver to the iterative driver on shared machine state is the start of a run. S1
  makes the iterative driver's state the VM machine's state, shared by reference, which that handover needs.
- The `Memory` count stays the iterative driver's formula: each frame that the pool allocates adds its size and two
  slots of the stack, and a frame taken again from the pool adds nothing. S1 frames are counted by that formula, so
  the VM has one count.
- Depth is entered and left by the frames where `InvokePlain` enters and leaves it, which is where record 094's frames
  count it. The nesting limit trips at the same call, and the VM has one depth.

Calls that run as frames no longer nest on the host stack; generic calls below record 094's threshold still do.

**Frame layout.** In S1 a frame is the iterative driver's frame of a Flow body: the suspended run, the marks of its
register files and the save set. S1 keeps today's register banks, because every operation reads its registers
through them. S4 replaces the banks with word windows, and the frame then becomes a 24-byte record: the call
instruction, the register window base, the start position and the caller's farthest failure.

**The position and the units.** In S1 they stay fields of the parser, because every operation of today's instruction
set reads the position and charges units through the parser's primitives. Making them loop locals in S1 would mean
writing them back before and reading them after nearly every operation. S4 rewrites the operations to take them as
operands, and moves the position, the units and the farthest failure into loop locals then.

### S2: Flow Passes Shared by Every Backend

- **S2a, counted call guards (log 213, mechanism G490).** The VM tables keep the guards whose skipped evaluation
  makes calls; today they keep only the guards whose skip makes none. A skip charges exactly the units that the
  skipped evaluation would count, records its expectations and sets the seen bits of the memoized calls it skips. It
  does so with the failure summaries and the shared skip walk of
  [record 095](095-first-set-guards-and-leaf-reuse.md). Where a skipped recursive call would trip the nesting limit,
  the guard evaluates the alternative instead. Instruction-set version 56.
- **S2b, first-byte dispatch (log 214, mechanism G500).** A choice of guarded alternatives becomes one table lookup
  by the next byte. The entry gives the alternative to run, the cumulative units of the alternatives it skips, the
  memo marks to set and whether a recursive alternative was skipped.
- **S2c, leaf inlining.** A Flow pass replaces the call of a leaf rule (a rule whose body calls nothing and has no
  effect besides matching) by its body plus an explicit call unit. The pass is shared by the generated Go and VM
  backends; it is the leaf-inlining mechanism of [record 085](085-parser-work-budget.md).
- **S2d, the reset after a failed call.** A failed call restores its start position itself, so a following position
  reset to the same saved position is removed. This applies after the memo-hit path is verified to restore the
  position on every failure.

### S3: Scans

- **S3a, look superinstructions (log 215, mechanism G510).** A literal lookahead and a multi-byte literal match each
  become one instruction with its failure target.
- **S3b, byte-table scans (log 216, mechanism G520).** A class whose membership is the same for every non-ASCII
  character scans with a 256-entry table over the UTF-8 input in place ([record 088](088-utf8-input-in-place.md)). In
  the Bytes unit, it adds its span to the units once. In the CodePoints unit, it counts the lead bytes in the span.

### S4: The Engine

- Instructions of 12 bytes (operation, four small operands, a failure target and an operand index) replace today's
  64-byte decoded instructions. A matching instruction falls through on success and jumps to its failure target on
  failure.
- The inner loop calls no host function. Polling the units, growing a stack, the nesting limit, the memo protocol
  beyond the first call, hot run and scan sites, and actions leave for an outer loop that writes the loop state back
  and re-enters. The position, the units and the farthest failure live in loop locals.
- Registers are word windows on one stack, assigned at load. Values and nodes live in side banks that only parse
  mode has. They replace today's register banks of ten types, the used-bank marks and the frame reset.
- The frame is the 24-byte record described under S1. The recursive driver, the pair fusion of G270 and the bank
  machinery retire. The iterative model becomes the only driver.

Instruction-set numbers for S2b and later are taken when each stage lands.

### Units

Units are the exact Cost of the specification on every backend and optimization. Every stage keeps them:

- **Calls.** 1 unit per call, the start call included. An inlined leaf adds its call unit explicitly.
- **Terminals.** 1 unit per position unit advanced; a failed terminal counts none. A bulk scan adds its span, which
  is exact in the Bytes unit. In the CodePoints unit it counts lead bytes.
- **Skips.** A guard or a dispatch entry charges the cumulative units of the evaluations it skips, and sets the seen
  bits that they would set. Where that is not exact, it evaluates instead.
- **Memo.** The first call at a position stores nothing. Later calls take the generic protocol.
- **Superinstructions.** A superinstruction's units on success and on each failure edge equal the sum over the Flow
  operations it replaces. A test asserts this at selection over every corpus grammar.

## Alternatives Considered

- **Closure threading for a fast tier.** It is about 20% fewer instructions than the best switch loop in the
  prototypes. It uses the host stack and cannot be suspended, so it needs a second execution form beside the
  steppable engine. One engine was chosen.
- **Keeping the generic protocol and inlining it into the driver.** This removes the host calls but not the saves of
  state that the callee cannot change. It also keeps the memo deferral test behind the memo's interface.
- **The iterative model as it is.** It already keeps calls off the host stack, but through interface frames and the
  same generic protocol. It runs 107 million instructions on the benchmark, against 86 million for the recursive
  driver.

## Testing

- The Exec-dialect conformance suite and the VM differential tests compare values, errors, expectations and exact
  units against the reference on every corpus grammar, for both drivers.
- A test pins the call kind and save set of each rule of the corpus grammars against the summaries computed from the
  module.
- Mutants check that the suites detect a call kind that skips a needed save (the recovered errors of a rule that
  recovers, the depth of a rule on a cycle) and a frame call that leaves out the memo key charge.
- Deep nesting: the nesting limit trips at the same input on the frame path as on the generic path. A plain recursive
  rule nested past the host's former stack bound parses without host recursion.
- A deterministic test pins the `Memory` count of recursive-VM parses with frame calls on corpus grammars, and checks
  that a run nested on top of another run counts the stack once.
- Instruction and dispatch counts per byte on the board workloads are reported against the base for each stage. They
  are deterministic and need no timing window. Timing claims wait for a window.

## Implementation Sequence

1. S1, without a setting.
2. S2a and S2b, after the analyses of record 095 land.
3. S2c, then S2d.
4. S3a, then S3b after record 088.
5. S4.

## Decisions

- **Engine form.** One iterative switch engine for every profile.
- **Unit counting.** Units stay counted; the counter is dropped only with a proof that the default limit is
  discharged.
- **Run-site walks.** The walk of hot run sites is kept on every engine.
- **Where the position and the units live.** They move to loop locals in S4, with the rewrite of the operations, for
  the reason given under S1.
- **`Memory` of the frame stack.** The frame stack counts toward `Memory` by its capacity, as the working stacks of
  capture frames do.

## Consequences

- A parse on the recursive VM reports a higher `Memory` count than before S1. The frames and stack slots of its frame
  calls are now counted, where the host stack of the same nesting was not. The count is deterministic, and a test pins
  it on the corpus grammars. The specification states no number for it.
- The recursive VM no longer needs the host stack for nesting through frame calls. A plain recursive rule nests up to
  the nesting limit without host recursion.

## Limitations and Open Questions

- The prototypes ran only the JSON grammar. Operators Rules and left recursion stay on the generic path in S1, and
  their cost under S4 is not measured.
