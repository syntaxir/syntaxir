# Documents

Arata Furukawa · Last revised 2027-01-02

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
  by a lookup. Of two entries of one key that an edit brings to one position it
  keeps one, the **join rule**: the one computed outside a lookahead if only one was, and
  otherwise the one from $b$, with the union of the two present sets.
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

*Joined entries.* Let an edit bring two entries of one key to one position, an entry at $a$
that it keeps and one at $b$ that it moves. The first has $h \le a$, and the second has
$l \ge b$ and is position-free. Their evaluations begin with the same
rule, level and values of the variables, and neither reads a growth open outside
it, since both are entries of the memo. The lookahead state changes no step of a
rule that inserts no `#missing` token ((A1) of
[Memoization](memoization.md#assumptions)), and it is part of the key of a rule
that can insert one. So the two evaluations take the same steps up to the first
one that examines a slot or reads a position in either. If there is such a step,
the evaluation at $b$ does not read a position there, since it was position-free,
and the slot that it examines there, if any, is at or after $b$, since $l \ge b$.
So the step examines a slot at the same distance, zero or more, in both, and the
evaluation at $a$ examines a slot at or after $a$, against $h \le a$. So there is
none: both evaluations examine no slot and read no position, take the same steps
throughout, and have the same outcome, without recovered errors, since that at
$b$ has none. By the lemma both entries are sound for $t_k$, so the one that the join rule
keeps is. The union of their present sets is that of calls of its key that read no growth
open at their start, which is what (S) asks of a present set, and the one that stored the entry
is among them. An entry that joined before is covered by the same argument, since its
evaluation is that of a call of the key.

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
$\mathcal{M}$ that completed and recovered no error, or were reused from an
earlier record, for which this proof holds by induction over the records in
the order in which they were stored. By (I1) and (I2) of the
parse that stored it, each recorded outcome is the outcome in $\mathcal{R}$ on
that text, and each recorded range contains the range in $\mathcal{R}$. By
Lemma 4 below, each iteration reads no growth open at its start in
$\mathcal{R}$, neither on the text on which it was recorded nor when the run
resumes; a growth that starts within the iteration is a part of its
evaluation, which Lemma 1 of the memoization proof covers. The element reads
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
$\mathcal{R}$ at its start $r$, on the text on which it was recorded or when
the run resumes. Then it reads no growth open at its start.

*Proof.* Let $\rho$ be the repetition, in the body of a rule $R$, and suppose
that an evaluation of its element at $r$, on any text, reads a growth of a
leader $L$ that was open when the element started. By [Lemma 2 of the
memoization proof](memoization.md#lemma-2-reading-an-open-growth), that
growth is at $r$. Positions do not go back within an evaluation outside a
lookahead, and a lookahead starts where it is called, so every
evaluation on the path from the body of $L$ down to $\rho$ and on to the
element starts at $r$: the calls on it from $L$ to $R$ are left calls or
there are none, $R$ evaluates $\rho$ before it consumes input, and the
element is the first iteration that $\rho$ evaluates there or follows
iterations that consumed nothing. The read is a call of $L$ at $r$ that the
element reaches in the same way, through left calls, the first of them made
by the element. So $L$ reaches $R$, and the rule $K$ of that first call
reaches $L$, by left calls, or is $L$; $R$ makes the left call of $K$, since
it evaluates $\rho$ before it consumes input. Hence $L$, $R$ and $K$ are on
one cycle $C$, and $\rho$ is seeded: the left calls are complete for the
parse with token insertion and for the one without it ((A1) of the
[left-recursion proof](left-recursion.md)). So

- **(S)** when an evaluation of the element of a repetition of a rule $R$
  reads a growth open at its start, the repetition is seeded, and the leader
  of the growth is on the cycle of $R$.

If $\rho$ is not seeded, the claim is (S). It holds for every position and
text, so also for an iteration that is a later one where it was recorded and
the first one when the run resumes.

Let $\rho$ be seeded, with $R$ on the cycle $C$. Call $A$ the evaluation of
$I$ in $\mathcal{R}$ on the text on which it was recorded, and $B$ its
evaluation when the run resumes.

$A$ reads no current result of a growth at $r$ of a leader of $C$: by (R),
the evaluation of $I$ in the parse that recorded it made no read, directly or
through an entry, and a call answered from an entry is in $\mathcal{R}$ the
evaluation that stored it. What (R) does not count are the reads inside the
iterations that a repetition $\rho'$ reused from a record, within $I$ or
within the evaluation that stored such an entry. If
$\rho'$ is seeded, its record satisfies (R) and the claim holds of its
iterations by induction over the records in the order in which they were
stored, for the cycle of its rule. If such an iteration makes a read at $r$
of a leader $L$ of $C$, then it starts at $r$, so $\rho'$ is evaluated at $r$
within $I$, by a rule $R'$ that $\rho$'s element reaches by left calls or by
$R$ itself, and its element reaches $L$ by left calls. $R'$ is on $C$, since
$R$ reaches it and it reaches $L$. So $\rho'$ is seeded, in a rule of $C$,
and the induction excludes the read. When $I$ itself was reused from an
earlier record of $\rho$, the claim holds by the same induction, since this
lemma for that record shows that the evaluation takes the steps of the one
recorded there. The current
result that a call outside such iterations reads is one that (R) counts.

Every slot that $A$
examines lies in the recorded range of $I$, where the two texts agree, shifted
for an iteration after the edit, as in the cases of Lemma 3. Two segments of
evaluation that start with the same expression at corresponding positions in
the same state therefore take the same steps, examining corresponding slots,
until one of them is answered with a current result that the other is not
answered with. A growth that starts within both segments at corresponding
calls has corresponding current results in both, so a read of it is no
difference.

Suppose that $B$ reads a growth open at its start. By (S), that growth is at
$r$ and its leader is on $C$. Let $G_1, \dots, G_m$ be the growths open at $r$
when $I$ starts whose leaders $L_1, \dots, L_m$ are on $C$, in the order in
which they started.

1. Compare $B$ with $A$ from their start. By (S), $A$ reads no growth open at
   its start other than one at $r$ of a leader of $C$, and it reads none of
   those, so the first difference is a call $x$ of $B$ that reads some $G_j$,
   and is a call of $L_j$ at
   $r$. In $A$, the corresponding call of $L_j$ at $r$ finds no growth of
   $L_j$ open, or it would read it, so $A$ grows $L_j$ there, and its first
   step evaluates the body of $L_j$ at $r$ with a failing seed.
2. In $B$, $I$ and $x$ lie within the current step of $G_j$, which evaluated
   the body of $L_j$ at $r$ and reached $x$ through calls that consume no
   input. Every rule on that way is on $C$, since $L_j$ reaches it and it
   reaches $L_j$ by left calls. Compare that segment of $B$ with the first
   step of $L_j$ in $A$. The
   variables do not enter, since no rule that $I$ calls reads variables. If
   the two do not differ before $x$, then $A$ reaches the
   corresponding call of $L_j$ at $r$ while it grows $L_j$ there, and reads
   its current result, which $A$ never does. Otherwise let $z$ be the first
   call at which they differ. The step of $L_j$ in $B$ may have a seed that
   did not fail, but $z$ is not a read of $G_j$, because $A$ would read the
   corresponding growth of $L_j$, which is open in $A$ too. So $z$ reads in
   $B$ a growth that was open when the segment started, at $r$ and other than
   $G_j$. Its leader is on $C$: the body of $L_j$ reaches it by left
   calls, and it was open at $r$ when $L_j$ was called there, so it reaches
   $L_j$. So $z$ reads some $G_i$ with $i < j$, and
   in $A$ the corresponding call of $L_i$ at $r$ grows $L_i$.
3. Repeat step 2 with $i$ and $z$ in place of $j$ and $x$. The index decreases
   each time, and no growth at $r$ of a leader of $C$ started before $G_1$,
   so the repetition ends in the contradiction of step 2.

So $B$ reads no growth open at its start, and takes the steps of $A$. For the
evaluation of $I$ on the
text on which it was recorded, which is $A$, (S) and the claim on $A$ give
the same. $\square$

For a seeded repetition, the recording condition of (R) also excludes the
growths that start and end within the run: a run that grew a leader within
its first iteration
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

the repetition `x*` is seeded: `r`, `x` and `l` are on one cycle, and the
element calls `x`. On the text `clc?`, `main` first evaluates `r` at 0 outside any growth, and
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
an insertion. It excludes no further run. A result that holds an insertion and
is taken during an iteration goes back, through the results that its
evaluation took, to an insertion made during the iteration, where a `#missing`
literal failed, or to the current result of a growth that was open when the
iteration started. An iteration takes no such current result: by (S) of the
proof of [Lemma 4](#lemma-4-recorded-iterations-read-no-open-growth) if the
repetition is not seeded, and by (R), which records no run in which one was
read, if it is. No entry that answers a call holds an insertion, by (N).

**Entries.** By (N) every entry that answers a call is one of a rule that is
not inserting, whose evaluation reads no part of the insertion state and takes
no attempt
([Rules That Do Not Insert](memoization.md#rules-that-do-not-insert)). So
Lemmas 1 and 2 hold of the calls of such rules as stated: the entries that can
answer a call are sound for the current text when a parse starts.

**Recorded iterations.** The evaluation in $\mathcal{R}$ of an iteration of a
recorded run, on the text on which it was recorded, makes no step that meets an
insertion, and takes no attempt.

*Proof.* By induction on the order in which runs are recorded, together with
*Lemma 4 under insertion* below: the claim for a run uses that lemma only for
the runs recorded before it. $\mathcal{R}$ makes the steps that the parse made
and those of the evaluations that the parse left out within the iteration. In
the steps that the parse made no `#missing` literal failed, by (R′). The
evaluations left out are of three kinds:

- A call that an entry or a result kept in a context answered, and a step or a
  run of steps of a growth that (D) of the memoization proof answered, is of a
  rule that is not inserting, by (N). Such a rule reaches no `#missing` literal,
  in a lookahead either.
- An iteration that a repetition reused, the iteration itself or one within it,
  is one of a run recorded before, and the induction hypothesis holds of it on
  its text. By Lemma 4 under insertion for that run its steps on the text at
  hand correspond to those, so no `#missing` literal fails in it.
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

So no `#missing` literal fails in the iteration. By the paragraph after (T) it
then takes no result that holds an insertion. An attempt is taken only by a step
that meets an insertion. $\square$

**Lemma 3 under insertion.** Lemma 3 holds for a parse with insertion, with
the insertion state in the state of (I1), and the events and whether the result
holds an insertion in its outcomes. The reused iterations append no event, hold
no insertion and take no attempt, neither in the parse nor in $\mathcal{R}$, on
whatever insertion path the repetition resumes.

*Proof.* The proof of Lemma 3 uses of an iteration that its outcome in
$\mathcal{R}$ is a function $G(r)$ of its start and the text. By Lemma 4 under
insertion, the evaluation of a recorded iteration where the run resumes takes
the steps of the one on the text on which it was recorded, whatever insertion
path, activation and label the resuming repetition has, and by *Recorded
iterations* none of these steps meets an insertion. So the outcome is that
function here too, and the iteration appends no event, holds no insertion and
takes no attempt. Lemma 1 above matches the steps on the two texts as before.
The rest of the proof of Lemma 3 is unchanged: the iterations that are not
reused, the one that ends the repetition included, are evaluated in the state of
$\mathcal{R}$. $\square$

**Lemma 4 under insertion.** In a parse with insertion, let $A$ be the
evaluation in $\mathcal{R}$ of a recorded iteration $I$ on the text on which it
was recorded, and $B$ its evaluation where the run resumes. Neither reads a
growth open at its start, and $B$ takes the steps of $A$.

*Proof.* The leaders, cycles and left calls are those of the analysis with
insertion, and (S) of the proof of Lemma 4 is stated for them. A growth is one
of a leader at a level. A run is recorded and resumed only outside a lookahead,
so $A$ and $B$ start with $\lambda = 0$; their insertion states can differ. In
$A$ no step meets an insertion, by *Recorded iterations*.

If the repetition is seeded, in a rule on the cycle $C$, then as in Lemma 4 $A$
reads no current result of a growth at $r$ of a leader of $C$, whether the
growth was open when $A$ started or began within it. The argument there holds
with insertion: a round or level that took a carry repeats an evaluation that
the parse made within the iteration, whose reads (R) counted, and the calls of
inserting rules are evaluated, so that (R) counts their reads directly.

Lemma 4 compares segments that start in the same state. Here they may start in
different insertion states and different lookahead states, and two facts replace
that assumption. A segment is a part of an evaluation from the start of an
expression on.

- (a) In the seeded case, no call within $A$ at $r$ of a leader of $C$ is made
  while a growth of that leader at that level that began within $A$ at $r$ is
  open.

  To show (a), suppose that there is such a call. If the leader is not
  inserting, the call would read that growth. If it is, the current result of
  the growth holds no insertion, since no step of $A$ meets one. The call lies
  within the growth, so its $\lambda$ is at least that with which the growth
  began. By (T) it would read that growth, or a growth of the same leader and
  level at $r$ that began with $\lambda = 1$. In each case $A$ would read a
  current result at $r$ of a leader of $C$, which it does not.
- (b) Let a segment of $A$, and a segment of $B$ or of the evaluation around
  $B$, start with the same expression at the same level and at corresponding
  positions, each in any insertion state and either lookahead state. They take
  the same steps, apart from the expectations that they record, until a call of
  one of them is answered with the current result of a growth that was open when
  its segment started.

  To show (b), consider the steps up to the first at which they differ, and
  suppose that no call was answered so up to it, this step included. The steps
  before it decided alike and examined corresponding slots, which hold the same.
  No variable enters, since the element has no predicate and calls no rule that
  reads variables. By Lemma 1 of the memoization proof, (A1) and (A4), what else
  can enter the step is whether a `#missing` literal fails, whether a result
  holds an insertion, and which growth answers a call.
  - A `#missing` literal compares the same input in both, so it fails in both or
    in neither, and none fails in $A$. So up to the step none fails in $B$.
  - A result that $B$ takes up to the step was made within the segment, since it
    is not the current result of a growth open when the segment started, and an
    entry that holds an insertion answers no call. No literal failed in the
    segment, so the result holds no insertion. Neither does a result that $A$
    takes.
  - A call of a leader whose growth at its level and position began within the
    segment and is open reads that growth, in both segments. This is so by
    definition if the leader is not inserting. If it is, let the growth have
    begun with $\lambda = \mu$. The call lies within it, so its $\lambda$ is at
    least $\mu$. If it is $\mu$, the call reads the growth by (T), since no
    second growth of one leader, level and $\lambda$ begins at a position while
    the first is open. Otherwise $\mu = 0$ and the call has $\lambda = 1$. Then
    no growth of the same leader and level at the position that began with
    $\lambda = 1$ is open. It would have begun within the first growth, since
    $\lambda$ does not return to $0$, at a call that by (T) reads the first
    growth, whose current result holds no insertion. So the call reads the
    first growth by (T). The growths that
    began within the two segments correspond, and so do their current results,
    since the steps so far are the same. A call of a leader without such a
    growth begins one in both, as it is not answered with the current result of
    a growth open when its segment started.

  So the two do not differ at the step.

*A repetition that is not seeded.* By (S) neither $A$ nor $B$ reads a growth
open at its start. By (b) from the start of $I$, $B$ takes the steps of $A$.

*A seeded repetition.* By (S) and the claim on $A$ above, $A$ reads no growth
open at its start. Suppose that $B$ does. By (S) the growth is at $r$ and its
leader is on $C$. Let $G_1, \dots, G_m$ be the growths open at $r$ when $B$
starts whose leaders $L_1, \dots, L_m$ are on $C$, in the order in which they
started. They are open around an evaluation with $\lambda = 0$, so each began
with $\lambda = 0$.

1. By (b) from the start of $I$, $A$ and $B$ take the same steps up to the first
   call $x$ of $B$ that is answered with the current result of a growth open
   when $B$ started. That growth is some $G_j$, and $x$ is a call of $L_j$ at
   $r$. The corresponding call of $A$ reads no current result, by the claim on
   $A$, so it grows $L_j$ at $r$, and its first step evaluates the body of $L_j$
   with a failing seed. The call $x$ can have $\lambda = 1$, when the current
   result of $G_j$ holds no insertion; $L_j$ then grows with $\lambda = 1$ in
   $A$.
2. Compare the segment of $B$ and of the evaluation around it from the start of
   the body of $L_j$ in the current step of $G_j$, which contains $x$, with the
   first step of $L_j$ in $A$. The first starts with $\lambda = 0$ and the
   second with either state. By Lemma 2 of the memoization proof, a call in
   either segment that reads a growth open when its segment started reads one at
   $r$ of a leader on the cycle of $L_j$, which is $C$. In $A$ no call does, by
   the claim on $A$. In the first segment $x$ does, so there is a first call $z$
   that does, at $x$ or before it, and by (b) the segments take the same steps up
   to $z$. In particular the first segment inserted no token before $z$, since
   the same literal would have failed in $A$. If $z$ reads $G_j$, the
   corresponding call of $A$ is one of $L_j$ at $r$ and at that level within the
   growth of $L_j$ that $A$ began, which is open, against (a). So $z$ reads some
   $G_i$ that was open when $G_j$ started, $i < j$, and the corresponding call of
   $A$ grows $L_i$ at $r$, as in step 1.
3. Repeat step 2 with $i$ and $z$ in place of $j$ and $x$. The index decreases
   each time, and no growth at $r$ of a leader of $C$ started before $G_1$, so
   the repetition ends in the contradiction of step 2.

So $B$ reads no growth open at its start either, and by (b) from the start of
$I$ it takes the steps of $A$. $\square$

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
would fail. The repetition `x*` is seeded, but no call of the first run reads the
current result of a growth, so (R) alone would record the run. In the comparison
above, the segment of $B$ that inserts `(` before the repetition is the one that
$A$ would follow, and there `"("` fails with $\lambda = 1$. (R′) records no such
run. A Document may record only runs of at
least a minimum number of iterations, so this short example shows the mismatch
only where that minimum is at most 2.

**Attempts.** *After any history of the Document, its parse of the current
text and a parse of that text from scratch take the same attempts in the same
order.*

*Proof.* Leave out of both parses the evaluations of the calls of rules that
are not inserting, answered or not, and the iterations that the Document
reuses, which the parse from scratch evaluates. By (I1), and by Lemma 3 under
insertion, each has the same outcome in both. None of them appends an event or
takes an attempt, though a reused iteration may contain calls of inserting
rules, whose `#missing` literals all matched. None changes the environment of the evaluation around it: a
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
recovered errors defined there. That section marks all three as not
implemented and lists the work by which the implementation exceeds items 2 and
3. Item 1 is false for some grammars
([Example](#example-a-lookahead-before-a-call)). The lemmas below prove what the
specification and the implementations in the engine and in generated Go support
today:

- which calls $P$ evaluates again, in terms of the edits and the examined
  ranges of the entries that earlier parses left (Lemma 5);
- item 3, with the work that the specification lists as exceeding it kept as
  separate terms, which are zero where it does not apply (Lemma 6);
- the bound $D \le c \cdot U_0$ for every outcome but a success with
  missing-token insertion (Lemma 7);
- a bound on the removals of memo entries over a sequence of parses, which leaves
  out the indexes of chains, and a bound on the searches in recorded runs in each
  parse (Lemma 8);
- item 2, with one more term for the chunks of slots that $P$ adds to its memo, given item 1,
  the bound on $R$ that item 3 sets as
  targets, and a bound on the other terms of Lemma 6 (Corollary).

[Open Parts](#open-parts) lists what remains: for which grammars item 1 holds, the bound on $R$,
and the terms of Lemma 6 that grow with what the Document retains or that the units do not bound.

## Setting of the Cost

$P$ is a parse of a Document of the engine, on any of its three backends, or of
a generated Go parser, each as built for release. Generated Go has the memo, the
recorded runs and the trees of values of the engine, and its `ParseValue` adds
the view of the result of `Parse`, a constant. A generated TypeScript parser
works in another way, and [Open Parts](#open-parts) says what it does beyond the
bounds below. $P$ parses the current text $t$ of length $n$, with
$\hat{n} = n + 1$. Its **events** and **units** are those of [Compute
Units](../runtime/parsing.md#compute-units); $U$ is its total, the units that it
counts from the start of `Parse` to its outcome or interruption, and $U_0$ is
the total of an ordinary parse of $t$ from scratch, neither a Document nor a
stream parse, as in [Bound of a Document
Parse](../runtime/documents.md#bound-of-a-document-parse). A **unit of work** is
a step of [Work of a Document
Parse](../runtime/documents.md#work-of-a-document-parse) or a step that the
parse makes for an event. The **work** of $P$ is its units together with the
units of work of that section that it does, as [Bound of a Document
Parse](../runtime/documents.md#bound-of-a-document-parse) defines it, but for one
part: under a finite memory limit, $P$ adds up the sizes of the recorded runs that
the Document retains, and the bounds below leave these steps out. [Open
Parts](#open-parts) bounds them. A **constant** depends only on the grammar and the
backend.

The proofs rest on these assumptions, each a rule of the specification that the
lemmas take as given for the backend:

- **(W1) Work per event.** Let $\Psi$ be the search factor of $P$ ([Searches by
  Hash](../runtime/parsing.md#searches-by-hash)). Apart from the work of a
  Document, to which its stores belong with the walks to the entries that they
  replace, every piece of work of a parse is at most a constant for each event,
  with the searches by hash passing in expectation at most $\Psi$ entries and
  records each, in the sum over them, and the work of the parse is the sum of
  them over the events, as the list that begins "Every other piece of work" in
  [Compute Units](../runtime/parsing.md#compute-units) states. In particular a
  rule body is evaluated only after a call or a step of a growth, each of which
  is an event of one unit, and an evaluation of a body evaluates at most a
  constant number of expressions outside the iterations of its repetitions.
- **(W2) Document work.** The work of a Document does at most what each bound
  of [Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)
  allows, for the operation that the bound names.
- **(W3) Copied text.** The work of making texts constant is $J$
  ([Cost](../runtime/parsing.md#cost)).

The work of $P$ and its parts are expectations over the secret of the hash, and
each bound on them below is a sum over steps and searches that do not depend on
it. Where a deadline or another stop that can depend on the time of $P$
interrupts it, $U$, $R$, $D$, $J$ and the terms of Lemma 6 are those of the same
parse without that stop, whose work is at least that of $P$ ([What is outside
the claim](keyed-hash.md#setting)). No statement on the units, on the calls that
$P$ evaluates or on the errors that it publishes depends on the secret. For the
rest, (W1) and (W2) are the specification's; that the engine and generated Go
meet them is their conformance: each applies the pending edits of an entry and
refuses an entry that
lags, walks, indexes and probes the chains of the memo, shifts reused values and
resumes recorded runs, keeps the edit log, drops it at 65,536 edits and clears
the reuse state of a parse that does not complete. The proofs below cite the
rules, not the code, but for one step: *Elements that actions read* in Lemma 6
goes by the order in which the engine and generated Go count, place and copy
elements, which is one order, since one lowering makes the actions of both.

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
call from $\varepsilon$, from an entry that a store of $P$ put in its place, or
from the entry of the key that an edit kept instead of $\varepsilon$ when it joined
the entries of two positions, unless one of the following holds:

1. **An edit reaches it.** For some $i$, with $[l_i, h_i)$ the range of
   $\varepsilon$ moved by $e_1, \dots, e_{i-1}$: $h_i > a_i$, and either
   $l_i < b_i$ or the evaluation of $\varepsilon$ was not position-free (it read a
   position or its outcome has recovered errors).
2. **It lags.** $k > 128$.
3. **A transient rule misses it.** Its rule is one that only a Document
   memoizes, and the call differs from $\varepsilon$ in the assignment that
   bound a string variable of its key. An assignment of an earlier parse binds
   no variable of $P$, so this holds whenever the key of $\varepsilon$ holds one:
   $\varepsilon$ is then out of reach
   ([Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)).

So the calls that $P$ evaluates are among the calls whose key no earlier completed
parse since the last drop of the memo stored, the calls made in contexts of
growths that the memo does not answer there, and the calls whose entries fall
under 1, 2 or 3. A call that the memo answers counts one unit and its key if an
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
entries that stay; a lookup of a transient rule finds it in the same way, but
compares its string variables by the assignments that bound them
([Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)),
which is case 3.

*One entry of each key.* A chain holds at most one entry of each key, those that an
edit dropped and that stand in it still included. A store finds the entry of its key as a
lookup does, puts its own in the place of that one, in the chain and in the index, and adds
one only for a key that the chain does not hold. So a chain comes to hold two of one key
only when an edit joins two positions. Let the edit replace $[a, b)$, $a < b$, with $m$ units.

- An entry at a position strictly between $a$ and $b$ has $l < b$ and $h > a$, so
  it is dropped.
- An entry at $a$ has $l \le a < b$, so it remains only if $h \le a$, and it stays
  at $a$.
- An entry at $b$ has $h \ge b > a$, so it remains only if $l \ge b$ and its
  evaluation was position-free, and it moves to $a + m$.

So the edit joins two positions only when $m = 0$, and they are $a$ and $b$. An
insertion, $a = b$, joins none. The edit is applied at once to the entries at $a$
and at $b$, so those that it drops, and those that an earlier edit dropped there,
leave the chain. Of two entries of one key that remain it keeps one, by the join rule of (E).

*What a joined entry answers.* Let $\varepsilon$ be one of two entries that an edit joins so.
By *Joined entries* in Lemma 2 both evaluations examined no slot and read no position, and
both have the same outcome. The one that is kept accounts for every edit up to this one, so it
lags no earlier than $\varepsilon$ would. Both have an empty range at their position and are
position-free, so a later edit keeps or moves the one exactly when it would the other. The kept
one was computed outside a lookahead if either was, so it answers every call outside the
contexts of growths that $\varepsilon$ answers. By induction on the edits that join entries to the
one that stands for $\varepsilon$, a lookup of the call finds $\varepsilon$ or an entry that
answers the call in its place, unless 1, 2 or 3 holds.

Outside every context of growths a lookup does not look at the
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
there ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). An
entry that an edit kept of two records the leaders of both, so it answers there every call that
either would have answered.

## Lemma 6 (Work Beyond the Units)

Let $P$ be a parse of a Document as in the [setting](#setting-of-the-cost), in
either position unit, with
or without the recording of expectations and with or without missing-token
insertion, made by `Parse` without change notifications, that completes, ends
in a syntax error or a run-time error of an action, or is interrupted, its work
counted up to its outcome or interruption. The capture of a `Snapshot` and the
comparison of change notifications lie outside the bounds
([Bound of a Document Parse](../runtime/documents.md#bound-of-a-document-parse)).
Let $X_{\text{chain}}$ be the work of removing the entries that lag
or are out of reach that its lookups and stores meet, of building and probing the
indexes of chains and of
the walks of its stores beyond the first 32 entries of a chain; $X_{\text{search}}$ the steps that
its repetitions take along the trees of the recorded runs that they resume, to find the ends of the
iterations that they reuse and the iteration at which a run resumes after the edit, and to join
the reused iterations with the new ones; and $X_{\text{slots}}$ the work on the slots of
its memo table, which finds, makes, moves and packs them. Then the work of $P$ is at most

$$c \cdot \Psi \cdot (U + R + D + J) + X_{\text{chain}} + X_{\text{search}} + X_{\text{slots}}$$

for a constant $c$. The first two terms are work that the list after "Until the
bounds are implemented" in
[Bound of a Document Parse](../runtime/documents.md#bound-of-a-document-parse)
names for the engine and generated Go; each is zero where its work does not arise. Lemma 8 bounds the second. The third
is bounded in [Slots of a Document's Memo](linear-cost.md#slots-of-a-documents-memo).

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
the $R$ reused iterations; or a walk of a run site or a skip run that takes a
record with an iteration that advanced, which counts at least one, for the record
or for its key ([Compute Units](../runtime/parsing.md#compute-units)). A walk of a
scan site takes a record only after its terminals have advanced. Within one body evaluation the
repetitions that contain a step are nested, one of each depth at most, and the
step lies in at most one iteration of each, so each unit and each reused
iteration is charged by at most one iteration of each depth. With $N_j$ the units
and reused iterations charged by iterations of depth $j$, so that
$\sum_j N_j \le d \cdot (U + R)$, the iterations of depth $j$ are at most the
$N_j$ charged ones, plus one last iteration for each entry:

$$I_j \le N_j + E_j \le N_j + b \cdot I_{j-1}.$$

By induction on $j$,
$I_j \le \sum_{i \le j} b^{j-i} N_i + b^j A$, and summing over
$1 \le j \le d$ with $B = \sum_{k=0}^{d} b^k$,
$I \le B \cdot (d \cdot (U + R) + A) \le B (d + 1) \cdot (U + R)$.

*Events and their work.* By (W1) the work of the parse other than that of the
Document is at most a constant for each event, with at most
$c \cdot \Psi \cdot U$ for the searches by hash in sum, and the evaluations of
bodies, the retries, the entries of lookaheads and the examinations of the input
are at most a constant for each body evaluation and each iteration, so at most
$c \cdot \Psi \cdot (U + R)$.

*Edits applied.* A lookup applies edits only to the entry that it returns as
the entry of the key of its call, and a store only to the entry that it finds
under its key; the entries that a lookup passes in a chain are compared, and
tested for lag, which is a constant each, but not brought up to date
([Reuse](../runtime/documents.md#reuse); in the engine and in generated Go no
other step of a parse applies edits to an entry). An entry found to be dropped stays in its slot, and
each later lookup that finds it applies its edits again until a store replaces
it, but each application ends at 128 edits by the rule on lag, one unit each by
(W2). There is at most one lookup and one store for each call and step, so these
come to at most $256\,A$, however often an entry is found again.

*Chains.* A lookup compares at most 32 entries that stay before it goes on to the
index, and a store walks as its lookup does; a comparison costs at most a constant plus the
length of the key of the call, which the call counts as units when an ordinary
parse memoizes its rule, and a constant for each variable of a transient rule.
So these come to at most $c \cdot U$. The rest of the work on chains is
$X_{\text{chain}}$.

*Shifts.* By (W2) a lookup that returns an entry whose value an edit shifted
places the value under one shift, at one unit, once, after which the entry
accounts for every pending edit; there is at most one lookup for each call and
step, so these come to at most $A$. A run places the values of all the recorded
iterations that it reuses after the edit under one shift, at one unit, so at most
$R$ in all. A shift visits no node of the value and replays no edit for one.
So the shifts come to at most $U + R$.

*Elements that actions read.* An action reads a member of a shifted node at one
shift, a constant, which is work of (W1). To **place** an element of a shifted
list, or a child of a shifted node, is to find it and to put it under one shift.
In the list of a run that reused iterations, which is held as a tree, finding an
element takes a descent of at most a constant number of levels, since the
iterations of a repetition are at most one more than the units of the text,
fewer than $2^{32}$ ([Default Limits](../runtime/parsing.md#default-limits)).
Opening a list or a node to read its elements, and taking its length, place
none. An evaluation of an operation that reads elements does a constant amount
of work apart from its visits and copies, which is work of (W1). Its visits and
copies are paid as follows, whether it reaches its end or not.

- *An index* places the one element that it takes.
- *A visit.* `map`, `filter`, `foldl`, `foldr` and a cast go through the
  elements one by one, from either end. They find the first one by a descent and
  each other one from the one before, in all by at most a constant number of
  steps for each element. At each element they first count the unit of the visit
  and then place the element. A cast to a type whose elements every value fits,
  as `[]_`, visits none, and one to a tuple type of another length none either.
  So an evaluation places at most as many elements as it has counted units of
  visits. Where the function fails at an element, a `filter` gets a value that
  is no Boolean, a cast meets an element that does not conform, or a limit or a
  cancellation ends the parse, no element after that one has been placed. A
  `map` that only takes a field of each element counts two units for each of
  them and then copies the fields.
- *A copy.* `concat` evaluates all its arguments and checks that each is a list
  before it copies the first element. It counts a unit for each element of its
  result as soon as it has copied the last. Between the first copy and that
  count it evaluates nothing, makes no check that can fail and observes neither
  a limit nor the context, so no evaluation ends there. A count is part of $U$
  also when it is the one that passes the limit, since the units are added
  before the limit is compared. So every copied element is paid by a unit.
- *A copy in parts.* Where each argument of a `concat` is a `list`, a `map` or
  such a `concat` again, the parser can write their elements to the result as it
  evaluates them, one argument after the other, and a later argument can then
  fail. But each element written is paid by then: a `map` counts before it
  writes, as above, and a `list` writes at most a constant number for each
  evaluation, by the text of the grammar.

So the elements that $P$ places and copies come to at most a constant times $U$,
and a constant for each evaluation of an operation, which is work of (W1).

*Runs.* By *Runs* in the proof of
[Lemma 12 of Linear Cost](linear-cost.md#lemma-12-document-units), which uses no condition
on the grammar, an evaluation of a repetition that evaluates $v$ iterations, takes over a record of
$M$ and ends with $m$ does at most a constant times $v + 1$ for its new
iterations, and at most a constant for each level of a tree for the at most two spans, the at most
$2(v + 3)$ searches and the at most three cuts and three joins of the iterations and as many of the list.
The steps along the trees are $X_{\text{search}}$; the others, the merges of the
expected items and the shifts among them, are at most a constant times $v + 1$. With at most
$b (A + I)$ evaluations of repetitions, they come to at most
$c \cdot (I + A) \le c \cdot (U + R)$. The values of the new iterations grow the stack of values
as in any parse, which is work of (W1), and a resumed run asks for no room for
the values of its record.

*Decoding.* In `Bytes` positions, decoding a character does at most three units
of work beyond the examination of the input that the parse makes for it, so at
most three for each examination, which the events above bound.

*Diagnostics and texts.* Publishing the recovered errors copies each error, its
expected items and its messages; an error lists each expected item and each
message at most once ([Syntax Errors](../runtime/parsing.md#syntax-errors)), so
the copies come to at most $c \cdot D$. Some stores of a
Document take the recovered errors of the result without counting a unit
([Compute Units](../runtime/parsing.md#compute-units)). By
[Lemma 14 of the linear cost proof](linear-cost.md#lemma-14-shared-recovered-errors) all the takes
of $P$ come to at most the errors recorded, the lists recorded and the takes, each of which belongs
to an event, so to at most $c \cdot U$. Making texts constant takes $J$ by (W3).

*Slots.* The work on the slots is $X_{\text{slots}}$.

*End of the parse.* At its end the parser clears the slots of the stack of
repetition values that still hold values, so that the Document keeps no node of
the parse. Every truncation of that stack clears the slots that it drops, so
these are the slots that the parse pushed and did not take off, at most one for
each push, which is work of (W1) and the runs above; the capacity that earlier
parses left is not touched
([Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)).
A parse that does not complete drops its memo entries and runs
([Interruption](../runtime/documents.md#interruption)); the parser replaces the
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
not named by that table; the engine and generated Go return only the error of the
interruption, as they do for an exhausted limit, so $D = 0$ there too,
which the lemma takes as
a property of them. These cases hold with or without insertion.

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

## Lemma 8 (Retained Work Over a Sequence of Parses)

Write $X_{\text{chain}} = X_{\text{removed}} + X_{\text{index}}$, where
$X_{\text{removed}}$ is the number of entries that the walks of a parse remove
because they lag or are out of reach, and $X_{\text{index}}$ is the rest: the
work of building and probing the indexes of chains and the walks of stores
beyond the first 32 entries. Let $P_1, \dots, P_m$ be consecutive parses of
one Document, each as in Lemma 6, that follow its creation or the last drop of
its memo entries and run records. None of them but possibly $P_m$ drops these.
Write $U_j$, $R_j$ and so on for the quantities of $P_j$, and let $M_j$ be the
greatest number of iterations of a record that $P_j$ resumes, or $0$ if it resumes none. Then

$$\sum_{j=1}^{m} X_{\text{removed}, j} \le c \cdot \sum_{j=1}^{m-1} U_j$$

and, for each $j$,

$$X_{\text{search}, j} \le c \cdot (U_j + R_j) \cdot \log_2 (M_j + 2)$$

for a constant $c$, however many edits lie between the parses and whatever they
replace.

The logarithm stands for the levels of the tree that holds a record. A text has
at most $2^{31} - 1$ units ([Default Limits](../runtime/parsing.md#default-limits)), and a tree
of at most $2^{31}$ iterations has at most 9 levels. On that ground alone
$X_{\text{search}, j}$ is at most a constant times $U_j + R_j$, as the searches of
[Slots of a Document's Memo](linear-cost.md#slots-of-a-documents-memo) are a constant each; without
the limit on the text the logarithm stays.

The bound leaves out $X_{\text{index}}$, which no such sum bounds
([Example](#example-work-for-earlier-texts)). The argument is that of
[Lemma 12 of Linear Cost](linear-cost.md#lemma-12-document-units) over a sequence of
parses, which bounds the same work in the parameters of the grammar and the
length of the texts; here the bound is in what the parses count and reuse.

*Proof.* *Removed entries.* An entry that a walk removes leaves its chain for good, so it
is removed once. No edit adds an entry: it moves, keeps or drops those that are
there. So each removed entry was stored by a parse of the sequence. It was not
stored by the parse that removes it, since no entry starts to lag or goes out of
reach during a parse
([Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)).
A store follows the evaluation of a call or a step of a growth, or places the
seed of a growth, so $P_i$ stores at most a constant times $A_i \le U_i$
entries, with the $A$ of the proof of Lemma 6. So the entries removed in all the
parses number at most $c \cdot \sum_{i<m} U_i$.

*Searches.* By *Runs* in the proof of Lemma 6, an evaluation of a repetition
that evaluates $v$ iterations and resumes a record of $M$ follows at most a constant times
$v + 1$ paths of trees, each of a part of the record or of its own iterations.
The levels of the first are at most a constant times $\log_2 (M + 2)$. The levels of the trees of its
own iterations add at most a constant times
$v + 1$, and those of the new record of $m$ iterations at most
$\log_2 (m + 2) \le \log_2 (M + 2) + v + 1$, since $m \le M + v$. So its steps along trees are at most a
constant times $(v + 1) \log_2 (M + 2)$. With the $A$, the $I$ and the $b$ of the proof of Lemma 6,
the evaluations number at most $b (A + I)$ and their iterations $I$, and that
proof shows $A + I \le c \cdot (U_j + R_j)$. $\square$

With Lemma 6 and the bound of
[Slots of a Document's Memo](linear-cost.md#slots-of-a-documents-memo), the work
$W_j$ of the parses satisfies

$$\sum_{j=1}^{m} W_j \le c \cdot \sum_{j=1}^{m} \Psi_j \Big( (U_j + R_j) \log_2 (M_j + 2) + D_j + J_j + \frac{\hat{n}_j}{512} \Big) + \sum_{j=1}^{m} X_{\text{index}, j}.$$

So the removals cost at most a constant factor over the life of
a Document, paid by the parses that stored the entries, and the searches at most the
logarithm in each parse, paid by what that parse evaluates and reuses. The term $X_{\text{index}}$ is zero in
a parse in which no chain comes to hold
more than 32 entries that stay, those that the parse stores included. Otherwise it is not paid in this way, since
an index belongs to one parse, and each parse that needs it passes the same entries again to
build it. The hashes of their keys are paid: an entry whose key holds the values of variables keeps
its hash once an index or an edit has read it, so such a key is hashed at most once for each entry
that a parse stored, and the hash of a key without values takes a constant number of steps, which
the pass over the entry includes. A store that walks a long chain is not paid in this way either.

For the removals no bound of one parse follows: one parse can remove all the entries that
earlier parses stored.

## Corollary (Work of a Document Parse)

Let $P$ satisfy Lemma 6, and let $\hat{n}$ be one plus the length of its text.
Then its work is at most $c \cdot \Psi \cdot (U + R + D + J + \hat{n} / 512)$
wherever $X_{\text{chain}}$ and $X_{\text{search}}$ are each at most a constant
times $\Psi \cdot (U + R)$. By Lemma 8 this holds of $X_{\text{search}}$ in every parse, on the
ground of the limit on the text. It does not hold of $X_{\text{chain}}$ in every parse
([Example](#example-work-for-earlier-texts)). This bound is item 3 but for the
term in $\hat{n}$. If in addition $U \le c \cdot U_0$ and $R \le c \cdot U_0$,
then the work is at most $c \cdot \Psi \cdot (U_0 + J + \hat{n} / 512)$, which
is item 2 but for that term, for every outcome but a success with missing-token
insertion, and at most $c \cdot \Psi \cdot (U_0 + D + J + \hat{n} / 512)$ for
that one.

*Proof.* By [Slots of a Document's Memo](linear-cost.md#slots-of-a-documents-memo),
$X_{\text{slots}}$ is at most a constant times $A + \hat{n} / 512 + 1$, with the $A$ of the
proof of Lemma 6, so $A \le U$, and $U \ge 1$ for the start call. With the hypothesis on the other two terms, Lemma 6
gives the first bound.
Substituting the hypotheses, and Lemma 7 for $D$, with $U_0 \ge 1$ for the
start call, gives the second. $\square$

## Open Parts

The cost of a Document parse is not proved in full. These parts are open, each
named by the item of
[Bound of a Document Parse](../runtime/documents.md#bound-of-a-document-parse)
that needs it.

- **Item 1, $U \le U_0$.** It is false for some grammars: in the [example
  below](#example-a-lookahead-before-a-call) $U$ is nearly twice $U_0$. It is open for which
  grammars it holds, and no bound on $U / U_0$ is shown here. Lemma 5 shows which calls $P$
  evaluates again, and each call that a kept entry answers counts at most what its evaluation
  counts. But how often $P$ evaluates a call also depends on state that $P$ builds during the parse
  and that differs from that of the parse from scratch: the entries that it stores, the records of
  run sites and scan sites, which a site keeps only once its walks in the same parse have turned it
  hot ([Run Sites](../runtime/parsing.md#run-sites)), the results kept in contexts of growths, which
  a Document compares together with their examined ranges ([Evaluations of
  Rules](../runtime/parsing.md#evaluations-of-rules)), and the [threshold
  entries](../runtime/parsing.md#threshold-entries), which the parse from scratch keeps and a
  Document does not, so that $P$ can evaluate a threshold rule again under another assignment of an
  equal string. A walk inside a call that a kept entry answers in $P$ does not count toward turning
  its site hot, so a later walk of that site may be evaluated in $P$ where the parse from scratch
  takes a record, though the walk that $P$ skipped counted at least as much in the parse from
  scratch where the two walks start at one position. A result that $P$ makes inside a lookahead
  answers no call outside one, which is what the example uses. A proof needs a simulation of the
  parse from scratch by $P$ that bounds these effects, or rules of the specification that exclude
  them. So does one for the first parse of a Document. It stores every evaluation and memoizes the
  transient rules, where the ordinary parse defers the first memoization of a rule at a position
  ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)), which makes it count less,
  but it also compares the growing results of left recursion with their examined ranges, which can
  make it reuse less, and its store of a first evaluation takes the recovered errors at a unit for
  each entry, where the ordinary parse may make no store, so it can count more.
- **$R \le c \cdot U_0$.** Shown by item 3 only where the parse from scratch evaluates
  each iteration that $P$ reuses or copies it as a suffix copy; where a record of its
  own or a threshold entry lets the parse from scratch take an iteration in another way,
  it is not shown, and it fails without the conditions for linear cost ([Counterexample
  of Document Reparse Cost](document-reparse.md#counterexample-reused-iterations)).
- **The terms of Lemma 6.** $X_{\text{chain}}$ grows with the entries that
  earlier texts left at a position, and is not at most a constant times $U + R$ in every parse
  ([Example](#example-work-for-earlier-texts)). $X_{\text{search}}$ grows with the logarithm of the
  recorded iterations, which only the limit on the text bounds (Lemma 8). Over a sequence of parses the
  removals are at most a constant times the sum of $U$ (Lemma 8); the indexes and the walks of stores along
  long chains are not. $X_{\text{slots}}$ does not grow with what earlier
  texts left: by [Slots of a Document's Memo](linear-cost.md#slots-of-a-documents-memo)
  it is at most $c \cdot (U + \hat{n} / 512 + 1)$, since the calls and the steps of growths
  number at most $U$. The part in $\hat{n}$ is the chunks of slots that the parse adds
  where its stores pass those of earlier parses. No constant times $U + R + D + J$ bounds it, so
  item 3 fails for the engine and generated Go by that part, which the corollary carries as a term of its own. An example is

  ```text
  @start
  rule main = r "c" s $$
  rule r = "a"* "b"
  rule s = "d" / "e"
  ```

  with the text of $N$ times `a` and then `bx`. Its parse fails at the `x` and stores entries at position 0 only.
  After the edit that replaces `x` by `cd`, the entry of `r` answers its call, since `r` examined nothing behind
  the `b`. The parse then stores the result of `s` at $N + 2$, for which it adds the chunks of about $N$
  positions, one for each 2,048. Its units are a constant, and it reuses no iteration, publishes no
  error and copies no text. The parse from scratch counts a unit for each `a`, so this is no example against item 2.
- **Memory limit.** Under a finite memory limit, $P$ adds up the sizes of the recorded
  runs that the Document retains before it parses, in at most two steps for each
  record ([Work of a Document
  Parse](../runtime/documents.md#work-of-a-document-parse)). No unit counts these
  steps, and the setting leaves them out of the work that Lemma 6, Lemma 8 and the
  corollary bound. With $N$ the number of these records they are at most $2N$, and a
  record has at least 16 iterations, so at most an eighth of the iterations that the
  records hold. No constant times $U + R + D + J$ bounds $N$: a parse of an unchanged
  text that the entry of the start rule answers evaluates and resumes no repetition,
  and adds up the sizes of all the records. A parse without a finite memory limit,
  the default, does not take these steps.
- **Generated TypeScript.** Its Documents are outside Lemma 6, and so are builds
  of the engine and of generated Go that copy reused values for comparison. A
  generated TypeScript parser holds lists and recorded runs as arrays and cannot
  put a value under a shift. By [Work of a Document
  Parse](../runtime/documents.md#work-of-a-document-parse) a parse therefore
  does this work that no unit counts, whatever number of edits it follows:

  - *Moved values.* It copies each value that it reuses at another position, of
    a memo entry or of a recorded iteration. It does so once for each, since the
    entry then keeps the copy and a record is resumed across an edit once. Let
    $V$ be the sum, over these values, of the nodes that the value reaches with
    their children and fields, a node that two of the values reach counted for
    each. The copies take at most a constant times $V$.
  - *Lists and records.* A resumed run that matched makes the array of its whole
    list and that of its whole record, in a constant number of steps for each
    iteration, reused or evaluated. With the $I$ of Lemma 6 this is at most a
    constant times $R + I$, so at most a constant times $U + R$, which item 3
    allows.
  - *Searches.* It looks for the iteration at which a run resumes after the edit
    by passing the iterations of the record, each at most twice. These come to
    at most a constant times $G$, the number of the recorded iterations of the
    records that the parse resumes across an edit.
  - *Typed values.* `parseValue` converts the whole result of the parse after each
    parse, reused values included, in at most a constant times the number of the
    distinct nodes that the result reaches with their children and fields. `parse`
    does not.

  No constant times $U + R + D + J$ bounds $V$: one value reused after an edit
  can hold the tree of almost the whole text. Neither does one bound $G$, since
  the run need not reuse the iterations that it passes. Nor does one bound the
  conversion, since a parse that reuses almost the whole tree by one entry still
  converts all of it. Under a finite memory limit, such a parser also takes one step for
  each chunk of the slots of its memo, beside those for the records.

### Example (a Lookahead Before a Call)

A Document parse after edits can count more units than a parse of its text from
scratch. Let `T` stand for one string literal of $W$ letters `t` in

```text
@start
rule main = s* $$
rule s = "A" "." o ";" / "B" "." (o "!" / &x:k k ";")
rule o = k
rule k = T e
rule e = "q"?
```

Take a Document whose text is 100 segments `B.T;`, with the letters of the
literal for `T`. Parse it, replace each `B` by `A` in an edit of its own, parse,
replace each `A` by `B` in an edit of its own, and parse again. That third parse
is $P$.

The second parse calls `o` in each segment. The entry of `o` answers, so that
parse finds it and makes no call of `k`. At the third parse the entry of `o` lags
behind by 100 edits and answers. The entry of `k` lags behind by 200, more than
the 128 of the rule on lag ([Reuse](../runtime/documents.md#reuse)), and is
absent. In each segment `k` is then called twice at the start of `T`:

| Call of `k` in the second alternative of `s` | Parse from scratch | $P$ |
|:--|:--|:--|
| within `o` | evaluated | not made, the entry of `o` answers |
| in the lookahead | answered | evaluated |
| after the lookahead | answered | evaluated |

$P$ evaluates `k` after the lookahead again, since a result computed inside a
lookahead answers only the calls inside one
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). The result
that the parse from scratch computes within `o` is computed outside every
lookahead and answers both. The capture `x` makes the lookahead call `k` itself:
in `&k` the value is not used, so the call evaluates the value-free twin of `k`,
which has an entry of its own in both parses.

The second evaluation of `k` in each segment is what exceeds $U_0$. The three
backends of the engine, generated Go and generated TypeScript all count 20,902
units for $P$ at $W = 100$ and 80,902 at $W = 400$. The three backends of the
engine count 11,104 and 41,704 for the parse from scratch. For each letter of
`T` that is 200 units against 102. The table holds of the parse from scratch in
every segment but the first. There the evaluation of `k` within `o` leaves no
result, as the first of a rule at a position can, and that parse evaluates all
three calls. So the ratio tends to $200/102$ as $W$ grows.

### Example (Work for Earlier Texts)

One parse can do work that grows with what earlier parses left, while its units
and the iterations that it reuses stay constant. So $X_{\text{chain}}$
is not at most a constant times $U + R$ in every parse. Where the text left is short, the parse from
scratch is cheap too, so items 2 and 3 of the bound
both fail by this work. The term $X_{\text{search}}$ does not grow in this way, but with the logarithm.

*Searches.* Take

```text
@start
rule main = ([ab] [ab])* [ab]? $$
```

and a text of $2n$ letters. Parse it, delete the first letter and parse again. Each iteration of the
second parse then starts where no recorded one does, so each of them
searches the record of $n$ iterations and fails, by a path from the root of its tree: about $n$ times the
levels of the tree, for at most a constant times $n$ units and no reused
iteration. So but for the limit on the text no constant times $U + R$ bounds $X_{\text{search}}$, and
the logarithm in Lemma 8 is needed.

*Indexes.* Take

```text
var v int = 0
@start
rule main = y* f " "* $$
rule y = &(n:"x" {v := $n.Start} "x"* f) "x"
rule f = {v >= 0} "." [ab]
```

and the text of $n$ letters `x` followed by `.a`. Each `y` calls `f` at the `.`
under another value of `v`, so the first parse leaves an entry of `f` for each
letter there. Delete all letters but the last in one edit and parse again. The
entries stay, since the edit lies before what they examined, and a call of `f`
that does not find its key among the first 32 builds the index of them all.
At $n = 4000$ this parse
counts 7 units, reuses 2 results, puts 4,001 entries into the index and hashes 3,971 keys. At
$n = 1000$ it puts 1,001 entries there and hashes 971 keys, with the same units and reuse.

An index belongs to one parse, so each later parse that needs one passes the same
entries again to build it. It does not hash their keys again, since each of these entries, whose key
holds the value of `v`, keeps its hash.
After the parse above, insert a letter `x` before the `.` and parse,
then delete it and parse, 300 times. At $n = 4000$ each of these 600 parses counts 7 or 12
units, puts 4,000 entries into its index and hashes at most 4 keys. All 602 parses together,
the first of the long text included, count 45,702 units, and the parses after the first
put 2,404,001 entries into indexes. They and the edits hash 5,771 keys. The entries do not come to
lag, since an edit at the position of an entry that stays brings it up to date.
With a space inserted and deleted at the end of the text instead, the entries
lag after 128 edits, a parse removes them, and no later parse builds an index: those after the
first put 512,128 entries into indexes in all. So no constant times the sum of $U + R$ bounds the sum of
$X_{\text{index}}$, which is why Lemma 8 leaves it out.

*Stores.* Replace instead the `a` of the long text by `b`, and parse again. Every
call of `f` is evaluated again, and its store walks the chain up to the entry
that it replaces. At $n = 4000$ this parse counts 39,995 units, as many as the
parse from scratch, and passes 8,005,504 links; at $n = 2000$ it counts 19,995
and passes 2,002,504. So here $X_{\text{chain}}$ grows with the square of $U$.

*Removals.* Take the Document of the index example after its first parse, make 130
edits that insert and delete a space at the end, and then the same deletion. The
entries now lag, and the next parse removes them. At $n = 4000$
it counts 11 units, reuses nothing and removes 4,001 entries. That happens once for each
entry, as Lemma 8 says.
