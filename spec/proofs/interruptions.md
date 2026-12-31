# Interruptions

Arata Furukawa · Last revised 2026-12-31

This proof shows what an interruption of a parse decides, exposes and leaves
behind. An interruption is a
[cancellation or an exhausted limit](../runtime/parsing.md#cancellation-and-compute-limits):
a parse counts the compute units of its events after they happen and compares
the count with the limit at checks, and a check also observes the context and
the memory count. The proof shows that a compute limit stops a parse exactly
when the total of the parse exceeds it, wherever a backend places its checks;
that the two merged comparisons of a stream under its default limit decide as
a check before each demand; how far a parse runs past the limit and what its
error reports; that the work of a sized event is not done when its units stop
the parse; how late a cancellation is observed and in which order a check
reports; that nothing absorbs an interruption; that an interrupted parse
returns no partial value; that a stream keeps what it delivered, and that a
limit exposes the same deliveries on every backend; and that an interruption
leaves nothing behind that a later parse could read.

It covers the engine's three backends (closure, recursive bytecode, iterative
bytecode), generated Go and generated TypeScript, for batch parses, parses
from a reader, recognition, typed parses,
[streams](../runtime/streaming.md) and [Documents](../runtime/documents.md).
The rules it cites are stated for the engine and for every parser generated
with limit controls, so the lemmas hold of each of them alike; where generated
TypeScript has another form of a rule, the proof names it
(*Generated TypeScript*). A parser generated without limit controls counts no
units and has no checks: only the input and nesting limits, which need none,
can stop it. The proof is about the parsers that have them.

## Rules of the Specification

The proof cites the following rules, named as it uses them, and no other rule
about interruptions.

