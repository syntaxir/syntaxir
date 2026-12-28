# 103. Growth Loops

- **Status**: Accepted (2026-12-19: the owner decided the four questions as recommended; see [Decisions](#decisions))
- **Author**: @ornew
- **Date**: 2026-12-19

## Summary

A left-recursive rule written as a choice of step rules and base alternatives, such as

```sxir
rule expr Expr = add / term
rule add Expr = l:expr ws op:("+" / "-") #atomic r:term => Binary{Left: $l, Op: $op, Right: $r}
```

grows today through the runtime's general growth: a growth record on the stack of growths, a framed evaluation of the
leader's body for each step, the step rule called through its own frame, the left call answered by a lookup of the
growth in progress, and a comparison of each step with the current result. This record lowers such a leader into a
**growth loop**: a function that evaluates the leader's body once for each step of the growth, with the step rules
inlined and the left call read from two locals, the current result and its end.

The loop makes the events of the growth that it replaces, in the same order: every unit, check, nesting entry,
expectation, memo lookup and memo store. So the value, the errors, the expectations, the consumed input, the compute
units, the stop point of a `LimitCompute` interruption and the call at which the nesting limit is exceeded are those of
the growth, on every input and option set. In particular:

- the leader keeps its memo door, which the specification requires of every leader;
- the final step evaluates the base alternatives again, as the growth does;
- the step rule's call unit, its check and its nesting entry stay where its call was.

The loop is decided from the Core IR, planned as a flat function with the leader's framed body as its fallback, and
lowered at the Flow stage, so every backend can run it; each runtime runs it in place of the growth when the parse takes
direct calls, as mechanism M180 already decides. In the typed table, the current result becomes a register that
[record 102](102-typed-lowering.md) can type, which the growth's framed body does not allow.

A hand-written prototype of the loop on today's generated parser of the left-recursive calculator returns equal values,
errors, units, compute-limit errors and depth errors on 12,026 parses, and lowers the instructions of a typed parse
from 1,418 to 1,239 per byte (−12.6%). The loop is the step that opens the left-recursive typed row to record 102; it
does not close the gap to `go/parser` by itself ([Performance and Results](#performance-and-results)).

## Motivation

### Where the Left-Recursive Calculator Spends

The arithmetic workload of 20,000 operands (133,457 bytes, `inputs.ArithInput(20000)`) was counted at 12c3d66cd as
instructions retired, collector off, 20 parses less 0 parses, two runs within 0.3%, positions in code points:

| Parser | instr/B |
|:--|--:|
| `go/parser.ParseExpr` | 277.1 |
| typed `ParseValue` of the left-recursive grammar (`calc_lr.sxir`), today | 1,413.5 to 1,417.7 |
| `Recognize` of the left-recursive grammar, today | 1,142.9 |
| typed `ParseValue` of the same language as an Operators Rule (`calc.sxir`) | 690.6 |
| `Recognize` of the Operators Rule | 395.9 |
| hand-lowered loop F2 (below), not exact | 223.4 |
| the growth loop of this record, hand-written on today's generated code | 1,238.6 |

The typed parse of the left-recursive grammar is 4.80 times as slow as `go/parser` in time and 5.1 times in
instructions. The left-recursive and Operators Rule forms of one language differ by 723 instructions per byte, so most
of the gap is the cost of the left-recursive form's lowering, not a floor of the language.

### What F2 Shows and What It Leaves Out

F2 is a hand-lowered typed parser of `calc_lr.sxir`: each precedence level is a loop over typed values, with no seed,
growth, memo or action context, and positions kept as byte offsets until a value is stored. It returns the values of
`ParseValue`, and reaches 223 instructions per byte. It is not a parser the generator may emit:

- **Units.** It counts constant increments at its events. On the workload it counts 504,142 units where the parse
  counts 738,794, and the totals differ on 6,014 of 6,022 parses of a random corpus. Units are the specification's
  Cost made exact, the same on every backend and at every optimization setting
  ([Compute Units](../../../spec/runtime/parsing.md#compute-units)).
- **Memo.** It has no memo door at all: not of the leaders, which the specification memoizes in every case, nor of
  `unary` and `primary`, which the store policy memoizes with deferral. Which calls the memo answers decides units.
- **Errors.** It parses again with the general parser on any failure, for the errors and expectations.
- **Limits.** It polls the compute limit at other events than the parse, and enters fewer nesting levels: neither the
  stop point of `LimitCompute` nor the depth of `LimitDepth` is the parse's.

The part of F2 that is a lowering of left recursion, the loop, can be made exact. The rest of F2's gain comes from
dropping the memo doors, inlining every rule and building typed values, which are separate mechanisms with their own
exactness questions.

### Why the Typed Row Needs This Record

In the Flow stage, the body of a left-recursion leader is a framed function: the runtime owns its frame, its value and
its finish, and keeps the seed and each step in the growth's records ([Functions](../../../spec/flow-ir/functions.md#local-and-framed-functions)).
[Record 102](102-typed-lowering.md) types the registers of local functions and keeps framed bodies at a boundary in
today's dynamic form, so a leader's growth stays dynamic under typed lowering. Record 102 says this itself: a typed
leader needs the growth as a loop, with a typed local for the seed. The growth loop is that local function.

## Goals

- **Equal by construction.** The loop makes the events of the growth in the same order. The value, the errors with
  their expectations, the consumed input, the units, every limit decision, the `Used` of a `LimitCompute` error and
  the call at which `LimitDepth` stops the parse are those of the growth.
- **One form for every backend.** The loop is a Flow-stage function, which the bytecode VMs, the closures and both
  host printers run.
- **Typed locals.** In the typed table, the current result is a register of the leader's static type.
- **No new analysis.** Eligibility is the shape that the build already decides for mechanism M180, with the inline
  form added.
- **Toggleable.** One build setting turns the mechanism off, and with it the plan keeps every leader's growth.

## Non-Goals

- **Leaders outside the shape.** Indirect left recursion through rules that are not step rules, left recursion through
  an Operators Rule or level-restricted calls, cycles with several leaders, and leaders or step rules with predicates,
  bindings, variables, `#recover`, `#missing` or `#stream` keep the growth. They need their own argument, and the
  corpus has no grammar that needs them.
- **Parses that keep every call.** Document parses, observed parses and parses that insert missing tokens keep the
  growth, as they keep M180's general calls.
- **Dropping memo doors.** The leader's door stays, and so do the doors of the rules that the loop calls. A cheaper or
  elided door is a mechanism of its own ([Decisions](#decisions), 4).
- **Inlining other rules.** The loop inlines the step rules of its leader, because the left call must read the loop's
  locals. Inlining of other single-use rules is the Flow `inline` pass's.
- **The specification.** No rule of the language, the units, the memo policy or the limits changes.

## Design

### Eligible Leaders

A leader L is **loop-eligible** when it has the shape of mechanism M180 (design record 083, Mechanism C), with the
inline form that record 098 adds. One analysis of the Core IR, `core.Module.GrowthShapes`, decides the shape for M180,
for this loop and for the fast tier of record 098, so the three cannot disagree on it; each adds only the conditions of
its own. The shape is:

- L is a leader, reads no variables, is not nullable, is not an Operators Rule, and its body is a choice.
- Each alternative of the body is one of these:
  - a **step alternative**: a call at level 0 of a step rule Bi, possibly captured, or (inline form) a sequence whose
    first item is the left call of L at level 0, possibly captured; the sequence as a whole may be captured too, since
    the capture reads the value of the step and not the growing result. A step rule is not memoized in an ordinary parse,
    is no leader, reads no variables, is called from that alternative only, and its body is such a sequence. The rest
    of the sequence, its **suffix**, makes no left call that reaches L.
  - a **base alternative**: an expression none of whose left calls reaches L.
- Neither L nor any Bi contains `#recover`, a `#missing` literal, a predicate, a binding or a `#stream` repetition.

Eligibility uses the left calls and the leaders of the analysis without insertion, which every parse that runs the loop
uses; a parse that inserts missing tokens keeps the growth ([Parses That Keep the Growth](#parses-that-keep-the-growth)).

A cut in L's body, in a suffix or in a base alternative, needs no condition: the loop evaluates the body's own choice,
so a cut that commits the choice in a step ends that step as it ends the growth's step. A step rule that is also a start
rule needs no condition either: its own function, kept for the fallback, serves a parse that enters it as its start rule.
The order of the declarations does matter: the leader of a cycle is its first declared rule. A grammar that declares the
step rule before the rule of the choice makes the step rule the leader, whose body is a sequence and no choice, and
such a cycle keeps the growth.

### The Loop

The loop replaces the growth of L at position p, after L's memo door found no entry:

```text
cur, curEnd, curOK := none, p, false       // r0: the failure that step 1 reads
loop:
    unit 1, check                          // the step (each evaluation of the body, the seed's included)
    enter L's body: frame, nesting entry   // as the evaluation of the body enters it
    for each alternative a of L's body, in order, until one succeeds:
        if a is a step alternative:
            [step rule Bi:] unit 1, check, nesting entry      // the call of Bi, inlined
            left call:      unit 1, check, key units of L     // answered by the current result
            if !curOK: fail a                                 // step 1: the left call fails
            position := curEnd; the capture of the left call := cur
            the suffix, as lowered anywhere else
            [Bi's action and rule end; nesting exit]
        else:
            the base alternative at p, as lowered anywhere else
    leave L's body: nesting exit, L's rule end on success
    if the step failed, or curOK and the step ends at or before curEnd: stop
    cur, curEnd, curOK := the step's value, end, true
    take the recovered-error entries of the step as cur's list (units as the growth takes them)
    position := p
stop:
    position := curEnd; the entries of cur in place of those recorded since the growth began
    return cur, curOK
```

Each line is an event of the growth's plain evaluation at the same point:

- **The step.** The growth counts one unit and checks before each evaluation of the body, the seed's included.
- **The body's entry.** The growth evaluates the body as a framed call of L: the nesting entry of L (a recursive
  rule), the frame, and the rule end of L on success. The loop enters and leaves L's body at each step in the same
  way, so each step has L's nesting entry; in the typed table, the rule end becomes what record 102 makes of a
  rule end.
- **The step rule's call.** A step rule's call is one unit, a check, since Bi is on a cycle, and Bi's nesting entry.
  The loop keeps all three in place of the call.
- **The left call.** A call that the growing result answers counts one unit, is checked, counts the key of L, which
  holds no variable, and does not nest ([Limits](../../../spec/runtime/parsing.md#limits)). In step 1 it fails. The
  loop reads `cur` instead of finding the growth.
- **The base alternatives.** They are evaluated wherever the body's order reaches them, through the same memo doors and
  site walks, the final step included. The final step does not replay the units of the first step's evaluation:
  record 098 shows that the memo
  policy and the site records can make the two evaluations cost differently.
- **The stop rule** is (G1) of the [left-recursion proof](../../../spec/proofs/left-recursion.md#definitions-from-the-specification).
- **Recovered errors.** The suffix and the base alternatives may call rules that recover. The growth takes the entries
  that a step recorded as the step's list when it adopts the step, counting one unit for each entry taken, drops the
  entries of the step that stops it, and puts the list of its result in place of the entries recorded since it began.
  The loop does the same at the same points. Where no rule that the body reaches can recover, these operations
  are statically empty and are not emitted.
- **The memo door.** It is the leader's: the same key, the same lookup, the isolation of expectations around the
  growth, and the store of the result, which a leader makes after every growth
  ([Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)). Only the call of `grow` inside it
  becomes the call of the loop.

### Why the Loop Is the Growth

Fix a loop-eligible L, a position p and a parse that takes direct calls. In the notation of the
[left-recursion proof](../../../spec/proofs/left-recursion.md#setting), the growth is the sequence of steps
$\omega_{i+1} = B(r_i)$ from $r_0 = \bot$, and the loop computes $B(r_i)$ with the left calls answered from its
locals. Three facts make the two the same evaluation.

1. **Only the left calls read the growing result.** A base alternative makes no left call that reaches L, so none of
   its calls is of L at p, directly or through left calls ((A1), (A3)). In step 1 the left call fails, so no suffix
   runs. In a later step the left call succeeds with $r_i$, whose end is past p since L is not nullable, so the suffix
   starts after p and every call in it is at a later position, where a call of L finishes a growth of its own.
2. **The growth has no context besides the left calls.** The rules of L's cycle are L and its step rules: a base
   alternative's left calls do not reach L. A step rule is not memoized, so it neither stores nor reuses a result.
   Every other call at p is of a rule on no cycle of L, which the memo answers and stores as outside every growth
   ((G5)). A second growth of L at p would need a call of L at p other than a left call, which fact 1 excludes. So the
   kept results, reused steps and runs taken at once of (G5) never apply, and the growth record holds only the current
   result, which the loop's locals hold.
3. **The door of L is outside every context.** Only the growths of a rule's own cycle form the context of its call
   ((G5)). L is the only leader of its cycle, and by fact 1 no growth of L at p is in progress when L is called there
   other than the one that the loop replaces. So the door of L answers and stores as outside every growth, with or
   without the loop, and a growth of another cycle in progress at p does not change it.

By induction on the steps, each step of the loop evaluates the same expressions at the same positions in the same
state as the growth's step: the same terminals record the same expectations into the same isolated record, the same
calls meet the same memo state and leave it the same, and the same events count the same units at the same checks.
The stop rule and the adoption of results are (G1). Hence:

- **Value.** Each step's value is the body's value over the same captures, the left capture being the current value;
  the result is $r_k$.
- **Consumed input.** The result ends at the end of $r_k$, and a failed call (k = 0) leaves the position at p.
- **Errors and expectations.** The farthest failure and the expectations recorded are those of every step, the
  stopping step included, as the proof's Setting states for the growth; the recovered errors are $r_k$'s.
- **Units and limits.** The events are equal in order, so the totals are equal, and so are the counter at every check.
  See [Units](#units-and-the-limitcompute-stop-point).
- **Memo.** The door stores the same result with the same expectations. The memo after the call is the growth's.

Theorem 2 of the left-recursion proof (unique result) then covers the parses that keep the growth: a parse that falls
back to the framed body reaches the same result in the same steps.

### Units and the LimitCompute Stop Point

The loop counts the units of each event where the growth counts them, and checks the counter at the same points: after
the step's unit, after the step rule's call unit, after the left call's unit, and at every check inside the suffix and
the base alternatives, which are lowered as anywhere else. Nothing is folded into per-step constants. Hence:

- the total of every parse is the growth's, on every backend and setting;
- a `LimitCompute` interruption happens at the same check with the same counter, so its `Used` and its `Hotspot` are
  those of the growth. The specification allows `Used` to differ within the overshoot
  ([Checks and Interruptions](../../../spec/runtime/parsing.md#checks-and-interruptions)); the loop does not use that
  latitude.

Folding constants was considered and rejected ([Alternatives Considered](#alternatives-considered)): the final step's
base alternatives cost what the memo state makes them cost, which no constant of the grammar gives, and the three units
at the head of a step are separated by checks that the specification places at each call of a rule on a cycle and at
each step of a growth. A few additions, compare-and-branch pairs and nesting updates per step are the whole cost of exactness here.

### Memory and the Nesting Limit

- **Nesting.** The loop enters L's body at each step and each step rule's body at each step alternative, and the left
  call does not nest, exactly as in the growth. So the depth at every call is the growth's, and a parse exceeds the
  limit at the same call. No question for the owner arises here: the depth semantics are kept, not approximated. F2
  entered fewer levels because it left out the entries of L's body and of the step rules.
- **Memory.** The count follows the storage taken into use, which depends on the generated artifact
  ([Memory Limit](../../../spec/runtime/parsing.md#memory-limit)). The loop takes no growth record and no seed
  identity, and its framed form takes the frames of the growth's evaluations and no other; the memo entry of the leader is stored as before. So `Memory` falls by the growth records of the eligible
  leaders, by an amount that depends on the backend, and nothing new is counted: the loop's locals live in the
  function's own frame, counted as the frames of any function are on that backend. A parse that fails `LimitMemory`
  near the limit may therefore succeed with the loop, which the specification allows for any change of the artifact.

### Parses That Keep the Growth

Document parses, observed parses and parses that insert missing tokens run the leader's framed body through the
growth, as M180 runs its general calls for them:

- a Document keeps growth records for its reuse after edits;
- an observed parse reports the calls of the step rules and the left calls, and the leader's `Evals`
  ([Reported Calls](../../../spec/runtime/observability.md#reported-calls));
- a parse that inserts takes its cycles from the analysis with insertion and replays insertions per step.

The plan therefore keeps L's framed body and its step rules' functions as the fallback of the loop. This costs code size
for each eligible leader, which the window measures. Emitting trace events from the loop instead would give observed
parses the loop as well, at the cost of a second, observed form of the events; it is not proposed.

### Where It Lives

```mermaid
flowchart LR
  B[Build: loop-eligible leaders] --> P[Plan: loop function, framed body as fallback]
  P --> F[flowlower: the loop at the Flow stage]
  F --> V[VM and closures]
  F --> E[execlower]
  E --> T[typed-rules of record 102: typed current result]
  T --> G[Go printer]
  E --> S[TypeScript printer]
  R[Runtimes: the leader's door runs the loop in place of grow] -.-> V
  R -.-> G
  R -.-> S
```

- **Build.** The elaboration marks the loop-eligible leaders with a Core fact beside M180's step marks, under the new
  setting, and marks the left calls of the inline form. It reads the same attributes as `DecideSteps`.
- **Plan.** A marked leader is planned as a flat function of a new use, the growth loop, with its framed body as its
  fallback, as the plan already holds a framed body in place of a refused flat function. The step rules keep their
  functions for the fallback.
- **Flow stage.** `flowlower` lowers the loop from L's body with the step rules inlined, which needs five Flow
  operations, and three more in the Node table ([Stage 2 as Implemented](#stage-2-as-implemented)): the step of a growth (one unit and a check, `flow.growStep`), the units and check of a call made in
  place (`flow.callUnits`, for an inlined step rule, and `flow.leftRead`, for the left read), and a rule's nesting level
  taken and given back in place (`flow.enterRule`, `flow.leaveRule`). The left read is `flow.leftRead` of L followed by
  a branch on whether there is a current result. The loop's locals are ordinary registers. The verifier accepts the
  operations only in a growth-loop function, and checks the places of the step and the left reads
  ([Stage 2 as Implemented](#stage-2-as-implemented)).
- **Runtimes.** In each runtime, the leader's call protocol runs the loop function in place of `grow` when the parse
  takes direct calls, and the framed body otherwise. The door around it is unchanged.
- **Exec stage.** `execlower` lowers the five operations; record 102's `typed-rules` types the current-result register
  like any value register of a local function.

The alternative placements are an Exec-stage pass of the Go target and a specialized `grow` in each runtime. The first
leaves the VM, the closures and TypeScript with the general growth; the second keeps the body framed and so keeps the
typed row dynamic. See [Alternatives Considered](#alternatives-considered).

### The Control

A mechanism of its own under [record 080](080-optimization-management.md), because it is separable from M180: with
`direct-left-calls` off the loop still applies, and with the loop off M180 still applies.

| Field | Value |
|:--|:--|
| Setting | `growth-loops`, kind `build` (the elaboration decides it, as for `direct-left-calls`) |
| Mechanism | M223, "Growth Loops", page and log with the first stage |
| Default | Off while the stages land |
| Lifecycle state | Experiment, with its parity tests, until a window measures it |
| Expected values | On in `speed`; `memory` and `size` decided by the window (less `Memory`, more code) |
| Objective | Speed of left-recursive grammars of the step-rule shape |
| Axes | Instructions retired, time, `Memory`, allocations, generated code size |
| Backends | All, staged ([Backends](#backends)) |
| Witnesses | `calc_lr.sxir`, the corpus grammars with an eligible leader, and the left-recursion cases of the conformance suite |
| Acts with | `direct-left-calls` (independent); `typed-lowering` (types the current result); `dispatch` (guards inside the suffix and the base alternatives are unchanged; no guard skips a step alternative, which begins with a left call) |
| Off form | No leader is marked; the plan keeps the framed body of every leader and its growth |

Bisection asks about each leader.

### Backends

All backends, in two stages:

1. **Go**, the Node, recognizer and typed tables, with the Go runtime's door. This is where the left-recursive typed
   row is measured, and where record 102 types the current result.
2. **The engines (closures, recursive and iterative VM) and TypeScript**, with the door in the engine state and in the
   TypeScript runtime. The Flow function is the same; each runtime gains the choice between the loop and the growth.

Until stage 2 lands, the registry lists the mechanism as partial on the Go backends only. One Flow form for every
backend keeps the conformance of units across backends a property of one lowering rather than of several.

### Relation to Other Records

- **Record 083 and mechanism M180.** The shape is M180's. M180 keeps the growth and makes the step rule's call and the
  left call direct; the loop removes the growth, so on a loop-eligible leader M180's direct calls occur only in the
  fallback.
- **Record 098.** Its growth loop for the fast tier is this loop
  without the expectations and the nesting entries, which the fast tier leaves to its bail-outs. Its Lemmas A1 and A2
  and Theorem A are facts 1 and 2 and the induction above. The two share the shape
  ([Eligible Leaders](#eligible-leaders)), not the function: the fast tier prints its own loop, for `Recognize` only,
  since it leaves out events that this function makes. A fast tier that builds values would take this Flow function
  under a target of its own instead of a second lowering of the values.
- **[Record 102](102-typed-lowering.md).** Its boundary at framed bodies is why the typed left-recursive row needs the
  loop. With the loop, the leader is a local function behind a memo door, which record 102's selection handles as it
  handles any memoized rule.
- **[Record 092](092-two-tier-generated-go-parsers.md).** The loop is exact-tier code: its failures record their
  expectations in place, and nothing parses twice.
- **Record 080.** The mechanism has its own setting, as above.

### Proof Obligations

- **[Left-Recursion Growth](../../../spec/proofs/left-recursion.md).** A new theorem, the growth loop: for a
  loop-eligible leader, the loop's evaluation is the growth's sequence of steps, step by step, with the same calls in
  the same states. Its lemmas are facts 1 to 3 above, stated from (A1), (A3), (A6), (G1) and (G5), and the
  eligibility as a definition of the proof.
- **[Linear Cost](../../../spec/proofs/linear-cost.md)** and **[Cost View](../../../spec/proofs/cost-view.md)** need no
  change: the loop is an evaluation of the growth, so their bounds of growth steps apply as they stand. The new theorem
  states this as a corollary.
- **[Typed Direct Route](../../../spec/proofs/typed-direct.md).** One line: a growth loop is a local function, whose
  current-result register is a working value under (D2).
- **Flow IR.** The contracts of `flow.growStep`, `flow.callUnits`, `flow.leftRead`, `flow.enterRule` and `flow.leaveRule` in
  [Operations](../../../spec/flow-ir/operations.md), and the verifier rule for them in
  [Invariants](../../../spec/flow-ir/invariants.md).
- **[Generated Parsers](../../../spec/runtime/generated-parsers.md)** and the bytecode specification only if the VM's
  instruction set gains the five operations.

### Implementation Sequence

Each stage lands on its own, with the setting off by default, and keeps equal values, errors, units and limit
decisions with the setting on and off.

1. **This record**, reviewed and accepted with its questions decided.
2. **Go.** The build fact, the plan's use and fallback, the Flow operations and their verifier rules, the lowering, the
   Go runtime's door, the proof's theorem, the mechanism page and the first log. Accepted on the parity tests below
   and on instructions per byte of the witnesses with the setting on and off.
3. **Typed current result.** After record 102's stage 3, the loop's register in the typed table takes record 102's
   representation. Measured on the left-recursive typed row.
4. **Engines and TypeScript.** The door in the engine state and the TypeScript runtime, the VM's operations, and the
   conformance suite across every backend.
5. **Window.** A timed window measures the setting; the state change follows record 080.

### Stage 2 as Implemented

Stage 2 lands with the narrower scope below. Each point leaves the leader on the growth, which is exact, so the setting
stays exact on every grammar.

- **Plan.** The plan keeps the leader's own function and adds the growth-loop function beside it under a use of its
  own; the leader's row holds both, and the call runs the loop when the parse takes direct calls and the row has one. A
  loop function has two forms. The local form keeps the captures of L and of its step rules in variables. Where the
  table refuses it, the plan takes the framed form, if the table can give L and each of its step rules a frame. A loop
  that neither form can hold is dropped, since the leader's own function is the fallback.
- **Node table.** Actions and node values of the Node runtime read their captures from a frame of the runtime, and a
  local function of its table holds no values, so its loops take the framed form. The form is the same loop with an
  **activation** around each evaluation that the loop makes in place, of L's body and of a step rule's: `flow.openRule`
  takes a frame and the marks of the capture trail as an invocation does, after the units and before the nesting level;
  `flow.finishRule` finishes the rule's value from the frame and gives both back; `flow.dropRule` gives them back for an
  evaluation that fails. So each frame, trail entry and finish of the growth is made at its point, and Theorem 3 covers
  the form with the frames as part of the state. What the framed loop saves is the growth record, the generic call of
  the step rule and the lookup of the left call; it saves neither frames nor finishes. In both
  forms the loop is one function: no part of L's or a step rule's body is outlined from it, since the left calls read
  its variables.
- **Memory limit.** The outcome of a parse under a `Memory` limit may differ with the setting on, as
  [Memory and the Nesting Limit](#memory-and-the-nesting-limit) allows, since the loop takes no growth record. The
  generator tests compare values, errors, units, compute limits, nesting limits, expectations, both position units,
  observed parses and Documents, and leave the `Memory` limit untested.
- **Door tests.** Mutants of the operations' units and of the record's listed shapes each change a parse; a call
  protocol that never runs the loop leaves them all unnoticed, which fails the mutant test. A protocol that runs the
  loop in a Document parse, the only parse with a growth-loop table that takes no direct calls, changes no parse of
  the test grammars, before or after an edit: that part of the door is not tested. It stays, since Theorem 3 does not
  cover Document parses, where step rules may be memoized.
- **Recovered errors and bindings.** No loop is planned when L's body reaches a rule that can recover errors, or when
  a variable is bound in L's or a step rule's own body, since `EffBind` is stripped at rule boundaries and the check
  reads the bodies of L and of its step rules. The loop's handling of the recovered-error entries of
  [The Loop](#the-loop) is not built; it comes with the first grammar that needs it.
- **Tables.** The traced, observed and inserting tables of Go plan no loop, as they take the growth by design. No
  committed call and no call of a rule that is not lowered in place (a recovery, a nesting or an Operators Rule) is
  inlined into the loop, which leaves such leaders on the growth.
- **Left read and verifier.** The left read is an operation of its own, `flow.leftRead`, rather than `flow.callUnits`
  of L, so that the verifier can tell it from the call of a step rule. The verifier holds a growth-loop function to
  what Theorem 3 relies on: `flow.growStep` at most once, as the first statement of the function's outermost loop, so
  that each iteration counts one step before it evaluates the body; `flow.leftRead` exactly when `flow.growStep`, each
  naming the function's leader and inside that loop; and no `flow.callUnits` of the leader. Both operations come only
  with logical units. Without them the left read is a read of the loop's registers alone, which no operation marks:
  the verifier cannot find it, and what stands in for the check is that the registers are locals of the function,
  which only its loop writes, so that a read of them reads the current result of the function's own leader. The
  lowering is the only place that makes such a read, and the generator tests compare it with the growth.

## Alternatives Considered

- **F2 as it is.** Rejected: its units, limit stops, depth and failure path are not the parse's
  ([What F2 shows](#what-f2-shows-and-what-it-leaves-out)). It remains the bound that the lowering aims at.
- **Per-event constants per context.** Charging each step a constant computed from the grammar, and the final step a
  constant for the re-evaluation of the base alternatives. Rejected: the final step's base alternatives cost what the
  memo policy and the site records make them cost at that point, which depends on the parse so far; record 098 gives the
  counterexample with `unary`, and the prototype confirms it: skipping the final step's evaluation of `unary` changes
  the units. Constants are exact only where the cost is provably state-independent, which is the question of a cheaper
  final step ([Decisions](#decisions), 4), not of the loop.
- **No leader memo.** F2's eligibility asked that nothing read the leader's memo. The specification memoizes every
  leader (A6), and the memo is observable through units: in the calculator, the final step of `expr` calls `term` at
  the position where `term` just grew, and the memo answers it for one unit. Dropping the door would change units on
  every input with an operator. Kept.
- **A specialized `grow` in each runtime.** The runtime would skip the growth stack when facts 1 and 2 hold, without a
  new function. It serves every backend with no compiler change, but the leader's body stays a framed body, so the step
  rules keep their frames and record 102 cannot type the current result. It would give part of stage 1's gain and none
  of stage 3's.
- **An Exec-stage pass of the Go target.** It would serve the typed row as well, but the VM, the closures and
  TypeScript would keep the general growth, and units across backends would rest on two lowerings of one growth.
- **Trace events from the loop**, instead of the fallback for observed parses. Not proposed: the fallback is exact by
  construction and M180 already uses it.

## Testing

Completed with the prototype (scratch, not committed), at 12c3d66cd: the generated typed parser of `calc_lr.sxir`,
with `expr` and `term` grown by a hand-written loop behind the library's memo door, compared with the same parser
growing them through the library:

- 6,013 inputs (the workload at 2,000 operands, 12 edge cases, 3,000 random expressions and 3,000 corruptions of them),
  in code points and in bytes: equal values (`reflect.DeepEqual`), errors and compute reports on all 12,026 parses;
- a sweep of 40 compute limits up to the total on every seventh input: equal `LimitError` values, `Used` included;
- depth limits 1 to 12 on the same inputs: equal errors;
- 2,000 corrupted inputs with `WithExpectations`: equal errors;
- two mutants fail the comparison: without the step rule's call unit, and without the final step's evaluation of the
  base alternative of `term`.

Proposed for stage 2 and after:

- the comparison above as generator tests on every backend that has the setting, with the setting on and off, over the
  equal-units corpus and the conformance cases of left recursion, in both position units, with `Compute` sweeps,
  `Depth` sweeps and expectations;
- grammars with a `#recover` reached from a suffix and from a base alternative, a cut in a step alternative, a base
  alternative that comes first, a step rule that is a start rule, a step alternative captured as a whole, and a leader called inside another leader's growth
  at the same position;
- the mutants above, and a mutant that folds the three units at a step's head into one check;
- Document, observed and inserting parses, which must take the fallback;
- the Flow verifier's rejection of a left read outside its loop.

## Performance and Results

Counted at 12c3d66cd on the workload of [Motivation](#where-the-left-recursive-calculator-spends), instructions
retired with the collector off, two runs each:

| Step | Form | instr/B | Basis |
|:--|:--|--:|:--|
| Today | general growth, dynamic typed table | 1,413.5 to 1,417.7 | measured |
| Stage 2 | growth loop on today's dynamic typed table | 1,238.6 | measured, prototype (−12.6%) |
| Stage 3 | the loop's register typed with record 102 | 990 to 1,050 | estimate: at most the 270 instr/B by which the typed parse exceeds `Recognize` today |
| F2 | hand-lowered, not exact | 223.4 | measured |
| `go/parser` | | 277.1 | measured |

The typed parse of today is 4.80 times as slow as `go/parser` in time at 5.1 times its instructions. If that ratio
holds, 2.0 times in time is about 590 instructions per byte. The loop and record 102 together are expected to reach
about 1,000; [Remaining Cost](#remaining-cost) lists what the rest is made of.

### Remaining Cost

This record leaves the costs below to planned follow-up records, scheduled after the current performance milestone:
exact memo answers without the table where the build can prove the answer, expectations recorded only on a failed
parse, single-use rules without a frame of their own, and `ws` scan sites with one check per run. The costs were measured on the prototype at 12c3d66cd, with the same workload
and method as the table above, each by removing one kind of work from the loop's parser and comparing with that
parser's own count. The removals are not exact: each changes the units, the expectations or which calls the memo
answers, so they measure cost only.

| Work removed | instr/B | Required by the specification |
|:--|--:|:--|
| memo doors of `unary` and `primary`, their repeated calls answered from locals | −307 | which calls the memo answers, through the units; not the table |
| memo doors of `expr` and `term`, the base call of a later step answered from a local | −131 | the same; every leader is memoized |
| all four doors, as above | −432 | |
| all four doors, with nothing in their place | not countable | the parse exceeds the default compute limit |
| expectation recording | −130 | only on a failed parse, where errors report them |
| the scan of `ws` with one check per run instead of one per character | −22 | no; equal unit totals on 6,013 inputs |
| the three removals of doors, expectations and `ws` together | −524 | |

The locals answered fewer calls than the memo: the units differed on 2,750 of 6,013 inputs, because the memo also
answers calls made from other sites, such as a second evaluation of an enclosing rule under the store policy of
[Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules). An exact replacement would have to
reproduce those answers.

## Decisions

The owner decided the questions of the proposal on 2026-12-19, each as recommended.

1. **Placement.** A Flow-stage loop function, with the leader's door in each runtime choosing between the loop and the
   growth. Rejected: an Exec-stage pass of the Go target only, which leaves three runtimes on the general growth, and a
   specialized `grow` in each runtime, which keeps the typed row dynamic.
2. **Backends and staging.** Go's three tables first, then the engines and TypeScript. Rejected: every backend in one
   landing, and Go only.
3. **Control.** A build setting of its own, `growth-loops` (mechanism M223), independent of `direct-left-calls`.
   Rejected: an extension of `direct-left-calls`.
4. **The final step.** The final step evaluates the base alternatives again, as the growth does. A cheaper final step,
   answered from the seed's local or by eliding memo doors, would be a mechanism of its own with its own exactness
   argument; it belongs to the planned memo-door work of [Remaining Cost](#remaining-cost).

The distance that remains to the target of 2.0 times `go/parser` on this grammar
([Remaining Cost](#remaining-cost)) is deferred to the follow-up records planned there, after the current performance
milestone; until they land, the left-recursive row is published as a stated loss against `go/parser`.

## Limitations

The generator's output for Go is compared with the growth by the generator tests of the setting; the instruction count
of the loop under record 102, the engines and TypeScript, generated code size and any timing are unverified. The scope
of stage 2 is narrower than the design ([Stage 2 as Implemented](#stage-2-as-implemented)).
