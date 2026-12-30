# Document Reparse Cost

Arata Furukawa · Last revised 2026-12-31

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

$P$ runs one pass that reads and stores one memo: a parse of a Document without recovery enabled,
or the strict pass of one with it. [Strict-First
Recovery](strict-first.md) treats the recovery pass, which reads two memos.

Let $K$ be the $K$ of the [Linear Cost theorem](linear-cost.md#theorem-linear-cost) for $P$: the
greatest of the $K$ of [Classification](../runtime/parsing.md#classification) for the text $t$, which
is a property of the grammar and the text, of the $K_R$ of $P$ and of $K_T$, the largest number of
combinations of the values of the variables that one rule that calls no rule reads, among the calls
of the reference parse of $t$ at one position. Let $L$ be the parameter $L$ of $P$, as the
[Setting](linear-cost.md#setting) of the Linear Cost proof defines it. In the class Linear all are
constants. Write $\beta = K (L + 1) \hat{n}$.

## Assumptions

Each assumption names the place where it is stated or argued, and what the repository shows of it.
Lemma 6 of Documents rests besides on the rules (W1) to (W3) of [its
setting](documents.md#setting), the work of each event, of the Document and of copied texts, which
the specification states and which the proof takes as given for the engine.

- **A1, the premises of Linear Cost (assumed, with premises that no implementation meets).** Every
  rule that the start rule reaches satisfies conditions 1 to 5 of the
  [Linear Cost theorem](linear-cost.md#theorem-linear-cost), read on the grammar of the pass, and $P$
  meets every other premise under which that theorem gives its bound:
  - *Exact records, their steps and the records of the scan-only rules and the covered rules*, (R1),
    (R3′), (R4) and (R4′) for the covered rules of the [Setting](linear-cost.md#setting) of Linear
    Cost. That Setting shows them of the parses of the engine without missing-token insertion, those
    of a Document included, whatever their lookups find.
  - *The threshold entries*, exact by (R1′), which give (R4′) there for the threshold rules. No
    implementation keeps them, and the entries of the engine's Document do not give (R4′) in their
    place for every such rule: they key a string variable by the assignment that bound its value, so
    $P$ can evaluate a threshold rule again under another assignment of an equal string, and a
    value-less lexical threshold rule has no entry at all. For a grammar with a scanning source in a
    threshold rule that is not scan-only, A1 assumes what the theorem takes from the entries, (R4′)
    itself, of $P$ as the engine makes it. That Setting argues, and does not prove, that the conditions
    refuse the grammars that repeat such evaluations under many assignments.

  The [Linear Cost theorem](linear-cost.md#theorem-linear-cost) itself is proved from these premises.
- **A2, entries by value (not met by the engine as it is built).** (R5) of the
  [Setting](linear-cost.md#setting) of Linear Cost: a lookup of a Document finds the entry of its key,
  however many entries stand at the position; and, for a threshold rule that reads a string variable,
  the key holds the value of the variable, as the rules of threshold entries in that Setting have it.
  The units of $P$ do not need it beyond A1. Lemma 2 needs it for the iterations that $P$ reuses,
  which count no unit.

  The specification states the first part of every Document
  ([Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)), and the engine meets
  it. Without it the bound of Lemma 2 would fail under A1, by the grammar with forty rules `zi` of that
  Setting: each of $n$ levels would take a recorded run of $n$ iterations whole.

  The engine does not meet the second part. It keys such a rule by the assignment that bound the
  value, so an evaluation under another assignment of an equal string misses the entry and can take one
  recorded run whole again. (R4′) leaves reused iterations out, so A1 does not cover them. The only
  grammar given in that Setting with this cost, `e = "(" e? ({v := "a"} w ")")?` with
  `w = ("  ")* {v == "a"}`, is refused by condition 2; that the conditions refuse every such grammar is
  argued there and not proved.
- **A3, two terms of Lemma 6 (not shown).** The terms $X_{\text{chain}}$ and $X_{\text{search}}$ of
  [Lemma 6](documents.md#lemma-6-work-beyond-the-units) are each at most a constant times $\beta$.
  Each of the two is bounded by what the Document retains, and neither is shown bounded by $\beta$:
  - $X_{\text{chain}}$: by the part *Long chains* of
    [Lemma 12 of Linear Cost](linear-cost.md#lemma-12-document-units), the removals
    of the entries that lag or are out of reach are at most the retained size $W_r$ of that lemma, since each entry is removed once,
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

  The third term of Lemma 6, $X_{\text{slots}}$, needs no assumption: by
  [Slots of a Document's Memo](linear-cost.md#slots-of-a-documents-memo) it is at most
  $c \cdot (U + \hat{n} / 512 + 1)$, whatever earlier texts left, and $\hat{n} \le \beta$. A constant
  times $U + R$ does not bound it, by the example in [Open Parts of Documents](documents.md#open-parts).

  The amortized claim of Lemma 12 over the edits of one Document is a separate paragraph of that
  proof; it bounds the sum over the parses of a Document, not one parse. No counterexample to the
  bound of the two terms of A3 in one parse is known.

The published errors need no assumption of their own. Lemma 2 bounds them.

## Lemma 1 (Units)

Under A1, $U \le c \cdot \beta$ for a constant $c$.

*Proof.* $P$ is no stream and inserts no missing token, and by A1 it meets the premises of the
[Linear Cost theorem](linear-cost.md#theorem-linear-cost). So
[Lemma 19 of Linear Cost](linear-cost.md#lemma-19-units-of-a-parse), which holds of a parse of a
Document after any sequence of edits, bounds its units, with the $K$ and the $L$ of $P$. That lemma
goes through the rows of the [Compute Units](../runtime/parsing.md#compute-units) table, the visits of
lists by the operations of actions and the entries of recovered errors among them. Where A1 assumes
(R4′) in place of the threshold entries, the lemma holds as the theorem does, since it takes from the
entries only what the theorem takes. $\square$

## Lemma 2 (Reused Iterations and Published Errors)

Under A1 and A2, $R \le c \cdot K \hat{n}$, and $D_P \le c \cdot \hat{n}$, for a constant $c$. The
bound of $D_P$ does not need A2.

*Proof.* An iteration of a repetition that $P$ reuses from a recorded run is an activation of $P$
([Setting](linear-cost.md#setting) of Linear Cost). In a rule that calls no rule, 2 and 3 of *Resumed
repetitions in a rule that calls no rule* there bound the iterations that are reused across an edit
and those that whole reuses take, the second given A2. In the other rules they are
among the activations that the proof of the Linear Cost theorem bounds. Each bound is a constant times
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
$W \le c_1 (U + R + D_P + J) + X_{\text{chain}} + X_{\text{search}} + X_{\text{slots}}$. Lemma 1
gives $U \le c_2 \beta$. Lemma 2 bounds $R$ and $D_P$ by $c_3 \beta$, since $K \ge 1$ and
$L \ge 0$. By the definition of the bound, $J \le c_4 \hat{n} \le c_4 \beta$. A3 bounds the first two
terms, and by [Slots of a Document's Memo](linear-cost.md#slots-of-a-documents-memo)
$X_{\text{slots}} \le c_5 (U + \hat{n} / 512 + 1)$, which Lemma 1 bounds by a constant times $\beta$. The sum is at most a constant times $\beta$. $\square$

The proof establishes none of the assumptions. The bound of the units alone, Lemma 1, rests on A1. The
bound of the work needs A2 and A3 as well, and the engine as it is built does not meet A2.

## What the Proof Does Not Show

- **A comparison.** The theorem does not say that $P$ counts at most what a parse of its text from
  scratch counts, nor how the two bounds' values compare on one text. [Open Parts of
  Documents](documents.md#open-parts) treats item 1.
- **(R4′) without threshold entries.** It is not shown that conditions 1 to 5 exclude every grammar for
  which (R4′) fails in a Document parse of the engine as it is built, whose lookups can miss an entry
  and which keeps no threshold entries. The grammars concerned have a threshold rule that is not
  scan-only: a [list rule](run-sites.md#lemma-9-rules-covered-by-records) whose value is used, or a
  rule that reads or binds a variable, has an action, a predicate, a `#recover` or a `#stream`, is an
  Operators Rule, repeats something that keeps no records, or captures a run site with a minimum above
  0. A grammar without such a rule is not concerned, as those of JSON, CSV, XML, TypeScript and CEL in
  the corpus; those of Go, Python, YAML, CUE and DuckDB there have some.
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
