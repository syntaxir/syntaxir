# Documents

Arata Furukawa · Last revised 2026-12-28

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
on the text at hand. Lemmas 1 to 4 and the first theorem are stated for parses
without insertion; [Missing-Token Insertion](#missing-token-insertion) extends
them to a Document with a limit of missing tokens.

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
- **(P) Parses.** The rule for *Results that are stored*: entries are stored
  under the conditions of $\mathcal{M}$, what (D) keeps never reaches a later
  parse, and a parse that does not complete drops the memo entries and the
  runs and publishes no partial table.
- **(R) Runs.** The rules for *Runs*: what a run record holds, when a run is
  *recorded*, and the two ways of *resuming* one, **whole** and **across one
  edit**, the second with the iterations before the edit, new iterations, and
  the iterations from a recorded iteration $j$ on, starting at $r_j + \delta$
  where $r_j$ is the recorded start of iteration $j$.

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
- If $l' \ge b$ and the call was position-free, then $l \ge b$, and slot $i$
  of $t_{k-1}$ is slot $i + \delta$ of $t_k$ for every $i \ge b$, the end of
  the text included. By Lemma 1 the shifted entry is sound for $t_k$ at
  $p + \delta$, and its shifted range contains the shifted range of the call.
- Otherwise (E) drops the entry.

Applying the edits when an entry is looked up applies the same rule in the
same order, so it gives the same entry. $\square$

The present set of a carried entry can be the union of the present sets of
calls evaluated on earlier texts ((S) of the memoization proof), which
[Lemma 3 of that proof](memoization.md#lemma-3-answering-from-a-sound-entry)
uses through the steps of those calls: none of them calls at the key position
a leader of the union. The edits that keep the entry keep that too. In both
cases above, Lemma 1 matches the steps of the evaluation of each such call on
$t_{k-1}$ one to one with those of an evaluation of the same call on $t_k$,
calls included, at the position shifted by $\delta$, so a call that called no
leader of the union at $p$ on $t_{k-1}$ calls none at $p + \delta$ on $t_k$.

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
same order and with the same outcomes. An iteration that fails is not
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

A level of an Operators Rule that takes a carry or a recorded failure is
treated as the level that evaluates, by the [Operator Carries
theorem](operator-carries.md#theorem-carries-keep-the-outcome). A carry belongs
to one evaluation of an Operators Rule expression and never passes into or out
of a call, and a Document keeps none after a parse, so the argument of that
theorem holds for a Document parse, whose calls are answered from the entries
and records that it uses, as it holds for a parse that answers calls from its
memo. $\square$

The statistics of a parse and the identity of nodes are not part of the
outcome
([Parsing](../runtime/documents.md#parsing)).

## Missing-Token Insertion

With a positive limit of missing tokens, every parse of a Document
[inserts](../runtime/documents.md#missing-tokens) `#missing` tokens, each with
the whole limit. This section extends the theorem to such a Document. The
insertion state, the inserting rules, the events, the attempts, what it means
that a result **holds an insertion**, and condition (N) are those of the
[memoization proof](memoization.md#setting), and $\mathcal{R}$ here has no
limit of attempts. A lookahead here includes the `skip` of an Operators Rule,
and $\lambda$ is the lookahead state, $1$ inside a lookahead and $0$ elsewhere.
Along nested evaluations $\lambda$ never returns from $1$ to $0$. A step
**meets an insertion** when it is

- the failure of a `#missing` literal to match its text, in either lookahead
  state: with $\lambda = 0$ the literal then inserts or finds its insertion on
  the path already, and with $\lambda = 1$ it fails; or
- the taking of a result that holds an insertion: the current result of a
  growth, the last result of a growth or an attempt of an Operators Rule.

By (A4) of that proof a step that meets no insertion neither reads nor changes
the insertion state, apart from the carry of an Operators Rule, which
$\mathcal{R}$ does not keep: a literal that matches its text is an ordinary
literal, and a result that holds no insertion has no event. The failure of a
`#missing` literal with $\lambda = 1$ does not read the state either. It counts
because the same literal with $\lambda = 0$ would.

Besides (E), (P) and (R) the section uses these rules:

- **(R′) Runs under insertion.** The condition of (R) for a parse with
  insertion: a run is recorded only if during none of its iterations a
  `#missing` literal failed to match its text, in either lookahead state, on a
  path that the parse kept or on one that it left by backtracking.
- **(T) Growths and lookaheads.** A call of an inserting leader with
  $\lambda = 0$ reads the growth of that leader and level at its position that
  began with $\lambda = 0$, if one is open. A call with $\lambda = 1$ reads the
  one that began with $\lambda = 1$, if one is open; otherwise the one that
  began with $\lambda = 0$, if one is open and its current result holds no
  insertion when the call is made. A call that reads none begins a growth of
  its own ([Growths of Left
  Recursion](../runtime/parsing.md#growths-of-left-recursion)).

The specification states (R′) with a second part, that no iteration restored
an insertion. It excludes no further run: a result that holds an insertion and
is taken during an iteration was made during it, where a `#missing` literal
failed, or is the current result of a growth that began before the iteration,
which (R) excludes. No entry holds one, by (N).

**Entries.** By (N) every entry that answers a call is one of a rule that is
not inserting, whose evaluation reads no part of the insertion state and takes
no attempt
([Rules That Do Not Insert](memoization.md#rules-that-do-not-insert)). So
Lemmas 1 and 2 hold of the calls of such rules as stated: the entries that can
answer a call are sound for the current text when a parse starts.

**Recorded iterations.** *The evaluation in $\mathcal{R}$ of an iteration of a
recorded run, on the text on which it was recorded, makes no step that meets an
insertion, and takes no attempt.* By induction on the order in which runs are
recorded. $\mathcal{R}$ makes the steps that the parse made and those of the
evaluations that the parse left out within the iteration. In the steps that the
parse made no `#missing` literal failed, by (R′). The evaluations left out are
of three kinds:

- A call that an entry or a result kept in a context answered is of a rule
  that is not inserting. Such a rule reaches no `#missing` literal, in a
  lookahead either.
- An iteration that a nested repetition reused is one of a run recorded
  before, and the induction hypothesis holds of it on its text. By Lemma 1 its
  steps on the text at hand correspond to those, so no `#missing` literal fails
  in it.
- A round that took a carry, or a level that took a recorded failure, stands
  for an evaluation that repeats from the same state one that an earlier round
  of the same evaluation of the Operators Rule expression made
  ([Lemma 3](operator-carries.md#lemma-3-rounds-at-one-position-begin-alike) and
  [Lemma 4](operator-carries.md#lemma-4-right-operands-at-one-position-begin-alike)
  of Operator Carries). The iteration holds the whole of that evaluation of the
  expression, because a level is nested directly only in levels of its own
  expression, so the earlier round lies within the iteration too. No `#missing`
  literal failed in it, and the evaluations that it left out are of these kinds
  again and completed earlier.

So no `#missing` literal fails in the iteration. By the paragraph after (T), and
since the iteration reads no current result of a growth that began before it,
it takes no result that holds an insertion. An attempt is taken only by a step
that meets an insertion. $\square$

**Lemma 3 under insertion.** *Lemma 3 holds for a parse with insertion, with
the insertion state in the state of (I1), and the events and whether the result
holds an insertion in its outcomes. The reused iterations append no event, hold
no insertion and take no attempt, neither in the parse nor in $\mathcal{R}$, on
whatever insertion path the repetition resumes.*

*Proof.* By *Recorded iterations*, the evaluation of a recorded iteration in
$\mathcal{R}$ reads no part of the insertion state. So Lemma 1 of the
memoization proof, which asks that the rule be not inserting only for that
reason, holds of the iteration, and its outcome is again a function $G(r)$ of
its start and the text, once Lemma 4 holds. Lemma 1 above matches its steps on
the two texts, so on the current text too none of them meets an insertion, and
the insertion path, the activation and the label of the resuming repetition do
not enter. The rest of the proof of Lemma 3 is unchanged: the iterations that
are not reused, the one that ends the repetition included, are evaluated in the
state of $\mathcal{R}$.

It remains to prove Lemma 4. Its proof compares segments of $A$, the evaluation
on the text of the record, with segments of $B$, the evaluation where the run
resumes, that start with the same expression at corresponding positions. Here
the two segments may start in different insertion states and in different
lookahead states. In $A$ no step meets an insertion and no call is answered with
a current result. Two facts replace the assumption of equal states.

- *(a) Within $A$, no call of a leader is made at the position and level of a
  growth of that leader that began within $A$ and is open.* Suppose that one is.
  If the leader is not inserting, the call reads that growth. If it is, the
  current result of the growth holds no insertion, since no step of $A$ meets
  one. The call is made within the growth, so it has $\lambda = 1$ if the growth
  began so. By (T) it therefore reads that growth or, when it has $\lambda = 1$
  and the growth began with $\lambda = 0$, possibly one that began with
  $\lambda = 1$. In each case $A$ reads a current result, which it never does.
- *(b) A segment of $A$ and one of $B$ that start with the same expression at
  corresponding positions, each in any insertion state and either lookahead
  state, take the same steps until a call of $B$ is answered with a current
  result.* Consider the first step at which they differ, and suppose that no
  call of $B$ was answered so up to it, this step included. The steps before
  it decided alike and examined corresponding slots, which hold the same.
  By Lemma 1 of the memoization proof and (A4), the states can then enter the
  step in three ways only.
  - A `#missing` literal fails to match in $B$. The same literal fails in $A$ on
    the same input, and $A$ meets an insertion.
  - $B$ takes a result that holds an insertion. It is the last result of a growth
    or an attempt that $B$ made within the segment, since it is no current
    result, and by (N) it comes from no entry. So a `#missing` literal failed in
    the segment before, which is the first case at an earlier step.
  - A growth answers a call in one of the two and not in the other. In $A$ none
    does, and in $B$ none does by assumption.

  So they do not differ.

With them the proof of Lemma 4 goes through, for leaders that are inserting and
for leaders that are not.

1. By (b) from the start of $I$, the first difference is a call $x$ of $B$ that
   is answered with a current result. It is not that of a growth that began
   within $I$: the corresponding growth would be open in $A$ at the call that
   corresponds to $x$, against (a). So $x$ is a call of $L_j$ that reads some
   $G_j$, and the corresponding call in $A$ grows $L_j$ at $r$. A run is resumed
   only outside a lookahead (R), so $G_j$, which is open around it, began with
   $\lambda = 0$. The call $x$ can have $\lambda = 1$ when the current result of
   $G_j$ holds no insertion, and then $L_j$ grows with $\lambda = 1$ in $A$.
2. Compare the segment of $B$ from the start of the body of $L_j$, in the
   current step of $G_j$, to $x$ with the first step of $L_j$ in $A$. The first
   starts with $\lambda = 0$ and the second with either state. By (b) they take
   the same steps until a call of $B$ is answered with a current result. If the
   first such call is $x$, $A$ reaches the corresponding call of $L_j$ at $r$
   and at that level while it grows $L_j$ there, against (a). In particular the
   segment of $B$ cannot have inserted a token before the repetition, since the
   same literal would have failed in $A$. Otherwise let $z$ be the first such
   call. By (a) it reads neither a growth that began within the segment nor
   $G_j$, whose counterparts are open in $A$. So $z$ reads some $G_i$ with
   $i < j$, and in $A$ the corresponding call of $L_i$ at $r$ grows $L_i$.
3. Repeat step 2 with $i$ and $z$ in place of $j$ and $x$. The growth $G_i$ is
   open around the repetition too, so it began with $\lambda = 0$. The index
   decreases each time, which ends in the contradiction of step 2. $\square$

**Lookaheads in the condition.** (R′) has to count the literals that fail inside
a lookahead, although nothing is inserted there. In the grammar

```sxir
rule main = r "!" / l $$
rule l = "(" #missing r "?" / "x"+ "?" "z"
rule r = x*
rule x = &l "x"
```

on the text `xx?z`, `main` first evaluates `r` at 0 outside any growth of `l`.
There each `&l` grows `l` with $\lambda = 1$: `"("` fails, the second
alternative matches up to the end, and `r` takes both `x`. No `!` follows, so
`main` evaluates `l` at 0, which grows with $\lambda = 0$. The first step inserts
`(` and evaluates `r` at 0 again. The seed of the growth is a failure, which
holds no insertion, so by (T) `&l` reads it and fails, and `r` matches nothing.
The first alternative then fails at `x`, and the second matches the whole text.
In the next step the first alternative ends before that, so the growth ends and
the parse succeeds without an insertion. If the parse resumed the first run in
the first step instead, the first alternative would match up to and including
`?`, with an inserted `(`. The next step would end no later, because `&l` then
grows `l` again and `r` takes both `x`, so `l` would end before `z` and the parse
would fail. In the comparison above, the segment of $B$ that inserts `(` before
the repetition is the one that $A$ would follow, and there `"("` fails with
$\lambda = 1$. (R′) records no such run. A Document may record only runs of at
least a minimum number of iterations, so this short example shows the mismatch
only where that minimum is at most 2.

**Attempts.** *After any history of the Document, its parse of the current
text and a parse of that text from scratch take the same attempts in the same
order.*

*Proof.* Leave out of both parses the evaluations of the calls of rules that
are not inserting, answered or not, and the iterations that the Document
reuses, which the parse from scratch evaluates. By (I1), and by Lemma 3 under
insertion, each has the same outcome in both. None of them appends an event or
takes an attempt. None changes the environment of the evaluation around it: a
call ends its own bindings, and the element of a recorded run has no predicate.
None changes the carry of an Operators Rule expression around it, which a call
restores and which only the levels of that expression change. The two parses
start in the same state, and what remains of them are the same steps in the
same order, by induction on the steps:

- By (N) both evaluate every call of an inserting rule that the current result
  of an open growth does not answer, and every step of the growth of an
  inserting leader. Which growth answers a call depends by (T) on the
  growths open, on the lookahead state and on whether a current result holds an
  insertion, the same in both.
- A round takes the carry, and a level a recorded failure, by the position, the
  nesting, the newest event, the environment and the part and minimum level
  that the carry holds ([Operator Carries](operator-carries.md#setting)). An
  earlier step of the same evaluation set them, the same step in both parses,
  so both take it or neither does. The nesting is that of the calls open
  around the round, which both parses evaluate.
- Every other step is decided by the state, the same in both by (I1), and by
  (A4) so is whether it takes an attempt. $\square$

## Theorem (Document Parses With Insertion)

*A parse of a Document with a positive limit of missing tokens, after any
sequence of edits, batches, parses, interrupted parses and aborted parses,
returns the value, the recovered errors and the syntax error, with the same
insertions, that a parse of its current text from scratch with that limit
returns, or ends with the same `MissingTokenLimitError`, when no other limit
stops it.*

*Proof.* By induction on the parses of the Document, as for the theorem above.
A parse that exhausts the limit clears the memo and the runs as an
interruption does ([Missing Tokens](../runtime/documents.md#missing-tokens)),
so every entry and record that a parse can use was left by completed parses,
with the edits since applied, or stored earlier in the same parse. By
*Entries* those entries are sound.

The parse follows the induction of the
[memoization theorem](memoization.md#theorem-memoization-never-changes-the-result)
for a parse with insertion, with the resumed runs as one more case, which
Lemma 3 under insertion shows to satisfy the invariant, and with the levels of
the Operators Rules as the case that the [Operator Carries
theorem](operator-carries.md#theorem-carries-keep-the-outcome) adds. No step
reads the number of attempts but the check against the limit, so up to that
check the evaluations of the parse have their outcomes in $\mathcal{R}$. The
parse from scratch is the case of an empty table and no record. So where the
limit stops neither parse, both return what $\mathcal{R}$ returns, with its
insertions. Both start with no attempt taken and by *Attempts* take the same
attempts in the same order, so the limit stops both at the same insertion, and
they end with the `MissingTokenLimitError` of that limit and position, or it
stops neither. $\square$

## Cost of a Document Parse

[Bound of a Document Parse](../runtime/documents.md#bound-of-a-document-parse)
states three bounds on a parse $P$ of a Document: its units $U$ are at most the
units $U_0$ of a parse of its text from scratch (item 1), its work is at most
$c \cdot (U_0 + J)$ (item 2), and its work is at most
$c \cdot (U + R + D + J)$ (item 3), where $J$, $R$ and $D$ are the
copied text, the reused recorded iterations and the published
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
- item 2 given item 1 and the bound on $R$ that item 3 sets as
  targets (Corollary).

[Open Parts](#open-parts) lists what remains: item 1, the bound on $R$,
and the terms of Lemma 6 that grow with what the Document retains.

## Setting of the Cost

$P$ is a parse of a Document of the engine as built for release, on any of
its three backends, whose actions read neither the elements of a shifted list
nor the children of a shifted node
([Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)), of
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
  is an event of one unit, and an evaluation of a body evaluates at most a
  constant number of expressions outside the iterations of its repetitions.
- **(W2) Document work.** The work of a Document does at most what each bound
  of [Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)
  allows, for the operation that the bound names.
- **(W3) Copied text.** The work of making texts constant is $J$
  ([Cost](../runtime/parsing.md#cost)).

(W1) and (W2) are the specification's; that the engine meets them is its
conformance: it applies the pending edits of an entry and refuses an entry
that lags, walks, indexes and probes the chains of the memo, shifts reused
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
   $l_i < b_i$ or the evaluation of $\varepsilon$ was not position-free (it read a
   position or its outcome has recovered errors).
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
position-free only if no action or predicate in it or in a call within it reads
a position and its outcome has no recovered errors
([Reuse Model](../runtime/documents.md#reuse-model)), and the recovered errors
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
have $h > a$ and whose evaluations read a position or recovered an error,
whatever $\delta$ is. Where $a < b$, the first are the calls whose ranges meet
$[a, b)$, those at positions strictly inside it with an empty range among them.
For an insertion ($a = b$) they are the calls whose ranges hold slot $a$ and a
slot before it; a call at $a$ with the empty range $[a, a)$ has $h = a$ and is
kept. The range of an evaluation contains the ranges of the calls within it, and
an evaluation is position-free only if they are, so the entry of every call that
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

Let $P$ be a parse of a Document of the engine as built for release, whose
actions read neither the elements of a shifted list nor the children of a
shifted node, in either position unit, with
or without the recording of expectations and with or without missing-token
insertion, made by `Parse` without change notifications, that completes, ends
in a syntax error or a run-time error of an action, or is interrupted, its work
counted up to its outcome or interruption. The capture of a `Snapshot` and the
comparison of change notifications lie outside the bounds
([Bound of a Document Parse](../runtime/documents.md#bound-of-a-document-parse)).
Let $X_{\text{chain}}$ be the work of removing the lagging entries that its
lookups and stores meet, of building and probing the indexes of chains and of
the walks of its stores beyond the first 32 entries of a chain; $X_{\text{search}}$ the steps of the searches
in the recorded runs of the previous parse for the iteration at which a run
resumes after the edit; and $X_{\text{slots}}$ the work of growing the slots of
its memo table. Then the work of $P$ is at most

$$c \cdot (U + R + D + J) + X_{\text{chain}} + X_{\text{search}} + X_{\text{slots}}$$

for a constant $c$. The three terms are the work that the list after "Until the
bounds are implemented" in
[Bound of a Document Parse](../runtime/documents.md#bound-of-a-document-parse)
names, apart from the reads of shifted values and the runtimes that copy reused
values, which the lemma excludes; each is zero where its work does not arise.

*Proof.* Let $A$ be the number of calls of $P$ and of the steps of its growths,
and $I$ the number of iterations of repetitions that $P$ evaluates, as opposed to
the recorded iterations that it reuses. Each call and each step is an event of
one unit, so $A \le U$.

*Iterations.* The **depth** of a repetition is the number of repetitions of
the body of its rule that contain it, itself included, at most a constant $d$
of the grammar. By (W1) an evaluation of a body, or of one iteration of a
repetition of depth $j$ outside the iterations of the repetitions within it,
evaluates at most a constant $b$ of expressions, so it enters at most $b$
repetitions of depth 1, or of depth $j + 1$. Let $E_j$ be the entries of
repetitions of depth $j$ in $P$ and $I_j$ their evaluated iterations, and let
$I_0 = A$, which bounds the evaluations of bodies, each following a call or a
step. Then $E_j \le b \cdot I_{j-1}$.

Each evaluated iteration but the last of its repetition advances the position.
Charge it to the first step of its own body evaluation, outside the calls
within it, by which it advances: a terminal, which counts at least one unit; a
call, which counts one; a recorded iteration of a resumed run, which is one of
the $R$ reused iterations; or a walk of a run site, a skip run or a scan site
that takes a record and so ends its repetition. Within one body evaluation the
repetitions that contain a step are nested, one of each depth at most, and the
step lies in at most one iteration of each, so each unit and each reused
iteration is charged by at most one iteration of each depth. A walk ends its
repetition, so it is charged at most once for each entry. With $N_j$ the units
and reused iterations charged by iterations of depth $j$, so that
$\sum_j N_j \le d \cdot (U + R)$, the iterations of depth $j$ are at most the
charged ones, $N_j + E_j$, plus one last iteration for each entry:

$$I_j \le N_j + 2 E_j \le N_j + 2b \cdot I_{j-1}.$$

By induction on $j$,
$I_j \le \sum_{i \le j} (2b)^{j-i} N_i + (2b)^j A$, and summing over
$1 \le j \le d$ with $B = \sum_{k=0}^{d} (2b)^k$,
$I \le B \cdot (d \cdot (U + R) + A) \le B (d + 1) \cdot (U + R)$.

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

*Shifts.* By (W2) a lookup that returns an entry whose value an edit shifted
places the value under one shift, at one unit, once, after which the entry
accounts for every pending edit; there is at most one lookup for each call and
step, so these come to at most $A$. A run places the value of each recorded
iteration that it reuses after the edit under one shift, at one unit, at most
$R$ in all. A shift visits no node of the value and replays no edit for one.
So the shifts come to at most $U + R$. An action reads a member of a shifted
node at one shift, a constant, which is work of (W1); the reads of the elements
of a shifted list and of the children of a shifted node, which build every
element at its distance, are excluded by the hypothesis.

*Runs.* By (W2) an attempt to reuse a recorded iteration takes one step and,
when it reuses one, the merge of its expected items and the shift of its value,
which the shifts above count; a merge takes at most one plus the number of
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
$c \cdot (U + R + D + J)$ wherever $X_{\text{chain}}$, $X_{\text{search}}$ and
$X_{\text{slots}}$ are each at most a constant times $U + R$, which is item 3. If
in addition $U \le c \cdot U_0$ and $R \le c \cdot U_0$, then the work
is at most
$c \cdot (U_0 + J)$, which is item 2, for every outcome but a success with
missing-token insertion, and at most $c \cdot (U_0 + D + J)$ for that one.

*Proof.* Lemma 6 under the hypothesis on its three terms gives item 3.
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
  way, it is not shown, and it fails without the conditions for linear cost
  ([Counterexample of Document Reparse Cost](document-reparse.md#counterexample-reused-iterations)).
- **The three terms of Lemma 6.** $X_{\text{chain}}$ grows with the entries that
  earlier texts left at a position, $X_{\text{search}}$ with the recorded
  iterations of the previous parse, and $X_{\text{slots}}$ with the length of the
  memo table: by [Lemma 12 of the linear cost proof](linear-cost.md#lemma-12-document-units)
  it is at most $2 (\hat{n} + G)$, where $G$ is the gap that deletions leave, and
  the $\hat{n}$ there is not bounded by $U$, so item 3 needs a bound on the growth
  in one parse that the list of the specification does not name.
- **Other backends.** The generated Go and TypeScript Documents are outside
  Lemma 6: they resume no run, the `ParseValue` of a generated Go parser copies
  a reused value once for each distinct value in a parse, and the TypeScript
  runtime copies it at each reuse.
- **Reads of shifted values.** A read of the elements of a shifted list or of
  the children of a shifted node builds every element at its distance, so its
  work grows with the length of the value, not with the units; Lemma 6 excludes
  these reads until they take constant work.
