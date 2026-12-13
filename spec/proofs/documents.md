# Documents

Arata Furukawa · Last revised 2026-12-13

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
on the text at hand, outside the missing-token mode: a Document with a
missing-token limit keeps no result that depends on insertions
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

A run of the record may hold iterations that its walk took from the record
of a run site or a scan site, or that the document reused within its walk
([Records of sites](../runtime/documents.md#reuse-model)). Their starts, ends
and values are those of evaluations of the element: by
[Lemma 1 of the Run Sites proof](run-sites.md#lemma-1-exactness), and of the
Skip Runs proof for scan sites, a taken record gives what the rest of the walk
gives, iteration by iteration, and by this lemma applied to the earlier run, a
reused segment gives what evaluating it gives. For each of them the record
holds the farthest failure, the expected items and the range of the whole rest
of its run from its start, which contain those of the iteration, as a hull and
under $\cdot$. Such an iteration is reused only together with every recorded
iteration after it, since the range of each later one is contained in its
range: in part 1 only when the range of the whole rest ends at or before $a$,
and in part 3 only when it lies at or after $b$. The farthest failure and the
expected items of the rest are then exactly what the reused iterations from it
on record in $\mathcal{R}$, and $\cdot$ is idempotent on a record and one
that it contains, so reusing them records into the enclosing evaluation what
the iterations record, and a range that contains theirs. The rest includes the
failure of the iteration that ended the walk, which part 4 evaluates again and
which records the same failure there.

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

The statistics of a parse and the identity of nodes are not part of the outcome,
and a parse changes no node that an earlier parse returned
([Parsing](../runtime/documents.md#parsing)), so the trees of earlier parses do
not enter it.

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
- item 2 given item 1 and the bound on $R$ that item 3 sets as a target
  (Corollary).

The engine places a reused value under a shift and visits none of its nodes, so
$M = 0$ for $P$
([Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)).
[Open Parts](#open-parts) lists what remains: item 1, the bound on $R$, and the
terms of Lemma 6 that grow with what the Document retains.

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
  is an event of one unit, and an evaluation of a body evaluates at most a
  constant number of expressions outside the iterations of its repetitions.
- **(W2) Document work.** The work of a Document does at most what each bound
  of [Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)
  allows, for the operation that the bound names.
- **(W3) Copied text.** The work of making texts constant is $J$
  ([Cost](../runtime/parsing.md#cost)).

(W1) and (W2) are the specification's; that the engine meets them is its
conformance: it applies the pending edits of an entry and refuses an entry
that lags, walks, indexes and probes the chains of the memo, places reused
values under shifts and resumes recorded runs, keeps the edit log, drops it at 65,536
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

Let $P$ be a parse of a Document of the engine, in either position unit, with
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

for a constant $c$; $M$ is $0$ for $P$. The three terms are the work that the list after "Until the
bounds are implemented" in
[Bound of a Document Parse](../runtime/documents.md#bound-of-a-document-parse)
names, apart from the generated TypeScript runtime, which the lemma does not
cover; each is zero where its work does not arise.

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

*Shifts.* By (W2) a lookup that finds an entry whose value an edit shifted
places the value under one shift, at one unit of work, once, and visits no node
of it; a run places one for each recorded iteration that it reuses after the
edit. A lookup belongs to a call, which counts a unit, and those iterations are
among the $R$ that $P$ reuses, so the shifts come to at most $U + R$. A read of
a member or an element of a shifted value is work of the action or the predicate
that reads it, which (W1) bounds.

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

## Lemma 8 (Calls Evaluated No More Often)

Let $P$ be a parse of a Document of its text $t$ that completes, without
missing-token insertion and without a drop of what the Document retains for its
memory limit, and let $O$ be the ordinary parse of $t$ from scratch whose units
are $U_0$. Every call of $P$ and of $O$ is the counterpart of a call of the
reference parse $\mathcal{R}$ (Theorem), so a call has a **place**: the node of
$\mathcal{R}$ that it is the counterpart of. Call a call **independent** when it
reads no growth open at its start, and let its **class** be its key with its
lookahead state. Call a piece of evaluation of a parse **expanded** when the
parse evaluates it rather than answering it: the evaluation of a call, an
iteration of a repetition, a step of a growth. Then every expanded evaluation of
an independent call of $P$ that lies within no iteration of a repetition and
no growth has its place expanded in $O$ too. So the
identity on places maps the expanded evaluations of such calls of $P$
injectively to those of $O$, keeps the class, and an evaluation $x$ of $P$ and
its image make the same calls, each with the same class, in the same order,
outside the iterations of repetitions, the walks of sites and the growths
within them.

*Proof.* By [Lemma 1 of the memoization proof](memoization.md#lemma-1-context),
an independent call's evaluation in $\mathcal{R}$ is a function of its class
and the text, and by the Theorem and the memoization theorem each parse
evaluates an expanded call as $\mathcal{R}$ does, apart from the calls within
it that the parse answers, which it still makes. So two expanded evaluations of
one class make the same calls in the same order, outside the pieces that a
parse can answer or take whole (iterations that a run resumes, walks that take
records, steps that a context keeps). Of two lookahead states, an entry stored
outside every lookahead answers the calls of its key in both and an entry
stored within one answers those within one
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)), so
answering is transitive: an entry that answers a call of class $\kappa$ answers
every call that an entry of class $\kappa$ answers.

*Closure.* Say that an entry **covers** a class $\lambda$ when the evaluation
of its class in $\mathcal{R}$ makes, at some depth, a call of class $\lambda$ of
a rule that an ordinary parse memoizes, outside the growths within it. At every
moment of $P$, every entry that a lookup of $P$ would return answers, with each
class that it covers, an entry that a lookup of $P$ would return too. For an
entry that $P$ stores this holds when it stores it: the evaluation evaluated or
answered each call within it, outside the iterations that it took from records
or resumed, and stored the result of each one that it evaluated
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)); an
iteration taken from a record or resumed was evaluated by an earlier walk or
parse at the same position, with the same calls (Lemma 1 of the
[Run Sites](run-sites.md#lemma-1-exactness) proof, Lemma 3), and the entries of
those calls are covered by induction on the order in which the entries were
stored, across the parses since the last drop of the memo. Within a parse that
completes without the memory limit no entry leaves the memo, and a store never
narrows what the entry of its key answers (the proof of Lemma 5). Between
parses an entry leaves only by an edit that reaches it (case 1 of Lemma 5) or
with the whole memo. The range that an evaluation examines contains the ranges
of the calls within it and those of the records it takes, and an evaluation is
position-free only if the calls within it are
([Reuse Model](../runtime/documents.md#reuse-model)), so an edit that drops the
entry of a covered class drops the covering entry too. An entry of a transient
rule may miss its lookup (case 3 of Lemma 5), and the covered classes are of
rules that an ordinary parse memoizes for that reason.

*Places.* Let $x$ be an expanded evaluation, as in the statement,
of a call of $P$ at place $n$, and let the claim hold for the places before $n$
in the order of $\mathcal{R}$. The piece of $P$ that makes the call is the
expanded evaluation of a call above it, at a place before $n$ and within no
iteration or growth either, so by induction $O$ evaluates that call and makes
the call at $n$ too. If the rule is
transient, $O$ evaluates every call of it. Otherwise, let $O$ answer the call
at $n$: from an entry that $O$ stored at a place $m$ before $n$, whose class
$\mu$ answers that of $n$. If $P$ makes a call at $m$, it evaluates it and
stores an entry of class $\mu$, or answers it from an entry, and either answers
the call at $n$ by transitivity, as no entry leaves the memo of $P$. If $P$
makes no call at $m$, then $P$ answers a call at a place $a$ above $m$ from an
entry, or takes an iteration above $m$ from a record or resumes it, whose
evaluation in $\mathcal{R}$ makes the call at $m$; by *Closure* an entry of $P$
answers $\mu$ from then on, and so the call at $n$. Either way $P$ answers the
call at $n$, against the choice of $x$. $\square$

The same argument fails if an entry can leave the memo while an entry that
covers it stays: a parse that answers the covering entry and later evaluates a
call that the covered entry would answer evaluates where the parse from scratch,
which evaluated the covering call and stored the covered entry, answers. A rule
that made an entry absent once it lagged behind a number of edits, counted from
the parse that stored or last found it, did that, since finding an entry does
not find the entries that it covers.

So for the units that a parse counts outside the iterations of the walks of
sites and outside the growths, Lemma 8 gives $P$ at most those of $O$: an
expanded evaluation counts the events of its body and the call and key of each
call that it makes, answered or not, which are the same in $x$ and its image, and
a call that is answered counts its call and key in both. A run that $P$ resumes
only leaves iterations out. What remains of item 1 is the walks and the growths
([Open Parts](#open-parts)).

## Corollary (Work of a Document Parse)

Let $P$ satisfy Lemma 6. Then its work is at most
$c \cdot (U + R + D + J)$, with $M = 0$, wherever $X_{\text{chain}}$,
$X_{\text{search}}$ and $X_{\text{slots}}$ are each at most a constant times
$U + R$, which is item 3. If in addition $U \le U_0$ (item 1) and
$R \le c \cdot U_0$, then the work is at most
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

- **Item 1, $U \le U_0$.** Lemma 8 shows it for the units outside the
  iterations of repetitions and the growths: every call that $P$ evaluates
  there, the parse from scratch evaluates at the same place, with the same
  events. Two parts remain.

  *Walks.* Every site of $P$ is hot from the start and every walk records from
  its first iteration, so $P$ evaluates the element at a slot at most once by
  walks without values before a walk with values records it and once by walks
  with values, besides the iterations up to the minimum and the last iteration
  of each walk, and the parse from scratch evaluates it at least as often as the
  first two walks that cover the slot. That the evaluations then compare slot
  by slot, with *Closure* in the proof of Lemma 8 for the walks within calls
  that $P$ answers, is not written out. The copies do not compare: a walk that takes a record after its own iterations counts
  one unit for each element of the suffix, and one that takes it at its start
  counts none, while the iterations that the suffix holds may have cost less to
  evaluate. An iteration that matches no input costs nothing to evaluate in its
  element and one unit to copy. With the grammar `main = R0 !.`,
  `R0 = R0 "a" (R2)? / !!R0 R2 / "a"`, `R1 = R1 / (("a")?)+`, `R2 = !R1` and
  the text of $n$ copies of `a`, the walks of `(("a")?)+` at each step of the
  growth of `R0` take records in their middle, and the first parse of a
  Document counts 821 units against 792 for $n = 32$, $n - 3$ more for each
  $n$ tried up to 64, all of it in copies. A proof needs the copies of $P$
  charged to evaluations of the parse from scratch, or a rule of the
  specification that removes the charge.

  *Growths.* The same count as Lemma 8 for the calls and steps in contexts,
  within each first growth at a position, whose kept results last only for it.
  A Document compares growing results and lookahead outcomes by value alone, as
  the parse from scratch does
  ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)): with
  their examined ranges compared too, it counts more, as with the grammar
  `main = R0 !.`, `R0 = !R1 / R1 R0`, `R1 = &R1 R0 / "b"` and the text `bb`, 70
  units against 67.

  That every site of $P$ is hot from the start, and that a resumed repetition
  walks its site where it evaluates iterations
  ([Run Sites](../runtime/parsing.md#run-sites)), is needed: a walk that a kept
  entry or a resumed run spares $P$ must not leave a later walk unrecorded.
  Without that rule $U$ exceeds $U_0$. With the grammar `main = L "y"`,
  `L = ("abcde"* "!" / "abcde")*` and the text of $k$ copies of `abcde`
  followed by `y`, each iteration of `L` first walks `"abcde"*` to the end of
  the text and fails on `!`. The parse from scratch turns that site hot after
  its first walks and counts $25k - 27$ units for $k \ge 14$, while a Document
  whose repetitions are resumed and never walk the site counts
  $2.5 k^2 + O(k)$ in its first parse, 25,753 against 2,473 for $k = 100$.
  The rule makes the first parse count at most $U_0$ there.
- **$R \le c \cdot U_0$.** Shown by item 3 only where the parse from scratch
  evaluates each iteration that $P$ reuses or copies it as a suffix copy; where
  a record of its own lets the parse from scratch take an iteration in another
  way, it is argued, not proved.
- **The three terms of Lemma 6.** $X_{\text{chain}}$ grows with the entries that
  earlier texts left at a position, $X_{\text{search}}$ with the recorded
  iterations of the previous parse, and $X_{\text{slots}}$ with the length of the
  memo table: by [Lemma 12 of the linear cost proof](linear-cost.md#lemma-12-document-units)
  it is at most $2 (\hat{n} + G)$, where $G$ is the gap that deletions leave, and
  the $\hat{n}$ there is not bounded by $U$, so item 3 needs a bound on the growth
  in one parse that the list of the specification does not name.
- **Other backends.** The generated Go and TypeScript Documents are outside
  Lemma 6. `Document.ParseValue` of a generated Go parser and the generated
  TypeScript parsers copy a reused value, so $M$ is not $0$ there, and
  $M \le c \cdot U_0$ is not implemented: a length-changing edit copies every
  later value that $P$ reuses, and the TypeScript runtime copies it at each
  reuse.
