# 107. Strict-First Recovery

- **Status**: Accepted (2026-12-27: the owner approved the whole-parse fallback and decided the questions as
  recommended; see [Decisions](#decisions))
- **Author**: @ornew
- **Date**: 2026-12-27

## Summary

Recovery, meaning [`#missing`](../../../spec/language/pragmas.md#missing) insertion and
[`#recover`](../../../spec/language/pragmas.md#recover), acts only on inputs that the strict parse rejects. An input
that parses with both off parses with recovery on to the same result, with the same diagnostics (none) and the same
compute units.

Every parse with recovery enabled first runs the **strict pass**, which is the parse with recovery off. If the strict
pass succeeds, its outcome is the outcome of the parse. If it fails with a syntax error, the **recovery pass** runs.
The recovery pass is the recovery parse that SyntaxIR runs today, from the beginning of the input, or in a stream
from the last commit point. A caller who wants only the strict answer selects the strict pass alone with
`WithoutRecovery()`. Local schemes cannot reach the property, because in a PEG the failure that makes an input
invalid is global ([Alternatives Considered](#alternatives-considered)).

## Motivation

Today recovery can change the outcome of a valid input in three ways:

1. **Leaders added by insertion.** Left recursion is analyzed twice, once with insertion and once without. With
   insertion, a literal that may be inserted counts as one that may consume nothing, so the analysis can add leaders.
   With `rule a = s "x" / a "w" / "a"` and `@start rule s = &"(" "(" #missing s / a`, the guarded literal is never
   reached on `axw`, yet `s` becomes a second leader. Growing two nested leaders gives another result: `axw` parses
   with insertion off and fails at 1:3 with insertion on.
2. **Ordered choice that takes an inserting alternative first.** The `#missing` pragma states that choice takes
   its first successful alternative, including one that inserts. So `("x" ";" #missing / "x" "y") $$` takes the
   first alternative on `xy`, inserting `;`, and then fails at `$$`.
3. **`#recover` that turns a failure into a success.** In `a #recover(skip=e) / b`, a valid input that needs `b`
   takes the recovery of `a`, because the recovery succeeds and the choice is decided. The recovery guide shows the
   everyday form: with a `skip` that can match `}`, the valid `{ print 1; }` is reported with two errors.

A narrower rule for lookahead regrowth already holds: a lookahead reads an open growth whose result contains no
insertion as it would without insertion. It guards only one of these paths. Ordered choice, repetitions, cuts and
`#recover` keep the others open by design.

## Goals

- **The property.** For every grammar, start rule, entry point, position unit and input: if the strict pass succeeds,
  the parse with recovery on returns the strict pass's value, no recovered errors, no insertions and the strict
  pass's compute units.
- **Invalid inputs keep today's recovery.** If the strict pass fails, the value and the recovered errors are those
  of today's recovery parse. The compute units are the strict pass's plus the recovery pass's.
- **One error for a failed parse.** If both passes fail, the parse returns the strict pass's syntax error. A failed
  parse therefore reports the same error whether recovery is on or off.
- **Linear cost.** The bound of a parse is the sum of two linear bounds, and one compute limit covers both passes.
- Every parse mode and backend: whole-input Node, typed values, recognition, prefix parsing, Documents and streams,
  on the Closure, both bytecode VMs, and generated Go and TypeScript.

## Non-Goals

- Changing how the recovery pass recovers. What it inserts, which alternative it takes and which errors it reports
  stay as specified for `#missing` and `#recover`, including the lookahead regrowth rule.
- Sharing results between the two passes of a batch parse. The recovery pass starts with a fresh memo
  ([Decisions](#decisions), item 5).
- Making the left-recursion analysis with insertion more precise. The strict pass makes this unnecessary for valid
  inputs.

## Design

### Recovery Enabled

A parse has **recovery enabled** when its options give a positive `WithMissingTokens` limit and its grammar uses
`#missing`, or when its grammar uses `#recover`. A parse without recovery enabled runs exactly as today: it is its own
strict pass and has nothing to fall back to.

### The Strict Pass

The strict pass is the evaluation of the parse with these settings:

- insertion off: no literal inserts, and the program uses the rule flags and leaders of the analysis without
  insertion. This is the program that parses without `WithMissingTokens` run today;
- `#recover` inert: when the annotated expression fails, the `#recover` fails with it. Its skip is not evaluated, no
  error is recorded and no error value is built. When the expression matches, the `#recover` counts what it counts
  today when no recovery fires.

All other options apply unchanged: the start rule, the position unit, expectations, the depth and memory limits, the
context, and the compute limit, which the two passes share. Observation (trace and profile) sees the strict pass as a
pass of its own.

The outcomes of the strict pass:

| Strict pass | Parse |
|:--|:--|
| Success | Its outcome: value or `PrefixResult`, no `SyntaxErrors`, its units. The recovery pass does not run |
| Syntax failure | The recovery pass runs. The strict pass's syntax error and units are kept |
| Fatal stop: compute limit, cancellation, input error or limit, depth limit, an action or predicate run-time error | The parse ends with that error, as today. The recovery pass does not run |

### The Recovery Pass

The recovery pass is today's parse with recovery on. It uses the insertion program when insertion is enabled,
`#recover` is active, and it starts with fresh state: a fresh memo, fresh run records, the whole missing-token limit
and an empty list of recovered errors. The compute counter continues from the strict pass. In a batch parse, the
memory of the strict pass is released before the recovery pass starts. Its outcomes:

| Recovery pass | Parse |
|:--|:--|
| Success | Its value and its recovered errors as `SyntaxErrors`, as today |
| Syntax failure | The strict pass's syntax error |
| `MissingTokenLimitError` or another fatal stop | That error, as today |

### Units and Limits

- **Valid input.** The units are those of the strict pass, which are the units of the parse with recovery off.
  The insertion program, the insertion attempts and the recovery bookkeeping cost a valid input nothing.
- **Invalid input.** The units are $U_s + U_r$: the strict pass up to its failure plus the recovery pass. Units stay
  the exact cost of the work done.
- **Compute limit.** One limit covers the sum. A parse stops exactly when the total exceeds the limit, in either pass,
  under the existing check rules. A zero `Compute` resolves to the default budget of the parse, which bounds the sum.
- **Linearity.** Each pass is bounded by the linear bound that its mode has today, so the parse is bounded by their
  sum, at most twice the larger of the two. Under the default limits, a parse that is linear in each mode stays
  linear.
- **Memory.** In a batch parse the peak is the larger of the two passes. Documents and streams are below.
- **Missing-token limit.** The strict pass attempts no insertion. The recovery pass has the whole limit.

### Diagnostics

| Input | Returned |
|:--|:--|
| Valid | No diagnostics |
| Invalid, and the recovery pass succeeds | The value and the recovered errors of the recovery pass, in encounter order, as today |
| Invalid, and the recovery pass fails | The strict pass's syntax error: its position, its expected items and its `@error` labels, in the expectation recording mode of the parse. The expected items of skip expressions, which a failed recovery adds today, are not part of it |

Recognition returns the same diagnostics without a value. A prefix parse returns the zero `PrefixResult` with the
strict pass's error.

### Parse Modes

- **Whole-input Node, typed values and recognition.** The two passes as above. The generated Go typed direct route
  builds typed values in the strict pass and drops them when that pass fails.
- **Prefix parsing.** Both passes are prefix parses, the evaluation without the end-of-input check. A fragment that
  matches strictly is returned unchanged. A fragment that only matches with insertion, such as one missing a final
  `#missing` literal, falls back and inserts at its end, as today.
- **Documents.** A Document keeps two memos with their run records: the **strict memo** and the **recovery memo**.
  Each parse runs the strict pass on the strict memo. Only when that pass fails does it run the recovery pass on
  the recovery memo. The strict memo follows the reuse rules of a parse without insertion, so on valid text a
  Document with insertion enabled reuses the rules that contain `#missing`, which it never reuses today. The
  recovery memo keeps today's rules: no rule that contains `#missing`, and no run that reached a `#missing` literal
  or restored an insertion. Edits invalidate both memos by the same examined-range rule. An interruption in either
  pass clears both, as an interruption clears the memo today. Each parse that completes returns what a parse of its
  text from scratch returns. The first parse of a Document counts at most the from-scratch total, pass by pass.
  The memory of a Document is the sum of its two memos.
- **Streams.** A stream cannot go back before a delivered element. Its strict pass delivers elements as they
  match, so the strict pass determines every delivered element. When the strict pass fails, the recovery pass
  resumes at the **last commit point**: the start of the first element of the `#stream` repetition that the strict
  pass did not deliver, or the start of the input when no element was delivered. Resuming means continuing the
  evaluation of the start rule from that iteration of the repetition, with recovery on. It continues from the
  start rule's frame, environment and recovered state as they stood at that commit. The stream keeps the
  **checkpoint** of that state at each commit, which replaces the one before. The input from the commit point on is
  retained already, since the strict pass reads it from there. The recovery pass then delivers elements as a
  stream does today. The missing-token limit holds for the recovery pass of the whole stream. The compute limit
  holds for both passes, and the default stream budget bounds their sum.
- **Batch parses of a `#stream` start rule** follow the same rule, so a stream still delivers the elements of the
  batch parse of its input. When the start rule of a batch parse has a `#stream` repetition and the strict pass
  fails after matching elements of it, the recovery pass resumes at the start of the first element that did not
  match. The elements before keep their strict values. In every other batch parse, the recovery pass starts at
  the beginning of the input.

### Strict-Only Parses

`WithoutRecovery()` in Go (`pkg/runtime`, re-exported by the engine and by generated Go parsers),
`withoutRecovery: true` in the TypeScript parse options, and `--no-recovery` on the command line select a
**strict-only parse**: the strict pass alone, with no fallback.

- **Recovery off.** It turns off `#recover` and insertion, and it takes precedence over `WithMissingTokens` in any
  order of the options. A negative `WithMissingTokens` is still a configuration error, since options are validated
  as they resolve. A positive one has no effect.
- **Outcome.** The parse returns the strict pass's outcome. On success that is its value and units. On a syntax
  failure it is the strict pass's error and units, with no recovered errors. This is the outcome of a parse with
  recovery enabled when the strict pass succeeds, and its error when both passes fail.
- **Every mode.** It applies to whole-input Node and typed parses, recognition, prefix parsing, streams and Documents.
  - A stream that is strict-only keeps no checkpoints.
  - A Document fixes the option at construction, as it fixes the missing-token limit, and keeps only the strict
    memo.
- **Grammars without recovery.** On a grammar with neither `#recover` nor `#missing`, the option changes nothing.
  Every parser accepts it. A generated Go parser exports `WithoutRecovery` when its grammar has `#recover` or
  `#missing`, as it exports `WithMissingTokens` only for a grammar with `#missing`.
- **Generated Go fast tier.** It serves strict-only parses under its other selection conditions.
- **Command line.** `--no-recovery` applies to `sxir parse`, including `-recognize`.
- **Playground.** The parse request gains a `noRecovery` field and the page a matching toggle.

### Backends

The two passes form one driver, which wraps the existing evaluation at the entry point. The strict pass needs one
new run-time setting, inert `#recover`, which each backend checks where a `#recover` body fails. Every other part
of the strict pass is the parse without insertion that each backend runs today.

| Backend | Change |
|:--|:--|
| Closure (`internal/backend/closure`) | A `#recover` fails with its body when the parse state is strict |
| Engine driver (`internal/runtime/engine`, `internal/runtime/state`) | Runs the strict pass on the program without insertion, then the recovery pass on the insertion program. It already selects between them by `WithMissingTokens`. Adds the units, picks the error, and shares one budget control |
| Bytecode VMs (`internal/runtime/vm`, `pkg/runtime/vm`, lowering in `internal/backend/vmlower`) | The recovery protocol of a `#recover` fails on a strict parse instead of running the skip. The bytecode specification gains the strict flag |
| Generated Go (`internal/backend/codegen/golang`, library `pkg/runtime/libgo`) | The exact tier's entry points run the two passes. The generated parser already carries the plain and the insertion program. The fast tier ([092](092-two-tier-generated-go-parsers.md)) becomes a strict pass: it no longer needs to bail out when a `#recover` body fails, and it may serve parses with `WithMissingTokens`. A bail-out still reruns the whole parse in the exact tier, so the outcome and units are those of the exact tier's two passes |
| Generated TypeScript (`internal/backend/codegen/typescript`) | As generated Go, in its single tier |
| Documents (`internal/runtime/document`) | The strict and the recovery memo, with their run records |
| Streams (engine stream parse, VM, generated Go and TypeScript stream entry points) | The checkpoint at each commit, and resuming the start rule from it with recovery on |

### Proof Obligations

| Proof | Change |
|:--|:--|
| New lemma: strict-first | If the strict pass succeeds, the parse equals the strict parse: value, errors and units. This follows from the driver, given that the strict pass is the parse with recovery off |
| [Left-Recursion Growth](../../../spec/proofs/left-recursion.md) | Unchanged per pass: the strict pass uses the leaders without insertion, the recovery pass those with it |
| [Termination](../../../spec/proofs/termination.md) | A parse is at most two terminating passes. A stream resume starts a pass at a checkpoint |
| [Memoization](../../../spec/proofs/memoization.md) | Each pass has its own memo, and the theorem holds per pass. A Document entry is answered only from the memo of its pass |
| [Linear Cost](../../../spec/proofs/linear-cost.md) | The bound of a parse is the sum of the bounds of its passes. Lemma 16, on recovered errors, applies to the recovery pass |
| [Interruptions](../../../spec/proofs/interruptions.md) | The limit stops when the total of both passes exceeds it |
| [Errors](../../../spec/proofs/errors.md) | The error of a failed parse is the strict pass's, so it does not depend on the recovery settings |
| [Documents](../../../spec/proofs/documents.md), [Document Reparse Cost](../../../spec/proofs/document-reparse.md) | Two memos. The reparse bound, stated without insertion, now covers the strict pass of every Document, insertion enabled or not |
| [Streaming](../../../spec/proofs/streaming.md) | The stream equals the batch parse under the commit-point rule. The memory theorem retains one checkpoint |
| [Typed Direct Route](../../../spec/proofs/typed-direct.md) | The typed values of the strict pass are dropped when it fails |

### Effect on Existing Grammars

- Valid inputs that recovery changed today now parse as without recovery. Those are inputs that took an inserting
  alternative, a `#recover` that fired before a later alternative, or extra leaders. Their result loses its
  recovered errors and insertions, or, in the leader case, succeeds where it failed. The guide example
  `{ print 1; }` parses without errors.
- Valid inputs are faster with recovery enabled: no insertion attempts and no recovery bookkeeping, and the
  generated Go fast tier serves them. Documents with insertion reuse `#missing` rules on valid text.
- Invalid inputs return today's value and recovered errors at the cost of a failed strict pass. When recovery also
  fails, the error is the strict one, which no longer lists the first items of skip expressions.
- A grammar that relied on a recovery firing on valid input loses that behavior. No grammar can rely on it in a way
  the language specifies, since a recovery records an error.

## Implementation Plan

The units below can start in parallel once the spec unit's wording is fixed. The engine unit defines the strict flag
that the VM, Document and stream units read. Each unit lands with its tests. The shared tests are:

- **R1, the three reproductions:** `axw` on the leaders grammar, `xy` on `("x" ";" #missing / "x" "y") $$`, and a
  valid input of `a #recover(skip=e) / b` that needs `b`. Each must give the same outcome as the strict parse.
- **R2, the strict-valid differential:** for each corpus grammar with `#missing` or `#recover`, and its accepted
  inputs, the parse with recovery on equals the strict parse in value, errors and units.
- **R3, the invalid differential:** on rejected inputs, the value and errors equal today's recovery parse. The units
  equal strict plus recovery, and the error is the strict one when both fail.

| Unit | Scope | Tests |
|:--|:--|:--|
| S. Spec and guides | `spec/language/pragmas.md` (`#missing`, `#recover`), `spec/language/parser-expressions.md` (Left Recursion), `spec/runtime/parsing.md` (Results, Prefix Parsing, Syntax Errors, Compute Units, Default Limits), `spec/runtime/documents.md`, `spec/runtime/streaming.md`, `spec/runtime/generated-parsers.md`, `spec/bytecode/README.md`, `docs/guide/recovery.md` | Docs gate |
| E. Engine and Closure | The strict flag in the parse state, the two-pass driver for Node, typed, recognition and prefix entry points, the shared budget, the error choice, and the pass boundary in observation | R1 to R3 on the Closure. Compute-limit stop in each pass. A fatal stop in the strict pass has no fallback |
| V. Bytecode VMs | A strict `#recover` in both VMs and their lowering, plus the bytecode spec text | R1 to R3, VM against Closure |
| G. Generated Go | The exact-tier driver and the library protocol, plus fast-tier selection with `WithMissingTokens` and without the `#recover` bail-out | R1 to R3 against the reference, the fast-tier differential with insertion, and the typed direct route |
| T. Generated TypeScript | The driver in the library and the printer | R1 to R3 in the TypeScript conformance suite |
| D. Documents | The two memos and run records, invalidation, interruption and memory counting | The edit fuzzer with insertion and `#recover` (reparse equals from scratch), reuse of `#missing` rules on valid text, and the first-parse bound |
| M. Streams | The checkpoint at each commit and the resume, on the engine, the VMs and the generated Go and TypeScript stream entry points, plus the batch `#stream` rule | Stream equals batch on inputs that fail after k elements, with insertion and with `#recover`. Delivered elements are strict. The memory bound holds with a checkpoint |
| P. Proofs | The obligations above | Proof review |
| O. Strict-only option | `WithoutRecovery()` in `pkg/runtime` and the engine, the generated Go export, `withoutRecovery` in the TypeScript options, `--no-recovery` in `cmd/sxir`, the `noRecovery` request field and toggle of the playground (`cmd/playground`, `site/`), and the option's spec text in `spec/runtime/parsing.md` and `spec/runtime/generated-parsers.md`. It needs the strict flag of E (and of V, G, T for those backends) | On every backend and mode: a strict-only parse equals the strict pass, on valid inputs (R1, R2) and on invalid ones, where it returns the strict error and units. Precedence over `WithMissingTokens` in both orders. A negative limit is still rejected. CLI and playground round trips |
| C. Corpus and measurement | The alpha-parsers check, and corpus snapshots whose recovered errors change on valid inputs | Valid-input cost with insertion enabled, and the extra cost of invalid inputs |

## Alternatives Considered

### Local Strict-First Schemes

Try each alternative of a choice strictly first, and with recovery only when no alternative succeeds strictly. The
property needs this to hold: if `e` succeeds strictly, the recovering evaluation of `e` equals the strict one. A
repetition `e*` or an optional `e?` always succeeds strictly, so under the scheme it never recovers. For example,
`stmt* $$` with one broken statement fails at `$$` with no recovery. Any repair would need to know that a failure
after the repetition makes the input invalid, and only the whole parse knows that. A `#recover` inside a negative
lookahead also breaks the monotonicity that such schemes rely on. With recovery, `!(x #recover(skip=e))` fails
where it succeeds strictly. No local rule reaches the property, and a scheme that tracks the context would be a
second, global evaluation.

### Leaders-Only Runtime Fix

Grow a leader that insertion adds only after an insertion at the position, and otherwise evaluate it as without
insertion. This removes the first failure only. It adds a run-time distinction that every backend and the
left-recursion and termination proofs must cover, and the second and third failures remain.

### Recovery Parse First, Strict Rerun on Doubt

Run the recovery parse alone and return it when no recovery is on its final path. This is unsound. The leaders case
fails with no insertion made, and a recovery inside a lookahead changes the path and leaves no error.

### Streams Without the Commit-Point Rule

A stream could keep today's single recovery parse, which gives up the property for streams. It could also buffer
the whole input when recovery is enabled, which gives up streaming. The commit-point rule keeps both and keeps
stream and batch equal.

## Decisions

The owner approved the whole-parse fallback on 2026-12-27 and decided:

1. **Error when both passes fail:** the strict pass's error. Rejected: the recovery pass's final error, as today.
2. **Units of an invalid input:** the strict pass plus the recovery pass, under one compute limit. Rejected: the
   recovery pass alone.
3. **Streams:** resume at the last commit point, and batch parses of a `#stream` start rule follow the same rule.
   Rejected: today's semantics for streams, and buffering the whole stream.
4. **Documents:** two memos, strict and recovery. Rejected: one memo shared by the rules that cannot depend on the
   mode, which is left for later.
5. **Batch memo sharing:** none in this change. The recovery pass starts with a fresh memo. Sharing the results of
   rules that reach no `#missing` and no `#recover` is a later optimization with its own record.
6. **Lookahead regrowth:** the existing rule for a lookahead that reads an open growth with an insertion stays
   unchanged in the recovery pass.
7. **A public strict-only option:** exposed in this change, as `WithoutRecovery()`, `withoutRecovery` and
   `--no-recovery` ([Strict-Only Parses](#strict-only-parses)). Without it, a grammar with `#recover` gives no way
   to check validity without paying for recovery on invalid input. Rejected: an internal mode for tests only.
