# Document Reparse Cost

Arata Furukawa · Last revised 2026-12-30

This proof composes two bounds into the cost of the parses of a
[Document](../runtime/documents.md) after edits, in terms of the $K$ and the $L$ of the parses from
scratch. The first is [Lemma 6 of Documents](documents.md#lemma-6-work-beyond-the-units), which
bounds the work of a Document parse by its units, what it reuses and copies, and four terms. The
second is the [Linear Cost theorem](linear-cost.md#theorem-linear-cost), which bounds the cost of a
parse from scratch.

One parse of a Document does not have the bound of a parse from scratch as the engine is built:
three of the four terms can exceed it, by [examples](#examples-the-terms-of-one-parse). So the proof
gives two bounds. [Theorem 1](#theorem-1-one-parse) bounds one parse, with what those terms add.
[Theorem 2](#theorem-2-the-parses-of-a-document) bounds the parses of a Document together: there the
removal of entries and the hashing of the keys for the indexes of chains are paid for by earlier
parses, or charged to the edits that moved the entries and to the parses of an unchanged text, and
the examples show what is not. [The last lemma](#lemma-5-what-restores-the-bound-of-one-parse) names
the rules under which the bound holds for each parse alone. The theorems are conditional. Item 1 of
the [bound of a Document parse](../runtime/documents.md#bound-of-a-document-parse), $U \le U_0$, is
one of their assumptions, and this proof does not show it; the [Units of a Document
Parse](document-units.md) proof shows a part of it.

## Setting

$P$ is a parse of a [Document](../runtime/documents.md) of the engine as built for release, on any
of its backends, whose actions read neither the elements of a shifted list nor the children of a
shifted node, after any sequence of edits. Its current text is $t$, of length $n$, and $\hat{n} = n +
1$. The Document has no missing-token insertion, and $P$ runs with no change notifications. The
[Lemma 6 of Documents](documents.md#lemma-6-work-beyond-the-units) that the theorem uses is stated
for parses without them, so both restrictions are part of the setting.

Write $U$ for the compute units of $P$, $W$ for its work, $R$ and $J$ for the quantities of the
bound, and $D_P$ for the number of recovered errors that $P$ publishes. Write $U_0$ for the compute
units of an ordinary parse of $t$ from scratch with the grammar, the start rule, the position unit,
the expectation mode and the missing-token limit of the Document, with no limit, as the bound
defines it.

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
  cycle, by an [example](documents.md#example-nested-growths) with nested growths, which is
  measured ([Open Parts of Documents](documents.md#open-parts)).
- **A2, the premises of Linear Cost (assumed, with premises that no implementation meets).** Every
  rule that the start rule reaches satisfies conditions 1 to 5 of the
  [Linear Cost theorem](linear-cost.md#theorem-linear-cost), and the parse from scratch of $t$ meets
  every other premise under which that theorem gives its bound:
  - *Exact records, their steps and the records of the scan-only rules and the covered rules*, (R1),
    (R3′), (R4) and (R4′) for the covered rules of the
    [Setting](linear-cost.md#setting) of Linear Cost. That Setting shows them of the parses of the
    engine without missing-token insertion, so of the parse from scratch.
  - *The threshold entries*, exact by (R1′), which give (R4′) there for the threshold rules. No
    implementation keeps them, so the engine's parse from scratch does not meet this premise for a
    grammar with a scanning source in a threshold rule. For such a grammar A2 assumes what the
    theorem takes from the entries, (R4′) itself, of the parse from scratch as the engine makes it.
    That is enough, though the theorem as stated asks for the entries: its proof takes from them
    only (R4′) and, for the calls that an entry answers, (R1′), and a parse that keeps no entry
    answers no call from one, so (R1′) holds of it with nothing to show. The parse from scratch here
    is one that builds the tree of $t$, so the bound of a recognition does not give the assumption:
    for a [list rule](run-sites.md#lemma-9-rules-covered-by-records), as `("a" / "-")+`, the records
    are shown to give (R4′) only where its value is not used, and a parse from scratch that builds
    the value can break (R4′): it does where calls of the rule meet at one start without a constant
    bound and the recorded lists there have no constant bound either, since each call copies the
    rest of the list. For a grammar in which that happens A2 is false of the engine's parse from
    scratch, and this proof says nothing of it. Whether conditions 1 to 5 exclude every such grammar
    is open ([What the Proof Does Not Show](#what-the-proof-does-not-show)).

  The [Linear Cost theorem](linear-cost.md#theorem-linear-cost) itself is proved from these premises.
- **A3, reused iterations (refuted without A2, open under it).** $R \le c \cdot U_0$. It is an
  assumption on the grammar and the texts, not a property of every parse. The bound fails without
  A2: the [Counterexample](#counterexample-reused-iterations) below gives a grammar and texts on
  which $R / U_0$ grows without bound. Its grammar is outside the Linear Cost class, so it does not
  refute the theorem, which assumes A2. Under A2 the bound is open: an iteration that the parse
  from scratch takes from the record of a run site before the first iteration of its walk counts
  nothing of its own: the take counts once for the walk, at most one unit at a site without a key,
  however many iterations it takes
  ([Compute Units](../runtime/parsing.md#compute-units)), and the counterexample shows that
  $P$ can reuse such iterations from overlapping records of the previous parse, one for each
  position where the repetition starts. A proof under A2 needs a bound on the overlap of the
  recorded runs that $P$ resumes, which the conditions for linear cost do not state.
- **A4, published errors (proved in Lemma 7 of Documents, without insertion).** $D_P \le c \cdot U_0$,
  by [Lemma 7 of Documents](documents.md#lemma-7-published-errors) for a parse without missing-token
  insertion, which the setting requires.

## Lemma 1 (Units of the Parse From Scratch)

Under A2, $U_0 \le c \cdot K_s (L_s + 1) \hat{n}$ for a constant $c$.

*Proof.* The parse from scratch is no stream and inserts no missing token, and by A2 it meets the
premises of the [Linear Cost theorem](linear-cost.md#theorem-linear-cost). So Lemma 19 (Units of a
Parse) of [Linear Cost](linear-cost.md) bounds its units, with the $K_s$ and the $L_s$ of that parse.
That lemma goes through the rows of the [Compute Units](../runtime/parsing.md#compute-units) table,
the visits of lists and the entries of recovered errors among them. Where A2 assumes (R4′) in place of
the threshold entries, the lemma holds as the theorem does, since it takes from the entries only what
the theorem takes.

One row needs a word: a walk of a skip run or a run site that takes a record counts at most one unit
and the size of the key of its site. The lemma covers this for the run sites, since a walk takes at
most one record. A site of a skip run has no key, so its takes count at most one unit for each walk.
Its walks outside the reused skips are evaluations of repetitions, which the lemma bounds. Those in
the reused skips number, by the proof of [Lemma 9 of Linear Cost](linear-cost.md#lemma-9-reused-skips),
at most a constant times the body evaluations and the activations, so at most $c \cdot K_s \hat{n}$.
$\square$

The lemma bounds the units $U$ of $P$ itself in the same form, where $P$ meets its premises, with the
parameters of $P$. That is no bound of $U$ by $U_0$, so it does not show A1.

## Lemma 2 (Visits of Lists)

Let $V_P$ and $V_0$ be the visits of elements by `map`, `filter`, `foldl`, `foldr` and casts in $P$ and
in the parse from scratch, one unit each.

*(a) $V_P \le U$, so the bound of $U$ covers the visits of $P$, a list that is visited again
included. Under the rules of [Theorem 1 of Units of a Document
Parse](document-units.md#theorem-1-without-left-recursion), and where $t$ reaches no rule on a
left-recursion cycle, $V_P \le V_0$. (b) Under A2, $V_0 \le c \cdot K_s (L_s + 1) \hat{n}$.*

*Proof of (a).* A visit is an event of one unit ([Compute
Units](../runtime/parsing.md#compute-units)), so $U$ counts it. A visit is a step of the action,
predicate or binding that makes it, so it belongs to the own steps of one frame or element in the
sense of [Lemma 2 of that proof](document-units.md#lemma-2-own-units). The parse from scratch
evaluates every frame and element that $P$ evaluates, by Lemma 3 there, and $P$ evaluates each at
most once, by Lemmas 1 and 4 there. By Lemma 2 there an evaluation in $P$ makes a part of the steps
that one in the parse from scratch makes, on the same values. A rule and its value-free twin make
the same steps, so it does not matter in which of the two forms a parse evaluates it. A take of a
record, a character that a walk of a scan site advances over and a resumed iteration make no visit.

*Proof of (b).* The [conditions](../runtime/parsing.md#conditions-for-linear-cost) count an operation
that visits a list as one that copies it, whether or not it builds anything of the list, and a cast
that examines lists inside its value as one that copies the whole value. From this, [Lemma 6 of Linear
Cost](linear-cost.md#lemma-6-values-and-copies) bounds the visits together with the copies by $c \cdot
K_s (L_s + 1) \hat{n}$. $\square$

Part (b) needs the conditions to count the visits of a fold, though it can build a value of constant
size. In

```text
type T = { L []node[string] }
@start
rule main = e $$
rule e T = p / l
rule p T = "(" x:e {foldl(0, $x.L, (s, c) => s + 1) != 3} ")" => T{L: $x.L}
rule l T = y:"c"* => T{L: $y.Value}
```

the fold builds one integer at each of its steps. On $k$ parentheses around $k$ characters `c`, each
of the $k$ evaluations of `p` visits the $k$ elements of the same list for $k \ne 3$, so $V_0 \ge k^2$
with $\hat{n} = 3k + 1$, one combination of variables and no string. The list is a part of the value of
a call on the recursion, so condition 4 refuses the grammar for the fold, and by a run of the
classifier of commit 4f6b99063 for nothing else: it gives the degree 2 with the fold as its only
witness, and without the predicate it accepts the grammar as linear.

## Lemma 3 (Characters Taken From Records)

*Let $t$ reach no rule on a left-recursion cycle, let no limit stop $P$ or the parse from scratch
and let no memory limit drop an entry. Under the rules (R1), (R5), (R8) and (R9) of [Units of a
Document Parse](document-units.md#the-rules), $X_{\text{take}} \le U_0 + c \cdot (U + R)$.*

*Proof.* Fix a scan site and a position $w$ at which repetitions of the site begin in $P$, and let
$\ell(w)$ be as in [Lemma 5 of that proof](document-units.md#lemma-5-scan-sites). The three cases of
part (a) there cover every repetition from $w$, with or without a resumed run:

- The first repetition walks from $w$, or from the position $w'$ after the iterations that it
  reuses. It takes at most the characters of its rest, at most $\ell(w)$, whether or not it reaches
  its minimum and lays them out.
- A later one that finds a run of this parse, of at least 16 iterations, resumes it whole. The run
  holds the characters that the first one took as iterations of its own, so the later one takes
  none.
- Any other later one has fewer than 16 iterations, or the first one fell short of its minimum. In
  the latter case the later one takes the record that (R9) leaves at $w$, which has no elements,
  after at most 16 characters. It falls short of the same minimum, a constant of the grammar, so the
  characters that it takes number less than that constant. So it takes at most a constant number of
  characters.

So $X_{\text{take}}$ is at most the sum of $\ell(w)$ over the sites and the starts $w$, plus a
constant for each repetition. The repetitions of $P$ number at most a constant times $U + R$, by
*Iterations* in the proof of [Lemma 6 of Documents](documents.md#lemma-6-work-beyond-the-units).
Each start is one of the parse from scratch, by Lemmas 2 and 3 of the units proof, and by part (b)
of its Lemma 5 the parse from scratch counts at least $\ell(w)$ units for the walks from $w$, which
belong to no other site or start. So the sum of the $\ell(w)$ is at most $U_0$. $\square$

The term $U_0$ is needed: the starts can lie before an edit, reuse the iterations up to it and each
take the same characters after it, and $U + R$ counts those characters for none of them. For item 3
of the bound, walks that take the same characters would have to share them, as the walks of a run
site share the iterations that they take.

With left recursion the lemma is open. An evaluation that a growth repeats can begin a walk from $w$
in a body that the parse from scratch does not evaluate again
([Nested growths](documents.md#example-nested-growths)), and part (a) of Lemma 5 is stated for
parses without it.

## Lemma 4 (Chains Over the Parses of a Document)

Divide $X_{\text{chain}}$ into the removals of entries that lag or are out of reach,
$X_{\text{remove}}$, the hashing of keys to build indexes, $X_{\text{index}}$, the probes of the
indexes, $X_{\text{probe}}$, by lookups and stores and for the free place of each entry when an index
is built, and the entries that stores pass beyond the first 32 of a chain to reach the one that they
replace, $X_{\text{link}}$. The hash of the key of a call is work of the call.

Let $P_1, \dots, P_m$ be the parses of one Document, in order and without leaving one out, that
follow its creation or the last drop of its memo, and let them complete, with their terms written
with the index $j$. The bound charges the hashes to the units of the parses and to two more terms:

- $M_j$ is the sum, over the edits between $P_{j-1}$ and $P_j$, of one plus the size of the key of
  each entry that an edit [brings up to date](../runtime/documents.md#reuse) at the positions that it
  replaces. The edits do work for each of these entries, which is not work of a parse ([Bound of a
  Document Parse](../runtime/documents.md#bound-of-a-document-parse)), but they do not read its key.
  So $M_j$ is a charge, at most a constant times the work of the edits times one plus the size of the
  greatest such key.
- $N_j$ is for a parse of an unchanged text. If $j > 1$ and no edit lies between $P_{j-1}$ and $P_j$,
  it is the sum, over the chains of which $P_j$ builds the index, of one plus the size of the key of
  each entry. Otherwise it is 0.

The [linear cost proof](linear-cost.md#lemma-12-document-units) bounds the indexes over the same
parses by the length of the longest chain and the size of the greatest key for each call. Part (b)
needs these only in the parses of an unchanged text.

*(a) For one parse, $X_{\text{remove}} + X_{\text{index}}$ is at most $c \cdot U$ plus one and the
size of the key for each entry that earlier parses left. (b) Over the parses,*

$$\sum_{j=1}^{m} X_{\text{remove},j} \le c \sum_{j=1}^{m} U_j, \qquad
\sum_{j=1}^{m} X_{\text{index},j} \le c \sum_{j=1}^{m} (U_j + M_j + N_j).$$

*Proof.* Call it an **event** of an entry when a parse stores it, when a lookup or a store finds it
and brings it up to date, and when an edit does so. Each store and each lookup belongs to a call or
a step of a growth, which counts at least one unit, and each such call or step makes a constant
number of events. If an ordinary parse memoizes the rule, the call counts the size of the key too.
The key of any other rule is hashed in a constant for each variable: a string that an assignment
bound is hashed by the assignment, and an initial value is a literal of the grammar
([Work of a Document Parse](../runtime/documents.md#work-of-a-document-parse)). So hashing
the key of an entry once costs at most a constant times the units of any event of it that belongs to
a parse, and at most a constant times its share of $M_j$ for an event that belongs to an edit.

*Removals.* A removed entry leaves its chain for good, and no entry is stored twice. So each
removal belongs to the store of its entry.

*Indexes.* An index belongs to one parse, which drops it when it ends. A parse builds the index of a
position at most once, after it has removed the entries of the rest of the chain that lag or are out
of reach, so it hashes an entry at most once to build indexes, by *Long chains* in [Lemma 12 of Linear
Cost](linear-cost.md#lemma-12-document-units). The walk that removes them passes, besides, only
entries that it then hashes, or at most 32 if it builds no index. That gives (a).

For (b), $N_j$ covers the hashes of a parse of an unchanged text. Take the others: the first parse,
and those that have an edit between them and the parse before. An entry that is hashed does not lag,
so its last event lies at most 128 edits back. Between one of its events and the next, or the end,
the first of these parses to hash it can do so without an edit since the event, and each later one
has one more edit at least since then. So at most 129 of them hash the entry there. Charging each
hash to the event before it gives (b). $\square$

Neither term can be left out. $M_j$ is needed in the [example](#repeated-indexes) in which every parse
hashes the same $q$ keys while its units stay constant, and $N_j$ in the
[example](#unchanged-text) in which the same parses follow each other without an edit. In a parse of
an unchanged text the entry of the start call answers, since the parse before stored it or found it
and no edit came since. So the parse makes a single lookup, and $N_j$ is one plus the size of the key
for each entry of one chain at most, that at the start of the text.

The lemma says nothing about $X_{\text{probe}}$ and $X_{\text{link}}$. For the walks of the stores the
[example](#walks-of-stores) shows that there is no such bound. A probe passes the entries whose
hashes are its own or stand in its way, for two reasons:

- **Different keys.** The value of a variable is an integer, a string or a boolean, and the hash reads
  the whole of it, or the assignment for a string that is compared by it. So equal hashes of different
  keys are collisions of a fixed function. Keys of one rule that differ in one integer have different
  hashes, and those that differ in strings or in several variables can collide. If the hashes of the
  different keys of a chain are spread as random ones are, a probe passes a constant number of them
  in expectation. That is a premise and not proved: a text could be made against the function, and
  then a probe can pass the whole chain, and the build of an index of $q$ entries about $q^2/2$.
- **Copies of one key.** A store replaces the entry of its key, so a chain gets a second one only from
  an edit that deletes the text between two positions and joins their entries. The copies of a key at
  a position are therefore at most one more than the edits that joined two positions since the memo
  was last dropped, 65,536 at most. The limit of 128 edits on the lag gives no smaller bound: the edit
  brings the entries that it joins up to date, so none of them begins to lag while the edits go on at
  one position. The copies have equal hashes, whatever the function is, and the build of an index
  passes about $k^2/2$ entries for $k$ copies. The [example](#joined-copies) has as many as edits.

## Examples (The Terms of One Parse)

The examples show that $X_{\text{chain}}$, $X_{\text{search}}$ and $X_{\text{slots}}$ are not at
most a constant times $U + R + U_0$ for one parse, and that apart from the removals and the indexes
a sum over the parses doesn't help either. They are argued from the rules of the engine as built.
Those of the chains and the slots are also counted on its three backends, which agree, with counters
added to the code of commit e02136006e. The searches are not counted.

### Chains

```text
var v int = 0
@start
rule main = y* f $$
rule y = &(n:"x" {v := $n.Start} "x"* f) "x"
rule f = {v >= 0} "." [ab]
```

A parse of $x^q$`.a` calls `f` at the position of the `.` once for each value $0, \dots, q - 1$ of
`v`, so the chain there holds an entry for each. A store links a new entry in front, so the entry of
the value 0 is the last one.

#### One Index

Delete all but one `x`. The edit reaches none of the entries of `f`, which move with their position.
The next parse, of `x.a`, evaluates `y` at 0 and calls `f` with the value 0. The entry of this value
lies behind all the others, so for $q > 32$ the parse builds the index and hashes the $q + 1$ keys
of the chain. It counts 7 units, and the parse from scratch 11, for every $q$ that was counted.

#### Repeated Indexes

From there, insert an `x` before the `.` and delete it again, over and over, with a parse after each
edit. Each edit replaces the position of the entries of `f`, so it brings them all up to date and
none begins to lag. The chain also holds the entry of `y`, whose last attempt fails there. The rule
`y` reads a position, `$n.Start`, so its entry can't move with an edit, and each edit drops it. The
next parse calls `y` there again, finds no entry of it among the first 32, and hashes the $q$ keys of
`f` to build the index. Over the first parse after the deletion and 20 such edits, the keys
hashed number $21q + 1$ for $q = 1000$, $2000$ and $4000$. The units of $k$ such parses add up to at
most $c \cdot k$. Each edit does work for each of the $q$ entries too, and since their keys here have a
constant size, $M_j$ is at most a constant times that work. With a string of length $l$ in the key of
`f`, whose rule an ordinary parse memoizes, the next parse would hash $q \cdot l$ units where the edit
does work for $q$ entries.

#### Unchanged Text

Add 40 alternatives to `main`, each a rule that starts with `"."` and fails after it. From $x^q$`.a`,
delete all the `x`, which moves the $q$ entries of `f` to the position 0, and parse. This stores an
entry of `main` in front of them. Append a `c` and parse again: `y* f` now stops before the end, so
`main` tries the 40 rules at 0 for the first time, and links their entries in front. Its own store
then replaces its old entry in place, behind them. Now parse again and again without an edit. Each
parse makes one lookup, of `main` at 0, which passes 32 entries and builds the index. So it hashes more
than $q$ keys for a constant number of units, and $M_j$ is 0. For $q = 1000$, $2000$ and $4000$ the
parse hashes 1,042, 2,042 and 4,042 keys and counts 2 units.

#### Joined Copies

```text
var v int = 0
@start
rule main = (r "x")* r s $$
rule r = {v >= 0} ""
rule s = {v >= 0} "."
```

Parse $x^{k+8}$`.` and delete the last `x` $k$ times, with a parse after each edit. The entry of
`r` at each position examined nothing, so each edit keeps the one at the deleted `x` and moves those
at the `.`, and the two positions become one. After $k$ edits the chain holds $k + 1$ entries of `r`
under one key, and, since each edit links the entries again in the reverse order, that of `s`
between them. The lookup of `s` passes 32 entries for $k > 64$ or so and builds the index, whose
probes pass about $k^2/2$ entries, against a constant number of units in this parse. For $k = 200$,
$400$ and $800$ the last parse hashes 202, 402 and 802 keys, its probes take 20,303, 80,603 and
321,203 steps, and it counts 20 units. The last step of a probe ends at an empty place, and the
others pass the $k(k+1)/2$ entries: 20,100, 80,200 and 320,400. The walks of the edits pass $k$
entries.

The example needs a variable that `r` reads. Because of it the engine records no run for the
repetition, so each parse calls `r` at every position and finds the entries there again, and none of
them begins to lag. If `r` read no variable, a parse would resume the run without these lookups. The
entries at the positions on the left would then lag, and an edit that reaches entries that lag drops
them, so the copies would stop at about 129.

#### Walks of Stores

From $x^q$`.a`, replace the `a` by `b`. The edit lies in the examined range of every entry of `f`,
so none answers. An entry that does not answer stays until a store replaces it. The next parse
evaluates `f` with every value from 0 up, and the store of the value $i$ passes the $q - 1 - i$
entries in front of the one that it replaces, all but the first 32 of them after the index has found
that entry. So the stores pass about $q^2/2$ entries. The units are at most $c \cdot q$ in both
parses, since the walks of `"x"*` take records after a constant number of characters, and so is $R$,
since these walks stand in a lookahead and resume no run. The new entries take the places of the old
ones, so replacing the `b` by `a` gives the same work again, in every parse: the sum over the parses
is no less than $q$ times the sum of their bounds, up to a constant. For $q = 1000$, $2000$ and
$4000$ the stores of each of the two parses pass 501,004, 2,002,504 and 8,005,504 entries, the first
32 of each walk included, against 9,995, 19,995 and 39,995 units.

### Searches

Parse $x^{2m}$ with `main = s* $$` and `s = "x"`, and delete all but one `x`. The repetition
searches its recorded run of $2m$ iterations for the end of the iterations that it may reuse, which
takes work logarithmic in $m$, against $U + R + U_0 \le c$. With `s = "x" "x"`, insert one `x` at 0
instead. The recorded iterations begin at odd positions after it and the new ones at even positions,
so none is reused, and each of the $m$ evaluated iterations searches the record for one that begins
where it stands. That is work of $m \log m$ against $U_0 \le c \cdot m$, and deleting and inserting
the `x` again gives it in every parse. Since a text has fewer than $2^{31}$ units, the logarithm is
at most 31; it is a factor that the units do not bound, and not a large one.

### Slots

The memo table has one slot for each position, and a gap for the positions that edits delete or add.
A store beyond the last slot grows the table. The engine doubles the capacity, but to at most the
number of positions of the text, or to the slot that the store needs if this is more. That limit
leaves the gap out. A table with a gap of $G$ slots needs the slot $p + G$ for the position $p$, so
once $p + G$ passes the number of positions, the capacity becomes exactly what the store needs, and
the next store at a new position copies the whole table again.

With `main = s* $$` and `s = "x" / "a" "b"`, parse $x^N$`!`$x^N$, which fails at the `!`, and delete
the first $N + 1$ characters. The next parse stores at the positions $0$ to $N$ behind a gap of $N +
1$ slots, and beyond the spare capacity that the edit leaves, each store copies more than $N$ slots.
So $X_{\text{slots}} \ge c \cdot N^2$ against $U_0 \le c' \cdot N$. For $N = 6000$, $12000$ and
$24000$ the growths of the parse copy 38,467,665, 153,826,465 and 615,217,473 slots, four times as
many for twice the text, against 12,002, 24,002 and 48,002 units, the same as from scratch.

## Lemma 5 (What Restores the Bound of One Parse)

The following rules are not those of the engine as built. They are stated here to show how the terms
can be bounded for each parse alone.

- **(C1) Indexes that stay.** An entry keeps the hash of its key from its store. The index of a chain
  moves with the slot of its position and is kept when an edit brings the entries there up to date.
  The store that makes a chain longer than 32 entries builds the index from these hashes, and each
  later store adds its entry. An edit that joins two positions keeps one entry of each key: one
  computed outside a lookahead if there is one, since an entry computed inside a lookahead does not
  answer a call outside.
- **(C2) Replacement in place.** A store that finds an entry under its key puts the new result in the
  place of the old one without walking the chain, as a chain linked in both directions allows.
- **(C3) Removal in small steps.** The entries of a chain are also ordered by their last event. A
  lookup passes at most 32 entries of the chain, lagging ones included, before it probes the index,
  and a store removes at most the two oldest entries, if they lag. An entry that lags answers no
  call.
- **(C4) Spread hashes.** A hash depends on the whole of each value of the key, but on the stamp of
  the assignment for a string that is compared by it, and a probe passes at most a constant number
  of entries. The engine hashes keys in this way; that the probes among different keys are short is
  the premise of Lemma 4.
- **(C5) Searches from the last place.** The search for the recorded iteration that begins where the
  repetition stands starts at the iteration where the search before it ended, and doubles its step
  until it passes that place. The search for the end of the iterations to reuse starts at the first
  recorded one in the same way. Sharing a span of $k$ iterations takes work logarithmic in $k$, not in
  the length of the record.
- **(C6) Growth past the gap.** A growth of the slots closes the gap but for room for later
  insertions, at most 1,024 slots or a sixteenth of the others. It doubles the capacity for the
  other slots, or makes room for every position of the text if that is less, or for the slot
  that the store needs if that is more.

*Let the parse be in the setting of the [units proof](document-units.md#setting), so that no limit
stops it and no memory limit drops an entry. (a) Under (C1) to (C4), $X_{\text{chain}} \le c \cdot
U$. (b) Under (C5),*

$$X_{\text{search}} \le c \cdot \Big(U + R + \sum_i \log_2 (1 + a_i) + \sum_r \log_2 (1 + k_r)\Big),$$

*where $i$ runs over the evaluated iterations of the repetitions that resume a run, $a_i$ is the
number of position units that iteration $i$ advances over, $r$ runs over the takes of records of run
sites, and $k_r$ is the number of iterations that $r$ takes. (c) Under (C6) and the rule (R8) of the
[units proof](document-units.md#the-rules), and where $t$ reaches no rule on a left-recursion cycle,
$X_{\text{slots}} \le c \cdot U_0$.*

*Proof of (a).* Each lookup and each store hashes its own key once, which its call pays for as in
the proof of Lemma 4, and does a constant number of comparisons, steps along the chain, removals and
additions to the index. A build adds at most 33 entries by hashes that they hold.

*Proof of (b).* A search that ends $k$ iterations after the place where it starts takes at most a
constant times $1 + \log_2 (1 + k)$. The search for the end of the iterations to reuse passes $k$
iterations that the parse reuses, and so does the sharing of a span, and $\log_2 (1 + k) \le k$, so
these are at most a constant times $R$ plus a constant for each repetition. The search after an
evaluated iteration passes the recorded iterations that begin between the place where the iteration
begins and the place where it ends. Recorded iterations begin at strictly increasing positions, so
these are at most $a_i$ and one more. Sharing the iterations that a walk takes from the record of a
run site is the last kind of work, a constant times $1 + \log_2 (1 + k_r)$ for each take, and a
repetition makes at most one. The evaluated iterations and the repetitions number at most a constant
times $U + R$, by the proof of [Lemma 6 of Documents](documents.md#lemma-6-work-beyond-the-units).

*Proof of (c).* Number the growths of the parse in order. Let growth $i$ copy $h_i$ slots outside
the gap and serve a store at the position $p_i$, so $h_i \le p_i$. Since it grows, $p_i$ is at least
the capacity without the gap. So it makes at most $2 h_i + 2 p_i$ slots, a constant, and the room
kept for insertions, at most 1,024 slots or a sixteenth of $h_i$, and it takes at most a constant
times $p_i + 1$. After it the table reaches past $p_i$, so $h_{i+1} > p_i$, and has room for $2 h_i$
slots besides the gap, or for every position, and then no growth follows. A store takes no slot of
the gap, so $p_{i+2} \ge 2 h_{i+1} > 2 p_i$. So the $p_i$ add up to at most four times the last of
them, $p$. $P$ makes a call at $p$, and the parse from scratch makes it too, by [Lemma 3 of the
units proof](document-units.md#lemma-3-the-parse-from-scratch-makes-every-frame-and-element). Before
it, that parse has advanced over every position unit before $p$, each at one unit at least, so $p
\le U_0$. $\square$

The first sum in (b) is at most the sum of the $a_i$, so it is at most a constant times $U_0$ where
the lengths of the evaluated iterations add up to that, as they do in the example of the misplaced
iterations above. In general it is not: iterations from many starts can overlap, and the parse from
scratch can take most of each from the memo. The second sum is not bounded by the units either. In
the [grammar below](#counterexample-reused-iterations), parse `x` and insert $x^{m-1}$. The walk of
`e*` from 0 evaluates its iterations, and the one from each later position takes the rest from its
record, at most one unit for $m - i$ iterations, so the sum is about $m \log_2 m$ against $U + R +
U_0 \le c \cdot m$. Both logarithms are at most 31, for each evaluated iteration and each take, by
the limit on the length of a text. Whether other rules remove them is open.

(C6) gives nothing for item 3 of the bound: after an edit at the end of a long text a parse can
store one entry past the slots, with a constant number of units, and the growth copies them all.
Room for a constant share of the positions beyond those of the text makes this rare over the parses
of a Document, but not absent in one parse; a table in pieces of constant size would reduce it to
the list of the pieces.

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
iterations, and the walk from each later $i < m$ takes the record of the site at $i$, which gives
its run the $m - i$ iterations of the rest ([Reuse Model](../runtime/documents.md#reuse-model)). The
Document records each run of at least 16 iterations, the taken ones included ([Reuse
Model](../runtime/documents.md#reuse-model)). The appended `x` is an insertion at $a = b = m$. The
entry of `main` and the entry of `y` at each $i < m$ examined slot $m$, the end of the input, where
the walk failed, and a slot before it, so each is dropped, and $P$ calls `y` again at each $i < m$.
At each $i < m$ the repetition `e*` resumes the record of the previous parse at $i \le a$ across the
edit, which takes precedence over the records of the site, and reuses its recorded iterations while
their examined ranges end at or before $a$: every one of them, since the iteration at $j$ examines
$[j, j + 1)$ and one taken from a record holds the range $[j, m)$ of the iterations of the rest. So
$P$ reuses $m - i$ iterations at each $i$ with $m - i \ge 16$, and $R = \sum_{k=16}^{m} k$.
$\square$

So $R / U_0 \ge (m + 1)/(2c) - 120/(c\,m)$ grows without bound, and with it the bound of item 3,
though the engine takes the reused iterations of each run as one span. The work of a backend that
takes them one at a time grows with $R$ itself. The grammar is not in the Linear Cost class: its
classification is polynomial of degree 2, since the second alternative of `y` starts again inside
the input that `e*` examined, in the repetition `y*`. It shows that A3 needs a hypothesis of its
own, not that the theorem fails.

## Theorem 1 (One Parse)

Let $P$ be a Document parse as in the setting, and assume A1 to A4. Let no limit stop $P$ or the
parse from scratch and no memory limit drop an entry. Let $t$ reach no rule on a left-recursion
cycle and let $P$ follow the rules (R1), (R5), (R8) and (R9) of [Units of a Document
Parse](document-units.md#the-rules), as [Lemma 3](#lemma-3-characters-taken-from-records) asks, or
let $X_{\text{take}} \le c \cdot (U + R + U_0)$ hold in another way. Then, for a constant $c$ that
depends only on the grammar and the backend,

$$W \le c \cdot K_s \cdot (L_s + 1) \cdot \hat{n} + X_{\text{chain}} + X_{\text{search}} + X_{\text{slots}}.$$

Here $X_{\text{chain}} \le c \cdot U + X_{\text{old}} + X_{\text{probe}} + X_{\text{link}}$, where
$X_{\text{old}}$ is one plus the size of the key for each entry that earlier parses left.

*Proof.* The argument has four steps.

1. **Work of $P$ in units.** By [Lemma 6 of Documents](documents.md#lemma-6-work-beyond-the-units),
   $W \le c_1 (U + R + D_P + J + X_{\text{take}}) + X_{\text{chain}} + X_{\text{search}} +
   X_{\text{slots}}$.

2. **Units of the parse from scratch.** By A1, A3 and A4, $U$, $R$ and $D_P$ are each at most a
   constant times $U_0$, and so is $X_{\text{take}}$ by Lemma 3. So the first term is at most
   $c_2 (U_0 + J)$.

3. **Units of the parse from scratch in $K_s$ and $L_s$.** By Lemma 1, which applies under every
   premise of A2 and not under conditions 1 to 5 and (R1) alone, $U_0 \le c_3 \cdot K_s (L_s + 1)
   \hat{n}$.

4. **Copies.** By the definition of the bound, $J \le c_4 \cdot n \le c_4 \cdot \hat{n}$.

Substituting steps 3 and 4 into step 2 gives the bound, since $K_s \ge 1$ and $L_s \ge 0$. The bound
of $X_{\text{chain}}$ is part (a) of Lemma 4. $\square$

So a parse has the bound of a parse from scratch, $W \le c \cdot K_s (L_s + 1) \hat{n}$, wherever the
three terms are at most a constant times $U + R + U_0$. The examples show that they need not be.
Under (C1) to (C4) and (C6), and without left recursion, only the logarithms of (C5) remain beyond
it.

## Theorem 2 (The Parses of a Document)

Let $P_1, \dots, P_m$ be parses of one Document as in Lemma 4, each as in Theorem 1. Then

$$\sum_{j=1}^{m} W_j \le c \sum_{j=1}^{m} \big( K_j (L_j + 1) \hat{n}_j + M_j + N_j \big)
 + \sum_{j=1}^{m} \big( X_{\text{probe},j} + X_{\text{link},j} + X_{\text{search},j} + X_{\text{slots},j} \big),$$

where $K_j$, $L_j$ and $\hat{n}_j$ are the $K_s$, $L_s$ and $\hat{n}$ of $P_j$, and $M_j$ and $N_j$
are the charges of Lemma 4.

*Proof.* Add the bounds of Theorem 1, with part (b) of Lemma 4 for the removals and the indexes and
$U_j \le U_{0,j} \le c \cdot K_j (L_j + 1) \hat{n}_j$ by A1 and Lemma 1. $\square$

So the removals and the hashing of the keys for the indexes were paid for before, by the parse that
stored or last found an entry, with two exceptions. $M_j$ charges the keys of the entries that an edit
at their position brought up to date; the edits themselves pay for those only up to the size of the
keys. $N_j$ charges the chain that a parse of an unchanged text indexes again. The other four terms
are not paid for in this way. For each of them an example shows it, that of the slots within one parse
and the others again in every parse.

The contribution of this chapter is the composition of the work of a Document parse with the Linear
Cost bound of the base $U_0$, which Lemma 1 derives from A2, and the account of the terms beyond the
units. The chapter proves none of the assumptions; its counterexample shows that A3 does not hold
without A2.

## What the Proof Does Not Show

- **Item 1.** $U \le U_0$ is A1. Without it $U_0$ is not an upper bound on the
  units that $P$ counts, so the theorem does not follow. Where A1 is not proved, which
  [Open Parts of Documents](documents.md#open-parts) describes, it is the open part of the cost of a
  Document parse; on the example of nested growths there it is expected to fail.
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
- **The terms beyond the units.** For the engine as built, the walks of stores, the probes, the
  searches and the growth of the slots are terms of both theorems, since they can exceed the bound.
  Lemma 5 gives rules that bound them, but for the logarithms of its part (b). No implementation
  follows these rules.
- **Characters taken from records with left recursion.** Lemma 3 is proved for a text whose parse
  reaches no rule on a left-recursion cycle.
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
  measures the units of work of a Document parse, its pending edits included,
  against those of a parse from scratch: at most 4.3 times on the test grammar. That measurement does
  not isolate item 1, the ratio $U / U_0$ of the units that $P$ counts, so it neither shows nor
  refutes A1.
