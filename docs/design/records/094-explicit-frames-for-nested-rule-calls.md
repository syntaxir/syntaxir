# 094. Explicit Frames for Nested Rule Calls

- **Status**: Accepted
- **Author**: @ornew
- **Date**: 2026-12-13

## Summary

A generated Go parser, the closure backend and the recursive bytecode VM nest every rule call, and every level of an
Operators Rule, on the goroutine stack. The bytes of a nesting level are whatever the Go compiler lays out for the call
protocol and the rule's body, so the nesting limit does not bound the host stack: a grammar that the classifier calls
linear kills the process with a `fatal error: stack overflow` on an input nested below the default limit of 100,000.
A Go fatal error cannot be recovered.

This record moves the nesting that can grow without bound onto a stack of frames that the parser owns, on every
backend that nests on the host. Two things nest without bound: calls of the rules of a cycle of the call graph, and
the levels of an Operators Rule (the operand of a prefix operator, the right operand of an infix operator), whether
or not the rule is recursive. Each runs as today, on the host stack, while the nesting is at most a threshold; past
it, the nesting continues in a second, resumable form whose live state is a frame on the parser's frame stack. The
host stack then depends on the grammar alone, the nesting limit is the only limit of the nesting on every backend,
`Unlimited` depth is accepted everywhere, and the call stack is counted by the `Memory` limit by its levels. Values,
errors, positions and compute units are unchanged: on generated Go both forms are printed from the same Exec IR, and
the engine's backends hand the deep part to the iterative VM, which already keeps its calls on the heap.

## Motivation

### Reproduction

The inputs of this record ("the deep inputs") are four grammars, each with an input that nests `k` times:

| Grammar | Rules | Input |
|:--|:--|:--|
| wide | `R = "k00" c0_0:X … c0_7:X r:R / …` (48 such alternatives) `/ "(" r:R ")" / "x"`, `X = [a-z]` | `(`×k `x` `)`×k |
| paren | `R = "(" r:R ")" / "x"` | `(`×k `x` `)`×k |
| prefix | `E = #operators { operand "x"; level { prefix "-" } }`, not recursive | `-`×k `x` |
| right | `E = #operators { operand "x"; level { infix right "^" } }`, not recursive | `x^`×k `x` |

Stack in use (Go `runtime.MemStats.StackInuse`, sampled during the parse) on `origin/main` e1684b5ee, at k = 1,000 and
k = 2,000. Go grows a goroutine stack by doubling, so the figures show the growth, not an exact size per level:

| Grammar | Generated Go | Closure | Recursive VM | Iterative VM |
|:--|:--|:--|:--|:--|
| wide | 8.8 MB, 25.6 MB | 2.6 MB, 4.7 MB | 1.5 MB, 2.6 MB | 0.6 MB, 0.7 MB |
| paren | 2.5 MB, 4.6 MB | 2.6 MB, 4.6 MB | 1.5 MB, 1.5 MB | 0.7 MB, 0.6 MB |
| prefix | — , 4.6 MB | — , 4.6 MB | — , 4.7 MB | — , 0.6 MB |
| right | — , 2.6 MB | — , 2.6 MB | — , 2.6 MB | — , 0.5 MB |

Every host-recursive backend grows its stack with the nesting, the two Operators Rules included; the iterative VM does
not. A ladder on the same build, one process per run at k = 20,000, 40,000, 60,000, 70,000, 80,000, 90,000, 99,999 and
100,000, gives the deepest nesting that each backend completes and the largest stack in use sampled at k = 99,999
(generated TypeScript, whose cycle calls already run on a heap stack past a nesting of 128, shows its heap in use):

| Grammar | Generated Go | Closure | Recursive VM | Iterative VM | Generated TypeScript |
|:--|:--|:--|:--|:--|:--|
| wide | 80,000; fatal stack overflow from 90,000 | 99,999, 269 MB | 99,999, 134 MB | 99,999, 0.3 MB | 99,999, heap 585 MB |
| paren | 99,999, 134 MB | 99,999, 269 MB | 99,999, 202 MB | 99,999, 0.4 MB | 99,999, heap 213 MB |
| prefix | 99,999, 269 MB | 99,999, 134 MB | 99,999, 134 MB | 99,999, 0.3 MB | 99,999, heap 155 MB |
| right | 99,999, 134 MB | 99,999, 134 MB | 99,999, 134 MB | 99,999, 0.3 MB | 99,999, heap 174 MB |

At k = 100,000 every run that reaches it fails with the `LimitError` of kind `LimitDepth`. On the wide grammar,
generated Go passes 800 MB of stack at k = 60,000 and stops at 90,000, 99,999 and 100,000 with `goroutine stack exceeds
1000000000-byte limit`, below the default limit; the other host-recursive backends hold up to a quarter of that limit
at k = 99,999, with frames that a larger rule body or another Go compiler can enlarge.

### Cause

A rule call of generated Go passes through the library's call protocol (`Parser.Call`, its memo and growth paths,
`invoke`) into the body function of the rule, which calls the next rule through the protocol again. Each level holds
the frames of the protocol functions and of the body on the goroutine stack. A level of an Operators Rule holds the
frames of `operatorsRuleLevel`, `operatorsRuleExpr` and the operand or operator part. Go stops a goroutine whose stack
passes 1 GB with a fatal error. The closure backend and the recursive VM nest the same way through the engine's
protocol (`state.Parser`), with closures and the instruction loop in place of the body function.

