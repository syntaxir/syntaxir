# Document Reparse Cost

Arata Furukawa · Last revised 2026-12-24

This proof composes three bounds into the cost of a parse of a [Document](../runtime/documents.md)
after edits, in terms of the $K$ and the $L$ of the parse from scratch. The first is the
[Corollary of Documents](documents.md#corollary-work-of-a-document-parse), which bounds the work of
a Document parse by a constant times its own units and the reuses, errors and copies it does.
The second is Lemma 2 below, which bounds the units of a Document parse by a constant times those of
the parse of its text from scratch plus the linear bound of its text. The third
is the [Linear Cost theorem](linear-cost.md#theorem-linear-cost), which bounds the cost of a parse
from scratch. The theorem is conditional on the assumptions listed below.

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

Let $K_s$ be the greater of the $K$ of [Classification](../runtime/parsing.md#classification) of the
parse from scratch and its $K_R$, and let $L_s$ be its parameter $L$ of the
[Setting](linear-cost.md#setting) of the Linear Cost proof. These are the only parameters the
theorem uses.

## Assumptions

Each assumption names the place where it is stated or argued, and what the repository shows of it.

- **A1, the site records of Documents.** In a Document parse, every
  [run site](../runtime/parsing.md#run-sites) and every [scan site](../runtime/parsing.md#scan-sites)
  is hot from the start of the parse in each lookahead state, and every walk of a run site records
  from its first iteration. A repetition that the Document resumes walks its site with the
  iterations that it evaluates. [Skip-run sites](../runtime/parsing.md#skip-runs) keep their records
  in every parse. So the element of a site is evaluated at a position at most once by walks without
  values and once by walks with values in each lookahead state, besides the iterations up to the
  minimum and the last iteration of each walk. Lemma 2 takes these rules as given. Without them $U$
  is not bounded by $U_0$: a first parse that evaluates every walk of a site in full where the parse
  from scratch takes the site's records is quadratic where $U_0$ is linear, as on the grammar of the
  [Counterexample](#counterexample-reused-iterations).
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
- **A4, the Lemma 6 terms (not shown).** The terms $X_{\text{chain}}$, $X_{\text{search}}$ and
  $X_{\text{slots}}$ are each at most a constant times $U + R$. The
  [Corollary of Documents](documents.md#corollary-work-of-a-document-parse) takes the three terms
  of [Lemma 6](documents.md#lemma-6-work-beyond-the-units) each at most a constant times $U + R$ as
  its hypothesis; the shifts of reused values, one unit each, are part of $U + R$ there. Each of the
  three is bounded by what the Document retains, and none is shown bounded by the units of the
  parse:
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
  fails without A2: the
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
- **A7, the end iterations of walks (open).** The own events of the iterations of the walks of $P$
  up to the minimum of the repetition and of the last iteration of each walk, with the evaluations
  nested in them, are at most $c \cdot (U_0 + K_s (L_s + 1) \hat{n})$. A1 leaves these iterations to
  every walk. A walk of the parse from scratch at the same place can take a record before its first
  iteration, and the element of a site can examine input of any length before it fails, by a
  repetition of one character inside it that is no site. So the number of walks of $P$ alone does
  not bound them, and no lemma here does.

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

A Document resumes its own records as well. Its first parse of $x^m$ walks `e*` from each $i < m$.
The iterations that such a walk takes from a record of the site reach the run record of the
Document ([Run Sites](../runtime/parsing.md#run-sites)), so the Document records at each $i$ a run of
all $m - i$ iterations when there are at least 16
([Reuse Model](../runtime/documents.md#reuse-model)). The appended `x` is an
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

## Lemma 2 (Units of a Document Parse)

Under A1, A2 and A7, $U \le c \cdot (U_0 + K_s (L_s + 1) \hat{n})$ for a constant $c$ of the grammar.
The units of $P$ outside contexts of growths, apart from the keys of walks and the iterations at the
ends of walks, are at most $c \cdot U_0$.

Write $S$ for the parse from scratch of $U_0$. An **evaluation** is the evaluation of a body of a
rule or of its value-free twin: at a call, at a step of a growth, or where the parse enters its
start rule. A **site** is a [skip-run site](../runtime/parsing.md#skip-runs), a
[run site](../runtime/parsing.md#run-sites) or a [scan site](../runtime/parsing.md#scan-sites). The
**own events** of an evaluation are the events of [Compute Units](../runtime/parsing.md#compute-units)
that it counts outside the evaluations nested in it and outside the iterations of the walks of sites.
Among them are the call and the key of each call that it makes, the walks that it enters, and the
entries of recovered errors that its store takes. The own events of an iteration of a walk are
defined in the same way. The key of a walk, counted at its start or at a lookup of a slot, is an own
event of no evaluation or iteration. Every other event of $P$ is an own event of exactly one
evaluation or iteration, since a Document parse counts no suffix copy
([Compute Units](../runtime/parsing.md#compute-units)). So $U$ is the sum of these own events and
the keys of walks.

The **signature** of an evaluation is its rule or twin, its position, its binding level, the values
of the variables that the rule reads, and, in a context of growths, the growths of its context
together with the growing results and outcomes of lookaheads that it reads. The signature leaves out
whether the evaluation is inside a lookahead or a `skip`. The signature of an iteration is its site,
its position and the values that the variables of the key of the site hold at its start: the rest
of a walk is a function of these and of the input ([Run Sites](../runtime/parsing.md#run-sites)), and
the records of a site are kept under them. An iteration of a walk is an **end iteration** when it
is one of the iterations up to the minimum of the repetition or the last iteration of the walk, and
an **inner iteration** otherwise.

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
with one signature. Their own events leave out the keys of walks, which differ between the parses:
a Document looks up the slot of each iteration after the minimum, and a parse from scratch only
those of a site that it keeps records for.

*Step 2 (inclusion).* For every evaluation $e$ of $P$ outside every context of growths, $S$
evaluates the signature of $e$, and for every iteration that $P$ evaluates there, $S$ evaluates its
signature. By induction on the nesting of evaluations in $P$: both parses enter the start rule at 0
with the initial values of the variables. Let $e$ be nested in $e'$ at a call $k$, directly or
inside an iteration $i$ of $e'$. By induction $S$ has an evaluation $f'$ of the signature of $e'$. By
Step 1 the walk of $f'$ at the place of the walk of $i$ makes the iteration of the signature of $i$
logically. $f'$ either evaluates that iteration or takes it from a record, and a record of $S$ is
made by an iteration of $S$ that it evaluated with that signature
([Run Sites](../runtime/parsing.md#run-sites), [Scan Sites](../runtime/parsing.md#scan-sites)). That
iteration, or $f'$ itself when $k$ is in no iteration, makes the call $k'$ that corresponds to $k$,
with the signature of $e$. $S$ evaluates $k'$, or its memo answers it. That entry was stored by an
evaluation of $S$ with the same signature, since a memo key fixes the signature, and an entry
computed outside a lookahead also answers calls inside one. The claim for iterations is the same
argument at a walk. So "the calls that $P$ evaluates" are calls whose signatures $S$ evaluates, not
calls that $S$ makes at the same place.

*Step 3 (multiplicity).* There is a map $\varphi$ from the evaluations of $P$ outside every context
of growths to those of $S$, with equal signatures, under which each evaluation of $S$ has at most a
constant number of preimages.

- For a rule that $S$ memoizes, $\varphi(e)$ is an evaluation of $S$ with the signature of $e$ (Step 2).
  $P$ evaluates each such signature at most twice, once inside and once outside lookaheads and
  `skip`s. A Document stores the result of every evaluation outside contexts of growths
  ([Reuse Model](../runtime/documents.md#reuse-model)), and a store never narrows the calls that an
  entry answers ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). Within one
  parse an entry that it stores neither lags nor is dropped, since edits come between parses. A
  lookup of a rule that a parse from scratch memoizes finds the entry of its key in a chain of any
  length ([Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)).
- For a transient rule, which $S$ evaluates at every call, $\varphi(e)$ is the evaluation of $S$ at the
  call $k'$ of Step 2. Its preimages are evaluations at the place of $k'$ in the preimages of the
  evaluation or inner iteration of $S$ that makes $k'$. By A1, $P$ evaluates each signature of an
  inner iteration at most four times, once in each lookahead state with and without values. The
  calls of rules called from one place, followed from a memoized rule or the start rule, form chains
  of at most a constant length, since a cycle of such calls passes through the start rule
  ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). So the number of preimages
  is at most a constant: 2 for a memoized rule, and for a transient rule at most the number of
  preimages of its caller plus 4 for each such link. Transient evaluations nested in end iterations
  are counted with those iterations in A7.

By A1, each signature of an inner iteration has at most four evaluations in $P$, and by Step 2 at
least one in $S$.

*Step 4 (summing).* Five groups of events make up $U$.

1. *Outside contexts, apart from entries, walk keys and end iterations.* By Step 1, the own events
   of $e$ apart from the entries are those of $\varphi(e)$, and those of an inner iteration of $P$
   are those of an iteration of $S$ with the same signature. By Step 3 they add up to at most a
   constant times those of $S$, which are at most $U_0$.
2. *Entries.* The entries that a store of $P$ takes are entries that the evaluation recorded at its
   own level. Each is an error that a recovery of that evaluation or of a nested evaluation that
   stored nothing built, or the list of a nested result that a call answered or evaluated. Each error
   is taken in a list at most once, by the first store above it. So the entries of $P$ are at most its
   syntax errors built plus its calls, which the other groups bound.
3. *Keys of walks.* $P$ counts the key of a walk at most once at its start and once for each
   iteration after the minimum. A key is at most a constant times $L_s + 1$ units, as in Lemma 1.
   There are at most a constant times as many walks of $P$ as of $S$, since each lies in an
   evaluation or iteration of $P$ whose image holds the walk at its place. By Step 3 there are also
   at most a constant times as many inner iterations as $S$ evaluates. Both counts are at most
   $c \cdot K_s \hat{n}$ by Lemma 1, from Lemma 17 of Linear Cost, so the keys are at most
   $c \cdot K_s (L_s + 1) \hat{n}$.
4. *Contexts of growths.* *Families in every parse* of
   [Lemma 5 of Linear Cost](linear-cost.md#lemma-5-growth) covers a Document parse that answers
   calls in a context of growths from the memo, from kept results or from runs of steps. It asks
   nothing of what that parse finds equal, so the identity shortcut and the cap of 64 pairs do not
   matter, and neither do the values that a Document shares differently from a parse from scratch.
   It bounds the activations that growth steps and evaluations in contexts own by those of a parse
   of the Setting. Under A2 those are at most $c \cdot K_s (L_s + 1) \hat{n}$ units, as in the proof
   of the [Linear Cost theorem](linear-cost.md#theorem-linear-cost).
5. *End iterations.* These are A7.

Adding the five groups gives the bound. $\square$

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

Let $P$ be a Document parse as in the setting, and assume A1 to A7. Then, for a constant $c$ that
depends only on the grammar and the backend,

$$W \le c \cdot K_s \cdot (L_s + 1) \cdot \hat{n},$$

the form that the Linear Cost theorem gives for a parse from scratch of the text of $P$.

*Proof.* The argument has three steps.

1. **Work of $P$ in its own units.** By A4, the
   [Corollary of Documents](documents.md#corollary-work-of-a-document-parse) gives item 3 of the
   bound: $W \le c_0 \cdot (U + R + D_P + J)$. By A5 and A6, $R + D_P \le c \cdot U_0$.
   By Lemma 2, under A1, A2 and A7, $U \le c \cdot (U_0 + K_s (L_s + 1) \hat{n})$. So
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
of the assumptions; its counterexample shows that A5 does not hold without A2.

## What the Proof Does Not Show

- **Item 1 with the constant 1.** Lemma 2 bounds $U$ by a constant times $U_0$ plus
  $K_s (L_s + 1) \hat{n}$, and its remark shows that the constant is more than 1 for a parse after
  edits.
- **The end iterations of walks.** A7 is open. Whether the
  first parse of a Document counts at most $U_0$, as
  [Compute Units](../runtime/parsing.md#compute-units) states, is not shown here.
- **Item 1 without A1.** Lemma 2 needs the site records of A1. A Document parse that walks a site in
  full where the parse from scratch takes its records is not bounded by it.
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
  not isolate the ratio $U / U_0$ of the units that $P$ counts.
