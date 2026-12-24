# Document Reparse Cost

Arata Furukawa · Last revised 2026-12-24

This proof composes two bounds into the cost of a parse of a [Document](../runtime/documents.md)
after edits, in terms of the $K$ and the $L$ of the parse from scratch and of the parse itself.
The first is the [Corollary of Documents](documents.md#corollary-work-of-a-document-parse), which
bounds the work of a Document parse by a constant times its units under four assumptions. The
second is the [Linear Cost theorem](linear-cost.md#theorem-linear-cost), which bounds the cost of a
parse from scratch. The theorem is conditional. Item 1 of the
[bound of a Document parse](../runtime/documents.md#bound-of-a-document-parse), $U \le U_0$, is
one of its assumptions, and this proof does not show it.

## Setting

$P$ is a parse of a [Document](../runtime/documents.md) of the engine, on any of its backends,
after any sequence of edits. Its current text is $t$, of length $n$, and $\hat{n} = n + 1$. The
Document has no missing-token insertion, and $P$ runs with no change notifications: the
[Lemma 6 of Documents](documents.md#lemma-6-work-beyond-the-units) that the theorem uses is stated
for parses without them, so both restrictions are part of the setting.

Write $U$ for the compute units of $P$, $W$ for its work, $M$, $R$ and $J$ for the quantities of the
bound, and $D_P$ for the number of recovered errors that $P$ publishes. Write $U_0$ for the compute
units of an ordinary parse of $t$ from scratch with the grammar, the start rule, the position unit,
the expectation mode and the missing-token limit of the Document, with no limit, as the bound
defines it. The compute units of a parse are its cost: the spec's units are the exact count of the
[Cost](../runtime/parsing.md#cost) of a parse, so the
[Linear Cost theorem](linear-cost.md#theorem-linear-cost), which bounds that cost, bounds $U_0$.

Let $K_s$ and $L_s$ be the $K$ and the $L$ of the parse from scratch, with $K_s$ the greater of
its $K$ of [Classification](../runtime/parsing.md#classification) and its $K_R$, and $L_s$ its
parameter $L$ of the [Setting](linear-cost.md#setting) of the Linear Cost proof. Let $K_P$ and $L_P$
be the same parameters of $P$, and put $K = \max(K_s, K_P)$ and $L = \max(L_s, L_P)$.

## Assumptions

Each assumption names the place where it is stated or argued, and what the repository shows of it.

- **A1, item 1 (open).** $U \le U_0$. [Open Parts of Documents](documents.md#open-parts) lists it,
  and no lemma of the repository's proofs shows it.
- **A2, the Linear Cost hypotheses (outlined).** Every rule that the start rule reaches satisfies
  conditions 1 to 5 of the [Linear Cost theorem](linear-cost.md#theorem-linear-cost), and the
  parse from scratch of $t$ has exact records, as (R1) of the setting requires. The theorem rests on
  [Lemmas 4 and 5](linear-cost.md#lemma-4-scanned-cost), which the Linear Cost proof outlines and
  does not complete. So this hypothesis is inherited from an outlined proof.
- **A3, the four terms of Lemma 6 of Documents (not shown).** The terms $X_{\text{chain}}$,
  $X_{\text{move}}$, $X_{\text{search}}$ and $X_{\text{slots}}$ are each at most a constant times
  $U + M + R$. [Lemma 12 of Linear Cost](linear-cost.md#lemma-12-document-units) and its
  [corollary](linear-cost.md#corollary-compute-of-a-document-parse) bound the units of a Document
  parse, and the gap that its deletions leave, but they do so amortized over the edits of one
  Document and not per parse. The gap is not bounded by $U$: repeated edits at one position can
  leave lagging entries that a later lookup walks. So A3 is not shown, and the specification does not
  claim it for every parse of the current engine.
- **A4, moves and reuses (open).** $M \le c \cdot U_0$ and $R \le c \cdot U_0$. The specification
  marks the bound on $M$ as not implemented, since a length-changing edit moves every later value
  that $P$ reuses, and it argues the bound on $R$ without proving it where a record of the parse lets
  the parse from scratch take an iteration another way.
- **A5, published errors (proved here only without insertion).** $D_P \le c \cdot U_0$. This holds by
  [Lemma 7 of Documents](documents.md#lemma-7-published-errors) for a parse without missing-token
  insertion, which the setting requires.

## Theorem (Document Reparse Cost)

Let $P$ be a Document parse as in the setting, and assume A1 to A5. Then, for a constant $c$ that
depends only on the grammar and the backend,

$$W \le c \cdot K \cdot (L + 1) \cdot \hat{n}, \qquad K = \max(K_s, K_P), \quad L = \max(L_s, L_P),$$

so the work of a Document parse after edits has the form that the Linear Cost theorem gives for a
parse from scratch, with the parameters of both parses.

*Proof.* The argument composes two bounds, and it uses the parse from scratch only through $U_0$.

1. **Work of $P$ in units of the parse from scratch.** By A1 to A5, the
   [Corollary of Documents](documents.md#corollary-work-of-a-document-parse) gives item 2 of the
   bound: $W \le c_1 \cdot (U_0 + J)$. The corollary needs A1 for $U$, A3 for the four terms, A4 for
   $M$ and $R$, and A5 for $D_P$.

2. **Units of the parse from scratch.** By A2, the Linear Cost theorem applies to the parse from
   scratch of $t$, and its cost, which is $U_0$, satisfies
   $U_0 \le c_2 \cdot K_s \cdot (L_s + 1) \cdot \hat{n}$.

3. **Copies.** By the definition of the bound, $J \le c_3 \cdot n \le c_3 \cdot \hat{n}$.

Substituting steps 2 and 3 into step 1 gives $W \le c_1 (c_2 K_s (L_s+1) \hat{n} + c_3 \hat{n})$. Since
$K_s \ge 1$ and $L_s \ge 0$, this is at most $c \cdot K \cdot (L+1) \cdot \hat{n}$ for
$c = c_1 (c_2 + c_3)$, because $K_s \le K$ and $L_s \le L$. $\square$

The contribution of this chapter is the composition. The Corollary of Documents proves item 2 from
A1, A3, A4 and A5, and the Linear Cost theorem gives the base $U_0$ in the form of $K$ and $L$. The
chapter proves none of the assumptions.

## What the Proof Does Not Show

- **Item 1.** $U \le U_0$ is A1. Without it the corollary's base $U_0$ is not an upper bound on the
  units that $P$ counts, so the theorem does not follow. Proving A1 is the open part of the cost of a
  Document parse, which [Open Parts of Documents](documents.md#open-parts) describes.
- **Missing-token insertion.** A parse with insertion is outside the setting. The Linear Cost
  classes and the bound of Lemma 7 do not cover it, so the theorem says nothing about such a parse.
- **Change notifications.** A parse with change notifications is outside Lemma 6, as the setting
  says.
- **Other backends.** The generated Go and TypeScript Documents are outside Lemma 6, as
  [Open Parts of Documents](documents.md#open-parts) says, so A3 is not shown for them. The theorem
  is stated for the engine only.
- **The implementation.** The specification marks items 2 and 3 of the bound as not implemented.
  The measurements of the repository, at most 4.3 times the units of a parse from scratch on a large
  grammar with pending edits ([Corollary of Compute of a Document Parse](linear-cost.md#corollary-compute-of-a-document-parse)),
  compare the units of a Document parse with those of a parse from scratch, which is the ratio of
  item 1, and not the work $W$ that the theorem bounds.
