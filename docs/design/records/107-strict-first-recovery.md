# 107. Strict-First Recovery

- **Status**: Accepted (2026-12-27: the owner approved the whole-parse fallback and decided its questions; the
  remaining choices follow from those decisions and the requirements; see [Decisions](#decisions))
- **Author**: @ornew
- **Date**: 2026-12-27

## Summary

Recovery, meaning [`#missing`](../../../spec/language/pragmas.md#missing) insertion and
[`#recover`](../../../spec/language/pragmas.md#recover), acts only on inputs that the strict pass rejects. An input
that parses with both off parses with recovery on to the same result, with the same diagnostics (none) and the same
compute units.

Every parse with recovery enabled first runs the **strict pass**, the parse with recovery off. If the strict pass
succeeds, its outcome is the outcome of the parse. If it fails with a syntax error, the **recovery pass** runs. The
recovery pass is the parse with recovery that SyntaxIR runs today, from the beginning of the input, or, for a start rule
with `#stream`, from the last commit point. Its result always carries the strict pass's syntax error, so a nil error
means a valid input. The recovery pass answers the calls of rules that cannot depend on the pass from the strict
pass's memo. `WithoutRecovery()` selects the strict pass alone. Local schemes cannot reach the property, because in a
PEG the failure that makes an input invalid is global ([Alternatives Considered](#alternatives-considered)).

## Motivation

Today recovery can change the outcome of a valid input in three ways:

1. **Leaders added by insertion.** Left recursion is analyzed twice, once with insertion and once without. With
   insertion, a literal that may be inserted counts as one that may consume nothing, so the analysis can add leaders.
   With `rule a = s "x" / a "w" / "a"` and `@start rule s = &"(" "(" #missing s / a`, the guarded literal is never
   reached on `axw`, yet `s` becomes a second leader. Growing two nested leaders gives another result: `axw` parses
   with insertion off and fails at 1:3 with insertion on. Calls in a `skip` count as left calls in the same way:
   with `@start rule s = "(" #recover(skip=s "z") / a`, the same `a`, and input `axw`, the analysis makes `s` a
   leader, although the grammar without the pragma accepts `axw` with `a` as the only leader.
2. **Ordered choice that takes an inserting alternative first.** The `#missing` pragma states that choice takes
   its first successful alternative, including one that inserts. So `("x" ";" #missing / "x" "y") $$` takes the
   first alternative on `xy`, inserting `;`, and then fails at `$$`.
3. **`#recover` that turns a failure into a success.** In `a #recover(skip=e) / b`, a valid input that needs `b`
   takes the recovery of `a`, because the recovery succeeds and the choice is decided. The recovery guide shows the
   everyday form: with a `skip` that can match `}`, the valid `{ print 1; }` is reported with two errors. A
   recovery inside a lookahead keeps no error, so it can also change a valid input silently: with
   `rule s = !("a" #recover(skip="b")) "b" $$`, the valid input `b` fails.

The left-recursion work on insertion adds a rule for a lookahead that reads an open growth: it reads a growth whose
result contains no insertion as it would without insertion. That rule closes one path for insertion. Ordered choice,
repetitions, cuts and `#recover` keep the other paths open by design.

## Goals

- **The property.** For every grammar, start rule, entry point, position unit and input, a parse with recovery on
  whose strict pass succeeds returns what the parse with recovery off returns. That covers the value, no recovered
  errors, no insertions and the same compute units, under the same explicit or default limits.
- **Invalid inputs keep today's recovery.** When the strict pass fails with a syntax error and the recovery pass
  completes, the value and the recovered errors are those of today's parse with recovery, plus the strict pass's error.
  For a start rule with `#stream`, the recovery pass starts at the last commit point
  ([Start Rules with `#stream`](#start-rules-with-stream)).
- **Invalid means not nil.** A parse whose strict pass fails never returns a value with a nil error.
- **One error for a failed parse.** When the recovery pass fails with a syntax error or stops at the missing-token
  limit, the parse returns the strict pass's syntax error, the error that the parse with recovery off returns. A
  stop at a limit of the caller (compute, memory, depth), a cancellation, an input error and an action or predicate
  run-time error are returned as they are, from whichever pass they occur in.
- **Linear cost.** A parse costs at most two full evaluations, plus, in generated Go, a fast-tier prefix that a
  bail-out abandons ([Backends](#backends)). A parse that is linear with recovery on and with recovery off stays
  linear.
- Every parse mode and backend: whole-input Node, typed values, recognition, prefix parsing, reader input, Documents
  and streams, on the Closure, both bytecode VMs, and generated Go and TypeScript.

## Non-Goals

- Changing how the recovery pass recovers. What it inserts, which alternative it takes and which errors it records
  stay as specified for `#missing` and `#recover`, including the lookahead regrowth rule.
- Making the left-recursion analysis with insertion more precise. The strict pass makes this unnecessary for valid
  inputs.

## Design

### Recovery Enabled

The parse of a rule `s` (the start rule, or the rule of a prefix parse) has **recovery enabled** when its strict and
recovery programs can differ on `s`. That holds when `s` reaches a **fallible `#recover`**, one that is not sure (below),
or when it reaches a `#missing` literal and the parse has a positive missing-token limit, and the parse is not strict-only. Here `s` reaches what its
body holds and what the rules it calls hold, transitively, calls in a `skip` included. A parse without recovery
enabled runs exactly as today: it is its own strict pass and has nothing to fall back to. Sites that `s` cannot reach
do not enable recovery, since a recovery pass could recover nothing there and would only double the cost of an
invalid input.

A `#recover` is **sure** when the recovery analysis proves that its annotated expression always succeeds. That is
the analysis with skip calls, the one the recovery pass uses. A sure `#recover` never evaluates its skip, so both
passes evaluate it alike. A sure `#recover` adds the left calls, nullability and first terminals of its body and
not those of its skip, so the two programs agree on it. Sureness comes from the recovery analysis, not from the
strict one. A cycle of left calls that only skips create can make a body fail in the recovery pass alone, where the
strict analysis would prove it sure. Only fallible `#recover`s count below.

The compiler records, for each rule, two exact reachability bits: whether it reaches a fallible `#recover`, and
whether it reaches a `#missing` literal (the `Missing` rule flag of the bytecode). Sureness depends on the insertion
mode, since an insertable literal can make a body nullable or let it succeed, and the recovery programs with and
without insertion are separate compiles. So each recovery program computes the first bit by its own analysis. Recovery enabled and pass
independence follow the program that the parse actually uses: a parse with a zero insertion limit uses the bits of
the program without insertion. The program, the bytecode module and the generated code carry the bits. Every runtime
decides recovery enabled from them, never by inspecting the code.
[Pass independence](#reading-the-strict-memo) is derived from them and is not stored.

### The Strict Pass

The strict pass evaluates the grammar $G^s$, in which every `#recover` keeps its place and is inert, its skip
replaced by `_|_`, with insertion off:

- **The strict program.** Its analyses are those of the grammar without the `skip` expressions and without
  insertion: nullability, left calls, cycles, leaders and twins. A call in a `skip` is no left call for it. For a
  grammar without `#recover`, this is the program that a parse without `WithMissingTokens` runs today.
  - **Memoization.** The strict program keeps its own leaders, cycles and twins, and takes the memo facts of the
    grammar with recovery: it decides memoization from that grammar's call sites, the call sites in skips included,
    and memoizes at least every rule that the recovery program memoizes. The leaders of the grammar with recovery
    would not do: a leader that only a skip creates makes the strict pass reject `axw` on the leader grammars. A rule that
    the grammar memoizes only because a skip also calls it stays memoized in the strict pass. Without this, $G^s$
    can be classified worse than the grammar: a rule memoized for its second call site in a skip loses its memo,
    and a linear grammar becomes quadratic on valid input. Memoization changes no outcome (the Memoization
    theorem), so the strict pass still gives the values and errors of $G^s$.
  - **A separate module.** In a compiled file the strict program is a module of its own, as the insertion program
    is, present only when its rule flags differ from those of the program without insertion. One module cannot carry
    both flag sets, because the Flow code depends on the leader flags. The container version goes from 10 to 11.
  - **Rule IDs.** Rule IDs can differ between the strict and the recovery program, since twins are numbered after
    the list of rules. Each rule of the recovery program records its **strict ID**, the ID of the same rule in the
    strict program (same name, same value-free form), or −1 when it has none.
- **Inert `#recover`.** A `#recover` keeps its place in the value: the annotated expression's value is one element of
  the sequence around it, as with recovery (`#recover`'s value rules in pragmas.md). When the expression fails, the
  `#recover` fails with it, counts the units of its expression and no unit of its own, and evaluates no skip. It
  records no error and builds no error value. When the expression matches, the `#recover` counts what it counts today
  when no recovery fires.
- **Insertion off.** No literal inserts and no insertion is attempted.

All other options apply unchanged, and the strict pass checks the compute limit at its end, as a parse with recovery
off does. The outcomes of the strict pass:

| Strict pass | Parse |
|:--|:--|
| Success | Its outcome: value, typed value or `PrefixResult`, no `SyntaxErrors`, its units. The recovery pass does not run |
| Syntax failure | It builds its syntax error and charges it, as a failed parse does. The recovery pass runs |
| Fatal stop: compute or memory limit, cancellation, input error or limit, depth limit, action or predicate run-time error | That error, as the parse with recovery off returns it. The recovery pass does not run |

The strict pass is linear wherever $G^s$, with the memo set of the grammar with recovery, is classified linear.
Where no left call in a skip lies on a cycle (condition (L) of the strict-first cost proof), that is exactly the
program of $G^k$, in which each skip `s` is replaced by `_|_ s`: its skips fail first and keep their call sites.
Where (L) fails, the strict program can memoize further rules. With its own memo set, $G^s$ can be classified worse, as the memoization rule above states. Two cases:

- **No left call in a skip lies on a cycle.** Then the strict pass is Linear whenever the grammar with recovery is
  (Lemma 4 of the strict-first cost proof).
- **Otherwise.** The classifier classifies the strict program on its own. A start rule with recovery is then
  Linear only when both programs are, and its derived budget is the larger of the two.

So the analysis never claims a bound that the strict pass lacks, provided the Linear Cost theorem holds of a
program that memoizes further rules on no cycle. That is assumption (M) of the cost proof, an open obligation where
(L) fails ([Proof Obligations](#proof-obligations)). Whether the second case can ever be worse than the grammar
with recovery also stays open, and that question costs nothing in soundness.

### The Recovery Pass

The recovery pass is today's parse with recovery on: the program with insertion when insertion is enabled (the
program without insertion otherwise), with today's analyses, active `#recover` and the whole missing-token limit. It
starts with an empty list of recovered errors, no insertions, no attempts and its own memo, the recovery memo.
The compute counter continues from the strict pass. Its outcomes:

| Recovery pass | Parse |
|:--|:--|
| Success | Its value, with `SyntaxErrors`: the strict pass's error, then the recovered errors in encounter order. The strict pass's error always leads, for predictability: it is the input's error under the grammar without recovery, and it always comes first. The first later recovered error equal to it is dropped, and only that one, so the strict pass's error is not listed twice and no other diagnostic is lost. In `[[` with two insertions of the same `]` at its end, one of the two insertion errors remains. Two errors are equal when they have the same position and the same `Messages`, and, when neither has `Messages`, the same full `Expected` list, not only its rendered part. So two errors at one position under the same `@error` label are equal even when their `Expected` lists differ; otherwise the user would see the same line twice. Dropping keeps what is reported: the message of the error that remains is the same. A dropped labelled error loses its own hidden `Expected` list, which its message does not show; the strict pass's error keeps its own |
| Syntax failure | The strict pass's syntax error. The recovery pass builds no final error of its own and charges none |
| Stop at the missing-token limit | The strict pass's syntax error: the limit bounds recovery, not the parse |
| Compute or memory limit, cancellation, input error, depth limit, action or predicate run-time error | That error |

### Reading the Strict Memo

A rule is **pass-independent** in a parse when it reaches no fallible `#recover` and, if the parse has insertion
enabled, no `#missing`. Every other rule is pass-dependent. Without insertion a `#missing` literal is a plain literal in
both passes, so a rule that reaches one is pass-independent then.

A strict entry of a pass-independent rule is the recovery pass's own answer (steps 1 to 5 below). Answering from it
changes no result. It can change the units of later calls, because an evaluation leaves more than its result: the
entries of the calls inside it, the calls that the deferral of first results counts, and the records of its
repetitions. So what a recovery pass takes from the strict memo depends on the kind of parse.

**Batch parses and streams: adoption.** The recovery pass keeps its memo, its counts of first calls and the records of
its repetitions exactly as a recovery pass that reads no strict entry keeps them. It takes a strict entry only where
the evaluation that the entry replaces would change none of them. A rule is **adoptable** in a pass when all of the
following hold. The test is static, per program and insertion mode, and it is the same on every backend, since the
units depend on it.

- It is pass-independent, its strict ID is not −1, and the recovery pass memoizes it.
- It is **quiet**: the following holds of its body and of the bodies that it reaches through calls of rules that the
  recovery pass does not memoize. Every expression of those bodies counts, in lookaheads and in the skips of
  `#recover`s too, also where the skip is never evaluated. They hold no call of a rule that the recovery
  pass memoizes, a call of a value-free twin counting as a call of its rule. In a recovery pass without insertion,
  which keeps records of skip runs, run sites and scan sites, they hold no repetition either (`*`, `+`, `#repeat`; an
  option is none).
- If the recovery analysis has a left-recursion cycle anywhere in the grammar, also among rules that the start rule
  does not reach, the rule is also quiet in the strict program,
  with no repetition. The value of its strict entry then shares no object with another value, as the value of an
  evaluation shares none. The comparison of growing results, which has a cap, can tell the difference.

The rules are:

- **Lookup.** A call in the recovery pass looks up the recovery memo. Let that lookup find no entry of the call's key,
  not even one that does not answer the call, and let the pass be about to evaluate the call and store its result. If
  the rule is adoptable and the strict memo holds, under the rule's strict ID, an entry of the key that answers the
  call, the call **adopts** the entry: it stores in the recovery memo the entry that its evaluation would store, with
  the result of the strict entry and the lookahead state of the call, and returns that result. In every other case the
  call does what the pass that reads no strict entry does.
- **Deferred calls.** The recovery pass of an ordinary parse counts its calls and defers its first results as a pass
  that reads no strict entry does. A deferred call of an adoptable rule returns the result of a strict entry that
  answers it, and stores nothing, when the recovery analysis has no left-recursion cycle anywhere or the result of the
  call holds no value: the call is of a twin, or the parse is a recognition and the rule builds no value there. Both are
  known at compile time. Every other deferred call evaluates its body. A stream defers nothing.
- **Skipped alternatives.** A skip by the next character does at each call on its way what the evaluation would do. At
  a call that would adopt, it counts the call, stores the adopted entry and ends there with the expectations of the
  entry. At a deferred call that a strict entry would answer, it counts the call, stores nothing and ends there with
  the expectations of the entry. A parser that cannot do so evaluates the alternative.

**Documents: answers without a store.** The recovery pass of a Document looks up the recovery memo. When that lookup
finds no entry of the key and the rule is pass-independent with a strict ID, it looks up the strict memo and answers
the call from the entry that it finds there, if the entry answers the call. It stores nothing for such a call. When the
recovery memo has an entry of the key that does not answer the call, the pass evaluates the call, as any parse does.
This applies to every pass-independent rule, not only to the adoptable ones: a Document memoizes every rule that a
pass-independent rule reaches, so its quiet rules would be only those that call nothing and repeat nothing, and an edit
that makes a valid text invalid would evaluate the whole text.

In a Document, a skip by the next character that ends at a call that a strict entry answers stores nothing for that
call. One stored value read at one distance is one value in a pass, whichever entry it is read from: the comparison of
growing results takes two reads of it as one value. One value for each entry would not be enough, since the entries of
`p` and `q` hold the same value with `p = q`. A backend that copies values keeps a table from the stored value and the
distance to the copy until the pass ends. The table and the copies count toward `Memory` on that backend, as its
representation does, and count no unit, so the units stay equal on every backend.

**Both.**

- **Store.** The recovery pass stores every result it computes in the recovery memo, pass-independent ones included,
  under the memo policy of its program. It never stores in the strict memo. Otherwise a pass-independent call that
  the strict pass never stored, because the strict pass never made it at that key, could be evaluated at every call
  of the recovery pass, which breaks the linear bound.
- **A read changes nothing.** A read of the strict memo by a recovery pass does not count as finding the entry, and it
  applies no edit to the entry in place.
  - In a batch parse and a stream, the read finds the entry of the key as any lookup does, however many entries the
    position has. It may use an index, within the work of any lookup. So the units do not depend on the order in which
    a backend keeps the entries.
  - In a Document, the read applies the pending edits to a copy, again at each read, and leaves the entry, its
    positions and its lag as they are. It compares at most the first 32 entries that do not lag, uses no index and then
    misses. An entry that an edit dropped counts among the 32 while it stays in the chain, as in the lookup of a rule
    that only a Document memoizes. The read may unlink the lagging entries that it passes, which no lookup finds. So
    the lag of a strict entry counts from the strict pass that stored it or last found it, and the strict pass of a
    later parse finds what the strict pass of a Document with recovery off finds. The one exception is a `#stream`
    start rule, whose start call the strict pass evaluates where its entry is a failure ([Documents](#documents)).
- **Contexts.** No entry that is kept for a context of open growths passes from one pass to the other.

The answer is the one that evaluating the call in the recovery pass gives. Let `r` be pass-independent, called at the
same position, with the same minimum and the same variable values:

1. **The same expressions.** The expressions that `r` reaches contain no fallible `#recover` and, with insertion on, no
   `#missing` literal. Every rule that `r` calls is pass-independent too.
2. **The same analyses.** The strict analyses differ from the recovery analyses only by the left calls and
   nullability through the `skip` calls of fallible `#recover`s and through insertable literals, and `r` reaches
   neither. Restricted to the rules that
   `r` reaches, the call graph and nullability agree, so the cycles, the leaders and the left-recursion flags of
   those rules agree. Their memo flags can differ, since the strict program memoizes at least what the recovery
   program memoizes, and no answer depends on them.
3. **The same contexts.** A result of `r` that reads an open growth, or observes a lookahead that read one, reads
   only a leader that `r` reaches, whose growth is the same in both passes. Results kept for a context are not
   shared in any case.
4. **No recovery state.** `r` has no insertion site, so its evaluation attempts nothing, inserts nothing and has no
   activation. It records no recovered errors, and disabling insertion inside a lookahead changes nothing in it.
5. So `r`'s outcome, end, value, expectations and examined range are the same function of the input in both
   passes. By the Memoization theorem, answering from the strict entry gives what evaluating `r` gives.

An adoption, a deferred answer and an answer without a store count the units of a call that the memo answers.

- **A batch parse and a stream.** By the [adoption theorem](../../../spec/proofs/strict-first.md#theorem-11-adoption),
  the recovery pass counts what the same pass that reads no strict entry counts, less exactly the units of the
  evaluations that the strict memo replaces, and it leaves the same memo and records. In a batch parse the pass that
  reads no strict entry is today's parse with recovery. The statement holds where no limit (`Compute`, `Memory`, nesting),
  cancellation or reader error ends either pass, and nothing is released under `Memory`.
- **A Document.** The recovery pass counts the events that it performs. It is to keep the linear bound, which is not
  proved, and it has no comparison: it can count
  more than a pass that reads no strict entry, and more than the recovery pass of a parse of its text from scratch,
  because an answer hides the entries and records that the evaluation would have left. The pass stores the result of
  each memoized rule that it evaluates, which is what the bound of a Document parse rests on.

When the recovery pass starts, a batch parse releases every strict entry but those of adoptable rules, which are the
only ones that it can read. So the peak memory of a batch parse is the larger of two amounts:
- the peak of the strict pass;
- during the recovery pass, the strict entries of adoptable rules, with the whole storage that their values keep
  alive, plus the recovery memo, plus the recovery pass's working state. A `#stream` start rule adds what the
  [resume](#start-rules-with-stream) keeps, and the storage of its values counts once with that of the entries.

### Units and Limits

- **Valid input.** The units are those of the strict pass, the units of the parse with recovery off. The insertion
  program, the insertion attempts and the recovery bookkeeping cost a valid input nothing.
- **Invalid input.** The units are $U_s + U_r$: the strict pass, with its failed-parse error, plus the recovery pass,
  with its answers from the strict memo. They remain the exact cost of the work done.
- **Explicit compute limit.** One limit covers the sum. A parse stops when the total exceeds it, in either pass,
  under the existing check rules. The strict pass meets the same limit at the same checks as the parse with recovery
  off, so the property holds under it.
- **Default compute limit.** The default applies per pass. Each pass stops when its own units exceed the default of a
  parse of its mode: the strict pass against the default of the parse with recovery off, the recovery pass against the
  default of today's parse with recovery. For example, each pass has `max(2^20, 1024 * n)` while both are the general
  default, and `max(2^20, 1024 * d)` for a stream. A parse whose strict pass spends a tenth of its default and whose
  recovery pass spends more than its own default stops in the recovery pass, and its `LimitError` reports the default
  and the units of that pass, not the sum. A derived default of a Linear grammar
  ([079](079-derived-compute-budget.md)) applies to the strict pass of an insertion parse too, which is now classified
  as the grammar without insertion. The recovery pass of an insertion parse keeps the general default.
- **Linearity.** The bound of a parse is the bound of its strict pass plus that of its recovery pass, at most two
  evaluations of the input.
- **Units under memory pressure.** When a parse releases cached entries under `Memory`, kept strict entries of a
  reader parse or a Document's recovery memo, the recovery pass evaluates the released calls again. Its units can then
  exceed those of the same parse without the release. They count against an explicit `Compute` limit and against the
  default budget of the recovery pass, so the parse can return a compute `LimitError` where a parse without memory
  pressure would not. Otherwise its result is unchanged. The size of the default budget does not depend on the
  release. The strict pass reads none of these caches, so the units of a valid input do not change. The claims about
  the units of the recovery pass, and of an invalid input, hold for parses that release nothing under `Memory`, as the
  equality of a stream with the batch parse does.
- **Missing-token limit.** The strict pass attempts no insertion. The recovery pass has the whole limit, and a stop
  at it returns the strict pass's error, so `MissingTokenLimitError` leaves the public API.

### Diagnostics

| Input | Returned |
|:--|:--|
| Valid | No diagnostics |
| Invalid, and the recovery pass succeeds | The value, and `SyntaxErrors` led by the strict pass's error ([The Recovery Pass](#the-recovery-pass)). This holds also when every recovery was inside a lookahead or an Operators Rule `skip`, which keep no error |
| Invalid, and the recovery pass fails or stops at the missing-token limit | The strict pass's syntax error: its position, the farthest failure of the strict pass, with the expected items and `@error` labels of the parse's recording mode |
| Invalid, after the parse gave up its recovery for `Memory` | A memory `LimitError` with `Pass` `recovery` ([Memory Stops](#memory-stops)) |

Recognition returns the same diagnostics without a value. A prefix parse returns a `PrefixResult` with `SyntaxErrors`
or the zero `PrefixResult` with the strict pass's error. The outcome classes of `sxir test` stay accepted (nil error),
recovered (value and errors) and rejected (error alone), and each invalid input is recovered or rejected.

### Start Rules with `#stream`

A stream cannot go back before a delivered element, so the recovery pass of a start rule with a `#stream`
repetition resumes at the last commit point. The rule is the same in every parse of such a start rule, whatever the
entry point, so a stream still delivers the elements of the batch parse of its input:

- **Scope.** The start rule of the parse at call depth 1, as for streaming, in `Parse`, typed parses, `Recognize`,
  `ParsePrefix`, reader input, Documents, `ParseStream` and `Iterate`, on every backend. A rule with `#stream`
  called below depth 1 has an ordinary repetition, and the parse falls back from the beginning of the input.
- **Commit points.** A commit point is the end of each element of the `#stream` repetition that the strict pass
  matched: in a stream, the point where the element is delivered.
- **Checkpoint.** At each commit point the strict pass replaces its checkpoint with the state at that point:
  - the position, with its line and column;
  - the start rule's captures and variables;
  - the cut state and the `@error` label in effect at the repetition;
  - the iteration count;
  - an empty insertion path, zero attempts and an empty list of recovered errors.

  A checkpoint has a size bounded by the start rule's frame, a grammar constant, and charges no units. So the
  strict pass of a `#stream` start rule counts what the parse with recovery off counts, and the property holds.
- **Resume.** When the strict pass fails after the first commit point, the recovery pass continues the start rule
  from the checkpoint with recovery on. If the repetition can take another element, it continues with the next
  iteration. If the repetition ended at the checkpoint, at the maximum of `#repeat(n,m)` or after an empty element,
  it ends as in any parse: below its minimum it fails, and the recovery pass with it; otherwise the pass continues
  with the suffix after the repetition. When no element matched, the recovery pass starts at the
  beginning of the input. The resumed pass continues the call of the start rule that the strict pass counted: it
  counts neither that call nor its key again, and neither looks up nor stores its result, in a Document too.
- **Values.** In a batch parse, the elements before the checkpoint keep their strict values, and their typed values
  in a typed parse. The recovery pass appends to the same list. In a stream those elements are already delivered,
  typed values included, as on the stream path today.
- **Memo.** A stream adopts the strict entries of adoptable rules as a batch parse does, at or after the commit
  point. It stores every result, so it has no deferred call, and a commit drops an adopted entry as it drops any entry
  of the recovery memo. The strict entries of every other rule are released when the recovery pass starts. Entries
  before the commit point are unreachable and released, as a stream releases them at a commit.
- **Memory.** A batch parse of such a rule also holds the strict element values and the checkpoint through the
  recovery pass, until the parse ends. A stream holds only the checkpoint beyond today's window. The checkpoint counts
  against `Memory` from the commit that takes it, as [Memory Stops](#memory-stops) states: its record and its lists,
  not the element values, which the strict pass counts with recovery off too. In the recovery pass the strict values
  count once, whether the checkpoint, a kept strict entry or both hold them. They count as the whole storage that a
  value keeps alive, since that storage cannot be returned.
- **Diagnostics.** A stream reports the strict pass's error, to its diagnostic callback and in its retained errors, before
  the first element of the recovery pass is delivered. When the recovery pass delivers no element, it reports the
  strict pass's error at the end, before the result. It then drops the first later recovered error equal to the strict
  pass's error, as a batch parse does.
- **A failed recovery pass.** When the recovery pass of a stream fails or stops at the missing-token limit, the
  strict pass's error, already delivered as a diagnostic, is also the final error. Elements and diagnostics already
  delivered cannot be taken back, so this follows from streaming, as for every delivered recovery today.
- **Limits.** The missing-token limit holds for the recovery pass of the whole stream. The compute limit holds for
  both passes, with the default per pass as above.

### Reader Input

The recovery pass reads the input again from the beginning, or from the last commit point of a `#stream` start rule.
From that resume point until the strict pass ends, a reader parse with recovery enabled keeps what the recovery
pass needs, and all of it counts against `Memory`:
- **The input.** A source without a size keeps its input from the resume point. A source with a size (an
  `io.ReaderAt`) keeps none: the recovery pass reads it again from the source. The caller's contract is that such a
  source yields the same bytes for the whole parse. A read error in the recovery pass returns the reader's
  own error, as any reader error is returned, and a short read returns an error that wraps `io.ErrUnexpectedEOF`.
  Neither names a pass: only a `LimitError` does.
- **The strict entries of adoptable rules** from the resume point, which the recovery pass can adopt
  ([Reading the Strict Memo](#reading-the-strict-memo)). A source with a size counts only these.

A reader parse without recovery enabled keeps today's window. The commit sites of a reader parse do not serve as
resume points: the recovery pass of a reader parse must give what the parse of the same input as a string gives. For a source
with a size, that equality holds under its contract.

### Memory Stops

`Memory` stays a hard bound in every parse. What is kept only for a possible recovery pass counts against it
while the strict pass runs: the input that a reader parse from a source without a size retains beyond today's
window, the strict entries that a reader parse keeps for its recovery pass ([Reader Input](#reader-input)), and the
checkpoint of a `#stream` start rule. The release below applies to the retained input and the checkpoint. A source
with a size keeps no input, so it never releases input. The kept strict entries are a cache, as a Document's
recovery memo is: a parse releases them before the retained input, and recovery stays on without them. When the count is
still above `Memory` without them, the parse releases the retained input and the checkpoint together, since the recovery
pass needs both, and continues strict-only: recovery is off for the rest of the parse, and nothing more is kept for it.
The release returns its count, as a stream's delivered elements do. This is an exception to the rule of the Memory Limit
that storage taken into use stays counted, and the spec states it there. A later syntax failure returns a memory
`LimitError` whose `Pass` is `recovery`, not the strict pass's error. Its `Used` is the count just before that release, the
least that `Memory` would have had to be at that point for recovery to go on. Its `Requested` is the rise of the count
from the previous check to the one that released, taken before any release. A stop inside the recovery pass is an
ordinary memory stop with `Requested` 0, since that pass releases nothing to stay within `Memory`. The memory limit
stopped the recovery pass from running, and memory stops are returned as they are, so the caller sees that more memory
would let recovery run. The strict pass itself is unaffected. It holds what the parse with recovery off holds and stops
for memory exactly where that parse stops, so recovery changes no valid input's outcome under a finite `Memory`.
Recovery gives way, not the bound. A Document that releases its recovery memo under `Memory` keeps recovery on
([Documents](#documents)): that memo is a cache. Only the release of input retained from a source without a size, or of
a stream checkpoint, turns recovery off and leads to this memory stop.

### Documents

A Document keeps two memos with their run records: the **strict memo** and the **recovery memo**.

- **Passes.** Each `Parse` and `Snapshot` runs the strict pass on the strict memo, which is the only memo it reads,
  and the recovery pass on the recovery memo only when the strict pass fails. The recovery pass reads its own memo
  first and then, without changing them, the strict entries of pass-independent rules, and stores what it computes in
  the recovery memo ([Reading the Strict Memo](#reading-the-strict-memo)).
- **A `#stream` start rule.** When the start rule has `#stream`, the strict pass answers the depth-1 start call
  from the strict memo only when the entry is a success that reaches the end the parse needs, the end of the input
  for a whole-input parse, since then no recovery pass runs. Otherwise, when the entry is a failure, ends short of
  that end or is missing, it evaluates the call, so that the recovery pass has a checkpoint to resume from. Inside
  that evaluation, calls are answered as usual. A reparse of valid text costs what it costs today.
- **Reuse rules.** The strict memo follows the reuse rules of a parse without insertion. A Document with insertion
  enabled therefore reuses, on valid text, the rules that reach `#missing`, which it never reuses today. The
  recovery memo keeps today's rules for insertion: no rule that reaches `#missing`, and no run that reached a
  `#missing` literal or restored an insertion. So across parses the recovery memo keeps no rule that reaches
  `#missing`, while the strict memo keeps them.
- **Edits and interruption.** Edits invalidate both memos by the same examined-range rule. An interruption in either
  pass clears both memos, as an interruption clears the memo today. The memory stop of a parse that released its
  checkpoint does so too: a memo kept there would count in the next parse from its start.
- **Drops of the memos.** Whatever drops the strict memo drops the recovery memo with it: a reset, a batch, an edit
  that finds the log full, an interruption, and the memory limit where the strict memo alone passes it. A pass that
  starts without entries of its own builds its values in shared storage. If the recovery memo stayed over such strict
  passes, its entries could keep the storage of each of them. The other direction gathers nothing, since no strict entry
  refers to a value of a recovery pass: the recovery memo may go alone, with its own runs, and the strict memo, its runs
  and the edit log stay.
- **A stop at the insertion limit.** A recovery pass that stops at the missing-token limit clears the recovery memo
  and keeps the strict memo, and the parse returns the strict pass's error. The recovery memo can hold entries of an
  unfinished evaluation, such as a growth in progress, so it is not kept. The strict pass completed, so its memo is
  sound and stays. The stop is no new error. Observation shows that a recovery pass ran and ended without a limit
  error: trace events with the pass `recovery`, the `RecoveryUnits` of the compute report, and no `LimitError`. As
  for a batch parse, the result itself does not tell the stop from a failed recovery pass.
- **Results.** Each parse that completes returns what a parse of its text from scratch returns.
- **Units.** The strict pass of a first parse counts at most the strict pass of a parse of its text from scratch. The
  recovery pass has no such comparison, in a first parse or a later one. It is to keep the bound of a Document parse,
  which is not proved.
- **From valid to invalid text.** An edit that makes a valid text invalid costs:
  - the strict reparse, within today's reparse bound;
  - one evaluation of each pass-dependent call of the recovery pass that the recovery memo does not answer;
  - one evaluation of each pass-independent call that neither memo answers.

  While the strict entries are found, the pass-independent bodies, expressions and tokens, are answered from the
  strict memo. For `program = stmt*` with `stmt = (let / assign) #recover(skip=...)`, that is a constant per
  statement, not a parse of the whole text. This holds only for strict entries that a strict pass stored or found
  within the last 128 edits; an entry that lags further is absent. In this example a strict pass over valid text
  resumes the run of `stmt*` across the edit. That looks up no entry of the statements it keeps, so it does not count
  as finding them. After 129 edits with a parse each, the entries of the untouched statements lag, and the edit that
  makes the text invalid costs an evaluation of the whole text.

  Later edits while the text stays invalid reuse both memos, under the same limit of 128 edits.
- **From invalid to valid text.** The strict pass of the valid text reads only the strict memo. The strict passes of
  the invalid text ended at its first error, so they stored nothing behind the farthest position that they examined.
  The parse evaluates every call behind it that no entry of an earlier strict pass answers, one stored or found within
  the last 128 edits. A Document of 1,000 lines that was first parsed with an error in line 500 evaluates all the lines
  from the error on when an edit corrects it, although the recovery memo holds their pass-independent results: about
  1,000 rule bodies for two rules a line. A Document with recovery off does the same, and the units of a valid text are
  those of a Document with recovery off. The cost stays within the reparse bound of the strict pass.
- **Stats.** `ParseStats` are reported per pass, strict and recovery, and as their total, under the pass names of
  [Observation](#observation). `CacheStats` are reported per memo, strict and recovery.
- **Memory.** The Document's memory is what its two memos hold, with storage that both share counted once. Where runs
  share list nodes, the holders of a node are the run records of both memos, the runs that the pass in progress took
  out of them, and the checkpoint, so a release subtracts only what no other holder has. Under a finite `Memory`,
  during the strict pass, the Document releases the recovery memo, which comes from earlier parses, as a whole before
  it reports a memory stop. Before a parse whose retained bytes alone exceed `Memory`, it drops the recovery memo
  first and the strict memo only if that alone still exceeds it. The recovery pass releases none of its entries:
  passing `Memory` there is a memory stop of the recovery pass. Those entries are a cache that no strict pass reads,
  so a Document stops on valid text only where a Document with recovery off stops. The exception is a parse after an
  interruption of a recovery pass, or after the stop of a parse that had released its checkpoint: both memos were
  cleared, and a Document with recovery off, which had no such stop, still has its memo. Recovery stays on after the
  release: the recovery pass runs correctly without the released entries, evaluating their calls again or answering
  them from the strict memo where it finds an entry.
- **Options.** The strict-only option is fixed at construction, as the missing-token limit is. Each option is
  compared as it resolves, independently of precedence. A call that passes a `WithoutRecovery` or a
  `WithMissingTokens` that resolves to a value other than the construction's is the existing error for an option
  that changes a fixed setting.

### Strict-Only Parses

`WithoutRecovery()` in Go (in `pkg/runtime`, re-exported by the engine and by every generated Go parser),
`withoutRecovery: true` in the TypeScript parse options, `-no-recovery` on the command line and `noRecovery` in the
playground select a **strict-only parse**: the strict pass alone, with no fallback.

- **Recovery off.** It turns off `#recover` and insertion, and takes precedence over `WithMissingTokens` in any order
  of the options. That is an exception to the rule that the last value wins, and pragmas.md states it where it
  states that rule. A negative `WithMissingTokens` is still a configuration error, since options are validated as
  they resolve. A positive one has no effect.
- **Outcome.** The strict pass's outcome, with its units. On a syntax failure that is its error, with no recovered
  errors.
- **Every mode.** It applies in every parse mode. A strict-only stream keeps no checkpoint and does not resume. A
  strict-only Document keeps only the strict memo.
- **Every parser.** Every parser accepts it, every generated Go parser exports it, and on a grammar without
  recovery it changes nothing. Pinning it keeps the guarantee of a strict answer when the grammar later gains
  recovery.
- **Command line.** `-missing-tokens N` and `-no-recovery` apply to every command that parses: `parse`, `debug`,
  `trace`, `profile`, `explain`, `test`, `editfuzz` and `lsp`. Each surface thus offers all three modes: strict-only, insertion
  and `#recover`.
- **Playground.** The parse request gains `missingTokens` and `noRecovery`, the page gains a control for each, and
  the playground guide describes them. Under strict-only, `Recovered` is always false and a strict failure has
  `Matched` false.

### Observation

A trace, a profile and the report of a stop name the pass that each event belongs to:

- `TraceEvent` gains `Pass`, `strict` or `recovery`. The start rule's call appears once per pass, and
  `TraceEvent.Recovered()` reads the recovered errors of the recovery pass.
- A profile splits its rows by pass beside its totals.
- **The compute report.** It shows the cost of each pass. `WithComputeReport` takes a `*ComputeReport`, a struct in
  `pkg/runtime` named after the option and its field `ParseOptions.ComputeReport`, as `ParseStats` and `CacheStats`
  are named after what they report. It has three fields:
  - `Units`, the total that the compute limit counts;
  - `StrictUnits`, the units of the strict pass;
  - `RecoveryUnits`, the units of the recovery pass.

  `StrictUnits + RecoveryUnits = Units`. A parse without recovery enabled, and a strict-only parse, report all
  their units as `StrictUnits`. A parse rejected before it starts reports zeros. The TypeScript `ComputeReport`,
  which already has `units`, gains `strictUnits` and `recoveryUnits`. Replacing the `*uint64` of the Go option
  breaks callers of the API, which is allowed before the first release.
- A `LimitError` gains `Pass` beside `Hotspot`, so a stop names the pass it occurred in. A memory stop that kept
  the recovery pass from running ([Memory Stops](#memory-stops)) names `recovery`.
- `sxir trace`, `profile` and `explain` and the playground show the pass.

### Backends

The two passes form one driver around the existing evaluation, at each entry point.

| Backend | Change |
|:--|:--|
| Closure (`internal/backend/closure`) | Inert `#recover` in the strict pass. The strict program built from the strict analyses. Adoption of strict entries |
| Engine and front end (`internal/runtime/engine`, `internal/runtime/state`, `internal/frontend/check`) | The two reachability bits per rule and the strict analyses. The driver: the strict pass on the strict program, then the recovery pass on today's program, the summed units, the per-pass default budget, the error and outcome rules, the strict-memo reading, and `WithoutRecovery` |
| Bytecode VMs (`internal/runtime/vm`, `pkg/runtime/vm`, lowering in `internal/backend/vmlower`) | The shared strict operation: one operation in the compiler's intermediate forms, inert `#recover` in the lowering, its print in generated Go and TypeScript, and the bytecode `STRICT` operation (125), ISA version 51 to 52. The strict module and the two bits in the compiled file, container version 10 to 11 |
| Generated Go (`internal/backend/codegen/golang`, library `pkg/runtime/libgo`) | The exact tier's driver, the generated tables of the strict program and the two bits, `WithoutRecovery` in every parser, and the fast tier below |
| Generated TypeScript (`internal/backend/codegen/typescript`) | As generated Go, in its single tier |
| Documents (`internal/runtime/document`; the generated Go Documents in `pkg/runtime/libgo` and the TypeScript Documents) | The two memos, `ParseStats` per pass and `CacheStats` per memo, memory release, the stop at the insertion limit and the option rule. The shared strict-memo lookup |
| Streams and reader input (engine, VMs, generated Go and TypeScript stream and reader entry points) | Checkpoints and resume, and retention of reader input |

**The generated Go fast tier.** This record amends [092](092-two-tier-generated-go-parsers.md) in four places:

1. **Selection.** The rule "no `WithMissingTokens` limit is set" becomes "no expectations, trace, profile or other
   observation is requested", which it already requires. The fast tier serves the strict pass of a parse with
   recovery enabled and every strict-only parse.
2. **Bail-out 2.** The bail-out on a failing `#recover` body ends: in the strict pass, the `#recover` fails with its
   body.
3. **Syntax failure.** A syntax failure is no longer a bail-out when the fast tier runs a strict pass. The fast tier
   tracks the farthest failure. Without recorded expectations that is the whole syntax error of the pass: a position, no
   expected items and no messages. It completes the failed evaluation with its exact units, and hands the exact
   tier its memo entries of adoptable rules as match extents only: outcome, end and farthest failure, never
   a value. The exact tier then runs only the recovery pass. A recovery-pass call that adopts or is answered from a
   handed-over entry takes that entry's match extent and counts the units of one memo hit. Wherever the call needs a
   value, in `Parse` and `ParseValue` included, the exact tier builds it by an evaluation guided by the extent, which
   counts no units. So the units are equal across the tiers, and a syntax-invalid input costs two evaluations, as on
   every other backend.
   - **The handed-over set.** With recovery enabled, the fast tier hands over exactly the entries of adoptable
     rules that the exact tier's strict pass stores. Equal units depend on it: a missing entry makes the recovery pass
     evaluate a call that the exact tier answers from the strict memo. This constrains 092: a memo elision, such as the
     one 092 plans for later stages, may not drop any of these entries.
   - **Safety argument.** This replaces 092's argument that the fast tier never reports a syntax error, so a defect
     can only produce a wrong success. The fast tier now reports the strict pass's error and units of a failure, and the
     obligation is that they equal the exact tier's. The fast-tier differential tests check that, as they check
     accepted inputs today.
   - **Unchanged cases.** A parse without recovery enabled keeps bail-out 1 as today. Under `WithoutRecovery`, a
     syntax failure runs the fast tier and then the exact tier for the error, as 092 already does.
4. **The Non-Goal on missing-token insertion.** It narrows to the recovery pass, which stays in the exact tier.

The other bail-outs, invalid UTF-8 and depth, still abandon a partial strict pass, and the exact tier runs both
passes. The work bound of 092 becomes the work of the exact tier plus that of the fast tier up to its bail-out, two
evaluations plus one abandoned prefix, as 092 already allows for a single pass.

### Proof Obligations

| Proof | Change |
|:--|:--|
| New lemma: strict-first | If the strict pass succeeds, the parse equals the parse with recovery off in value, errors and units, under the same limits. It follows from the driver, the strict program and the per-pass default |
| New lemma: shared answers | Steps 1 to 5 of [Reading the Strict Memo](#reading-the-strict-memo): an entry of a pass-independent rule is the recovery pass's answer. It rests on the Memoization theorem and on the agreement of the two analyses on the rules that a pass-independent rule reaches |
| [Theorem 11 of Strict-First Recovery](../../../spec/proofs/strict-first.md#theorem-11-adoption) (new) | The recovery pass of a batch parse or a stream counts the units of the pass that reads no strict entry, less the units of the evaluations that the strict memo replaces, and leaves the same memo and records |
| [Left-Recursion Growth](../../../spec/proofs/left-recursion.md) | Per pass: the strict pass grows the leaders of the strict analyses, without insertion and without skip calls. The recovery pass grows today's |
| [Termination](../../../spec/proofs/termination.md) | A parse is at most two terminating passes, and a resume starts a pass at a checkpoint |
| [Memoization](../../../spec/proofs/memoization.md) | Per pass, plus the shared-answers lemma. In a Document, the strict pass reads only the strict memo. The recovery pass reads its own memo first and then, by that lemma, strict entries of pass-independent rules |
| [Linear Cost](../../../spec/proofs/linear-cost.md) | The bound of a parse is the sum of the bounds of its passes. Where no left call in a skip lies on a cycle, the strict pass is Linear whenever the grammar with recovery is (Lemma 4). Elsewhere the classifier classifies the strict program on its own, and a start rule is Linear only when both programs are. Open obligation where (L) fails: assumption (M), that the Linear Cost theorem holds of a program that memoizes further rules on no cycle. Lemma 16, on recovered errors, applies to the recovery pass |
| [Cost View](../../../spec/proofs/cost-view.md) | The cost view of the strict grammar is that of the grammar with recovery, less the skips |
| [Interruptions](../../../spec/proofs/interruptions.md) | An explicit limit stops the parse when the total of both passes exceeds it. The default stops each pass when its own units exceed it. The check at the end of the strict pass |
| [Errors](../../../spec/proofs/errors.md) | The error of a failed parse is the strict pass's, except for the stops that the Goals list. A recovered result leads with it |
| [Documents](../../../spec/proofs/documents.md), [Document Reparse Cost](../../../spec/proofs/document-reparse.md) | Two memos and the answers from the strict memo. The strict pass of every Document is within today's reparse bound, insertion enabled or not. That the recovery pass is within the bound of a parse that starts from a memo of sound entries is argued, not proved. An edit from valid to invalid text adds one evaluation of each call of the recovery pass that neither memo answers |
| [Streaming](../../../spec/proofs/streaming.md), [Reader Input](../../../spec/proofs/reader-input.md) | A stream equals the batch parse under the commit-point rule, and the memory theorem retains one checkpoint. A reader parse with recovery enabled keeps its input from the resume point when its source has no size, rereads it when the source has one, and keeps the strict entries of adoptable rules; all of it counts against `Memory`. When the checkpoint or the retained input would pass `Memory`, the parse releases it, its count returns, and the strict pass continues within the bound of the parse with recovery off; a later syntax failure is a memory stop of the recovery pass. A stream and a batch parse keep different amounts, so one can release where the other does not: the equality of a stream with the batch parse holds when neither releases under `Memory` |
| [Typed Direct Route](../../../spec/proofs/typed-direct.md) | The typed values of a failed strict pass are dropped, except the elements before the checkpoint of a `#stream` start rule |

### Effect on Existing Grammars

- **Valid inputs.** Valid inputs that recovery changed today parse as without recovery. That covers inserting
  alternatives, a `#recover` that fired before a later alternative, extra leaders from insertion or from `skip`
  calls, and recoveries inside lookaheads, which keep no error and so changed results silently
  (`!("a" #recover(skip="b")) "b" $$` now accepts `b`). Their result loses its recovered errors and insertions, or
  succeeds where it failed. The guide example `{ print 1; }` parses without errors.
- **Cost.** Valid inputs are faster with recovery enabled: no insertion attempts and no recovery bookkeeping, and
  the generated Go fast tier serves them. Documents with insertion reuse `#missing` rules on valid text.
- **Invalid inputs.** They return today's value and recovered errors, now led by the strict pass's error. They take a
  failed strict pass in addition, shortened by the answers from the strict memo. An input that today's parse with recovery
  accepted with no error, through recoveries inside lookaheads only, now returns the strict pass's error with its value.
- **The error of a failed parse moves.**
  - Its position is the farthest failure of the strict pass. Today it is where the parse with recovery finally failed,
    usually later in the input.
  - It no longer lists the first items of skip expressions.
  - Labels change with the strict pass. With `x #recover(...) @error("m")`, a failure inside `x` now carries `m`;
    today `m` is used only when recovery is impossible.

  Editors that show the final error see these changes.
- **Reader input.** A reader parse with recovery enabled retains its input up to the end of the strict pass.

## Implementation Plan

Each unit lands with its tests. The shared tests are:

- **R1, the reproductions.** Each of these must give the outcome of the strict-only parse:
  - `axw` on the two leader grammars;
  - `xy` on `("x" ";" #missing / "x" "y") $$`;
  - a valid input of `a #recover(skip=e) / b` that needs `b`;
  - `b` on `!("a" #recover(skip="b")) "b" $$`.

  Also `b` on `&("a" #recover(skip="b")) "b" $$`, which must return the value with the strict pass's error.
- **R2, the strict-valid differential.** It runs over the recovering grammars: `testdata/recovery/`,
  `examples/minilang/`, the typed fixtures in `internal/testing/codegentest/testdata/typed/`, the codegen route
  fixtures, `bench/grammars/budget_recover.sxir`, and the corpus grammars that unit C adds in `testdata/recovery/strictfirst/`. On their accepted inputs,
  taken from their test suites and from the sample generator (`pkg/sample`), the parse with recovery on and the
  strict-only parse both equal the oracle in value and errors. The oracle is today's engine parsing $G^k$, the
  grammar with each skip `s` replaced by `_|_ s`, without insertion. Its skips fail first but keep their call sites,
  so its memo set is that of the grammar with recovery. Where (L) holds, its program is exactly the strict program;
  where (L) fails, the strict program can memoize further rules, which changes no value or error. By Lemma 1 of
  the strict-first proof, it gives the strict pass's value and errors, and R2 checks them on every grammar. The units are pinned as golden counts from the strict-only parse of the
  Closure when E lands, and every other backend is checked against them. The oracle's goldens are pinned before
  unit E lands, beside the R3 goldens. On grammars where (L) holds, the unit goldens are also checked on their own:
  there Lemma 1's exact difference between $G^k$ and the strict pass is 0, so they equal the oracle's units. A
  `#recover` whose skip fails builds no error, and the skip `_|_ s` charges no unit, since `_|_` fails before `s`
  runs. Where (L) fails, the units are checked against the strict-only goldens alone. R2 excludes inputs that stop
  at the nesting limit.
- **R3, the invalid differential.** The reference is goldens pinned from today's parse with recovery before unit E
  lands, and the Closure against the other backends afterwards. On rejected inputs the value and the recovered errors
  match the goldens and the strict pass's error leads them. The units equal the strict plus the recovery pass, and the
  error is the strict one when the recovery pass fails. For `#stream` start rules the goldens come from the Closure
  under the commit-point rule, since today's parse does not resume.
- **R4, the adoption oracle.** On the rejected inputs of R3, in batch parses and streams, a reference recovery pass
  that reads no strict entry gives the units, the memo, the counts of first calls and the state of the sites that the
  recovery pass must have. A run in which each adoption and each deferred answer also evaluates the body and counts it
  must equal it unit for unit. Cases cover a skipped alternative that ends at an adoptable call, on every backend.

| Unit | Scope | Depends on | Tests |
|:--|:--|:--|:--|
| S. Spec and guides | `spec/language/pragmas.md` (`#missing`, `#recover`, `#stream`, option resolution), `spec/language/parser-expressions.md` (Left Recursion, Lookahead), `spec/language/operators-rule.md` (`skip`), `spec/runtime/parsing.md` (Results, Prefix Parsing, Syntax Errors, Reader Input, Compute Units, Default Limits, Classification, Memory Limit: the release of storage kept for recovery returns its count, an exception to storage staying counted, and the memory stop that follows), `spec/runtime/documents.md` (Parsing, Statistics, Missing Tokens, Memory), `spec/runtime/streaming.md` (Grammar rows "Ordinary parses" and "Recognition", Options, Missing Tokens, Memory: the checkpoint and the retained reader input count against `Memory`, and a parse that cannot keep them continues strict-only), `spec/runtime/generated-parsers.md`, `spec/runtime/test-formats.md`, `spec/bytecode/README.md`, `spec/runtime/observability.md` (`TraceEvent`, `Recovered()`), the "Reporting the Units Spent" section and the `LimitError` text of `spec/runtime/parsing.md`, `docs/design/observability.md`, records 079 and 092. Guides: `docs/guide/recovery.md`, `prefix-parsing.md`, `incremental-reuse.md`, `error-messages.md`, `streaming.md`, `generated-streams.md`, `playground.md`, `command-line.md`, and the recovery recipes in `docs/cookbook/` | The left-recursion insertion spec change, which rewrites the same passages of pragmas.md and parser-expressions.md | Docs gate |
| E. Engine, front end and Closure | The reachability bits and the strict analyses, with the derivation of the strict program's memo set from the call sites of the grammar with recovery, skips included. The classifier (`pkg/lint`, `internal/analysis/complexity`): the left-call-in-skip-on-a-cycle test, the classification of the strict program on its own where the test fails, Linear for a start rule with recovery only when both programs are, and the derived budget as the larger of the two. The per-pass default depends on it. Then the driver for Node, typed, recognition and prefix entry points, the per-pass budget, the outcome and error rules, shared answers, `WithoutRecovery` in `pkg/runtime` and the engine, and the removal of `MissingTokenLimitError` from `pkg/runtime` and the engine | S's wording | R1 to R3 on the Closure. A compute stop in each pass. The default per pass. A fatal stop in the strict pass has no fallback. The missing-token limit returns the strict pass's error |
| V. Strict operation and VMs | The shared strict operation across backends: one operation in the compiler's intermediate forms that runs its body as the strict pass, inert `#recover` in the lowering, its print in generated Go and TypeScript, and the bytecode `STRICT` operation 125 (ISA 51 to 52). The separate strict module, with memo flags from the strict memo set that E derives, and the two bits in the compiled file (container 10 to 11), and shared answers in both VMs through D's lookup | E, D's lookup | R1 to R3, VM against Closure. A compiled file of container version 10 is rejected. Strict IDs map across the two modules |
| G. Generated Go | The exact-tier driver, the strict tables and bits, the `WithoutRecovery` export, the removal of the generated `MissingTokenLimitError`, the fast-tier amendments, and the generated Go Documents, Node and typed, in `pkg/runtime/libgo` | E, V, D's lookup | R1 to R3 against the Closure. The fast-tier differential with insertion and `#recover`, including the strict pass's error and units from the fast tier. The typed direct route |
| T. Generated TypeScript | The driver, tables, bits, `withoutRecovery`, the removal of the `MissingTokenLimitError` class, and the TypeScript Documents | E, V, D's lookup | R1 to R3 in the TypeScript conformance suite |
| D. Documents and the strict-memo lookup | The lookup first: the strict-memo lookup that the engine and the generated libraries share, with the lookup and store order that every backend uses. Then `internal/runtime/document`: the two memos, `ParseStats` per pass, `CacheStats` per memo, `Snapshot`, memory release, the stop at the insertion limit and the option rule | The lookup: E. The Documents: E, V | The edit fuzzer with insertion and `#recover`: a reparse equals the parse from scratch. Reuse of `#missing` rules on valid text. The transition cost on the statement grammar. A `#stream` start rule: a reparse answers a start call from a strict success that reaches the needed end, evaluates it otherwise, and after a failure the recovery pass resumes from the checkpoint. A release of the recovery memo under `Memory` keeps recovery on. A memory stop on valid text only where recovery off stops |
| M. Streams and reader input | The stream semantics on every backend: checkpoints, resume and the batch `#stream` rule in every entry point, and reader retention, on the engine, the VMs and the generated Go and TypeScript stream printing. It lands with no backend gate: every backend at once | E, V, G, T | Stream equals batch on inputs that fail after k elements, with insertion and with `#recover`, including the `#repeat` maximum and an empty last element. Strict values of earlier elements. The memory bound with a checkpoint. The give-way under `Memory`: a valid input parses as with recovery off, and an invalid one returns a memory `LimitError` with `Pass` `recovery`. A reader parse equals the string parse, from a source with a size, which rereads its input, and from one without |
| B. Observation | `TraceEvent.Pass`, profile rows by pass, `LimitError.Pass`, the `ComputeReport` struct of `WithComputeReport` in `pkg/runtime`, the engine, every generated Go parser and the bytecode VMs, the TypeScript `ComputeReport` fields, the callers of the report in the tree (benchmarks, tests, `cmd/sxir`), and `sxir trace`, `profile` and `explain` | E, V | Traces of both passes on every backend. A compute stop names its pass. On every backend, the report's split sums to its total and equals the units of each pass, and a parse without recovery reports all its units as strict |
| O. Tool surfaces | `-missing-tokens` and `-no-recovery` on `parse`, `trace`, `profile`, `explain`, `test`, `editfuzz` and `lsp`. The playground's `missingTokens` and `noRecovery` fields and controls (`cmd/playground`, `site/`, with the playground build pin) | E, B | CLI and playground round trips in the three modes. Precedence over `WithMissingTokens` in both orders. A negative limit is still rejected |
| P. Proofs | The obligations above | S | Proof review |
| C. Corpus and measurement | Recovering grammars in `testdata/recovery/strictfirst/` with `#missing` and `#recover` and their suites. The R3 goldens, pinned before E lands. The alpha-parsers check. Measurements of valid inputs with recovery enabled, of invalid inputs, and of the Document transition | Goldens: none. The rest: every unit | The corpus suites and the alpha-parsers check |

S's wording and C's goldens come first, then E. V and D's lookup follow E, V after the lookup it uses. G, T and B
follow V, D's Documents follow V, and M follows G and T. O follows B, P follows S, and the rest of C follows every
unit.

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

Run the parse with recovery alone and return it when no recovery is on its final path. This is unsound. The leaders case
fails with no insertion made, and a recovery inside a lookahead changes the path and leaves no error.

### Streams Without the Commit-Point Rule

A stream could keep today's single parse with recovery, which gives up the property for streams. It could also buffer
the whole input when recovery is enabled, which gives up streaming. The commit-point rule keeps both and keeps
stream and batch equal.

### Wider Reading of the Strict Memo

- **Every pass-independent rule in batch parses and streams.** The recovery pass could then count more than the pass
  that reads no strict entry, by more than the hidden evaluation costs. An answer can hide the walks that would have
  made a scan site keep records, so that a later walk counts in full. It can also hide the store of an inner result,
  so that a later call inside a lookahead and one outside it each evaluate the rule.
- **Adoption in Documents.** The units would be exact there too, but only tokens would be shared. An edit from valid
  to invalid text would evaluate the whole text at the first invalid parse.
- **Reading the recovery memo in the strict pass of a Document.** An edit that corrects an error would reuse the
  pass-independent results that the recovery pass stored behind it, but the strict pass would then no longer count the
  units of the same parse of a Document with recovery off.
- **No reading at all.** The recovery pass would be today's parse with recovery, and the strict pass would shorten nothing.

## Decisions

The owner approved the whole-parse fallback on 2026-12-27 and decided:

1. **Error when the recovery pass fails:** the strict pass's error. The same holds when the recovery pass stops at
   the missing-token limit. A compute limit or a cancellation in either pass is returned as it is. Rejected: the
   recovery pass's final error, as today.
2. **Units of an invalid input:** the strict pass plus the recovery pass, under one compute limit. Rejected: the
   recovery pass alone.
3. **Streams:** resume at the last commit point, and batch parses of a `#stream` start rule follow the same rule.
   Rejected: today's semantics for streams, and buffering the whole stream.
4. **Documents:** two memos, strict and recovery. Rejected: one memo for both passes.
5. **The strict pass's error in a recovered result:** a recovered result always carries the strict pass's error, also when every
   recovery was inside a lookahead. Rejected: failing such a parse, and a silent success.
6. **A public strict-only option:** `WithoutRecovery()`, `withoutRecovery` and `-no-recovery`. Rejected: an internal
   mode for tests only.
7. **Insertion on the tools:** `-missing-tokens N` and `-no-recovery` on every command that parses, and
   `missingTokens` and `noRecovery` in the playground.
8. **The pass in observation:** `TraceEvent` and the profiles name the pass, and so does the report of a compute stop.
9. **The compute report:** it shows the cost of each pass. `WithComputeReport(*ComputeReport)` replaces the
   `*uint64` form with `Units`, `StrictUnits` and `RecoveryUnits` ([Observation](#observation)). This amends the
   owner's earlier decision that the report is a `*uint64`. Rejected: keeping the bare total.
10. **No missing-token limit error:** a stop at the insertion limit returns the strict pass's error, so no parse returns
   `MissingTokenLimitError` any more. It is removed from the public API: the Go type in `pkg/runtime` and its
   generated Go form, and the TypeScript `MissingTokenLimitError` class. The limit itself stays as the bound of the
   recovery pass.
11. **Reading the strict memo** (2026-12-28): a batch parse and a stream adopt strict entries of quiet rules, so that
   the recovery pass counts exactly what the pass that reads no strict entry counts, less the evaluations that the
   strict memo replaces. A Document answers every pass-independent call from the strict entries that it finds, so an
   edit from valid to invalid text stays cheap, and its recovery pass is to keep a linear bound, not proved, and has no
   comparison. In every pass a read of the strict memo changes nothing in it ([Reading the Strict
   Memo](#reading-the-strict-memo)). Rejected: adoption in Documents too, and answering every pass-independent call in
   batch parses and streams ([Wider Reading of the Strict Memo](#wider-reading-of-the-strict-memo)).

These choices follow from the requirements and the decisions above, as the ideal form:

- **The strict pass is the grammar without `#recover`.** Its analyses leave out skip calls, since a grammar without
  the pragma has none. Memoization is the exception: the strict program keeps its own leaders, cycles and twins and
  takes the memo facts of the grammar with recovery, and the classifier classifies the strict program on its own
  wherever Lemma 4 does not apply, so the classification never claims a bound that the strict pass lacks, under assumption (M) where (L) fails. Otherwise a valid input could fail strictly through a leader that only a skip creates, and
  the strict pass would not be the parse with recovery off. "Recovery enabled" follows: the two programs differ on
  the rule of the parse. A compiled file states it with the exact reachability bits and a separate strict module,
  since a heuristic over the code could diverge from the compiler, and one module cannot carry two sets of leader
  flags that its Flow code depends on.
- **Only a fallible `#recover` makes a rule pass-dependent.** A sure `#recover`, whose body the recovery analysis
  proves always succeeds, evaluates the same in both passes. Counting it would turn off recovery-free parses and
  answers from the strict memo for no difference in outcome.
- **Two memos remain**, each under its own rules, as decided. Reading a strict entry of a pass-independent rule
  changes no outcome, by the shared-answers lemma.
- **The lookahead regrowth rule is kept** unchanged in the recovery pass, since the recovery pass is today's parse.
- **The fast tier yields the strict pass's error and units on a syntax failure**, so an invalid input costs two evaluations
  in generated Go as everywhere else. Rerunning the strict pass in the exact tier would make it three.
- **The default budget applies per pass**, each pass stopping at its own default, so the strict pass meets the
  limit of the parse with recovery off and the property holds under the default as well. An explicit limit is the
  caller's bound on the whole parse, so it covers the sum.
- **A checkpoint charges no units**, so the strict pass of a `#stream` start rule counts what the parse with recovery
  off counts.
- **A Document under a memory limit releases recovery-memo entries first**, so a valid text is not stopped by a
  cache that only invalid text uses.
- **Every generated Go parser exports `WithoutRecovery`.** It states a guarantee on the result, which holds for any
  grammar, and code that pins it keeps that guarantee when the grammar gains recovery.
- **A reader parse retains its input for the reread.** A resume at a reader's commit sites would make a reader parse
  differ from the string parse of the same input.
- **`LimitError.Pass` beside the per-pass report**, since a stop names where the budget ran out, which the totals of
  the report alone do not show.
