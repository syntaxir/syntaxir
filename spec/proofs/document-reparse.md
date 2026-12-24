# Document Reparse Cost

Arata Furukawa · Last revised 2026-12-24

This proof states the cost of a parse of a [Document](../runtime/documents.md) after edits in
terms of the $K$ of the parse from scratch, and reduces the [bound of a Document
parse](../runtime/documents.md#bound-of-a-document-parse) to what the other proofs show. Its
theorem is conditional. It holds given the assumptions listed below, and item 1 of that bound,
$U \le U_0$, is one of them. Nothing here proves item 1; [Document Parses](documents.md) and
[Linear Cost](linear-cost.md) do not prove it either, and the attempt on it is a separate chapter.

## Setting

$P$ is a parse of a Document $D$ of the engine, on any of its backends, after any sequence of
edits, whose current text is $t$ of length $n$, with $\hat{n} = n + 1$. Let $U$, $M$, $R$, $D_P$
and $J$ be the quantities of the [bound](../runtime/documents.md#bound-of-a-document-parse), with
$D_P$ the number of recovered errors that $P$ publishes, written $D$ there. Let $U_0$ be the
total of an ordinary parse of $t$ from scratch with the grammar, the start rule, the position unit,
the expectation mode and the missing-token limit of $D$, with no limit, as the bound defines it.

Let $K_0$ be the $K$ of [Classification](../runtime/parsing.md#classification) counted in that
parse from scratch, and $L_0$ its parameter $L$ of the [Setting](linear-cost.md#setting) of the
Linear Cost proof. Let $K_R$ and $L_P$ be the same parameters of $P$ itself, and $L_0$ the one
of the parse from scratch.

## Assumptions

Each assumption names the place where it is argued or stated. Those marked open are not proved
in the repository's proofs.

- **A1, item 1 (open).** $U \le U_0$. [Open Parts of Documents](documents.md#open-parts) lists
  it; the attempt is the chapter that follows this one in the proof index.
- **A2, the Linear Cost hypotheses (proved for the grammar that satisfies them).** Every rule that
  the start rule reaches satisfies conditions 1 to 5 of the [Linear Cost theorem](linear-cost.md),
  and the records of $P$ are exact, as (R1) of its setting requires. The same holds of the parse
  from scratch of $t$, which has no records of earlier parses.
- **A3, the four terms of Lemma 6 of the Documents proof (open).** $X_{\text{chain}}$, $X_{\text{move}}$,
  $X_{\text{search}}$ and $X_{\text{slots}}$ are each at most a constant times $U + M + R$.
  [Lemma 6 of Documents](documents.md#lemma-6-work-beyond-the-units) proves the bound under this
  hypothesis; the hypothesis itself is not shown.
- **A4, moves and reuses (open).** $M \le c \cdot U_0$ and $R \le c \cdot U_0$ for a constant $c$.
  The specification marks $M$ as not implemented, and $R$ as argued, not proved, where a record
  of the parse lets the parse from scratch take an iteration another way.
- **A5, errors (proved without missing-token insertion).** $D \le c \cdot U_0$ when $P$ inserts no
  missing tokens, by [Lemma 7 of Documents](documents.md#lemma-7-published-errors); with insertion
  the specification gives no such bound, and $D$ is assumed for that case.
- **A6, the parameters (argued).** $K_R$, $L_P$ and $L_0$ are at most constants for the class of
  the grammar, as in the Linear class of the Linear Cost proof. Put $L = \max(L_0, L_P)$ and
  $K = \max(K_0, K_R)$; the Linear Cost theorem then has the form of a constant times
  $K \cdot (L+1) \cdot (n+1)$ for each of $P$ and the parse from scratch.

## Lemma 1 (The K of a Document Parse)

Under A2, the $K$ of [Classification](../runtime/parsing.md#classification) of $P$ is at most
$K_0$, and $K_0$ is the same number for every parse of the text $t$ from scratch and for every
Document with that text.

*Proof.* The $K$ of Classification is counted among the calls of the reference parse
$\mathcal{R}$ of the [memoization proof](memoization.md#setting) at one position, a property of the
grammar and the text. Each call of $P$ is the counterpart of a call of $\mathcal{R}$ at the same
position with the same values of the variables ([Counterparts](linear-cost.md#setting)), so the $K$
of $P$ is at most $K_0$, as the paragraph *The $K$ of a parse* of the Linear Cost proof shows. A
Document parse compares the examined ranges of growing results and of lookahead outcomes, which
only makes it reuse less; it makes no call that $\mathcal{R}$ does not make at its position with
its values. $\square$

## Theorem (Document Reparse Cost)

Assume A1 to A6. Then, for a constant $c$ that depends only on the grammar and the backend,

$$\text{work}(P) \le c \cdot K \cdot (L + 1) \cdot \hat{n}, \qquad K = \max(K_0, K_R),$$

that is, the work of a parse of the Document after any edits has the same form as the work of a
parse of its text from scratch, with the same $K$.

*Proof.* The argument has three steps.

1. **Units of the from-scratch parse.** By A2, the Linear Cost theorem applies to the parse from
   scratch of $t$, which is a parse from the start rule whose records are exact. It has
   $U_0 \le c \cdot K_0 \cdot (L_0 + 1) \cdot (n + 1)$ for a constant $c$, which by A6 is at most
   $c' \cdot K \cdot (L + 1) \cdot \hat{n}$ with $K$ and $L$ as there.

2. **Units of $P$.** By A1, $U \le U_0$, so $U \le c' \cdot K \cdot (L + 1) \cdot \hat{n}$.

3. **Work beyond the units.** Item 3 of the bound, which [Corollary of Documents](documents.md#cost-of-a-document-parse)
   proves from Lemma 6 under A3, gives
   $\text{work}(P) \le c_3 \cdot (U + M + R + D_P + J)$. By A4 and A5, $M \le c \cdot U_0$,
   $R \le c \cdot U_0$ and $D_P \le c \cdot U_0$. By the bound's own definition, $J$ is at most a
   constant times $n$. Substituting step 2 and step 1 gives
   $\text{work}(P) \le c_4 \cdot U_0 + c_3 \cdot J \le c_5 \cdot K \cdot (L + 1) \cdot \hat{n}$,
   using $\hat{n} \ge 1$ and $J \le c \cdot n$.

This is the displayed form with the constant $c = c_5$. $\square$

The theorem does not give item 2 of the bound as it is stated, $c \cdot (U_0 + J)$, because
that needs the value of $U_0$ and not only its linear bound in $\hat{n}$ and $K$. It gives the
linear form that the Linear Cost theorem proves for a parse from scratch, for $P$.

## What the Proof Does Not Show

- **Item 1.** $U \le U_0$ is A1. Without it the theorem bounds $\text{work}(P)$ by the units of
  the parse from scratch only through $U \le c \cdot K_0 (L_0 + 1) \hat{n}$, which is not derived.
  This is the open part that the next chapter attempts.
- **Missing-token insertion.** A parse with insertion has no bound on $D$ in the specification.
  A5 is an assumption there, so the theorem is not proved for a parse that inserts tokens and
  publishes errors beyond the bound.
- **The implementation.** The bound of the specification is marked not implemented for items 2
  and 3, and the tests measure at most 4.3 times the units of a parse from scratch on a large
  grammar with pending edits ([Linear Cost](linear-cost.md)). The theorem concerns the bound, not
  that measurement.
- **Other backends.** The generated Go and TypeScript Documents are outside Lemma 6, as
  [Open Parts of Documents](documents.md#open-parts) says, so A3 is not shown for them.
