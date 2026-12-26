# 093. The Bytecode VM's Call Protocol and Engine

- **Status**: Accepted (2026-12-24); amended 2026-12-25, amendments approved by the owner: `Memory` of the S4 call
  stack as the deepest depth times the bytes of a level; call kinds as flag sets, with the Step and Document-direct
  kinds; typed banks; chunked stacks that never move; Documents keep a fixed first block of each stack, in place of
  leaf reuse; amended 2026-12-27, approved by the owner: the frame record holds the frame's register windows (see
  [Decisions](#decisions))
- **Author**: @ornew
- **Date**: 2026-12-13

## Summary

The bytecode VM runs about 19 times as many instructions per input byte as an ideal generated Go parser of the same
grammar, and 7 times as many as today's generated Go. Two causes dominate. The VM dispatches 2.3 times as many
instructions as the grammar needs, and each dispatch costs about 4 times what a dispatch loop of the right shape costs.
The second cause is mostly the call protocol: every rule call leaves the dispatch loop for the generic protocol of
the parser state, through several non-inlined host calls, and saves and restores state that the callee cannot change.

This record redesigns the VM in four stages. Each keeps the results, errors and compute units of every parse:

1. **S1, one stack of frames.** The VM machine holds the iterative driver's stack and shares it by reference with
   every run of the iterative loop, whichever driver starts the run. It is the base that
   record 094's handover builds on. S1 claims no speed.
2. **S2, Flow passes shared by every backend.** Counted call guards and first-byte dispatch, leaf inlining, and the
   removal of a redundant reset after a failed call.
3. **S3, scans.** Byte-table scans of ASCII-decided classes with bulk unit counting, and lookahead and literal
   superinstructions.
4. **S4, the engine.** One iterative switch engine with compact instructions that carry their own failure targets. Its
   inner loop calls no host function. Its registers are word windows with side banks for values. Calls have kinds
   fixed at load, and a call of a common kind runs as a 24-byte frame that saves only what the callee can change. The
   recursive driver retires with it.

Prototypes of the target run the JSON benchmark in 9.4 times fewer instructions than today's VM, with the same units
and error positions. That is 2.0 times the instructions of ideal generated Go. Lean call frames alone, on today's
registers and instructions, do not pay: they measured 3 to 26% more instructions than the host recursion they replace
([S1 Prototypes](#s1-prototypes)), which is why they belong to S4.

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
growth that record 094 bounds for the recursive backends.

## Goals

- Units, values, errors, expectations and the nesting limit are the same as today's VM on every parse. That is
  checked by the Exec-dialect conformance suite and the differential tests.
- The calls that are common in practice run inside the dispatch loop, with no host call and no host recursion.
- **Acceptance per stage.** A stage that claims speed lands only if the instructions per byte of the recursive VM, and
  after S4 of the one engine, do not rise on any board workload, recognize and parse, and fall on the workloads it
  targets. The counts are deterministic and need no timing window. Each milestone of S4 records them for JSON,
  Minilang, XML, CSV and Operators Rule arithmetic.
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

### S1: One Stack of Frames

S1 is an implementation design under record 080. It changes no event and has no setting.

**One machine.** The iterative driver's state (its stack, its pool of frames and the result of the last longest match)
refers to the VM machine (the register files) by reference, and the machine refers back to it. It is made on first use
for a machine, not for a parser: a machine that is not the parser's backend state, such as record 094's handoff state
of the closure backend, has its own. Today the iterative driver copies the machine by value into its own state, so two
drivers on one parse could see two register files.

**Based runs.** A run of the iterative loop starts at the stack's current top, its base, and stops when the stack is
back at its base. A frame of a run may make a host call (an action, a predicate, a traced call) whose body starts a
nested run on top of it. The nested run ends before the host call returns, but it may have grown the stack into new
storage, so the loop reads the machine's stack again after every step. The root of a run may be any frame: the body of
a rule, or the level of an Operators Rule that record 094's handover starts at.

**Run mode.** Each run says how its frames make a generic call. A run of the iterative driver, and a run that record
094's handover starts from the recursive driver, make every call as a frame of the stack (the iterative driver's call
frames). S1 adds no run that makes host calls. S4's engine has one mode.

**Lifecycle.** The machine's reset, which a Document's keep and release call, drops the stack with its storage. A pop
leaves its frame in the storage beyond the stack's length, and a parse that ends with a panic (a limit, an action
error, a panic of the trace function) leaves its frames on the stack, so the storage holds frames, the nodes they
point to and the capacity of the deepest point of the parse. The Document keeps the machine between parses and counts
none of that, so it keeps no storage: the next parse grows a stack of its own, which its `Memory` count covers. No code
inside a parse recovers such a panic and goes on parsing, so the frames left are never read; the next parse of a
Document starts from a reset machine, and a fresh parse has a fresh machine. No unwinding on the panic path is
needed.

**Memory.** The count is the iterative driver's pool formula, unchanged: each frame that the pool allocates adds its
size and two slots of the stack, which bounds the stack's capacity, because every frame on the stack is distinct and
appending at most doubles the capacity it needs. Nested runs push distinct frames of the same pool, so the bound
holds for the shared stack, and the stack is counted once. S1 changes no `Memory` number.

**Depth.** S1 moves no point where depth is entered or left: rule calls enter it where `InvokePlain` and the
iterative driver's call frames do, and Operators Rule levels where the level is entered.

### S1 Prototypes

Before S1 was cut to the stack, two prototypes ran lean call frames (call kinds fixed at load, frame calls inside a run,
the generic protocol for every other call) on today's registers and instructions, from the recursive driver. The counts
are instructions retired per parse on the 65,678-byte JSON benchmark input, Bytes unit, GOMAXPROCS=1, as the
difference between 25 and 5 parses divided by 20. GOGC is off, because with GOGC=400 the parse-mode count varies by
about 8% from run to run with the collector's phase; with it off, repeated runs agree within 0.1%. Units were the same
in every run: 135,422 in recognize mode and 154,750 in parse mode. The base is commit `e1684b5ee`.

| Recursive VM | Recognize | Parse |
|:--|--:|--:|
| Base | 85.7M | 112.7M |
| Frame calls on the iterative driver's interface frames and pool | 106.4M (+24%) | +26% (at GOGC=400) |
| Frame calls on a stack of value records, not zeroed on reuse | 89.1M (+3.9%) | 116.1M (+3.0%) |

On today's instruction set, the cost of a call is mostly taking and leaving the register files and setting up the run
of the callee's body, which the host path pays as well. A heap record of the caller's run (eleven bank slices) costs
more to keep and to find again after a host call than Go's own frame. The saving of the lean protocol, measured in the
target's prototypes, comes from the 24-byte frame over word registers, so the call kinds move to S4.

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
  and re-enters.
- **The position, the units and the farthest failure live in loop locals.** Today every operation reads the position
  and charges units through the parser's primitives, so a loop local would have to be written back before nearly
  every operation and read after it. S4 rewrites the operations to take them as operands, which is where they move.
- Registers are word windows on one stack, assigned at load. Values and other typed registers live in typed side
  banks, windows on stacks of their Go types, never in untyped pointer words: a slot-typing error of the loader then
  panics instead of corrupting memory. They replace today's register banks of ten types, the used-bank marks and the
  frame reset.
- Every stack of the engine (frames, word windows, typed banks and the records of the generic protocol) is chunked and
  never moves, as today's banks, because an operation that leaves the loop may start a nested run that pushes on
  them. An operation that leaves the loop also computes its result before it stores it into a register.
- The recursive driver, the pair fusion of G270 and the bank machinery retire. The iterative engine becomes the only
  driver, on S1's stack.

Before S4 is built in full, a prototype of the 24-byte frame and word registers runs on the S1 prototypes' harness,
and S4 goes ahead only if it wins there.

#### The Prototype

The prototype is the first cut of S4's loader and loop, not a separate program, so that what it measures is what S4
builds on. It runs real modules, not hand-assembled programs:

- **Scope.** The loader turns a decoded Flow body into compact instructions with failure targets, word-register
  windows on one stack and a node side bank, and gives each rule a call kind. The loop keeps the position, the units
  and the farthest failure in locals and leaves for an outer loop for every host call. A call that is not of the plain
  or first-call memoized kind runs through the generic protocol of package `state` from the outer loop. The loader
  refuses a module with an operation that it does not lower, and the parse then runs on the recursive driver, so the
  prototype never changes the result of a parse it does not serve. The refusal is scaffolding of the build: when S4
  is complete it lowers every module, the refusal and the recursive driver are removed, and the VM has exactly one
  engine.
- **Workloads.** JSON, CSV, XML, Minilang and Operators Rule arithmetic, recognize and parse, in both position units.
- **Arms.** Two arms attribute the saving: frames and word registers over today's operations, which read the
  position and charge units through the parser's primitives; and the same with the position, the units and the
  farthest failure in loop locals for the terminal operations.
- **Measures.** Instructions retired per byte, as in [S1 Prototypes](#s1-prototypes), against the recursive driver of
  the same revision; and, on every corpus case of the conformance suites that the loader accepts, the outcome, the
  value, the error with its expectations and the exact units against the reference.
- **Pass bar.** Every accepted case agrees with the reference. The second arm runs JSON in at most half the
  instructions per byte of the recursive driver in both modes, and no workload above 0.7 times. A miss on JSON stops S4
  for a new design, which goes to the owner with the counts.

#### Call Kinds

When the program is prepared, each rule gets a call kind from its rule information and a summary of its Flow body:

- **Plain.** The module marks the rule plain and the program runs the inlined family: the rule has no captures and is
  never memoized outside Documents. Its call is today's `CallPlain` route: the unit of the call, then the body.
- **First-call memoized.** A rule without captures that is neither a leader nor a step rule. Its call makes the steps
  of the generic call before the body, in its order: the unit, the poll, and for a rule that the parse memoizes the
  key and the memo's test-and-set of the rule's seen bit at the position. The test keeps the per-parse deferral switch
  (a parse that memoizes on the first call defers nothing), and a rule without a seen index is memoized at once. A
  call whose memoization is not deferred goes on through the generic memo protocol.
- **Step, invoke and bare.** A step call of a direct left recursion; the body that the generic protocol runs between
  `CallBegin` and `CallEnd` or as a step of a growth, which counts no unit and does not restore the position of a
  failed result, since `CallEnd` stores its end; and the lines and skips of an Operators Rule, which count no unit,
  save nothing and pass the value through.
- **Document direct.** In a Document parse, a call of a rule that is neither a leader nor memoized there
  (`DirectCallDoc`, static per rule and missing-token mode) runs as a frame that charges as `CallCharge` does.
- **Generic.** Every other rule: leaders, left calls and rules that have a stream body. Whether a call runs the stream
  body is decided per parse; a rule that has one is generic in every parse.

A kind is a set of flags of its frame (the charge, the restores on failure, the save set, whether the frame is always
taken, and how the value is finished), so rules with captures and rules whose body is the expression of an Operators
Rule are frame calls of their own kinds. The generic protocol runs as instructions that the loader writes for each
protocol (`CallBegin`, `CallEnd`, growth and the Operators Rule loop), with one instruction that leaves the loop for
each split form of package `state`; its records live on stacks of their own. A call of a plain rule runs as a frame
in every parse. A call of a first-call memoized or step rule runs as a frame in a parse that reads no Document, takes no
trace or profile and is not in missing-token mode (the parser inserts no missing tokens); the loop holds that as one
bit per parse. Package `state` stays the reference of the semantics.

#### The Frame

A frame call does what the plain route (`InvokePlain`) does, in the same order:

1. At entry, it saves the start position and the states of its save set, clears the cut flag, enters the depth for a
   rule on a cycle against the same limit as `Enter`, and counts the evaluation in the parse statistics, which only
   Documents and traces read.
2. It runs the callee's body.
3. When the body returns, on either outcome, it leaves the depth, restores the cut flag and cuts the trail back to its
   saved length. On success it builds the value as the rule's finish does. On failure it restores the start position,
   cuts the recovered errors back, and in missing-token mode resets the missing-token record. Then, on either outcome,
   it gives back the capture frames that the body took and restores the environment. The return has two phases around
   the finish: the finish may run an action, which starts a nested run, so the frame stays on the stack until the
   finish is done, and only then are the capture frames given back and the environment restored.

A committed call anchors the callee's start and runs the callee in a committed frame, as today.

**Save sets.** The kind fixes which states the frame saves, from a summary of the callee computed over the call graph
at load, as the least fixpoint of each rule's own operations and those of the rules it calls:

| State | Saved when | Restored |
|:--|:--|:--|
| Start position | always | on failure |
| Recovered errors | the callee or a rule it calls can recover an error (`#recover`) or reach a `#missing` site, which records one | on failure |
| Missing-token mark | the callee or a rule it calls can reach a `#missing` site | on failure, and only when the record changed |
| Current capture frame | the callee has captures | always |
| Trail | the callee or a rule it calls can extend the trail | always |
| Environment | the callee or a rule it calls can bind a variable | always |
| Cut flag | the callee's body reads or sets the cut flag | always (cleared at entry) |
| Capture-frame top | the callee's body or its action can take a capture frame | always |
| Depth | the rule is on a cycle of the call graph | always |

A state outside the save set is not changed by the call, so restoring it would write back the value it already has.

**Layout.** A frame is a record on the frame stack, 144 bytes on a 64-bit platform:

- the call instruction in the caller, which gives the kind, the callee and the failure target, or for the root of a
  run the body that the run starts (4 bytes);
- the top of the word bank below the frame's word window, as a chunk and an offset (8 bytes);
- the start position (8 bytes, after 4 bytes of alignment);
- the register windows that the inner loop reads: the word window and the windows of the node, node-list, string and
  mark banks, each a Go slice (5 × 24 = 120 bytes). A return to a frame takes its windows back from the record as
  they are, so no return rebuilds a window from the tops of the banks.

The saved states are not in the record, and a frame saves only what its save set names. The saved words (the
recovered errors, the missing-token mark, the trail length and the cut flag) are slots at the end of the callee's word
window, in an order that the kind fixes. The saved pointers (the environment, the capture-frame top, and for a rule
with captures the caller's capture frame and the rule's own) are one entry on a stack of pointer records. The tops of
the typed banks below the frame's typed windows are entries on a stack of bank tops, one for each typed bank that the
body uses. The farthest failure is not saved: no call restores it.

**Memory.** S4 counts its call stack as every backend counts it under
record 094: the deepest depth of the parse times the bytes of a level
of the grammar, where a level of S4 holds the frame record, its saved states, the word window, the windows of the typed
banks and the records of the generic protocol. Neither the capacity of the stacks nor their own peak is counted.

**Documents.** A Document's machine keeps one fixed first block of each stack, so a kept machine starts with what a
fresh one allocates at its first push and `Memory` is the same with and without the reuse of the machine. The states of
resumed repetition runs live by value in a run window of the body, one slot for each site, in place of a record
allocated at each start.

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
- **Lean frame calls in S1, on today's registers.** Measured in [S1 Prototypes](#s1-prototypes): 3 to 26% more
  instructions than the host recursion they replace.

## Testing

- The Exec-dialect conformance suite and the VM differential tests compare values, errors, expectations and exact
  units against the reference on every corpus grammar, for both drivers.
- S1: nested runs that move the stack under an outer run resume every frame of the outer run; a release after a run
  that popped its frames, and after a parse that left frames on the stack, leaves no storage; the machine a Document
  keeps after a deep parse, and again after the parse of an edit that reuses it, holds no stack; a Document parse that
  stops at the nesting limit in iterative frames, followed by the parse of an edit, gives the result and the `Memory`
  count of the same Document and edit without the stopped parse.
- S4: a test pins the call kind and save set of each rule of the corpus grammars against the summaries computed from
  the module. Mutants that the suites must detect: a call kind that skips a needed save (the recovered errors of a rule
  that recovers, the depth of a rule on a cycle); the environment, the cut flag or the trail restored only on failure;
  the cut flag not cleared at entry; the seen bit tested but not set; the capture-frame rewind left out for a body that
  opens a capture frame; a frame call that leaves out the memo key charge.
- A checker build (`sxir_vm_save_check`) whose frames save every state, restore only the save set and assert at each
  return that every state outside it is unchanged. In the same build, an assertion that the demanded end of a stream or
  reader parse is written back before every compute check, and a mutant that moves a check before the write-back.
- A plain rule that fails after a missing-token insertion restores the recovered errors and the missing-token record.
- A host case that grows every stack during a nested run stores its result where the run that left the loop reads it.
- Against the recursive VM, at every limit: the same totals, the same `Used` and `Hotspot` of the limit error, the same
  `Used` at each check and the same nesting-limit outcomes. A batched charge (`BudgetControl.ChargeBatch`) keeps the
  order of the checks of the lazy budget, and a charge log in a test build compares the sequence of checks.
- The nesting limit trips at the same input on the frame path as on the generic path.
- Instruction and dispatch counts per byte on the board workloads are reported against the base for each stage.

## Implementation Sequence

1. S1, the shared stack. It unblocks record 094's engine stage, which adds its threshold handover on it.
2. The primitives that the VM calls for each terminal (`Peek`, `Expect` and `Reset` of package `state`) get fast paths
   that inline, with the rest split into a cold function as the Go library splits it (the pass `go-cold-path`). They
   serve the closure backend and the slow paths of S4 as well. A host route that runs plain calls without the generic
   protocol is not built: S4's frames replace it.
3. [The prototype](#the-prototype), with its pass bar.
4. S4, with the call kinds, in parallel with S2 and S3: S2a and S2b after the analyses of record 095 land, then S2c,
   S2d, S3a, and S3b after record 088. Each S2 or S3 stage lands when it lowers the instructions per byte, and S4
   lowers its instructions once it has landed.

## Decisions

- **Engine form.** One iterative switch engine for every profile.
- **Unit counting.** Units stay counted; the counter is dropped only with a proof that the default limit is
  discharged.
- **Run-site walks.** The walk of hot run sites is kept on every engine.
- **Where the position and the units live.** In loop locals from S4, for the reason given there.
- **Call kinds.** In S4, not S1, for the counts of [S1 Prototypes](#s1-prototypes).
- **`Memory` of the frame stack.** The pool formula in S1; in S4 the deepest depth times the bytes of a level, as
  record 094 counts the call stack on every backend. The capture-frame working stacks are counted by their peak.
- **Typed banks, not pointer words.** Typed registers stay in banks of their Go types. Untyped pointer windows would
  save instructions only if a measured gap justified them, with reference slot tags and pointer checks.
- **Stacks that never move.** Every stack of the engine is chunked, and an operation that leaves the loop computes
  before it stores.
- **Frame records hold their windows (owner, 2026-12-27).** A frame record is 144 bytes with the frame's five
  register windows in it, as [Layout](#the-frame) gives it, in place of 24 bytes from which a return rebuilt the
  windows. Taking the windows back as they are saves instructions on every return. Under the `Memory` rule of S4,
  the larger record adds to the bytes of a level.
- **S4 goes ahead now (owner, 2026-12-24).** It starts with the prototype, before S2 and S3 land, and its higher
  `Memory` count of a VM parse is accepted. Outcomes, values, errors and units stay those of the reference on every
  case.

## Consequences

- S1 changes no number that a parse reports.
- From S4, a parse on the VM counts its call stack in `Memory` as the deepest depth of the parse times the bytes of a
  level of the grammar, which is the same on every engine backend (record 094), where the host stack of the
  recursive driver was not counted. A deterministic test pins it on the corpus grammars.
- From S4, depth counts the nesting of frames on the heap. Record 094's threshold, which compares the depth, applies to
  the generic calls that still nest on the host until S4 retires the recursive driver.

## Limitations and Open Questions

- The prototypes ran only the JSON grammar. Operators Rules and left recursion stay on the generic path, and their
  cost under S4 is not measured.