`Depth` counts entries of recursive rules and levels of Operators Rules (parsing.md, Limits), not bytes. The
specification sidesteps the gap by making `Unlimited` depth an option error "on a backend that nests rule calls on the
host stack", but no finite limit is safe either: the bytes per level are a function of the grammar and the Go
compiler, unbounded over grammars. And `Limits.Memory` counts "the working stacks by their capacity", which the host
stack is not.

Two backends already have the shape this record generalizes. The iterative VM runs calls and Operators Rule levels as
frames on a heap stack (record 093 makes the call frame compact), and generated TypeScript runs the bodies of cycle
rules and the levels of Operators Rules as generators on a heap stack past a nesting of 128 (mechanism G350,
optimization log 192): its `rule.body` and its `operatorsLevel` switch to the driver of generators at the threshold.

## Goals

- No backend nests the host stack in proportion to the input. The host stack of a parse is bounded by a constant of
  the grammar on generated Go, generated TypeScript, the closure backend and both VMs.
- The nesting limit is the only limit of the nesting, the same on every backend: a parse reaches `LimitDepth` at the
  same nesting of the same input everywhere, whatever the grammar, and `Unlimited` is accepted everywhere.
- The frames of nested calls are parser-owned storage, reset and reused by the next parse of a reused parser.
  `Limits.Memory` counts the call stack by its levels, a bound of what a level holds for each level of the deepest
  nesting, the same whether the levels run on the host stack or on a stack of frames (Call Stack in `Memory`).
- Values, errors, positions, expectations, recovered errors and compute units are those of the plain form, in every
  mode: Node and typed parses, recognition, Documents, observation, missing-token insertion, streams.
- An ordinary parse whose nesting stays below the threshold runs the code it runs today, with no added work on the
  call path.

## Non-Goals

- A thinner plain call path (the protocol frame below the body). The threshold bounds the host stack whatever the
  plain frame weighs; the plain path is the call-path lanes' concern.
- A smaller default depth or a stack-byte guard. Both were considered and set aside by the owner.
- Changing the default `Depth` of 100,000. With frames of a few hundred bytes a larger default is possible; it is a
  separate decision.
- Recursion in a user's own code over a deep tree.

## Design

### Contract

Specification changes (`spec/runtime/parsing.md` Limits, Memory Limit and Modes, `spec/runtime/generated-parsers.md`):

- The nesting limit is unchanged in what it counts. The sentences that tie `Unlimited` to where the call stack lives
  go: `Unlimited` disables the nesting limit on every backend. A parse with unlimited depth and no finite `Memory`
  then grows its frame stack as its input nests, as every other working stack grows with its input.
- Memory Limit names the call stack of nested rule calls among the working stacks: each level of the deepest nesting
  of the parse counts the bytes of a level of the grammar on the backend, whether the level runs on the host stack or
  on a stack of frames (Call Stack in `Memory`).
- The Modes table no longer says that the backends differ in the limit of nesting depth.
- Generated Go and TypeScript no longer reject `Unlimited` depth with a configuration error.

The code and documents that state the old contract change with it: `state.DepthLimit` (which accepts `Unlimited` only
on the iterative VM), the depth comments and option errors of the Go library, the `Limits.depth` documentation of the
TypeScript library (`lib.ts`, "Unlimited is an error, because rule calls nest on the JavaScript stack") and its
stack-overflow messages, and the statement of record 092 that its fast tier nests on the host.

### What Nests

Nesting without bound has two sources, and both get frames:

- **Calls on a cycle.** A rule off every cycle of the call graph appears at most once on a stretch of the call stack
  between two cycle rules, and a call between components adds a nesting bounded by the longest chain of components,
  `L`, a constant of the grammar. The functions that get a resumable form for calls are those that the `resumable`
  pass of the Flow stage already marks for a deep table (flowplan): the functions of a rule on a cycle that call a rule
  of their own component, and the outlined functions and Operators Rule lines of that rule that reach such a call.
  Generated Go tables are lowered as deep tables, as TypeScript tables are; the pass's cycle check (every cycle the
  code follows passes through a resumable function) holds for them too.
- **Operators Rule levels.** The operand of a prefix operator and the right operand of an infix operator are parsed by
  a new level of the activation (`operatorsLevel`), which counts toward `Depth` whether or not the rule is recursive
  (parsing.md, Limits). The level functions of the library's Operators Rule protocol (`operatorsLevel`,
  `operatorsExpr`, `operatorsNud`, `longest`) get a resumable form whatever the grammar, as TypeScript's already
  have; the `resumable` pass is not involved, because the recursion is in the library, not in the grammar's call graph.

Both switch on the same counter, `Parser.Depth` (the nesting that `Enter` and `operatorsLevel` increment and compare
with `MaxDepth`): a call of a cycle rule and an Operators Rule level run in the plain form while `Depth` is at most the
threshold `deepFrom`, and in the resumable form past it:

