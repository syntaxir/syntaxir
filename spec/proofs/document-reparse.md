# Document Reparse Cost

Arata Furukawa · Last revised 2026-12-24

This proof composes two bounds into the cost of a parse of a [Document](../runtime/documents.md)
after edits, in terms of the $K$ and the $L$ of the parse from scratch. The first is the
[Corollary of Documents](documents.md#corollary-work-of-a-document-parse), which bounds the work of
a Document parse by a constant times the units of the parse from scratch, under four assumptions.
The second is the [Linear Cost theorem](linear-cost.md#theorem-linear-cost), which bounds the cost
of a parse from scratch. The theorem is conditional. Item 1 of the
[bound of a Document parse](../runtime/documents.md#bound-of-a-document-parse), $U \le U_0$, is one
of its assumptions, and this proof does not show it.

## Setting

$P$ is a parse of a [Document](../runtime/documents.md) of the engine, on any of its backends,
after any sequence of edits. Its current text is $t$, of length $n$, and $\hat{n} = n + 1$. The
Document has no missing-token insertion, and $P$ runs with no change notifications. The
[Lemma 6 of Documents](documents.md#lemma-6-work-beyond-the-units) that the theorem uses is stated
for parses without them, so both restrictions are part of the setting.

Write $U$ for the compute units of $P$, $W$ for its work, $M$, $R$ and $J$ for the quantities of the
bound, and $D_P$ for the number of recovered errors that $P$ publishes. Write $U_0$ for the compute
units of an ordinary parse of $t$ from scratch with the grammar, the start rule, the position unit,
the expectation mode and the missing-token limit of the Document, with no limit, as the bound
defines it. Write $C_s$ for the [cost](../runtime/parsing.md#cost) of that parse, as the
[Linear Cost theorem](linear-cost.md#theorem-linear-cost) defines it, and $E_s$ for its units of
recovered entries, the event of [Compute Units](../runtime/parsing.md#compute-units) that takes an
entry of recovered errors where a result is stored.

Let $K_s$ be the greater of the $K$ of [Classification](../runtime/parsing.md#classification) of the
parse from scratch and its $K_R$, and let $L_s$ be its parameter $L$ of the
[Setting](linear-cost.md#setting) of the Linear Cost proof. These are the only parameters the
theorem uses.

## Assumptions

Each assumption names the place where it is stated or argued, and what the repository shows of it.

- **A1, item 1 (open).** $U \le U_0$. [Open Parts of Documents](documents.md#open-parts) lists it,
  and no lemma of the repository's proofs shows it.
- **A2, the Linear Cost hypotheses (outlined).** Every rule that the start rule reaches satisfies
  conditions 1 to 5 of the [Linear Cost theorem](linear-cost.md#theorem-linear-cost), and the parse
  from scratch of $t$ has exact records, as (R1) of the setting requires. The theorem rests on
  [Lemmas 4 and 5](linear-cost.md#lemma-4-scanned-cost), which the Linear Cost proof outlines and
  does not complete.
- **A3, the visits of lists (narrow, assumed).** One row of
  [Compute Units](../runtime/parsing.md#compute-units) has no term of the cost that bounds it: the
  visit of each element by `map`, `filter`, `foldl` and `foldr`, one unit per visit, where a list that
  is visited again is visited again. The assumption is that these units are at most a constant times
  $K_s (L_s + 1) \hat{n}$. It is not shown here.
- **A4, the Lemma 6 terms (narrowed).** The terms $X_{\text{chain}}$, $X_{\text{search}}$ and
  $X_{\text{slots}}$ are each at most a constant times $U + R$. The
  [Corollary of Documents](documents.md#corollary-work-of-a-document-parse) takes the four terms of
  [Lemma 6](documents.md#lemma-6-work-beyond-the-units) each at most a constant times $U + M + R$
  as its hypothesis. Lemma 2 below shows that the fourth, $X_{\text{move}}$, and the moved size $M$
  are zero in the engine, so only these three remain. Each of them is bounded by what the Document
  retains, and none is shown bounded by the units of the parse:
  - $X_{\text{chain}}$: by the part *Long chains* of
    [Lemma 12 of Linear Cost](linear-cost.md#lemma-12-document-units), the removals of lagging
    entries are at most the retained size $W_r$ of that lemma, since each entry is removed once,
    after the counted call that stored it; the probes past the first 32 entries of a chain are at
    most a constant times $A (L_s + 1)(Q + 1)$, where $A$ counts the calls, body evaluations and
    activations of the parse and $Q$ is the length of the longest chain past 32; and the indexes
    are at most $W_r$ plus a constant times $L_s + 1$ for each entry that the parse stores. $W_r$
    and $Q$ grow with the entries that earlier texts left at a position.
  - $X_{\text{search}}$: by the operations of runs in
    [Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse), the search and
    the check after it pass each recorded iteration of the previous parse at most twice in a parse,
    so $X_{\text{search}}$ is at most twice the number of those iterations, which the previous parse
    recorded and $P$ need not reuse.
  - $X_{\text{slots}}$: by Lemma 12 of Linear Cost it is at most $2 (\hat{n} + G)$, where $G$ is the
    gap that deletions leave in the slots of the memo, a bound in the length of the table, not in
    $U$.

  The amortized claim of Lemma 12 over the edits of one Document is a separate paragraph of that
  proof; it bounds the sum over the parses of a Document, not one parse. No counterexample to the
  bound of these three terms in one parse is known.
- **A5, reused iterations (refuted without A2, open under it).** $R \le c \cdot U_0$. The bound
  that A5 also stated on the moved size, $M \le c \cdot U_0$, is Lemma 2: $M = 0$ in the engine.
  The bound on $R$ fails without A2: the
  [Counterexample](#counterexample-reused-iterations) below gives a grammar and texts on which
  $R / U_0$ grows without bound. Its grammar is outside the Linear Cost class, so it does not
  refute the theorem, which assumes A2. Under A2 the bound is open: an iteration that the parse
  from scratch takes from the record of a run site before the first iteration of its walk counts
  no unit there ([Run Sites](../runtime/parsing.md#run-sites)), and the counterexample shows that
  $P$ can reuse such iterations from overlapping records of the previous parse, one for each
  position where the repetition starts. A proof under A2 needs a bound on the overlap of the
  recorded runs that $P$ resumes, which the conditions for linear cost do not state.
- **A6, published errors (proved in Lemma 7 of Documents, without insertion).** $D_P \le c \cdot U_0$,
  by [Lemma 7 of Documents](documents.md#lemma-7-published-errors) for a parse without missing-token
  insertion, which the setting requires.

## Lemma 1 (Units of the Parse From Scratch)

Under A2 and A3, $U_0 \le c \cdot (C_s + K_s (L_s + 1) \hat{n} + E_s)$ for a constant $c$. The recovered-entry
units satisfy $E_s \le c \cdot C_s$ by
[Lemma 14 of Linear Cost](linear-cost.md#lemma-14-shared-recovered-errors). The cost $C_s$ is at most
$c \cdot K_s (L_s + 1)(n + 1)$ by the Linear Cost theorem, so $U_0 \le c' \cdot K_s (L_s + 1) \hat{n}$.

*Proof.* The parse from scratch is neither a Document nor a stream, and it has no missing-token
insertion. Go through the rows of the [Compute Units](../runtime/parsing.md#compute-units) table, in
this setting, and compare each with a term of the [cost](../runtime/parsing.md#cost) of the parse:

- **A call of a rule**, one unit each. Every call of a rule is one of the calls that the cost counts,
  including a call that a memo or a seed answers, so the cost counts each unit of this row.
- **The key of a memoized call**, one unit for each unit of the memo key size, which the cost counts
  for each call of a memoized rule.
- **The key of a walk of a run site keyed by variables.** The cost has no term for these units, so
  they are argued from [Lemma 17 of Linear Cost](linear-cost.md#lemma-17-recorded-walks). Each walk
  starts at a call of its repetition, or at one of the walks of a recorded site, and it is charged
  once for each variable of its key, a constant for the grammar. Lemma 17 bounds the recorded walks
  by $c \Phi$ with $\Phi = K_R \hat{n} + B + A_u + 1$, where $B$ and $A_u$ are body evaluations and
  iterations that the cost counts. A lookup of a key variable happens at a walk start or at an
  iteration, so it is covered by the same bound. Each charge for a key is at most $c (L_s + 1)$ units,
  since each variable of the key is a value of length at most $L_s$ and a string takes at most 4 bytes
  for each unit of its length, and the number of the charges is at most $c \Phi$. The Linear Cost
  proof gives $B \le c \cdot K \hat{n}$ (by Lemmas 3 and 5) and $A_u \le c \cdot K \hat{n}$ (by Lemmas 4, 13
  and 17), so $\Phi \le c \cdot K \hat{n}$ and the walk-key units are at most $c \cdot K_s (L_s + 1) \hat{n}$. A site
  that does not yet keep records (a cold run site) walks without records, and the number of its walks is
  at most $c \Phi$ by the proof of Lemma 17, so its key units are bounded the same way.
- **An advance of a terminal**, one unit for each position unit advanced over. The cost counts the
  input that terminals examine, counted again each time it is examined, and advancing over input
  examines it.
- **A value that an action, a predicate or a binding builds**, one unit for each element of a list
  and each byte of a string. The cost counts the size of the values that actions and predicates build.
  A binding builds a value only as the action expression, or the literal or variable of finite value,
  that it binds, and each of those is counted at its size by the cost.
- **A comparison of two strings**, the length of the shorter operand in bytes. The cost states that
  comparing two strings costs at most the length of the shorter operand, plus a constant.
- **`len` of a string**, its length in bytes. The cost counts the strings whose length `len` measures.
- **A visit by `map`, `filter`, `foldl` or `foldr`**, one unit for each element visited. This is A3.
- **A suffix copy of a run site**, one unit for each element copied. The cost counts the elements
  that a walk of a run site copies from a record.
- **A syntax error built**, one unit. A recovery sits in a rule body, whose evaluation the cost
  counts, and a failed parse builds its error once. So the rows of errors add at most $C_s + 1$.
- **An entry of recovered errors taken where a result is stored**, one unit each. These are $E_s$.
- **An insertion of a missing token, and the errors of a reused result with insertions**: zero, since
  the parse has no missing-token insertion.
- **A text value of a stream**: zero, since the parse is not a stream.

Summing the rows of every group above, $U_0 \le (\text{the cost terms}) + (\text{walk-key units}) + E_s + 1 + (\text{A3 rows})$,
which is at most $c \cdot (C_s + K_s (L_s + 1) \hat{n} + E_s)$ for a constant $c$, since $C_s \ge 1$. $\square$

## Lemma 2 (Shifts of Reused Values)

In the engine, $P$ moves and copies no node to bring a reused value up to date, so its moved size
$M$ is $0$ and $X_{\text{move}}$ is $0$. The work of bringing the positions of reused values up to
date is at most one unit for each lookup that returns an entry that an edit shifted and one for
each recorded iteration that $P$ reuses, so at most $U + R$.

*Proof.* The engine runs the Document operations of the
[Exec IR](../exec-ir/operations.md#memo-table), and its values are references: a node of a result
is a stored node read at a distance, which is added to every range that it and the values it
reaches hold ([Identity](../runtime/nodes.md#identity)). The operation `doc.move` of such a target
places the value of a shifted entry under one shift, which the entry keeps, visits no node of the
value, and costs one step; the shift is the distance by which the edits since the value was made
valid moved the entry, so no edit is replayed for a node of the value. The operation `run.take`
places the value of a reused recorded iteration in the same way, at one step
([Repetition Runs](../exec-ir/operations.md#repetition-runs)). Neither visits or copies a node, so
$M = 0$, and the work that the part *Moves* of
[Lemma 6](documents.md#lemma-6-work-beyond-the-units) bounds by $2M + X_{\text{move}}$ is these
steps alone: no group of nodes replays edits and no empty node is copied, so $X_{\text{move}} = 0$.

A lookup moves the value of the entry that it returns, once, after which the entry accounts for
every pending edit, and there is at most one lookup for each call and step of a growth, each an
event of one unit, so the lookups that move are at most $U$. A run takes each reused iteration
once, so the takes are at most $R$. Reading a member or an element of a shifted value adds the
distance to the ranges that the read returns, a constant for each read, which (W1) of the
[Setting of the Cost](documents.md#setting-of-the-cost) counts with the event that reads it. The
edits that a lookup applies to the entry itself are the part *Edits applied* of Lemma 6, not a
move. $\square$

The [Moves](../runtime/documents.md#work-of-a-document-parse) bound of the specification allows a
move to visit each node of the value; the engine does less, which every bound there allows, and the
lemma uses the bound of the operation that it runs.

## Counterexample (Reused Iterations)

Take the grammar

```text
@start
rule main = y* $$
rule y = e* "!" / "x"
rule e = "x"
```

and a Document with the text $x^m$, $m \ge 16$. Parse it, append one `x` at $m$, and let $P$ be the
next parse, of $x^{m+1}$. Then $U_0 \le c \cdot m$ for a constant $c$, and
$R = \sum_{k=16}^{m} k = m(m + 1)/2 - 120$.

*Proof.* The repetition `e*` is a [run site](../runtime/parsing.md#run-sites): it has no upper
bound, repeats a call, not a single character, and is restartable, since its rule is called in the
repetition `y*`; it is free of the environment and has the minimum 0. In the ordinary parse of
$x^{m+1}$, `y` is called at each position $i \le m$, and its first alternative walks `e*` from $i$
to the end, where `"!"` fails. Once the walks of the site have turned it hot and one walk has
recorded the positions it visited, a later walk from $i$ takes the record of $i$ before its first
iteration, which counts no unit and copies no element
([Conditions for Linear Cost](../runtime/parsing.md#conditions-for-linear-cost)). The walks before
that are a constant number, each at most $m + 1$ iterations, and every other event of the parse is
a constant for each position, so $U_0 \le c \cdot m$.

A Document resumes its own records instead. Outside a lookahead, a run site that a Document can
resume is resumed as a run of the Document ([Run Sites](../runtime/parsing.md#run-sites)), and its
walks are not recorded as those of a run site
([Conditions for Linear Cost](../runtime/parsing.md#conditions-for-linear-cost)). The first parse of
$x^m$ therefore walks `e*` from each $i < m$ through its $m - i$ iterations and records each run of
at least 16 iterations ([Reuse Model](../runtime/documents.md#reuse-model)). The appended `x` is an
insertion at $a = b = m$. The entry of `main` and the entry of `y` at each $i < m$ examined slot
$m$, the end of the input, where the walk failed, and a slot before it, so each is dropped, and $P$
calls `y` again at each $i < m$. At each $i < m$ the repetition `e*` resumes the record of the
previous parse at $i \le a$ across the edit, and reuses its recorded iterations while their examined
ranges end at or before $a$: every one of them, since the iteration at $j$ examines $[j, j + 1)$. So
$P$ reuses $m - i$ iterations at each $i$ with $m - i \ge 16$, and $R = \sum_{k=16}^{m} k$.
$\square$

So $R / U_0 \ge (m + 1)/(2c) - 120/(c\,m)$ grows without bound, and with it the work of $P$, which
takes one step for each reused iteration. The grammar is not in the Linear Cost class: its
classification is polynomial of degree 2, since the second alternative of `y` starts again inside
the input that `e*` examined, in the repetition `y*`. It shows that A5 needs a hypothesis of its
own, not that the theorem fails.

## Theorem (Document Reparse Cost)

Let $P$ be a Document parse as in the setting, and assume A1 to A6. Then, for a constant $c$ that
depends only on the grammar and the backend,

$$W \le c \cdot K_s \cdot (L_s + 1) \cdot \hat{n},$$

the form that the Linear Cost theorem gives for a parse from scratch of the text of $P$.

*Proof.* The argument has three steps.

1. **Work of $P$ in units of the parse from scratch.** By Lemma 2, $M = 0$ and
   $X_{\text{move}} = 0$. With A1, A4, A5 and A6, the
   [Corollary of Documents](documents.md#corollary-work-of-a-document-parse) then gives item 2 of the
   bound: $W \le c_1 \cdot (U_0 + J)$.

2. **Units of the parse from scratch.** By A2 and the Linear Cost theorem, $C_s \le
   c_2 \cdot K_s \cdot (L_s + 1) \cdot \hat{n}$. By Lemma 1, under A3, $U_0 \le c_3 \cdot (C_s + K_s (L_s + 1) \hat{n} + E_s)$, so
   $U_0 \le c_4 \cdot K_s \cdot (L_s + 1) \cdot \hat{n}$.

3. **Copies.** By the definition of the bound, $J \le c_5 \cdot n \le c_5 \cdot \hat{n}$.

Substituting steps 2 and 3 into step 1 gives $W \le c_1 (c_4 K_s (L_s + 1) \hat{n} + c_5 \hat{n})$,
which is at most $c \cdot K_s (L_s + 1) \cdot \hat{n}$ for a constant $c$, since $K_s \ge 1$ and
$L_s \ge 0$. $\square$

The contribution of this chapter is the composition: item 2 of the bound, which the Corollary of
Documents proves from A1, A4, A5, A6 and Lemma 2, is combined with the Linear Cost bound of the base
$U_0$, which Lemma 1 derives from A2 and A3. The chapter proves none of the assumptions; Lemma 2
removes the bound on $M$ from A5 and the term $X_{\text{move}}$ from A4.

## What the Proof Does Not Show

- **Item 1.** $U \le U_0$ is A1. Without it the corollary's base $U_0$ is not an upper bound on the
  units that $P$ counts, so the theorem does not follow. Proving A1 is the open part of the cost of a
  Document parse, which [Open Parts of Documents](documents.md#open-parts) describes.
- **Missing-token insertion.** A parse with insertion is outside the setting. The Linear Cost
  classes and the bound of Lemma 7 do not cover it, so the theorem says nothing about such a parse.
- **Change notifications.** A parse with change notifications is outside Lemma 6, as the setting
  says.
- **Other backends.** The generated Go and TypeScript Documents are outside Lemma 6, as
  [Open Parts of Documents](documents.md#open-parts) says, so A4 is not shown for them. The theorem
  is stated for the engine only.
- **The implementation.** The specification marks items 2 and 3 of the bound as not implemented.
  The [Corollary (Compute of a Document Parse)](linear-cost.md#corollary-compute-of-a-document-parse)
  measures the whole units of a Document parse, including the Document units of its pending edits,
  against those of a parse from scratch: at most 4.3 times on the test grammar. That measurement does
  not isolate item 1, the ratio $U / U_0$ of the units that $P$ counts, so it neither shows nor
  refutes A1.
