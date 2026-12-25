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
  in every parse. So the element of a run site or a skip-run site is evaluated at a position at most
  once by walks without values and once by walks with values in each lookahead state, besides the
  iterations up to the minimum and the last iteration of each walk. The characters that a walk of
  a scan site matches from a start are a function of the site, the start and the input. A walk that
  matches more than `T` characters from a start looks up the record of the start once it has matched
  `T` of them and takes it if there is one, so at most one such walk from a start in each lookahead
  state takes no record. The records of $P$ are exact,
  as (R1) of the [Setting](linear-cost.md#setting) of Linear Cost requires and
  [Run Sites](../runtime/parsing.md#run-sites) states. Lemma 2 takes these rules as given. Without
  them $U$ is not bounded by $U_0$: a first parse that evaluates every walk of a site in full where
  the parse from scratch takes the site's records is quadratic where $U_0$ is linear, as on the
  grammar of the [Counterexample](#counterexample-reused-iterations).
- **A2, the Linear Cost hypotheses (outlined).** Every rule that the start rule reaches satisfies
  conditions 1 to 5 of the [Linear Cost theorem](linear-cost.md#theorem-linear-cost), and the parse
  from scratch of $t$ has exact records, as (R1) of the setting requires. The theorem rests on
  [Lemmas 4 and 5](linear-cost.md#lemma-4-scanned-cost), which the Linear Cost proof outlines and
  does not complete.
- **A3, the visits of lists (narrow, assumed).** One row of
  [Compute Units](../runtime/parsing.md#compute-units) has no term of the cost that bounds it: the
  visit of each element by `map`, `filter`, `foldl` and `foldr`, one unit per visit, where a list that
  is visited again is visited again. The assumption is that these units are at most a constant times
  $K_s (L_s + 1) \hat{n}$, in the parse from scratch and in the parse $\mathcal{P}$ of Lemma 2, which
  keeps no record. It is not shown here.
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

Under A1 to A3, $U \le c \cdot (U_0 + K_s (L_s + 1) \hat{n})$ for a constant $c$ of the grammar.
The units of the covered part of $P$, defined below, are at most $c \cdot U_0$.

A limit only stops $P$ earlier, and the units it counts up to then are those that the same parse
without the limit counts up to that point, so the lemma takes $P$ to stop at no limit. Write $S$ for
the parse from scratch of $U_0$, and $\mathcal{P}$ for the parse that
[*Families in every parse*](linear-cost.md#lemma-5-growth) in Lemma 5 of Linear Cost pairs with $P$:
the parse of the same text, of the same kind, with the same entries from earlier parses, that keeps no
record of any site, resumes no run and answers nothing in contexts of growths. That claim applies to
$P$: $P$ is a Document parse whose records are exact (A1) and that stops at no limit, and the claim
asks nothing of what $P$ stores, answers or finds equal in a context of growths, so the identity
shortcut and the cap of 64 pairs of growth comparisons do not matter.

An **evaluation** is the evaluation of a body of a rule or of its value-free twin: at a call, at a
step of a growth, or where the parse enters its start rule. A **site** is a
[skip-run site](../runtime/parsing.md#skip-runs), a [run site](../runtime/parsing.md#run-sites) or a
[scan site](../runtime/parsing.md#scan-sites). The **own events** of an evaluation are the events of
[Compute Units](../runtime/parsing.md#compute-units) that it counts outside the evaluations nested in
it and outside the iterations of the walks of sites. Among them are the call and the key of each call
that it makes, and the entries of recovered errors that its store takes. The own events of an
iteration of a walk are defined in the same way. The key of a walk, counted at its start or at a
lookup of a slot, is an own event of no evaluation or iteration. Every other event of $P$ is an own
event of exactly one evaluation or iteration, since a Document parse counts no suffix copy
([Compute Units](../runtime/parsing.md#compute-units)). So $U$ is the sum of these own events and the
keys of walks.

The **signature** of an evaluation outside every context of growths is its rule or twin, its
position, its binding level and the values of the variables that the rule reads. It leaves out
whether the evaluation is inside a lookahead or a `skip`. The signature of an iteration of a run site
or a skip-run site is its site, its position and the values that the variables of the key of the
site hold at its start: the rest of a walk is a function of these and of the input
([Run Sites](../runtime/parsing.md#run-sites)), and the records of a site are kept under them. The
signature of a walk of a scan site is its site and its start. An iteration of a walk of a run site or
a skip-run site is an **end iteration** when it is one of the iterations up to the minimum of the
repetition or the last iteration of the walk, and an **inner iteration** otherwise. A walk of a scan
site is **full** when it matches more than `T` characters and takes no record, and **short**
otherwise: a short walk matches at most `T` characters before it ends or takes the record of its
start.

The **covered part** of $P$ is made of the evaluations outside every context of growths that are not
growth steps, the inner iterations and the full walks of scan sites, each of them contained in no
evaluation or iteration that is outside the covered part. The evaluation where $P$ enters its start
rule is covered. An evaluation called at a step of a growth, such as the call of `t` after `"+"` in
`e = e "+" t / t`, is outside the covered part even when it is outside every context of growths.

*Step 1 (same signature, same events).* Call an evaluation **context-free** when it is outside every
context of growths, or in one but reads no growing result and observes no lookahead that read one;
such an evaluation takes the steps that its call takes outside every context
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)), and the memo stores only the
results of such evaluations. Two context-free evaluations of $t$ with one signature, in $P$ or in $S$, make the same calls with the same signatures in the same order, and
have the same outcome. They also count the same own events, apart from the entries of recovered
errors that their stores take. The outcome of an evaluation is a function of its signature and of
$t$. A call that a memo entry, a kept result or a record answers returns what its evaluation returns,
by the [Theorem of Documents](documents.md#theorem-document-parses-equal-fresh-parses) in $P$ and by
the [memoization proof](memoization.md#setting) in $S$. So each step of the body sees the same values
and positions in both evaluations. Being inside a lookahead changes which results answer a call,
whether recovered errors remain after the lookahead, and the expectations recorded. None of these
changes a call, a terminal, a value built or a syntax error built. The same holds of two iterations
of a run site or a skip-run site with one signature, and of two full walks of a scan site with one
signature, which match the same characters. These own events leave out the keys of walks, which
differ between the parses: a Document looks up the slot of each iteration after the minimum, and a
parse from scratch only those of a site that it keeps records for.

*Step 2 (inclusion).* For every evaluation and every inner iteration of the covered part of $P$, $S$
evaluates its signature, and for every full walk of a scan site there, $S$ walks the scan site in
full from its start. By induction on the nesting in $P$: both parses enter the start rule at 0 with
the initial values of the variables. Let $e$ be covered and nested in $e'$ at a call $k$, directly or
inside an inner iteration $i$ of $e'$. Then $e'$ and $i$ are covered, and by induction $S$ has an
evaluation $f'$ of the signature of $e'$. By Step 1 the walk of $f'$ at the place of the walk of $i$
makes the iteration of the signature of $i$ logically. $f'$ either evaluates that iteration or takes
it from a record, and a record of $S$ is made by an iteration of $S$ that it evaluated with that
signature ([Run Sites](../runtime/parsing.md#run-sites)). That iteration, or $f'$ itself when $k$ is
in no iteration, makes the call $k'$ that corresponds to $k$, with the signature of $e$. $S$
evaluates $k'$, or its memo answers it. That entry was stored by an evaluation of $S$ with the same
signature, since a memo key fixes the signature, and an entry computed outside a lookahead also
answers calls inside one. The claim for inner iterations is the same argument at a walk. For a full
walk of a scan site from a start $q$ in a covered $e'$, $f'$ walks the site from $q$ at the same
place. Every walk from $q$ matches the same characters, more than `T` of them, and the first walk of
$S$ from $q$ finds no record of $q$, since a walk takes only the record of its own start, which an
earlier walk from that start made ([Scan Sites](../runtime/parsing.md#scan-sites)); so it is full. So "the calls that $P$ evaluates" are calls whose
signatures $S$ evaluates, not calls that $S$ makes at the same place.

*Step 3 (multiplicity).* There is a map $\varphi$ from the evaluations of the covered part of $P$ to
those of $S$, with equal signatures, under which each evaluation of $S$ has at most a constant number
of preimages.

- For a rule that $S$ memoizes, $\varphi(e)$ is an evaluation of $S$ with the signature of $e$ (Step 2).
  $P$ evaluates each such signature outside contexts of growths at most twice, once inside and once
  outside lookaheads and `skip`s, and inside them only with missing-token insertion,
  since a Document evaluates any other memoized call there, a leader's too, as one outside them
  ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). A Document stores the result
  of every evaluation outside contexts of growths ([Reuse Model](../runtime/documents.md#reuse-model)), and a store never narrows the calls
  that an entry answers ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). Within
  one parse an entry that it stores neither lags nor is dropped, since edits come between parses. A
  lookup of a rule that a parse from scratch memoizes finds the entry of its key in a chain of any
  length ([Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)).
- For a transient rule, which $S$ evaluates at every call, $\varphi(e)$ is the evaluation of $S$ at the
  call $k'$ of Step 2. Its caller in $P$ is covered, an evaluation or an inner iteration. Its
  preimages are evaluations at the place of $k'$ in the covered preimages of the evaluation or inner
  iteration of $S$ that makes $k'$. By A1, $P$ evaluates each signature of an inner iteration at most
  four times, once in each lookahead state with and without values. The calls of rules called from
  one place, followed from a memoized rule or the start rule, form chains of at most a constant
  length, since a cycle of such calls passes through the start rule
  ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). So the number of preimages
  is at most a constant: 2 for a memoized rule, and for a transient rule at most the number of
  preimages of its caller plus 4 for each such link.

By A1, each signature of an inner iteration has at most four evaluations in $P$, and each signature
of a full walk of a scan site at most two, one in each lookahead state. By Step 2, $S$ has at least
one of each.

*Step 4 (images in the record-free parse).* By
[*Copies in every parse*](linear-cost.md#lemma-5-growth) in Lemma 5 of Linear Cost, every
evaluation $e$ of $P$ has an image $\bar{e}$, an evaluation of $\mathcal{P}$ whose counterpart in the
reference parse takes the steps of that of $e$, and each evaluation of $\mathcal{P}$ is the image of
at most a constant number of evaluations of $P$. So $e$ and $\bar{e}$ make the same calls, terminals,
values, comparisons, uses of `len`, visits and syntax errors, and count the same keys of calls, since
both parses memoize the same rules. A call that one of them answers and the other evaluates counts
its call in both, and the evaluation that follows is an evaluation of its own with an image. Let a
walk of $P$ lie, at a place, in the innermost evaluation $e$ that contains it. $\bar{e}$ has a walk of
the same site at that place with the same steps, and $\mathcal{P}$, which keeps no record and resumes
no run, evaluates each of its iterations. So each iteration that $P$ evaluates has an image, the
iteration of that walk of $\bar{e}$ at its position, with the same own events apart from the keys of
walks, and each walk of $P$ has an image, that walk of $\bar{e}$. Distinct walks of one evaluation lie
at distinct places, and the iterations of one walk at distinct positions, so each walk and each
iteration of $\mathcal{P}$ is the image of at most a constant number of those of $P$.

$\mathcal{P}$ is a parse of the [Setting](linear-cost.md#setting) of Linear Cost, by *Families in
every parse*. Its $K$ is at most that of the text, the $K$ of the parse from scratch
([The $K$ of a parse](linear-cost.md#setting)); its $K_R$ is 1, since it records no site; and its $L$
is that of the text. Under A2, the [Linear Cost theorem](linear-cost.md#theorem-linear-cost) bounds
its cost by $c \cdot K_s (L_s + 1) \hat{n}$, and as in the proof of Lemma 1 its body evaluations and
iterations are at most $c \cdot K_s \hat{n}$. The rows of Lemma 1 hold of $\mathcal{P}$ as of the
parse from scratch, with A3 for its visits of lists, so the own events of $\mathcal{P}$ apart from
entries of recovered errors are at most $c \cdot K_s (L_s + 1) \hat{n}$.

*Step 5 (summing).* Four groups of events make up $U$.

1. *The covered part, apart from entries.* By Step 1, the own events of a covered evaluation $e$
   apart from the entries are those of $\varphi(e)$, those of an inner iteration are those of an
   iteration of $S$ with the same signature, and those of a full walk of a scan site are those of a
   full walk of $S$ with the same signature. By Step 3 they add up to at most a constant times those
   of $S$, which are at most $U_0$.
2. *Entries.* The entries that a store of $P$ takes are entries that the evaluation recorded at its
   own level. Each is an error that a recovery of that evaluation or of a nested evaluation that
   stored nothing built, or the list of a nested result that a call answered or evaluated. Each error
   is taken in a list at most once, by the first store above it. So the entries of $P$ are at most its
   syntax errors built plus its calls, which the other groups bound.
3. *Walks.* $P$ counts the key of a walk at most once at its start and once for each iteration after
   the minimum, where it looks up a slot. A key is at most a constant times $L_s + 1$ units, as in
   Lemma 1. A short walk of a scan site matches at most `T` characters before it takes the record of
   its start ([Scan Sites](../runtime/parsing.md#scan-sites)), a constant number of units. This
   covers every walk of $P$, the walks that evaluations in contexts of growths and end iterations
   hold included. By Step 4 the walks and the iterations of $P$ are at most a constant times those
   of $\mathcal{P}$, at most $c \cdot K_s \hat{n}$, so this group is at most
   $c \cdot K_s (L_s + 1) \hat{n}$.
4. *Outside the covered part.* These are the own events, apart from entries, of the evaluations in
   contexts of growths, of the growth steps, of the end iterations and of every evaluation and
   iteration contained in one of them, transient evaluations included. By Step 4 each of them has the
   own events of its image in $\mathcal{P}$, and each evaluation or iteration of $\mathcal{P}$ is the
   image of at most a constant number of them. So this group is at most a constant times the own
   events of $\mathcal{P}$, at most $c \cdot K_s (L_s + 1) \hat{n}$.

Adding the four groups gives the bound. $\square$

A rule of [Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules) keeps the constant from
doubling where an entry lags. Take a rule $k$ that a parse from scratch memoizes, called once by a
rule $r$ at a position $q$ and later, at $q$ again, first inside a lookahead and then outside it, as
`&k k`. Take a text on which an ordinary parse stores the first evaluation of $k$, because its calls
have repeated often enough before $q$. $S$ evaluates $k$ once, inside $r$, and that entry, made
outside every lookahead, answers both later calls. In a Document, let the entry of $r$ at $q$ be
found by every parse while more than 128 edits elsewhere pass. The entry of $k$ at $q$ is never
looked up, since the reused result of $r$ makes no call, so it lags and is absent. If the last edit
makes the text reach `&k k`, then $P$ reuses $r$ and evaluates $k$ inside the lookahead. Were that
evaluation to store an entry that answers only calls inside a lookahead, $P$ would evaluate $k$
again outside it, and $U - U_0$ would be about the units of one evaluation of $k$. A Document
evaluates the call inside the lookahead as one outside it, so its entry answers the call outside,
and $P$ evaluates $k$ once, as $S$ does.

## Lemma 3 (Units of the First Parse)

Let $P$ be the first parse of a Document, so that no entry or record of an earlier parse exists, and
let $S$ be as in Lemma 2. Assume A1 and the rules of
[Compute Units](../runtime/parsing.md#compute-units) for the keys of walks and for the entries of
recovered errors that a Document store takes, and assume that no comparison of $P$ finds two equal
results different by its cap of 64 pairs. Then $P$ counts at most $U_0$.

*Proof.* Both parses follow the same logical path of calls, steps and iterations, the calls of the
reference parse ([memoization proof](memoization.md#setting)), each with the outcome and the value
that it has there. A **place** is a point of that path. For a value that a result of $S$ holds, the
**corresponding** value of $P$ is the one that the result at the same place holds in $P$; it is equal
to it as a value, since what a parse reuses never changes a result.

A place of $S$ inside a call or a step that $P$ answers, from its memo or from a result kept in a
context of growths, has no evaluation of $P$ there. It is **read** at the place with the same step
in the evaluation of $P$ that made the entry or the kept result, and its corresponding values are
those of the read place. That evaluation takes the same steps as the one that the call would make:
for an entry by [Lemma 1 of the memoization proof](memoization.md#lemma-1-context), and for a kept
result because a lookup that finds it is an instance of the memo of that proof
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)), as *Images of owners* in
[Lemma 5 of Linear Cost](linear-cost.md#lemma-5-growth) follows a path through the calls that a
parse answers. The read place comes earlier on the path, so the induction below, on the order of
the path, reaches it first, and a jump of this kind repeats only finitely often. By induction along
the path, three claims hold at every place, in contexts of growths as outside them.

1. *Answers.* Every call or step that $S$ answers, from the memo, from a result kept in a context of
   growths or from a growing result, $P$ answers too; every iteration that $S$ takes from a record,
   $P$ takes from a record or skips with the walk.
2. *Entries.* For each key of the memo, the entry of $P$ answers every call that the entry of $S$
   answers, and for each record of $S$ the records of $P$ hold one with the same signature.
3. *Comparisons.* A comparison of growing results or of outcomes of lookaheads that finds two
   results of $S$ equal finds the corresponding results of $P$ equal.

Claim 2 at a place gives claim 1 for the memo and the records there. In a Document an entry of a
rule also answers a call of its value-free twin that no entry of the twin answers, which only adds
answers of $P$; for a twin, claim 2 is read with the entries of its rule included.

*Claim 2 at a place that the Document parse reaches.* Neither parse has an entry from an earlier parse, and an
entry neither lags nor is dropped within one parse. A Document stores the result of every
evaluation that the memo can hold, where an ordinary parse leaves at most the first evaluation of a
rule at a position without a result
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). A store never narrows the
calls that an entry answers, and records the growths of the context of the call that stored it; a
call in a context reuses an entry only if the entry records every growth in that context. Where $S$
stores at a place that $P$ reaches, $P$ either stores there too, recording the same growths and in
the same lookahead state or, for a call that a Document evaluates inside a lookahead as one outside
it ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)), in the state outside, which
answers both, or answers the call, and then its entry already answers that state and records every
growth of that context. For records, by A1 every walk of $P$ records from its first
iteration and every site is hot from the start, so a record that $S$ makes at a place that $P$
reaches is made by $P$ there too, unless $P$ takes a record or skips the iteration there, which
leaves a record with that signature in place.

*Claim 2 at a read place.* Let $S$ store, or record, at a place $x$ inside a call or step $c$ that
$P$ answered, read at $x_0$ in the evaluation $e_0$ of $P$. At $x_0$, $P$ stores or records too,
since it stores every evaluation and records every walk, or it answers there from an entry or a
record made earlier; either way its entry or record is in place before $x$. Its lookahead state
answers that of $x$: an entry or a kept result made inside a lookahead answers only calls inside
one, so $e_0$ is outside every lookahead where $c$ is, and the lookaheads between $c$ and $x$ are
those between $e_0$ and $x_0$; where the Document evaluates the call at $x_0$, inside a lookahead,
as one outside it, its entry answers every state. Its growths cover the context of $x$: the growths of that context
that started below $c$ started at the same step below $e_0$, and the others are growths of the
context of $c$. For a kept result these are the growths of the context of $e_0$. For an entry, each
of them is recorded by the entry of $P$ that answered $c$, so a store of $P$ under the key of $c$
was made in a context that has it, and its evaluation, which takes the steps of $e_0$, stored or
answered the key of $x$ at the step of $x_0$ in a context that has it too. So claim 2 holds after $x$.

*Claim 3.* A comparison finds two results equal only when they have the same end and equal values
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)), so where $S$ finds two results
equal, the corresponding results of $P$ are equal, and by the assumption $P$ finds them equal. A
growing result that a comparison of $S$ finds equal to an earlier one stands for both; the
corresponding results of $P$ were found equal too, so they stand for one growing result of $P$.
Where $S$ finds two results different by its cap and $P$ finds them equal, $S$ makes a new growing
result where $P$ keeps the one it had, and both growing results of $S$ correspond to that one of
$P$. A lookup of a kept result that finds the growing results and outcomes that it recorded in $S$
therefore finds the corresponding ones in $P$, and so does the lookup of a step that an earlier
growth took, so claim 3 with claim 2 gives claim 1 for the results kept in contexts of growths and
for growing results. The calls and steps that $S$ then evaluates again and $P$ answers are read as
above.

By claim 1, each call, step or iteration that $P$ evaluates is evaluated by $S$ at the same place,
with the same signature, so with the same own events by Step 1 of Lemma 2, apart from the keys of
walks and the entries of recovered errors; distinct places of $P$ give distinct evaluations of $S$.
A call or iteration that $P$ answers and $S$ evaluates removes from $P$ the events of what it nests.
A Document counts no suffix copy, and the key of a call counts only for a rule that an ordinary
parse memoizes, which $S$ counts at the same call. The keys of walks and the entries are bounded
below.

For the keys: a walk of $P$ counts its key only where it takes a record, at a position $p$ with the
key $k_p$, and then counts $\min(k_p, B)$, where $B$ is the bound that the record keeps
([Run Sites](../runtime/parsing.md#run-sites)). A walk gives each position that it visits a bound:
0 to its last visit, which failed or matched nothing, since a first parse reuses no segment;
$1 + \min(k_q, B_q)$ to the visit before a record that it takes at $q$, with $B_q$ the bound of that
record; and $1 + \min(k_{p'}, b')$ to every other visit, with $b'$ the bound of the next visit, at
$p'$. The rest of a walk from a position, its positions and the keys at them are the same in every
parse, since a record holds the rest exactly (A1). So, by induction on the length of the rest, a
visit at $p$ of a walk with a given signature gets the same bound $B(p)$ in every parse, whether
the walk took a record later on or not, and so does a record made there. Each iteration that matched
advances the position, by a terminal or a call, so it counts at least one unit in any parse,
whatever the memo answers inside it. Again by induction on the length of the rest, a walk of any
parse that reaches $p$ with that signature counts at least $\min(k_p, B(p))$ from $p$ to its end: if
it takes the record at $p$, exactly that; if the rest is empty, $B(p) = 0$; otherwise at least one
unit for the iteration at $p$ and at least $\min(k_{p'}, B(p'))$ from the next position $p'$, which
together make $B(p) \ge \min(k_p, B(p))$. The walk of $S$ at the place of the walk of $P$ reaches
$p$, since by claim 1 it evaluates every iteration that $P$ evaluates before $p$. $P$ counts nothing
else in that rest, which it skips, so its key is charged to units of $S$ that no other event of
$P$ is charged to. The bound is needed where the element of a site binds a variable of the key:
there the key at a later position can be smaller, and a walk of $S$ that evaluates one iteration
and then takes a record under the smaller key counts less than $\min(k_p, I)$ for the $I$ iterations
of the rest.

For the entries of recovered errors: by
[Compute Units](../runtime/parsing.md#compute-units), a store of $P$ takes its entries at no unit
where $S$ would not store at that call, which is a store of a rule that only a Document memoizes or
of a rule whose memoization an ordinary parse may defer to its second call at a position, and the
store of an enclosing call that $S$ makes too takes such a list as one entry. So $P$ counts entries
only at stores of calls that $S$ stores at the same place, by claim 1. Each entry of
such a store of $P$ is a syntax error built by a recovery between the two, in evaluations that
store nothing, or the list of a nested call, taken as one entry when it is not empty. $S$ builds the
same error at the same place, since it evaluates there every call that $P$ evaluates, and a rule
that $P$ does not memoize is not memoized by $S$. A nested call whose list is not empty gives the
store of $S$ at least one entry of its own: one when $S$ answers or stores the call, and each of
its errors otherwise. Distinct entries of $P$ give distinct entries of $S$, so the entries that
$P$ counts are at most those that $S$ counts at the same stores. The store of a leader at the end
of its growth outside every context takes the entries recorded in the steps of the growth, which
lie in a context of growths; claim 1 holds there too, so the same argument covers it. $\square$

The assumption on comparisons is where the proof stops. $P$ finds two equal results different only
when its comparison visits more pairs than the one of $S$, which happens only where fewer of the
values of $P$ are one value built once. That can happen: $P$ can answer a call from the result of
an evaluation that $S$ did not store, the first at its position, while $S$ evaluates the call again
and takes a value inside it from another evaluation, which a later result of $S$ shares and the
corresponding one of $P$ does not. Whether a comparison then stops at the cap in $P$ and not in $S$,
and $P$ counts more than $U_0$, is not shown either way.

## Theorem (Document Reparse Cost)

Let $P$ be a Document parse as in the setting, and assume A1 to A6. Then, for a constant $c$ that
depends only on the grammar and the backend,

$$W \le c \cdot K_s \cdot (L_s + 1) \cdot \hat{n},$$

the form that the Linear Cost theorem gives for a parse from scratch of the text of $P$.

*Proof.* The argument has three steps.

1. **Work of $P$ in its own units.** By A4, the
   [Corollary of Documents](documents.md#corollary-work-of-a-document-parse) gives item 3 of the
   bound: $W \le c_0 \cdot (U + R + D_P + J)$. By A5 and A6, $R + D_P \le c \cdot U_0$.
   By Lemma 2, under A1 to A3, $U \le c \cdot (U_0 + K_s (L_s + 1) \hat{n})$. So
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
- **The first parse without the rules of Compute Units.** Lemma 3 shows that the first parse of a
  Document counts at most $U_0$ under two rules of
  [Compute Units](../runtime/parsing.md#compute-units): a store of a Document takes the entries of
  recovered errors at 0 units where an ordinary parse would make no store, and the key of a walk
  counts only where it takes a record, and then at most the bound that the record keeps for the
  rest of the walk. Without them the bound is false: a Document stores the result of every
  evaluation, and it looks up the slot of each iteration after the minimum of a walk keyed by
  variables.
- **The first parse where a comparison stops at its cap.** Lemma 3 assumes that no comparison of
  the first parse finds two equal results different by its cap of 64 pairs. A Document can share
  fewer values than the parse from scratch, as the remark after the lemma shows, and whether its
  comparisons then stop at the cap where those of the parse from scratch do not is open.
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