- **Not always.** A resumable call spills its live locals into a frame and returns to a driver loop; the plain call
  keeps them in registers and lets the Go compiler inline and allocate them. Speed ranks first, and the TypeScript
  measurement of the same choice (log 192: one generator form for every recursive rule costs about +75% on JSON)
  points the same way. Inputs below the threshold, which are nearly all inputs, never reach the second form.
- **Threshold 128**, the value TypeScript uses. The host stack of a parse then holds at most 128 levels counted by
  `Depth`, plus, on each stretch of the call chain past them, the calls of rules off every cycle (each rule at most
  once per stretch) and one driver for each component of the chain that the stretch enters: a constant of the grammar,
  independent of the input. A lower threshold buys nothing the limit needs and moves ordinary nested inputs (the
  expression chains of a right-recursive grammar) to the slower form.

The switch costs nothing on the plain path. The plain path already compares `Depth` with `MaxDepth` at each entry of a
recursive rule (`Enter`) and each Operators Rule level; it compares with `min(deepFrom, MaxDepth)` instead, and the
rare branch decides between the depth error and the resumable form.

### Go: The Resumable Form

The resumable form of a function is printed from the same Exec IR function as its plain form, by a second mode of the
Go Exec printer:

- **Flat control.** Blocks, loops and conditionals print as labels and `goto`s in one block, with every local
  declared at the function's entry, so that a `goto` may enter any point: the resumption points of the calls.
- **Suspension points.** A call of a resumable function (a rule call on a cycle through the resumable call protocol,
  an Operators Rule level, an outlined function or a line with a resumable form) saves the locals live across it into
  the function's frame, records the point, pushes the callee's frame on the parser's frame stack and returns to the
  driver. When the callee ends, the driver resumes the function at the point with the callee's result. Calls of
  functions without a resumable form stay host calls: their nesting is bounded as above, and a cycle they reach again
  is past the threshold already, so its first call starts a driver of its own.
- **Calls in expressions.** A suspending call inside a condition or an operand is first hoisted into a local of its
  own, keeping the evaluation order: the operands evaluated before it that call an operation or a function, or read
  a register, are evaluated into locals of their own before it, the operands after it stay after it, and the
  short-circuit of `&&` and `||` stays a branch.
- **Frames.** The frame of a function is a struct of the resume point and the locals that are live across one of its
  suspension points (a liveness analysis over the flattened control); locals that no suspension crosses stay Go
  locals. Two kinds of locals live in the frame for the whole function instead of being saved and restored: those
  whose address the printed code takes (a local that an operation receives by pointer, such as the state of an
  Operators Rule build or of a left-recursion context, must keep one address across the suspension), and those that
  the cleanup of a `Protect` reads. A body of the 48-alternative rule keeps its position, mark, list base and capture
  base, not its hundreds of temporaries.
- **Cleanups.** A `Protect` whose body suspends keeps its cleanup pending in the frame, marked when the body starts.

The driver is a loop in the library over the parser's frame stack: it steps the top frame until it suspends (a callee
pushed) or ends (its result handed to the frame below). A driver started by a plain call at the threshold remembers
the height of the stack when it started (its base) and runs until the frame it started with ends, so a plain caller
sees an ordinary return.

Unwinding. A parse that ends by a panic (an interruption, a limit, an action error) while frames are on the stack
unwinds them as the plain form's deferred cleanups would. Each driver defers a function that, when the driver did not
reach its normal end, runs the pending cleanups of the frames above its base from the top down, gives those frames
back and lowers the stack to its base. It does not recover, so the panic continues with its own value to the next
driver below (which unwinds its own frames) and to the parse entry, whose `recoverParse` turns it into the parse's
error as today. A nested driver never touches the frames below its base.

Storage and `Memory`:

- Each frame type has a chunked stack in the parser; chunks never move, so a frame's address is stable while it is
  live. Frames are taken and given back in stack order, and a frame given back is cleared, so that the stack keeps no
  value of an earlier frame alive (as the capture-frame stack clears its slots).
- The frame stacks and the driver's stack hold the call stack, which `Memory` counts by its live levels (Call Stack
  in `Memory`); their chunks are not counted besides, neither the live ones nor those kept for reuse, so that the
  count does not depend on where the levels ran.
- Between parses the chunks are kept like the other working stacks, through the parser's keep budget (`keepBudget`):
  a parser keeps them only while what it keeps fits the budget.

### Go: What Runs in the Resumable Form

| Part | Plain form today | Resumable form |
|:--|:--|:--|
| Call protocol of Node parses: `call`, its memoized, Document, tracked and observed paths, `grow`, `invoke`, `invokePlain` | printed from `exec/compose`, except `invoke` and `invokePlain`, which are hand-written | printed from `exec/compose` in the resumable mode, as TypeScript prints its generator forms of the same functions |
| Call protocol of typed parses (`TParser`): `call`, `callMemo`, `typedDocument`, typed `grow` | printed from `exec/compose`, with the body as a Go closure | same, with the body as a frame |
| Operators Rule protocol: `operatorsParse`, `operatorsLevel`, `operatorsExpr`, `operatorsNud`, `longest`, Node and typed | printed from `exec/compose` | same, for every Operators Rule |
| Bodies of cycle rules, their outlined functions and lines, Node, typed and recognizer tables | printed from Exec IR | same, for the functions the `resumable` pass marks |
| Direct calls of a typed rule (the printed call wrapper of a flat rule) | printed by the generator | the resumable call protocol of `TParser`, of which the wrapper is a specialization |

