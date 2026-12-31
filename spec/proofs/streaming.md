# Streaming

Arata Furukawa · Last revised 2026-12-28

This proof shows how a [stream parse](../runtime/streaming.md) relates to the
ordinary parse of the same input. A stream hands each element of its `#stream`
repetition to the caller, commits the input before the element, and then
discards that input with the memo entries, slots and records before it. The
proof shows four things. The discards drop nothing that a later step reads.
The stream delivers the elements of the ordinary parse, in order. It ends as
the ordinary parse ends without the start rule's value, its action and its
node-type conversion, with the same recovered errors: the checker keeps every
valid grammar from reading after the repetition what a stream does not keep.
Its compute units are those of that parse with the stream's store policy plus
the length of its texts. The proof then states what the stream holds in
memory after each commit, and bounds it by what the attempts at the elements
of a window of 1,024 units before the commit point built. Finally it shows
that the recovered errors that a stream reports to a diagnostic callback, and
those that a diagnostic limit retains and counts, are the recovered errors of
the ordinary parse in order, and that the typed stream entry points of a
generated parser deliver the conversions of those elements and end as the
untyped stream ends.

## Setting

Fix a grammar, a start rule $S$ with a streaming repetition $\rho$, a position
unit, an input $t$ and a recording mode. Three parses are compared:

- the **stream parse** $\mathcal{S}$, a stream parse of $t$ whose reader
  splits $t$ into reads in some way;
- the **batch parse** $\mathcal{B}$, the ordinary parse of $t$ by `Parse`, in
  which `#stream` is an ordinary repetition, except that the call of $S$ at
  depth 1 builds no value and stores no result: it evaluates its body, but
  neither the action of $S$ nor the conversion of its value to the node type
  of $S$, and it takes no entries of recovered errors as a call that stores
  its result does. Every other call of $S$ builds its value and stores its
  result as the store policy says;
- the parse $\mathcal{B}_s$, which is $\mathcal{B}$ with the store policy of a
  stream: every evaluation of a memoized rule but that of the call of $S$ at
  depth 1 stores its result, and nothing is discarded.

