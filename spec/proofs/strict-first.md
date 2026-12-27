# Strict-First Recovery

Arata Furukawa · Last revised 2026-12-27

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
proofs, applied to each pass on its own. The proof then outlines, as a
statement still to be proved, the linear bound on the cost of the two passes
(*Cost*).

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
  literal is an ordinary literal and does not make a rule pass-dependent. A
  lookup of a call of a pass-independent rule checks the recovery pass's own
  memo first, and then the strict pass's memo under the rule's **strict
  identity**, its identity in the strict program, which names the same rule
  of $G$: in a batch
  parse and a Document parse every entry of the strict memo, and in a stream
  the entries at positions at or after the commit point of (D6), which are
  the entries that the stream still holds. A lookup of any other rule, or of a rule that has no identity in the strict program, checks its own memo only.
  An answer from either memo counts the units of a memo hit. No result that
  (D) of the [memoization proof](memoization.md#setting) keeps in a context
  passes from one pass to the other. In a batch parse the storage of the
  strict pass, apart from those entries, is released before the recovery pass
  starts. The recovery pass starts at the beginning of the input, except as
  (D6) states.
- **(D4) Units and checks.** An inert `#recover` counts the units of its
  expression and no unit of its own, whether its expression matches or
  fails, on every backend; its node adds the constant of work of a node.
  The driver counts no event of its own. A strict pass that fails builds
  its syntax error and counts it, as a failed parse does. A recovery pass
  that fails with a syntax error builds no final error of its own and
  counts none; the errors that it recovered before were counted as they
  were built. The compute counter of the recovery
  pass continues from that of the strict pass, and a limit that the options
  give holds for the sum. The default budget, which a zero `Compute`
  selects, applies per pass: each pass is stopped when its own units exceed
  the default budget of a parse of its mode
  ([Default Limits](../runtime/parsing.md#default-limits)), and an explicit
  limit is not per pass.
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
  rules (D3). A reader parse releases the strict entries that it retains
  (D6) in the same way, and recovery stays on: they are a cache, and its
  recovery pass evaluates the calls that they would have answered. Any other
  part, the input that a reader of chunks retains and the checkpoint, is
  released as a whole, and the release lowers the count. Then the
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
  exact tier $E_s$, the units of the pass and its entries of pass-independent
  rules under their strict identities. Each entry holds the extent of a
  match or a failure, without a value: whether the call matched, its end,
  its farthest failure and its examined range. The exact tier then runs only
  the recovery pass. A call of that pass answered from a handed-over entry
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
  an iteration that matched the empty string, the start of the items after
  $\rho$. The recovery pass resumes with that step. That state holds the position $c_k$ with its
  line and column, the captures and variables of the start rule's frame, the
  scope of its cuts, the `@error` label in force and the count $k$ of
  iterations. The values of iterations $1$ to $k$ are kept. The checkpoint
  replaces the insertion state with an empty path, the activation of the start
  rule's body that began at its call and no attempts. It holds no recovered
  error, no farthest failure and no memo entry. A stream keeps the checkpoint
  of its last commit. A parse that reads its input from a reader retains,
  from the point where its recovery pass would start, the beginning of the
  input or $c_k$, until the strict pass ends, the strict entries of
  pass-independent rules, which its commit points would otherwise let it
  drop. A reader of chunks also retains its input from that point. When
  the point is $c_k$, the checkpoint also holds the start of the start
  rule's frame and of each capture, group, `@error` label and `@diagnostic`
  attribute of the start
  rule that is open at $c_k$, each with its line and column: the resumed pass
  reads them below $c_k$ to store the start call's result, to build the range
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
  in the strict memo, and it looks up the recovery memo first and then, for
  pass-independent rules, the strict memo, as (D3) states.
  Each memo follows the rules of [Reuse Model](../runtime/documents.md#reuse-model)
  for its pass: the strict memo those of a parse without insertion, the
  recovery memo those of the parse's insertion mode. Each edit applies to both
  memos. A parse that does not complete, in either pass, drops both memos,
  with one exception: a recovery pass that stops at the limit of missing
  tokens drops the recovery memo with its records and keeps the strict memo
  with its records, and the parse returns $E_s$ (D1).
  When the start rule has a `#stream` repetition, the strict pass answers
  the call of the start rule at depth 1 from the strict memo only with an
  entry that is a success ending where the parse accepts it, at the end of
  the text. With an entry that is a failure, or a success that ends before
  the end of the text, or with none, it evaluates the call, so that a strict
  pass that fails reaches the checkpoint of (D6); calls inside it are
  answered as usual.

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
over exactly the entries of pass-independent rules that
the strict pass of the exact tier stores, under the strict identities of their
rules, each with the extent of its outcome and no value (D5). A call of the
recovery pass answered from such an entry then has the outcome of an answer
from the exact tier's own entry. Its extent is that of the entry, and it
counts the units of one memo hit, as that answer does. Its value is built by
an evaluation of the call that counts no units. The call is pass-independent,
so by Lemma 2 and the memoization theorem that evaluation has the outcome
$F(\kappa, 0)$ of the entry's key, whose value the exact tier's own entry
holds.

## Theorem 2 (Invalid Inputs)

Let the strict pass fail with the syntax error $E_s$, and let $U_s$ be its
units. Outside the case of (D6) with $k \ge 1$, the recovery pass returns what
a parse of $G$ from scratch with recovery on returns: the recovery parse of
the program of the recovery analysis. If that pass succeeds, the parse returns
its value and recovered errors, with $E_s$ first among its diagnostics and
without the first later error equal to it, and the
units $U_s + U_r$, where $U_r$ is the units of the recovery pass. If it fails
with a syntax error or stops at the limit of missing tokens, the parse
returns $E_s$ with the units $U_s + U_r$. If the parse released its retained
input or its checkpoint under a memory limit (D4), no recovery pass runs, and the
parse ends with the error of the memory limit, marked as a stop of the
recovery pass, with the units $U_s$. A reader parse that released strict
entries that it retained (D4) returns the same outcome, but its recovery pass
evaluates calls that the string parse answers from those entries, so its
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
it may read the entries of pass-independent rules that the strict pass
stored. Those entries are sound for the strict pass by the [memoization
theorem](memoization.md#theorem-memoization-never-changes-the-result), (I3),
so by Lemma 2 they are sound for the recovery pass. When the fast tier of a
generated Go parser ran the strict pass, the exact tier starts its recovery
pass from what the fast tier handed over (D5). By (F) that is $E_s$, $U_s$
and the entries of the exact tier's own strict pass without their values,
and a call answered from one of them has the extent, units and value of an
answer from the exact tier's entry. So the recovery pass is the one that the
exact tier runs after its own strict pass. The
recovery pass is therefore the memoized parse $\mathcal{M}$ of the recovery analysis, from a
table of sound entries. The [memoization
theorem](memoization.md#theorem-memoization-never-changes-the-result), with or
without insertion, gives it the result of $\mathcal{R}$ of that parse, which
is the recovery parse of $G$. So the entries that it reads from the strict
pass change no outcome. No other state of the strict pass reaches it. The
counter continues (D4), so the units are the sum. $U_r$ counts a memo hit
for each call answered from a strict entry, so sharing changes the units and
nothing else. (D1) picks the result. A reader parse retains the strict
entries of pass-independent rules from the point where its recovery pass
starts until the strict pass ends; a reader of chunks retains its input from
there too, and a source with a size reads its input again, the same bytes by
the hypothesis (D6). So its recovery pass starts with the input and the strict
entries that the recovery pass of the parse of the same input as a string
reads there, unless it released strict entries under a memory limit (D4).
Then it starts with fewer of them, which are still sound, so it is the
memoized parse $\mathcal{M}$ of the recovery analysis from a smaller table,
with the same result by the memoization theorem; it evaluates the calls that
the released entries would have answered, so its steps and $U_r$ are not
those of the string parse. When it resumes at $c_k$, only sequences, groups, captures and the
attributes `@error`, `@diagnostic` and `#ignorecase` stand on the way from the
start rule's body to $\rho$ ((T) of the [Streaming proof](streaming.md)), and
by its [Lemma 1](streaming.md#lemma-1-open-evaluations-at-a-commit) every evaluation after $c_k$ begins at or after $c_k$: no
choice is open at $c_k$, and no call looks up an entry below it. What the
resumed pass reads below $c_k$ is the start of the start frame and of the
captures, groups, `@error` labels and `@diagnostic` attributes open there,
with their lines and columns, which
the checkpoint holds (D6), as the batch recovery pass holds them. It drops at most what its commit points allow, the insertions
before them included, and by the [Reader
Input theorem](reader-input.md#theorem-reader-parses-follow-string-parses),
applied to the evaluations after its start as Theorem 3 applies the
Streaming proof, it makes the steps of that recovery pass, or, when it
released strict entries, of that pass with those calls evaluated. A parse that released its retained
input or its checkpoint (D4) cannot run its recovery pass, so its failure ends with the memory limit
of the recovery pass and the units of its strict pass (D4).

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
the start of the items after $\rho$. The only difference is the
list of $\rho$, which holds no element in $\mathcal{S}$ and which no later step
reads. Every part of the checkpoint of (D6) is part of that state, or is set
by (D6) itself. So the two checkpoints are equal, apart from the list.

**The recovery pass.** Each recovery pass is the evaluation, with recovery
on, of the rest of the open expressions from the same checkpoint, on the same
input from $c_k$ on. Each starts with an empty memo of its own and may read
the strict entries of pass-independent rules (D3): $\mathcal{B}$ every such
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
those of the recovery parse of Theorem 2. Iterations $1$ to $k$ keep their
strict values, and no recovery in them is possible. The units of
$\mathcal{S}$ are those of its two passes, each with the stream's store
policy and the strict entries that it finds, plus the length of its texts
(part 3 of the Streaming theorem, for each pass).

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
theorem: the rule adds none, since A1 already compares an answer with the
evaluation that it replaces. Each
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
own, with its units in place of the total, and the decision and the overshoot
are those of that theorem for each pass.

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

This section states, as an outline to prove, the bound that the [Linear
Cost](linear-cost.md) proof gives a parse with recovery enabled. The
equivalence theorems above do not depend on it.

**Statement.** Let $B_s(n)$ bound the units of the strict pass, and $B_r(n)$
those of the recovery pass, each by the [Linear Cost
theorem](linear-cost.md#theorem-linear-cost) for its program. Then:

1. a valid input costs $U_s \le B_s(n)$, the units of the strict pass, which
   counts no insertion attempt and no recovery;
2. an invalid input costs $U_s + U_r \le B_s(n) + B_r(n)$, at most twice the
   larger bound;
   here $B_r(n)$ bounds the recovery pass from an empty memo. Sharing
   (D3) makes the recovery pass answer some of the calls of that pass from
   the strict memo. The calls that it then makes are among the calls of the
   pass from an empty memo, since an answered call makes no call inside it,
   and it evaluates only calls that the pass from an empty memo evaluates,
   storing each in its own memo as that pass does. Each lookup probes at most
   two memos and an answer counts the units of one memo hit, so sharing adds
   at most a constant per call. The step to show is that a memo hit counts no
   more than the evaluation it replaces, which together with this gives
   $U_r \le c \cdot B_r(n)$;
3. a compute limit that the options give covers the sum (Theorem 6), and the
   default budget bounds each pass, so a parse under the default budget
   counts at most twice the default budget of its mode;
4. the memory of a batch parse is at most the larger of the two passes plus
   the strict entries of pass-independent rules that the recovery pass may
   read, since the rest of the storage of the strict pass is released first
   (D3), plus what is kept for a recovery pass (D4): retained reader input
   and, for a start rule with a `#stream` repetition, the checkpoint, which
   the parse also holds through the recovery pass with the strict values of
   iterations $1$ to $k$ (D6). Every observation stays within a memory limit
   (Theorem 6). A Document holds
   its two memos. A stream holds what the Streaming proof's [memory
   theorem](streaming.md#theorem-memory-of-a-stream) bounds in each pass, plus
   one checkpoint, whose size is that of the start rule's frame at a commit:
   a constant of the grammar in entries, holding values that the frame
   already holds;
5. the first parse of a Document counts at most the units of a parse from
   scratch, pass by pass.

**Open steps.**

- *(C1) The strict program.* The Linear Cost theorem bounds a parse of a
  grammar whose rules meet conditions 1 to 5. The strict pass is a parse of
  $G^s$ (Lemma 1). So the classifier must read the conditions of $G^s$ under
  the strict analysis, or it must be shown that the conditions of $G$ imply
  those of $G^s$. The skip of $G^s$ costs one constant, but the strict pass
  can take an alternative after a failed `#recover` that the recovery parse
  never reaches. The strict analysis can also have fewer leaders than the
  analysis of $G$. Neither step is proved.
- *(C2) A pass from a checkpoint.* The recovery pass of a stream that resumes
  at $c_k$ evaluates the rest of the start rule from a state of the parse, not
  a whole parse. Its units need a bound in the length of the input after
  $c_k$. The argument of Linear Cost counts the evaluations of a whole parse.
  It should carry over to the evaluations that begin after a commit, which no
  earlier evaluation reaches (Lemma 1 of the Streaming proof), but this is not
  shown.
- *(C3) Lemma 16.* [Lemma 16](linear-cost.md#lemma-16-errors-of-an-outcome),
  on the recovered errors of an outcome, applies to the recovery pass. The
  strict pass records no recovered error.
- *(C4) Documents.* The bound of [Document Reparse
  Cost](document-reparse.md) is stated without insertion. By Theorem 1 it
  covers the strict pass of every Document, whether it inserts or not. The
  recovery pass of a Document inherits the open parts of that proof.

## What the Proof Does Not Show

- That each backend follows (D1) to (D8) is its conformance.
- Reader parses rest on the rules of the runtime that the [Reader Input
  proof](reader-input.md#rules-of-the-runtime) names.
- A Document parse whose recovery pass inserts is covered only as far as the
  Documents theorem covers insertion.
- A stream is covered within the scope of the Streaming proof. The bound on
  what it holds with insertion requires that a commit drop the insertions
  before the commit point, as that proof states.
- The linear bound on the cost of the two passes (*Cost*) is an outline, with
  the open steps (C1) and (C2).