The last row is the one place where the resumable path does not print the same text twice: the plain wrapper of a
flat typed rule inlines the protocol, and the resumable path runs the library's protocol, which the wrapper
specializes. The parity tests below (every call resumable against every call plain) check that they agree on units,
values and errors.

### Units, Depth and Memory

- **Units.** The resumable form performs the operations of the plain form in the same order, so the events of the
  parse, and with them the units, are unchanged. A resumption is not an event.
- **Depth.** The resumable `invoke` and `operatorsLevel` count the entry of a recursive rule and the level of an
  Operators Rule exactly where the plain form does, against the same `MaxDepth`, and give the count back when they end;
  record 093's VM frame counts the same entries. The error is the same `LimitError` of kind `LimitDepth` at the same
  nesting on every backend. A call that the limit stops is not an evaluation in either form: the compositions of
  `invoke` check the limit before `rule.body`, which counts the evaluation for the Document's statistics and the
  observation.
- **Threshold on the VM.** `Depth` counts the nesting of the parse whether its levels are on the host or in heap
  frames, so on the recursive VM, whose runs of record 093 put some levels in heap frames, the test `Depth > deepFrom`
  fires while fewer than `deepFrom` levels are on the host, and the handover comes earlier than the host stack needs.
  That is sound: the host stack only gets shallower, and the handover changes no event of the parse.
- **Memory.** The call stack is counted by its levels, below the threshold and past it alike (Call Stack in
  `Memory`).

### Interactions

- **Memo.** The memo protocol is part of the resumable `call`: lookups, deferral of the first call, stores and the
  dependency memo of left-recursion contexts are the same operations at the same points.
- **Left recursion.** `grow` repeats the body of the leader; in the resumable form each repetition is a suspension
  inside the growth loop, and the growth records stay on the parser's own stacks as today.
- **Operators Rules.** A level suspends at its operand and at its right operand; a line that calls a cycle rule
  suspends inside `longest`. The activation's state (the carry, the missing-token activation, the after-empty flag,
  the nud bound) is parser state or locals of the level functions, which the frames save when live.
- **`#recover` and `#missing`.** Recovery and insertion are operations of the bodies and the protocol; their state
  (recovered errors, insertions, the farthest failure) is parser state or locals that the frame saves when live.
- **Documents.** The Document's call path and the repetition resume operations (run reuse, resync, tail) run inside
  the resumable functions like any other operation; they do not call rules themselves.
- **Streams.** A Go stream blocks on its reader, so it needs no suspension of its own; its deep calls use the same
  frames.
- **Observation and recognition.** The tracked and observed call paths and the recognizer table's bodies get
  resumable forms like the Node ones; trace events occur at the same points.
- **Two-tier fast parsers (record 092).** The fast tier bails out to the exact tier where its nesting would pass the
  threshold, so that it never nests past it on the host. An input that nests past 128 then pays, once, the fast tier's
  work up to the point where it bails, on top of the exact parse.

### Engine Backends

The engine's backends share the parser state of package `state` and its recursive protocol (`Call`, `invoke`,
`OperatorsRuleParse`); the iterative VM runs the same protocol as frames (`CallBegin`, `CallEnd`, the Operators Rule
frames). The two host-recursive backends hand the deep part of a parse to the iterative driver at the same two points
as generated Go: the body of a recursive rule entered past the threshold, and an Operators Rule level past it. The
level handoff starts the iterative VM inside an activation that is already running: the iterative VM gains an entry
that runs one level, taking the activation's state from the parser (carry, missing-token activation, after-empty flag,
nud bound) as its own level frames do.

- **Iterative VM.** Its frames are already on a heap stack. The VM's frame pool is the call stack, which `Memory`
  counts by its live levels (Call Stack in `Memory`), so a frame that the VM allocates for its pool adds nothing besides:
  the recursive VM, the iterative VM and a handover between them count the same.
- **Recursive VM.** The recursive and iterative drivers run the same prepared program, so their numberings agree by
  construction. Record 093 (its first stage) provides what the handover stands on: one machine that both drivers
  share by reference instead of `newIVMMachine` copying the parser's VM state by value, runs of the iterative loop that
  start at the top of the one frame stack, record that height as their base and stop when the frame at the base
  returns, and the discipline that resets and clears that stack. This record adds only the threshold test on top of
  them: past the threshold the recursive driver runs the body of the rule (`Rule.Deep`) or the level of the
  Operators Rule (`Rule.DeepLevel`) as a run of the iterative loop, whose calls are call frames on the shared stack.
  The recursive driver starts no run for reasons of its own, so a run needs no handover mode that tells the two apart.
  When record 093 retires the recursive driver this handover goes with it.