When the parses keep the [threshold entries](memoization.md#consequences) that
the linear-cost proof assumes, $\mathcal{S}$, $\mathcal{B}$ and $\mathcal{B}_s$
store the result of an evaluation of a threshold rule when it is long, which the
positions where its repetitions, skips, operands and applications of operators
end decide. The decision reads no unit, so the units of a text, which are counted
in $\mathcal{S}$ and not in $\mathcal{B}$ (U), do not enter it. A parse with insertion keeps no
threshold entry, so this paragraph asks nothing of it. Threshold entries are memo
entries in all that follows: a stream drops them with the others (P), and a call
looks its key up at its own position. A rule with `#stream` in its body is a
threshold rule at every call but the top call, which stores nothing (A).

The outermost call of $\mathcal{B}$ is that of $S$ at depth 1, and its action
and conversion would be the last steps of the parse. So $\mathcal{B}$ takes
the steps of `Parse` up to the end of the body of $S$, and ends as `Parse`
ends whenever that action and conversion succeed, apart from the value, their
compute units and the units of the entries that `Parse` takes where it stores
the result of that call. $\mathcal{B}$ and $\mathcal{B}_s$ are both instances of
the memoized parse $\mathcal{M}$ of the
[memoization proof](memoization.md#setting), whose storing is free under its
conditions, with the outermost call built as above: no evaluation reads the
value or the memo entry of that call, since building its value is the last
step of the parse, and $S$ is on no left-recursion cycle (T), so no call of
$S$ at position $0$ occurs inside it. Outcomes, keys and the
reference parse $\mathcal{R}$, with the same outermost call, are as defined
there.

A **commit** at $c$ follows the delivery of an element that ends at $c$. The
**commit point** at a step of $\mathcal{S}$ is the position of the last commit
before it, or $0$ if there is none. Write $c_1 \le c_2 \le \dots$ for the
positions of the commits.

**Scope.** The proof covers a stream parse that runs to its end. No limit
stops it (nesting, compute, input, memory or missing tokens), no cancellation
stops it, and no callback and no reader returns an error or panics. For a stream that a
cancellation or a limit interrupts,
[Interruptions](interruptions.md#lemma-4-streams-keep-what-they-delivered)
shows that its deliveries are a prefix of those of the stream that is not
interrupted, and under a compute limit the same prefix on every backend. The
theorems cover parses with and without insertion of
[`#missing`](../language/pragmas.md#missing) tokens, as the memoization proof
does; with insertion, the state of a step includes the insertion state of (I).
A stream that the limit of missing tokens stops is outside this scope. Part 4
of the theorem on batch parses is about it too, and so are the statements
that take that part: part 1 of the theorem on diagnostics and parts 1 and 2
of the corollary on typed streams. Every other statement of the proof is about a
stream that this limit does not stop. Lemmas 1 to 6 and the two theorems after them take no
[diagnostic limit](../runtime/streaming.md#recovered-errors), so the stream
keeps all of its recovered errors to the end of the parse and returns them;
the corollary on memory and [Diagnostics](#diagnostics) treat the limit and
the diagnostic callback.

**Rules of the specification.** The proof cites the following rules, named as
it uses them.

- **(T) Placement.** `#stream` annotates a repetition that is the body of a
  rule, an item of the body's top-level sequence, also of a sequence grouped
  in such an item, as in `("h" (a* #stream)) $$`, or the expression that such
  a body or item captures. Only groups, captures and the attributes
  `@error`, `@diagnostic` and `#ignorecase` may stand on the way. Only the
  start rule streams, at call depth 1. A rule with `#stream` is on no
  left-recursion cycle, and `#recover` does not wrap the repetition
  ([Grammar](../runtime/streaming.md#grammar)). The cycles are those of the
  mode of the parse, found with insertion for a parse that inserts
  ([Left Recursion](../language/parser-expressions.md#left-recursion)). None of the expressions that
  may stand on the way continues after its expression fails, as a choice, an
  option, a repetition, a lookahead, `#recover` or `#missing` would: a
  sequence fails when an item fails, a group, a capture or such an attribute
  fails with its expression, and a call of the start rule at depth 1 that
  fails ends the parse.
- **(H) Handed elements.** Handed elements are not included in the
  repetition's returned list
  ([`#stream`](../language/pragmas.md#stream)). Each element is delivered when
  it matches, before the next one is tried, and is final
  ([Delivery and Finality](../runtime/streaming.md#delivery-and-finality)).
  The bounds of `#repeat`, the minimum and the rule for an empty element are
  those of an ordinary repetition
  ([Grammar](../runtime/streaming.md#grammar), rows *Finite bounds* and
  *Empty elements*; [`#stream`](../language/pragmas.md#stream), whose
  zero-width iteration stops ordinary repetitions too).
- **(R) Reads after the repetition.** The predicates of $S$ that run after
  $\rho$ read no capture that holds $\rho$, and take no `text` whose argument
  reads a capture made before $\rho$ that does not hold a string node; a
  `text` of a lambda parameter counts as a text of each capture that its
  statement reads. The inline actions after $\rho$ see only their own
  captures ([Grammar](../runtime/streaming.md#grammar), row *Reads after the
  repetition*). A grammar that breaks the rule is rejected.
- **(A) Start value.** A stream parse builds no value of $S$ at its top call:
  it evaluates neither the action of $S$ nor the conversion of its value, and
  counts none of their compute units. The top call counts the units of its call
  and of its key as every call does, but it stores no memo entry, so it takes
  no entries of recovered errors and counts no unit for them ([Entry Points](../runtime/streaming.md#entry-points),
  [Compute Units](../runtime/parsing.md#compute-units)).
- **(X) Texts.** In a stream, `text` of a node other than a string node whose
  range begins at or after the commit point is the input of the range; one
  whose range begins before the commit point ends the parse with an error,
  which only a compiled grammar that no compiler made can take. A string node
  holds its text.
  Positions count from the start of the whole input
  ([Positions and Text](../runtime/streaming.md#positions-and-text)).
- **(L) Looking back.** An evaluation at $p$ examines no slot before $p - 1$.
  Only `^` examines $p - 1$, and the stream keeps the unit before the commit
  point for it. No construct of the language looks further back
  ([Positions and Text](../runtime/streaming.md#positions-and-text)).
- **(P) Discards.** After a commit at $c$, a stream discards the input before
  $c - 1$. It drops memo entries at positions before $c$ where the parse makes
  no later call ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)).
  It drops the slots of skip runs and the records of run sites and scan sites
  at positions before $c$ ([Skip Runs](../runtime/parsing.md#skip-runs),
  [Run Sites](../runtime/parsing.md#run-sites),
  [Scan Sites](../runtime/parsing.md#scan-sites)). It drops the memo entries,
  slots and records at the first commit at least $W = 1024$ units past the
  commit at which it last dropped them, or past position $0$, and at no other
  commit ([Memory](../runtime/streaming.md#memory)). Only a stream with a
  diagnostic limit forgets the entries of its record of recovered errors
  whose errors it has delivered
  ([Compute Units](../runtime/parsing.md#compute-units)); without one it
  keeps them to the end
  ([Recovered errors](../runtime/streaming.md#recovered-errors)). With the
  release of the delivered element (H) and the insertions that (I) drops, this
  lists everything a commit drops:
  the farthest failure, its expected items, the open evaluations and the
  values they hold stay.
- **(I) Insertions.** A parse with insertion keeps, besides the state of a
  parse without it, the count of the insertions that it has attempted, which
  the limit bounds for the whole stream, and the insertions on its path, each
  with its site, its activation and its position. A site inserts at most once
  for an activation at a position on the path, an activation is identified by
  its rule and the position where it began, and backtracking removes the
  insertions made after the point that it returns to and refunds no attempt
  ([`#missing`](../language/pragmas.md#missing)). A commit keeps the count and
  the insertions on the path at or after the commit point
  ([Missing Tokens](../runtime/streaming.md#missing-tokens)). The proof
  requires one thing more, which Lemma 6, the theorem on memory and the
  corollary on memory under a diagnostic limit take: a
  commit drops the insertions on the path before the commit point. Lemma 2
  shows that no later step reads them. The implementations do not drop them
  yet ([What the Proof Does Not Show](#what-the-proof-does-not-show));
  Lemmas 1 to 5 and the other theorems do not use the drop. The label of an
  `@error` and the activation are state of open evaluations, which a commit
  leaves as they are.
- **(G) Diagnostics.** A recovery is **committed** when an element is
  delivered or the parse succeeds while the record of the parse holds it. A
  diagnostic callback receives each committed recovery once, in order,
  immediately before the element it belongs to; one made before the
  repetition with those of the first element, or of the suffix if no element
  is delivered; and those of a successful suffix before the terminal result.
  A diagnostic limit of $n > 0$ retains the latest $n$ committed recoveries in
  order of occurrence. If the stream committed more than $n$, its terminal
  error is `TruncatedSyntaxErrors`, whose `Errors` is the retained tail,
  `Total` the number of committed recoveries and `Dropped` the number of them
  that the tail does not hold; otherwise it is the ordinary `SyntaxErrors`
  ([Recovered Errors](../runtime/streaming.md#recovered-errors)).
- **(W) No walk records $\rho$.** $\rho$ is no scan site
  ([Scan Sites](../runtime/parsing.md#scan-sites)) and no recorded site
  ([Conditions for Linear Cost](../runtime/parsing.md#conditions-for-linear-cost)),
  so its walk keeps no record. The expression of a run site, and every rule
  it calls, contains no `#stream`
  ([Run Sites](../runtime/parsing.md#run-sites)), so no recorded walk
  contains $\rho$.
- **(V) Scope.** Inside a repetition element, only captures from that
  iteration are visible
  ([Predicate Actions](../language/predicates.md)). A rule's captures are
  visible only inside the rule. Variables hold `int`, `string` or `bool`
  values ([Variables](../language/predicates.md#variables)).
- **(U) Units.** The compute units of a parse are the units of its events
  ([Compute Units](../runtime/parsing.md#compute-units)). These depend on the
  store policy of the memo, and a stream stores the result of every
  evaluation but that of its top call (A). A text in a stream is an event of one unit for each position
  unit of its result. Outside a stream, `text` counts nothing. Reading the
  input of a stream and delivering its elements count nothing.

## Lemma 1 (Open Evaluations at a Commit)

At each commit at $c$, the evaluations that are open are the call of $S$ at
depth 1, the expressions on the path from its body to $\rho$, and $\rho$. No
growth is open, and the lookahead state is $0$. After the commit, every
evaluation begins at a position of at least $c$ and examines no slot before
$c - 1$.

*Proof.* $\rho$ streams only in the call of $S$ at depth 1, and by (T) the path
from the body of $S$ to $\rho$ consists of sequences, groups, captures and
the attributes `@error`, `@diagnostic` and `#ignorecase`. The element
delivered at the commit is the value of an iteration that has matched and
completed (H), so no evaluation inside $\rho$ is open. No lookahead is on
the path, so the lookahead state is $0$. The call of $S$ is the outermost
call. $S$ is on no left-recursion cycle (T), so no growth is open.

After the commit, $\rho$ tries its next iteration at $c$, or ends at $c$. Each
evaluation begins at the position its parent has reached. An open evaluation
that has begun at $p$ has reached a position of at least $p$. When a part of
it fails, it goes back only to a position that it has itself reached. The
open evaluations above $\rho$ never go back to a position before $c$: they
take the end of $\rho$ as the start of the next item, and by (T) none of them
continues after a failure. A failure on the path fails the call of $S$ and
ends the parse. So every evaluation that begins after the commit begins at a
position of at least $c$, by induction on the order in which evaluations
begin. By (L), an evaluation at $p \ge c$ examines no slot before
$p - 1 \ge c - 1$. $\square$

## Lemma 2 (Discards Drop Nothing That Is Read)

After a commit at $c$, no step of $\mathcal{S}$ reads input before $c - 1$,
looks up a memo entry at a position before $c$, or looks up a slot or a record
at a position before $c$. So $\mathcal{S}$ takes the steps that it would
take without the discards of (P), and it drops memo entries only where the
parse makes no later call, as (P) requires.

*Proof.* An evaluation reads input at the slots it examines, and by Lemma 1
every slot examined after the commit is at least $c - 1$. The only other
step that reads input is `text` of a node other than a string node, which in
a stream reads the input of a range that begins at or after $c$, or ends the
parse without reading any (X), so it reads nothing before $c$; a string node
holds its text and reads no input. Lemma 4 shows that no step of a grammar
that compiles ends the parse that way.

A call looks up the memo at its own position, and a walk of a skip run, a run
site or a scan site looks up its slots and records at the starts of its
iterations. By Lemma 1, both are positions of at least $c$. No growth is open
(Lemma 1), so no result kept under (D) of the memoization proof is left to
answer a call: what it keeps is dropped when the first growth at its position
ends. No walk records $\rho$ (W), so no record holds an element that the
commit released. Within the scope, (P) forgets no recovered error.

With insertion, an attempt to insert at a position $q$ reads the count and
the insertions on the path at $q$ (I). It is made by an evaluation at $q$,
and $q \ge c$ after the commit (Lemma 1), so no attempt reads an insertion at
a position before $c$, and a commit keeps the others and the count (I).

Recording again the events of a result that the language keeps with them, the
current result of a growth or an attempt of an Operators Rule, reads the path
too: for each event of the result it reads whether the path holds an event of
the same site, activation and position
([`#missing`](../language/pragmas.md#missing)). No growth and no Operators
Rule expression is open at a commit (Lemma 1), so a result that is recorded
again after a commit at $c$ was made by an evaluation that began after that
commit, at a position of at least $c$. Its events are at positions of at
least $c$, and the events of the path that the step compares them with are at
those positions, which the commit kept.

One more step reads the path: a round of an Operators Rule expression that
keeps or takes a carry reads which insertion is the newest on the path, and
takes the carry only where that is the one that was newest when the carry was
kept ([Expressions That Repeat Cost](../runtime/parsing.md#expressions-that-repeat-cost)).
It reads no other part of the path, and it only compares the two. No
Operators Rule expression is open at a commit (Lemma 1), so the carry of an
expression is kept and taken between two commits, and the insertions that a
commit dropped are the same absent ones at both times. Let a round keep a
carry and a later round of the expression ask for it. If the newest
insertion at either time was made after the expression began, it is on the
path of the parse that drops and of the parse that does not, and the two
compare it alike. Otherwise, at that time, the path holds no insertion made
since the expression began: the newest one is then the same insertion from
before the expression in the parse that does not drop, and the same one, or
none, in the parse that drops. In each case the comparison has the same
result in both parses, so a round takes the carry in one exactly when it
does in the other. $\square$

**With a diagnostic limit.** The entries that a stream with a limit forgets
are read only as the start of the errors that the parse returns. The
recovered errors recorded within an open evaluation are taken as the list of
an entry only when that evaluation stores its result. By Lemma 1, the open
evaluations at the commit are the call of $S$ at depth 1, the path and
$\rho$; none of these stores a result: the call of $S$ by (A), the path
because its nodes are no calls (T), and $\rho$ records nothing (W).
[Diagnostics](#diagnostics) shows which errors the tail keeps.

## Lemma 3 (Ranges Around a Commit)

Let $c$ be the commit point at a step of $\mathcal{S}$ that takes `text` of a
node $x$ other than a string node. If the step is inside an iteration of
$\rho$, the range of $x$ begins at or after $c$, and the text is the text that
$\mathcal{B}_s$ takes. A step before $\rho$ has $c = 0$. After $\rho$ ends,
the range of $x$ either begins at or after $c$, or ends at or before $c$.

*Proof.* Inside an iteration, the step reads the captures of the iteration
(V), the values of the rules it calls, and variables, whose values are
scalars (V) and hold no node. The iteration begins at the commit point $c$,
or at the start of $\rho$ before the first commit, where $c = 0$. Its
captures and the results of its calls are values of evaluations that begin
at or after the start of the iteration (Lemma 1). A result that a memo entry
holds is the value of an evaluation that began at the position of the entry,
which is the position of the call. A string, tuple or list node or a
recovered value made by an evaluation has a range inside the input that
evaluation matched or skipped. The fields of such a value are values of the
same kind. Lists and structs that actions build have no range that `text`
takes ([`text`](../language/actions.md#text)). So $x$ begins at or after $c$,
and by (X) its text is the input of its whole range, as in $\mathcal{B}_s$.

Before the first commit, $c = 0$. After $\rho$ ends, the nodes that the
start rule and the rules it calls read fall into three groups. Captures
made before $\rho$ end at or before the start of $\rho$. A capture that holds
$\rho$ has the range of $\rho$. Nodes made after $\rho$
begin at or after its end. Let $e$ be the end of $\rho$. An iteration that
fails consumes nothing, so $e$ is the end of the last element if $\rho$
delivered one, and then $c = e$. If $\rho$ delivered none, then $c = 0$.
Ranges that end at or before the start of $\rho$, or that end at $e$, end at
or before $c$ in the first case and begin at or after $c = 0$ in the second.
Ranges that begin at or after $e$ begin at or after $c$ in both cases.
$\square$

So after at least one element, a text of a node made before or by $\rho$
whose range is not empty at $c$ begins before $c$ and, by (X), would end
$\mathcal{S}$ with an error where $\mathcal{B}_s$ goes on; (R) keeps every
valid grammar from taking it (Lemma 4).

## Lemma 4 (No Text Begins Before the Commit Point)

No step of $\mathcal{S}$ reads the list of $\rho$. Every `text` that
$\mathcal{S}$ takes at a step is of a range that begins at or after the
commit point, and is the text that $\mathcal{B}_s$ takes at the same step,
provided the two parses have taken the same steps before it.

*Proof.* The list of $\rho$ is visible only through a capture that holds
$\rho$, which is made when $\rho$ ends (V). Inside an iteration the capture
does not exist yet, and an iteration sees only its own captures (V). After
$\rho$ ends, the steps of $\mathcal{S}$ are those of the items of the path
after $\rho$, of the expressions on the path that end after it, and of the
calls, inline actions and predicates within them. The predicates of $S$ read
no capture that holds $\rho$ (R). The inline actions and the rules called see
only their own captures (R, V). The action of $S$ at the top call, which could
read it, is not evaluated (A). Variables hold scalars (V), not the list.

A text taken before the first commit has $c = 0$ and is whole by (X). A text
taken inside an iteration is the text of $\mathcal{B}_s$ by Lemma 3. After
$\rho$ ends at $e$, the commit point is $c \le e$ (Lemma 3). A text there is
taken by a predicate of $S$, by an inline action, or within a called rule. An
inline action and a called rule take texts of their own captures and of the
values of their calls, all made by evaluations that begin at or after $e$
(Lemma 3), so their ranges begin at or after $c$ and the texts are whole (X).
A predicate of $S$ takes a text of an expression that reads, by (R), only
captures made after $\rho$, which begin at or after $e$; captures made before
$\rho$ that hold a string node, whose text they hold (X); variables, which
hold scalars; and lambda parameters, which count as the captures that the
statement reads, so they range over values of the same captures. Every such
text begins at or after $c$, so by (X) it is the input of its whole range,
the text of $\mathcal{B}_s$, and no step ends the parse with the error of
(X). $\square$

For example, (R) rejects `h:("h" "h") (("a" ";")* #stream)
{ len(text($h)) == 2 } $$`: after an element, the range of `$h` begins before
the commit point, so a stream would end with an error where the batch parse
succeeds. A variable
bound before the repetition carries such a text across it.

## Lemma 5 (Stream Steps Follow the Parse With Its Policy)

$\mathcal{S}$ and $\mathcal{B}_s$ take the same steps in the same states,
except that the list of $\rho$ in $\mathcal{S}$ holds no element. The
iterations of $\rho$ have the same outcomes, and the elements that
$\mathcal{S}$ delivers are the elements of the list of $\rho$ in
$\mathcal{B}_s$, in order.

*Proof.* By induction on the steps. A step reads the input, the memo, the
slots and records, the state of the evaluation, the recovered errors, the
farthest failure with its expected items, and the values that it can see.

- **Input.** $\mathcal{S}$ demands input until the slot is read or the input
  ends. Each slot it reads holds what the same slot of $t$ holds, whatever the
  reads. The discarded input is not read (Lemma 2), and every text is the
  text of $\mathcal{B}_s$ (Lemma 4).
- **Memo, slots and records.** Both parses store under the same policy, and
  the discards change no lookup (Lemma 2). So both look up and find the same
  entries. This holds of threshold entries as well: by the induction an
  evaluation of a threshold rule takes the same steps and the same texts in
  both parses, so it is long in both or in neither.
- **Farthest failure and expected items.** A commit drops none of them (P).
- **Recovered errors.** Within the scope, a commit forgets none (P).
- **Insertions.** In a parse with insertion, both parses count the same
  attempts against the same limit, since the limit of a stream holds for the
  whole stream (I). An attempt reads the insertions on the path at its
  position, and a commit drops none that a later attempt reads (Lemma 2), so
  each attempt inserts in $\mathcal{S}$ exactly when it does in
  $\mathcal{B}_s$. A round of an Operators Rule expression takes its carry in
  $\mathcal{S}$ exactly when it does in $\mathcal{B}_s$: the carry is state of
  the expression, which no commit falls inside, and the comparison of the
  newest insertion has the same result in both (Lemma 2).
- **Values.** The two states differ only in the list of $\rho$ (H). No step
  reads it (Lemma 4).
- **The top call.** Neither parse evaluates the action of $S$ or converts its
  value at the call at depth 1 (A and the setting).

The number of iterations, the minimum and maximum of `#repeat`, and the rule
for an empty element are the same in both parses (H). An element is the value
of an iteration that matched, so the elements are those of the list in
$\mathcal{B}_s$. $\square$

## Theorem (Stream Parses Follow Batch Parses)

Let $\mathcal{S}$ run to its end. Parts 1 to 3 are about a stream within the
scope of the setting. Part 4 is also about a stream that the limit of missing
tokens stops, within the rest of that scope.

1. **Elements.** The elements that $\mathcal{S}$ delivers are, in order, the
   values of the iterations of $\rho$ that match in $\mathcal{B}$, equal as
   values. If $\mathcal{B}$ ends with a run-time error inside an iteration,
   $\mathcal{S}$ ends with it after delivering the elements before that
   iteration.
2. **Outcome.** $\mathcal{S}$ ends as $\mathcal{B}$ ends. It succeeds if and
   only if $\mathcal{B}$ succeeds, with the recovered errors of $\mathcal{B}$
   in the same order. Otherwise it fails with the syntax error of
   $\mathcal{B}$ (its position, with the line and column that the corollary
   on lines and columns gives, expected items and messages) or the run-time
   error of $\mathcal{B}$. Neither returns a value. The limit of missing
   tokens does not stop $\mathcal{B}$, since it does not stop $\mathcal{S}$
   (part 4).
3. **Units.** The compute units of $\mathcal{S}$ are those of $\mathcal{B}_s$
   plus the total length of the results of the texts it takes. The units, the
   elements and the outcome of $\mathcal{S}$ do not depend on how the reader
   splits $t$.
4. **Insertions.** With insertion, $\mathcal{S}$ makes the insertions of
   $\mathcal{B}$, with the same errors in the same order. The limit of
   missing tokens, one for the whole stream, stops $\mathcal{S}$ at the
   insertion where it stops $\mathcal{B}$, or stops neither. A stream that it
   stops fails with the `MissingTokenLimitError` of the limit, as
   $\mathcal{B}$ does, and it has delivered the values of the iterations of
   $\rho$ that matched in $\mathcal{B}$ before that insertion.

*Proof.* For parts 1 to 3 the limit of missing tokens does not stop
$\mathcal{S}$. By Lemma 5, $\mathcal{S}$ takes the steps of $\mathcal{B}_s$ to the
end and delivers the iterations of $\rho$ in $\mathcal{B}_s$. It therefore
has the outcome of $\mathcal{B}_s$, and the recovered errors are the same
sequence. The limit does not stop $\mathcal{B}_s$, which takes the attempts
of $\mathcal{S}$, and so by part 4, which is proved below without parts 1 to
3, it does not stop $\mathcal{B}$.

$\mathcal{B}_s$ and $\mathcal{B}$ are instances of $\mathcal{M}$ with an
empty table that keep the carries of the Operators Rules, with and without
insertion. The
[Operator Carries theorem](operator-carries.md#theorem-carries-keep-the-outcome)
adds the carries to the memoization theorem in both modes. Take $\mathcal{R}$
with no limit of missing tokens, so that no limit stops it: a parse that
keeps carries takes no more attempts than $\mathcal{R}$ and may pass a limit
that would stop it (Operator Carries,
[The budget](operator-carries.md#theorem-carries-keep-the-outcome)). By the
[memoization theorem](memoization.md#theorem-memoization-never-changes-the-result)
with the carries, both return the recovered errors and syntax error of $\mathcal{R}$, or abort
with its run-time error. Its invariant (I1) holds for every evaluation,
including the body of $S$ at the top call, whose outcome without its value is
the outcome of that call, and each iteration of $\rho$, whose
state is the same in all three parses by induction. So the iterations have
the outcomes of $\mathcal{R}$ in both parses, and parts 1 and 2 follow. The
values agree as in [Consequences](memoization.md#consequences).

With insertion, both parses obey condition (N) of that proof, since a stream
parse memoizes as a parse with insertion does
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). The
call of $S$ at depth 1 is the only call of $S$ at position $0$, since $S$ is
on no left-recursion cycle of the analysis with insertion (T), so the
outermost call, which builds no value, is one call and the same call in the
three parses. The limit stops neither parse, so both make
the insertions of $\mathcal{R}$, with the same errors in the same order, and
by Lemma 5 with (I) $\mathcal{S}$ makes those of $\mathcal{B}_s$.

For part 3, the two parses take the same steps (Lemma 5), so they perform the
same events of (U). The only exception is `text`, which costs the length of
its result in $\mathcal{S}$ and nothing in $\mathcal{B}_s$; the results are
the same texts (Lemma 4). The steps of $\mathcal{S}$ read only the slots of
$t$, whatever the reads, and its commits and discards depend only on its
steps. So nothing in it depends on how the reader splits $t$.

For part 4, $\mathcal{S}$ takes the attempts of $\mathcal{B}_s$ in the same
order, against one limit for the whole stream: Lemma 5 is an induction on the
steps, and with (I) it holds up to the first attempt that passes the limit.
The step left is that $\mathcal{B}_s$ and $\mathcal{B}$ take the same
attempts in the same order.

*Same attempts.* $\mathcal{B}_s$ and $\mathcal{B}$ differ only in what they
store, and so in what each **answers** from what it stored: a call from an
entry of its memo, and a call, a step of a growth or a run of steps of a
growth from what it keeps under (D) of the
[memoization proof](memoization.md#setting). By (N) each parse
answers only calls, steps and runs of rules that are not inserting. Such a
call, step or run takes no attempt and appends no event to the insertion
path, whether it is evaluated
([Rules That Do Not Insert](memoization.md#rules-that-do-not-insert)) or
answered.

The induction pairs evaluations of the two parses, in the order in which
they begin in $\mathcal{B}_s$, up to the first attempt that passes the limit.
It starts with the call of $S$ at depth 1, which both parses evaluate. A
paired call, step or run is **answered** when at least one of the two parses
answers it, and the evaluations inside an answered one are not paired. A run
of steps that one parse takes at once is paired with the steps that the other
evaluates or answers one by one, as one answered run. Call
the paired evaluations **outer**; the ancestors of an outer evaluation are
outer. The claim is that each evaluation that a parse makes inside no
answered call, step or run is outer, and that the two evaluations of a pair
begin in the same order, in the same state of the
[Operator Carries proof](operator-carries.md#setting), which holds the
nesting and, with insertion, the insertion path, the activation and the label
of the `@error` in force, have the same outcome, and in an Operators Rule
expression read the same carry.

- An answered call, step or run has the same outcome in both parses, the
  outcome of $\mathcal{R}$ (the Operator Carries theorem), whether one parse
  evaluates it or both answer it. It appends no event and takes no attempt in
  either parse, as above. It leaves the carry of the evaluation around it as
  it found it, since a call saves that carry and restores it and a step or a
  run of a growth lies inside the call of its leader, and it leaves the
  variables of its caller unchanged, since assignments in a called rule are
  not visible to the caller
  ([Variables](../language/predicates.md#variables)).
- Every other step of an outer evaluation reads its state, the outcomes of the
  evaluations nested in it and, in an Operators Rule expression, the carry. A
  round takes the carry at the position where it was kept, at a nesting no
  deeper, with the same newest event of the insertion path and in the same
  environment, where no assignment since gave a variable another value that
  backtracking did not undo ([Expressions That Repeat Cost](../runtime/parsing.md#expressions-that-repeat-cost)).
  The outer steps of the evaluation are the only steps that set any of these,
  by the case above, and they are the same in both parses by induction. An
  event is appended by the same step in both parses, so the newest event is
  that of the same step. So a round takes the carry in $\mathcal{B}_s$ exactly
  when it takes it in $\mathcal{B}$, and the steps are the same, and so are
  the evaluations that they begin, which are paired.

An attempt is taken only by a `#missing` literal that inserts and by
recording again the events of a result that the language keeps with them
([`#missing`](../language/pragmas.md#missing)), and whether a step takes one
depends on its state ((A4) of the [memoization
proof](memoization.md#assumptions)). An answered call, step or run takes
none in either parse, so every step that takes one is a step of an outer
evaluation, and the two parses take the same attempts in the same order.

The count of attempts is therefore the same in $\mathcal{S}$,
$\mathcal{B}_s$ and $\mathcal{B}$ at each attempt, and no step reads it but
the check against the limit, which is the same. So the limit stops the three
at the same insertion, with the `MissingTokenLimitError` of the limit, or
none of them. A stream that it stops has taken the
steps of $\mathcal{B}_s$ up to that insertion and delivered the iterations of
$\rho$ that matched before it (Lemma 5); they are outer evaluations, so they
are the iterations that matched in $\mathcal{B}$ before it, with the same
values. $\square$

**The batch parse and `Parse`.** $\mathcal{B}$ is `Parse` without the action
and conversion of the top call of $S$. When the start rule has neither, or
they succeed, the stream ends as `Parse` ends, without its value. When they
fail, `Parse` ends with their run-time error while the stream does not. Only
the action can fail in a valid grammar. Without an action, the value of the
body is the list node of $\rho$ or the tuple node of the body's sequence, by
(T): groups and the attributes allowed on the way create no value, a capture
has the value of its operand, and a sequence is a tuple node even of one
element, with the elements of a sequence grouped in it
([Values and the Concrete Syntax Tree](../language/parser-expressions.md#values-and-the-concrete-syntax-tree)).
The checker rejects a declared node type to which such a value cannot be
converted ([Types and Errors](../language/actions.md#types-and-errors)). In
the grammar

```sxir
@start
rule main = ("(" main ")")? xs:(([a-z] ";")* #stream) => 10 / (len($xs) - 2)
```

`Parse` of `a;a;` and of `(a;)a;a;` fails with a division by zero, and the
stream succeeds and delivers two elements. The call of `main` inside the
parentheses is not at depth 1 and builds its value, so on `(a;a;)a;` both
fail.

**Units of the batch parse.** The units of $\mathcal{S}$ are those of
$\mathcal{B}_s$, not of $\mathcal{B}$: an ordinary parse leaves no result for
the first evaluation of a memoized rule at a position, which a later call
evaluates again, while a stream stores every result
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). When the
parses keep threshold entries, the two can also differ in which evaluations are
long, and so in which entries answer later calls ([Setting](#setting)). Neither
counts the units of the action of $S$ at the top call, nor those of the
entries of recovered errors that `Parse` takes where it stores the result of
that call when $S$ is memoized; `Parse` counts both.
The default compute limit of a stream also differs from that of a batch parse
([Default Limits](../runtime/parsing.md#default-limits)). So a compute limit
can stop one of the two parses and not the other.

## Lemma 6 (What a Stream Holds)

After a commit at $c$, let $b$ be the position of the commit at which the
stream last dropped memo entries, slots and records, or $0$ if it has not
dropped any. Then $c - W < b \le c$, and the stream holds the following, and
what they reach:

- the input from $c - 1$ to the furthest position demanded, and the input
  that it has read past that position;
- the memo entries, slots and records at positions at or after $b$, each with
  its key: the rule or site, the position and the values of variables;
- the open evaluations of Lemma 1;
- what the start rule built before $\rho$;
- the values of variables;
- the farthest failure and its expected items and messages;
- the recovered errors of the parse;
- the line of the first position of the input that it holds and the position
  where that line starts, and the line and column of the farthest failure
  and of each recovered error that it holds, which are numbers;
- in a parse with insertion, the count of attempts and the insertions on the
  path, each at a position at or after $c$.

The list of $\rho$ holds no element. Apart from what the memo entries and
records at or after $b$ reach, the stream holds nothing that an element it
delivered holds. A memo entry, slot or record at a position $p$, and what it
reaches apart from the values of variables in its key, including the errors
that `#recover` recovered in it, was built by evaluations that began at or
after $p$.

*Proof.* The bound on $b$ is by induction on the commits. Before the first
commit, $b = 0$. At a commit at $c$, either $c - b \ge W$ for the $b$ of the
commit before, and the stream drops at $c$, so that $b = c$, or $c - b < W$
and $b$ stays (P). Commits do not go back, so in both cases $c - W < b \le c$.

(P) discards the input before $c - 1$ and the memo entries, slots and records
before $b$, and keeps the farthest failure; (I) drops the insertions on the
path before $c$; the stream may have read input past
the furthest position demanded
([Delivery and Finality](../runtime/streaming.md#delivery-and-finality)). By
Lemma 1, the open evaluations are the call of $S$, the path and $\rho$. Their
values are the captures that the start rule made before $\rho$, and the list of
$\rho$, which holds no element (H). An evaluation that begins
later begins at or after $c$ (Lemma 1). An element was delivered and then
dropped from every structure of the parse but the memo entries and records
that hold it. Variables hold scalars (V), and the keys hold the values of
variables.

A memo entry at $p$ holds the outcome of an evaluation that began at $p$, and
a slot or a record at $p$ holds what a walk that began at $p$ found. The
recovered errors of an outcome are those that `#recover` recovered in the
evaluation ([memoization proof](memoization.md#setting)), so in it or in an
evaluation inside it; those of a walk are those recovered in the walk. The value
of the outcome was built by that evaluation, by the evaluations inside it, and
by the evaluations whose outcomes these took from the memo or a record, which
began where the call or the walk that took them began. Each of these begins at
a position that its parent has reached, which is at or after $p$. None sees a
capture of the rules that called it (V), so what the entry reaches, apart from
the values of variables, these evaluations built. $\square$

## Corollary (Lines and Columns)

For a position $p$ of $t$, let $s(p)$ be the position after the last line
feed of $t$ before $p$, or $0$ if there is none, $\ell(p)$ one more than the
number of line feeds of $t$ before $p$, and $\kappa(p) = p - s(p) + 1$, with
positions in the position unit. The syntax error of $\mathcal{S}$ and each of
its recovered errors, at a position $f$, has the line $\ell(f)$ and the column
$\kappa(f)$, which are those of the same error of $\mathcal{B}$. A stream can
give them from what it holds and two numbers that it keeps for the input it
has discarded, with the lines and columns of the errors that it still holds.

*Proof.* The line and column of an error are $\ell(f)$ and $\kappa(f)$ in
every parse ([Lines and Columns](../runtime/parsing.md#lines-and-columns)),
and in a stream they count from the start of the whole input, whatever it has
discarded ([Positions and Text](../runtime/streaming.md#positions-and-text)).
They are functions of $t$ and $f$. By part 2 of the theorem the syntax error
of $\mathcal{S}$ has the position of that of $\mathcal{B}$, and its recovered
errors are those of $\mathcal{B}$, with their positions. So the lines and
columns are the same.

That a stream can give them is by induction on its commits. Let $d$ be the
first position of the input that the stream holds: $0$ before the first
commit, and at most $\max(c - 1, 0)$ after a commit at $c$ (P). Suppose the stream
keeps $s(d)$ and $\ell(d)$, and the line and column of the farthest failure
and of each recovered error that it has not yet given to the caller. For a
position $p \ge d$ the input from $d$ to $p$ is held, and
$\ell(p) = \ell(d) + k$, where $k$ is the number of line feeds from $d$ to $p$,
and $s(p)$ is the position after the last of them, or $s(d)$ if $k = 0$: the
stream can compute $\ell(p)$ and $\kappa(p)$, and for $p$ the next value of
$d$ this gives the two numbers that it keeps from then on. Every position
that a step records after a commit at $c$, as a farthest failure or as the
position of a recovered error, is at least $c$: the evaluations that begin
after the commit begin at or after $c$ (Lemma 1), a failure and a recovery
are at a position that their evaluation has reached, and an entry or a record
that answers a call or a walk at a position holds only what evaluations that
began there or later built (Lemma 6). So each such position is at least $d$
when it is recorded, and the stream can compute its line and column then or
at any time before the discard that passes it. $\square$

## Theorem (Memory of a Stream)

Call the part of $\mathcal{S}$ that evaluates the body of $S$ up to $\rho$
an **attempt** that starts at $0$, and the trial of each iteration of $\rho$,
whether it matches or not, an attempt that starts at the position where the
iteration begins. Let the **reach** $\lambda$ be the largest distance from
the start of an attempt so far to a slot that it examines or a position at
which an evaluation inside it begins.

After each commit at $c$, every memo entry, slot and record that $\mathcal{S}$
holds, with what it reaches apart from the values of variables in its key, and
every insertion on its path, was
built by an attempt that starts after $c - W - \lambda$, and the input it holds
is at most $\lambda + 2 + B$ units, where $B$ bounds the input that a stream
reads past the furthest position demanded: the buffer of a stream that reads
from a reader, whose size the backend fixes, or the chunk last fed to a stream
that the caller feeds. At most $W + \lambda + 1$ attempts start after
$c - W - \lambda$ and at or before $c$. So the storage that $\mathcal{S}$
holds after the commit is at most a constant times

$$
I_0 + V + E + (\lambda + 2 + B) + (W + \lambda + 1) \cdot C \cdot (1 + V),
$$

where $I_0$ is the storage of what the start rule built before $\rho$ and of
the farthest failure, $V$ the largest storage of the values of variables so
far, $E$ that of the recovered errors of the parse, and $C$ the largest cost of
an attempt. The expected items and messages of
the farthest failure are those of the grammar, each at most once
([Syntax Errors](../runtime/parsing.md#syntax-errors)). Apart from $E$ and $V$,
the bound does not grow with the number of elements delivered: it depends on
the largest attempt and the reach.

*Proof.* By Lemma 6, a memo entry, slot or record that the stream holds is at
a position $p \ge b > c - W$, and what it reaches was built by evaluations
that began at or after $p$. Each of these began inside an attempt, which
started at a position $s$ with $p - s \le \lambda$, so
$s \ge p - \lambda > c - W - \lambda$. The attempt has begun before the
commit, so $s \le c$. An insertion on the path is at a position $q \ge c$
(Lemma 6) and was made by an evaluation at $q$, inside an attempt that started
at $s \ge q - \lambda \ge c - \lambda$; the storage of an insertion, its
site, activation, position and error, is part of the cost of that attempt.
The count of attempts is one number. The input held runs from $c - 1$ to the furthest slot
demanded, which an attempt that starts at or before $c$ examines, so it is at
most $c + \lambda$.

An iteration of $\rho$ begins where the one before ended, and an iteration
that matches the empty string is delivered once and ends the repetition
(H), so no iteration follows it. So the iterations begin at distinct
positions, and at most $W + \lambda$ of them start in the interval, which
holds $W + \lambda$ positions, besides the attempt that starts at $0$.

The memo entries, nodes and values that an evaluation and the evaluations
inside it build are at most proportional to the cost of that evaluation,
since each is built by a step of it that is counted
([Cost](../runtime/parsing.md#cost)). An attempt is an evaluation, so its
evaluations build at most a constant times its cost, which is at most $C$. So
what the attempts in
the interval built, and with it what the stream holds of them, is at most a
constant times $(W + \lambda + 1) \cdot C$, and so is the number of memo
entries, slots and records the stream holds. The key of each holds the values
of variables when it was stored, so the keys take at most a constant times
$(W + \lambda + 1) \cdot C \cdot (1 + V)$. The open evaluations hold what
the start rule built before $\rho$ and the empty list of $\rho$ (Lemma 6), and
the values of variables that the stream holds take at most $V$.
$\square$

The window of $W$ units is the one that
[Memory](../runtime/streaming.md#memory) states: the stream holds no memo
entry, slot or record of a position $W$ or more units before the commit
point. The bound is that of the specification: the memory held depends on the
size of the elements, through $C$ and $\lambda$, and not on the number of
elements delivered, with the recovered errors as the stated exception, which a
diagnostic limit removes (Corollary).

## Corollary (Memory Under a Diagnostic Limit)

With a [diagnostic limit](../runtime/streaming.md#recovered-errors) of
$n > 0$, the storage that $\mathcal{S}$ holds after each commit is at most a
constant times

$$
I_0 + V + n \cdot C + (\lambda + 2 + B) + (W + \lambda + 1) \cdot C \cdot (1 + V),
$$

so apart from $V$ it grows neither with the number of elements delivered nor
with the number of errors recovered.

*Proof.* A diagnostic limit changes a stream only at its commits: it hands the
recoveries committed since the commit before to the diagnostic callback and the
retained tail, which keeps the latest $n$
([Recovered Errors](../runtime/streaming.md#recovered-errors)), and the record
of the parse then forgets them (P). No later step reads what it forgot. The
record before a commit is restored only when an evaluation open at the commit
fails, and by Lemma 1 these are the call of $S$ and the path, whose failure
ends the parse (T), and $\rho$, whose next iteration begins at $c$ with the
record as the commit leaves it. So Lemma 6 and the theorem hold as without a
limit, with $E$ the storage of the tail, since the record holds no error after
the commit. Each error of the tail was recovered inside one attempt, so it
takes at most a constant times $C$. The errors that the memo entries and
records hold are among what they reach, which the theorem bounds apart from
$E$ (Lemma 6). What the callback keeps is the caller's. $\square$

## Corollary (Work of the Drops)

This corollary bounds the work that a stream does to drop what it keeps before
its commit points. It rests on the rules of [Drops of a
Stream](../runtime/parsing.md#drops-of-a-stream) and on the guarantee of
[Compute Units](../runtime/parsing.md#compute-units) that the rest of the work
which counts nothing is, in the sum over the events, at most a constant for each
of them, apart from the walks and searches that it names. Neither the memory
limit nor an interruption changes it: it holds up to every step of a stream.

Let $N$ be the units that a stream has counted up to a step of its parse. The
drops that it has made by then cost at most a constant of the grammar times
$N + 1$ in all.

*Proof.* **Committed positions.** Let $c$ be the last commit point. Every unit
of the input before $c$ was advanced over by a terminal of this parse, which
counted a unit for it, so $c \le N$. The parse stands at $c$ at the commit, and
it moved there from position $0$. A step moves the position forward in one of
two ways. A terminal advances over the units that it matches. Or the parse takes
a result that it stored: a memo entry, the result of a growth, a record of a
walk or the outcome that an Operators Rule carries. This parse made each such
result, since a stream starts with none, by an evaluation that went from the
start of the result to its end before the result was stored. By induction on the
order in which the results were stored, terminals advanced over every unit
between the start and the end. A commit makes its position final, and the units
before two commits are counted once in this sum: the commits divide $[0, c)$
into disjoint parts.

**Number of drops.** Two drops of the entries and records lie at least
$W = 1024$ units apart, and the first at least $W$ units past position $0$ (P).
So there are at most $c / W \le N$ of them, and the constant of the grammar that
each may cost besides adds up to at most a constant times $N$. A commit delivers
an element, and only the last one can be empty
([Grammar](../runtime/streaming.md#grammar), row *Empty elements*), so there are
at most $c + 1 \le N + 1$ commits.

**What is stored.** Storing an entry, a slot, a record, a count or a list of
errors is work of the parse outside its drops, by one step at least for each,
and a walk or a search that the guarantee excepts stores nothing. So the number
of all that the parse has stored is at most a constant times $N + 1$. It
includes what a list of errors holds, since a unit is counted for each entry
taken into a list, the values of a key, whose size is counted with it, and the
places of the working stacks that evaluations took. The slots that a stream
makes go up to the furthest position stored at, one for each position and once
each, and terminals advanced to that position as to a commit point.

**The sum.** The parts of the work of a drop are now bounded in turn. The units
committed since the last drop add up to at most $c$. Each commit is made between
two drops at most once, and what the parse keeps about it is dropped at most
once, at that drop or a later one. The same holds of each thing stored and of
each place that an evaluation took on a working stack. The passes over
everything that the stream holds are at most a constant number, each at most as
long as what was stored. A move of what stays in a structure costs at most a
constant times the elements dropped from the structure since its storage was
made or last moved; no element dropped pays for two moves, since the storage is
new after the first, so the moves of a structure cost at most a constant times
the elements ever dropped from it. The input is dropped by the same rule: its
units are dropped once, and the rest is moved only for a constant share of them.
The structures are at most a constant of the grammar in number. Each sum is at
most a constant times $N + 1$. $\square$

One drop alone has no bound by the events since the last one: in a stream whose
start rule looks ahead over the whole input before its first element, the drops
that follow go through what the lookahead stored, and one of them can move all
of it that is left.

## Diagnostics

Let $\mathcal{S}$ run to its end, with or without a diagnostic callback and
a diagnostic limit. An **emission** hands the recoveries committed since the
emission before to the diagnostic callback and, under a limit, to the
retained tail, then delivers the element, and the commit follows. A stream
that succeeds hands over the recoveries committed since its last emission in
the same way before it returns (G). Under a limit, the record of the parse
forgets the entries whose errors were handed over (P). Let $m$ be the number
of elements delivered, $D_i$ the sequence of recoveries handed over at the
emission of the $i$-th element, and $D_{m+1}$ the sequence handed over at a
successful end.

### Lemma 7 (Committed Recoveries)

At the emission of the $i$-th element, $D_1 \cdots D_i$ is the sequence of
the errors that the record of $\mathcal{B}_s$ holds when the $i$-th iteration
of $\rho$ has matched, and it is a prefix of the errors of every later record
of $\mathcal{B}_s$. If $\mathcal{S}$ succeeds, $D_1 \cdots D_{m+1}$ is the
sequence $\varepsilon$ of the recovered errors of $\mathcal{B}$, in order.
$D_1$ holds the recoveries made before $\rho$ and in its first iteration, or,
if $m = 0$, $D_1$ is all of $\varepsilon$. This holds with and without a
diagnostic limit.

*Proof.* Without a limit, $\mathcal{S}$ takes the steps of $\mathcal{B}_s$
in the same states (Lemma 5), so its record of recovered errors is that of
$\mathcal{B}_s$ at every step. Write $R_i$ for the errors of the record when
the $i$-th iteration has matched, and $R_0$ for the empty sequence. A record
changes in two ways: a recovery, an insertion, the recording again of the
events of a kept result, or a call that reuses a result, appends to it, and
backtracking drops what was recorded after the point that it returns to;
taking entries as the list of a stored result keeps their errors in place
([Compute Units](../runtime/parsing.md#compute-units)). The evaluations
that are open when the iteration has matched are the call of $S$, the path
and $\rho$ (Lemma 1). $\rho$ goes back only to the start of an iteration
that fails, which is the end of the $i$-th iteration or later, and the
evaluations above it do not go on after a failure (T). So nothing drops an
error of $R_i$ while the parse runs, and $R_i$ is a prefix of the errors of
every later record: of $R_{i+1}$, and of the record at a successful end,
whose errors are $\varepsilon$ in $\mathcal{B}_s$ and so in $\mathcal{B}$
(the theorem on batch parses, part 2). The errors handed over at the emission
of the $i$-th element are those committed since the emission before, which
are the errors of $R_i$ after $R_{i-1}$, and at a successful end those of $\varepsilon$
after $R_m$. So $D_1 \cdots D_i = R_i$ and
$D_1 \cdots D_{m+1} = \varepsilon$. $R_1$ holds what the record held when
$\rho$ began and the recoveries of the first iteration.

With a limit, the record forgets at each emission the entries whose errors
it hands over. No step reads them: the entries of a record are read when an
open evaluation stores its result and takes them as its list, when
backtracking returns to a point of the record, and when the errors of the
outcome are listed. Of the evaluations open at an emission only the call of
$S$ could store, at the end of the parse, where no later call reads its
entry (Lemma 2, *With a diagnostic limit*); backtracking returns only to
points after the emission, as above; and the outcome lists the tail instead.
So by induction on the steps $\mathcal{S}$ takes the steps of the stream
without a limit, and its record holds, at each step, the errors of that
stream's record after those handed over. The sequences handed over are
therefore the same $D_i$. $\square$

### Theorem (Diagnostics of a Stream)

Let $\mathcal{S}$ run to its end, within the scope of the setting or, for
part 1, stopped by the limit of missing tokens within the rest of that scope,
with or without a diagnostic callback and a diagnostic limit, and let
$\varepsilon = e_1, \dots, e_N$ be the recovered errors of $\mathcal{B}$
if it succeeds.

1. **Elements and outcome.** Parts 1 and 2 of the theorem on batch parses
   hold as without a limit, except for the form of the errors that a
   successful stream returns, which part 3 below gives. Part 4 of that
   theorem holds too, also of a stream that the limit of missing tokens
   stops.
2. **Callback order.** If $\mathcal{S}$ succeeds, the diagnostic callback
   receives $e_1, \dots, e_N$, each once and in this order. The errors of
   $D_i$ arrive after the $(i-1)$-th element and before the $i$-th, and those
   of $D_{m+1}$ after the last element and before the stream returns. If
   $\mathcal{S}$ fails after $m$ elements, the callback has received
   $D_1 \cdots D_m$, the errors that the record of $\mathcal{B}_s$ held when
   the $m$-th iteration matched.
3. **Terminal error.** A stream that succeeds returns no error if $N = 0$.
   Without a limit, or with a limit $n \ge N$, it returns the `SyntaxErrors`
   $e_1, \dots, e_N$. With a limit $n < N$ it returns
   `TruncatedSyntaxErrors` whose `Errors` are $e_{N-n+1}, \dots, e_N$ in
   order, whose `Total` is $N$ and whose `Dropped` is $N - n$, unless
   `CountsSaturated` is set.
4. **Units.** The compute units of $\mathcal{S}$ are those of the stream
   without a diagnostic callback and a diagnostic limit.

*Proof.* Part 1. $\mathcal{S}$ takes the steps of the stream without a limit
(Lemma 7), and a callback that returns nil changes no step, so it delivers
the same elements, takes the same attempts of insertions and ends in the same
way, also where the limit of missing tokens stops it.

Part 2. The emission of the $i$-th element hands $D_i$ to the callback in
order and then delivers the element, and a successful end hands over
$D_{m+1}$ before it returns (G). By Lemma 7 their concatenation is
$\varepsilon$, and each error is handed over once, at the first emission or
end after it was recorded. A stream that fails hands over nothing after its
last emission.

Part 3. The tail receives the errors that the callback receives, in the same
order, and keeps the latest $n$ (G). After all of $\varepsilon$ it holds
$e_1, \dots, e_N$ if $N \le n$, and the last $n$ of them otherwise. The
number of committed recoveries is $N$, so `Total` is $N$ and `Dropped` is
$N - n$, the number that the tail does not hold (G). Counts that saturate
are lower bounds
([Recovered Errors](../runtime/streaming.md#recovered-errors)).

Part 4. The two streams take the same steps (Lemma 7), so they perform the
same events, except where an event depends on the entries of the record:
taking entries where a result is stored counts one unit for each entry taken
([Compute Units](../runtime/parsing.md#compute-units)). An evaluation that
begins after an emission and stores its result takes the entries recorded
since it began, which are the same in both streams. The evaluations that
began before an emission and are still open are the call of $S$ at depth 1,
the path and $\rho$ (Lemma 1), and none of them stores a result (Lemma 2,
*With a diagnostic limit*): the entries that a limit forgets are taken by no
evaluation. With insertion a second event depends on the entries: the
recovered errors of a reused result whose insertions include one already on
the path count one unit each
([Compute Units](../runtime/parsing.md#compute-units)). A memo entry holds no
insertion (N), so such a result is the
current result of a growth or an attempt of an Operators Rule, and neither a
growth nor an Operators Rule expression is open at a commit (Lemma 1; the path
holds none by (T)). So the result was made after the last emission, its
errors are entries recorded since, which no limit has forgotten, and
recording its events again reads only those. The callback and the tail are no
events (U). $\square$

The callback of a stream that fails has received recoveries that the outcome
of the batch parse does not report, because a failed parse returns only its
syntax error: what the caller receives is provisional until the stream
returns ([Delivery and Finality](../runtime/streaming.md#delivery-and-finality)).
A callback that returns an error ends the stream with that error before the
element is delivered, and the errors and elements handed over before it are
the prefix above.

## Typed Streams

A generated parser with typed values has typed stream entry points:
`ParseStreamValue` and `IterateValue` in Go and `createStreamValue` in
TypeScript ([Streaming](../runtime/generated-parsers.md#streaming)). They run
the stream parse of the untyped entry points and convert each element that it
delivers by the type of the element, on its own when it is committed, as
`ParseValue` and `parseValue` convert a result; an element without a value
becomes the zero value of the Go type, or the absent value of the TypeScript
type. The conversion charges no compute units. `IterateValue` returns the
elements that `ParseStreamValue` passes to its callback, one for each call of
`Next`, and then its terminal result.

Write $T_e$ for the type of an iteration of $\rho$: its list node has type
`node[[]A]` with $A = T_e$ ([Node Types](../language/types.md#node-types)). The **types of the typed stream**
are the set that [Typed APIs](typed-apis.md#the-types-of-a-typed-parse)
defines for a typed parse, built from $T_e$ in place of the type of the start
rule. Write $\mathrm{conv}_T(v)$ for the conversion of a value $v$ by a type
$T$ that the rules (R1) to (R4) of that proof define.

### Corollary (Typed Streams)

Let a grammar compile with typed output for Go or TypeScript and with the
stream entry points, and let $\mathcal{S}$ run to its end through a typed
entry point, within the scope of the setting or stopped by the limit of
missing tokens within the rest of that scope.

1. **Elements.** The entry point delivers, in order, the typed values
   $\mathrm{conv}_{T_e}(v_1), \mathrm{conv}_{T_e}(v_2), \dots$, where
   $v_1, v_2, \dots$ are the values of the iterations of $\rho$ that match in
   $\mathcal{B}$, or, in a stream that the limit of missing tokens stops,
   that match in $\mathcal{B}$ before the insertion where the limit stops it
   (part 4 of the theorem on batch parses). Each conversion ends without an
   error and gives a value of
   the Go type and of the TypeScript type of $T_e$, which the generated code
   declares, and the typed value represents $v_i$ as Lemma 4 of
   [Typed APIs](typed-apis.md#lemma-4-conversion-keeps-a-value-of-its-type)
   says.
2. **End.** The typed stream ends as the untyped stream of the same input
   ends: parts 2, 3 and 4 of the theorem on batch parses and the theorem on
   diagnostics hold of it, with the same compute units.

*Proof.* Part 1. The [Type Soundness](type-soundness.md) theorem holds in
every parse of a grammar that compiles, so in $\mathcal{S}$, and by its
Lemma 5 each iteration of $\rho$ that matches has a well-formed value of type
$T_e$, the unit `()` when the element expression has no value; a stream that leaves
elements out of the list does not change their type. By the theorem on batch
parses, part 1, or part 4 for a stream that the limit of missing tokens
stops, these values are, in order, $v_1, v_2, \dots$, equal as
values. Lemmas 1 to 4 of [Typed APIs](typed-apis.md) are stated for every
type of the set of a typed parse and argue by the form of the type, not by the
type from which the set is built, so they hold of the types of the typed
stream. Lemma 1 gives a declared Go type and TypeScript type to $T_e$ and to
every type within it, Lemma 2 that $\mathrm{conv}_{T_e}(v_i)$ ends without an
error and has those types, and Lemma 4, with Lemma 3, that it represents
$v_i$. An element without a value is `nil`, as an optional that matched
nothing gives, which has type $T_e$ only when $T_e$ admits it, and its conversion is `nil` in Go and null in TypeScript
(Lemma 2), the zero value of the Go type of $T_e$ and the absent value of its
TypeScript type: the entry point delivers $\mathrm{conv}_{T_e}(v_i)$ in that
case too. The conversion is a function of the value and the type (R3), so
equal values give equal typed values, compared part by part.

Part 2. The conversion is no step of the parse. It runs in the callback that
receives the delivered element, reads only that element, which is final (H)
and which no later step of $\mathcal{S}$ reads (Lemma 4), changes no state of
the parse, counts no compute unit, and never fails (part 1). Within the scope
the caller's callback returns no error, and no cancellation, signal or memory
limit interrupts the conversion, which the entry point observes as it
observes them during the parse, so the callback that converts returns no
error either, and $\mathcal{S}$ takes the steps of the untyped stream of the same
input. The theorem on batch parses and the theorem on diagnostics, whose
callback and tail are no events either (U), hold of it as they hold of the
untyped stream. `IterateValue` yields the sequence that `ParseStreamValue`
passes to its callback and then the terminal result of the parse, so it
delivers the same elements and ends in the same way. $\square$

The typed stream entry points convert the elements that the stream delivers;
they do not build typed values while they parse. A generator that built them
directly would need the properties of
[Typed Direct Route](typed-direct.md#the-direct-route) for an element, whose
Lemmas 1 to 5 would then apply to it in place of the conversion of the
delivered value. The conversion observes the context and the memory limit in Go, and the
signal and the memory limit in TypeScript
([Streaming](../runtime/generated-parsers.md#streaming)); an interruption
during it is outside the scope, as one during the parse is.

## What the Proof Does Not Show

- **Insertions that a commit should drop.** Lemma 6, the theorem on memory
  and the corollary on memory under a diagnostic limit require that a commit
  drop the insertions on the path before the commit
  point (I). The implementations do not drop them yet: they keep every
  insertion of a stream on its path to the end, so what they hold grows with
  the number of insertions, up to the limit of missing tokens, against
  [Memory](../runtime/streaming.md#memory). Until they do, the three statements
  hold of their streams with insertion only apart from the insertions on the
  path.
- **Lines and columns of positions that a discard passes.** The corollary on
  lines and columns shows that a stream can give the line and column of
  every position that it reports, if it computes those of the farthest
  failure and of the recovered errors that it holds before a discard passes
  their positions. The implementations do not do that yet for the farthest
  failure: a stream that fails at a position before the input it still holds
  can report another line and column than the batch parse, with the same
  position.
- **Typed delivery as implemented.** [Typed Streams](#typed-streams) shows
  what the typed entry points deliver when they convert each element as the
  specification says. That the generated Go and TypeScript code converts the
  delivered element by the row of its type is the conformance of the
  generator.
- **Backends.** That each backend and each generated parser, including the
  push stream of a generated TypeScript parser, follows the rules cited is
  its conformance. This includes the work that one drop may do
  ([Drops of a Stream](../runtime/parsing.md#drops-of-a-stream)).
- **Exact memory counts.** Lemma 6 and the memory theorem state what a stream holds,
  not the counts of the [memory limit](../runtime/parsing.md#memory-limit),
  which depend on the backend. That the count follows the same window is the
  conformance of each backend.
