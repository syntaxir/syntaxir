# Document Reparse Cost

Arata Furukawa · Last revised 2027-01-02

This proof composes two bounds into the cost of a parse of a [Document](../runtime/documents.md)
after edits, in terms of the $K$ and the $L$ of the parse from scratch. The first is the [Corollary
of Documents](documents.md#corollary-work-of-a-document-parse), which bounds the work of a Document
parse by a constant times the search factor and the sum of the units of the parse from scratch and
the length of the text, under four assumptions. The second is the [Linear Cost
theorem](linear-cost.md#theorem-linear-cost), which bounds the cost of a parse from scratch. The
theorem is conditional. Item 1 of the [bound of a Document
parse](../runtime/documents.md#bound-of-a-document-parse), $U \le U_0$, is one of its assumptions,
and this proof does not show it.

## Setting

$P$ is a parse of a [Document](../runtime/documents.md) of the engine, on any of its backends, or of
a generated Go parser, each as built for release, after any sequence of edits. Work is meant in
expectation over the secret of the hash, as in both proofs that this one composes, and $\Psi$ is the
search factor of $P$ ([Searches by Hash](../runtime/parsing.md#searches-by-hash)). Its current text
is $t$, of length $n$, and $\hat{n} = n + 1$. The Document has no missing-token insertion, and $P$
runs with no change notifications and without a finite memory limit. [Lemma 6 of
Documents](documents.md#lemma-6-work-beyond-the-units), which the theorem uses, does not bound the
work that change notifications and a finite memory limit add, and neither [Lemma 7
there](documents.md#lemma-7-published-errors) nor the Linear Cost classes cover insertion, so the
three restrictions are part of the setting.

Write $U$ for the compute units of $P$, $W$ for its work, $R$ and $J$ for the quantities of the
bound, and $D_P$ for the number of recovered errors that $P$ publishes. Write $U_0$ for the compute
units of an ordinary parse of $t$ from scratch with the grammar, the start rule, the position unit,
the expectation mode and the missing-token limit of the Document, with no limit, as the bound
defines it. It is the same number on every backend, so the parse from scratch below is one of the
engine, also where $P$ is a parse of a generated Go parser.

Let $K_s$ be the $K$ of the [Linear Cost theorem](linear-cost.md#theorem-linear-cost) for the parse
from scratch: the greatest of the $K$ of [Classification](../runtime/parsing.md#classification), of
the $K_R$ of the [Setting](linear-cost.md#setting) of that proof and of $K_T$, the largest number of
combinations of the values of the variables that one rule that calls no rule reads, among the calls
of the reference parse at one position. Let $L_s$ be the parameter $L$ of the parse from scratch.
These are the only parameters the theorem uses.

## Assumptions

Each assumption names the place where it is stated or argued, and what the repository shows of it.

- **A1, item 1 (false for some grammars).** $U \le U_0$. It is an assumption on the grammar, the text
  and the edits: an [example in Documents](documents.md#example-a-lookahead-before-a-call) counts nearly
  twice $U_0$. For which grammars it holds is open
  ([Open Parts of Documents](documents.md#open-parts)).
- **A2, the premises of Linear Cost (assumed, with premises that no implementation meets).** Every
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
    The parse from scratch here is one that builds the tree of $t$, so the bound of a recognition does
    not give the assumption: for
    a [list rule](run-sites.md#lemma-9-rules-covered-by-records), as `("a" / "-")+`, the records are shown
    to give (R4′) only where its value is not used, and a parse from scratch that builds the value can break
    (R4′): it does where calls of the rule meet at one start without a constant bound and the recorded lists
    there have no constant bound either, since each call copies the rest of the list. For a grammar in which that happens A2 is false of the engine's parse from scratch, and this proof
    says nothing of it. Whether conditions 1 to 5 exclude every such grammar is open
    ([What the Proof Does Not Show](#what-the-proof-does-not-show)).

  The [Linear Cost theorem](linear-cost.md#theorem-linear-cost) itself is proved from these premises.
- **A3, two terms of Lemma 6 (false for some parses in the first, proved in Lemma 8 of Documents for the
  second).** The terms $X_{\text{chain}}$ and
  $X_{\text{search}}$ are each at most a constant times $\Psi \cdot (U + R)$. The [Corollary of
  Documents](documents.md#corollary-work-of-a-document-parse) takes these two terms of [Lemma
  6](documents.md#lemma-6-work-beyond-the-units) each at most a constant times $\Psi \cdot (U + R)$
  as its hypothesis; the shifts of reused values, one unit each, are part of $U + R$ there. The
  first is bounded by what the Document retains, and not by a constant times
  $\Psi \cdot (U + R)$ in every parse, by an [example in
  Documents](documents.md#example-work-for-earlier-texts):
  - $X_{\text{chain}}$: by the part *Long chains* of [Lemma 12 of Linear
    Cost](linear-cost.md#lemma-12-document-units), the removals of the entries that lag or are out
    of reach are at most the retained size $W_r$ of that lemma, since each entry is removed once,
    after the counted call that stored it; the probes past the first 32 entries of a chain are at
    most a constant times $A (L_s + 1)(Q + 1)$, where $A$ counts the calls, body evaluations and
    activations of the parse and $Q$ is the length of the longest chain past 32; and the indexes are
    at most a constant times $\Psi \cdot (W_r + A)$, plus a constant times $L_s + 1$ for each entry
    that the parse stores. $W_r$ and $Q$ grow with the entries that earlier texts left at a
    position.
  - $X_{\text{search}}$: by
    [Lemma 8 of Documents](documents.md#lemma-8-retained-work-over-a-sequence-of-parses) it is at
    most a constant times $(U + R) \log_2 (M + 2)$, with $M$ the greatest number of iterations of
    a record that $P$ resumes. The logarithm stands for the at most 9 levels of a tree that holds
    the iterations of a text within the limit on its length, so this part of A3 holds on the ground of that
    limit alone.

  The third term of Lemma 6, $X_{\text{slots}}$, needs no assumption: by
  [Slots of a Document's Memo](linear-cost.md#slots-of-a-documents-memo) it is at most
  $c \cdot (U + \hat{n} / 512 + 1)$, whatever earlier texts left, and the corollary carries the part in
  $\hat{n}$ as a term of its own. A constant times $U + R$ does not bound it, by the example in
  [Open Parts of Documents](documents.md#open-parts).

  The amortized claim of Lemma 12 over the edits of one Document is a separate paragraph of that
  proof; it bounds the sum over the parses of a Document, not one parse.
  [Lemma 8 of Documents](documents.md#lemma-8-retained-work-over-a-sequence-of-parses) bounds the
  removals over a sequence of parses by a constant times the sum of their $U$, and leaves out the
  indexes and the walks of stores along long chains. A3 stays an assumption on the one parse of the theorem.
- **A4, reused iterations (refuted without A2, open under it).** $R \le c \cdot U_0$. It is an
  assumption on the grammar and the texts, not a property of every parse. The bound fails without
  A2: the [Counterexample](#counterexample-reused-iterations) below gives a grammar and texts on which
  $R / U_0$ grows without bound. Its grammar is outside the Linear Cost class, so it does not
  refute the theorem, which assumes A2. Under A2 the bound is open: an iteration that the parse
  from scratch takes from the record of a run site before the first iteration of its walk counts
  no unit there ([Run Sites](../runtime/parsing.md#run-sites)), and the counterexample shows that
  $P$ can reuse such iterations from overlapping records of the previous parse, one for each
  position where the repetition starts. A proof under A2 needs a bound on the overlap of the
  recorded runs that $P$ resumes, which the conditions for linear cost do not state.
- **A5, published errors (proved in Lemma 7 of Documents, without insertion).** $D_P \le c \cdot U_0$,
  by [Lemma 7 of Documents](documents.md#lemma-7-published-errors) for a parse without missing-token
  insertion, which the setting requires.

## Lemma 1 (Units of the Parse From Scratch)

Under A2, $U_0 \le c \cdot K_s (L_s + 1) \hat{n}$ for a constant $c$.

*Proof.* The parse from scratch is no stream and inserts no missing token, and by A2 it meets the
premises of the [Linear Cost theorem](linear-cost.md#theorem-linear-cost). So
[Lemma 19 of Linear Cost](linear-cost.md#lemma-19-units-of-a-parse) bounds its units, with the $K_s$
and the $L_s$ of that parse. That lemma goes through the rows of the
[Compute Units](../runtime/parsing.md#compute-units) table, the visits of lists by the operations of
actions and the entries of recovered errors among them. Where A2 assumes (R4′) in place
of the threshold entries, the lemma holds as the theorem does, since it takes from the entries only
what the theorem takes. $\square$

The lemma bounds the units $U$ of $P$ itself in the same form, where $P$ meets its premises, with the
parameters of $P$. That is no bound of $U$ by $U_0$, so it does not show A1.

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

So $R / U_0 \ge (m + 1)/(2c) - 120/(c\,m)$ grows without bound, and with it the bound of item 3, which
holds $R$. It does not show that the work of $P$ grows in this way: $P$ takes the iterations
that one repetition reuses here as one span, in work that grows with the logarithm of their number
(*Runs* in [Lemma 12 of Linear Cost](linear-cost.md#lemma-12-document-units)). The grammar is not in the
Linear Cost class: its
classification is polynomial of degree 2, since the second alternative of `y` starts again inside
the input that `e*` examined, in the repetition `y*`. It shows that A4 needs a hypothesis of its
own, not that the theorem fails.

## Theorem (Document Reparse Cost)

Let $P$ be a Document parse as in the setting, and assume A1 to A5. Then, for a constant $c$ that
depends only on the grammar and the backend,

$$W \le c \cdot \Psi \cdot K_s \cdot (L_s + 1) \cdot \hat{n},$$

the form that the Linear Cost theorem gives for a parse from scratch of the text of $P$, times the
search factor.

*Proof.* The argument has three steps.

1. **Work of $P$ in units of the parse from scratch.** By A1, A3, A4 and A5, the [Corollary of
   Documents](documents.md#corollary-work-of-a-document-parse) gives item 2 of the bound with a term
   for the slots of the memo: $W \le c_1 \cdot \Psi \cdot (U_0 + J + \hat{n} / 512)$.

2. **Units of the parse from scratch.** By Lemma 1, which applies under every
   premise of A2 and not under conditions 1 to 5 and (R1) alone,
   $U_0 \le c_2 \cdot K_s \cdot (L_s + 1) \cdot \hat{n}$.

3. **Copies.** By the definition of the bound, $J \le c_3 \cdot n \le c_3 \cdot \hat{n}$.

Substituting steps 2 and 3 into step 1 gives
$W \le c_1 \Psi (c_2 K_s (L_s + 1) \hat{n} + c_3 \hat{n} + \hat{n} / 512)$, which is at most
$c \cdot \Psi \cdot K_s (L_s + 1) \cdot \hat{n}$ for a constant $c$, since $K_s \ge 1$ and
$L_s \ge 0$. $\square$

The contribution of this chapter is the composition: item 2 of the bound with the term $\hat{n} / 512$, which the Corollary of
Documents proves from A1, A3, A4 and A5, is combined with the Linear Cost bound of the base
$U_0$, which Lemma 1 derives from A2. The chapter proves none of the assumptions; its
counterexample shows that A4 does not hold without A2.

## What the Proof Does Not Show

- **Item 1.** $U \le U_0$ is A1. Without it the corollary's base $U_0$ is not an upper bound on the
  units that $P$ counts, so the theorem does not follow. A1 is false for some grammars, by an
  [example in Documents](documents.md#example-a-lookahead-before-a-call), and the theorem says nothing of
  a parse for which it fails. For which grammars it holds is open
  ([Open Parts of Documents](documents.md#open-parts)).
- **(R4′) without threshold entries.** It is not shown that conditions 1 to 5 exclude every
  grammar for which (R4′) fails in the parse from scratch that the engine makes today, without
  threshold entries. The grammars concerned are those in which that parse evaluates, at one start and
  without a constant bound on the number of times, a threshold rule that is not scan-only: a
  [list rule](run-sites.md#lemma-9-rules-covered-by-records) whose value is used, or a rule that reads
  or binds a variable, has an action, a predicate, a `#recover` or a `#stream`, is an Operators Rule,
  repeats something that keeps no records, or captures a run site with a minimum above 0. Two are
  known, `main = (e / .)* $$` and `e = "(" e? (r ")")?` with `r = ("a" / "-")+` and with
  `r = &(x:"q" (!"*/" .)+) "q"`; the classifier refuses both, the first with degree 2 and the second
  with degree 3. None is known that the
  conditions admit. A grammar without such a rule is not concerned, as those of JSON, CSV, XML,
  TypeScript and CEL in the corpus; those of Go, Python, YAML, CUE and DuckDB there have some. The
  question no longer matters for a parse from scratch that keeps the threshold entries that
  the [Setting](linear-cost.md#setting) of Linear Cost assumes, since they give (R4′).
- **Missing-token insertion.** A parse with insertion is outside the setting. The Linear Cost
  classes and the bound of Lemma 7 do not cover it, so the theorem says nothing about such a parse.
- **Change notifications.** A parse with change notifications is outside Lemma 6, as the setting
  says.
- **Memory limit.** Under a finite memory limit, $P$ also adds up the sizes of the recorded runs that
  the Document retains, which Lemma 6 leaves out. [Open Parts of
  Documents](documents.md#open-parts) bounds these steps by the number of the records.
- **Generated TypeScript.** The Documents of a generated TypeScript parser, and a build of the
  engine or of generated Go that copies reused values for comparison, are outside Lemma 6. [Open
  Parts of Documents](documents.md#open-parts) says what a generated TypeScript parser does beyond
  that bound: it copies every value that it reuses at another position, which grows with the size of
  these values, passes the recorded iterations one by one, and its `parseValue` converts the whole
  result.
- **The implementation.** The specification marks the items of the bound as not implemented.
  The [Corollary (Compute of a Document Parse)](linear-cost.md#corollary-compute-of-a-document-parse)
  measures the units of work of a Document parse, its pending edits included,
  against those of a parse from scratch: at most 4.3 times on the test grammar. That measurement does
  not isolate item 1, the ratio $U / U_0$ of the units that $P$ counts, so it neither shows nor
  refutes A1.