- **Closure backend.** Its body is a tree of Go closures over the Core IR, so it has no resumable form of its own. At
  the threshold the call or the level goes to an iterative VM program that is built for the handoff, on the same
  parser, and the closure body resumes when it ends. The two then share every piece of parser state that a number or
  an identity keys, so the handoff program must number everything as the closure family does:
  - **One handoff program per role.** The engine derives further programs from a closure program: the recognizer, the
    insertion program and the insertion recognizer. Each derived closure program gets a handoff program of its own,
    lowered with that role's table options, as the VM backend lowers the role today (the insertion roles insert
    missing tokens and take no guards), so that the deep part of an insertion parse inserts as its shallow part does.
  - **One numbering.** The closure tables and the VM tables are already built from one Core module: both take the
    Core configuration of the table build under the one shared key of the program. What the VM backend adds after
    Core, the table plan, the Flow passes and the bytecode lowering, is where its numbers can part from the closures'.
    The handoff program is lowered from that shared Core module, so every number that the Core module assigns is
    shared by construction: rule numbers and flags, scopes and variable slots, action sites, skip-run, run, scan,
    lookahead and `#missing` sites, the run keys of Documents and the identities that context memo entries are keyed
    by. The plan, the Flow passes and the lowering of the handoff program keep those numbers; none of them may
    renumber what crosses the boundary.
  - **Expectations by a map.** The VM numbers an expectation by its place in the module's string table (the fixed
    descriptions, then string `i` at the number of fixed descriptions plus `i`), and the closures by their place in the
    run-time program's expectation table (`DescTable`). The handoff program does not change the module format: when
    it is prepared, it maps each expectation operand of its instructions from the string-table number to the
    `DescTable` number of the same description, and its expectation table is `DescTable`. A description that the
    table does not hold fails the build. Expectation numbers, which cross the boundary in errors and memo entries,
    then coincide.
  - **Shared run-time objects.** The handoff program binds to the closure family's own run-time objects where the
    parser compares identities: the rules, the Operators Rules and their operator ops (the carry names an op by
    pointer), and the action programs of the action sites, with their environment layout.
  - **Settings.** The VM-scoped settings that would act on the deep part of a closure parse, first-character dispatch
    (M010) and reader commit points (A290), are fixed in the handoff program to their defaults, whatever the
    program's settings, so that their registry entries keep saying what they act on: the VM backends.
  - **A check of every shared table.** The build of the handoff program compares, table by table, what the closure
    family and the handoff program use: the role, the rule table, the expectation table and its map, the site counts and
    the environment-free sites, the run keys, the scopes, the action programs by site, the Operators Rule ops, and the
    family. A mismatch
    fails the build with an internal error. A test pins the check on the corpus grammars, and one deliberately
    mismatched table per kind must fail it.
  - **Built with the closures.** The handoff program is built and checked when the closure family is built, under the
    same once, before the program is shared, so that a parse never meets a build error or a race past the threshold.
    This adds the handoff lowering to the build of every closure program; its cost is reported with the metrics.
  - **State lifecycle.** The handoff's VM state is not the parser's backend state: `ivmMachineOf` today installs the VM
    machine as `p.Backend` for good, so that a later closure parse on the same parser would run its backend hooks
    (`StackBytes`, the Document's keep, attach and release, chunk splitting, inactive-state clearing) on the VM's
    copy. The handoff keeps its VM state in a field of its own, reset at the start of each parse, counted by `Memory`
    only in a parse that reaches the handoff, kept between parses through the keep budget, and invisible to the
    closure backend's hooks. A Document whose parse once went deep counts no VM bytes in a later shallow parse.

  The deep levels of the reference then run VM code; their semantics are the ones the shallow differential tests
  already compare, and the parity tests below compare them at depth.

### TypeScript

The generated TypeScript parser keeps G350, which already switches at both points (the body of a cycle rule and the
Operators Rule level). This record changes its contract: `Unlimited` depth is accepted, and the call stack is counted
by the memory limit by its levels (Call Stack in `Memory`), a call of a level as the logical size of the generators
of a call of the resumable call protocol with their saved locals, whether the level runs on the JavaScript stack or on
the driver's stack, as the other working stacks of the TypeScript library are counted by logical size. The capture frames of a
size are a working stack too, counted by the most open at once, so that a frame that the library reuses is counted
once. G350 becomes part of the contract rather than an optimization: with it off, a parser could not reach
the limit, so the setting `ts-deep-calls` is removed and G350 leaves the registry of mechanisms with it.

### Call Stack in `Memory`

The memory limit counts the call stack of a parse as the deepest nesting that the parse reaches (the nesting that
`Depth` counts) times the bytes of a level of the grammar on the backend, `levelBytes`. On the VMs the register banks
are counted as before, beside it. The count bounds the live call stack, the levels that are open at the deepest point
of the parse, and it depends neither on the threshold nor on a handover: a call is counted once, as part of its level,
whether it runs on the host stack or in a frame. The frame pools, frame stacks and driver stacks are not counted
besides: their storage beyond the live call stack, the frames and chunks that a backend keeps for reuse after the
stack shrinks, is a cache of the backend, not part of the bound.

- **A level** starts at an entry that counts toward `Depth`: a call of a rule on a cycle of calls, or the entry or a
  level of an Operators Rule. It holds the frames of that entry and of the calls it makes until the next such entry,
  which go only through rules that start no level. Those rules are off every cycle of calls, so every path of them is
  finite, and a level holds at most what the longest such path holds.
- **One analysis on every backend** (`limits.LevelBytes`) computes `levelBytes` from the call graph of the program,
  what a call of each rule holds, and which rules start a level: the most that a rule that starts a level and a path of
  calls from it through rules that start none hold. A level of an Operators Rule within one activation holds at most
  what its entry does. The call graph is the Core IR's for the generated parsers and the closure backend, and the
  bytecode module's for the VMs (`program.ModuleCalls`, the graph on which the loader checks the recursive marks);
  the engine computes `levelBytes` when it builds a VM program or a closure family, and a parse takes it with its
  start rule. Each backend counts a call with its own sizes:
  - The engine (the closure backend and both VMs): the frames of a call of the iterative VM, a call frame and the
    frame of the rule's body (`state.CallLevelBytes`), and for the entry of an Operators Rule the frames of its call,
    its expression, the beginning of the expression, a longest match or the skip, and the Flow body of a line
    (`state.OperatorsLevelBytes`), with two slots of the VM's stack for each; package `vm` checks both against the
    sizes of its frames.
  - Generated Go: the frames that a call may take from the library's stacks, one of each type of the Node or of the
    typed library (`deepCallBytes`), and the largest frame of the package's resumable functions, with two entries of
    a driver's stack for each. The generated parser sets the bytes of a level of its grammars (`SetLevel`,
    `LevelBytes`) from the analysis and the sizes of its frame types.
  - Generated TypeScript: a call holds the longest chain of the library's call protocol (the call, the memoized
    call, the growth of a leader, the wrappers of Document and observed parses, the levels of an Operators Rule),
    the request of the body and its entry on the driver's stack, and the body of the rule with the longest chain of
    the outlined functions it calls, each function as a generator with its parameters and locals. The printer
    computes the bytes from the library specialized for the parser and from the rules' functions, and the parser
    sets them (`Grammar.levelBytes`).
