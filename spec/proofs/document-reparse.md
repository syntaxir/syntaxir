# Document Reparse Cost

Arata Furukawa · Last revised 2026-12-29

This proof composes two bounds into the cost of a parse of a [Document](../runtime/documents.md)
after edits, in terms of the $K$ and the $L$ of the parse from scratch. The first is the
[Corollary of Documents](documents.md#corollary-work-of-a-document-parse), which bounds the work of
a Document parse by a constant times the units of the parse from scratch, under four assumptions.
The second is the [Linear Cost theorem](linear-cost.md#theorem-linear-cost), which bounds the cost
of a parse from scratch. The theorem is conditional. Item 1 of the
[bound of a Document parse](../runtime/documents.md#bound-of-a-document-parse), $U \le U_0$, is one
of its assumptions, and this proof does not show it; the
[Units of a Document Parse](document-units.md) proof shows a part of it.

## Setting

$P$ is a parse of a [Document](../runtime/documents.md) of the engine as built for release, on any
of its backends, whose actions read neither the elements of a shifted list nor the children of a
shifted node, after any sequence of edits. Its current text is $t$, of length $n$, and $\hat{n} = n + 1$. The
Document has no missing-token insertion, and $P$ runs with no change notifications. The
[Lemma 6 of Documents](documents.md#lemma-6-work-beyond-the-units) that the theorem uses is stated
for parses without them, so both restrictions are part of the setting.

Write $U$ for the compute units of $P$, $W$ for its work, $R$ and $J$ for the quantities of the
bound, and $D_P$ for the number of recovered errors that $P$ publishes. Write $U_0$ for the compute
units of an ordinary parse of $t$ from scratch with the grammar, the start rule, the position unit,
the expectation mode and the missing-token limit of the Document, with no limit, as the bound
defines it. Write $C_s$ for the [cost](../runtime/parsing.md#cost) of that parse, as the
[Linear Cost theorem](linear-cost.md#theorem-linear-cost) defines it, and $E_s$ for its units of
recovered entries, the event of [Compute Units](../runtime/parsing.md#compute-units) that takes an
entry of recovered errors where a result is stored.

Let $K_s$ be the $K$ of the [Linear Cost theorem](linear-cost.md#theorem-linear-cost) for the parse
from scratch: the greatest of the $K$ of [Classification](../runtime/parsing.md#classification), of
the $K_R$ of the [Setting](linear-cost.md#setting) of that proof and of $K_T$, the largest number of
combinations of the values of the variables that one rule that calls no rule reads, among the calls
of the reference parse at one position. Let $L_s$ be the parameter $L$ of the parse from scratch.
These are the only parameters the theorem uses.

## Assumptions

Each assumption names the place where it is stated or argued, and what the repository shows of it.

- **A1, item 1 (proved in part).** $U \le U_0$. The [Units of a Document
  Parse](document-units.md#theorem-1-without-left-recursion) proof shows it for a text whose parse
  reaches no rule on a left-recursion cycle, in a parse in which no memory limit drops entries, and
  without two kinds of units: the entries of recovered errors that a store takes and the comparisons
  of key strings in lookups. It is not expected to hold for every grammar with a left-recursion
  cycle, by an [example](documents.md#example-nested-growths) with nested growths that is argued by
  hand and not measured ([Open Parts of Documents](documents.md#open-parts)).
- **A2, the premises of Linear Cost (outlined, with premises that no implementation meets).** Every
  rule that the start rule reaches satisfies conditions 1 to 5 of the
  [Linear Cost theorem](linear-cost.md#theorem-linear-cost), and the parse from scratch of $t$ meets
  every other premise under which that theorem gives its bound:
  - *Exact records, their steps and the records of the scan-only rules and the covered rules*, (R1),
    (R3′), (R4) and (R4′) for the covered rules of the
    [Setting](linear-cost.md#setting) of Linear Cost. That Setting shows them of the parses of the
    engine without missing-token insertion, so of the parse from scratch.
  - *The threshold entries*, exact by (R1′), which give (R4′) there for the threshold rules. No implementation keeps them,
    so the engine's parse from scratch does not meet this premise for a grammar with a scanning
    source in a threshold rule. For such a grammar A2 assumes what the theorem takes from the
    entries, (R4′) itself, of the parse from scratch as the engine makes it. That is enough,
    though the theorem as stated asks for the entries: its proof takes from them only (R4′) and,
    for the calls that an entry answers, (R1′), and a parse that keeps no entry answers no call
    from one, so (R1′) holds of it with nothing to show.
  - *The premise on entered growths*, (EG) of the theorem, on the grammar. Conditions 1 to 5 do
    not imply it, and the classifier does not check it.
  - *The hypothesis (H2)* of [Open Steps](linear-cost.md#open-steps), under which the proof
    of the theorem is complete.

  The theorem rests on [Lemmas 4 and 5](linear-cost.md#lemma-4-scanned-cost), which the Linear Cost
  proof outlines and does not complete.
- **A3, the visits of lists (narrow, assumed).** One row of
  [Compute Units](../runtime/parsing.md#compute-units) has no term of the cost that bounds it: the
  visit of each element by `map`, `filter`, `foldl` and `foldr`, one unit per visit, where a list that
  is visited again is visited again. The assumption is that these units are at most a constant times
  $K_s (L_s + 1) \hat{n}$. It is not shown here.
- **A4, the Lemma 6 terms (not shown).** The terms $X_{\text{chain}}$, $X_{\text{search}}$,
  $X_{\text{slots}}$ and $X_{\text{take}}$ are each at most a constant times $U + R + U_0$. The
  [Corollary of Documents](documents.md#corollary-work-of-a-document-parse) takes the four terms
  of [Lemma 6](documents.md#lemma-6-work-beyond-the-units) each at most a constant times $U + R + U_0$
  as its hypothesis for item 2; the shifts of reused values, one unit each, are part of $U + R$ there.
  Each of the first three is bounded by what the Document retains, and none is shown bounded by the
  units of the parse:
  - $X_{\text{chain}}$: by the part *Long chains* of
    [Lemma 12 of Linear Cost](linear-cost.md#lemma-12-document-units), the removals of lagging
    entries are at most the retained size $W_r$ of that lemma, since each entry is removed once,
    after the counted call that stored it; the probes past the first 32 entries of a chain are at
    most a constant times $A (L_s + 1)(Q + 1)$, where $A$ counts the calls, body evaluations and
    activations of the parse and $Q$ is the length of the longest chain past 32; and the indexes
    are at most $W_r$ plus a constant times $L_s + 1$ for each entry that the parse stores. $W_r$
    and $Q$ grow with the entries that earlier texts left at a position.
  - $X_{\text{search}}$: by the operations of runs in
    [Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse), each search and
    each span that a run reuses takes work logarithmic in the length of a recorded run, which is
    at most $\hat{n} + 1$ iterations of the text that recorded it. A run makes at most a constant
    number of searches for each iteration that it evaluates and for its entry, and reuses at most
    two spans but for those that its upper bound cuts, so $X_{\text{search}}$ is at most a constant
    times $U$ times the logarithm of the longest recorded run, a factor that $U$ does not bound.
  - $X_{\text{slots}}$: by Lemma 12 of Linear Cost it is at most $2 (\hat{n} + G)$, where $G$ is the
    gap that deletions leave in the slots of the memo, a bound in the length of the table, not in
    $U$.
  - $X_{\text{take}}$: by 3 of *Copies of resumed walks* in
    [Lemma 5 of Linear Cost](linear-cost.md#lemma-5-growth) it is at most a constant for each walk
    plus a constant times the lengths of the walks of each scan site, counted once for each start,
    which the parse from scratch is argued there to evaluate.

  The amortized claim of Lemma 12 over the edits of one Document is a separate paragraph of that
  proof; it bounds the sum over the parses of a Document, not one parse. No counterexample to the
  bound of the first three terms in one parse is known.
- **A5, reused iterations (refuted without A2, open under it).** $R \le c \cdot U_0$. The bound
  fails without A2: the
  [Counterexample](#counterexample-reused-iterations) below gives a grammar and texts on which
  $R / U_0$ grows without bound. Its grammar is outside the Linear Cost class, so it does not
  refute the theorem, which assumes A2. Under A2 the bound is open: an iteration that the parse
  from scratch takes from the record of a run site before the first iteration of its walk counts
  nothing of its own: the take counts once for the walk, at most one unit at a site without a key,
  however many iterations it takes
  ([Compute Units](../runtime/parsing.md#compute-units)), and the counterexample shows that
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
$c \cdot K_s (L_s + 1)(n + 1)$ by the Linear Cost theorem, whose premises are those of A2 and which
applies only under all of them, so $U_0 \le c' \cdot K_s (L_s + 1) \hat{n}$.

*Proof.* The parse from scratch is neither a Document nor a stream, and it has no missing-token
insertion. Go through the rows of the [Compute Units](../runtime/parsing.md#compute-units) table, in
this setting, and compare each with a term of the [cost](../runtime/parsing.md#cost) of the parse:

- **A call of a rule**, one unit each. Every call of a rule is one of the calls that the cost counts,
  including a call that a memo or a seed answers, so the cost counts each unit of this row.
- **The key of a memoized call**, one unit for each unit of the memo key size, which the cost counts
  for each call of a memoized rule.
- **A walk of a skip run or a run site that takes a record**, $\min(\max(1, \kappa), B_r)$ units,
  where $\kappa$ is the units of the key of the site at the position of the record, 0 without a key,
  and $B_r$ the bound of the record. The cost has no term for these units, so they are argued from
  the number of the walks. Taking a record ends the walk, so a walk counts at most once, and at
  most $\kappa + 1$ units. The number of the variables of a key is a constant for the grammar, each of
  them is a value of length at most $L_s$ and a string takes at most 4 bytes for each unit of its
  length, so $\kappa + 1 \le c (L_s + 1)$. The walks are of two kinds:
  - *Outside the reused skips*: the walks of the run sites, and those of the skip-run sites in skips
    that are not reused. By [Lemma 17 of Linear Cost](linear-cost.md#lemma-17-recorded-walks) and
    its proof, which bounds the walks of each such site by the evaluations of its place, they number
    at most $c \Phi$ with $\Phi = K_R \hat{n} + B + A_u + 1$, where $B$ and $A_u$ are body evaluations
    and iterations that the cost counts. The Linear Cost proof gives $B \le c \cdot K \hat{n}$ (by
    Lemmas 3 and 5) and $A_u \le c \cdot K \hat{n}$ (by Lemmas 4, 13 and 17), so
    $\Phi \le c \cdot K \hat{n}$.
  - *In the reused skips*, which Lemma 17 leaves out: by the proof of
    [Lemma 9 of Linear Cost](linear-cost.md#lemma-9-reused-skips) their walks number at most a
    constant times the evaluations of the skip expressions, and these at most a constant times the
    body evaluations and activations, which that lemma bounds by Lemmas 3, 4, 5 and 10, so at most
    $c \cdot K_s \hat{n}$. Their sites have no key, so a take counts at most one unit.

  So the units of the takes are at most $c \cdot K_s (L_s + 1) \hat{n}$.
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

Summing the rows of every group above, $U_0 \le (\text{the cost terms}) + (\text{units of the takes}) + E_s + 1 + (\text{A3 rows})$,
which is at most $c \cdot (C_s + K_s (L_s + 1) \hat{n} + E_s)$ for a constant $c$, since $C_s \ge 1$. $\square$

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
iteration, which counts at most one unit, since the site has no key
([Compute Units](../runtime/parsing.md#compute-units)), and copies no element
([Conditions for Linear Cost](../runtime/parsing.md#conditions-for-linear-cost)). The walks before
that are a constant number, each at most $m + 1$ iterations, and every other event of the parse is
a constant for each position, so $U_0 \le c \cdot m$.

A Document records its own runs besides. The first parse of $x^m$ walks `e*` from 0 through its $m$
iterations, and the walk from each later $i < m$ takes the record of the site at $i$, which gives its
run the $m - i$ iterations of the rest ([Reuse Model](../runtime/documents.md#reuse-model)). The
Document records each run of at least 16 iterations, the taken ones included ([Reuse Model](../runtime/documents.md#reuse-model)). The appended `x` is an
insertion at $a = b = m$. The entry of `main` and the entry of `y` at each $i < m$ examined slot
$m$, the end of the input, where the walk failed, and a slot before it, so each is dropped, and $P$
calls `y` again at each $i < m$. At each $i < m$ the repetition `e*` resumes the record of the
previous parse at $i \le a$ across the edit, which takes precedence over the records of the site, and
reuses its recorded iterations while their examined ranges end at or before $a$: every one of them,
since the iteration at $j$ examines $[j, j + 1)$ and one taken from a record holds the range
$[j, m)$ of the iterations of the rest. So
$P$ reuses $m - i$ iterations at each $i$ with $m - i \ge 16$, and $R = \sum_{k=16}^{m} k$.
$\square$

So $R / U_0 \ge (m + 1)/(2c) - 120/(c\,m)$ grows without bound, and with it the bound of item 3,
though the engine takes the reused iterations of each run as one span. The work of a backend that
takes them one at a time grows with $R$ itself. The grammar is not in the Linear Cost class: its
classification is polynomial of degree 2, since the second alternative of `y` starts again inside
the input that `e*` examined, in the repetition `y*`. It shows that A5 needs a hypothesis of its
own, not that the theorem fails.

## Theorem (Document Reparse Cost)

Let $P$ be a Document parse as in the setting, and assume A1 to A6. Then, for a constant $c$ that
depends only on the grammar and the backend,

$$W \le c \cdot K_s \cdot (L_s + 1) \cdot \hat{n},$$

the form that the Linear Cost theorem gives for a parse from scratch of the text of $P$.

*Proof.* The argument has three steps.

1. **Work of $P$ in units of the parse from scratch.** By A1, A4, A5 and A6, the
   [Corollary of Documents](documents.md#corollary-work-of-a-document-parse) gives item 2 of the
   bound: $W \le c_1 \cdot (U_0 + J)$.

2. **Units of the parse from scratch.** By the Linear Cost theorem, which applies under every
   premise of A2 and not under conditions 1 to 5 and (R1) alone, $C_s \le
   c_2 \cdot K_s \cdot (L_s + 1) \cdot \hat{n}$. By Lemma 1, under A3, $U_0 \le c_3 \cdot (C_s + K_s (L_s + 1) \hat{n} + E_s)$, so
   $U_0 \le c_4 \cdot K_s \cdot (L_s + 1) \cdot \hat{n}$.

3. **Copies.** By the definition of the bound, $J \le c_5 \cdot n \le c_5 \cdot \hat{n}$.

Substituting steps 2 and 3 into step 1 gives $W \le c_1 (c_4 K_s (L_s + 1) \hat{n} + c_5 \hat{n})$,
which is at most $c \cdot K_s (L_s + 1) \cdot \hat{n}$ for a constant $c$, since $K_s \ge 1$ and
$L_s \ge 0$. $\square$

The contribution of this chapter is the composition: item 2 of the bound, which the Corollary of
Documents proves from A1, A4, A5 and A6, is combined with the Linear Cost bound of the base
$U_0$, which Lemma 1 derives from A2 and A3. The chapter proves none of the assumptions; its
counterexample shows that A5 does not hold without A2.

## What the Proof Does Not Show

- **Item 1.** $U \le U_0$ is A1. Without it the corollary's base $U_0$ is not an upper bound on the
  units that $P$ counts, so the theorem does not follow. Where A1 is not proved, which
  [Open Parts of Documents](documents.md#open-parts) describes, it is the open part of the cost of a
  Document parse; on the example of nested growths there it is expected to fail.
- **Missing-token insertion.** A parse with insertion is outside the setting. The Linear Cost
  classes and the bound of Lemma 7 do not cover it, so the theorem says nothing about such a parse.
- **Change notifications.** A parse with change notifications is outside Lemma 6, as the setting
  says.
- **Other backends and reads of shifted values.** The generated Go and TypeScript Documents, a
  build of the engine that copies reused values, and the reads of the elements of a shifted list
  or of the children of a shifted node are outside Lemma 6, as
  [Open Parts of Documents](documents.md#open-parts) says. The theorem is stated for the engine as
  built for release, for a parse whose actions make no such read.
- **The implementation.** The specification marks items 2 and 3 of the bound as not implemented.
  The [Corollary (Compute of a Document Parse)](linear-cost.md#corollary-compute-of-a-document-parse)
  measures the whole units of a Document parse, including the Document units of its pending edits,
  against those of a parse from scratch: at most 4.3 times on the test grammar. That measurement does
  not isolate item 1, the ratio $U / U_0$ of the units that $P$ counts, so it neither shows nor
  refutes A1.
