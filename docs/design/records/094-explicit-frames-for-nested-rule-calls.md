# 094. Explicit Frames for Nested Rule Calls

- **Status**: Proposed
- **Author**: @ornew
- **Date**: 2026-12-13

## Summary

A generated Go parser, the closure backend and the recursive bytecode VM nest every rule call on the goroutine stack.
The bytes of a nesting level are whatever the Go compiler lays out for the call protocol and the rule's body, so the
nesting limit does not bound the host stack: a grammar that the classifier calls linear kills the process with a
`fatal error: stack overflow` on an input of 180 KB, below the default limit of 100,000 nested calls. A Go fatal error
cannot be recovered.

This record moves the calls that can nest without bound onto a stack of frames that the parser owns, on every backend
that nests on the host. Only the rules of a cycle of the call graph nest without bound. A call of such a rule runs as
today, on the host stack, while the nesting is at most a threshold; past it, the rule's body runs in a second,
resumable form whose live state is a frame on the parser's frame stack. The host stack then depends on the grammar
alone, the nesting limit is the only limit of the nesting on every backend, `Unlimited` depth is accepted everywhere,
and the frames are counted by the `Memory` limit as a working stack. Values, errors, positions and compute units are
unchanged: both forms run the same Exec IR.

## Motivation

### Reproduction

[To be filled from the run on `origin/main` e1684b5ee: the deepest nesting that each backend completes on
`R = "k00" X×8 r:R / … (48 alternatives) / "(" r:R ")" / "x"` and on `R = "(" r:R ")" / "x"`, with the input
`(`×k `x` `)`×k, for generated Go, closure, recursive VM, iterative VM and TypeScript, and the outcome at
k = 99,999 and 100,000.]

### Cause

A rule call of generated Go passes through the library's call protocol (`Parser.Call`, its memo and growth paths,
`invoke`) into the body function of the rule, which calls the next rule through the protocol again. Each level holds
the frames of the protocol functions and of the body on the goroutine stack: 1.36 KB for `L = "a" L / "a"` and
12.3 KB for the 48-alternative rule above, whose body function has hundreds of locals. Go stops a goroutine whose
stack passes 1 GB with a fatal error. The closure backend and the recursive VM nest the same way through the
engine's protocol, with closures and the instruction loop in place of the body function.

`Depth` counts entries of recursive rules (parsing.md, Limits), not bytes. The specification sidesteps the gap by
making `Unlimited` depth an option error "on a backend that nests rule calls on the host stack", but no finite limit
is safe either: the bytes per level are a function of the grammar and the Go compiler, unbounded over grammars. And
`Limits.Memory` counts "the working stacks by their capacity", which the host stack is not.

Two backends already have the shape this record generalizes. The iterative VM runs calls as frames on a heap stack
(record 093 makes that frame compact), and generated TypeScript runs the bodies of cycle rules as generators on a heap
stack past a nesting of 128 (mechanism G350, optimization log 192).

## Goals

- No backend nests the host stack in proportion to the input. The host stack of a parse is bounded by a constant of
  the grammar on generated Go, generated TypeScript, the closure backend and both VMs.
- The nesting limit is the only limit of the nesting, the same on every backend: a parse reaches `LimitDepth` at the
  same nesting of the same input everywhere, whatever the grammar, and `Unlimited` is accepted everywhere.
- The frames of nested calls are parser-owned storage, counted by `Limits.Memory` by capacity, reset and reused by
  the next parse of a reused parser.
- Values, errors, positions, expectations, recovered errors and compute units are those of the plain form, in every
  mode: Node and typed parses, recognition, Documents, observation, missing-token insertion, streams.
- An ordinary parse whose nesting stays below the threshold runs the code it runs today, with no added work on the
  call path.

## Non-Goals

- A thinner plain call path (the protocol frame below the body). The threshold bounds the host stack whatever the
  plain frame weighs; the plain path is the call-path lanes' concern.
- A smaller default depth or a stack-byte guard. Both were considered and set aside by the owner (2026-12-13).
- Changing the default `Depth` of 100,000. With frames of a few hundred bytes a larger default is possible; it is a
  separate decision.
- Recursion in a user's own code over a deep tree.

## Design

### Contract

Specification changes (`spec/runtime/parsing.md` Limits and Memory Limit, `spec/runtime/generated-parsers.md`):

- The nesting limit is unchanged in what it counts. The sentences that tie `Unlimited` to where the call stack lives
  go: `Unlimited` disables the nesting limit on every backend. A parse with unlimited depth and no finite `Memory`
  then grows its frame stack as its input nests, as every other working stack grows with its input.
- Memory Limit names the stack of rule-call frames among the working stacks counted by their capacity. The host
  stack is not counted; it is bounded by the grammar.