- **Skipped calls.** The nesting counted is that of the evaluation: a guard that skips the calls of a failing
  terminal (the class and literal guards and the trivia guards of every backend) records the nesting that those calls
  would reach (`SkipNesting` in the engine and generated Go, `skipNesting` in TypeScript), so that a parse counts the
  same with the guards and without them.
- **The bound.** A level of a recursive rule calls a chain of rules off every cycle only where the nesting leaves the
  cycle, which happens a bounded number of times on a call stack; counting the chain on every level is simpler and an
  upper bound all the same. The calls before the first level, a constant of the grammar, are not counted. On the host
  stack the bytes of a plain frame are the compiler's, which the count does not read: a level there is counted as the
  same level in frames would be.

### Capture Frames of a Call

A call that ends gives back every capture frame it took: its rule's own frame and the frames that its body opened,
those of the elements of its repetitions and of the lines of its Operators Rules, which a value made after them may
not read. A frame given back is taken again by a later frame of its size, so the frames of a size open at once are a
working stack, which the memory limit counts by its capacity whether a backend reuses a frame or makes a new one. The
calls do it with three Exec IR operations of the frames (spec/exec-ir/operations.md), which `invoke`, `invokePlain`
and the printed plain calls compose in their plain and their resumable forms alike:

- `frame.top` takes the mark of the frames open when the call begins; the resumable form saves it in its frame.
- `frame.drop` drops the call's writes from the trail without undoing them when it ends: they belong to frames that
  no reset reaches any more.
- `frame.rewind` gives back the frames taken since the mark, after the trail is cut back, the caller's frame is
  current again and the value is made, so that no trail entry, no current frame and no value refers to them.

The frames of a stream's elements do not accumulate over the stream: the engine gives back at each commit the frames
that the delivered elements took, down to the mark of the frames when the repetition began, and in the generated
parsers the elements capture into the frame of the start rule's call and every call that they make gives its frames
back when it returns, so a release has none to give back. Each backend binds the operations to its own storage:

| Backend | `frame.top` | `frame.rewind` | Checks |
|:--|:--|:--|:--|
| Generated Go, Node parses | the mark of the parser's frame stack (`FrameMark`: frames, chunk, slot) | gives back and clears the slots of the frames above the mark | the build `sxir_frame_poison` poisons each frame given back and fails where one is used |
| Generated Go, typed parses | a token of no data | nothing: a typed call frees its own frame (`FreeFrame`) and each element frees its frame after the element | the typed pool's own tests (A180) |
| Engine (closure backend and VMs) | the mark of `state.frameStack` | gives back and clears the frames above the mark; a stream commit rewinds to the mark taken at its start (`MarkStreamFrames`) | the engine's poison build |
| Generated TypeScript | the number of frames open (the length of the sizes of the open frames) | gives back and empties the frames above the mark into the pool of their size | the debug library asserts that no frame given back is current or on the trail, and that a frame taken again holds no captures |

In TypeScript `frame.close` prints nothing: a frame ends at the rewind of the call that took it. The setting
`ts-frame-reuse` (G330) chooses between taking a frame given back again and making a new array in its place; the
stack, its marks and its count are the same either way. The conformance suite of the frames runs every operation on
every backend, a frame of each size opened again after a rewind included.

