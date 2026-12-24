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
- **A3b, the bytes of string walk keys (narrow, assumed).** A walk key whose value is a string is
  charged one unit for each UTF-8 byte at each lookup, and a lookup can repeat for each walk, so the
  cost has no term that bounds these units. The assumption is that their sum is at most a constant
  times $K_s (L_s + 1) \hat{n}$. It is not shown here. Walk keys whose values are not strings are not
  part of A3b: Lemma 1 bounds them by Lemma 17.
- **A4, the Lemma 6 terms (not shown).** The terms $X_{\text{chain}}$, $X_{\text{move}}$,
  $X_{\text{search}}$ and $X_{\text{slots}}$ are each at most a constant times $U + M + R$. The
  [Corollary of Documents](documents.md#corollary-work-of-a-document-parse) takes this as its
  hypothesis. [Lemma 12 of Linear Cost](linear-cost.md#lemma-12-document-units) bounds the Document
  units in terms of the retained state of the Document (the sizes $W$, $E$, $B$, the slots of the gap
  of the memo $G$, and the chains $Q$) and not in terms of $U$, so it does
  not give this hypothesis. Its amortized claim over the edits of one Document is a separate
  paragraph of that proof. The lagging chains are $X_{\text{chain}}$ and the growth of the slots is
  $X_{\text{slots}}$.
- **A5, moves and reuses (open).** $M \le c \cdot U_0$ and $R \le c \cdot U_0$. The specification
  marks the bound on $M$ as not implemented, since a length-changing edit moves every later value
  that $P$ reuses, and it argues the bound on $R$ without proving it where a record of the parse lets
  the parse from scratch take an iteration another way.
- **A6, published errors (proved in Lemma 7 of Documents, without insertion).** $D_P \le c \cdot U_0$,
  by [Lemma 7 of Documents](documents.md#lemma-7-published-errors) for a parse without missing-token
  insertion, which the setting requires.

## Lemma 1 (Units of the Parse From Scratch)

Under A2, A3 and A3b, $U_0 \le c \cdot (C_s + K_s (L_s + 1) \hat{n} + E_s)$ for a constant $c$. The recovered-entry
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
  iteration, so it is covered by the same bound. For a key whose values are not strings, the walk-key
  units are therefore at most $c \cdot (K_s \hat{n} + C_s + 1)$, since $B + A_u \le C_s$. A site that does
  not yet keep records (a cold run site) walks without records, and the number of its walks is at most
  $c \Phi$ by the proof of Lemma 17, so its key units are bounded the same way. The bytes of string keys
  are not bounded here: they are the units of A3b.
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
- **A walk key whose value is a string**, one unit for each UTF-8 byte at each lookup. This is A3b.
- **A suffix copy of a run site**, one unit for each element copied. The cost counts the elements
  that a walk of a run site copies from a record.
- **A syntax error built**, one unit. A recovery sits in a rule body, whose evaluation the cost
  counts, and a failed parse builds its error once. So the rows of errors add at most $C_s + 1$.
- **An entry of recovered errors taken where a result is stored**, one unit each. These are $E_s$.
- **An insertion of a missing token, and the errors of a reused result with insertions**: zero, since
  the parse has no missing-token insertion.
- **A text value of a stream**: zero, since the parse is not a stream.

Summing the rows, $U_0 \le (\text{the cost terms}) + (\text{walk-key units of non-string keys}) + E_s + 1 + (\text{A3 rows})$,
which is at most $c \cdot (C_s + K_s (L_s + 1) \hat{n} + E_s)$ for a constant $c$, since $C_s \ge 1$. $\square$

## Theorem (Document Reparse Cost)

Let $P$ be a Document parse as in the setting, and assume A1 to A6. Then, for a constant $c$ that
depends only on the grammar and the backend,

$$W \le c \cdot K_s \cdot (L_s + 1) \cdot \hat{n},$$

the form that the Linear Cost theorem gives for a parse from scratch of the text of $P$.

*Proof.* The argument has three steps.

1. **Work of $P$ in units of the parse from scratch.** By A1, A4, A5 and A6, the
   [Corollary of Documents](documents.md#corollary-work-of-a-document-parse) gives item 2 of the
   bound: $W \le c_1 \cdot (U_0 + J)$.

2. **Units of the parse from scratch.** By A2 and the Linear Cost theorem, $C_s \le
   c_2 \cdot K_s \cdot (L_s + 1) \cdot \hat{n}$. By Lemma 1, under A3 and A3b, $U_0 \le c_3 \cdot (C_s + K_s (L_s + 1) \hat{n} + E_s)$, so
   $U_0 \le c_4 \cdot K_s \cdot (L_s + 1) \cdot \hat{n}$.

3. **Copies.** By the definition of the bound, $J \le c_5 \cdot n \le c_5 \cdot \hat{n}$.

Substituting steps 2 and 3 into step 1 gives $W \le c_1 (c_4 K_s (L_s + 1) \hat{n} + c_5 \hat{n})$,
which is at most $c \cdot K_s (L_s + 1) \cdot \hat{n}$ for a constant $c$, since $K_s \ge 1$ and
$L_s \ge 0$. $\square$

The contribution of this chapter is the composition: item 2 of the bound, which the Corollary of
Documents proves from A1, A4, A5 and A6, is combined with the Linear Cost bound of the base $U_0$,
which Lemma 1 derives from A2, A3 and A3b. The chapter proves none of the assumptions.

## What the Proof Does Not Show

- **A3b, the bytes of string walk keys.** Lemma 17 does not bound the string bytes of the keys: its
  bound $\Phi = K_R \hat{n} + B + A_u + 1$ counts walks, not bytes. It could be closed by Part 2 of
  Lemma 17 with $\Phi$ bounded by $c \cdot K \hat{n}$ alone, if $B + A_u \le c \cdot K \hat{n}$ is provable from
  the memo's body evaluations and iterations; that is not shown.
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