- Generated Go and TypeScript no longer reject `Unlimited` depth with a configuration error.

### Which Calls Get Frames

A call can nest without bound only through a cycle of the call graph: a rule off every cycle appears at most once on
the call stack, and a call between components adds a nesting bounded by the longest chain of components, `L`, a
constant of the grammar. The functions that get a resumable form are those that the `resumable` pass of the Flow
stage already marks for a deep table (flowplan): the functions of a rule on a cycle that call a rule of their own
component, and the outlined functions and Operators Rule lines of that rule that reach such a call. Generated Go
tables are lowered as deep tables, as TypeScript tables are; the pass's cycle check (every cycle the code follows
passes through a resumable function) holds for them too.

Each such call runs in the plain form while the nesting is at most the threshold `deepFrom`, and in the resumable
form past it:

- **Not always.** A resumable call spills its live locals into a frame and returns to a driver loop; the plain call
  keeps them in registers and lets the Go compiler inline and allocate them. Speed ranks first, and the TypeScript
  measurement of the same choice (log 192: one generator form for every recursive rule costs about +75% on JSON)
  points the same way. Inputs below the threshold, which are nearly all inputs, never reach the second form.
- **Threshold 128**, the value TypeScript uses. The host stack is then at most 128 plain levels plus the chain `L`,
  about 1.6 MB for the 12.3 KB levels of the 48-alternative rule and 175 KB for 1.36 KB levels, far from the 1 GB
  limit and independent of the input. A lower threshold buys nothing the limit needs and moves ordinary nested
  inputs (expression chains of a right-recursive grammar) to the slower form.

The switch costs nothing on the plain path. The plain path already compares the nesting with `MaxDepth` at each
entry of a recursive rule (`Enter`); it compares with `min(deepFrom, MaxDepth)` instead, and the rare branch decides
between the depth error and the resumable form.

### Go: The Resumable Form

The resumable form of a function is printed from the same Exec IR function as its plain form, by a second mode of the
Go Exec printer:

- **Flat control.** Blocks, loops and conditionals print as labels and `goto`s in one block, with every local
  declared at the function's entry, so that a `goto` may enter any point: the resumption points of the calls.
- **Suspension points.** A call of a resumable function (a rule call on the cycle through the resumable call
  protocol, an outlined function or a line with a resumable form) saves the locals live across it into the
  function's frame, records the point, pushes the callee's frame on the parser's frame stack and returns to the
  driver. When the callee ends, the driver resumes the function at the point with the callee's result. Calls of
  functions without a resumable form stay host calls: their nesting is bounded by the chain `L`, and a cycle they
  reach again starts its own plain nesting, which switches at the threshold in turn.
- **Calls in expressions.** A suspending call inside a condition or an operand is first hoisted into a local of its
  own, in evaluation order, keeping the short-circuit of `&&` and `||`.
- **Frames.** The frame of a function is a struct of the resume point and the locals that are live across one of its
  suspension points (a liveness analysis over the flattened control); locals that no suspension crosses stay Go
  locals. A body of the 48-alternative rule keeps its position, mark, list base and capture base, not its hundreds of
  temporaries.
- **Cleanups.** A `Protect` whose body suspends keeps its cleanup pending in the frame. If the parse ends by a panic
  (an interruption, a limit, an action error) while frames are on the stack, the driver runs the pending cleanups of
  its frames from the top down, gives the frames back, and lets the panic continue to the parse entry, as unwinding
  through the plain form does.

The driver is a loop in the library over the parser's frame stack: it steps the top frame until it suspends (a callee
pushed) or ends (its result handed to the frame below). A driver started by a plain call at the threshold runs until
the frame it started with ends, so a plain caller sees an ordinary return.

Storage: each frame type has a chunked stack in the parser (chunks never move, so a frame's address is stable while it
is live). Frames are taken and given back in stack order, the chunks stay with the parser between parses, and the
`Memory` count adds the chunk capacities times the frame sizes plus the capacity of the driver's stack. The counts are
a function of the parse's events, so they are the same on every run.

### Go: What Runs in the Resumable Form

| Part | Plain form today | Resumable form |
|:--|:--|:--|
| Call protocol of Node parses: `call`, its memoized, Document, tracked and observed paths, `grow`, `invoke`, `invokePlain` | printed from `exec/compose`, except `invoke` and `invokePlain`, which are hand-written | printed from `exec/compose` in the resumable mode, as TypeScript prints its generator forms of the same functions |
| Call protocol of typed parses (`TParser`): `call`, `callMemo`, `typedDocument`, typed `grow` | printed from `exec/compose`, with the body as a Go closure | same, with the body as a frame |
| Operators Rule protocol: `operatorsParse`, `operatorsLevel`, `operatorsExpr`, `operatorsNud`, `longest`, Node and typed | printed from `exec/compose` | same |
| Bodies of cycle rules, their outlined functions and lines, Node, typed and recognizer tables | printed from Exec IR | same, for the functions the `resumable` pass marks |
| Direct calls of a typed rule (the printed call wrapper of a flat rule) | printed by the generator | the resumable call protocol of `TParser`, of which the wrapper is a specialization |

