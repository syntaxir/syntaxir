# Documents

Arata Furukawa · Last revised 2026-12-19

This proof shows that a parse of a [Document](../runtime/documents.md) after
any sequence of edits returns what a parse of the current text from scratch
returns ([Reuse](../runtime/documents.md#reuse)). A Document reuses two kinds
of results: memo entries, which it keeps, shifts or drops at each edit, and the
recorded runs of repetitions, which it resumes. The proof extends the induction
of the [memoization proof](memoization.md) to both: the memo entries are sound
for the current text, and a resumed run records what evaluating its iterations
records. [Cost of a Document Parse](#cost-of-a-document-parse) then bounds what
such a parse evaluates again and the work that it does beyond its compute
units.

## Setting

A Document has a text $t_k$ after $k$ edits. Edit $k$ replaces the positions
$[a_k, b_k)$ of $t_{k-1}$ with text of length $b_k - a_k + \delta_k$, so a
position $i \ge b_k$ of $t_{k-1}$ becomes $i + \delta_k$ in $t_k$. A batch is
one edit in this sense for the text, and it clears all reuse state
([Edits](../runtime/documents.md#edits)). Keys, lookahead states, outcomes,
growths, the parses $\mathcal{R}$ and $\mathcal{M}$, soundness and the
scope and assumptions are as in the [memoization proof](memoization.md#setting),
on the text at hand. The lemmas and the theorem treat a Document without a
limit of missing tokens, whose parses insert none;
[Missing-Token Insertion](#missing-token-insertion) extends the theorem to a
Document with such a limit, which keeps no result that depends on insertions
([Missing Tokens](../runtime/documents.md#missing-tokens)).

**Slots, examined ranges and position-free evaluations** are those of
[Reuse Model](../runtime/documents.md#reuse-model). In particular, for an
evaluation at $p$ with examined range $[l, h)$, $l \le p$, and every failure
that it records is at an examined slot, so its farthest failure $f$ satisfies
$l \le f < h$ whenever it recorded one. A larger interval kept in place of
$[l, h)$ only makes the conditions below drop more entries and resume fewer
iterations, and the proofs hold for it unchanged, since they use the recorded
range only through the invariant (I2) of the memoization proof, that it
contains the range in $\mathcal{R}$. Shifting an outcome by $\delta$ adds
$\delta$ to its end, the ranges of its nodes and its farthest failure.

**Reuse state.** The proof cites the following rules of
[Reuse Model](../runtime/documents.md#reuse-model), named as the proofs below
use them.

- **(E) Edits.** The rule for *Entries under edits*: at each edit $[a, b)$
  with $\delta$, an entry with recorded range $[l, h)$ is kept if $h \le a$,
  shifted by $\delta$ with its position and range if $l \ge b$ and its call
  was position-free, and dropped otherwise; edits apply to an entry in order,
  at once or when it is next looked up, and a dropped entry is never returned
  by a lookup.
- **(F) Position-free calls.** The rule for *Position-free evaluations*: a
  Document takes the evaluation of a call to be position-free when no action,
  predicate or binding of its rule, or of a rule that the rule calls, directly
  or through other rules, reads a position, whether or not the evaluation
  reaches one, and the outcome that its entry holds has no recovered errors;
  it takes the iterations of a repetition to be position-free by the same
  rule for the element.
- **(P) Parses.** The rule for *Results that are stored*: entries are stored
  under the conditions of $\mathcal{M}$, what (D) keeps never reaches a later
  parse, and a parse that does not complete drops the memo entries and the
  runs and publishes no partial table.
- **(R) Runs.** The rules for *Runs*: what a run record holds, when a run is
  *recorded*, and the two ways of *resuming* one, **whole** and **across one
  edit**, the second with the iterations before the edit, new iterations, and
  the iterations from a recorded iteration $j$ on, starting at $r_j + \delta$
  where $r_j$ is the recorded start of iteration $j$. A record belongs to one
  repetition: a rule and its value-free twin count as two rules, so a
  repetition of the body of a rule and the same repetition of the body of its
  twin keep records of their own, and the record of a projected repetition
  holds the values that the repetition builds, those of the projected capture.

## Lemma 1 (Locality)

Let an evaluation in $\mathcal{R}$ of an expression at $p$ on a text $t$, in a
state that reads no growth open at its start, have the outcome $\omega$ and
the examined range $[l, h)$. Let $t'$ be a text and $\delta$ an offset such
that slot $i + \delta$ of $t'$ holds what slot $i$ of $t$ holds for every
$i \in [l, h)$, and let either $\delta = 0$ or the evaluation be
position-free. When $\omega$ has recovered errors, let also $\delta = 0$ and
$t'$ agree with $t$ on $[0, h)$. Then the evaluation of the same expression at
$p + \delta$ on $t'$, in the same variables, captures, level and lookahead
state, has the outcome $\omega$ shifted by $\delta$ and the examined range
$[l + \delta, h + \delta)$.

*Proof.* By induction on the steps of the evaluation on $t$, matched one to
one with those on $t'$. Each step that reads the input examines a slot $i$ in
$[l, h)$, and reads at $i + \delta$ on $t'$ the same character, the same end
of the text, or the same absence of a preceding character, so it decides the
same way and moves the position by the same amount. The other steps depend on
the input only through earlier steps, and on positions only in these ways:

- as the ends and ranges that the outcome holds, which shift with the
  evaluation;
- as positions that actions and predicates read, which a position-free
  evaluation does not have, and which are equal when $\delta = 0$;
- as the lines and columns of recovered errors, which depend on the text before
  the error. An error is at a recorded failure, before $h$, and $t'$ agrees
  with $t$ on $[0, h)$ when there are such errors.

Calls within the evaluation have their keys shifted by $\delta$ and, by the
induction hypothesis, their outcomes shifted by $\delta$. By
[Lemma 1 of the memoization proof](memoization.md#lemma-1-context) the
calls depend on nothing else. $\square$

The condition on $[0, h)$ is needed. Let $t$ be the four characters `x`, a
line feed, `a` and `b`. Replacing the line feed, $[1, 2)$, with `y` leaves the
slots $[2, 4)$ in place, but an error recovered at position $3$ moves from
line 2, column 2, to line 1, column 4.

## Lemma 2 (Carried Entries)

Let every entry be sound for $t_{k-1}$. After edit $k$ applied by (E), every
entry that remains is sound for $t_k$.

*Proof.* Let an entry have key position $p$, outcome $\omega$ and recorded
range $[l', h')$, which by soundness contains the range $[l, h)$ of the call
in $\mathcal{R}$ on $t_{k-1}$. Let edit $k$ be $[a, b)$ with $\delta$.

- If $h' \le a$, then $h \le a$, and every position before $a$ holds in $t_k$
  what it holds in $t_{k-1}$: the characters before $a$ are unchanged, and
  slot $n_{k-1}$ is not in $[0, h)$, since $h \le a \le n_{k-1}$. By Lemma 1
  with $\delta = 0$, which allows recovered errors here, the entry is sound
  for $t_k$.
- If $l' \ge b$ and the Document takes the call to be position-free (F),
  then $l \ge b$, and slot $i$ of $t_{k-1}$ is slot $i + \delta$ of $t_k$ for
  every $i \ge b$, the end of the text included. The evaluation of the call
  in $\mathcal{R}$ is position-free as Lemma 1 asks. No action, predicate or
  binding of its rule or of a rule that the rule calls reads a position, so
  no step of the evaluation in $\mathcal{R}$ does, whichever calls within it
  the parse that stored the entry evaluated and whichever it answered from
  entries: the condition is one of the grammar and not of what that parse
  evaluated. The outcome of the entry is the outcome in $\mathcal{R}$, by
  soundness, or in lookahead state $1$ one with as many recovered errors
  ([Lemma 1 of the memoization proof](memoization.md#lemma-1-context)), so
  the outcome in $\mathcal{R}$ has no recovered errors. By Lemma 1 the
  shifted entry is sound for $t_k$ at $p + \delta$, and its shifted range
  contains the shifted range of the call.
- Otherwise (E) drops the entry.

Applying the edits when an entry is looked up applies the same rule in the
same order, so it gives the same entry. $\square$

Soundness also asks of the present set of an entry that each growth identity
in it is in the present set of a call of the key that reads no
growth open at its start, a **witness** (an evaluation without a memo, whether or
not $\mathcal{R}$ reaches it), which
[Lemma 3 of the memoization proof](memoization.md#lemma-3-answering-from-a-sound-entry)
uses through the steps of the witnesses: a witness makes at its position no
call whose identity is in its present set, since that call would be answered
with the current result of a growth open at its start. The edits that keep
an entry keep its witnesses. Let a growth identity of the present set have, on
$t_{k-1}$, a witness $w$: an evaluation without a memo of a call of the key
at $p$, in some context that holds a growth of that identity, that reads no
growth open at its start, whether or not $\mathcal{R}$ makes the call there. Its examined range is the range of the call that
Lemma 1 of the memoization proof gives for the key, which the recorded range
contains, so both cases above apply to $w$ as they apply to the entry. Let
$w'$ be the evaluation of the same call on $t_k$, at $p + \delta$ with
$\delta = 0$ in the first case, in a context that holds the growths of the context of $w$ at
$p + \delta$ in place of $p$, the same identities shifted by $\delta$. Lemma 1 matches the steps of $w$ one to one with
those of the evaluation of the call on $t_k$ outside every growth, calls
included, at the positions shifted by $\delta$, and $w'$ takes those steps as
long as none of its calls is answered with the current result of a growth
open at its start. Such a call would be a call at $p + \delta$ of an identity
of the context, and the step of $w$ matched with it a call at $p$ of the identity
that it shifts, which $w$ does not make. So $w'$ reads no growth open at its start,
and it is a witness of the identity on $t_k$. A present set that is the union
of the present sets of calls evaluated on several earlier texts ((S) of the
memoization proof) has a witness for each of its identities on the text on
which that call was evaluated, and by induction on the edits since, on $t_k$.

## Lemma 3 (Resumed Runs)

In a parse of $t_k$, let a repetition at $p$ resume a record, and let every
evaluation that completed before it in this parse satisfy the invariant
(I1) to (I3) of the
[memoization theorem](memoization.md#theorem-memoization-never-changes-the-result).
Let the record have been stored in this parse, or in an earlier parse whose
completed evaluations satisfied the invariant on its text. Then the repetition
ends where it ends in $\mathcal{R}$, with the same value, and records into the
enclosing evaluation the outcome that the iterations record in $\mathcal{R}$
and a range that contains theirs.

*Proof.* When the record was stored, its iterations were evaluations of
$\mathcal{M}$ that completed and recovered no error, and by (R) none of them
read a current result, directly or through an entry. By (I1) and (I2) of the
parse that stored it, each recorded outcome is the outcome in $\mathcal{R}$ on
that text, each recorded range contains the range in $\mathcal{R}$, and the
evaluation in $\mathcal{R}$ reads no current result either, since a call that
$\mathcal{M}$ answered from an entry is in $\mathcal{R}$ the evaluation that
stored it. By Lemma 4 below, each reused iteration reads no growth open at its
start in $\mathcal{R}$ when the run resumes. The element reads
no variable and no capture from outside, its cut decides only between its own
alternatives and whether the repetition fails, and its level does not change
within the repetition, so by Lemma 1 of the memoization proof its outcome
$G(r)$ in $\mathcal{R}$ is a function of its start $r$ and the text.

So each recorded outcome is $G(r_i)$ on the text on which it was recorded.
Let the recorded iterations start at $r_0 < r_1 < \dots < r_m$, each ending
where the next starts.

- *Whole.* The text is the one the record was stored on, so the recorded
  outcomes are $G(r_i)$ on $t_k$. The run reuses all of them in order, each
  starting where the one before ended, as $\mathcal{R}$ evaluates them.
- *Across one edit.* The run is made of four parts.
  1. *Iterations before the edit.* The recorded iterations from the first on
     whose range ends at or before $a$. By Lemma 1 with $\delta = 0$, each has
     on $t_k$ its recorded outcome, and it starts where the one before ended.
     $\delta$ does not enter: these iterations are not moved.
  2. *New iterations.* Evaluations of $\mathcal{M}$, which satisfy (I1) and
     (I2) because they complete before the repetition does. There may be none,
     as after a deletion that ends where an iteration began.
  3. *Iterations after the edit.* When the current position is
     $r_j + \delta$ and every recorded iteration from $j$ on examined only
     slots at or after $b$, the run reuses iterations $j, j + 1, \dots$
     shifted by $\delta$. By Lemma 1, with $\delta = 0$ or position-free
     iterations, each is $G$ at its shifted start on $t_k$, and each starts
     where the one before ended. A record that the edit moved as a whole is
     the case $j = 0$ with no iterations in the first part.
  4. *The end.* After the reused iterations the run goes on as a repetition
     does. It stops after an iteration that consumed nothing or at its upper
     bound, counting the iterations of all parts, or evaluates the next
     iteration, as $\mathcal{R}$ does at that position.

In each case the run visits the iterations that $\mathcal{R}$ visits, in the
same order and with the same outcomes. The values are those that the
repetition builds: by (R) the record is one of the same repetition, in the
body of the rule or in that of its twin as the resuming one is, and with the
same projection, so a repetition that builds values resumes no record of the
twin, which holds none, and a projected repetition resumes a record of its
projected values. An iteration that fails is not
recorded, so the iteration that ends the repetition in $\mathcal{R}$ is
evaluated in either case. A reused iteration records its farthest failure,
expected items and range into the enclosing evaluation as evaluating it does,
and the operation $\cdot$ and the hull of
[Skip Runs](skip-runs.md#setting) are associative, so the run leaves the
enclosing evaluation with the same record. $\square$

## Lemma 4 (Recorded Iterations Read No Open Growth)

Let an iteration $I$ of a record that (R) allows to be reused be evaluated in
$\mathcal{R}$ at its start $r$ when the run resumes. Then it reads no growth
open at its start.

*Proof.* Call $A$ the evaluation of $I$ in $\mathcal{R}$ on the text on which
it was recorded, which reads no current result at all, as the proof of Lemma 3
shows, and $B$ its evaluation when the run resumes. Every slot that $A$
examines lies in the recorded range of $I$, where the two texts agree, shifted
for an iteration after the edit, as in the cases of Lemma 3. Two segments of
evaluation that start with the same expression at corresponding positions in
the same state therefore take the same steps, examining corresponding slots,
until one of them is answered with a current result.

Suppose that $B$ reads a growth open at its start. As in
[Lemma 2 of the memoization proof](memoization.md#lemma-2-reading-an-open-growth),
that growth is at $r$. Let $G_1, \dots, G_m$ be the growths open at $r$ when
$I$ starts, of leaders $L_1, \dots, L_m$, in the order in which they started.

1. Compare $B$ with $A$ from their start. $A$ is never answered with a current
   result, so the first difference is a call $x$ of $B$ that is. A growth that
   started within $I$ before $x$ started in $A$ too, where reading it would be
   a difference in $A$, so $x$ reads some $G_j$, and is a call of $L_j$ at
   $r$. In $A$, the corresponding call of $L_j$ at $r$ finds no growth of
   $L_j$ open, so $A$ grows $L_j$ there, and its first step evaluates the body
   of $L_j$ at $r$ with a failing seed.
2. In $B$, $I$ and $x$ lie within the current step of $G_j$, which evaluated
   the body of $L_j$ at $r$ and reached $x$ through calls that consume no
   input. Compare that segment of $B$ with the first step of $L_j$ in $A$. The
   variables do not enter, since no rule that $I$ calls reads variables. If $B$
   is not answered with a current result before $x$, then $A$ reaches the
   corresponding call of $L_j$ at $r$ while it grows $L_j$ there, and reads
   its current result, which $A$ never does. Otherwise let $z$ be the first
   call of the segment of $B$ that is. It cannot read a growth that started
   within the segment, nor $G_j$, because $A$ would read the corresponding
   growth, which is open in $A$ too. So $z$ reads some $G_i$ with $i < j$, and
   in $A$ the corresponding call of $L_i$ at $r$ grows $L_i$.
3. Repeat step 2 with $i$ and $z$ in place of $j$ and $x$. The index decreases
   each time, and no growth at $r$ started before $G_1$, so the repetition
   ends in the contradiction of step 2.

So $B$ reads no growth open at its start. $\square$

The argument uses the recording condition of (R) for the growths that start
and end within the run: a run that grew a leader within its first iteration
and read that leader's current result is not recorded, and that is the case
that reusing it at the position of an open growth would get wrong. The
condition is needed. In the grammar

```sxir
rule main = r "!" / m "?"
rule m = m "m" / l
rule l = l "l" / m "k" / r
rule r = x*
rule x = l "c" / "c"
```

on the text `clc?`, `main` first evaluates `r` at 0 outside any growth, and
its first iteration grows a leader of the cycle of `m`, `l`, `r` and `x` at 0
and reads the current result of that growth. `main` then evaluates `m` at 0,
which reaches `r` at 0 again within a growth at 0 that is open, so the first
iteration reads the current result of that growth instead. Resuming the run
recorded the first time there returns a syntax error at line 1, column 4,
where $\mathcal{R}$ matches the whole text. A Document may record only runs
of at least a minimum number of iterations, so this short example shows the
mismatch only where that minimum is 1.

## Theorem (Document Parses Equal Fresh Parses)

*A parse of a Document after any sequence of edits, batches, parses,
interrupted parses and aborted parses returns the value, the recovered errors
and the syntax error that a parse of its current text from scratch returns,
when no limit stops it.*

*Proof.* By induction on the parses of the Document. Every entry and record
that a parse can use was left by earlier completed parses, with the edits since
applied, or stored earlier in the same parse: a batch, an interrupted parse
and an aborted parse clear them by (P). By the induction hypothesis, every
completed parse satisfied the invariant of the
[memoization theorem](memoization.md#theorem-memoization-never-changes-the-result),
so the entries it left were sound for its text, and by Lemma 2, applied to each
edit in turn, including consecutive edits with no parse between them, the
entries are sound for the current text when the parse starts.

The parse then follows the induction of the memoization theorem, with one more
kind of evaluation: a repetition that resumes a record, and so skips the
evaluation of the iterations that it reuses. By Lemma 3, whose assumptions are
the induction hypothesis, it satisfies (I1) and (I2), and it stores no entry.
So the invariant holds for every evaluation of the parse, and the parse
returns what $\mathcal{R}$ returns on the current text. A parse from scratch is
a memoized parse from an empty table, so it returns the same.

An evaluation of an Operators Rule expression whose levels take a carry or a
recorded failure is one more case of the same induction, that of the [Operator
Carries theorem](operator-carries.md#theorem-carries-keep-the-outcome). That
case asks of the evaluations nested in the expression only (I1) and (I2),
which they satisfy here by the cases above, however the calls among them are
answered, and nothing of what the memo holds. A carry belongs to one
evaluation of an Operators Rule expression and never passes into or out of a
call, and a Document keeps none after a parse. $\square$

The statistics of a parse, the identity of nodes and whether nodes returned
earlier are moved in place are not part of the outcome
([Parsing](../runtime/documents.md#parsing)).

## Missing-Token Insertion

With a positive limit of missing tokens, every parse of a Document inserts
tokens as a parse of its text from scratch with that limit does
([Missing Tokens](../runtime/documents.md#missing-tokens)). The theorem
extends to such a Document, by the theorem of the
[memoization proof](memoization.md) for a parse with insertion: a memoized
parse that answers no call of a rule that inserts, starting from a table of
sound entries of rules that do not insert, has the outcome of $\mathcal{R}$,
with the same insertions and the same attempts charged to the budget, or the
same `MissingTokenLimitError`. Its invariant is (I1) to (I3), with the
insertion path, the activation and the label in the state and the events that
an evaluation appends in its outcome; the count of attempts is not part of the
state, and the two parses take the same attempts in the same order (*The
budget*, in the proof of that theorem). A rule
**inserts** when its body holds a `#missing` literal or calls, anywhere in
it, a rule that inserts. The evaluation of a call of a rule that does not
insert makes no step at a `#missing` literal
([Rules That Do Not Insert](memoization.md#rules-that-do-not-insert)), so it neither reads nor changes
the insertion path and charges no attempt, and its outcome is the function of
its key and lookahead state of
[Lemma 1 of the memoization proof](memoization.md#lemma-1-context).

Two rules of the specification bring a Document under that theorem.

**Entries.** A parse with insertion memoizes no rule that contains
`#missing`, directly or through the rules it calls
([Missing Tokens](../runtime/documents.md#missing-tokens)), and every parse of
the Document has the limit, so every entry that answers a call is one of a
rule that does not insert. Lemma 1 and Lemma 2 hold of the calls of such rules as
stated, since their evaluations are those of a parse without insertion. So
the entries that answer calls are sound for the current text when a parse
starts, and none of them holds an insertion.

**Runs.** In a parse with insertion a run is recorded only if no iteration
reached a `#missing` literal outside a lookahead or restored an insertion
(R). Let a repetition resume such a record, under the assumptions of Lemma 3
with the invariant of the parse with insertion. When the record was stored,
each of its iterations was an evaluation of $\mathcal{M}$ whose steps
included no `#missing` literal outside a lookahead and no installing of the
insertions of a seed or of an attempt. Its evaluation in $\mathcal{R}$ on
that text makes none either. A call that $\mathcal{M}$ answered from an
entry is one of a rule that does not insert, whose evaluation makes no such
step. A round or a level of an Operators Rule that took a carry stands for an
evaluation that repeats, from the same state, one that an earlier round of
the same evaluation of the expression made ([Operator
Carries](operator-carries.md#setting)), and that evaluation lies in a call
within the same iteration, since an Operators Rule expression is the whole
body of its rule; so it reached no such literal either. A `#missing` literal
inside a lookahead inserts nothing and reads no insertion state
([`#missing`](../language/pragmas.md#missing)). So the evaluation of each
recorded iteration in $\mathcal{R}$ reads and changes no insertion state, and
Lemma 1 holds of it as of an evaluation without insertion: on the text of the
resuming parse it takes the corresponding steps, none of them an insertion.
The proof of Lemma 3 then gives the run the outcomes that the iterations have
in $\mathcal{R}$, and neither the run nor those iterations append an
insertion or charge an attempt, on whatever insertion path the repetition
resumes. So a resumed run satisfies the invariant of the parse with insertion.

## Theorem (Document Parses With Insertion)

*A parse of a Document with a positive limit of missing tokens, after any
sequence of edits, batches, parses, interrupted parses and aborted parses,
returns the value, the recovered errors and the syntax error, with the same
insertions, that a parse of its current text from scratch with that limit
returns, or the same `MissingTokenLimitError`, when no other limit stops it.*

*Proof.* By the induction of the theorem above over the parses of the
Document. A parse that exhausts the limit clears the memo and the runs as an
interruption does ([Missing Tokens](../runtime/documents.md#missing-tokens)),
so by (P) every entry and record that a parse can use was left by a completed
parse or stored earlier in the same parse. By *Entries* the table at the
start of a parse holds sound entries of rules that do not insert, and each
parse has the whole limit, so it starts with no attempt charged, as the parse
from scratch does. The resumed runs are one more case, which satisfy the invariant of
the memoization induction by *Runs*. Take the reference $\mathcal{R}$ with no limit.
The induction of the memoization theorem for a parse with insertion, with the
Operators Rule case of [Carries Keep the Outcome](operator-carries.md#theorem-carries-keep-the-outcome),
gives the outcome of $\mathcal{R}$ on the current text, with the same insertions, for
the Document parse and for the parse from scratch, which keeps the carries of the
Operators Rules as the implementation runs it. Both parses keep carries, so by
[Lemma 7](operator-carries.md#lemma-7-carried-parses-pair-their-attempts) they take the
same attempts in the same order. So the budget of missing tokens stops both at the
same attempt or neither, and when it stops them, both return the same
`MissingTokenLimitError`. The limit is that of the carrying parse, as
[Expressions That Repeat Cost](../runtime/parsing.md#expressions-that-repeat-cost)
defines it. $\square$

## Cost of a Document Parse

[Bound of a Document Parse](../runtime/documents.md#bound-of-a-document-parse)
states three bounds on a parse $P$ of a Document: its units $U$ are at most the
units $U_0$ of a parse of its text from scratch (item 1), its work is at most
$c \cdot (U_0 + J)$ (item 2), and its work is at most
$c \cdot (U + M + R + D + J)$ (item 3), where $J$, $M$, $R$ and $D$ are the
copied text, the moved size, the reused recorded iterations and the published
recovered errors defined there. That section marks items 2 and 3 as not
implemented and lists the work by which the implementation exceeds them, and it
marks item 1 as argued, not proved. The lemmas below prove what the
specification and the implementation of the engine support today:

- which calls $P$ evaluates again, in terms of the edits and the examined
  ranges of the entries that earlier parses left (Lemma 5);
- item 3, with the work that the specification lists as exceeding it kept as
  separate terms, which are zero where it does not apply (Lemma 6);
- the bound $D \le c \cdot U_0$ for every outcome but a success with
  missing-token insertion (Lemma 7);
- item 2 given item 1 and the bounds on $M$ and $R$ that item 3 sets as
  targets (Corollary).

[Open Parts](#open-parts) lists what remains: item 1, the bounds on $M$ and $R$,
and the terms of Lemma 6 that grow with what the Document retains.

## Setting of the Cost

$P$ is a parse of a Document of the engine, on any of its three backends, of
its current text $t$ of length $n$, with $\hat{n} = n + 1$. Its **events** and
**units** are those of [Compute Units](../runtime/parsing.md#compute-units); $U$
is its total, the units that it counts from the start of `Parse` to its outcome
or interruption, and $U_0$ is the total of an ordinary parse of $t$ from
scratch, neither a Document nor a stream parse, as in
[Bound of a Document Parse](../runtime/documents.md#bound-of-a-document-parse).
A **unit of work** is a step of
[Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse) or a
step that the parse makes for an event. The **work** of $P$ is its units
together with the units of work of that section that it does, as
[Bound of a Document Parse](../runtime/documents.md#bound-of-a-document-parse)
defines it. A **constant** depends only on the grammar and the backend.

The proofs rest on these assumptions, each a rule of the specification that the
lemmas take as given for the backend:

- **(W1) Work per event.** Apart from the work of a Document, every piece of
  work of a parse is at most a constant for each event, as the list that begins
  "Every other piece of work" in
  [Compute Units](../runtime/parsing.md#compute-units) states. In particular a
  rule body is evaluated only after a call or a step of a growth, each of which
  is an event of one unit. An evaluation of a body that is not an Operators
  Rule expression evaluates at most a constant number of expressions outside
  the iterations of its repetitions. An evaluation of an Operators Rule
  expression is a loop of its own: each head and each round of its levels
  evaluates the `skip` and each line of the rule at most once, a constant
  number of expressions outside the iterations of their repetitions, and a
  round that takes a carry evaluates none. The lookups and records of skip
  runs, run sites and scan sites are among the work of that list, so the
  walks that take a record number at most a constant for each event.
- **(W2) Document work.** The work of a Document does at most what each bound
  of [Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)
  allows, for the operation that the bound names.
- **(W3) Copied text.** The work of making texts constant is $J$
  ([Cost](../runtime/parsing.md#cost)).

(W1) and (W2) are the specification's; that the engine meets them is its
conformance: it applies the pending edits of an entry and refuses an entry
that lags, walks, indexes and probes the chains of the memo, moves reused
values and resumes recorded runs, keeps the edit log, drops it at 65,536
edits and clears the reuse state of a parse that does not complete. The
proofs below cite the rules, not the code.

## Lemma 5 (Calls Evaluated Again)

Let $P$ be a parse of the Document, and let $\varepsilon$ be an entry of its
memo at its start, with the key position $p$ and the recorded range $[l, h)$ on
the text of the parse $P'$ that stored it or last found it. Let
$e_1, \dots, e_k$ be the edits since $P'$, edit $e_i$ replacing $[a_i, b_i)$ and
changing the length by $\delta_i$, with no batch, no `ResetHistory`, no drop of
the log and no parse that did not complete among them, and let $P$ not drop
what the Document retains for its memory limit
([Parsing](../runtime/documents.md#parsing)). Let $P$ make, outside every
context of growths, a call whose key is that of $\varepsilon$ with $p$ moved by
the edits, in a lookahead state that $\varepsilon$ answers. Then $P$ answers the
call from $\varepsilon$, or from an entry that a store of $P$ put in its place,
unless one of the following holds:

1. **An edit reaches it.** For some $i$, with $[l_i, h_i)$ the range of
   $\varepsilon$ moved by $e_1, \dots, e_{i-1}$: $h_i > a_i$, and either
   $l_i < b_i$ or the evaluation of $\varepsilon$ was not position-free ((F): an
   action, a predicate or a binding of its rule, or of a rule that the rule
   calls, directly or through other rules, reads a position, whether or not the
   evaluation reached it, or its outcome has recovered errors).
2. **It lags.** $k > 128$.
3. **A transient rule misses it.** Its rule is one that only a Document
   memoizes, and the call differs from $\varepsilon$ in the assignment that
   bound a string variable of its key, or the lookup passes 32 entries of the
   chain that do not lag before it reaches $\varepsilon$
   ([Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)).

So the calls that $P$ evaluates are the calls whose key no earlier completed
parse since the last drop of the memo stored, the calls made in contexts of
growths that no entry answers there, and the calls whose entries fall under
1, 2 or 3. A call that the memo answers counts one unit and its key if an
ordinary parse memoizes its rule, and an evaluated call counts the events of
its evaluation ([Reuse](../runtime/documents.md#reuse)).

*Proof.* By (E) and Lemma 2, $\varepsilon$ is kept through edit $e_i$ exactly
when $h_i \le a_i$, or $l_i \ge b_i$ and its evaluation was position-free, and
it is then sound for the text after $e_i$; otherwise it is dropped, and a
dropped entry stays only where no lookup returns it (*Entries under edits* in
[Reuse Model](../runtime/documents.md#reuse-model)). An evaluation is
position-free only if no action, predicate or binding of its rule or of a rule
that the rule calls reads a position and its outcome has no recovered errors
((F), [Reuse Model](../runtime/documents.md#reuse-model)), and the recovered errors
of an outcome include those of the calls within it, since the entry of a call
takes every error recorded since its evaluation began
([Compute Units](../runtime/parsing.md#compute-units)). No entry at the start of
$P$ holds the growing result of a left recursion: such a result lives only while
its growth lasts, within one parse, and a parse that does not complete drops the
whole memo ([Reuse](../runtime/documents.md#reuse), *Results that are stored* in
[Reuse Model](../runtime/documents.md#reuse-model)); the engine's refusal of a
growing entry when it applies edits (`AdvanceEntry`) is a guard that a lookup of
$P$ does not reach. Edits apply to an entry in order, at once or when a lookup
finds it, with the same result. By the rule on lag in
[Reuse](../runtime/documents.md#reuse), a lookup treats an entry as absent
exactly when it lags behind by more than 128 edits, counted from the parse that
stored it or last found it, which is case 2. The log is dropped only at the edit
that finds 65,536 edits in it, and the memo only at a batch, `ResetHistory`, a
parse that does not complete or the memory limit
([Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse),
[Reuse Model](../runtime/documents.md#reuse-model)), which the statement
excludes. By [Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)
one entry of each key of a rule that an ordinary parse memoizes answers a call,
and a store never narrows the calls that the entry of its key answers, so where
a store of $P$ replaced $\varepsilon$ before the call, the entry that replaced
it answers the call. A lookup of such a rule finds the entry of its key in the
chain of its position, through the index once the chain holds more than 32
entries that do not lag; a lookup of a transient rule compares at most 32 such
entries and its string variables by the assignments that bound them
([Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)),
which is case 3. Outside every context of growths a lookup does not look at the
leaders that an entry records, so these are all the ways in which the call can
miss $\varepsilon$. The units are those of
[Reuse](../runtime/documents.md#reuse). $\square$

For one edit $[a, b)$ by $\delta$ after $P'$, case 1 reads: $P$ evaluates again
the calls whose entries have $h > a$ and $l < b$, and the calls whose entries
have $h > a$ and whose rules, or rules that they call, read a position, or
whose outcomes have recovered errors, whatever $\delta$ is. Where $a < b$, the first are the calls whose ranges meet
$[a, b)$, those at positions strictly inside it with an empty range among them.
For an insertion ($a = b$) they are the calls whose ranges hold slot $a$ and a
slot before it; a call at $a$ with the empty range $[a, a)$ has $h = a$ and is
kept. The range of an evaluation contains the ranges of the calls within it, and
an evaluation is position-free only if they are, since the rules that a call
within it can reach are rules that its rule calls and its recovered errors
include theirs, so the entry of every call that
reaches one of these is dropped too. This is the list of item 3 of the bound,
which the lemma makes exact for the entries that earlier parses left. It bounds
which calls are evaluated again, not how many: an entry whose range covers the
edit, such as that of the start rule, is always evaluated again, and the units
of that evaluation depend on the calls within it that kept entries answer.

Results kept in a context of growths never reach a later parse
([Reuse Model](../runtime/documents.md#reuse-model)), so a call in a context
of growths is answered only by an entry stored outside every context that
records every leader of the context, or by a result that $P$ itself keeps
there ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)).

## Lemma 6 (Work Beyond the Units)

Let $P$ be a parse of a Document of the engine, in either position unit, with
or without the recording of expectations and with or without missing-token
insertion, made by `Parse` without change notifications, that completes, ends
in a syntax error or a run-time error of an action, or is interrupted, its work
counted up to its outcome or interruption. The capture of a `Snapshot` and the
comparison of change notifications lie outside the bounds
([Bound of a Document Parse](../runtime/documents.md#bound-of-a-document-parse)).
Let $X_{\text{chain}}$ be the work of removing the lagging entries that its
lookups and stores meet, of building and probing the indexes of chains and of
the walks of its stores beyond the first 32 entries of a chain; $X_{\text{move}}$
the units of its moves beyond two for each distinct node that they visit or copy
and for each child and field of it; $X_{\text{search}}$ the steps of the searches
in the recorded runs of the previous parse for the iteration at which a run
resumes after the edit; and $X_{\text{slots}}$ the work of growing the slots of
its memo table. Then the work of $P$ is at most

$$c \cdot (U + M + R + D + J) + X_{\text{chain}} + X_{\text{move}} + X_{\text{search}} + X_{\text{slots}}$$

for a constant $c$. The four terms are the work that the list after "Until the
bounds are implemented" in
[Bound of a Document Parse](../runtime/documents.md#bound-of-a-document-parse)
names, apart from the generated TypeScript runtime, which the lemma does not
cover; each is zero where its work does not arise.

*Proof.* Let $A$ be the number of calls of $P$ and of the steps of its growths,
and $I$ the number of iterations of loops, defined next, that $P$ evaluates, as opposed to
the recorded iterations that it reuses. Each call and each step is an event of
one unit, so $A \le U$.

*Iterations.* A **loop** is a repetition or an evaluation of an Operators
Rule expression. The **iterations** of the second are the heads and the
rounds of its levels, as the claim *Operators Rules* of [Lemma 4 of the
linear cost proof](linear-cost.md#lemma-4-scanned-cost) defines them: a head
evaluates the `skip`, the prefix parts and the operand lines where a level
starts, and a round evaluates the `skip` and the infix and postfix parts
where a level stands, or takes the carried outcome, and applies the part that
it selects. The **depth** of a loop is the number of loops of the body of its
rule that contain it, itself included, at most a constant $d$ of the grammar:
an Operators Rule expression is the whole body of its rule and has depth 1,
and a repetition in one of its lines has depth at least 2. By (W1) an
evaluation of a body outside its loops, or one iteration of a loop of depth
$j$ outside the iterations of the loops within it, evaluates at most a
constant $b$ of expressions, so it enters at most $b$ loops of depth 1, or of
depth $j + 1$. Let $E_j$ be the entries of loops of depth $j$ in $P$ and $I_j$
their evaluated iterations, and let $I_0 = A$, which bounds the evaluations of
bodies, each following a call or a step. Then $E_j \le b \cdot I_{j-1}$.

A **counted step** is a step of the evaluation of a body, outside the calls
within it, that is one of: a terminal that advances over input, which counts
at least one unit; a call, which counts one; a recorded iteration of a
resumed run, which is one of the $R$ reused iterations; or a walk of a run
site, a skip run or a scan site that takes a record. It counts whether or not
the evaluation that holds it is abandoned later. Let $T$ be the number of the
walks that take a record; by (W1), $T \le c \cdot U$. Within the evaluation
of a body outside an Operators Rule expression, and within the evaluation of
a line of an Operators Rule by a head or a round, the position moves forward
only by a counted step. Within one body evaluation the loops that contain a
step are nested, one of each depth at most, and the step lies in at most one
iteration of each. Let $N_j$ be the number of counted steps that lie in an
iteration of a loop of depth $j$, so that
$\sum_j N_j \le d \cdot (U + R + T)$.

*Repetitions.* Each evaluated iteration of a repetition but the last advances
the position, so it holds a counted step: an Operators Rule expression is a
whole body, so the application of a carried operator part lies in a call
within the iteration, which is a counted step. Charge the iteration to its
first counted step. A step is charged by at most one iteration of each
repetition that contains it, so the iterations of the repetitions of depth
$j$ are at most $N_j$ plus one last iteration for each entry.

*Operators Rule expressions.* Let $\varepsilon$ be an evaluation of an
Operators Rule expression, and take its levels, its tries and their
positions, the closing tries and its activations from the claim *Operators
Rules* cited above. Its claim *Activations of the operators that do not
succeed* shows that if $s$ of the activations of $\varepsilon$ succeed,
$\varepsilon$ makes at most $12 + 39s$ tries and has at most $13 + 39s$
levels. Each level has one head, and each of its rounds other than the last
is a try, so the heads and rounds of $\varepsilon$ are at most twice its
levels plus its tries, at most $38 + 117s$. It remains to bound $s$ by the
number $N_\varepsilon$ of the counted steps in the evaluations of lines by
the heads and rounds of $\varepsilon$, which are the counted steps in its
iterations.

Call the carry that a round leaves when it computes a settled outcome an
**instance**; a round **uses** an instance when it computes it or takes it,
and an instance is **consuming** when its `skip` and its selected part
together end after its position. By
[Expressions That Repeat Cost](../runtime/parsing.md#expressions-that-repeat-cost)
the carry of $\varepsilon$ changes only in these ways: a round that computes
replaces it; a backtrack clears it; a level that saved it before the right
operand of an infix part restores it when that right operand fails; and a
call within a line restores at its return the carry that it saved, so the
call leaves the carry as it was. A round takes an instance only at the
position of the instance. A round that uses a consuming instance and applies
its part leaves its level, or starts its right operand, after that position.

(a) *The carries within a try.* Let $c_0$ be the carry when a try $\tau$
starts, after its round took it if its round takes a carry. Every instance
that a round within $\tau$ takes is $c_0$ or one that a round within $\tau$
computed, and if the round of $\tau$ computed its settled outcome, none is
$c_0$. By induction on the changes of the carry within $\tau$: a restore
within $\tau$ brings back a carry that a round within $\tau$ saved, which was
the carry within $\tau$ at that time, and once the round of $\tau$ has
replaced $c_0$ no later carry is $c_0$.

(b) *No try in a right operand uses the instance of its try.* Let $\tau_a$ and
$\tau_b$ be tries of rounds at $q$ that use one instance $c$. Then $\tau_b$
does not lie in the right operand of $\tau_a$. If it did, by *Tries at one
position* of the cited proof $\tau_a$ would be the try of an infix part whose
round consumed no input, so $c$ is not consuming, and $\tau_b$, the try of a
round and not of a head, would be the try of a round at $q$ that consumes
input, so $c$ is consuming.

(c) *One try that is not closing.* Of the tries of the rounds that use one
instance $c$, at $q$, at most one is not closing, and no round takes $c$
after it. Let $\tau$ be such a try that is not closing, of a level $L$. If
$\tau$ applies its part, $L$ stands after $q$, since an infix part applied
without consuming input ends its level with success and makes its try
closing; $L$ then makes its next round after $q$, which computes, and
replaces the carry, or takes a carry at another position than $q$. If $\tau$
does not apply its part, its right operand failed, and $L$ fails, since
otherwise $L$ ends with success and $\tau$ is closing. Then $\varepsilon$
ends, or $L$ is the right operand of a try $\rho$. If $\rho$ is the try of
an infix part, its level restores the carry that it saved, the one that the
round of $\rho$ used; that carry is not $c$, by (b). If $\rho$ is the try of
a prefix part, its head backtracks to where the part started, before the
start of $L$ and so before $q$, which clears the carry. In each case there is a moment $m$ after $\tau$, in a step of $L$
or of the level of $\rho$, at which the carry is not $c$. Suppose that a
round takes $c$ after $m$. Then a restore after $m$ brings $c$ back, and the
first to do so restores a carry that a round $r$ saved before $m$: $r$ used
$c$ at $q$, it is a try, and its right operand is being evaluated at $m$. So
$L$ or the level of $\rho$ is that right operand or a level inside it, and
$\tau$ lies in the right operand of the try of $r$, against (b). So no round
takes $c$ after $\tau$, and every try of a round that uses $c$ other than
$\tau$ comes before $\tau$ and is closing, or two of them would each come
before the other.

Let $\tau$ be the outer try of an activation that succeeds, so that $\tau$
consumes input and is not closing. Charge it to a counted step as follows.

1. An evaluation of a line in $\tau$, by a head or a round of a level within
   $\tau$ or by $\tau$ itself, holds a counted step. Charge $\tau$ to the
   first such step in the order of the parse.
2. No such evaluation holds a counted step. Then no evaluation of a line in
   $\tau$ advances the position or makes a call, so
   $\tau$ is not the try of a prefix part, which is selected only if it
   matches input, and every instance that a round within $\tau$ computes is
   not consuming. If no round within $\tau$ took a consuming instance, no
   level within $\tau$ would leave the position where it starts and no
   evaluation in $\tau$ would consume input. So a round within $\tau$ takes a
   consuming instance, which by (a) is $c_0$, and the round of $\tau$ did not
   compute its settled outcome: it took $c_0$. The round $r_1$ that computed
   $c_0$ evaluated the `skip` and the selected part from its position to a
   later one; charge $\tau$ to the first counted step of that evaluation.

A counted step $\sigma$ is charged under item 2 at most once: it lies in the
evaluation of the `skip` or of a part by one round $r_1$, and by (c) at most
one try of a round that uses the instance of $r_1$ is not closing.

It is charged under item 1 at most twice. The tries that item 1 charges
to $\sigma$ are outer tries that all contain $\sigma$, so they form a chain
$\tau_1, \dots, \tau_k$, each inside the right operand of the one before, at
positions $q_1 < \dots < q_k$, since an outer try lies in no other try at its
position, and no line evaluated within $\tau_1$
before $\sigma$ holds a counted step. So every instance computed within
$\tau_1$ by a round that ended before $\sigma$ is not consuming, and before
$\sigma$ a level within $\tau_1$ leaves the position where it stands only by
applying the part of a consuming instance that its round took, which by (a)
is the carry $c_0$ of $\tau_1$, at one position $p$, with one end $p'$. For each $i < k$, the levels from the one of $\tau_i$ to the one of
$\tau_{i+1}$, each starting where a level around it stood or where the part
that it applied ended, moved from $q_i$ to $q_{i+1}$ before $\sigma$ by such
applications only, each from $p$ to $p'$; so $q_i = p$ and $q_{i+1} = p'$,
and the chain changes its position at most once. So $k \le 2$.

So each counted step is charged at most three times, $s \le 3 N_\varepsilon$,
and the heads and rounds of $\varepsilon$ are at most $38 + 351 N_\varepsilon$.

Summing over the loops of depth $j$, with $g = 351$ and $h = 38$:

$$I_j \le g \cdot N_j + h \cdot E_j \le g \cdot N_j + h b \cdot I_{j-1}.$$

By induction on $j$,
$I_j \le g \sum_{i \le j} (hb)^{j-i} N_i + (hb)^j A$, and summing over
$1 \le j \le d$ with $B = \sum_{k=0}^{d} (hb)^k$,
$I \le B \cdot (g d \cdot (U + R + T) + A) \le c \cdot (U + R)$, since
$A \le U$ and $T \le c \cdot U$.

*Events and their work.* By (W1) the work of the parse other than that of the
Document is at most a constant for each event, and the evaluations of bodies,
the retries, the entries of lookaheads and the examinations of the input are
at most a constant for each body evaluation and each iteration, so at most
$c \cdot (U + R)$.

*Edits applied.* A lookup applies edits only to the entry that it returns as
the entry of the key of its call, and a store only to the entry that it finds
under its key; the entries that a lookup passes in a chain are compared, and
tested for lag, which is a constant each, but not brought up to date
([Reuse](../runtime/documents.md#reuse); in the engine `AdvanceEntry` has no
other caller in a parse). An entry found to be dropped stays in its slot, and
each later lookup that finds it applies its edits again until a store replaces
it, but each application ends at 128 edits by the rule on lag, one unit each by
(W2). There is at most one lookup and one store for each call and step, so these
come to at most $256\,A$, however often an entry is found again.

*Chains.* A lookup compares at most 32 entries that do not lag, and a store
walks as its lookup does; a comparison costs at most a constant plus the
length of the key of the call, which the call counts as units when an ordinary
parse memoizes its rule, and a constant for each variable of a transient rule.
So these come to at most $c \cdot U$. The rest of the work on chains is
$X_{\text{chain}}$.

*Moves.* By (W2) a move does at most two units for each node it visits, an
empty node counted once for each reference by which it reaches it, and for each
child and field of those nodes, plus one unit for each edit it replays; and no
node that does not start where it ends is moved twice in a parse. So the moves
do at most $2M$ units for the distinct nodes, and the units beyond them, for the
copies of an empty node reached by several references and for the replayed
edits, are $X_{\text{move}}$.

*Runs.* By (W2) an attempt to reuse a recorded iteration takes one step and,
when it reuses one, the merge of its expected items and the move of its value,
which the moves above count; a merge takes at most one plus the number of
distinct expected items of the grammar for each item, and an iteration records
at most that number of items, so a constant. Keeping the value of a reused
iteration takes one step. Ending an evaluated iteration takes a constant, and
the doubling of the list of the new iterations of a run adds up to less than
twice their number. Recording a run takes one step for each of its iterations,
evaluated or reused. An attempt that fails is followed by an evaluated
iteration or ends the repetition, so the attempts number at most the reused
and evaluated iterations plus one for each entry of a repetition. So the runs
come to at most
$c \cdot (I + R + A) \le c \cdot (U + R)$, apart from the searches for the
iteration after the edit, $X_{\text{search}}$, and the growth of the stack of
values, which grows as any parse grows it and is work of (W1).

*Decoding.* In `Bytes` positions, decoding a character does at most three units
of work beyond the examination of the input that the parse makes for it, so at
most three for each examination, which the events above bound.

*Diagnostics and texts.* Publishing the recovered errors copies each error, its
expected items and its messages; an error lists each expected item and each
message at most once ([Syntax Errors](../runtime/parsing.md#syntax-errors)), so
the copies come to at most $c \cdot D$. Making texts constant takes $J$ by (W3).

*Slots.* The growth of the slots is $X_{\text{slots}}$.

*End of the parse.* At its end the engine clears the slots of the stack of
repetition values that still hold values, so that the Document keeps no node of
the parse. Every truncation of that stack clears the slots that it drops, so
these are the slots that the parse pushed and did not take off, at most one for
each push, which is work of (W1) and the runs above; the capacity that earlier
parses left is not touched
([Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)).
A parse that does not complete drops its memo entries and runs
([Interruption](../runtime/documents.md#interruption)); the engine replaces the
table and the records of the Document by empty ones, a constant.

Summing the terms gives the bound. $\square$

## Lemma 7 (Published Errors)

Let $P$ be as in Lemma 6. If it ends in a syntax error or a run-time error or
is interrupted, $D \le c$; if it succeeds without missing-token insertion,
$D \le c \cdot U_0$; for a constant $c$.

*Proof.* A parse that ends in a syntax error returns no recovered errors, only
its final syntax error ([Results](../runtime/parsing.md#results)), whose
expected items are at most the distinct expected items of the grammar, so
$D \le c$. A parse that ends in a run-time error, an exhausted limit
included, returns that error and no recovered errors
([Results](../runtime/parsing.md#results)), so $D = 0$. A cancelled parse is
not named by that table; the engine returns only the error of the
interruption, as it does for an exhausted limit, so $D = 0$ there too,
which the lemma takes as
a property of the engine. These cases hold with or without insertion.

A parse that succeeds completes. By the theorem above, $P$ returns the recovered
errors of a parse of $t$ from scratch, the ordinary parse of $U_0$ among them,
and by
[Lemma 16 of the linear cost proof](linear-cost.md#lemma-16-errors-of-an-outcome)
those errors, counted as often as they occur, number at most
$D_\varepsilon (2 (q - p) - 1)$, where the start call matches from $p$ to $q$
and $D_\varepsilon$ depends only on the grammar. By the part *Matched input* of
the proof of that lemma, each of the $q - p$ position units that the parse from
scratch matches is one that a terminal of that parse advances over, which
[Compute Units](../runtime/parsing.md#compute-units) counts as one unit; a
record of a skip run, a run site or a scan site that the parse takes was made by
a walk of the same parse that advanced over it. So $q - p \le U_0$. Each error
lists at most the distinct expected items of the grammar, a constant, so $D$,
the errors with their expected items, is at most a constant times $U_0$. The
lemma uses none of the conditions for linear cost. $\square$

In the missing-token mode an insertion records an error over no input and
Lemma 16 does not hold, so $D$ of a parse that succeeds is not bounded by
$U_0$; item 2 keeps $D$ as a term there.

## Corollary (Work of a Document Parse)

Let $P$ satisfy Lemma 6. Then its work is at most
$c \cdot (U + M + R + D + J)$ wherever $X_{\text{chain}}$, $X_{\text{move}}$,
$X_{\text{search}}$ and $X_{\text{slots}}$ are each at most a constant times
$U + M + R$, which is item 3. If in addition $U \le U_0$ (item 1),
$M \le c \cdot U_0$ and $R \le c \cdot U_0$, then the work is at most
$c \cdot (U_0 + J)$, which is item 2, for every outcome but a success with
missing-token insertion, and at most $c \cdot (U_0 + D + J)$ for that one.

*Proof.* Lemma 6 under the hypothesis on its four terms gives item 3.
Substituting the hypotheses, and Lemma 7 for $D$, with $U_0 \ge 1$ for the
start call, gives item 2. $\square$

## Open Parts

The cost of a Document parse is not proved in full. These parts are open, each
named by the item of
[Bound of a Document Parse](../runtime/documents.md#bound-of-a-document-parse)
that needs it.

- **Item 1, $U \le U_0$.** No lemma shows it. Lemma 5 shows which calls $P$
  evaluates again, and each call that a kept entry answers counts at most what
  its evaluation counts. But how often $P$ evaluates a call also depends on
  state that $P$ builds during the parse and that differs from that of the
  parse from scratch: the entries that it stores, the records of run sites and
  scan sites, which a site keeps only once its walks in the same parse have
  turned it hot ([Run Sites](../runtime/parsing.md#run-sites)), and the results
  kept in contexts of growths, which a Document compares together with their
  examined ranges ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)).
  A walk inside a call that a kept entry answers in $P$ does not count toward
  turning its site hot, so a later walk of that site may be evaluated in $P$
  where the parse from scratch takes a record, though the walk that $P$ skipped
  counted at least as much in the parse from scratch where the two walks start
  at one position. No example is known in which $U$ exceeds $U_0$. A proof needs
  a simulation of the parse from scratch by $P$ that bounds these effects, or a
  rule of the specification that excludes them. This holds of the first parse
  of a Document too. It stores every evaluation and memoizes the transient
  rules, where the ordinary parse defers the first memoization of a rule at a
  position ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)),
  which makes it count less, but it also compares the growing results of left
  recursion with their examined ranges, which can make it reuse less.
- **$R \le c \cdot U_0$.** Shown by item 3 only where the parse from scratch
  evaluates each iteration that $P$ reuses or copies it as a suffix copy; where
  a record of its own lets the parse from scratch take an iteration in another
  way, it is argued, not proved.
- **$M \le c \cdot U_0$.** Not implemented: a length-changing edit moves every
  later value that $P$ reuses.
- **The four terms of Lemma 6.** $X_{\text{chain}}$ grows with the entries that
  earlier texts left at a position, $X_{\text{move}}$ with the length of the edit
  log and the references to empty nodes, $X_{\text{search}}$ with the recorded
  iterations of the previous parse, and $X_{\text{slots}}$ with the length of the
  memo table: by [Lemma 12 of the linear cost proof](linear-cost.md#lemma-12-document-units)
  it is at most $2 (\hat{n} + G)$, where $G$ is the gap that deletions leave, and
  the $\hat{n}$ there is not bounded by $U$, so item 3 needs a bound on the growth
  in one parse that the list of the specification does not name.
- **Other backends.** The generated Go and TypeScript Documents are outside
  Lemma 6: they resume no run, and the TypeScript runtime copies a reused value
  at each reuse.
