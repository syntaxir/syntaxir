# Document Reparse Cost

Arata Furukawa · Last revised 2026-12-28

This proof bounds the work of a parse of a [Document](../runtime/documents.md) after edits by the
form of the [Linear Cost theorem](linear-cost.md#theorem-linear-cost). It composes two results on
that parse itself: [Lemma 6 of Documents](documents.md#lemma-6-work-beyond-the-units), which bounds
its work by its units, the iterations that it reuses, its published errors, its copied text and
three terms, and the Linear Cost theorem, which holds of a Document parse as of any other. It
compares the parse with no other parse: item 1 of the
[bound of a Document parse](../runtime/documents.md#bound-of-a-document-parse), $U \le U_0$, is
neither used nor shown. The theorem is conditional on the assumptions below.

## Setting

$P$ is a parse of a [Document](../runtime/documents.md) of the engine as built for release, on any
of its backends, whose actions read neither the elements of a shifted list nor the children of a
shifted node, after any sequence of edits. Its current text is $t$, of length $n$, and $\hat{n} = n + 1$. The
Document has no missing-token insertion, and $P$ runs with no change notifications. The
[Lemma 6 of Documents](documents.md#lemma-6-work-beyond-the-units) that the theorem uses is stated
for parses without them, so both restrictions are part of the setting.

Write $U$ for the compute units of $P$, $W$ for its work, $R$ and $J$ for the quantities of the
bound, and $D_P$ for the number of recovered errors that $P$ publishes, with their expected items.
Write $C_P$ for the [cost](../runtime/parsing.md#cost) of $P$, as the
[Linear Cost theorem](linear-cost.md#theorem-linear-cost) defines it, and $E_P$ for its units of
recovered entries, the event of [Compute Units](../runtime/parsing.md#compute-units) that takes an
entry of recovered errors where a result is stored.

$P$ runs one pass that reads and stores one memo: a parse of a Document without recovery enabled,
or the strict pass of one with it. [Strict-First
Recovery](strict-first.md) treats the recovery pass, which reads two memos.

Let $K$ be the greater of the $K$ of [Classification](../runtime/parsing.md#classification) for the
text $t$, which is a property of the grammar and the text, and the $K_R$ of $P$, and let $L$ be the
parameter $L$ of $P$, both as the [Setting](linear-cost.md#setting) of the Linear Cost proof defines
them. In the class Linear both are constants. Write $\beta = K (L + 1) \hat{n}$.

## Assumptions

Each assumption names the place where it is stated or argued, and what the repository shows of it.
Lemma 6 of Documents rests besides on the rules (W1) to (W3) of [its
setting](documents.md#setting), the work of each event, of the Document and of copied texts, which
the specification states and which the proof takes as given for the engine.

- **A1, the Linear Cost hypotheses (outlined).** Every rule that the start rule reaches satisfies
  conditions 1 to 5 of the [Linear Cost theorem](linear-cost.md#theorem-linear-cost), read on the
  grammar of the pass, and $P$ has
  exact records, as (R1) of the setting requires. The theorem rests on
  [Lemmas 4 and 5](linear-cost.md#lemma-4-scanned-cost), which the Linear Cost proof outlines and
  does not complete. Its [Open Steps](linear-cost.md#open-steps) name the cases that only a Document
  parse has: a call that an entry of an earlier parse answers, and an iteration that a resumed run
  reuses.
- **A2, the visits of lists (narrow, assumed).** One row of
  [Compute Units](../runtime/parsing.md#compute-units) has no term of the cost that bounds it: the
  visit of each element by `map`, `filter`, `foldl` and `foldr`, one unit per visit, where a list that
  is visited again is visited again. The assumption is that these units are at most a constant times
  $\beta$. It is not shown here.
- **A3, the Lemma 6 terms (not shown).** The terms $X_{\text{chain}}$, $X_{\text{search}}$ and
  $X_{\text{slots}}$ of [Lemma 6](documents.md#lemma-6-work-beyond-the-units) are each at most a
  constant times $\beta$. Each of the three is bounded by what the Document retains, and none is
  shown bounded by $\beta$:
  - $X_{\text{chain}}$: by the part *Long chains* of
    [Lemma 12 of Linear Cost](linear-cost.md#lemma-12-document-units), the removals of lagging
    entries are at most the retained size $W_r$ of that lemma, since each entry is removed once,
    after the counted call that stored it; the probes past the first 32 entries of a chain are at
    most a constant times $A (L + 1)(Q + 1)$, where $A$ counts the calls, body evaluations and
    activations of the parse and $Q$ is the length of the longest chain past 32; and the indexes
    are at most $W_r$ plus a constant times $L + 1$ for each entry that the parse stores. $W_r$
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

The reused iterations and the published errors need no assumption of their own. Lemma 2 bounds them.

## Lemma 1 (Units)

Let $S$ be $P$, or an ordinary parse from scratch without missing-token insertion that is no stream,
and read $K$, $L$, $C_S$, $E_S$ and $U_S$ as those of $S$. Under A1 and A2 for $S$,
$U_S \le c \cdot (C_S + \beta + E_S)$ for a constant $c$. The recovered-entry units satisfy
$E_S \le c \cdot C_S$ by [Lemma 14 of Linear Cost](linear-cost.md#lemma-14-shared-recovered-errors),
which holds in every parse. The cost $C_S$ is at most $c \cdot \beta$ by the Linear Cost theorem, so
$U_S \le c' \cdot \beta$.

*Proof.* Go through the rows of the [Compute Units](../runtime/parsing.md#compute-units) table, in
this setting, and compare each with a term of the [cost](../runtime/parsing.md#cost) of $S$. A
Document counts the same events as a parse from scratch. A call that an entry of an earlier parse
answers counts its call and its key, and an iteration that a resumed run reuses counts nothing:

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
  iteration, so it is covered by the same bound. Each charge for a key is at most $c (L + 1)$ units,
  since each variable of the key is a value of length at most $L$ and a string takes at most 4 bytes
  for each unit of its length, and the number of the charges is at most $c \Phi$. The Linear Cost
  proof gives $B \le c \cdot K \hat{n}$ (by Lemmas 3 and 5) and $A_u \le c \cdot K \hat{n}$ (by Lemmas 4, 13
  and 17), so $\Phi \le c \cdot K \hat{n}$ and the walk-key units are at most $c \cdot \beta$. A
  site that does not yet keep records (a cold run site) walks without records, and the number of its
  walks is at most $c \Phi$ by the proof of Lemma 17, so its key units are bounded the same way.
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
- **A visit by `map`, `filter`, `foldl` or `foldr`**, one unit for each element visited. This is A2.
- **A suffix copy of a run site**, one unit for each element copied. The cost counts the elements
  that a walk of a run site copies from a record.
- **A syntax error built**, one unit. A recovery sits in a rule body, whose evaluation the cost
  counts, and a failed parse builds its error once. So the rows of errors add at most $C_S + 1$.
- **An entry of recovered errors taken where a result is stored**, one unit each. These are $E_S$.
- **An insertion of a missing token, and the errors of a reused result with insertions**: zero, since
  the parse has no missing-token insertion.
- **A text value of a stream**: zero, since the parse is not a stream.

Summing the rows of every group above, $U_S \le (\text{the cost terms}) + (\text{walk-key units}) +
E_S + 1 + (\text{A2 rows})$, which is at most $c \cdot (C_S + \beta + E_S)$ for a constant $c$,
since $C_S \ge 1$. $\square$

## Lemma 2 (Reused Iterations and Published Errors)

Under A1, $R \le c \cdot K \hat{n}$, and $D_P \le c \cdot \hat{n}$, for a constant $c$.

*Proof.* An iteration of a repetition that $P$ reuses from a recorded run is an activation of $P$
([Setting](linear-cost.md#setting) of Linear Cost), and a recorded iteration succeeded. The proof of
the Linear Cost theorem bounds all the activations of a parse, these included, by a constant times
$K \hat{n}$.

If $P$ ends in an error or is interrupted, $D_P \le c$ by
[Lemma 7 of Documents](documents.md#lemma-7-published-errors). Otherwise its recovered errors,
counted as often as they occur, number at most a constant times one plus the length of the input
that the start call matches, by [Lemma 16 of Linear
Cost](linear-cost.md#lemma-16-errors-of-an-outcome) as the proof of that lemma uses it, and each
lists at most the expected items of the grammar. $\square$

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
the input that `e*` examined, in the repetition `y*`. So Lemma 2 needs A1, and outside the
conditions for linear cost no constant times $U_0$ bounds the work of a Document parse. The bound of
such a parse is item 3, which keeps $R$.

## Theorem (Document Reparse Cost)

Let $P$ be a Document parse as in the setting, and assume A1 to A3. Then, for a constant $c$ that
depends only on the grammar and the backend,

$$W \le c \cdot K \cdot (L + 1) \cdot \hat{n},$$

the form that the Linear Cost theorem gives for a parse from scratch of the text of $P$.

*Proof.* [Lemma 6 of Documents](documents.md#lemma-6-work-beyond-the-units) gives
$W \le c_1 (U + R + D_P + J) + X_{\text{chain}} + X_{\text{search}} + X_{\text{slots}}$. Lemma 1 for
$S = P$ gives $U \le c_2 \beta$. Lemma 2 bounds $R$ and $D_P$ by $c_3 \beta$, since $K \ge 1$ and
$L \ge 0$. By the definition of the bound, $J \le c_4 \hat{n} \le c_4 \beta$. A3 bounds the three
terms. The sum is at most a constant times $\beta$. $\square$

The proof establishes none of the assumptions. A1 and A2 are those of a bound on the units of a
parse from scratch, and A1 covers in addition the two cases of a Document that it names. A3 is about
Documents only.

## What the Proof Does Not Show

- **A comparison.** The theorem does not say that $P$ counts at most what a parse of its text from
  scratch counts, nor how the two bounds' values compare on one text. [Open Parts of
  Documents](documents.md#open-parts) treats item 1.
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
  bounds the whole units of a Document parse, with those of its pending edits.