The last row is the one place where the resumable path does not print the same text twice: the plain wrapper of a
flat typed rule inlines the protocol, and the resumable path runs the library's protocol, which the wrapper
specializes. The parity tests below (every call resumable against every call plain) check that they agree on units,
values and errors.

### Units, Depth and Memory

- **Units.** The resumable form performs the operations of the plain form in the same order, so the events of the
  parse, and with them the units, are unchanged. A resumption is not an event.
- **Depth.** The resumable `invoke` counts the entry of a recursive rule and the level of an Operators Rule exactly
  where the plain form does, against the same `MaxDepth`; record 093's VM frame counts the same entries. The error
  is the same `LimitError` of kind `LimitDepth` at the same nesting on every backend.
- **Memory.** Frames are counted as above. The plain levels below the threshold are host stack and not counted.

### Interactions

- **Memo.** The memo protocol is part of the resumable `call`: lookups, deferral of the first call, stores and the
  dependency memo of left-recursion contexts are the same operations at the same points.
- **Left recursion.** `grow` repeats the body of the leader; in the resumable form each repetition is a suspension
  inside the growth loop, and the growth records stay on the parser's own stacks as today.
- **Operators Rules.** The operand of a prefix operator and the right operand of an infix operator recurse through
  the library's level and expression functions, which get resumable forms; a line that calls a cycle rule suspends
  inside `longest`. The level counts toward the depth as today.
- **`#recover` and `#missing`.** Recovery and insertion are operations of the bodies and the protocol; their state
  (recovered errors, insertions, the farthest failure) is parser state or locals that the frame saves when live.
- **Documents.** The Document's call path and the repetition resume operations (run reuse, resync, tail) run inside
  the resumable functions like any other operation; they do not call rules themselves.
- **Streams.** A Go stream blocks on its reader, so it needs no suspension of its own; its deep calls use the same
  frames.
- **Observation and recognition.** The tracked and observed call paths and the recognizer table's bodies get
  resumable forms like the Node ones; trace events occur at the same points.
- **Two-tier fast parsers (record 092).** The fast tier bails out to the exact tier where it would pass the threshold,
  so that it never nests past it on the host.

### Engine Backends

- **Iterative VM.** Its frames are already on a heap stack; record 093 makes them compact. This record adds that the
  `Memory` count includes that stack by capacity, as it does for the generated frames.
- **Recursive VM.** The recursive and iterative drivers run the same prepared program. At the threshold, the body of
  the called rule runs under the iterative driver on the same parser, which keeps every nested call on its frame
  stack; the plain driver resumes when that body ends. The same parity tests cover it. When record 093 retires the
  recursive driver this handover goes with it.
- **Closure backend.** Its body is a tree of Go closures over the Core IR, so it has no resumable form of its own. At
  the threshold the call goes to the iterative VM of the same program, built from the same source on first need, on
  the same parser: the body of the called rule runs under the iterative driver, which keeps every nested call on its
  frame stack, and the closure body resumes when it ends. The parser's state (memo, capture frames, environments,
  recovered errors, insertions) is shared, so the two must agree on what a rule is: the program checks, when it builds
  the VM program for the handoff, that the rule table of the VM module matches that of the closure family (names,
  numbers, recursion, memoization and leader flags, scopes), and fails the build with an internal error otherwise. A
  test pins the check on the corpus grammars and with a deliberately mismatched table. The deep levels of the reference
  then run VM code; their semantics are the ones the shallow differential tests already compare.

### TypeScript

The generated TypeScript parser keeps G350. This record changes its contract: `Unlimited` depth is accepted, and the
driver's stack is counted by the memory limit, by its capacity times the logical size of a frame (the generator
object and its saved locals, `objectBytes` of the printed form's locals), as the other working stacks of the
TypeScript library are counted by logical size. G350 becomes part of the contract rather than an optimization: with
it off, a parser could not reach the limit, so the setting `ts-deep-calls` is removed.

### Library Walks

With `Unlimited` accepted everywhere, the library's own walks over a result must not recurse on the host either. The
public walks of `pkg/runtime/value` (`Walk`, `String`, `MarshalJSON`) already keep their own stacks, and shifted
Document values are shifted lazily. The implementation audits the remaining walks of the library (value equality,
typed conversions, Document reuse, observation) and pins each with a test on a tree nested past the default limit.