### Library Walks

With `Unlimited` accepted everywhere, the library's own walks over a result must not recurse on the host either. The
public walks of `pkg/runtime/value` (`Walk`, `String`, `MarshalJSON`) already keep their own stacks, and shifted
Document values are shifted lazily. The implementation audits the remaining walks of the library (value equality,
typed conversions, Document reuse, observation) and pins each with a test on a tree nested past the default limit.

### Settings and Test Hooks

Under record 080 the resumable forms are contract, not settings: a parser without them cannot keep the nesting limit,
so no setting turns them off and no catalog entry lists them. The threshold is a constant of each library, which a
parse copies into its state when it starts. Tests move it as TypeScript's tests set `deepAt`. The Go library takes the
constant from a test build: the build tags `sxir_deep_at0` (0, every call of a cycle resumable), `sxir_deep_at1` (1)
and `sxir_deep_off` (no call resumable) select it, and the default build has 128. A build tag reaches every copy of
the library in a build, including the copy that a generated parser embeds and that cannot import an internal test
package, and no public API can reach it. The engine's threshold is the field `state.Parser.DeepAt`, which only its
tests set, through the test tuning `state.Tuning.DeepAt`.

### Compatibility

- A new library protocol: the library gains the driver, the frame stacks and the resumable protocol functions, and the
  parser state gains the threshold; generated Go parsers are regenerated.
- Generated Go grows by the resumable forms of the cycle functions, of the Operators Rule protocol and their frame
  types. The TypeScript figures for the same set of functions are +0.4% (csv) to +31% (golang) of `parser.ts`; the Go
  figures are measured at landing.
- Behavior changes only on inputs that nest past the threshold, where a crash becomes a result or a `LimitDepth`
  error, and in the acceptance of `Unlimited` depth.

### Implementation Sequence

1. **Reproduction tests** in the long tier: the deep inputs at the default limit and one past it, on every backend,
   failing (crashing) today; they gate each later stage.
2. **Resumable printing** of Exec IR in the Go printer (flat control, hoisting, suspension points, liveness, frames,
   cleanups), with unit tests on composed functions, and the driver, its unwinding and the frame stacks in the
   library.
3. **Node parses of generated Go**: the resumable Node protocol, Operators Rule protocol and bodies; the switch at the
   threshold for cycle calls and Operators Rule levels; parity with every call resumable over the corpus grammars, in
   every mode.
4. **Typed parses of generated Go**: the resumable `TParser` protocol and typed bodies; the same parity.
5. **Engine**: on record 093's shared machine and based runs, the threshold test of the recursive VM, which hands a
   body or a level to a run of the iterative driver (`internal/runtime/vm/ivm.go`: its run loop, call frames and
   machine; the recursive driver's calls in `internal/runtime/vm/flow.go`); the iterative VM's level entry; the closure backend's
   handoff programs, one per role, with one numbering, the expectation map, the fixed settings, the table check, their
   build with the closures and their own state.
6. **Contract**: `Unlimited` everywhere, `Memory` counting, TypeScript's counting, the library walks, the
   specification, the guides and the statements listed under Contract.
7. **Metrics**: instructions and allocations per byte on json and minilang, plain path unchanged; generated sizes; the
   closure program's build with its handoff program.
8. **Removal of `ts-deep-calls`**, the last change of the sequence.

Stages 2 to 4 land together if a partial Go parser would cross the threshold in a mode with no resumable form;
otherwise each stage lands with its own tests.

The stages land in four steps, each of which leaves the specification true of what has landed:

1. **The frames of a call, and the call stack by levels on the engine and TypeScript**: record 093's shared machine
   and based runs, the recursive VM's handover to the iterative driver, the capture frames of a call on every
   backend, and the `Memory` count of the call stack by levels on the engine's backends and the generated TypeScript
   parser. Generated Go still nests its calls on the Go stack, which its count leaves out; `Unlimited` stays an option
   error everywhere but on the iterative VM, and `ts-deep-calls` stays a setting. The closure backend still nests its
   deep levels on the host stack.
2. **Generated Go** (stages 2 to 4): the resumable forms of Node and typed parses, the level handover of the printed
   functions of each Operators Rule, and the count of the call stack by levels.
3. **The closure backend's handoff** (the rest of stage 5): its deep levels run in the handoff programs, so that it
   reaches the nesting limit as the other backends do.
4. **The contract and the removal** (stages 6 to 8): `Unlimited` is accepted on every backend, the library walks are
   pinned at depth, the metrics are taken, and `ts-deep-calls` leaves the registry with G350's entry.

## Alternatives Considered

| Design | Host stack | Memory counted | Cost on ordinary inputs | Why not |
|:--|:--|:--|:--|:--|
| Stack-byte guard: stop with `LimitDepth` when the host stack passes a budget | bounded | no | a stack-address compare per call | a limit that depends on the compiler's frame sizes: backends would stop at different nestings; the owner rejected it |
| Smaller default depth on host-recursive backends | bounded only by luck | no | none | no finite depth is safe for every grammar; the owner rejected it |
| Continue the parse on a fresh goroutine at each multiple of the threshold | each goroutine bounded | no: host stacks | a compare per call | host stacks are neither parser-owned nor counted, and `Unlimited` would still exhaust them |
| One resumable form for every call on a cycle | bounded | yes | every recursive call pays the spill and the driver | speed ranks first; the threshold keeps ordinary inputs on the plain form |
| Closure backend: hand off to the VM backend's own program, checking that the tables agree | bounded | yes | none | the two builds number expectations, sites and identities independently, so the check would fail on ordinary grammars; one numbering is what makes the shared state sound |
| Closure backend: an explicit-stack evaluator of its own | bounded | yes | none | a second reference evaluator to keep in agreement with the closures |
| Closure backend: retired, the iterative VM as the reference | bounded | yes | none | depends on record 093's later stages; the owner's call |
| Two forms with the threshold (this record) | bounded | yes | none | |

## Testing

Every deep test runs in a subprocess whose maximum goroutine stack is lowered (`debug.SetMaxStack`, 16 to 64 MB), so
that a switch that is never taken fails on the small frames of the paren grammar too, instead of passing under the
1 GB default.

- The deep inputs at nestings up to the default limit, and one past it, on generated Go (Node and typed), the closure
  backend, both VMs and TypeScript, in the long tier: the result, or `LimitDepth` past the limit, never a crash.
- `LimitDepth` identical across backends on the same inputs, including `Unlimited` reaching nestings past 100,000.
- Parity with every call resumable (threshold 0) and with threshold 1 against every call plain (threshold above the
  limit, run in a subprocess with a raised maximum stack) over the corpus grammars and the flag-test corpora: values,
  errors, units, recovered errors and insertions, in every mode (Node, typed, recognition, Document with edits,
  observation, missing-token insertion, streams), for generated Go, the recursive VM and the closure backend, as
  G350's tests do for TypeScript. For the closure backend the parity includes inputs that straddle the threshold:
  expectations of the deep part reported by a shallow caller, recovery and insertions on both sides of it (an
  insertion parse whose missing token is inserted past the threshold among them), memo entries stored on one side and
  read on the other, and Documents edited across it.
- Interruptions while frames are on the stack: context, compute and memory limits and action errors at depth, with
  the cleanups run, nested drivers each unwinding only their own frames, and the panic's value preserved (a reused
  parser's next parse is equal to a fresh one's).
