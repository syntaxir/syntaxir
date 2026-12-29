# Strict-First Recovery

Arata Furukawa · Last revised 2026-12-28

A parse with recovery enabled first runs the **strict pass**, the parse with
[`#missing`](../language/pragmas.md#missing) insertion off and
[`#recover`](../language/pragmas.md#recover) inert. It runs the **recovery
pass** only when the strict pass fails with a syntax error. This proof shows
five things. An input that the strict pass accepts gets the strict pass's
outcome in every parse mode: its value, no recovered errors, no insertions and
its compute units. An input that the strict pass rejects gets the outcome of
the recovery pass with the strict pass's syntax error as a diagnostic, and
that error alone when the recovery pass fails or stops at the limit of
missing tokens.
A stream gives what the batch parse of its input gives under the commit-point
rule. A strict-only parse is the strict pass. A compute limit that the options
give stops the two passes exactly when their total exceeds it, and the default
budget stops each pass on its own. A memory limit stops the strict pass
exactly where it stops the parse with recovery off. Each result rests on the existing
proofs, applied to each pass on its own. The proof then bounds the cost
(*Cost*). The strict pass memoizes the rules that the grammar memoizes and
costs at most the linear bound of the grammar with skips that never match.
Where no left call in a skip is on a cycle, that bound holds whenever the
grammar is Linear. The recovery pass costs at most the bound of the grammar
with recovery, and the parse at most their sum. In a batch parse and a stream,
the recovery pass counts exactly the units of the pass that reads nothing of the
strict memo, less those of the evaluations that the strict memo replaces
(Theorem 11). The bound of the recovery pass of a Document, which answers more
calls from the strict memo, and that of a pass that resumes at a commit point
are conditional on steps that the section names.

## Setting

Fix a grammar $G$ that passes the checks, a start rule, a position unit, an
input $t$ of length $n$, a recording mode and the options of a parse. Outcomes,
the reference parse $\mathcal{R}$ and the memoized parse $\mathcal{M}$ are
defined as in the [memoization proof](memoization.md#setting).

**Recovery enabled.** A `#recover` is **fallible** when the recovery
analysis does not prove that its body always succeeds, and **sure**
otherwise. A sure `#recover` never evaluates its skip. A parse has recovery
enabled when it is not strict-only (D7) and its recovery program, the program
of the recovery analysis in the parse's insertion mode, reaches from the start
rule a fallible `#recover`, or, when the parse inserts, a `#missing` literal.
So the question is decided per recovery program, which means per insertion
mode. A parse without recovery enabled is its own strict pass and has no
recovery pass. Its program is the strict program and the recovery program at
once: by the argument of Lemma 2, applied to the rules that the start rule
reaches, the two analyses agree on those rules and give their calls the same
outcomes.

**The strict grammar.** $G^s$ is $G$ with the skip expression of every
`#recover` replaced by `_|_`, which never matches and calls no rule. Each
`#recover` keeps its place, its attributes and their order. The checks accept
$G^s$ whenever they accept $G$, because a skip that never matches has no
capture, cannot match without consuming input and adds no left call. A `#recover` of $G^s$
never recovers: its skip fails, so by step 4 of
[`#recover`](../language/pragmas.md#recover) it fails as its expression fails.
The error that step 2 records is discarded with the failure, and the skip adds
no expected item, since `_|_` has none.

**The two analyses.** The **strict analysis** of $G$ is the analysis of $G^s$
without insertion: its left calls, cycles, leaders and every other fact of
[Rule Facts](../core-ir/attributes.md#rule-facts). The calls in a skip are not
left calls in the strict analysis, because the strict pass never evaluates a
skip. The **recovery analysis** is that of $G$, with insertion when the parse
inserts ([Left Recursion](../language/parser-expressions.md#left-recursion)).
Every left call of the strict analysis is a left call of the recovery
analysis: $G^s$ has a subset of the calls of $G$, and fewer calls leave fewer
cycles that keep a success from being proved, so the pruning of the analysis
removes no fewer calls. So a rule that is on no cycle in the recovery analysis is on none in
the strict analysis.

**The strict grammar with its call sites.** $G^k$ is $G$ with the skip `s`
of every `#recover` replaced by the sequence `_|_ s`. Its skips fail before
they evaluate anything, as those of $G^s$ do, so a parse of $G^k$ without
insertion makes the evaluations of the parse of $G^s$ on the same program. The checks accept it
as they accept $G$: the skip `_|_ s` has the captures of `s`, cannot match
without consuming input and adds no left call. A call in `s` is no
left call in $G^k$, since `_|_` is not nullable ((LC) of the Termination
proof), so the analysis of $G^k$ without insertion agrees with the strict
analysis in its left calls, cycles, leaders, members and twins.
The calls of `s` are still written in $G^k$, so every rule calls the rules
and is called from the places that it has in $G$. The cost view replaces
`_|_ s` by `_|_` (N4 of [Cost View](../runtime/parsing.md#cost-view)), so
the view of $G^k$ is the view of $G^s$, taken with the memoized rules and
the cycles of $G^k$ as written.

**The strict program.** The strict pass runs the **strict program**: $G$
with the leaders, members, cycles and twins of the strict analysis, and with
the transient rules of the analysis of $G$ without insertion, the calls in
skips counted ([Rule Facts](../core-ir/attributes.md#rule-facts)). So the
strict pass memoizes a rule exactly when an ordinary parse of $G$ without
insertion memoizes it. The ordinary program of $G^k$ without insertion has
the leaders, cycles and twins of the strict program. It memoizes each rule
that $G$ memoizes, apart from a leader of the recovery analysis that is no
leader of the strict analysis and that calls no rule or is called from one
place. The strict program memoizes those rules too. The program of $G^s$ on
its own can memoize fewer rules still: a rule that calls a rule and is called
from two places of $G$, one of them in a skip, is called from one place of
$G^s$. Below, the parse of $G^k$ without insertion is taken on the strict
program, and *Cost* shows why the strict program memoizes as $G$ does.

**Rules of the specification.** The proof cites the following rules, named as
it uses them.

- **(D1) Driver.** A parse with recovery enabled runs the strict pass. If the
  strict pass succeeds, its outcome is the outcome of the parse, and the
  recovery pass does not run. If the strict pass ends with a fatal stop (a
  compute, memory, input or nesting limit, a cancellation, an error of the
  reader, or a run-time error of an action or a predicate), the parse ends with
  that error, and the recovery pass does not run. If the strict pass fails with
  a syntax error $E_s$, the recovery pass runs, unless the parse released its retained input or its
  checkpoint under a memory limit (D4). A Document that released entries of
  its recovery memo still runs it. If the recovery pass succeeds,
  the parse returns its value and its diagnostics: $E_s$ first, then the
  recovered errors of the recovery pass in their order, without the first of
  them that is equal to $E_s$, if there is one. Two errors are equal when
  they have the same position and the same messages of `@error` labels and,
  when neither carries a message, the same whole list of expected items.
  When they carry
  messages, nothing else is compared. Later errors equal to $E_s$ are kept. The
  dropped error is no diagnostic: a diagnostic callback does not receive it and a
  diagnostic limit does not count it. A stream delivers
  $E_s$ with the first element that the recovery pass delivers, before it,
  or, when the recovery pass delivers no element, at the end of the stream,
  before its result. If
  the recovery pass fails with a syntax error or stops at the limit of missing
  tokens, the parse returns $E_s$. If it ends with any other fatal stop, the
  parse ends with that error.
- **(D2) The strict pass.** The strict pass evaluates $G$ on the strict
  program, with no insertion and with every `#recover` inert. An
  inert `#recover` whose expression matches has the outcome of a `#recover`
  whose expression matches. An inert `#recover` whose expression fails fails
  with the outcome of its expression: it evaluates no skip, records no error
  and builds no error value. All other options apply as they do to any parse.
- **(D3) The recovery pass.** The recovery pass evaluates $G$ on the program
  of the recovery analysis, inserting when the options enable insertion, with
  every `#recover` active. It starts with a memo of its own, fresh records,
  the whole limit of missing tokens and no recovered errors. It stores every
  result that it computes in its own memo, the results of pass-independent
  rules included, and never in the strict pass's memo. A rule is
  **pass-independent** when no fallible `#recover` is reachable from it
  through calls, the calls of skips included, and, when the recovery pass
  inserts, no `#missing` literal either. So the question is decided per
  recovery program, as recovery enabled is: without insertion a `#missing`
  literal is an ordinary literal and does not make a rule pass-dependent. The
  rule's **strict identity** is its identity in the strict program, which
  names the same rule of $G$. In a batch parse and in a stream the pass takes
  a strict entry in two cases, both for an **adoptable** rule (below) and an
  entry of the strict memo under the key of the call that answers it.
  *Adoption:* the lookup of the pass's own memo finds no entry of the key,
  not even one that does not answer the call, and the evaluation of the call
  would store its result. The pass then stores in its own memo the entry that
  the evaluation would store, with the result of the strict entry and the
  lookahead state of the call, and returns that result. *Deferred answer:*
  the call is one that an ordinary parse defers, whose evaluation would store
  nothing, and either the recovery analysis has no left-recursion cycle or
  the call returns no value. The pass then returns the result of the strict
  entry and stores nothing. In every other case the call does what it does in
  the pass that reads no strict entry, and the pass counts its calls and
  decides which it defers as that pass does. A stream reads the strict
  entries at positions at or after the commit point of (D6), which are
  the entries that the stream still holds, and defers no call. A skip by the
  next character ends at a call on its way that would take a strict entry,
  with the expectations of that entry, once it has counted the call and, for
  an adoption, stored the entry. What the recovery pass of a Document takes
  is (D8). A call that takes a strict entry counts the units of a memo hit. No
  result that (D) of the [memoization proof](memoization.md#setting) keeps in a
  context passes from one pass to the other. In a batch parse the storage of the
  strict pass is released before the recovery pass starts, apart from the entries
  of adoptable rules, what (D6) keeps, and the storage that the values of both
  keep alive, which is the whole storage of values where a value keeps all of it.
  A rule $A$ is **adoptable** in the pass when it is pass-independent, has a
  strict identity and is memoized by the pass, and is **quiet**: the bodies of $A$
  and of the rules that it reaches through calls of rules that the pass does not
  memoize, every expression of them counted, hold no call of a rule that the pass
  memoizes and, when the pass does not insert, no repetition. When the recovery
  analysis has a left-recursion cycle anywhere in $G$, $A$ is also quiet in the
  strict program, with no repetition, whether the pass inserts or not. The
  recovery pass starts at the beginning of the input, except as (D6) states.
- **(D4) Units and checks.** An inert `#recover` counts the units of its
  expression and no unit of its own, whether its expression matches or
  fails, on every backend; its node adds the constant of work of a node.
  The driver counts no event of its own. A strict pass that fails builds
  its syntax error and counts it, as a failed parse does. A recovery pass
  that fails with a syntax error builds no final error of its own and
  counts none; the errors that it recovered before were counted as they
  were built. The compute counter of the recovery
  pass continues from that of the strict pass, and a limit that the options
  give holds for the sum of the passes. The default budget, which a zero `Compute`
  selects, applies per pass: each pass is stopped when its own units exceed
  the default budget of a parse of its mode
  ([Default Limits](../runtime/parsing.md#default-limits)), and an explicit
  limit is not per pass. A limit error under the default budget reports the
  budget and the units of the pass that stopped, and one under an explicit
  limit that limit and the sum.
  A memory limit bounds every parse. The memory count of a parse with
  recovery enabled is that of the parse with recovery off plus what it keeps
  only for a possible recovery pass: the input and the strict entries that it
  retains beyond those of the parse with recovery off (D6), the checkpoint of (D6), and in
  a Document the recovery memo (D8). When an observation in the strict pass
  finds the count above the limit and part of it is kept only for a recovery
  pass, the parse releases that part first. A Document releases entries of
  its recovery memo, all of them if need be, and recovery stays on: the memo
  is a cache, and its recovery pass evaluates the calls that the released
  entries would have answered, reading the strict memo for pass-independent
  rules (D8). A reader parse releases the strict entries that it retains
  (D6) in the same way, and recovery stays on: they are a cache, and its
  recovery pass evaluates the calls that they would have answered. If the count is
  still above the limit, the rest, the input that a reader of chunks retains and
  the checkpoint, is released together, as the
  [Memory Limit](../runtime/parsing.md#memory-limit) states, and the release
  lowers the count. Then the
  strict pass goes on unchanged. If that pass then fails with a syntax error,
  no recovery pass runs, and the parse ends with the error of the memory
  limit, marked as a stop of the recovery pass, with the units of the strict
  pass. The
  parse stops with the memory limit only when the count without the released
  part is still above the limit. A memory stop in the recovery pass ends the
  parse with that error.
  The end of the strict pass is a check point, as the end of a parse is
  ((K) of [Interruptions](interruptions.md#rules-of-the-specification),
  item 6).
- **(D5) Modes.** Recognition, typed parses and prefix parses run both passes
  in their own mode: a prefix parse runs two prefix passes, and recognition two
  recognitions. The typed values that a generated Go parser builds in a strict
  pass that fails are dropped, except those that the checkpoint of (D6)
  holds: the typed values of the start rule's frame and of iterations $1$ to
  $k$, which are kept and restored when the recovery pass resumes. A parse
  that the fast tier of a generated Go parser gives up on is run again in its
  exact tier, and its outcome and units are those of the exact tier. When the
  fast tier serves a strict pass that fails with a syntax error, it hands the
  exact tier $E_s$, the units of the pass and its entries of adoptable
  rules (D3) under their strict identities. Each entry holds the extent of a
  match or a failure, without a value: whether the call matched, its end,
  its farthest failure and its examined range. The exact tier then runs only
  the recovery pass. A call of that pass that takes a handed-over entry
  has the extent of the entry and counts the units of one memo hit. The
  exact tier builds the call's value by an evaluation of the call guided by
  the handed-over entries, which counts no units.
- **(D6) Commit points.** In a stream parse and in a batch parse whose start
  rule has a `#stream` repetition $\rho$, let $k$ be the number of iterations
  of $\rho$ that matched in the strict pass. If $k = 0$, the recovery pass
  starts at the beginning of the input. Otherwise, let $c_k$ be the end of
  iteration $k$. The recovery pass then continues the evaluation of the start
  rule from the **checkpoint** at $c_k$: the state of the strict pass at its
  step after iteration $k$. That step is the attempt of iteration $k + 1$,
  or, when $\rho$ ended at $c_k$, at the maximum of a `#repeat(n,m)` or after
  an iteration that matched the empty string, the end of $\rho$: $\rho$ fails
  when $k$ is below its minimum, which only an iteration that matched the empty
  string can cause there, and the pass with it; otherwise the step is the start
  of the items after $\rho$. The recovery pass resumes with that step. It continues the call of
  the start rule that the strict pass made and counted, so it counts neither
  that call nor its key, neither looks up nor stores a result of it, in a
  batch parse and in a Document too, and takes no entry of recovered errors
  for one ([Recovery in a
  Stream](../runtime/streaming.md#recovery-in-a-stream)). The call is active
  in the resumed pass and counts in the depth of the calls. That state holds the position $c_k$ with its
  line and column, the captures and variables of the start rule's frame, the
  scope of its cuts, the `@error` label in force and the count $k$ of
  iterations. The values of iterations $1$ to $k$ are kept. The checkpoint
  replaces the insertion state with an empty path, the activation of the start
  rule's body that began at its call and no attempts. It holds no recovered
  error, no farthest failure and no memo entry. A stream keeps the checkpoint
  of its last commit. A parse that reads its input from a reader retains,
  from the point where its recovery pass would start, the beginning of the
  input or $c_k$, until the strict pass ends, the strict entries of
  adoptable rules (D3), which its commit points would otherwise let it
  drop. A reader of chunks also retains its input from that point. When
  the point is $c_k$, the checkpoint also holds the start of the start
  rule's frame and of each capture, group, `@error` label and `@diagnostic`
  attribute of the start
  rule that is open at $c_k$, each with its line and column: the resumed pass
  reads them below $c_k$ to build the range
  of a node and to report a run-time error of the start rule's action. A source
  with a size retains no input for the recovery pass: the recovery pass
  reads its input from the source again. The theorems below take a source
  that yields the same bytes at an offset each time it is read there. The
  recovery pass commits as any reader parse does, and a commit drops the
  insertions on the path before it ([Reader
  Input](reader-input.md#rules-of-the-runtime), (W7)). The commit points at which
  a reader parse releases its input ([Reader Input](reader-input.md)) are no
  resume points: the recovery pass starts only where this rule says.
- **(D7) Strict-only parses.** A strict-only parse runs the strict pass alone,
  with insertion off whatever limit of missing tokens its options give. It
  returns the strict pass's outcome: its value, or its syntax error, with its
  units. A stream that is strict-only keeps no checkpoint, and a Document that
  is strict-only keeps only its strict memo.
- **(D8) Documents.** A Document keeps a **strict memo** and a **recovery
  memo**, each with its records. The strict pass of a Document parse reads and
  stores only the strict memo. The recovery pass stores every result in the recovery memo and never
  in the strict memo, and it looks up the recovery memo first. When that lookup
  finds no entry of the key, or only one that an edit dropped, and the rule is
  pass-independent and has a strict identity, it answers the call from an
  entry of the strict memo under the key that answers it, counts a memo hit
  and stores nothing. When the recovery memo holds an entry of the key that
  does not answer the call, it evaluates the call. One stored value read
  at one distance is one value in a pass, whichever entry it is read from. A
  read compares at most 32 entries that do not lag. It changes no strict entry:
  it does not count as finding the entry, and applies the pending edits to a
  copy. It may unlink entries that lag, which no lookup finds. Each memo follows
  the rules of [Reuse Model](../runtime/documents.md#reuse-model) for its pass:
  the strict memo those of a parse without insertion, the recovery memo those of
  the parse's insertion mode. Each edit applies to both memos. A parse that does
  not complete, in either pass, drops both memos, with one exception: a recovery
  pass that stops at the limit of missing tokens drops the recovery memo with
  its records and keeps the strict memo with its records, and the parse returns
  $E_s$ (D1). When the start rule has a `#stream` repetition, the strict pass
  answers the call of the start rule at depth 1 from the strict memo only with
  an entry that is a success ending where the parse accepts it, at the end of
  the text. With an entry that is a failure, or a success that ends before the
  end of the text, or with none, it evaluates the call, so that a strict pass
  that fails reaches the checkpoint of (D6); calls inside it are answered as
  usual.

## Lemma 1 (the Strict Pass Is a Parse Without Recovery)

The strict pass of $G$ makes the evaluations of the parse of $G^k$ without
insertion on the strict program, in the same order and in the same states. Each evaluation has the
same outcome, with the same value, end, farthest failure and expected items,
the same examined range and no recovered error, and the two parses count the
same units. So every theorem that the proofs show of the parses of a grammar
that passes the checks, without insertion, holds of the strict pass, its
statements on units included.

*Proof.* The strict pass runs the strict program (D2), and so does the parse
of $G^k$ ([Setting](#setting)). So the two parses grow the same leaders,
answer the same calls of open growths and skip the same alternatives. Take the
evaluations of the strict pass in the order in which they complete. Each has
the outcome and examined range of the corresponding evaluation of $G^k$, given
that every evaluation that completed before it does.

- A `#recover` whose expression matches has the outcome of its expression,
  shaped as a recovery that matched, in both parses (D2).
- A `#recover` whose expression fails fails with the outcome of its
  expression in the strict pass (D2). In $G^k$ it evaluates the skip
  `_|_ s`, whose `_|_` fails at the start position, records no farthest
  failure and leaves `s` unevaluated. So the
  `#recover` fails with the record of its expression, and the error of step 2
  goes with the failure. The cut and the `@error` labels around the
  `#recover` see one failure of the same expression in both parses.
- Every other expression is the same in $G$ and $G^k$. It combines the
  outcomes of its parts by the same rules
  ([Rule Expressions](../language/parser-expressions.md)).

No `#recover` of either parse recovers, so no evaluation has a recovered
error. A `#recover` that fails counts the units of its expression in the
strict pass (D4). In $G^k$ it counts those and what its skip and step 2 of
[`#recover`](../language/pragmas.md#recover) count. The skip fails at `_|_`,
which advances over no input and calls no rule, so it counts no unit. A
syntax error counts a unit when it is built by a recovery, and a `#recover`
whose skip fails recovers nothing, so it builds no error
([Compute Units](../runtime/parsing.md#compute-units)). So the units are the
same; the two parses differ only in work that counts no unit, a constant for
each `#recover` that fails. $\square$

$G^k$ is a grammar of the language that passes the checks, and the strict
program differs from its ordinary program only in rules that it memoizes
besides. So the theorems apply to the strict pass as they are stated, with
no new case: [Memoization](memoization.md), with
records and carries, [Left-Recursion Growth](left-recursion.md),
[Termination](termination.md), [Errors](errors.md),
[Documents](documents.md), [Streaming](streaming.md) without insertion,
[Type Soundness](type-soundness.md) (a value of $G^k$ has the type that $G$
declares, since the type of a `#recover` admits the type of its expression)
and [Typed Direct Route](typed-direct.md).

**Which rules are memoized.** The memoized parse of the [memoization
proof](memoization.md#setting) may store the outcome of a call or not, so
the parse of $G^k$ on its ordinary program and the parse of $G^s$ on its own
program have the outcomes of the strict pass. Two things depend on the rules
that a parse memoizes. One is the units. The other is the nesting limit: a
call answered from the memo opens no frame, so a parse that memoizes fewer
rules evaluates calls again below frames that the strict pass does not open
there, and the nesting limit can stop one of them and not the other. So a
depth stop is a fact of the strict program, and the parse of $G^s$ on its own
program is no reference for it.

**Without the strict analysis.** If the strict pass used the recovery analysis
without insertion, a skip that never runs could add leaders. Take
`rule a = s "x" / a "w" / "a"` with `rule s = "(" #recover(skip=s "z") / a`
as the start rule. The skip makes `s` a left call of `s`, so `s` is a second
leader. On `axw`, `"("` fails and the strict `#recover` fails without its
skip. The pass then evaluates as the grammar with
`rule s = "(" / &"(" s / a` does, which has the same two leaders and the same
failing first alternative. That grammar grows two nested leaders and fails at
1:3. The grammar
without the `#recover` parses `axw` as `(("a" "x") "w")`. The strict analysis
excludes the skip, so the strict pass parses `axw` as $G^k$ does, and $G^k$
parses it as the grammar without the `#recover` does.

## Lemma 2 (Pass-Independent Entries)

Let $A$ be a pass-independent rule (D3). An entry of a call of $A$ that is
sound for the strict pass is sound for the recovery pass on the same text.

*Proof.* Let $H$ be the set of rules reachable from $A$ through calls, the
calls of skips included. When the recovery pass inserts, no rule of $H$ has
a `#missing` literal. When it does not, both analyses are without insertion,
and a `#missing` literal is an ordinary literal in both: it has the facts of
its literal and inserts nothing in either pass. Every
`#recover` in $H$ has a body that the recovery analysis proves always
succeeds, a **sure** `#recover`. $G$ and $G^s$ differ on the rules of $H$ only
in the skips of the sure `#recover` nodes.

*The same facts.* The facts of a rule depend only on its body and on the
facts of the rules that it calls, which are in $H$
([Rule Facts](../core-ir/attributes.md#rule-facts)). A sure `#recover` adds
the left calls, nullability and first terminals of its body, and not those of
its skip, since its body always succeeds ((LC) of the [Termination
proof](termination.md#definitions-from-the-specification)). In $G^s$ the skip
is `_|_`, which adds nothing either. Insertion changes only the facts of
`#missing` literals, which $H$ does not have when the recovery pass inserts;
without insertion neither analysis changes them. The analysis removes calls that
it proves unreachable and refines its proofs until the graph of calls is
stable ([Left Recursion](../language/parser-expressions.md#left-recursion)).
Removing a call only adds proofs. Restricted to $H$, the graph of $G^s$
starts with no more calls than that of $G$, so at each round it keeps no more
calls than the graph of $G$ does. Conversely, it keeps every call of the
final graph of $G$, by induction on the rounds: while it holds that graph, it
proves no more than that graph does, which is stable, so it removes none of
its calls. The final graph of $G$ holds no call of a skip in $H$, since every
`#recover` in $H$ is sure in it. So the two analyses end with the same graph
on $H$ and give its rules the same left calls, nullability, sure successes
and failures and first terminals: the facts that decide an outcome. A fact
that counts every call, such as whether a rule is on a cycle of the call graph
with the calls of skips, can differ. It decides which calls count against
the nesting limit and where a parse checks its limits. Each pass keeps its
own value of it, and it does not enter the outcome that Lemma 1 of the
memoization proof gives a key.

*The same leaders.* A cycle of left calls through a rule of $H$ has only rules
reachable from that rule, so it lies in $H$, and its component of the graph
of left calls is the same in both analyses. Leaders are chosen per component,
by declaration order alone ((CY) of the Termination proof). So the leaders in
$H$ are the same in both analyses, and their growths are the same.

*The same outcomes.* By [Lemma 1 of the memoization
proof](memoization.md#lemma-1-context), the outcome of a call of key $\kappa$
that reads no growth open at its start is $F(\kappa, \lambda)$, a function of
the key, the lookahead state, the rules that it reaches and the input. A call
of $A$ reaches the rules of $H$ with the same facts and leaders in both
passes. A sure `#recover` matches through its body in every evaluation, by
[Lemma 3 of the Termination proof](termination.md#lemma-3-sure-success-and-failure),
and a `#recover` whose expression matches has the same outcome in both passes
(D2). It never evaluates its skip, so the difference between $G$ and $G^s$ is
never reached, and it recovers no error. In a recovery pass with insertion no
rule of $H$ is inserting, so the evaluation reads no part of the insertion
state and appends no event ([Rules That Do Not
Insert](memoization.md#rules-that-do-not-insert)). A recovery pass without
insertion has no insertion state, and its `#missing` literals match or fail
as their literals do in the strict pass. So $F(\kappa, \lambda)$ and
the examined range that Lemma 1 gives for $\kappa$ are the same in the strict
pass and in the recovery pass. The present set of an entry of a rule on a
cycle is a set of leaders of that cycle, which are the same in both. Soundness
([Sound Entries](memoization.md#sound-entries)) is a statement about
$F(\kappa, \lambda)$ and that range, so it carries over. In a recovery pass with
insertion the rule of the entry is not inserting, as (N) of that proof asks
of an entry in a parse with insertion; without insertion (N) asks nothing.

The lookup of (D3) finds the strict entry under the rule's strict identity, which names the same rule $A$ of $G$ and so the same key
$\kappa$. The recovery pass stores only in its own memo, so every entry of
the strict memo was stored by a strict pass and is sound for it. When both
memos hold an entry of $\kappa$, both are sound for the recovery pass, so
the order of the lookup changes no outcome. $\square$

The proof reads the proof of success in the recovery analysis. For one
`#recover` on its own, a proof in the strict analysis is not enough: the skip
of another, fallible `#recover` can add a cycle in the recovery analysis, and
on that cycle the body can read a failing seed and fail. For a rule, the two
analyses give the same answer: whenever the strict analysis proves the body of
every `#recover` reachable from the rule always succeeds, the recovery
analysis proves it too, so the strict and the recovery definition of
pass-independence give every rule the same bit. *Argument, in outline.* A
cycle of the recovery analysis that the strict analysis lacks uses the call of
a skip. Every `#recover` that the rule reaches is sure in the strict analysis,
so a cycle that would block the proof of one of their bodies passes through
the callee of that body and, by a skip call, through the rule of a sure
`#recover`. From that rule its body's call leads to the sure callee, and the
part of the cycle from that callee back to the rule uses no skip call, so the
two close a cycle of the strict analysis through the callee. That cycle
would block the strict proof too, which contradicts it. Lemma 2 does not use
this result.

Without pass-independence an entry does not carry over. With
`rule r = "a" #recover(skip=[a-z])`, a call of `r` on `b` fails in the strict
pass and matches in the recovery pass.

## Theorem 1 (Valid Inputs)

Let the strict pass succeed. Then the parse with recovery enabled returns, in
its mode, the strict pass's outcome: its value, its `PrefixResult` or the
success of a recognition, no `SyntaxErrors`, no insertion, and the strict
pass's units. That is the outcome of the parse of $G^k$ without insertion,
with the units of (D4). In a given mode, whether the strict pass succeeds
does not depend on the backend, memoization, the reader that supplies the
input or Document reuse. A prefix parse can succeed where the parse of the
whole input fails. Under a memory limit the parse stops exactly where the
parse with recovery off stops.

*Proof.* By (D1) the recovery pass does not run, and by (D4) the driver
counts nothing, so the parse has the strict pass's outcome and units. By
Lemma 1 the strict pass returns what the parse of $G^k$ without insertion
returns, with no recovered error and, since it inserts nothing, no insertion.

Whether the strict pass succeeds is the same in every case below, by the
theorem that the case names, applied to $G^k$ through Lemma 1.

- **Batch Node, typed values and recognition.** The
  [memoization theorem](memoization.md#theorem-memoization-never-changes-the-result)
  gives the result of $\mathcal{R}$. The [Errors
  theorem](errors.md#theorem-errors-do-not-depend-on-how-a-parse-is-run) gives
  the same outcome on every backend, and recognition the same success
  (*Recognition and default values* of that proof). For a typed parse of a
  generated Go parser, the [Typed Direct Route
  theorem](typed-direct.md#theorem-typed-direct-route) gives the conversion of
  that value.
- **Prefix parses.** A prefix parse is the same evaluation without the test of
  the end of the input (D5), so the same theorems apply to it in its mode.
- **Reader input.** The strict pass of a reader parse is a reader parse of
  $G^k$ without insertion that drops at most what its commit points let it
  drop: it retains more (D6). By the [Reader Input
  theorem](reader-input.md#theorem-reader-parses-follow-string-parses),
  part 2, it makes the steps of the reader parse that keeps all its input,
  as the reader parse with recovery off, which drops at its commit points,
  does too, so whether it succeeds does not depend on what either drops. Under the condition of part 1, a
  compute limit that the options give or a source with a size, it also makes
  the steps of the parse of the same input as a string; under the default
  budget of a reader of chunks the budget can stop it where the string parse
  goes on. The theorem holds of every parse that drops at most what the commit points
  allow, so retaining the input and the entries, or releasing them (D4),
  changes no step.
- **Streams.** The strict pass of a stream parse runs on $G^k$ without
  insertion. By the [Streaming
  theorem](streaming.md#theorem-stream-parses-follow-batch-parses) it succeeds
  exactly when the strict batch pass succeeds, and it delivers the values of
  the iterations of $\rho$ in the strict batch pass. Its units are those of
  that pass with the stream's store policy, plus the length of its texts.
- **Documents.** The strict pass of a Document parse reads and stores only
  the strict memo (D8), which follows the rules of a parse without insertion.
  The strict memo was left only by strict passes of earlier parses, with the
  edits since applied, or it was cleared. So the induction of the [Documents
  theorem](documents.md#theorem-document-parses-equal-fresh-parses) applies to
  the sequence of strict passes with their edits, and the strict pass returns
  what the strict pass of a parse from scratch of the current text returns.
  The recovery memo takes no part in it, so releasing its entries (D4)
  changes nothing either.

Under a memory limit, the count of the strict pass is the count of the parse
with recovery off plus what is kept for a recovery pass (D4). At an
observation above the limit, the parse releases what is kept, which no step
of the strict pass reads, as the cases above show: the retained input and
strict entries, the checkpoint, a copy that the strict pass never reads
back, and the recovery memo. The count is then that of the parse with recovery
off, and the parse stops exactly when that count is above the limit. A
parse that released what it kept goes on with the same strict pass, so it
succeeds as before.

A fast tier of a generated Go parser that serves the strict pass gives the
exact tier's strict pass, by obligation (F) below. A pass that it gives up on
runs again in the exact tier (D5), so the outcome and units are those above.
$\square$

**(F) The fast tier.** The proof takes as an obligation of the generated Go
parser that the strict pass of its fast tier has the outcome of the strict
pass of its exact tier: the same success or syntax error $E_s$ and the same
units, and, in a parse with recovery enabled whose strict pass fails, it hands
over exactly the entries of adoptable rules (D3) that
the strict pass of the exact tier stores, under the strict identities of their
rules, each with the extent of its outcome and no value (D5). A call of the
recovery pass that takes such an entry then has the outcome of one that takes
the exact tier's own entry. Its extent is that of the entry, and it
counts the units of one memo hit, as that answer does. Its value is built by
an evaluation of the call that counts no units. The call is pass-independent,
so by Lemma 2 and the memoization theorem that evaluation has the outcome
$F(\kappa, 0)$ of the entry's key, whose value the exact tier's own entry
holds.

## Theorem 2 (Invalid Inputs)

Let the strict pass fail with the syntax error $E_s$, and let $U_s$ be its
units. Outside the case of (D6) with $k \ge 1$, the recovery pass returns what
a parse of $G$ from scratch with recovery on returns, on the
program of the recovery analysis. If that pass succeeds, the parse returns
its value and recovered errors, with $E_s$ first among its diagnostics and
without the first later error equal to it, and the
units $U_s + U_r$, where $U_r$ is the units of the recovery pass. If it fails
with a syntax error or stops at the limit of missing tokens, the parse
returns $E_s$ with the units $U_s + U_r$. If the parse released its retained
input or its checkpoint under a memory limit (D4), no recovery pass runs, and the
parse ends with the error of the memory limit, marked as a stop of the
recovery pass, with the units $U_s$. A reader parse that released strict
entries that it retained (D4) returns the same outcome, but its recovery pass
evaluates calls for which the string parse takes those entries, so its
steps and $U_r$ differ from those of the string parse and depend on the
memory limit, as the units of a Document that released entries of its
recovery memo do (Theorem 4). A reader parse takes a source with a size that
yields the same bytes at an offset each time it is read there. So every parse of an input that the
strict pass rejects reports $E_s$, unless a fatal stop ends it. $E_s$
depends only on $G$, the start rule, whether the parse is a prefix parse,
the position unit, $t$ and the recording mode: not on the options of
recovery, the backend or how the parse is run.

*Proof.* By (D1) the recovery pass runs. By (D3) it starts with fresh
records, the whole limit of missing tokens and no recovered errors, at the
beginning of the input. Its memo holds no entry of its own at the start, and
it may take the entries of adoptable rules that the strict pass
stored, which are pass-independent. Those entries are sound for the strict pass
by the [memoization
theorem](memoization.md#theorem-memoization-never-changes-the-result), (I3), so
by Lemma 2 they are sound for the recovery pass. When the fast tier of a
generated Go parser ran the strict pass, the exact tier starts its recovery pass
from what the fast tier handed over (D5). By (F) that is $E_s$, $U_s$ and the
entries of the exact tier's own strict pass without their values, and a call
that takes one of them has the extent, units and value of one that takes the
exact tier's entry. So the recovery pass is the one that the exact tier runs
after its own strict pass. The recovery pass is therefore the memoized parse
$\mathcal{M}$ of the recovery analysis, from a table of sound entries: an
adoption stores an entry that is sound for the state of its call, and a deferred
answer is an answer that no store follows. The [memoization
theorem](memoization.md#theorem-memoization-never-changes-the-result), with or
without insertion, gives it the result of $\mathcal{R}$ of that parse, which is
the parse of $G$ from scratch with recovery on. So the entries that it reads
from the strict pass change no outcome. No other state of the strict pass
reaches it. The counter continues (D4), so the units are the sum. $U_r$ counts
a memo hit for each call that takes a strict entry, so the strict memo changes
the units and nothing else; Theorem 11 says by how much. (D1) picks the result.
A reader parse retains the strict entries of adoptable rules from the point
where its recovery pass starts until the strict pass ends; a reader of chunks
retains its input from there too, and a source with a size reads its input
again, the same bytes by the hypothesis (D6). So its recovery pass starts with
the input and the strict entries that the recovery pass of the parse of the
same input as a string reads there, unless it released strict entries under a
memory limit (D4). Then it starts with fewer of them, which are still sound, so
it is the memoized parse $\mathcal{M}$ of the recovery analysis from a smaller
table, with the same result by the memoization theorem; it evaluates the calls
that the released entries would have answered, so its steps and $U_r$ are not
those of the string parse. When it resumes at $c_k$, only sequences, groups,
captures and the attributes `@error`, `@diagnostic` and `#ignorecase` stand on
the way from the start rule's body to $\rho$ ((T) of the [Streaming
proof](streaming.md)), and by its [Lemma
1](streaming.md#lemma-1-open-evaluations-at-a-commit) every evaluation after
$c_k$ begins at or after $c_k$: no choice is open at $c_k$, and no call looks
up an entry below it. What the resumed pass reads below $c_k$ is the start of
the start frame and of the captures, groups, `@error` labels and `@diagnostic`
attributes open there, with their lines and columns, which the checkpoint holds
(D6), as the batch recovery pass holds them. It drops at most what its commit
points allow, the insertions before them included, and by the [Reader Input
theorem](reader-input.md#theorem-reader-parses-follow-string-parses), applied
to the evaluations after its start as Theorem 3 applies the Streaming proof, it
makes the steps of that recovery pass, or, when it released strict entries, of
that pass with those calls evaluated. A parse that released its retained input
or its checkpoint (D4) cannot run its recovery pass, so its failure ends with
the memory limit of the recovery pass and the units of its strict pass (D4).

$E_s$ is the syntax error of the strict pass, so by Lemma 1 it is that of the
parse of $G^k$ without insertion. By the [Errors
theorem](errors.md#theorem-errors-do-not-depend-on-how-a-parse-is-run) that
error is a function of $G^k$, the start rule, the mode, the position unit,
$t$ and the recording mode; the mode enters only through whether the end of
the input is tested. $G^k$ is a function of $G$. The options of recovery do not
enter: the strict pass inserts nothing whatever the limit of missing tokens
(D2), and a strict-only parse runs the same pass (D7). So a failed parse
reports $E_s$ whether recovery is enabled or not. When both passes fail, the
expected items are those of $E_s$, so they hold none of the items of a skip.
A recovery that leaves no recovered error, such as one inside a lookahead,
still returns $E_s$ as a diagnostic. So no input that the strict pass rejects
gets a result without a diagnostic. $\square$

The recovered errors that the parse returns are those of the recovery pass in
the order of the [Errors proof](errors.md#setting), less the first that is
equal to $E_s$. Which error is dropped is decided by comparing the errors in
order with $E_s$ alone, and they are functions of the grammar, the start rule, the position unit, the
input and the recording mode, so the diagnostics are too. With insertion, a Document
parse is covered as far as the [Documents](documents.md) theorem covers
insertion (Theorem 4). Whether the limit of missing tokens stops the
recovery pass is treated in [The Limit of Missing
Tokens](errors.md#the-limit-of-missing-tokens), applied to that pass. When
it stops the pass, the parse reports $E_s$, so the error of the parse does not
depend on the limit either.

## Theorem 3 (Streams Follow Batch Parses Under Commit Points)

Let $S$ be a start rule with a streaming repetition $\rho$, and let the
stream parse $\mathcal{S}$ and the batch parse $\mathcal{B}$ of $t$, with the
same options, both follow (D1) and (D6), within the scope of the [Streaming
proof](streaming.md#setting), and let neither release what it keeps for a
recovery pass (D4). Then $\mathcal{S}$ delivers, in order, the
values of the iterations of $\rho$ that match in $\mathcal{B}$: the $k$
iterations of the strict pass, then those of the recovery pass. It ends as
$\mathcal{B}$ ends without the start rule's value, with the recovered errors
of $\mathcal{B}$ in order and, when the strict pass fails and the recovery
pass succeeds, $E_s$ first among them and without the first later error
equal to it, which
$\mathcal{S}$ delivers with the first element of its recovery pass or at its
end (D1). When both passes fail, $\mathcal{S}$ has delivered $E_s$ as a
diagnostic with the first element of its recovery pass, if that pass
delivered one, and ends with $E_s$, the error of $\mathcal{B}$, which lists no
diagnostic. Every element that it delivers before the strict pass fails is an
element of the strict pass.

*Proof.* **The strict pass.** Both strict passes are parses of $G^k$ without
insertion (Lemma 1). By the [Streaming
theorem](streaming.md#theorem-stream-parses-follow-batch-parses), parts 1 and
2, the strict pass of $\mathcal{S}$ delivers the values of the iterations of
$\rho$ that match in the strict pass of $\mathcal{B}$, and it ends as that
pass ends. Placement (T) of the Streaming proof leaves no expression around
$\rho$ that continues after a failure. So $\rho$ is evaluated at most once in
a pass, and its matched iterations are one sequence $1, \dots, k$. Each is
delivered when it matches (H). So if the strict passes succeed, Theorem 1
ends the proof. If they end with a fatal stop, both end with it (D1), and by
part 1 of the Streaming theorem $\mathcal{S}$ has delivered the iterations
before the stop.

**The checkpoint.** Let both strict passes fail with a syntax error. Both
have the same $k$. If $k = 0$, both recovery passes start at the beginning of
the input with fresh state (D3, D6), and the Streaming theorem, applied to the
recovery pass, ends the proof. Let $k \ge 1$. In $\mathcal{S}$ the last commit
is at $c_k$, the end of iteration $k$. By [Lemma 1 of the Streaming
proof](streaming.md#lemma-1-open-evaluations-at-a-commit), at that commit the
open evaluations are the call of $S$ at depth 1, the expressions on the path
from its body to $\rho$ and $\rho$, with no growth open and lookahead state
$0$. By [Lemma 5 of the Streaming
proof](streaming.md#lemma-5-stream-steps-follow-the-parse-with-its-policy), the
strict pass of $\mathcal{S}$ is then in the state of the strict pass of
$\mathcal{B}$ at the step after iteration $k$. That step is the same in both:
whether $\rho$ ends at $c_k$ is decided by $k$, the maximum of its `#repeat`
and whether iteration $k$ matched the empty string, which are the same in
both. So both checkpoints are the attempt of iteration $k + 1$, or both are
the end of $\rho$. There $k$ and the minimum of the `#repeat`, the same in both,
decide whether $\rho$ fails or the items after it start. If it fails, both
recovery passes fail at once, by placement (T), and both parses end with $E_s$
(D1). The only difference is the
list of $\rho$, which holds no element in $\mathcal{S}$ and which no later step
reads. Every part of the checkpoint of (D6) is part of that state, or is set
by (D6) itself. So the two checkpoints are equal, apart from the list.

**The recovery pass.** Each recovery pass is the evaluation, with recovery
on, of the rest of the open expressions from the same checkpoint, on the same
input from $c_k$ on. Each starts with an empty memo of its own and may read
the strict entries of adoptable rules (D3): $\mathcal{B}$ every such
entry, and $\mathcal{S}$ those at positions at or after $c_k$. By Lemma 1 of
the Streaming proof, no evaluation after the commit begins before $c_k$, so
$\mathcal{B}$ looks up no strict entry that $\mathcal{S}$ lacks. By Lemma 5
of that proof, the strict pass of $\mathcal{S}$ stored the entries that the
strict pass of $\mathcal{B}_s$ of that proof, $\mathcal{B}$ with the stream's
store policy, stored, and by its Lemma 2 the commits
dropped none at or after $c_k$. So the recovery passes of $\mathcal{S}$ and of
$\mathcal{B}$ with the stream's store policy find the same strict entries.
Those entries are sound for the recovery pass by Lemma 2, so by the
memoization theorem they change no outcome. No evaluation before the
checkpoint is open. The argument of Lemmas 2 to 5 of the Streaming proof is
an induction on the steps after a commit. It reads the state at the commit
only through the open evaluations and the memo, so it holds from the
checkpoint, with these strict entries as the memo that both parses share. A commit at $c_k$ has dropped the input before
$c_k - 1$, and by Lemma 1 of the Streaming proof no evaluation after the
commit examines a slot before $c_k - 1$. So the recovery pass of $\mathcal{S}$
takes the steps of that of $\mathcal{B}$ with the stream's store policy. It
delivers the values of the iterations from $k + 1$ on, none when $\rho$ ended
at $c_k$, and it ends as the
recovery pass of $\mathcal{B}$ ends, with its recovered errors in the same
order. With insertion, the attempts and insertions of the two recovery passes
are the same by part 4 of the Streaming theorem, from an empty path and the
same activation (D6). Both strict passes fail with the same syntax error
$E_s$, by part 2 of the Streaming theorem. So the two parses pick the same
result by (D1), with $E_s$ in both. The recovered errors of the two recovery
passes are the same sequence, by part 2 of the Streaming theorem and its
theorem on diagnostics. $\mathcal{S}$ knows $E_s$ before its recovery pass
reports any error, since that pass starts only after the strict pass has
failed. The first error equal to $E_s$ in that sequence is the same in both,
so $\mathcal{S}$ drops exactly the error that $\mathcal{B}$ drops. So the two
parses keep the same diagnostics in the same order, a diagnostic callback
receives them in that order, and a diagnostic limit counts the same ones.
Under a limit $n > 0$ that their number exceeds, $\mathcal{S}$ retains $E_s$,
the first of them, and the latest $n - 1$ of the others.
When the recovery pass delivers no element, $\mathcal{S}$ delivers $E_s$ at
its end, before its result (D1), which is where $\mathcal{B}$ reports it
among the diagnostics of its result. When the recovery pass fails, both
parses end with $E_s$ (D1). $\mathcal{S}$ cannot take back the diagnostic
that it delivered with an element of the recovery pass, and $\mathcal{B}$
returns no diagnostic with its error.

**Strict elements.** $\mathcal{S}$ runs the recovery pass only after the
strict pass has failed, so every element delivered before is an iteration of
the strict pass. $\mathcal{B}$ keeps the values of iterations $1$ to $k$ (D6).
The typed values of a generated Go parser before the checkpoint are those of
the strict pass, kept and restored (D5), so a typed stream and a typed batch
parse resume from the same values.
$\square$

In a batch parse of such a start rule with $k \ge 1$, the recovery pass does
not run from the beginning of the input. So its value and errors are not
those of the parse from scratch with recovery on of Theorem 2. Iterations $1$
to $k$ keep their strict values, and no recovery in them is possible. The units
of $\mathcal{S}$ are those of its two passes, each with the stream's store
policy and the strict entries that it finds, plus the length of its texts (part
3 of the Streaming theorem, for each pass).

The condition on memory is needed. A stream and a batch parse keep different
amounts for a recovery pass: a stream keeps its window and one checkpoint,
and a batch parse holds its whole input, or a reader of chunks retains its input from its
resume point (D6). So under a memory limit one of them can release what it
keeps (D4) where the other does not, and then only the other runs a recovery
pass; the one that released ends with the memory limit of its recovery
pass.

## Theorem 4 (Documents)

A parse of a Document with recovery enabled, after any sequence of edits,
batches, parses, interrupted parses and aborted parses, returns what a parse
of its current text from scratch returns, when no limit stops it: in every
case without insertion, and with insertion as far as the [Documents
theorem](documents.md#theorem-document-parses-equal-fresh-parses) covers
insertion. A release of recovery-memo entries under a memory limit (D4)
changes no outcome, and neither does an earlier parse whose recovery pass
stopped at the limit of missing tokens.

*Proof.* The strict pass gives the strict pass of a parse from scratch, as in
Theorem 1, whether it succeeds or fails. If it fails, the recovery pass runs
on the recovery memo and on the strict memo's entries of pass-independent
rules (D8). The strict memo is sound for the strict pass of the current text
when the recovery pass starts, since the strict pass satisfies the invariant
of the memoization theorem. By Lemma 2 its entries of pass-independent rules
are sound for the recovery pass. Every entry and record of the recovery memo
was left by the recovery pass of an earlier completed parse of the Document,
with the edits since applied, since (D8) applies every edit to both memos, or
it was stored earlier in the same pass. A parse whose strict pass succeeds
leaves the recovery memo as it found it. The Documents theorem keeps an entry
sound through consecutive edits with no parse between them (its Lemma 2), so
the recovery memo is sound for the current text when the recovery pass
starts. The recovery pass therefore starts from a table of sound entries. A
parse that does not complete drops both memos (D8), as rule (P) of that proof
requires of the one memo; the stop at the limit of missing tokens, which
keeps the strict memo, is treated below. So the induction of the Documents
theorem applies to the sequence of recovery passes, and the recovery pass
returns what the recovery pass of a parse from scratch returns. (D1) picks
the same result in both parses.

When the start rule has a `#stream` repetition and the strict pass matched
$k \ge 1$ iterations, the recovery pass resumes from the checkpoint (D6),
which the strict pass reaches since it evaluates the start call when it
fails (D8). A strict pass that answers the start call from a success entry
succeeds, by the memoization theorem, and runs no recovery pass. Evaluating
the call instead of answering it changes no outcome, by the same theorem,
and only adds the units of the evaluation, each inner call answered as usual;
that is the evaluation that a parse from scratch makes of the same call,
with answers in place of some evaluations below it. So the bound of
[Document Reparse Cost](document-reparse.md#theorem-document-reparse-cost)
holds of the strict pass under the rule, under the assumptions of that
theorem: the rule adds none, since the evaluation of the start call is one
that the count of body evaluations of the Linear Cost theorem holds, whether
or not an entry could answer the call. Each
evaluation that completed before the checkpoint has the outcome of its
counterpart in the strict pass from scratch, by the memoization theorem from
the sound strict memo. So $k$, $c_k$, the values of iterations $1$ to $k$ and
the captures, variables, cut scope and label of the start rule's frame are
the same in both, and the two checkpoints are equal. The recovery pass
evaluates the rest of the start rule from it, on the recovery memo and the
shared strict entries, both sound. The induction of the memoization theorem
runs over the evaluations that complete, so it holds of the evaluations after
the checkpoint, as Theorem 3 uses it for a stream. So this pass also returns
what the recovery pass from scratch returns.

A recovery pass that stops at the limit of missing tokens leaves the
recovery memo empty (D8), and an empty memo is sound. Its strict pass
completed: it failed with $E_s$ after every evaluation of it had completed,
so it satisfies the invariant of the memoization theorem as the strict pass
of any completed parse does, and the strict memo that it leaves is sound for
its text. The recovery pass stored nothing in it (D8). So the strict memo is
kept as the strict pass of a completed parse leaves it, and the inductions
of Theorem 1 and of this proof hold of the parses after the stop. The
recovery memo is not kept: the stop leaves evaluations of the recovery pass
unfinished, and what they stored, such as the current result of a growth in
progress, is not shown sound.

A release of recovery-memo entries (D4) leaves a subset of a table of sound
entries, which is sound. So the next recovery pass starts from a sound table,
and the induction holds as before; only the units of the pass, which depend
on what the memo holds, can differ.

The memos must stay apart for the rules that are not pass-independent. An
entry of such a rule in one pass need not be sound for the other: with
`rule r = "a" #recover(skip=[a-z])`, a call of `r` on `b` fails in the strict
pass and matches in the recovery pass. The recovery pass never stores in the
strict memo (D8), so every entry there is an entry of a strict pass.
$\square$

A strict-only Document parse is its strict pass on its strict memo (D7), so
it returns the strict pass of a parse from scratch, as in Theorem 1.

## Theorem 5 (Strict-Only Parses)

In every mode, a strict-only parse returns the outcome and units of the
strict pass of the parse with recovery enabled with the same options. That is
the outcome of the parse with recovery enabled when the strict pass succeeds,
and its error when both passes fail or the recovery pass stops at the limit
of missing tokens. On a grammar with neither `#recover` nor
`#missing`, it is the ordinary parse.

*Proof.* By (D7) it runs the strict pass of (D2), which does not read the
limit of missing tokens. So the option order and a positive limit change
nothing. It returns that pass's outcome, and Theorems 1 and 2 give its
relation to the parse with recovery enabled. Theorem 1 covers every mode,
since its argument does not use the success of the pass: the Streaming theorem
applies to a stream that fails, and the Documents theorem to a parse that
fails. When $G$ has no `#recover`, $G^k = G^s = G$, and the strict analysis is the
analysis of $G$ without insertion. When $G$ has no `#missing` either, no
parse of $G$ inserts. So the strict pass is the ordinary parse. Under limits, a strict-only parse
keeps nothing for a recovery pass (D7), so its memory count is that of the
parse with recovery off, and a memory limit stops it where it stops the
strict pass of the parse with recovery enabled (Theorem 6). A compute limit
compares the same units in both, since the strict pass is the first pass
of the parse with recovery enabled and the default budget applies to it
alone (D4). $\square$

## Theorem 6 (Termination and Interruptions)

A parse with recovery enabled terminates on every finite input. A compute
limit that the options give stops it exactly when the total of the units of
its two passes exceeds the limit, in either pass, with the overshoot bounds
of the [Interruptions theorem](interruptions.md#theorem-interruptions). The
default budget stops a pass exactly when the units of that pass exceed it. A
memory limit stops the strict pass exactly when it stops the parse with
recovery off. An interrupted parse returns
no partial value and leaves no state that a later parse could read. A stream
keeps what it delivered.

*Proof.* **Termination.** The strict pass is a parse of $G^k$ (Lemma 1), and
the recovery pass from the beginning is a parse of $G$. Both terminate by the
[Termination proof](termination.md). A recovery pass from a checkpoint is the
evaluation of the rest of the open expressions of the start rule in a state
of the parse, the iterations of $\rho$ from $c_k$ and the items after it.
The evaluations that it starts form a tree under the open evaluations of the
checkpoint, which are finitely many (Lemma 1 of the Streaming proof). Each
evaluation has finitely many parts (Lemma 8 of the Termination proof). The
stack above the checkpoint is a chain of evaluations of the grammar, which
Lemma 7 of that proof bounds as it bounds any stack. So the argument of its
theorem, by König's lemma, applies. The driver runs at most two passes.

**The compute limit.** By (D4) the parse is one sequence of logical events:
those of the strict pass, then those of the recovery pass, on one counter.
The driver adds none. So rule (U) of the Interruptions proof holds with the
total $U_s + U_r$, or $U_s$ when the recovery pass does not run. The checks of
rule (K) are those of each pass, and the end of the strict pass is a check
(D4). So no path between two checks crosses the boundary between the passes.
The bound $K$ on a path holds as it holds in each pass, and the lemmas of that
proof hold of the sequence. A stop in the strict pass ends the parse with no
recovery pass (D1). That is the error that the Interruptions theorem gives,
since the total of the parse up to that point is the total of the strict
pass. Every backend counts the same events in each pass by (B) of that proof,
and the driver adds none, so the totals and the decision are the same on
every backend.

**The default budget.** Under the default budget each pass is compared with
its own budget (D4). The units of a pass are the events of that pass alone,
and its checks are those of rule (K) within it, the end of the strict pass
included. So the Interruptions theorem applies to each pass as a parse of its
own, with its units in place of the total and its own budget as the limit,
and the decision and the overshoot are those of that theorem for each pass.
In Lemma 7 of that proof `Used` is then the units of the pass at the check
that stopped it, which the error reports (D4), and
$\mathit{Limit} < \mathit{Used} \le \mathit{Limit} + K + B$, plus the units of a sized
event that the check follows, holds for them. The counter from the start of the parse would exceed
the budget by the units of the strict pass as well.

**Memory.** The strict pass takes the steps of the parse with recovery off
(Lemma 1 and Theorem 1), so it observes its memory at the same checks. At
each observation its count is that of the parse with recovery off plus what
is kept for a recovery pass (D4). If that sum is within the limit, so is the
count of the parse with recovery off, and neither stops. If it is above, the
parse releases what is kept, and its count is then that of the parse with
recovery off, so rule (O) of that proof stops it exactly when it stops that
parse. The release changes no step of the strict pass (Theorem 1). So no
observation of the strict pass goes on with a count above the limit. A parse
that released its retained input or its checkpoint and whose strict pass
then fails ends with the
memory limit of its recovery pass, and runs none (D4). A recovery pass
starts with what was kept already counted, and an observation above the
limit in it ends the parse with the memory limit (D4). So the limit bounds every observation of the parse.

**Interruption.** An interrupted pass returns no partial value (Lemma 3 of
that proof). The parse returns nothing of the strict pass when the recovery
pass is interrupted, since (D1) returns either a value of a pass that
completed or an error. A Document drops both memos (D8). A stream keeps what
it delivered, in either pass ([Lemma 4 of that
proof](interruptions.md#lemma-4-streams-keep-what-they-delivered)), and
Theorem 3 fixes which elements those are. $\square$

## Cost

This section bounds the cost of a parse with recovery enabled by the bounds
that the [Linear Cost](linear-cost.md) proof gives each of its passes. The
equivalence theorems above do not depend on it. Cost is the cost $C$ of
[Cost](../runtime/parsing.md#cost), and the units are the
[compute units](../runtime/parsing.md#compute-units).

**The two programs.** The strict program and the strict grammar with its
call sites, $G^k$, are those of the [Setting](#setting): the strict program
has the leaders, cycles and twins of the strict analysis and memoizes the
rules that $G$ memoizes without insertion, the calls in skips counted, and
it is the ordinary program of $G^k$ apart from the leaders of the recovery
analysis that it memoizes besides. The cost view of $G^k$ is that of $G^s$,
taken with the memoized rules and the cycles of $G^k$ as written. The
**recovery program** is that of the recovery analysis (D3).

**Conditions.** The bounds below name these conditions.

- **(A-s)** Every rule that the start rule reaches in $G^k$ satisfies
  conditions 1 to 5 of [Conditions for Linear
  Cost](../runtime/parsing.md#conditions-for-linear-cost), read on $G^k$
  with the strict program. Whether a rule is memoized, calls a rule or is
  called from one place is then read on $G$.
- **(A-g)** Every rule that the start rule reaches in $G$ satisfies
  conditions 1 to 5, read on $G$ without insertion. It is the hypothesis of
  the class Linear for $G$, which
  [Classification](../runtime/parsing.md#classification) decides without
  insertion.
- **(A-r)** (A-g) holds and the recovery pass does not insert.
- **(L)** The recovery analysis without insertion has the cycles of the
  strict analysis: no left call in a skip is on a cycle. The two analyses
  then have the same leaders, by (CY) of the Termination proof.
- **(M)** The Linear Cost theorem holds of a program that memoizes, besides
  the rules that [Evaluations of
  Rules](../runtime/parsing.md#evaluations-of-rules) memoizes, further rules
  that are on no cycle of its analysis. It is needed only where (L) fails.
- **(S)** The counts of the Linear Cost proof, and so its theorem and its
  [Lemma 19](linear-cost.md#lemma-19-units-of-a-parse), hold of a pass that
  answers calls from the sound entries of a second memo besides its own. The
  proof covers a parse of a Document that reads the entries of earlier parses
  in its one memo, and it says nothing of a second.
- **(Q)** The counts of the Linear Cost proof, those that Lemma 19 there reads
  included, hold of the evaluations of a pass that resumes at a checkpoint.
  Lemma 6 states it.
- **(V)** The bound of the Linear Cost proof on the cost of one evaluation
  of an action holds of the action of the start rule in a batch pass that
  resumes at a checkpoint, which reads values of both passes. It is stated
  after (Q).
- **(P)** The premises of the [Linear Cost
  theorem](linear-cost.md#theorem-linear-cost) other than conditions 1 to 5
  hold of each pass that a bound names, on the program and the grammar of
  that pass. They are the records (R1), (R3′), (R4) and (R4′) of the
  [Setting](linear-cost.md#setting) of that proof and, for a grammar with a
  scanning source in a threshold rule that is not scan-only, the threshold
  entries, which no implementation keeps. For such a grammar (P) asks what the
  theorem takes from the entries, (R4′) itself, of the pass as the engine
  makes it. The engine's Document does not give it by its memo: a lookup of a rule
  that only a Document memoizes stops after 32 entries, so (R5) of that Setting
  does not hold of it.

Every bound below that cites the Linear Cost theorem holds under (P) besides
the conditions that it names. The theorem itself is proved from these
premises. Write $B(K, L, m) = c \cdot K \cdot (L + 1) \cdot (m + 1)$ for the
bound of that theorem. In a bound of a pass, $L$ is that of the pass, and $K$
is, as in the theorem, the greatest of three numbers: the $K$ of
[Classification](../runtime/parsing.md#classification) for the input on the
program of the pass, which is counted in the reference parse $\mathcal{R}$ and
not in the pass, the $K_R$ of the pass ([Setting](linear-cost.md#setting) of
Linear Cost), and the $K_T$ of the theorem, which is counted in $\mathcal{R}$
as the first is. For a pass from a checkpoint these two are counted in the
evaluation of $\mathcal{R}$ from that checkpoint. The number counted among the
calls of the pass itself is at most the first and does not replace it.

### Lemma 3 (Units of the Strict Pass)

The strict pass makes the steps of the parse of $G^k$ without insertion on
the strict program, less the evaluation of the skip and the error of step 2
at each `#recover` whose expression fails. So its cost is at most the cost
of that parse, and its units are the units of that parse.

*Proof.* By Lemma 1 the strict pass and the parse of $G^k$ on the strict
program make the same evaluations in the same order with the same outcomes,
so they answer the same calls from the memo and take the same records. They
count the same events outside the `#recover` expressions that fail. At such
an expression the strict pass counts the units of the expression and no unit
of its own (D4). The parse of $G^k$ counts the same units: its skip fails at
`_|_`, which advances over no input and calls no rule and so counts nothing,
and a `#recover` whose skip fails recovers nothing, so step 2 of
[`#recover`](../language/pragmas.md#recover) builds no error
([Compute Units](../runtime/parsing.md#compute-units)). What the parse of
$G^k$ does besides is work that counts no unit, a constant for each
`#recover` that fails, so its cost is at least that of the strict pass.
$\square$

### Theorem 7 (Cost of the Strict Pass)

Under (A-s), and under (L) or (M), the strict pass of a whole-input parse, a
prefix parse or a recognition has a cost of at most $B(K_s, L_s, n)$, where
$K_s$ and $L_s$ are the $K$ and $L$ of the parse of $G^k$ without insertion on
the strict program. Its units are at most a constant times that bound. The
strict pass of a stream adds the total length of its texts. The bound does not
depend on the options of recovery: it holds whether the parse inserts or not,
and of a strict-only parse.

*Proof.* $G^k$ is a grammar of the language that passes the checks. Under
(L) the two analyses have the same leaders, so the strict program is the
ordinary program of $G^k$ without insertion: its memo is that of
[Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules) for
$G^k$. Its records are exact as those of any parse are, (R1) of the
[Setting](linear-cost.md#setting) of Linear Cost, and a strict pass keeps
its records, since it inserts nothing (D2). (A-s) and (P) are then the
hypotheses of the [Linear Cost theorem](linear-cost.md#theorem-linear-cost) for $G^k$, so
the theorem bounds the cost of the parse of $G^k$ by $B(K_s, L_s, n)$, and
Lemma 3 gives the strict pass at most that cost. Where (L) fails, the strict
program memoizes, besides the rules of that program, leaders of the recovery
analysis that the strict analysis leaves off the leaders, and (M) gives the
theorem for it. For the units,
[Lemma 19 of Linear Cost](linear-cost.md#lemma-19-units-of-a-parse) goes
through the rows of Compute Units for a parse without insertion that meets
the premises of the theorem and bounds them by a constant times the bound of
the cost. It applies to the parse of $G^k$, and Lemma 3 gives the
strict pass at most its units. The strict pass of a stream is the stream
parse of $G^k$, which counts the units of the batch parse with the stream's
store policy plus the length of its texts (part 3 of the Streaming theorem),
as [Classification](../runtime/parsing.md#classification) states for a
stream. The strict pass reads no option of recovery (D2, D7). $\square$

### Lemma 4 (the Strict Pass Is Classified No Worse)

Under (L), (A-g) implies (A-s). So where $G$ is Linear and (L) holds, the
strict pass has the linear bound of Theorem 7, and a valid input costs at
most a constant times its length whether recovery is enabled or not.

*Proof.* The conditions are decided on the cost view with the memoized
rules and the cycles of the grammar as written
([Conditions for Linear Cost](../runtime/parsing.md#conditions-for-linear-cost)).
Compare what they read in $G$ and in $G^k$.

*What is the same.* The rules, their bodies outside the skips, their
actions, predicates, bindings and variables are the same. So are the rules
that are memoized, that call a rule and that are called from one place,
which (A-s) reads on $G$. Under (L) the cycles, the leaders, the members and
the twins are the same, and so are the left calls that are on a cycle. A
`#recover` can fail in $G$ exactly when its expression can: its skip can
fail or match without consuming input, since no expression always succeeds
and cannot match nothing ([Rule Facts](../core-ir/attributes.md#rule-facts)).
So it can fail in $G$ exactly when it can in $G^k$, and the expressions that
always succeed, always fail or can match nothing are the same outside the
skips.

*What the strict grammar has less of.* In the view of $G^k$ every skip is `_|_`, a dead
symbol. So $G^k$ has no unit, call, binding, copy or scanning source in a
skip, and the rules that the start rule reaches in $G^k$ are among those
that it reaches in $G$. Every way through $G^k$ is a way through $G$ in
which no skip matches. In $G$ a `#recover` whose expression fails either
recovers or fails where it began, and the second is what it does in $G^k$.
So the paths of an expression of $G^k$, what follows it, its continuations
and its first characters are among those that it has in $G$. The
continuation of the base of a `#recover` is, in $G^k$, the dead symbol and
nothing after it.

*Scanning sources.* A scanning source of $G^k$ is one of $G$: a repetition,
a growth, the operators of an Operators Rule or a copying operation outside
the skips, and no skip expression. A repetition that is a bounded scan in
$G$ is one in $G^k$. Its run is followed over the paths of $G^k$, which are
paths of $G$. The region rules of $G$ keep their four conditions, which ask
something of every rule that they reach and of every crossing, and $G^k$ has
no more of either. A counted place and a rigid expression are defined by
the memoized rules, the cycles and the forms of the expressions, which are
the same. So an expression of $G^k$ contains a scanning source only if it
does in $G$.

*The conditions.* Each condition asks something of every item of a kind,
and each item of $G^k$ is an item of $G$ of which $G$ asks the same or
more.

1. A binding of $G^k$ is a binding of $G$. The values that reach it and the
   calls that can reach its rule again are among those of $G$, so a variable
   with finite values in $G$ has them in $G^k$, and a binding that breaks
   the condition in $G^k$ breaks it in $G$.
2. Let a unit of $G^k$ contain a scanning source and be able to fail after
   it, or be a growing unit, a step of a growth or a unit of an Operators
   Rule that the condition checks. It is a unit of $G$ of the same kind,
   with the same source and the same later part that can fail, so $G$ checks
   it, and it is committing in $G$ for each of its continuations there. Its
   continuations in $G^k$ are among those. For each of them the unit is
   committing in $G^k$ in the way in which it is in $G$. The calls and
   literals that the two share are the same, since sharing is decided by the
   first calls of the two, the memoized rules, the variables and the cycles.
   What remains after them has first characters among those of $G$, so sets
   that are disjoint in $G$ are disjoint in $G^k$, and a unit with no
   scanning source left in $G$ has none left in $G^k$. Every path of the
   unit in $G^k$ is a path in $G$, so it has its word, and a word excludes a
   continuation when every path of the continuation fails against it, which
   holds of the paths of $G^k$. Two sides that repeat a copy in $G^k$ repeat
   it in $G$: the operation, the captures that it reads and the shared calls
   are on paths of $G$. So a unit that commits in $G$ is not refused in $G^k$
   for a repeated copy, and a continuation that a word excludes in $G$
   evaluates before the end of the word, in $G^k$ as in $G$, no copy that the
   unit can evaluate too. A unit decides a continuation when every
   path of the one parts from every path of the other within three symbols,
   after symbols that are alike and cheap. The paths are among those of $G$,
   and which symbols are alike, cheap or decisive is decided by the facts
   that are the same. A path that ends at a `#recover` decides nothing in
   either grammar. A base of a `#recover` has no continuation in $G^k$ but
   the dead symbol, which examines nothing.
3. The cycles are the same, and a scanning source that $G^k$ can evaluate
   where a rule grows is one that $G$ can evaluate there.
4. The actions, their copying operations and the captures that they read
   are the same. A call on a recursion with a rule in $G^k$ is one in $G$,
   and the size degrees are bounded by the same forms. The bindings that can
   reach a read, and the cycles of variables, are among those of $G$, so the
   size degree of a variable in $G^k$ is at most that in $G$.
5. The leaders are the same. A step that can drop a result, a growth that
   can go on, a cut passed after a left call and a lookahead that makes a
   left call are, in $G^k$, among those of $G$.

So every rule that the start rule reaches in $G^k$ satisfies the conditions.
Theorem 7 then applies under (L). $\square$

The proof reads the conditions as the specification states them. It does
not show that the budget that Classification derives for $G^k$ is at most
the budget of $G$, only that both are Linear.

**Where (L) fails.** A left call in a skip can close a cycle of the recovery
analysis, and that cycle can make a rule a leader that is a member, or on no
cycle, in the strict analysis. The conditions ask less of a leader in some
places than of another rule: a unit of a leader is compared only on the
paths that examine the input before a left call of that leader, and a call
of a leader is shared wherever it is made, while a left call of a member is
not memoized at the call. So the comparison above does not carry over, and
(A-g) is not shown to imply (A-s) there. Theorem 7 still bounds the strict
pass under (A-s) itself, given (M).

Taking the leaders and the cycles of the strict program from $G$ as well
would remove (L) and (M): the two programs would then have the same facts,
and the comparison of Lemma 4 would hold of every grammar. It would cost
nothing where (L) holds, since the leaders are then the same. But it changes
what the strict pass returns. A leader grows from a failed seed whether or
not the left call that made it a leader is ever evaluated, so a leader that
only a skip makes can end a growth early and reject an input that $G^k$
accepts, as the example of *Without the strict analysis* after Lemma 1 does
on `axw`. Lemma 1 and Theorem 1 would fail, so the strict program keeps the
leaders of the strict analysis.

**Why the call sites of $G$ are kept.** If the strict program memoized as
$G^s$ does on its own, counting no call in a skip, (A-g) would not imply
(A-s), and the cost of the strict pass would not be bounded by a constant
times the cost of the parse with recovery. Take

```sxir
rule main = (p / "q")* e $$
rule p = q r "!"
rule q = "q" q / ""
rule r = z "?"
rule z = zz*
rule zz = "z" @error("zed")
rule e = "." #recover(skip=r "y")
```

In $G$ the rule `r` is called from two places, `p` and the skip of `e`, so
it is memoized. In $G^s$ the skip is `_|_` and `r` is called from one place,
so the program of $G^s$ on its own does not memoize it
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). The
repetition `zz*` keeps no record in either program: it is no run site, since
`zz` has an `@error` attribute, and no scan site, since its element is a call
([Run Sites](../runtime/parsing.md#run-sites),
[Scan Sites](../runtime/parsing.md#scan-sites)). On `q` $m$ times and then
`z` $m$ times, each of the first $m$ iterations of the repetition of `main`
evaluates `p`, which passes the `q`s through the memoized `q`, calls `r` at
position $m$ and fails at `"!"`. The alternative `"q"` then consumes one
character.

- In $G$ the body of `r` is evaluated at position $m$ at most three times and
  the memo answers every other call of it, so the parse with recovery on
  costs at most a constant times $m$. $G$ satisfies conditions 1 to 5, as a
  reading of the conditions by hand finds and no step here proves. It binds
  no variable (condition 1). It has no left recursion, so no rule grows
  (conditions 3 and 5). It has no action and no predicate, so no copying
  operation (condition 4). For condition 2, the alternative `p` contains
  the scanning source `zz*` and can fail after it, and the continuation
  that starts again inside the input that it examined evaluates the call of
  `r` again, which the memo answers; the reading takes a call that the memo
  answers as cheap, and the other units in the same way.
- In the program of $G^s$ on its own, each of those $m$ calls of `r`
  evaluates its body, which makes $m$ iterations of `zz*`. The pass counts at
  least $2 m^2$ units: $m$ calls of `zz` and $m$ units of input in each of
  $m$ evaluations. Nothing answers the call of `r`, so it is not cheap, and
  the alternative `p` fails condition 2.
- In the strict program `r` is memoized, as in $G$. The grammar has no left
  recursion, so (L) holds, and by Lemma 4 the strict pass is linear: the
  body of `r` is evaluated at position $m$ at most three times.

So the strict program memoizes as $G$ does, and the class that bounds a
strict pass is the class of $G^k$ with the strict program: the conditions
read on $G^k$, with the leaders and cycles of the strict analysis and the
memoized rules of $G$. Under (L) it is Linear whenever $G$ is, so the class
of $G$ serves both passes.
[Classification](../runtime/parsing.md#classification) classifies the
grammar with recovery alone and gives the start rule its budget, except
where a left call in a skip lies on a cycle of rules that the start rule
reaches. There it classifies the strict program on its own as well: a start
rule with recovery is Linear only when both programs are, each constant of
its budget is the larger of those of the two programs, and it has no budget
if either has none.

### Lemma 5 (Answers From the Strict Memo)

Let the recovery pass of a parse that is no Document start at the beginning of
the input and not insert. In the pass of (D3):

1. a call that takes a strict entry evaluates no body, makes no call and
   counts the units of one memo hit, a call and its key;
2. every call of the pass is the counterpart of a call of the reference parse
   $\mathcal{R}$ of the recovery program, at the same position and with the
   same values of the variables, so the number $K$ counted among the calls of the
   pass is at most the $K$ of Classification for that program on the input;
3. the body of a memoized rule is evaluated, outside growth steps and
   contexts of growths, at most three times for each variant, position,
   binding level and combination of the values of the variables that the rule
   reads, as [Lemma 3 of Linear
   Cost](linear-cost.md#lemma-3-body-evaluations) states;
4. the records of the pass are exact, and its recorded sites are those of a
   parse of the recovery program.

*Proof.* (1) is (D3). For (2), the entries that the pass reads from the
strict memo are sound for it (Lemma 2), so by the proof of Theorem 2 the pass
is the memoized parse of the recovery program from a table of sound entries.
By [Lemma 1 of the memoization proof](memoization.md#lemma-1-context) each
evaluation that it makes takes the steps of the evaluation of $\mathcal{R}$
with its key, and an answered call has the outcome of that evaluation. So
each call that it makes is made, at its position and with its values, by
$\mathcal{R}$, which is what the $K$ of a parse counts (the
[Setting](linear-cost.md#setting) of Linear Cost).

(3) The proof of Lemma 3 of Linear Cost reads two rules of the memo. A call
that it counts is evaluated only when no entry answers it. And an evaluation
other than the first of its variant at a position stores its result under
its key, in an entry that answers every later call in its lookahead state.
Both hold in the pass. A strict entry only answers calls, which removes
evaluations, and an adoption stores what the evaluation would. The pass stores
every result that it computes in its own memo, the results of pass-independent
rules included (D3), and it looks that memo up first. So after an evaluation in
a state has stored, every call of the key in that state is answered, whatever
the strict memo holds. Without that store, a call of a pass-independent rule
that the strict pass never stored could be evaluated at every call. The first
evaluation of a variant at a position, which stores nothing, is the one of the
three that a deferred answer replaces.

(4) The pass starts with fresh records (D3) and keeps them as any parse of
its program does, so (R1) holds of them, and (R2) and (R3) hold of the sites
of which the [Setting](linear-cost.md#setting) of Linear Cost shows them. A
call that takes a strict entry is of a quiet rule, and its evaluation would
walk no repetition, so it hides no walk. $\square$

### Lemma 6 (a Pass From a Checkpoint)

Let the recovery pass resume at the checkpoint at $c_k$ with $k \ge 1$ (D6),
and not insert. Then:

1. every evaluation of the pass begins at a position of at least $c_k$,
   examines no slot before $c_k - 1$ and reads no memo entry at a position
   before $c_k$;
2. claims 1 to 4 of Lemma 5 hold of the pass, with the evaluation of
   $\mathcal{R}$ from the same checkpoint in claim 2. So the body evaluations
   of memoized rules outside growth steps and contexts of growths number at
   most $6 \cdot |\text{rules}| \cdot |\text{levels}| \cdot K_c \cdot (n - c_k + 1)$,
   where $K_c$ is the $K$ of the bound of the pass, as defined with $B$;
3. in a batch parse, the pass also evaluates the action of the start rule
   over the values of all the iterations of $\rho$, those of the strict
   pass included, and the result is converted from the value that the
   action returns. A stream evaluates no action of the start rule and
   converts no value of it.

*Proof.* (1) is Lemma 1 of the Streaming proof, applied as in the proof of
Theorem 3, with (D3) for the memo of the pass and that proof for the strict
entries that it reads. (2) The arguments of Lemma 5 read only the entries
that the pass finds and stores and the steps of its evaluations. The open
evaluations of the checkpoint are the call of the start rule, sequences,
groups, captures and attributes on the way to $\rho$, and $\rho$ (Lemma 1 of
the Streaming proof), and none of them is a call that a memo answers. The
count follows by summing over the positions from $c_k$ to $n$. (3) is (D6),
which keeps the values of iterations $1$ to $k$, and (A) of the Streaming
proof. $\square$

The Linear Cost proof states its other counts of the evaluations of a parse
from its start rule: the activations of the scanning sources, the
evaluations of the rules that are not memoized, the growth steps and the
values. A pass from a checkpoint is no such parse. Its first step is the
step after iteration $k$ of $\rho$ (D6), in the frame that the strict pass
left. Condition **(Q)** is that those counts hold of the evaluations of the
pass with the $n - c_k + 1$ positions from $c_k$ on in place of the $n + 1$
positions of the input:

> the evaluations of the pass, apart from the action of the start rule,
> cost at most $B(K_c, L_c, n - c_k)$.

Three facts support it, and they are not a proof. No expression on the way
from the body of the start rule to $\rho$ continues after a failure
((T) of the Streaming proof), so the pass enters no unit of the recovery
program again that began before the checkpoint. Every unit that it
evaluates begins at or after $c_k$ and is a unit of the recovery program,
which meets the conditions under (A-r). And the memo and the records of the
pass bound its evaluations at each position as those of a parse do (claim
2). The frame of the checkpoint holds values that the strict program built,
and the $K$ and $L$ of the pass count the variables of that frame, so the
bound is stated with $K_c$ and $L_c$ and not with those of a parse from
scratch.

The action of the start rule in a batch pass from a checkpoint is evaluated
once, over a frame that holds values of both passes: the values of
iterations $1$ to $k$ and the captures before $\rho$, which the strict
program built, and the values that the pass builds from $c_k$ on. Neither
program builds that frame in a parse from scratch, so the Linear Cost
theorem on either program does not bound the evaluation as it is stated.
Condition **(V)** is the bound that the proof of
[Lemma 6 of Linear Cost](linear-cost.md#lemma-6-values-and-copies) gives for
one evaluation of an action, read on that frame:

> the action of the start rule costs at most a constant times
> $L_c + 1 + n + C_s + C_q$, where $C_s$ is the cost of the strict pass and
> $C_q$ that of the other evaluations of the recovery pass.

What supports it is not a proof either. The two programs run the actions of
$G$, since an inert `#recover` changes no action, so every component of
the frame is built by an action of $G$ over a match that lies inside the
input, and under (A-s) and (A-r) those actions meet conditions 1 and 4. The
proof of that lemma bounds each operation of an action by a constant times
its $\rho$ plus $L$, where $\rho$ counts the input that the operation
reads and the iterations of the repetitions of the evaluations that it
reads. Here the input is at most $n$, and each iteration is an activation
of the pass that made it, which its cost counts, so $\rho$ is at most
$1 + n + C_s + C_q$. But that lemma and
[Lemma 11 of Linear Cost](linear-cost.md#lemma-11-sizes), which gives the
sizes that it uses, are proved of the values of one parse of one program,
by an induction on its matches, and they are not proved of a list whose
elements two programs built.

The conversion of the result is no cost of the pass. It is work that counts
no unit, at most a constant for each event that built a part of the value
([Compute Units](../runtime/parsing.md#compute-units)), and those events
are events of the strict pass or of the recovery pass.

### Theorem 8 (Cost of the Recovery Pass)

Let (A-r) hold. Let $K_r$ and $L_r$ be the $K$ and $L$ of the recovery pass from
the beginning of the input that reads no strict entry and that no limit,
cancellation or error of the reader ends, and $K_c$ and $L_c$ those of such a
pass from the checkpoint, on which (Q) and (V) are read here. $K$ and $L$ are
those defined with $B$. A pass that takes strict entries can build fewer values
and record fewer sites, so its own $K_R$ and $L$ can be smaller, and the bounds
are not stated with them.

1. A recovery pass from the beginning of the input that finds no strict
   entry costs at most $B(K_r, L_r, n)$.
2. In a batch parse and a stream, a recovery pass from the beginning of the
   input that takes strict entries as (D3) says costs at most
   $B(K_r, L_r, n)$ too, with a constant $c$ that does not depend on what the
   strict memo holds.
3. Given (Q), a recovery pass of a stream from a checkpoint at
   $c_k$ costs at most $B(K_c, L_c, n - c_k)$. Given (V) besides, that of a
   batch parse costs at most a constant times $B(K_c, L_c, n) + C_s$, where
   $C_s$ is the cost of the strict pass. Without (V) the cost of the action
   of the start rule in that pass has no bound here.

Under the same conditions the units of the pass are at most a constant times
these bounds, and those of a stream add the total length of its texts. A
recovery pass that inserts has no bound from the Linear Cost theorem. It is
outside the classes of [Classification](../runtime/parsing.md#classification),
and only the limits of Theorem 9 bound it.

*Proof.* (1) The pass is a parse of $G$ from scratch with recovery on, on
the recovery program (Theorem 2), with fresh records (D3). The [Linear Cost
theorem](linear-cost.md#theorem-linear-cost) bounds it under (A-r).

(2) Let $\mathcal{F}$ be the pass of part 1 on the same input. By Theorem 11 the
pass makes the steps of $\mathcal{F}$, except that at some calls it takes a
strict entry where $\mathcal{F}$ evaluates the call. Such a call costs a lookup
of the strict memo and at most one store, at most a constant times the cost of
the call and its key, which $\mathcal{F}$ counts too. At a miss the pass adds
one lookup of the strict memo to a call that $\mathcal{F}$ makes, at the same
cost. So the cost of the pass is at most a constant times that of $\mathcal{F}$,
which part 1 bounds. Where a limit, a cancellation or an error of the reader
ends the pass, the same holds of its steps up to that point, by the induction of
Theorem 11. An error of the reader or a limit that would end $\mathcal{F}$ earlier does
not matter: take for $\mathcal{F}$ the pass on the same input with no limit.
$\mathcal{F}$ reads no entry that it did not store, so (S) is not needed.

(3) By Theorem 11 the cost of the pass is at most a constant times that of the
pass from the same checkpoint that reads no strict entry, as in (2). For that
pass Lemma 6 gives the memoized evaluations, and (Q) the other counts, which
is the bound of a stream. In a batch parse the pass evaluates the action of
the start rule besides (Lemma 6, claim 3). With $C_q \le B(K_c, L_c, n - c_k)$,
(V) bounds it by a constant times $L_c + 1 + n + C_s + B(K_c, L_c, n - c_k)$,
and $B(K_c, L_c, n)$ is at least $c (L_c + 1)(n + 1)$ and at least
$B(K_c, L_c, n - c_k)$.

The units follow from the rows of Compute Units as in Theorem 7, by Lemma 19
of Linear Cost for the pass that reads no strict entry, given (Q) where the
pass starts at a checkpoint. A call that the strict memo answers counts in the
rows of the calls and of their keys, which the cost counts. $\square$

### Theorem 11 (Adoption)

Consider the recovery pass of a parse that is no Document, on a given input,
from a given start, the beginning of the input or a checkpoint (D6). Let
$\mathcal{D}$ be that pass, which takes strict entries as (D3) says, and
$\mathcal{F}$ the same pass when it reads nothing of the strict memo. Let
neither be ended by a limit (`Compute`, `Memory`, or the nesting limit), a
cancellation or an error of the reader, and let nothing be released under
`Memory` during them. Then $\mathcal{D}$ and $\mathcal{F}$ have the same
outcome, up to which nodes of the result are one stored node
([Identity](../runtime/nodes.md#identity)), end with the same memo and the same
records, and

$$U_{\mathcal{D}} = U_{\mathcal{F}} - \sum_{e} u(e),$$

where $e$ ranges over the evaluations of $\mathcal{F}$ that $\mathcal{D}$
replaces by an adoption or a deferred answer, and $u(e)$ is the units of the
evaluation, without the call and its key. The pass may insert or not, and the
program may have left recursion.

*The state.* Besides the input, a step of a pass reads: the position, the
environment, the values, the expectations and the examined range of the
evaluations in progress; the insertion state and the recovered errors; and
what the pass keeps for later calls, which is

- (A1) for each variant of a memoized rule in an ordinary parse, its counts of
  calls and of repeated calls and the positions where it was called;
- (A2) the memo, each entry with its key, result, lookahead state and the
  growths that it records, and what a context of growths keeps: results, those
  recorded for the end of a step, and the outcomes of observed lookaheads;
- (A3) in a pass that does not insert, the records of skip runs, run sites and
  scan sites, and for each site what decides whether it keeps records. A pass
  that inserts keeps none;
- (A4) which values are one value, built once. In a parse only the comparison
  of growing results reads it
  ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)).

The proof takes this list from the specification. A new kind of state that
one evaluation leaves for a later one would have to be added to it, and to the
definition of a quiet rule.

*Claim 1 (a quiet evaluation leaves nothing behind but its result).* Let
$\mathcal{F}$ evaluate the body of an adoptable rule $A$ for a call of key
$\kappa$. The evaluation changes (A1), (A2) and (A3) only by the store of its
own result, if it stores. It reads none of them. So its units and its outcome
are functions of $\kappa$, the lookahead state and the input.

*Proof of Claim 1.* Every call inside the evaluation is of a rule that the pass
does not memoize: a call of a memoized rule would stand in the body of $A$ or
of a rule reached through calls of unmemoized rules, which (D3) excludes. An
unmemoized rule has no counts, no positions and no entries. $A$ is on no
left-recursion cycle. Otherwise that cycle has a leader; every leader is
memoized; and following the left calls of the cycle from $A$ reaches a first
memoized rule, the leader at the latest, which may be $A$ itself, through a
call that stands in one of the bodies that (D3) reads. So the call is
in no context of growths, since only the growths of its own cycle form its
context, and no call inside it reads a growing result. It keeps nothing in a
context, and $\mathcal{F}$ stores its result as an ordinary entry that records
no growth. When the pass does not insert, the evaluation meets no repetition,
and skip runs, run sites and scan sites are all repetitions, so it neither
reads nor changes (A3); when the pass inserts there is no (A3). $A$ is
pass-independent, so the evaluation reads no insertion state, attempts no
insertion and recovers no error: no `#recover` that it reaches is fallible
(Lemma 2). The events that remain are advances of terminals, calls, values,
comparisons and visits, whose units the specification fixes by the steps of the
evaluation ([Compute Units](../runtime/parsing.md#compute-units)). An
alternative skipped by the next character counts what its evaluation counts.
$\square$

*Claim 2 (one value).* In a program whose recovery analysis has a
left-recursion cycle, take an evaluation of $\mathcal{F}$ that
$\mathcal{D}$ replaces, the value $v$ that it builds, and the value $v'$ of
the strict entry. Then neither $v$ nor $v'$ shares a composite with a value
that the evaluation did not build, and each adopted strict entry is adopted
once.

*Proof of Claim 2.* A deferred answer in such a program returns no value, so
take an adoption. The composites of a value are built by the evaluation that
returns it, taken from the results of calls that the memo answers, or taken
from a record. Neither the evaluation of $\mathcal{F}$ nor, by the last
condition on an adoptable rule, that of the strict pass has a call that a memo
can answer or a repetition. A variable holds an int, a string or a bool
([Variables](../language/predicates.md#variables)), so reading one brings in
no composite, and the comparison reads those three by `==`. The strict entry is
adopted only when the memo of $\mathcal{D}$ has no entry of $\kappa$. The
adoption stores one, and the only stores that drop entries are the commits of
a stream or of a parse from a reader, which make no later call at the
positions of the dropped entries. So no second adoption of $\kappa$ occurs.
The values that a checkpoint keeps from the strict pass are in the frame of the
start rule, which only its own action reads, and both passes hold the same ones.
Another strict entry whose value holds $v'$ is of a rule whose evaluation
answered or made the call of $A$. The strict program memoizes $A$, as it
memoizes each rule that the recovery program memoizes and that has a strict
identity, so that rule is not quiet in the strict program and is not
adoptable. $\square$

*Proof of the theorem.* By induction on the steps of $\mathcal{D}$, with the
invariant that $\mathcal{D}$ and $\mathcal{F}$ are at corresponding steps in
states that are equal but for the names of values, under a one-to-one map of
composites that keeps their contents and their parts. Both passes start in the
same state (D3, D6). A step that takes no strict entry reads nothing of the
strict memo that changes it, so it is the same step in both and keeps the
invariant: the counts and the choice to defer are those of $\mathcal{F}$ by
(D3), and a lookup finds the same entry, since the memos are equal.

*Adoption.* The call has key $\kappa$ and lookahead state $\lambda$.
$\mathcal{D}$ and $\mathcal{F}$ have counted the call and marked its position
before the lookup, and neither memo holds an entry of $\kappa$. So
$\mathcal{F}$ evaluates the body and stores the result, by the hypothesis of
an adoption. The strict entry is sound for the pass (Lemma 2) and answers the
call, so its outcome is $F(\kappa, \lambda)$, as is that of the evaluation;
the examined ranges are equal by Lemma 2. Inside a lookahead the expectations
of an entry are not read, so a strict entry stored outside one may record some
that the evaluation does not. By Claim 1 the evaluation of $\mathcal{F}$
changes nothing else, and by (D3) $\mathcal{D}$ stores the same entry, for the
same $\lambda$ and with no recorded growth. If there is a cycle, extend the map
by the composites of $v$ and $v'$, which are new on both sides by Claim 2. If
there is none, no growing result exists and nothing reads (A4). $\mathcal{F}$
counts the call, its key and $u(e)$, and $\mathcal{D}$ the call and its key.

*Deferred answer.* $\mathcal{F}$ evaluates the body and stores nothing, and by
Claim 1 it changes nothing. $\mathcal{D}$ changes nothing either, and the
outcomes agree as above. The returned value can be handed out again by a later
adoption of $\kappa$, where $\mathcal{F}$ builds two values. (D3) allows a
deferred answer only where the program has no cycle, so that nothing in the
parse reads (A4), or where the call returns no value. The caller of the parse can
see the difference: two `Node` values of the result can be equal where those
of $\mathcal{F}$ are not. No unit depends on it, and every backend takes strict
entries at the same calls.

*Skips.* A skip by the next character in $\mathcal{F}$ counts, marks and stores
what the evaluation of the alternative would. Let the first call on the way
that takes a strict entry in $\mathcal{D}$ be the call $x$ of an adoptable
rule. Up to $x$ the two skips do the same. Beyond $x$, $\mathcal{F}$ passes
calls inside the evaluation of $x$, all of unmemoized rules by Claim 1, and
counts one unit for each, which is $u(x)$: the evaluation fails at its first
terminal, advances over nothing and builds nothing. The strict entry of
$x$ is a failure at the position whose expectation is that terminal's, by
soundness, so $\mathcal{D}$ ends with what $\mathcal{F}$ records. The stores
on the way back, for the calls outside $x$, are the same, and the store for
$x$ is that of an adoption or none for a deferred call. A parser that
evaluates the alternative instead is covered by the cases above.

*Commits.* A stream and a parse from a reader drop entries and records by
their positions, and equal states drop alike. $\square$

So $U_{\mathcal{D}} \le U_{\mathcal{F}}$. Since the units of a prefix of
$\mathcal{D}$ are at most those of the corresponding prefix of $\mathcal{F}$, a
batch pass is not stopped by a `Compute` limit under which $\mathcal{F}$
completes. The theorem claims nothing of the profile of an observed parse,
which counts evaluations, nor of the memory of the two passes: $\mathcal{D}$
holds strict entries that $\mathcal{F}$ does not. The hypothesis on releases
is needed for equality alone: strict entries that are released turn adoptions
into evaluations of $\mathcal{F}$, so the pass still counts between
$U_{\mathcal{D}}$ and $U_{\mathcal{F}}$, with the evaluations still replaced
in the sum.

*Why an adoptable rule is quiet.* If a batch pass answered every
pass-independent call from the strict memo, both ways in which an evaluation
serves a later one would make it count more than $\mathcal{F}$. These cases
are hand traces.

- *A hidden entry.* Take the grammar

  ```text
  rule prog = (pre / item)* $$
  rule pre  = "@" #recover(skip=&k k ";")
  rule item = stmt #recover(skip="+" &k k [^;]* ";")
  rule stmt = a "!" ";" / a "?" ";" / w ";"
  rule a    = ("+" k / "-") => 1
  rule k    = w "_"?
  rule w    = [a-z]+
  ```

  and the text `zz;-?;+abcdefgh%;`. The strict pass stores `a` at 6 and
  leaves the first evaluation of `k` at 7 without a result. $\mathcal{F}$
  evaluates `a` at 6, which stores `k` at 7 outside a lookahead, and the skip
  of `item` finds it twice. A pass that takes `a` at 6 from the strict memo
  evaluates `k` at 7 twice, inside the lookahead and outside. With $L$ the
  length of the identifier it counts $L - 3$ more than $\mathcal{F}$.
- *A hidden walk.* When the strict memo answers two calls whose evaluations
  walk one scan site over the same input, the site stays cold in the pass and
  turns hot in $\mathcal{F}$. Two later walks over $L$ characters then count
  $2L$ where $\mathcal{F}$ counts $L + 16$.

### Theorem 12 (the Recovery Pass of a Document)

Take a Document with recovery enabled and its recovery pass (D8).

1. **The strict memo is left as it was.** Every lookup of the strict memo, by
   this pass or by a later strict pass, finds after the recovery pass what it
   would have found without it. So take a Document with recovery off that
   receives the same edits and parses, where the start rule has no `#stream`
   repetition, every recovery pass completes or stops at the limit of missing
   tokens, and no memory limit, `Compute` limit or other fatal stop ends a
   parse of either Document. Then every strict pass counts the units
   of the parse of that Document.
2. **Evaluations.** Let the pass not insert. The body of a rule that an
   ordinary parse memoizes is evaluated in it, outside growth steps and
   contexts of growths, at most once in each lookahead state for each variant,
   position, binding level and combination of the values of the variables that
   the rule reads: at most twice in all.
3. **Cost.** Let (A-r) hold and let the records of the pass be exact. Given
   (S), the pass costs at most $B(K, L, n)$, where, as defined with $B$, $K$ is
   the greatest of the $K$ of Classification for the text on the recovery
   program, the $K_R$ of the pass and the $K_T$ for the text on the recovery
   program, and $L$ is that of the pass. Given (S), its
   units are at most a constant times that bound. The constant does not
   depend on what the two memos hold.
4. **Uncounted work.** Besides the Document units of
   [Lemma 12 of Linear Cost](linear-cost.md#lemma-12-document-units) for the
   recovery memo, the pass does for each of its calls at most one read of the
   strict memo: at most 32 comparisons of keys, 128 pending edits and one
   shift. A backend that copies reused values makes, in place of the shifts, one
   copy for each stored value and distance in the pass, and one read can copy a
   whole value. The removals of lagging strict entries come to at most the
   number of the entries that the strict memo retains; where a backend does not
   remove them, each read passes the lagging entries of its chain again.
5. **No comparison.** The pass can count more than a recovery pass from the
   same recovery memo that reads no strict entry, and more than the recovery
   pass of a parse of the text from scratch.

*Proof.* (1) By (D8) the pass stores nothing in the strict memo, stamps no entry
as found and applies no edit to one in place. It may unlink entries that lag
behind by more than 128 edits. The lag of an entry only grows until a strict
pass finds or replaces it, and no lookup finds one that lags, nor counts it
among the 32 entries that it compares. So the entries that lookups compare,
their order and what they answer are unchanged. For the second claim, by
induction over the parses, the two Documents hold the same strict memo and the
same records of runs, up to lagging entries: they apply the same edits to them,
and the strict pass is the parse with recovery off (Lemma 1 and the proof of
Theorem 1) on that memo. A pass that stops at the limit of missing tokens keeps
the strict memo (D8), and a parse whose recovery pass a fatal stop ends would
drop it, which the hypothesis excludes. With a `#stream` start rule (D8) the
strict pass evaluates a start call that a failure entry would answer, which
counts more and finds entries that the other Document does not look up.

(2) Take such an evaluation of a call of key $\kappa$ in state $\lambda$. A
Document defers nothing, so it stores its result in the recovery memo, joined
with an entry of $\kappa$ found there, and the entry answers every later call
of $\kappa$ outside contexts of growths in state $\lambda$ or a greater one.
No store narrows it, no edit comes during a pass, a lookup of a rule
that an ordinary parse memoizes finds the entry however long the chain is, and
a recovery pass releases none of its entries. The pass looks up the recovery
memo first. So there is no second evaluation of $\kappa$ in state $\lambda$,
whatever the strict memo holds.

(3) The entries that the pass finds in the recovery memo are sound (Theorem
4), and so are those of the strict memo (Lemma 2), after the pending edits by
Lemma 2 of the [Documents proof](documents.md). So by the argument of claim 2
of Lemma 5, each call that the pass makes is the counterpart of a call of the
reference parse of the recovery program on the text. An answer evaluates no
body and costs a call and its key. The Linear Cost theorem covers a Document
parse, which answers calls from entries of earlier parses in its one memo, and
(S) is that its counts hold with the answers of the strict memo too. Part 2
gives the count of its Lemma 3. A strict entry adds to that reading one point,
which (S) has to cover here: the claim *Answered calls* of that proof does not
hold of it as stated. A strict entry of $\kappa$ can answer a call, and a
later call in a context of growths, whose leaders the strict entry does not
record, can store an entry of $\kappa$ inside a lookahead in the recovery
memo. A call of $\kappa$ after that, outside contexts and lookaheads, finds an
entry that does not answer it, and (D8) evaluates it. By part 2 this happens
at most once for each $\kappa$ and state. It needs a rule on a left-recursion
cycle. The units follow by Lemma 19 of that proof, which (S) includes.

(4) A call makes at most one lookup of each memo. The bounds of a read are
(D8). The number of calls is within the bound of part 3. An unlinked entry
leaves its chain for good.

(5) By the two hand traces that follow. $\square$

- *Against the pass from the same memo.* Take the grammar of *A hidden entry*
  above in a Document of the text `zz;-?;+abcdefgh!%;` followed by `zz;zz;`. In
  the first parse the strict pass fails at 6. The recovery pass takes `stmt` at
  6 and `k` at 7 from the strict memo and stores `item` at 6. Make 99 edits in
  the last statement, and one that replaces `%` by `%`. It drops `item` and
  `stmt` at 6, which examined it, and keeps `a` at 6 and `k` at 7. In the next
  parse the strict pass evaluates `stmt` at 6 and finds `a`, so it does not
  look up `k`. The recovery pass reads `k`, which leaves its lag, and stores
  `item` at 6. Make 99 more edits in the last statement, and one that replaces
  the `;` at 17 by `;`, which drops `item` at 6 from the recovery memo alone.
  In the next recovery pass the strict entry of `stmt` at 6 lags by 100 edits
  and answers its call, and that of `k` at 7 lags by 200 and is not found. The
  skip evaluates `k` twice, inside the lookahead and outside. Without the
  strict memo the pass evaluates `stmt`, and in it `a` and `k` once, outside a
  lookahead, and the skip finds `k` twice. With $L$ the length of the
  identifier, the difference is $L$ less a few units for the bodies of `stmt`
  and `a`.
- *Against a parse from scratch.* Take

  ```text
  rule prog  = item* $$
  rule item  = stmt #recover(skip=[^;]* ";")
  rule stmt  = &probe body => 1
  rule probe = w "?" / "a" w "!"
  rule body  = w "?" ";" / "a" w "!" ";"
  rule w     = [a-z]+
  ```

  and 24 times `a`, then `!;=;`, then $L$ times `b`, then `?;`, in the first
  parse of a Document. The recovery pass from scratch walks the letters of the
  first statement twice in each lookahead state, so the scan site of `w` is hot
  at the last statement, which counts about $L + 16$. The Document takes the
  first statement from the strict memo, the site stays cold, and the last
  statement counts about $2L$. The first statement costs the parse from scratch
  about 100 units, so the Document counts about $L - 116$ more.

### Theorem 9 (Cost of a Parse With Recovery Enabled)

Let $U_s$ and $U_r$ be the units of the two passes, $B_s$ the bound of
Theorem 7 on $U_s$ and $B_r$ the bound of Theorem 8 on $U_r$, each under
the conditions of its theorem.

1. **A valid input** counts $U_s \le B_s$. It counts no insertion attempt and
   no recovery, in every insertion mode.
2. **An invalid input** counts $U_s + U_r \le B_s + B_r$: at most two full
   evaluations of the input, the strict pass on the strict program and the
   recovery pass on the recovery program. In a batch parse whose recovery
   pass resumes at a checkpoint, $B_r$ is the bound of part 3 of Theorem 8,
   which is given (V) and grows with the cost of the strict pass: the pass
   evaluates, besides the input from the checkpoint on, the action of the
   start rule over the values of both passes. Without (V) that parse has no
   $B_r$, and only the limits of items 3 and 4 bound its recovery pass.
3. **An explicit compute limit** $\ell$ covers the sum. The parse stops
   exactly when $U_s + U_r$ exceeds $\ell$, in either pass, and counts at
   most $\ell$ plus the overshoot of the
   [Interruptions theorem](interruptions.md#theorem-interruptions).
4. **The default budget** applies to each pass. Let $D_s$ be the default of
   the parse with recovery off and $D_r$ that of the recovery pass in its
   mode ([Default Limits](../runtime/parsing.md#default-limits)). The strict
   pass stops exactly when $U_s$ exceeds $D_s$, and the recovery pass exactly
   when $U_r$ exceeds $D_r$. So a parse under the default budget counts at
   most $D_s + D_r$ plus one overshoot for each pass. A strict pass with
   $B_s \le D_s$ and a recovery pass with $B_r \le D_r$ are never stopped.
5. **The work of a generated Go parser** is at most a constant times
   $1 + U_f + U_s + U_r$, given (F2) below, where $U_f$ is the units of the
   strict pass up to the event at which its fast tier gave up, and $0$ when
   it did not. So it is two full evaluations and one abandoned prefix of a
   strict pass, and $U_f \le U_s \le B_s$. The units of the parse are
   $U_s + U_r$: the abandoned prefix counts none, and neither do the
   evaluations that build the values of handed-over entries (D5).

*Proof.* (1) is Theorem 1 with Theorem 7. (2) is Theorem 2, or Theorem 3 for
a pass from a checkpoint, with Theorems 7 and 8. The driver counts nothing
(D4). (3) and (4) are Theorem 6, which gives the decision and the overshoot
for the sum under an explicit limit and for each pass under the default
budget. A pass whose units stay within its default is not stopped by it.
(5) The units of the parse are those of (1) or (2), by (D5) and (F). The
work of a pass that counts its events is at most a constant times its units
plus one, since every other piece of work is at most a constant for each
event ([Compute Units](../runtime/parsing.md#compute-units)). Two pieces of
work count no units: a run of the fast tier that gives up, after which the
parse runs again in the exact tier, and the evaluations that build the values
of handed-over entries (D5). (F2) bounds both. $\square$

**(F2) Work that counts no units.** The proof takes as a second obligation
of the generated Go parser two properties of the work that (D5) leaves out of
the units. Its conformance tests check what a result shows of them, the
events and the values, as they check (F). The bounds on work, a constant
times the units and at most once in a parse, are properties of the
generated code that no result shows, and the tests do not check them.

- A run of its fast tier that gives up has performed, up to that point,
  events of the strict pass of its exact tier in their order, and has done
  work of at most a constant times one plus their units.
- The value of a handed-over entry is built at most once in a parse. The
  evaluation that builds it makes only steps of the evaluation of the strict
  pass that stored the entry, and takes the value of a call inside it that
  has a handed-over entry from that entry.

The second property bounds the work of building the values by a constant
times $1 + U_s$. By (F) each handed-over entry was stored by one evaluation
of the strict pass. Give each such evaluation the steps that it makes
outside the evaluations inside it that stored a handed-over entry. These
parts are disjoint, so their units add up to at most $U_s$. The evaluation
that builds the value of an entry makes only steps of the part of its entry:
at a call inside it that has a handed-over entry it takes that entry's value,
which is built once, and builds nothing of that call again. A call inside it
without a handed-over entry was evaluated in the strict pass by the
evaluation that stored the entry, since no entry answered it, so its steps
are in the same part. So all the values together take work of at most a
constant times the units of the parts, plus a constant for each entry, and
each entry counted a unit when it was stored or answered. Without the
property, a call that the recovery pass answers from one handed-over entry
many times could repeat the work of its evaluation each time.

The default budget of a pass is not derived from these bounds. Where a
default is derived from a class, it is the budget that
[Classification](../runtime/parsing.md#classification) gives the start
rule, which that section reports and does not apply. It then holds for the
strict pass, whether the parse inserts or not, and for a recovery pass that
does not insert. Where the grammar with recovery alone is classified, it is
the budget of $G$; that it is at least the budget of $G^k$ with the strict
program is not shown, as the remark after Lemma 4 says. Where the strict
program is classified as well, each of its constants is the larger of those
of the two programs, so it is at least the budget of the program of each
pass. A recovery pass that inserts has no class and keeps the general
default.

### Theorem 10 (Memory)

Write $M_0$ for the memory count of the parse with recovery off, and $X$ for
what the parse keeps only for a possible recovery pass (D4). $X$ has two
kinds of parts. The **caches** are the strict entries that a reader parse
retains beyond those of the parse with recovery off (D6) and, in a Document,
the recovery memo (D8). The **resume state** is the input that a reader of
chunks retains (D6) and the checkpoint of (D6). A source with a size retains
no input: its recovery pass reads the input again.

1. **The strict pass.** During the strict pass the count is $M_0$ plus the
   parts of $X$ that are held. A memory limit stops the strict pass exactly
   when it stops the parse with recovery off, at the same check. So a memory
   stop of the strict pass is judged against $M_0$, and $X$ never stops a
   strict pass.
2. **What is kept for the recovery pass.** An observation of the strict pass
   that finds the count above the limit releases parts of $X$ first. After a
   release of caches the recovery pass still runs, and returns what it
   returns with them. After a release of the resume state no recovery pass
   runs. A recovery pass that runs starts with what is held of $X$ counted,
   and stops with the memory limit at an observation that finds its count
   above the limit.
3. **The peak of a batch parse** that is no Document is the larger of two
   counts: the peak of $M_0 + X$ in the strict pass, and, during the recovery
   pass, the strict entries of adoptable rules (D3) that are held, the
   resume state, in a parse of a `#stream` start rule the values of
   iterations $1$ to $k$, the storage of the strict pass that these values keep
   alive, counted once, and the storage of the recovery pass.
4. **In terms of the cost.** For such a parse the peak is at most a constant
   times $C_s + n$ for a valid input and, when the recovery pass does not
   insert, $C_s + C_r + n$ for an invalid one, where $C_s$ and $C_r$ are the
   costs of the passes. Theorems 7 and 8 bound them under their conditions,
   (V) among them for a batch pass from a checkpoint. The bounds of
   Theorem 8 hold of a recovery pass that runs after a release of caches. A
   recovery pass that inserts has no such bound: the specification bounds
   the memory of a parse with missing-token insertion neither by its cost
   nor by the input.
5. **A stream** holds, in its strict pass, what the Streaming proof's
   [memory theorem](streaming.md#theorem-memory-of-a-stream) bounds, and one
   checkpoint. In its recovery pass it holds what that theorem bounds for the
   steps after the checkpoint, the strict entries at or after $c_k$ that the
   strict pass held when it failed, and that checkpoint. A Document holds its
   two memos.

*Proof.* (1) and (2) are (D4) and the memory part of Theorem 6: the strict
pass observes its memory at the checks of the parse with recovery off, an
observation above the limit releases parts of $X$ first, which no step of
the strict pass reads (Theorem 1), and rule (O) of the Interruptions proof
then decides on $M_0$ as it does for that parse. A released cache is a set
of sound entries less some of them, which is sound. The recovery pass of a
Document then starts from a sound table (Theorem 4), and that of a reader
parse finds fewer strict entries and evaluates the calls that they would
have answered, with the same outcomes by Lemma 2 and the memoization
theorem. Only the units of the pass can differ. A parse that released its
retained input or its checkpoint cannot resume, and runs no recovery pass
(D1, D4). (3) In a batch parse the storage of the strict pass, apart from
the entries of adoptable rules, is released before the recovery pass
starts (D3), and (D6) keeps the values of iterations $1$ to $k$. The strict
entries that a reader parse retains are entries of adoptable rules
(D6), so they are among the entries that the recovery pass may read. So
during the recovery pass the count holds those, the resume state, the storage
that the values of both keep alive (D3), and what the recovery pass takes into
use. (4) The memory that a parse without missing-token insertion allocates is
at most proportional to its cost plus the input
([Cost](../runtime/parsing.md#cost)); a parse with it is the exception
that the specification states there, so the item leaves out a recovery
pass that inserts. That holds of each pass: the strict
pass is a parse of $G^k$ (Lemma 1), and the recovery pass builds each memo
entry, node and value by a step that its cost counts. The strict entries
that the recovery pass may read, those that a reader parse retains included,
and the values of iterations $1$ to $k$ were built by steps of the strict
pass, and so was all value storage that they keep alive, so together they take at
most a constant times $C_s$. The retained input is at
most $n$ units. The checkpoint holds a constant number of entries of the
start rule's frame, with values that the frame already holds, and in a
reader parse the start of that frame and of each capture, group, `@error`
label and `@diagnostic` attribute of the start rule that is open at $c_k$,
each with its line and column: at most as many as the start rule's body nests, a constant of the
grammar, each of constant size (D6). Theorem 8
bounds a recovery pass whatever the strict memo holds: part 1 is the pass
that finds no strict entry, and the constant of part 2 does not depend on
the entries that it finds. So it bounds the pass after a release of caches.
(5) The strict pass of a stream is the stream parse of $G^k$ (Lemma 1), to
which the memory theorem applies. Lemma 6 of the Streaming proof, which that
theorem rests on, is an induction on the commits that reads the state of the
stream through its rule (P), its Lemma 1 and the open evaluations. So it
holds of the commits after the checkpoint and of the memo of the recovery
pass, as Lemmas 2 to 5 of that proof do in the proof of Theorem 3. The
induction starts at the checkpoint: the pass has no entries, slots or
records of its own there, and measures the $W = 1024$ units to its first drop from
$c_k$ ([Memory](../runtime/streaming.md#memory)). So Lemma 6 holds of it with
$b = c_k$ before that drop, in place of $b = 0$, and the window
$c - W < b \le c$ is the same. The
strict entries that the recovery pass may read are those at or after $c_k$
(D3), which the strict pass held when it failed. The stream keeps the
checkpoint of its last commit and no other (D6), and the input from the
commit point on is input that the strict pass holds already. A Document
keeps the strict memo and the recovery memo (D8). $\square$

The recovery memo of a Document is built by its earlier recovery passes, so
no cost of the current parse bounds it. It is a cache: a Document releases
its entries under a memory limit and keeps recovery on (D4), and the
recovery pass that follows is within the bound of Theorem 12, which does not
depend on what the recovery memo holds. The bound of
item 5 with insertion requires that a commit drop the insertions before the
commit point, as the Streaming proof states.

### What Remains

- *(C3) Lemma 16.* [Lemma 16](linear-cost.md#lemma-16-errors-of-an-outcome),
  on the recovered errors of an outcome, applies to the recovery pass. The
  strict pass records no recovered error.
- *(C4) Documents.* The bound of [Document Reparse
  Cost](document-reparse.md) is stated without insertion. By Theorem 1 it
  covers the strict pass of every Document, whether it inserts or not, with
  the parameters of $G^k$ and under the assumptions of that proof. For the
  recovery pass, Theorem 12 gives a bound given (S), which is open. No theorem
  of this proof compares the units of a pass of a Document with those of a parse
  from scratch, and none uses such a comparison.

## What the Proof Does Not Show

- That each backend follows (D1) to (D8) is its conformance, and so are (F)
  and (F2).
- Reader parses rest on the rules of the runtime that the [Reader Input
  proof](reader-input.md#rules-of-the-runtime) names.
- A Document parse whose recovery pass inserts is covered only as far as the
  Documents theorem covers insertion.
- A stream is covered within the scope of the Streaming proof. The bound on
  what it holds with insertion requires that a commit drop the insertions
  before the commit point, as that proof states.
- The bounds of *Cost* rest on the Linear Cost theorem and on its premises
  (P), of which no implementation meets the threshold entries. Theorem 7 under
  (L) and parts 1 and 2 of Theorem 8 add no condition to it. Part 3 of Theorem
  8 is conditional on (Q), and the cost of a Document's recovery pass in
  Theorem 12 on (S). The bounds on units have the conditions of the bounds on
  the cost.
- The cost of the action of the start rule in a batch pass that resumes at
  a checkpoint is not bounded: it is the condition (V), on which part 3 of
  Theorem 8 for a batch parse, item 2 of Theorem 9 for that parse and the
  bound of $C_r$ in item 4 of Theorem 10 depend.
- That the generated Go parser meets the bounds on work of (F2) is not
  checked by a comparison of results.
- That the strict pass is linear whenever $G$ is Linear is shown where the
  two analyses have the same cycles (Lemma 4), under (P). Where a left call in a skip
  is on a cycle it is not shown, and Theorem 7 then also rests on (M).
- That the budget derived for the strict pass is at most the budget of $G$
  is not shown.
- A recovery pass that inserts has no linear bound, and no bound of its
  memory by its cost and the input (item 4 of Theorem 10).