### Compatibility

- Library protocol 64: the library gains the driver, the frame stacks and the resumable protocol functions, and the
  parser state gains the threshold; generated Go parsers are regenerated.
- Generated Go grows by the resumable forms of the cycle functions and their frame types. The TypeScript figures for
  the same set of functions are +0.4% (csv) to +31% (golang) of `parser.ts`; the Go figures are measured at landing.
- Behavior changes only on inputs that nest past the threshold, where a crash becomes a result or a `LimitDepth`
  error, and in the acceptance of `Unlimited` depth.

### Implementation Sequence

1. **Reproduction tests** in the long tier: the inputs above at the default limit and one past it, on every backend,
   failing (crashing) today; they gate each later stage.
2. **Resumable printing** of Exec IR in the Go printer (flat control, suspension points, liveness, frames, cleanups),
   with unit tests on composed functions, and the driver and frame stacks in the library.
3. **Node parses of generated Go**: the resumable Node protocol, Operators Rule protocol and bodies; the switch at the
   threshold; parity with every call resumable over the corpus grammars, in every mode.
4. **Typed parses of generated Go**: the resumable `TParser` protocol and typed bodies; the same parity.
5. **Engine**: the recursive VM's handover; the closure backend's handoff with its rule-table check; `Memory` of the
   iterative VM's stack.
6. **Contract**: `Unlimited` everywhere, `Memory` counting, TypeScript's counting, the library walks, the
   specification and the guides.
7. **Metrics**: instructions and allocations per byte on json and minilang, plain path unchanged; generated sizes.
8. **Removal of `ts-deep-calls`**, the last change of the sequence.

Stages 2 to 4 land together if a partial Go parser would cross the threshold in a mode with no resumable form;
otherwise each stage lands with its own tests.

## Alternatives Considered

| Design | Host stack | Memory counted | Cost on ordinary inputs | Why not |
|:--|:--|:--|:--|:--|
| Stack-byte guard: stop with `LimitDepth` when the host stack passes a budget | bounded | no | a stack-address compare per call | a limit that depends on the compiler's frame sizes: backends would stop at different nestings; the owner rejected it |
| Smaller default depth on host-recursive backends | bounded only by luck | no | none | no finite depth is safe for every grammar; the owner rejected it |
| Continue the parse on a fresh goroutine at each multiple of the threshold | each goroutine bounded | no: host stacks | a compare per call | host stacks are neither parser-owned nor counted, and `Unlimited` would still exhaust them |
| One resumable form for every call on a cycle | bounded | yes | every recursive call pays the spill and the driver | speed ranks first; the threshold keeps ordinary inputs on the plain form |
| Two forms with the threshold (this record) | bounded | yes | none | |

## Testing

- The I1 inputs at nestings up to the default limit, and one past it, on generated Go (Node and typed), the closure
  backend, both VMs and TypeScript, in the long tier: the result, or `LimitDepth` past the limit, never a crash.
- `LimitDepth` identical across backends on the same inputs, including `Unlimited` reaching nestings past 100,000.
- Parity with every call resumable (threshold 0) against every call plain (threshold above the limit) over the corpus
  grammars and the flag-test corpora: values, errors, units, recovered errors and insertions, in every mode (Node,
  typed, recognition, Document with edits, observation, missing-token insertion, streams), for generated Go and the
  recursive VM, as G350's tests do for TypeScript.
- Interruptions while frames are on the stack: context, compute and memory limits and action errors at depth, with
  the cleanups run (a reused parser's next parse is equal to a fresh one's).
- `Memory`: the frame stack is counted (a limit just under a deep parse's count stops it; the count is the same on
  every run and after a reuse).
- Mutants: the switch never taken, a live local left out of a frame, a cleanup not run on unwind; each must fail a
  test.

## Performance and Results

Deterministic figures only until a measurement window: instructions and allocations per byte on json and minilang
before and after (the plain path must not change), generated Go sizes per corpus grammar, and frame bytes per nesting
level on the I1 grammars. Time at depth (the resumable form against the plain form) is measured in a window before
any claim.

## Decisions

1. **Closure backend**: the handoff to the iterative VM above. A closure backend with an explicit-stack evaluator of
   its own would be a second reference evaluator to keep in agreement; retiring the closure backend as the reference
   instead depends on record 093's later stages and is not decided here.
2. **`Unlimited` depth** is accepted on every backend, TypeScript included; the memory of a deep parse is bounded by
   `Memory`, as on the iterative VM.
3. **`ts-deep-calls`** is removed as an optimization setting, since turning it off breaks the contract of one nesting
   limit on every backend.

## Limitations and Open Questions

- The cost of the resumable form per call is not measured; it is reached only past the threshold.
- The threshold is a constant of the library, not an option.
