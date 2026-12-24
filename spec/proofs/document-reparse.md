# Document Reparse Cost

Arata Furukawa · Last revised 2026-12-24

This proof composes three bounds into the cost of a parse of a [Document](../runtime/documents.md)
after edits, in terms of the $K$ and the $L$ of the parse from scratch. The first is the
[Corollary of Documents](documents.md#corollary-work-of-a-document-parse), which bounds the work of
a Document parse by a constant times its own units and the moves, reuses, errors and copies it does.
The second is Lemma 2 below, which bounds the units of a Document parse by a constant times those of
the parse of its text from scratch, together with the suffix copies that its walks take. The third
is the [Linear Cost theorem](linear-cost.md#theorem-linear-cost), which bounds the cost of a parse
from scratch. The theorem is conditional on the assumptions listed below.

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

- **A1, the site records of Documents (to be specified).** Within $P$, every
  [run site](../runtime/parsing.md#run-sites) and [scan site](../runtime/parsing.md#scan-sites) keeps
  records from the start of the parse, every walk of a site records from its first iteration, a
  repetition that resumes a run walks its site with the iterations it evaluates, and growing results
  and the outcomes of lookaheads in a context of growths are compared by value and outcome alone, as
  in an ordinary parse. These are the rules that a Document parse is to follow. The text of
  [Run Sites](../runtime/parsing.md#run-sites) and
  [Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules) does not state them yet, and
  without them $U$ is not bounded by $U_0$: a first parse that evaluates every walk of a site in full
  where the parse from scratch takes the site's records is quadratic where $U_0$ is linear.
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

## Lemma 2 (Units of a Document Parse)

Under A1 and A2, $U \le c \cdot (U_0 + K_s (L_s + 1) \hat{n})$ for a constant $c$ of the grammar.
Apart from the suffix copies of the walks of $P$, the units of $P$ are at most $c \cdot U_0$.

Write $S$ for the parse from scratch of $U_0$. An **evaluation** is the evaluation of a body of a
rule or of its value-free twin: at a call, at a step of a growth, or where the parse enters its
start rule. The **own events** of an evaluation are the events of
[Compute Units](../runtime/parsing.md#compute-units) that it counts outside the evaluations nested
in it and outside the iterations of the walks of sites. Among them are the call and the key of each
call that it makes, the walks that it enters, and the entries of recovered errors that its store
takes. The own events of an iteration of a walk of a site are defined in the same way. Every event of
a parse is an own event of exactly one evaluation or iteration, or is a suffix copy, so the units of
a parse are the sum of these.

The **signature** of an evaluation is its rule or twin, its position, its binding level, the values
of the variables that the rule reads, and, in a context of growths, the growths of its context
together with the growing results and outcomes of lookaheads that it reads. The signature leaves out
whether the evaluation is inside a lookahead or a `skip`. The signature of an iteration is its site,
its position and the values that the variables of the key of the site hold at its start: the rest
of a walk is a function of these and of the input ([Run Sites](../runtime/parsing.md#run-sites)), and
the records of a site are kept under them.

*Step 1 (same signature, same evaluation).* Two evaluations of $t$ with one signature, in $P$ or in
$S$, make the same calls with the same signatures in the same order, and have the same outcome. They
also count the same own events, apart from the entries of recovered errors that their stores take.
The outcome of an evaluation is a function of its signature and of $t$. A call that a memo entry, a
kept result or a record answers returns what its evaluation returns, by the
[Theorem of Documents](documents.md#theorem-document-parses-equal-fresh-parses) in $P$ and by the
[memoization proof](memoization.md#setting) in $S$. So each step of the body sees the same values
and positions in both evaluations. Being inside a lookahead changes which results answer a call,
whether recovered errors remain after the lookahead, and the expectations recorded. None of these
changes a call, a terminal, a value built or a syntax error built. The same holds of two iterations
with one signature.

*Step 2 (inclusion).* For every evaluation $e$ of $P$, $S$ evaluates the signature of $e$, and for
every iteration that $P$ evaluates, $S$ evaluates its signature. By induction on the nesting of
evaluations in $P$: both parses enter the start rule at 0 with the initial values of the variables.
Let $e$ be nested in $e'$ at a call $k$, directly or inside an iteration $i$ of $e'$. By induction
$S$ has an evaluation $f'$ of the signature of $e'$. By Step 1 the walk of $f'$ at the place of the
walk of $i$ makes the iteration of the signature of $i$ logically. $f'$ either evaluates that
iteration or takes it from a record, and a record of $S$ is made by an iteration of $S$ that it
evaluated with that signature ([Run Sites](../runtime/parsing.md#run-sites)). That iteration, or
$f'$ itself when $k$ is in no iteration, makes the call $k'$ that corresponds to $k$, with the
signature of $e$. $S$ evaluates $k'$, or its memo or a result kept in the context answers it. That
entry or result was stored by an evaluation of $S$ with the same signature, since a memo key and a
kept result fix the signature, and an entry computed outside a lookahead also answers calls inside
one. The claim for iterations is the same argument at a walk.

*Step 3 (multiplicity).* There is a map $\varphi$ from the evaluations of $P$ to those of $S$, with
equal signatures, under which each evaluation of $S$ has at most a constant number of preimages.

- For a rule that $S$ memoizes, $\varphi(e)$ is an evaluation of $S$ with the signature of $e$ (Step 2).
  $P$ evaluates each such signature at most twice, once inside and once outside lookaheads and
  `skip`s. A Document stores the result of every evaluation
  ([Reuse Model](../runtime/documents.md#reuse-model)), and a store never narrows the calls that an
  entry answers ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). Within one
  parse an entry that it stores neither lags nor is dropped, since edits come between parses. A
  lookup of a rule that a parse from scratch memoizes finds the entry of its key in a chain of any
  length ([Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)). In a context
  of growths, the rule of [Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules) evaluates
  a call or step at most once in each lookahead state for each combination of the growing results and
  outcomes that it reads, which A1 compares as $S$ does.
- For a transient rule, which $S$ evaluates at every call, $\varphi(e)$ is the evaluation of $S$ at the
  call $k'$ of Step 2. Its preimages are evaluations at the place of $k'$ in the preimages of the
  evaluation or iteration of $S$ that makes $k'$. By A1, $P$ evaluates each signature of an iteration
  at most four times: once in each lookahead state, with and without values. After that the record
  that the walk made at that position answers every later walk that reaches it. The calls of rules
  called from one place, followed from a memoized rule or the start rule, form chains of at most a
  constant length, since a cycle of such calls passes through the start rule
  ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). So the number of preimages is
  at most a constant: 2 for a memoized rule, and for a transient rule at most the number of
  preimages of its caller plus 4 for each such link.

The same argument bounds the iterations: each signature of an iteration has at most four evaluations
in $P$ and at least one in $S$.

*Step 4 (summing).* By Step 1, the own events of $e$ apart from the entries are those of
$\varphi(e)$, and those of an iteration of $P$ are those of an iteration of $S$ with the same
signature. By Step 3, these own events of $P$ add up to at most a constant times those of $S$, which
are at most $U_0$. The entries that a store of $P$ takes are entries that the evaluation recorded at
its own level. Each is an error that a recovery of that evaluation or of a nested evaluation that
stored nothing built, or the list of a nested result that a call answered or evaluated. Each error is
taken at most once in a list, where the first store above it takes it. So the entries of $P$ are at
most its syntax errors built plus its calls, which are among the own events already bounded. This
leaves the suffix copies of the walks of $P$. *Suffix copies in every parse* of
[Lemma 5 of Linear Cost](linear-cost.md#lemma-5-growth) covers a Document parse that keeps records and
resumes runs. It bounds them by a constant times the iterations of the parse $\mathcal{P}$ of
*Families in every parse*, which keeps no record and is a parse of the Setting of that proof. Under A2
those iterations are at most $c \cdot K_s (L_s + 1) \hat{n}$, as in the proof of the
[Linear Cost theorem](linear-cost.md#theorem-linear-cost). $\square$

The constant cannot be 1 for a parse after edits. Take a rule $k$ that a parse from scratch memoizes,
called once by a rule $r$ at a position $q$ and later, at $q$ again, first inside a lookahead and
then outside it, as `&k k`. Take a text on which an ordinary parse stores the first evaluation of
$k$, because its calls have repeated often enough before $q$. $S$ evaluates $k$ once, inside $r$,
and that entry, made outside every lookahead, answers both later calls. In a Document, let the entry
of $r$ at $q$ be found by every parse while more than 128 edits elsewhere pass. The entry of $k$ at
$q$ is never looked up, since the reused result of $r$ makes no call, so it lags and is absent. If
the last edit makes the text reach `&k k`, then $P$ reuses $r$ and evaluates $k$ twice: inside the
lookahead, where it stores an entry that answers no call outside one, and outside it. $U - U_0$ is
then about the units of one evaluation of $k$. Step 3 allows exactly this factor of two.

## Theorem (Document Reparse Cost)

Let $P$ be a Document parse as in the setting, and assume A1 to A6. Then, for a constant $c$ that
depends only on the grammar and the backend,

$$W \le c \cdot K_s \cdot (L_s + 1) \cdot \hat{n},$$

the form that the Linear Cost theorem gives for a parse from scratch of the text of $P$.

*Proof.* The argument has three steps.

1. **Work of $P$ in its own units.** By A4, the
   [Corollary of Documents](documents.md#corollary-work-of-a-document-parse) gives item 3 of the
   bound: $W \le c_0 \cdot (U + M + R + D_P + J)$. By A5 and A6, $M + R + D_P \le c \cdot U_0$.
   By Lemma 2, under A1 and A2, $U \le c \cdot (U_0 + K_s (L_s + 1) \hat{n})$. So
   $W \le c_1 \cdot (U_0 + K_s (L_s + 1) \hat{n} + J)$.

2. **Units of the parse from scratch.** By A2 and the Linear Cost theorem, $C_s \le
   c_2 \cdot K_s \cdot (L_s + 1) \cdot \hat{n}$. By Lemma 1, under A3, $U_0 \le c_3 \cdot (C_s + K_s (L_s + 1) \hat{n} + E_s)$, so
   $U_0 \le c_4 \cdot K_s \cdot (L_s + 1) \cdot \hat{n}$.

3. **Copies.** By the definition of the bound, $J \le c_5 \cdot n \le c_5 \cdot \hat{n}$.

Substituting steps 2 and 3 into step 1 gives $W \le c_1 ((c_4 + 1) K_s (L_s + 1) \hat{n} + c_5 \hat{n})$,
which is at most $c \cdot K_s (L_s + 1) \cdot \hat{n}$ for a constant $c$, since $K_s \ge 1$ and
$L_s \ge 0$. $\square$

The contribution of this chapter is Lemma 2 and the composition: item 3 of the bound, which the
Corollary of Documents proves from A4, is combined with Lemma 2 for the units of $P$ and with the
Linear Cost bound of the base $U_0$, which Lemma 1 derives from A2 and A3. The chapter proves none
of the assumptions.

## What the Proof Does Not Show

- **Item 1 with the constant 1.** Lemma 2 bounds $U$ by a constant times $U_0$ and the suffix
  copies, and its remark shows that the constant is more than 1 for a parse after edits. Whether the
  first parse of a Document counts at most $U_0$, as
  [Compute Units](../runtime/parsing.md#compute-units) states, is not shown here.
- **Item 1 without A1.** Lemma 2 needs the site records of A1. A Document parse that walks a site in
  full where the parse from scratch takes its records is not bounded by it.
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
  not isolate the ratio $U / U_0$ of the units that $P$ counts.