- `Memory`: the call stack is counted by its levels (a limit just under a deep parse's count stops it): the count is
  the same at every threshold (TypeScript with every body on generators, generated Go in the builds `sxir_deep_at0`,
  `sxir_deep_at1` and `sxir_deep_off`, the engine with every call handed over, none, or the default), the same on every
  run and after a reuse, and a level counts the calls that a level of the grammar holds (a chain of rules off every
  cycle counts on every level). A frame taken from a stack or a pool adds nothing besides its level.
- Mutants, each of which must fail a test: the cycle-call switch never taken; the Operators Rule level switch never
  taken; `Depth` not given back by a resumable return; the threshold or the limit off by one; frames not cleared when
  given back; levels not counted by `Memory`, counted only past the threshold, or counted as one call whatever the
grammar; a frame of the VM's pool counted besides its level; a live local left out of a frame; an address-taken local copied instead
  of kept in the frame; a cleanup not run on unwind; an inner driver unwinding the frames of an outer one; hoisting
  that moves a call with effects across a suspending call; the handoff's table check disabled.

## Performance and Results

Deterministic figures only until a measurement window: instructions and allocations per byte on json and minilang
before and after (the plain path must not change), generated Go sizes per corpus grammar, frame bytes per nesting
level on the deep inputs, and the allocations of building a closure program with its handoff program. Time at depth
(the resumable form against the plain form) is measured in a window before any claim.

## Decisions

The owner approved the decisions below.

1. **Closure backend**: the closure backend is kept and hands its deep calls to an iterative VM program of the same
   program, one per program role, lowered from the Core module that the closures are built from, with one numbering
   and a check of every shared table, built with the closures. An explicit-stack evaluator of its own would be a
   second reference evaluator to keep in agreement; retiring the closure backend as the reference instead depends on
   record 093's later stages and is not decided here.
2. **`Unlimited` depth** is accepted on every backend, TypeScript included; the memory of a deep parse is bounded by
   `Memory`, as on the iterative VM.
3. **`ts-deep-calls`** is removed as an optimization setting, since turning it off breaks the contract of one nesting
   limit on every backend. The removal is the last change of the sequence.
4. **The call stack in `Memory`** is the deepest nesting of the parse times the static bytes of a level of the grammar
   on the backend, plus the register banks on the VMs ([Call Stack in `Memory`](#call-stack-in-memory)): an upper bound
   of the storage of the call stack, counted the same way on every backend and independent of the threshold.

## Limitations and Open Questions

- The cost of the resumable form per call is not measured; it is reached only past the threshold.
- The threshold is a constant of the library, not an option.
- One numbering is expected to need no transformation of the reference pipeline: Core is shared already, and the
  handoff program's plan, Flow passes and lowering are the VM backend's. If keeping one numbering turns out to need a
  transformation of the closure backend's pipeline, decision 1 goes back to the owner.
