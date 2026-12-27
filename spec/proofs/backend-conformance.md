# Backend Conformance

Arata Furukawa · Last revised 2026-12-28

The proofs of this directory are about the evaluation that the
[Parser and Runtime Specification](../runtime/README.md) defines, and
[Lowering](lowering.md) carries them to the functions that the compiler
makes. The reference implementation runs a grammar on three backends of its
engine: the closure backend, and the recursive and the iterative bytecode
machine ([Modes](../runtime/parsing.md#modes)). None of the three is proved
to follow the specification. This document states, as a normative contract,
exactly what each of them MUST equal, gives the evidence that it does in
[Evidence](#evidence), and lists what no test covers.

Where a proof says that a statement holds of a backend given its conformance,
this contract is what it is given. The generated Go and TypeScript parsers
have the contract of [The Printing Contract](lowering.md#the-printing-contract).

The key words MUST and MAY are used as in
[RFC 2119](https://www.rfc-editor.org/rfc/rfc2119).

## The Backends

| Backend | Built from | Runs |
|:--|:--|:--|
| Closure | The Core module of the program and its Action module ([Theorem 1 of Lowering](lowering.md#theorem-1-core-ir)) | A closure for each node, over the parser state of the engine |
| Recursive bytecode machine | The bytecode of the program: the rule tables, the action code and the [Flow body](../bytecode/README.md#flow-bodies) of each function of the tables ([Theorem 2 of Lowering](lowering.md#theorem-2-code-ir)) | The instructions of the Flow bodies, with rule calls as calls of the host language |
| Iterative bytecode machine | The same bytecode | The same instructions, with rule calls on a stack that it keeps on the heap ([Execution Models](../bytecode/README.md#execution-models)) |

The three share the parser state of the engine: the memo, the records of the
sites, the growths of left recursion, the frames, the expectations and the
budget. The contract is about each backend as a whole, the shared state
included.

For the bytecode machines, the citation of Theorem 2 in the table above
rests on two parts of this contract, which a machine MUST meet:

- **(V1) Lowering to bytecode.** The instructions that the step `vmlower`
  makes of the Flow body of a function, at both values of the setting
  `fused-fields` that it reads, do what the function does: the same results,
  effects and units of its operations, and the same way of ending.
- **(V2) Operations.** Each instruction, and each operation of the Flow
  dialect that a machine runs, meets the contract of the operation
  ([Operations](../flow-ir/operations.md)), and the loop that runs the body
  of an Operators Rule meets the contract (L) of
  [Lowering](lowering.md#definitions-from-the-specification).

Given (V1) and (V2), Theorem 2 gives (B1) to (B3) for the machines from the
functions of the Flow stage, under the hypotheses that the theorem states: the
repetitions that a Document resumes (item 4 of [Lemma
1](lowering.md#lemma-1-elaboration)), for the units of a Document parse; the
memo events of a skip ([Lemma 6](lowering.md#lemma-6-dispatch)), which matter
only at the nesting limit; and for a reader parse the theorem of [Reader
Input](reader-input.md). The closure backend leaves the pipeline at Core IR;
Theorem 2 is not used for it, and it is held to (B1) to (B7) directly.

A bytecode machine runs a module that the compiler made in the same process or
one that was loaded from a file. The contract holds of both: a loaded module
that passes [load-time validation](../bytecode/README.md#load-time-validation)
MUST give what the module gave before it was written.

## The Contract

Let a grammar pass the checker. Fix a start rule, a position unit, an input
and the options of a parse. Each backend MUST give the following.

### (B1) Values

- The value of a parse that succeeds is the value that the specification
  defines for the start rule: the same tree, with the same node types, texts,
  captures and ranges, in both position units
  ([Parsing](../runtime/parsing.md), [Nodes](../runtime/nodes.md)).
- A recognition succeeds exactly when the parse does and builds no tree.
- A [stream](../runtime/streaming.md) delivers the same elements in the same
  order, each with the same range.
- A parse of a [Document](../runtime/documents.md) gives the value of a parse
  of its text.
- A prefix parse ends at the same position.

Two values are compared part by part; which parts share storage is not part
of the contract.

### (B2) Errors

- A parse that fails reports the same syntax error: the position, the
  expected items, in the recording mode of the parse, and the `@error`
  messages in their order ([Syntax Errors](../runtime/parsing.md#syntax-errors)).
- A parse that recovers reports the same recovered errors and the same
  inserted tokens, in the same order.
- An action, a predicate or a binding that fails ends the parse with the same
  run-time error.
- A parse that a limit or a cancellation stops returns no partial value and
  leaves no state that a later parse reads ([Interruptions](interruptions.md)).

### (B3) Compute Units

- The total of a parse is the total of
  [Compute Units](../runtime/parsing.md#compute-units): the sum of the
  logical events of the evaluation that the specification defines. It does
  not depend on the backend, on an optimization setting, on whether the parse
  is observed, or on whether it records expectations.
- Under a compute limit, a parse fails on the limit exactly when its total
  exceeds the limit. The error is a `LimitError` of kind `LimitCompute` whose
  `Used` is the counter at the check that stopped the parse, above the limit
  by at most the overshoot of
  [Checks and Interruptions](../runtime/parsing.md#checks-and-interruptions),
  and whose `Requested` is zero.
- The three backends of the engine count the same events at the same checks,
  so they MUST report the same `Used` for the same parse. Against a generated
  parser only the decision and the bound on `Used` are required.

### (B4) Memory Decisions

- The count of a parse follows [Memory Limit](../runtime/parsing.md#memory-limit):
  what is counted, what is not, and that storage abandoned by backtracking is
  not returned. The count MAY differ between backends, position units and
  artifacts.
- For one backend, input and options, the count is the same on every run,
  whatever an earlier parse left in a reused parser, and for a reader parse
  whatever the sizes of the reads.
- A parse whose final count is at most `Memory` succeeds, and a parse whose
  count is above `Memory` at an observation fails with a `LimitError` of
  kind `LimitMemory` that reports the count. Observations are at most 256
  units plus the overshoot of a check apart.
- At a check the context comes first, then the memory count, then the compute
  limit.
- The count of a stream follows its window and not its length, except for
  the recovered errors that it retains without a diagnostic limit.

### (B5) Limits

- **Nesting.** Whether a parse exceeds the [nesting
  limit](../runtime/parsing.md#limits), and at which call, is the same on
  every backend, at every optimization setting. The error is a `LimitError` of
  kind `LimitDepth`. `Unlimited` is accepted by the iterative machine only;
  the closure backend and the recursive machine, which nest rule calls on the
  host stack, reject it as an option error.
- **Input.** An input of more than the limit of the parse, and one past the
  maximum of 2<sup>31</sup> − 1 units, fails with `LimitInput`, before
  parsing where the length is known and when the limit is passed otherwise.
- **Missing tokens.** A parse that inserts more tokens than its limit fails
  as the specification of [`#missing`](../language/pragmas.md#missing)
  states.
- **Cancellation.** A context that ends is found within the bound of
  Interruptions, and the parse returns the context's error.

### (B6) Observations

- A traced or profiled parse returns what the parse without the observer
  returns, with the same total of units.
- The backends MAY skip different alternatives by the next character
  ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)), so
  their traces MAY differ in the calls that a skip passes, each of which
  fails having examined at most its first character, and in nothing else.

### (B7) Settings and Reference Controls

- With each optimization setting that acts on a backend turned off, and in a
  build with each reference control that acts on it, the backend gives the
  same (B1) to (B5), and the same trace and profile events (B6)
  ([Rules](../runtime/optimization-settings.md#rules)).

## Evidence

The tests that check each part of the contract are evidence, not proof. The
closure backend is compared with a reference that shares no code with it, and
the bytecode machines are compared with the closure backend. Mutation tests
check that the comparisons fail on a broken backend.

## Stated Gaps

The contract is not met, or the evidence does not cover it, in the following
parts.

- **The nesting limit without limit controls.** The closure backend, in a parse
  without limit controls, skips an alternative without the memo events of the
  skipped calls, so it can report the nesting limit where (B5) does not allow
  it and the bytecode machines do not report it
  ([Skips Without Limit Controls](lowering.md#skips-without-limit-controls)).

- **The parts (V1) and (V2) apart.** The tests of the Flow bodies compare
  what the machines give with the closure backend, so they check (V1) and
  (V2) together. No test checks the instructions of a body against the
  Flow function, or an instruction against the contract of its operation,
  by itself.
- **Every grammar.** The comparisons run on the corpus, on the cases of each
  test and on generated grammars. A difference that none of their inputs
  shows is not found. This is the gap that a proof of the backends would
  close.
- **The units of a whole parse against an independent count.** The reference
  evaluator checks matches, ends and examined ranges; it does not count
  compute units. The units of the closure backend
  are checked against the reference model operation by operation, and the
  totals of the backends against one another. No evaluator that shares no
  code with the engine counts the total of a parse.
- **Memory counts across backends.** (B4) requires a decision of each
  backend, and the tests check each backend against itself. That a count
  includes every kind of storage that Memory Limit lists is checked for the
  kinds that the threshold tests of Memory Limit build and for streams,
  not kind by kind.
- **The memory decision of a reader parse against the sizes of its reads.**
  No test sweeps `Memory` over read sizes on each backend.
- **The order of a check.** No test exceeds two of the context, the
  memory limit and the compute limit at one check on each backend.
- **Values and errors against an independent reference.** The independent
  reference evaluator checks matches, ends and examined ranges. No test
  compares the trees, the captures, the positions of errors, the expected
  items or the `@error` messages of the closure
  backend with a reference that shares no code with it; they are compared
  across the backends.
- **Units at every limit, and of Documents.** The agreement of the units is
  checked at every limit only for parses whose total is at most 400 and at a
  sample of the limits otherwise, and for Documents by the totals.
- **Known divergences of the units.** The tests list six grammars of the
  corpus on which the totals of both bytecode machines are allowed to differ
  from those of the closure backend: DuckDB, Go, Python, TypeScript, XML and
  YAML. (B3) is not shown for the machines on these grammars, and a difference
  there does not fail a test.
- **Loaded modules under limits.** The round-trip tests compare the results
  of loaded modules; the tests of units, memory and nesting run modules in
  memory, except the trivia guard tests of loaded modules.

## What This Document Is Not

It is not a proof. A statement of another proof that is "given the
conformance of the backend" holds of a backend exactly as far as the backend
keeps this contract, and the evidence for that is the tests of
[Evidence](#evidence), with the gaps stated.