- **(U) Units.** A parser with limit controls counts compute units at the
  logical events of
  [Compute Units](../runtime/parsing.md#compute-units), and the **total** of a
  parse is the sum of its events when it runs to its end with no limit.
  Backtracking takes no units back. Reading the input of a stream, delivering
  its elements, the callbacks of the caller, observing a parse and the work
  that only a Document does are no events.
- **(B) Backends.** The total is that of the plain evaluation of the grammar
  with the store policy of the memo, which
  [Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules) states
  exactly and every backend follows, and with the records and carries whose
  reuse [Compute Units](../runtime/parsing.md#compute-units) states. A parser
  that skips an alternative without evaluating it leaves what a parse can
  observe as the evaluation would have left it: it counts the events that the
  evaluation would have counted, in a stream it makes the demands of the
  evaluation where the evaluation would make them, after the units of the
  calls on the way and, through trivia, as the walk of the run would, and it
  stores what the evaluation would have stored wherever the memo is
  observable, as it is through the units in
  every parse with limit controls. A parser that reads ahead holds the input
  limit and the errors of the reader that it meets there until the parse
  demands their positions (T). A value-free twin makes the calls and the
  compute units of its rule, and which of the two a call evaluates is no
  choice of a backend or of an optimization setting. Every backend counts the
  same events, so the total of a parse is the same on every backend and at
  every optimization setting for the same grammar, input and options
  ([Cancellation and Compute Limits](../runtime/parsing.md#cancellation-and-compute-limits)).
- **(L) Logical state.** The events of a parse follow from the grammar, the
  input, the options and the values of the parse, never from the address,
  capacity or contents of reusable storage, the order of iteration over a map,
  or time. For a given artifact, input and options, the units of a Document
  parse are a function of the operations on the Document since its creation,
  provided that no earlier operation was interrupted by a context. They are
  the same on every backend and at every optimization setting, and so is the
  decision of a limit, under the **conditions of (L)**: no earlier operation
  was interrupted by a context, and on none of the artifacts compared was an
  operation since its creation, the parse itself included, interrupted by the
  memory limit or had its retained caches dropped by it.
- **(N) Counting.** A parse adds the units of its events to its counter in any
  grouping, but never before the event happens. A **sized event**, a value of
  n elements or bytes, a string comparison, a key, a suffix copy or a text of
  a stream, adds its n units once, when n is known and before its work, and
  has begun when it adds them.
- **(K) Checks.** A check first adds the units of the events performed so far
  that are not yet added, and then compares the counter with the limit. A
  parse checks (1) at the entry of each call of a rule on a cycle of the call
  graph and at each step of a growth; (2) at the back-edge of each loop, and
  in a loop that scans input after each chunk of at most B = 4096 units; (3)
  after each sized event, before its work; (4) before each delivery to the
  caller: a stream element, a commit, or a callback with recovered errors;
  (5) in a stream under the default limit, before each demand, where the
  demands inside one literal or one chunk of a scan may be checked together
  after it by two comparisons, because inside it the events grow by at most
  one unit for each demand (Lemma 6), and the check after it also compares
  its own counter with the limit at that point; a chunk ends at every check,
  an extra one included; when a comparison for a demand and the check's
  comparison of its own counter both reject, the comparison for the demand
  stops the parse; (6) at the end of the parse, however it ends: before its
  outcome is returned, and before the demand at which an error or a panic of
  the reader or the `Input` limit ends it, where inside a literal or a chunk
  whose demands are checked together this check makes the comparisons for
  its demands up to that one and the check's comparison of its own counter,
  as the check after it would have; a parse that a callback of the caller
  ends is checked before the callback (4). A parse may check more often. The
  units of a path
  between two checks stay within K = max(4096, A), where A is the length of
  the longest literal of the grammar, which no check after which the parse
  goes on splits. A
  **demand** is the first point at which the **plain evaluation** of the
  grammar, the evaluation of
  [Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules) with the
  store policy of the memo, the twins, the records and the carries, which
  skips no alternative and examines only what its terminals, lookaheads,
  tests of the end and walks examine
  ([Compute Units](../runtime/parsing.md#compute-units)), examines a position
  of the input: a terminal that advances over it or fails at it, a lookahead,
  a test of the end of the input or the walk of a scan. The test by which a
  parser skips an alternative, reading ahead and buffering demand nothing.
  Each demand raises $d$ by one, except the demand of the position at the end
  of the input, which holds no unit: it is checked like any demand, and $d$
  stays at the length of the input.
- **(S) Stopping.** A parse stops at the first check that finds the counter
  above the limit, and ends with a `LimitError` of kind `LimitCompute`.
- **(O) Observing.** A check observes the context, and then the memory count
  of a finite memory limit, when at least 256 units have been counted since
  they were last observed; the check at the end of the parse observes both
  whatever the units since. An observation that finds no error starts the
  interval again. At every check the context comes first, then the memory
  count, then the compute limit. A count above `Memory` fails the parse with a
  `LimitError` of kind `LimitMemory`
  ([Memory Limit](../runtime/parsing.md#memory-limit)).
- **(D) Deliveries keep their place.** No check is moved or merged across the
  delivery of a stream element or of recovered errors to a callback, any
  other callback of the caller, or the commit of an element, and every backend
  checks before each of them.
- **(T) Streams.** The emission of an element observes the context before it
  calls the callback and again after the callback returns, and the commit of
  the element follows, demands no input and counts its events after that
  second observation, on every backend. An error other than the end of the
  input that a reader returns together with data ends the parse at the demand
  of the position after that data, and wins over a cancellation first
  observed after the check before that demand (K6); a panic of the reader
  ends it there in the same way, with the value that the reader raised. A
  stream, and a parse from a reader of chunks, fails with `LimitInput` at the
  demand of a unit beyond the resolved `Input` that the stream has. A parser
  that reads ahead holds such an error, panic or unit, and reports it only at
  that demand, and not at all if the parse ends first
  ([Checks and Interruptions](../runtime/parsing.md#checks-and-interruptions),
  [Reader Input](../runtime/parsing.md#reader-input)). A stream under the
  default limit has the
  limit $\max(2^{20}, 1024\,d)$, where $d$ is the number of units up to the
  furthest position that the parse has demanded so far, in the sense of (K);
  $d$ depends on the input and the grammar, not on how the reader splits the
  input, on what a parser reads ahead or on which alternatives it skips
  ([Default Limits](../runtime/parsing.md#default-limits)). A parse from a
  reader of chunks takes the same default.
- **(A) Nothing absorbs an interruption.** `#recover`, ordered choice,
  lookaheads and repetitions are evaluated by failing, not by catching an
  interruption; predicates and bindings of typed parsers catch only the
  run-time error of an action; tracing passes an interruption on.
- **(R) Results.** Cancellation and exhausted limits are fatal interruptions,
  not syntactic mismatches. An interrupted batch parse returns no partial node
  or typed value. Elements of a stream that were delivered remain delivered. A
  blocked reader or callback cannot be preempted; a cancellation is observed
  after the call returns.
- **(C) Documents.** A cancellation or option error detected before execution
  has touched reusable state preserves the valid caches and the last
  statistics. Once execution starts, an interruption clears the memo and
  repetition state before the next attempt. A cache of the input is published
  only after the work that builds it, with no check between the steps that
  publish it, so it is complete or absent. If the publication of the
  diagnostics is interrupted, no result is returned and the reusable state is
  cleared ([Parsing](../runtime/documents.md#parsing),
  [Interruption](../runtime/documents.md#interruption)). Under a finite
  `Memory`, the count of a parse starts at the bytes that the Document
  retains; if they alone exceed `Memory`, the Document drops them before the
  parse, as `ResetHistory` does, and parses from scratch, and an interruption
  by the memory limit clears what was retained. The count depends on the
  backend, so a drop or such an interruption can happen on one backend and not
  on another
  ([Memory Limit](../runtime/parsing.md#memory-limit)).
- **(E) Errors.** A cancelled context returns the error of the context. A
  `LimitError` of kind `LimitCompute` has `Limit`, the resolved limit that the
  comparison which stopped the parse used (for a stream under its default
  limit, the limit before the demand that the comparison concerns, and when
  that comparison and the check's comparison of its own counter both reject,
  the limit of the former), `Used`,
  the counter at the check that stopped the parse, and `Requested`, which is
  zero. One of kind `LimitMemory` has `Limit`, `Used`, the count, and
  `Requested` zero. An input of known length over `Input` fails with
  `LimitInput` before a context is consulted; in a stream, at the demand of a
  unit beyond it (T), after the check of (K6) before that demand, which
  consults it, with `Requested` equal to `Input` + 1, the units through the
  unit demanded.

## Setting

An **invocation** is one call of an entry point: a parse, a recognition, a
typed parse, a stream parse, a Document parse or the creation of a Document.
It is **controlled** when it has a finite compute limit, a context or a finite
memory limit; a zero `Compute` selects the default, so an invocation that sets
nothing is controlled. An invocation with `Compute` `Unlimited`, no context
and no finite `Memory` runs without a control, and the proof is not about it.

The **events** of an invocation are the logical events that it performs, in
the order of evaluation, each with its units. For a point $x$ of the
evaluation, $U(x)$ is the sum of the units of the events performed before $x$.
The **counter** $u$ is the sum of the units added so far, so $u \le U(x)$ at
every point $x$ by (N), and $u = U(x)$ when $x$ is a check, by (K). The
**run without a limit** of an invocation is the same invocation, from the
same state, with `Compute` `Unlimited`, no context and no observation of the
memory count that stops it, and $T$ is its total. A Document whose retained
caches alone exceed a finite `Memory` drops them before the parse (C), which
depends only on those bytes and `Memory`, so it drops them in the run without
a limit as well, and $T$ is the total of the parse from scratch.

The **limit** $L$ is the resolved compute limit. It is a constant for an
invocation with an explicit `Compute`, and for one whose default is that of a
known length: a batch parse, a recognition, a parse from a source with a size,
and each `Parse` of a Document, from the text it holds. For a stream and a
parse from a reader of chunks under the default it is $L(d) = \max(2^{20},
1024\,d)$ (T), a function of the point of the evaluation that never
decreases. A **demand** (K) examines the position after the furthest
position demanded so far, and raises $d$ by one unless that position is the
end of the input; it is a point of the plain evaluation, not a read of the
parser.

Checks, deliveries (the calls of the element callback and of the diagnostic
callback), commits, demands and the end of the parse are points of the
evaluation. For a check $c$, write $n(c)$ for the units of the sized event
that $c$ follows as its check (3), and $n(c) = 0$ when it follows none.

## Lemma 1 (the Counter and the Decision)

1. Let $x$ be a delivery, a commit, a demand or the end of a parse, and let no
   interruption come before $x$. Then $U(x)$ is the same on every backend and
   at every optimization setting, and for a given artifact on every run; for
   a demand, so is the $d$ before it. For a Document, the equality across
   backends holds under the conditions of (L).
2. Let the limit $L$ of an invocation be a constant, and let no observation of
   it find an error of the context or an exceeded memory limit. The invocation
   ends with `LimitCompute` if and only if $T > L$, on every backend, at every
   optimization setting and whatever extra checks a backend places; $T$, and
   so the decision, is the same on every backend, for a Document under the
   conditions of (L).

*Proof.* Part 1. The specification fixes the evaluations that a parse makes
and the events of each: the plain evaluation of the grammar, the store policy
of the memo, the records and the carries are the same rules for every backend,
and a twin counts as its rule (B). A backend chooses only the alternatives
that it skips, the grouping of its additions and its extra checks. A skip
counts, at the place of the alternative, the events that the evaluation of the
alternative would count, and leaves the memo as that evaluation would, so the
calls after it are answered as after the evaluation (B). The evaluation that a
skip stands for fails at its position after the calls on the way to a
terminal, and for a skip through trivia after the walk of a scan
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)): it
contains no delivery and no commit. In a stream the skip makes the demands
of that evaluation where it would make them (B): the test of the next
character, or the reading of the run, demands nothing (K), and the skip
demands the position of the terminal after the units of the calls on the
way, and the characters of a run of trivia each after the units that precede
it in the walk. A parser that tests and then evaluates the alternative makes
the demands of the evaluation, since its test demands nothing. Reading ahead
and buffering demand nothing either (K). So the demands are those of the
plain evaluation, in its order relative to its events, on every backend.
Hence the events before $x$ on one backend are those on another, apart from the
events of skipped evaluations, which are counted in the same place relative
to $x$ with the same units, and before a demand the $d$ is the number of
demands before it, the same on every backend. The grouping and the
checks change no event. The events depend on the logical state only (L), so
they repeat on every run. For a Document, the events also depend on what it
retains from earlier operations, which is the same on every backend under the
conditions of (L): what a later parse reuses is fixed by the operations, and
only an interruption or a drop by the memory limit, whose count depends on
the backend, or one by a context, whose time the events do not fix, makes it
differ.

Part 2. The counter never decreases, because backtracking takes no units back
(U) and additions are sums of events (N). Until a check stops it, the
invocation performs the events of the run without a limit: a check that does
not stop the parse changes nothing that an evaluation reads, and the events
are a function of the logical state (L). So at every check $c$ the counter is
$U(c) \le T$, a part of the sum that $T$ is.

*Only if.* If a check $c$ stops the parse, then $L < U(c) \le T$ by (S).

*If.* Let $T > L$. If no check stops the parse before its end, it performs
every event of the run without a limit and ends where that run ends, since a
check that does not stop it changes nothing that the evaluation reads. The
run ends with its outcome, a value, a syntax error or a run-time error
([Results](../runtime/parsing.md#results)), or with an error or a
panic of the reader or `LimitInput` at a demand (T), or by a callback of the
caller. In the first two cases a check of (K6) comes before the end: it first
adds the units not yet added, so its counter is $T > L$, and it stops the
parse (S), and the outcome, the error or the panic is not reported. A
callback adds no unit (U), so the check before it (K4) already compares
$T > L$ and stops the parse before the callback runs.

No observation finds an error, so no other interruption ends the invocation
first. $T$ is the same on every backend and at every optimization setting (B),
for a Document under the conditions of (L) (part 1), and an extra check
compares a counter $U(c) \le T$ like any other, so neither direction depends
on where the checks are. $\square$

A parse that succeeds with the [report](../runtime/parsing.md#reporting-the-units-spent)
$r$ has $T = r$, so by part 2 a `Compute` limit of $r$ accepts it, and a limit
of $r - 1$ does not.

**Corollary (input limit and reader errors).** Let a stream, or a parse from
a reader of chunks, read from a reader that yields the same units before the
same error, the same panic or its end, whatever reads it is asked for. Whether
it ends with `LimitInput`, with an error of the reader or with a panic of the
reader, with which value, and at which point of the evaluation, is the same
on every backend and at every optimization setting, wherever a backend reads
ahead and whichever alternatives it skips, provided that no earlier
interruption ends it.

*Proof.* Each of the three ends the parse at a demand: `LimitInput` at the
first demand of a unit beyond `Input` that the stream has, the error or the
panic of the reader at the demand of the position after the units that the
reader yields before it, and a parser that meets one earlier, by reading
ahead, holds it until that demand and then reports it, a panic with the value
that the reader raised (T). The demands are the same on every backend, in the
same order relative to the events (part 1), and the units that the reader
yields do not depend on the reads, so the first such demand, and what it
reports, is the same on every backend. The check of (K6) before that demand
comes first. Inside a literal or a chunk whose demands are checked together,
it makes the comparisons for its demands up to that one, and its own, so a
backend that merges them stops the parse with `LimitCompute` exactly when a
backend that checks before each demand does: the comparisons for the demands
before it decide as the checks before them would (Lemma 6, part 1), and the
comparison for the demand itself and of the counter are those of the check
before it. So the compute limit decides before the end, alike on every
backend (Lemma 1, part 2; Lemma 6), and only when it does not stop the
parse does the demand report its end. $\square$

## Lemma 2 (Interruption Is Final)

After a check interrupts, no further step of the parse runs, and no construct
of the grammar absorbs the interruption.

*Proof.* A check that interrupts ends the invocation with its error
([Checks and Interruptions](../runtime/parsing.md#checks-and-interruptions)),
so the work after the check does not run. By (A) no construct on the way
absorbs it: the only constructs that catch anything catch a run-time error of
an action, and the others fail without catching, so a failure of a choice
alternative or a predicate is an ordinary return, and an interruption is not.
So the interruption is fatal (R) and reaches the boundary of the invocation
unchanged, and no step of the parse runs after it. $\square$

## Lemma 3 (No Partial Result)

An invocation that is interrupted returns the error of the interruption and no
node, no typed value and no list of recovered errors.

*Proof.* The invocation ends with the interruption (Lemma 2). Its error is the
error of the context or a limit error (E), and it returns no partial node or
typed value (R); for a Document parse, an interruption of the publication of
its diagnostics returns no result either (C). The list of recovered errors is
part of the outcome of a parse that succeeds; an exhausted limit is a run-time
error, whose outcome is no value and that error alone
([Results](../runtime/parsing.md#results)), and a cancellation returns the
error of the context (E), so no list of recovered errors is returned. The
check at the end of the parse comes before the outcome is returned (K6), so an
invocation that this check stops returns the interruption and not the outcome
that it had computed. $\square$

## Lemma 4 (Streams Keep What They Delivered)

Let an invocation of a stream parse be interrupted.

1. The elements that its callback received are a prefix, in order, of the
   sequence of elements that the uninterrupted parse of the same input
   delivers; each was delivered whole; and the interruption delivers no
   further element. The same holds of the recovered errors that a diagnostic
   callback received and of the commits made.
2. If a compute limit is the only interruption, the deliveries, callbacks and
   commits that the invocation makes are the same on every backend and at
   every optimization setting. Under a constant limit $L$ they are those at
   the points $x$ with $U(x) \le L$. Under the default limit they are those
   at the points $x$ with $U(x) \le L(d)$ for the $d$ at $x$ and
   $U(y) \le L(d)$ for the $d$ before each demand $y$ before $x$.

*Proof.* Part 1. A check that does not interrupt changes nothing in the
evaluation, and the evaluation is a function of the logical state (L), so
until the interruption the interrupted parse takes the steps of the
uninterrupted parse of the same input, with the same deliveries in the same
order. Its deliveries are therefore a prefix of those of the uninterrupted
parse. The emission of an element observes the context first (T), so a
context that is already cancelled stops the parse before the callback is
called, and the element is not delivered. It then calls the callback, and
observes again after it returns. If the second observation interrupts, the
element has been delivered and stays so (R), and nothing is delivered after
it. A callback that returns an error ends the parse with that error. The
commit follows the second observation and counts its events after it (T), and
a check precedes it (K4), so a check can interrupt the invocation there too:
the element stays delivered, nothing is delivered after it, and the state of
a commit cut short is the invocation's own, which nothing reads again
(Lemma 5). The commit demands no input (T), so the default limit of a stream
does not rise in it. The nodes that were delivered are owned by the caller,
and the parser's discarding of its own state does not change them. A reader
that is blocked is not preempted; the observation after its return finds the
cancellation (R).

Part 2. Every backend checks before each delivery, callback and commit, and
no check is moved across one (D, K4). At the check before a point $x$ the
counter is $U(x)$ (K), which is the same on every backend (Lemma 1, part 1).
Let the limit be a constant $L$. If $U(x) > L$, the check before $x$ stops the
parse unless an earlier check did (S), so $x$ is not reached on any backend.
If $U(x) \le L$, every check before $x$, an extra one included, compares a
counter of at most $U(x) \le L$, because the counter only grows; none stops
the parse, and $x$ is reached on every backend. Under the default limit, a
check at a point $z$ before $x$ compares $U(z)$ with $L(d)$ for the $d$ at
$z$. If it finds $U(z) > L(d)$, then either a demand $y$ follows $z$ before
$x$, and the first such demand has the same $d$ before it and
$U(y) \ge U(z) > L(d)$, or none does, the $d$ at $x$ is the $d$ at $z$, and
$U(x) \ge U(z) > L(d)$; so $x$ is not among the points of the statement.
Conversely, if a demand $y$ before $x$ has $U(y) > L(d)$, the check before it
(K5), or the comparisons that stand for it (Lemma 6), stop the parse unless
an earlier check did, and if $U(x) > L(d)$ the check before $x$ does. The
demands and the $d$ at each point are a function of the grammar and the input
(T, Lemma 1, part 1), so the points of the statement are the same on every
backend. $\square$

The diagnostics of a recovered element are delivered before the element, so
an interruption between the two leaves the caller with diagnostics whose
element was not delivered. Both are deliveries of the uninterrupted sequence,
and a prefix of it can end between them, on every backend at the same place.

Part 2 does not hold of a cancellation, whose time the events do not fix, nor
of a memory limit, whose counts depend on the backend.

## Lemma 5 (What Survives an Interruption)

Let an invocation be interrupted. The state that outlives it is one of:

1. **The state of a parser.** Whatever a parser keeps from one invocation for
   the next, such as storage it reuses or tables of the program it builds
   once. The specification defines the result of an invocation from the
   grammar, the input and the options, and its events likewise (L): neither
   depends on what storage an earlier invocation, interrupted or not, left in
   the parser.
2. **The caches of a Document's input.** Each is published only after the
   work that builds it, with no check between the steps that publish it, and
   an incomplete table is never published (C). So a retained cache is complete
   or absent.
3. **A Document's execution state.** A Document parse that is interrupted
   before execution has touched the reusable state keeps its valid caches and
   its last statistics, and has changed nothing else (C). One that is
   interrupted after that clears the memo and the repetition state before the
   next attempt (C): a parse that does not complete drops the memo entries and
   the runs, and publishes no partial table
   ([Results that are stored](../runtime/documents.md#reuse-model)). The state
   is dropped, not repaired, so it does not matter that the entries could
   depend on a growth that had not ended
   ([Interruption](../runtime/documents.md#interruption)). The memory limit
   is no exception. A parse whose retained caches alone exceed `Memory` drops
   them before it runs, as `ResetHistory` does, and then parses from scratch;
   one that keeps them and is interrupted by the memory limit clears them, and
   the next parse starts without them (C).
4. **Delivered elements** of a stream (Lemma 4).
5. **Nodes that the caller holds from earlier parses.** A tree that an
   earlier `Parse` returned may share its nodes with the Document. A later
   parse changes no node that it reuses: it places a reused value under a
   shift, or copies it ([Parsing](../runtime/documents.md#parsing)). So a
   tree $T$ from `Parse`, then `Edit`, then a `Parse` with a compute limit
   small enough to stop it, keeps the positions and the text of its revision,
   and the next parse returns the result of parsing the current text from
   scratch (C).

*Proof.* Item 1: as stated. Item 2: by (C). Item 3: by (C) and the rule for a
parse that does not complete. Item 4: Lemma 4. Item 5: by
[Parsing](../runtime/documents.md#parsing). Nothing else of the invocation
outlives it: the counters and the state of a parse, a stream parse or a
Document parse are the invocation's, since the units of an invocation start
from zero at each call of an entry point
([Cancellation and Compute Limits](../runtime/parsing.md#cancellation-and-compute-limits)),
and what the invocation changed in state that the caller owns is item 5.
$\square$

A retry with fresh controls starts from state that Lemma 5 shows to be a state
that the Document would have without ever having parsed: empty memo, empty
runs, complete or absent input caches. The nodes of item 5 are the caller's,
and no parse reads them again. The Document proof shows that a parse
from such a state gives the result of a fresh parse of the text. A retry
therefore gives the result of parsing the current text from scratch (C). The
same holds of the parse that the memory limit makes run from scratch: it
starts from the state that `ResetHistory` leaves, which is that state.

## Lemma 6 (the Default Limit of a Stream)

Let a stream, or a parse from a reader of chunks, run under the default limit,
and let no observation find an error of the context or an exceeded memory
limit.

1. Let $y_1, \dots, y_m$ be the demands inside one literal or one chunk of a
   scan, with $e_j = U(y_j)$ and $L_j$ the limit before $y_j$. Some $j$ has
   $e_j > L_j$ if and only if $e_1 > L_1$, or $e_k > 2^{20}$ for the last $k$
   with $L_k = 2^{20}$, if there is one. So the two comparisons that (K5)
   allows after the literal or the chunk reject exactly when a check before
   each of its demands would.
2. The invocation ends with `LimitCompute` if and only if $U(y) > L(d)$ for
   the $d$ before some demand $y$, or its total exceeds its final limit, on
   every backend.

*Proof.* Part 1. Inside the literal or the chunk the events grow by at most
one unit for each demand, $e_{j+1} \le e_j + 1$, and never shrink (K5, U).
Each demand but the one at the end of the input raises $d$ by one, and that
one is the last of the literal or the chunk, since nothing follows the end;
so the limit before the next demand is the
same while it is $2^{20}$ and $1024$ more once it is past it: when
$L_{j+1} > 2^{20}$, the $d$ before $y_{j+1}$ is more than $1024$, the $d$
before $y_j$ is at least $1024$, so $L_j$ is $1024$ times it and
$L_{j+1} = L_j + 1024$.

*If.* The two comparisons are those of the checks before $y_1$ and $y_k$.

*Only if.* Let $e_j > L_j$. If $L_j = 2^{20}$, then $j \le k$, since the limit
never decreases, and $e_k \ge e_j > 2^{20}$. Otherwise $L_j > 2^{20}$. If
$j = 1$, the first comparison rejects. If $j > 1$, then
$e_{j-1} \ge e_j - 1 > L_j - 1 = L_{j-1} + 1023 > L_{j-1}$, so the demand
before has the property too, and descending from $j$ reaches either $y_1$ or
a demand whose limit is $2^{20}$, which the first case covers.

Part 2. *Only if.* Let a check at a point $z$ stop the parse, with
$U(z) > L(d)$ for the $d$ at $z$. In the run without a limit, either a demand
follows $z$, and the first one, $y$, has the same $d$ before it and
$U(y) \ge U(z)$, or none does, the final limit is $L(d)$ and the total is at
least $U(z)$. The comparisons of part 1 reject only when a demand has the
property. *If.* If $U(y) > L(d)$ before a demand $y$, the check before $y$,
or the comparisons of part 1 after its literal or chunk, stop the parse
unless an earlier check did. If the total exceeds the final limit, the check
at the end does (K6). The demands are points of the plain evaluation (K), so
the demands, their $d$ and the sums $U$ before them are the same on every
backend (Lemma 1, part 1; T), wherever a backend reads ahead and whichever
alternatives it skips. $\square$

A stream whose `Compute` is explicit has a constant limit and Lemma 1
applies. Reading counts no unit (U), and a demand is a point of the
evaluation, not a read (K), so neither the units nor the default limit depend
on how the reader splits the input.

## Lemma 7 (Overshoot)

Let a check $c$ stop a parse under the limit $L$ that it compares. Then

$$L < \mathit{Used} \le L + K + B + n(c),$$

where `Used` is the counter at $c$, and when $c$ is the check at the end of
the parse `Used` is the total of the parse. `Limit` is $L$, the limit of the
comparison that stopped the parse: under the default limit of a stream, the
limit before the demand that the comparison concerns, which for the
comparisons after a literal or a chunk of a scan can be below the limit at
$c$. `Requested` is zero. `Used` can differ between backends within these
bounds.

*Proof.* `Used` is the counter at $c$ (E), which exceeds $L$ (S); after a
literal or a chunk, the comparison finds $e_1 > L_1$ or $e_k > 2^{20}$
(Lemma 6), and the counter at $c$ is at least that $e_j$, since the counter
only grows. Let $c'$ be the check before $c$, or the start of the
invocation, where the counter is zero; when $c$ follows a literal or a chunk,
no check after which the parse goes on splits it (K), so $c'$ is the last
check at or before $y_1$. The same holds when $c$ is a check of (K6) inside a
literal or a chunk, before the demand at which the parse would end: the
checks before it in the literal or the chunk are none, so $c'$ is again at or
before $y_1$, and $c$ makes the comparisons for the demands up to that one
and its own, as the check after the literal or the chunk would. The
parse stops at the first check that finds the counter above the limit (S),
and every check, one after a literal or a chunk included, compares its own
counter with the limit that it holds (K5), so the counter at $c'$ is at most
the limit at $c'$. That limit is at most $L$: if $c$ stops the parse by its
own counter, $L$ is the limit at $c$, and the limit never decreases; if it
stops it by a comparison for a demand, $L$ is $L_1$ or $2^{20} = L_k$, and
$c'$ is at or before $y_1$, so its limit is at most $L_1 \le L_k$. When both
reject, $L$ is the limit of the comparison for the demand (K5, E), the
smaller, and the bound holds with it. The units of the path from $c'$ to $c$
are at most $K$, to which a chunk of a scan that $c$ follows adds at most $B$
and a sized event that $c$ follows its $n(c)$ units (K, N). So the counter
at $c$ is at most $L + K + B + n(c)$. The bound holds with the limit that the
stopping comparison used, as (E) reports it, and not with the limit at $c$
after a literal or a chunk, which its demands have raised and which `Used`
need not exceed. At the check at the end the counter is the sum of all events
performed (K), and no event follows, so it is the total of the invocation.
`Limit` and `Requested` are as (E) states.
Two backends that stop at different checks, because one checks more often,
report counters that both lie in the interval. $\square$

The bound is the one that [Checks and
Interruptions](../runtime/parsing.md#checks-and-interruptions) states for the
overshoot and [Cancellation and Compute
Limits](../runtime/parsing.md#cancellation-and-compute-limits) for `Used`:
within $K + B$ of the limit, plus the units of the sized event that the
stopping check follows. The work that counts no unit is in expectation at most
a constant of the grammar times the [search
factor](../runtime/parsing.md#searches-by-hash) for each unit, apart from the
walks to [replaced entries](../runtime/parsing.md#replaced-entries), the walks
over [entries below a commit
point](../runtime/parsing.md#entries-below-a-commit-point), each of which can
pass all the entries of its position, and the work of a Document ([Checks and
Interruptions](../runtime/parsing.md#checks-and-interruptions)). Apart from
these, the work past the limit is bounded with the units past it.

## Lemma 8 (Sized Events)

When the check after a sized event stops a parse, the units of the event are
counted in `Used`, and its work is not done.

*Proof.* The event adds its $n$ units when $n$ is known and before its work
(N), and the check (K3) comes after the addition and before the work. If the
check interrupts, no further step runs (Lemma 2), so the value is not built,
the strings are not compared, the key is not looked up, the suffix is not
copied and the text is not taken, and the counter at the check, which `Used`
reports (E), holds the $n$ units. $\square$

So a limit bounds the units of a parse although it counts after the fact: the
only events whose units no constant bounds are the sized ones, and each of
them is checked before it is done. A sized event that the limit admits is
done whole. With the units, the limit bounds the work, in expectation and with
the [search factor](../runtime/parsing.md#searches-by-hash), apart from the
walks to [replaced entries](../runtime/parsing.md#replaced-entries) and the work
of a Document. The walks over [entries below a commit
point](../runtime/parsing.md#entries-below-a-commit-point) are within the bound
in the sum over the parse ([Work Under a Compute
Limit](termination.md#corollary-work-under-a-compute-limit)), although not, as
the text after Lemma 7 says, for the units past the limit alone. So are the
[drops of a stream](../runtime/parsing.md#drops-of-a-stream), and none of them
falls past the limit: a check comes before each commit (K), and stops a parse
whose counter is above the limit.

## Lemma 9 (Observing the Context and the Memory)

1. At a check that observes, an error of the context is reported before an
   exceeded memory limit, and that before an exceeded compute limit.
2. Let the context be cancelled when the counter is $u_0$, and let the parse
   go on. A check that observes finds the cancellation at a counter of at most
   $u_0 + 255 + K + B + n(c)$ for that check $c$, unless the parse ends
   before, where the check at the end finds it, or a limit stops it first.
   The same bound holds from the point where the memory count passes
   `Memory` to the check that reports it.
3. An invocation that returns an outcome found no error of its context and no
   memory count above a finite `Memory` at its end.

*Proof.* Part 1 is the order of (O): a check that observes looks at the
context, then at the memory count, then at the compute limit, and the first
that it finds decides.

Part 2. Let $o \le u_0$ be the counter at the last observation before the
cancellation, or zero. That observation found no error and started the
interval (O), so the first check after the cancellation whose counter is at
least $o + 256$ observes, and finds the error of the context. Call it $c$,
and let $c'$ be the check before it, or the start. If $c'$ is after the
cancellation, its counter is less than $o + 256 \le u_0 + 256$; otherwise it
is at most $u_0$. The units from $c'$ to $c$ are at most $K + B + n(c)$, as
in Lemma 7, so the counter at $c$ is at most $u_0 + 255 + K + B + n(c)$. If
the parse ends before such a check, the check at the end observes whatever
the units since (O). The memory count is observed with the context, so the
same argument bounds the units between the count passing `Memory` and the
observation that reports it.

Part 3. The check at the end of the parse comes before the outcome (K6) and
observes both (O). $\square$

The latency of a cancellation is therefore at most $256 + K + B$ units, plus
the units of a sized event that the observing check follows, as
[Checks and Interruptions](../runtime/parsing.md#checks-and-interruptions)
states it: the $n(c)$ units of part 2 are those of a sized event whose work
the interruption leaves undone (Lemma 8). A check that does
not observe compares only the compute limit, so a parse can end with
`LimitCompute` fewer than 256 units after a cancellation that no check
observed. Time that passes without units, in a reader or a callback that does
not return, is outside the bound (R); the emission of a stream element
observes the context around its callback whatever the units (T).

## Theorem (Interruptions)

For the engine and every parser generated with limit controls, the following
hold of every controlled invocation.

1. **Decision.** Under a constant limit, and with no error of the context or
   of the memory limit, the invocation ends with `LimitCompute` if and only
   if its total exceeds the limit (Lemma 1); a stream under its default limit
   does if and only if the events before some demand exceed the limit before
   that demand, or its total exceeds its final limit, and the merged
   comparisons decide the same (Lemma 6). The decision is the same on every
   backend and at every optimization setting, wherever a backend reads ahead
   and whichever alternatives it skips, for a Document under the conditions
   of (L): no earlier operation was interrupted by a context, and on none of
   the artifacts compared was an operation since its creation interrupted by
   the memory limit or had its caches dropped by it. The check of (K6) before
   every end makes the decision exact: a parse whose total exceeds the limit
   returns no outcome, a syntax error included, and reports no error or panic
   of its reader and no `LimitInput`. A stream, or a parse from a reader of
   chunks, whose reader yields the same units before the same error, panic or
   end whatever reads it is asked for, and that no earlier interruption ends,
   ends with `LimitInput` or with that error or panic at the same demand on
   every backend (the corollary of Lemma 1).
2. **Overshoot.** A parse that a compute limit stops reports
   `Limit < Used <= Limit + K + B`, with `Limit` the limit of the comparison
   that stopped it, or up to the units of the sized event
   that the stopping check follows, whose work is not done (Lemmas 7 and 8).
3. **Observation.** A cancellation and an exceeded memory limit are found
   within $256 + K + B$ units, apart from the units of a sized event whose
   work is not done, and at a check the context wins over the memory limit,
   which wins over the compute limit (Lemma 9).
4. **Finality.** Nothing absorbs an interruption (Lemma 2). The invocation
   returns the error of the context or a limit error and no value (Lemma 3),
   except for what a stream delivered.
5. **Deliveries.** The deliveries, callbacks and commits of an interrupted
   stream are a prefix of those of the uninterrupted stream, and under a
   compute limit the same prefix on every backend (Lemma 4).
6. **No residue.** The invocation leaves no state from which a later
   invocation differs from one on fresh state, so a retry gives the result of
   a fresh parse (Lemma 5).
7. **Repetition.** If a compute limit is the only interruption, whether the
   invocation is interrupted and what it has delivered are a function of the
   grammar, the input and the options, and for a Document of the operations
   on it since its creation, provided that none was interrupted by a context
   (Lemma 1, L). For a given artifact this holds whatever the memory limit
   did; on every backend alike, for a Document, under the conditions of (L),
   that is provided also that on none of the artifacts compared was an
   operation interrupted by the memory limit or had its caches dropped by
   it.

*Proof.* Lemmas 1 to 9. $\square$

## What the Proof Does Not Show

**Conformance.** That a backend counts the events of (U) and places the
checks of (K), with paths within $K$ between them, is its conformance to the
specification, which the tests of each backend check against the others. The
equality of the totals across backends is the rule (B), which the proof
cites; part 1 of Lemma 1 derives from it and from the rule on skips that the
sums before each delivery and each demand are equal too. That a backend
raises the default limit of a stream at the demands of the plain evaluation,
and not at its reads or the tests of its skips, and that it reports the limit
of the comparison that stopped the parse, is its conformance as well.

**What may differ under an interruption.** `Used` differs between backends
within the overshoot (Lemma 7). Trace events may run up to $K + B$ units past
the point where the counter exceeded the limit, so the trace of an
interrupted parse may differ between backends in that span, and so may the
profile statistics of calls that began and did not complete
([Checks and Interruptions](../runtime/parsing.md#checks-and-interruptions)).
The proof shows nothing about `Hotspot`.

**Cancellation and memory across backends.** A cancellation arrives at a time
that the events do not fix, so where it stops a parse is not a function of
the grammar, the input and the options, and what it leaves in the memo of a
Document, although complete, changes the units of later parses (L). The
counts of the memory limit depend on the backend, the position unit and the
generated artifact
([Memory Limit](../runtime/parsing.md#memory-limit)), so a memory limit can
stop a parse on one backend and not on another; for a given artifact it
repeats. Through a Document this reaches the compute limit: a drop of the
retained caches or an interruption by the memory limit on one backend changes
what the later parses reuse, and so their units and the decision of their
compute limit, there and not on the other backend. The theorem states
equality across backends for a Document only without them.

**Other limits.** An input of known length over `Input` fails before any
work and before a context is consulted (E), and in a stream at a demand,
after the check before it, alike on every backend
(the corollary of Lemma 1). A reader whose units or error depend on the sizes
of the reads that it is asked for is outside that corollary. Exceeding the
nesting limit is a run-time error and
not an interruption of this proof; [Errors](errors.md) treats it.

**The units of a Document.** The first parse of a Document and a later one are to
count at most the total of a parse of its text from scratch, which does not hold
for every grammar ([Cost of a Document Parse](documents.md#open-parts)); this
proof uses the units that a parse counts and does not compare them. The work of the Document itself is no unit (U), so no check bounds it;
[Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)
does.

**Interruption points inside the caller.** A reader or callback that does not
return cannot be interrupted (R).

**Allocation.** An allocation or a growth of the runtime that the host cannot
serve is not an interruption. The memory limit counts logical sizes at
observations and reserves nothing before an allocation.

**Generated TypeScript.** The rules that the proof cites hold of a generated
TypeScript parser with limit controls as of generated Go
([Generated TypeScript API](../runtime/generated-parsers.md#generated-typescript-api)),
in these forms: the context is the `signal` option, and a synchronous parse
does not yield to the event loop, so its checks find only a signal that is
aborted without it; an interruption is a
`ParseInterruptionError` with the accounting of a `LimitError`; the memory
count is a model of the sizes of its objects; and a stream is fed by the
caller, so the deliveries of Lemma 4 are the elements that its feeds return,
and a failed feed returns the elements committed before its error. A stream
that waits for a feed keeps its state between feeds; that it then resumes
without evaluating anything again is the conformance of the generated code.
