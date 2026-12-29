# Units of a Document Parse

Arata Furukawa · Last revised 2026-12-29

This proof compares the [compute units](../runtime/parsing.md#compute-units) of a parse of a
[Document](../runtime/documents.md) after edits with those of a parse of its text from scratch. It
shows that the Document parse counts at most as many under eight rules, named (R1) to (R8), and it
shows what remains when one of them is missing. The principle behind the rules is that what a parse
counts for a set of calls must not depend on which of them comes first: a kept result of an outer
rule hides the calls inside it, so the calls that remain can come in another order than in the parse
from scratch. The specification states (R1), (R4), (R5) and (R6) today. It does not state (R2), (R3)
and (R8), and (R7) concerns threshold entries, which no implementation keeps. So the theorem is not
a statement about the parses that the specification describes today;
[Without One of the Rules](#without-one-of-the-rules) says what holds of them.

## Setting

$P$ is a parse of a Document on its current text $t$, after any edits and any earlier parses. $S$ is
the ordinary parse of $t$ from scratch with the same grammar, start rule and options, and
$\mathcal R$ the reference parse of $t$, which answers no call from a memo and takes no record. No
limit stops any of them, no memory limit drops an entry, and none inserts missing tokens. $U_P$ and
$U_S$ are the units of $P$ and $S$, without two kinds of events: the entries of recovered errors
that a store takes, which [Recovered Errors](#recovered-errors) discusses, and the comparisons of
the strings of a key that a lookup makes.

All three parses give the same outcome to each call and to each walk of a repetition, by the
[Documents](documents.md#theorem-document-parses-equal-fresh-parses),
[Memoization](memoization.md#theorem-memoization-never-changes-the-result),
[Run Sites](run-sites.md) and [Skip Runs](skip-runs.md) proofs. The lookahead state changes no step
of an evaluation, only what it records ((A1) of the [Memoization](memoization.md#assumptions)
proof). The **key** of a call is its rule, position, binding level and the values of the variables
that the rule reads. A rule and its value-free twin make the same steps with the same units, except
that the twin calls twins ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)); in a
key they count as one rule here.

A call is **independent** if its full evaluation reads no result of a growth that was open when the
call began. A call of a rule on no left-recursion cycle is independent, and so is a call at a
position where no rule of its cycle grows. Two evaluations of one key take the same steps until one
of them reads the result of a growth open at its start, so if one of them is independent, both are.

A rule is **transient** if an ordinary parse does not memoize it. A **site** is a run site, a
skip-run site or a scan site.

### The Rules

- **(R1) Lookaheads.** A Document parse evaluates every call of a rule inside a lookahead or a
  `skip` as a call outside them, and memoizes every rule, so an entry answers in both states.
- **(R2) Called leaders.** An entry records the set of the pairs of a leader of the rule's cycle and
  a binding level that its evaluation, made without reuse, calls at its start position. It answers a
  call unless one of these pairs grows there now.
- **(R3) Nesting.** Every result kept while leaders grow at a position, a step of a growth and an
  outcome of a lookahead included, is kept under the sequence of the growths open at that position,
  from the first inwards, each with its leader, its binding level and the values of its variables,
  and answers only under that sequence. A step of a growth is kept under the sequence that includes
  this growth.
- **(R4) Values.** Growing results are compared by value and not by examined range, and every two
  equal ones are found equal.
- **(R5) Records.** In a Document parse every site is hot from the start, and every walk looks up
  and records from its first iteration, below its minimum too, and records the position of the
  iteration that failed as well. A take of a record of a run site or a skip run counts
  $\min(\max(1, K), B)$, with $K$ the units of the site's key and $B$ the bound of the record. A
  take at a scan site and a resumed iteration count nothing.
- **(R6) Stores.** A store that the parse from scratch would not make at that call takes its
  recovered errors at no unit.
- **(R7) Threshold entries.** The entries of threshold rules are found by the values of all
  variables of the key, and the key counts no unit in a Document parse.
- **(R8) One kind of evaluation.** A Document parse evaluates a call of a twin as a call of its
  rule, and a walk without values as one with values.

## Lemma 1 (Evaluations of an Independent Call)

*Under (R1) and (R2), $P$ evaluates each key at most once by an independent call. For a rule on no
left-recursion cycle, (R1) is enough.*

*Proof.* No edit is made during $P$, so an entry that $P$ stored, or that a lookup of $P$ found,
does not begin to lag and stays. Let an independent call of the key be evaluated, and let a later
independent call have the same key. The first left an entry, which by (R1) answers in either
lookahead state. If the rule is on no cycle, the entry answers. Otherwise, if it does not answer, by
(R2) a pair that the full evaluation calls at the start position grows there now. The later
evaluation takes the same steps as the first until it reads the result of a growth open at its
start, so it either reads one earlier or calls that pair and reads its result. Either way it is not
independent. $\square$

A run that $P$ resumed inside the first evaluation can hide a call of a leader, so an implementation
that collects the set from the calls it makes can record fewer pairs than (R2) asks for. This is
harmless. The element of a repetition that is not [seeded](../runtime/documents.md#reuse-model)
calls no rule of the cycle at the start position. A run of a seeded one is recorded only if no call
in it read the result of a growth, so a hidden call of a leader $\ell$ ran its body without reading
$\ell$. Every evaluation of that key then does the same, and no call within it can reach $\ell$ at
that position. So no call that would need $\ell$ in its set is made while $\ell$ grows there.

## Lemma 2 (Own Units)

A **frame** is the start of the parse, an evaluation of the body of a memoized rule by an
independent call, or a long evaluation of a threshold rule. An **element** is an evaluation of the
element of a run site or a skip run at a position, for given values of the site's key. The **own
steps** of a frame or an element are the steps that it makes outside the frames and elements inside
it. The evaluations of transient rules and the short evaluations of threshold rules belong to the
own steps of what contains them. Its **own units** are those of its own steps without the takes and
without the characters of the walks of scan sites. A call that starts a frame counts its unit and
its key in the own units around it. The **starts** of a frame or an element are the walks of sites
that its own steps begin.

*Let no rule be on a left-recursion cycle. For a frame or an element $x$ there are a number $X(x)$
and a list of starts that depend only on its key, its position and $t$. Each evaluation of $x$ in
$S$ has at least these own units and exactly these starts, and each in $P$ has at most these own
units and a part of these starts.*

*Proof.* The evaluations of one key make the same steps and get the same results from their calls
and walks. $S$ memoizes no transient rule, so it performs all own steps, and it counts a suffix copy
and the key of a threshold rule besides, which $P$ does not. In $P$ an entry can answer a call of a
transient rule, whatever assignment bound its strings, and a run can supply iterations. Both leave
out steps and add none. $\square$

## Lemma 3 (The Parse From Scratch Makes Every Frame and Element)

*Let no rule be on a left-recursion cycle. Under (R8), $S$ evaluates every frame and every element
that $P$ evaluates.*

*Proof.* Each frame and element of $P$ is one of $\mathcal R$, since the calls and walks of $P$ have
the outcomes of $\mathcal R$. By induction on what contains it in $\mathcal R$: the start is a frame
of $S$. Let $S$ evaluate the frame or element around it. Then $S$ makes the call or begins the walk
by Lemma 2. A call is evaluated, or answered by an entry that an evaluation of the same key in $S$
stored. A walk arrives at the position of the element, unless it takes a record before it, and at
the position it evaluates the element or takes a record. A record was made by an earlier walk of the
same site from the same position with the same values of the key, which evaluated the element there
or took an earlier record. The earliest walk of $S$ that has the element in its rest evaluated it.
That walk may be one with values where the walk of $P$ is one without, or the other way round. By
(R8) this makes no difference to $P$, and in a key a rule and its twin are one. $\square$

## Lemma 4 (Takes of Run Sites and Skip Runs)

Fix a site and values of its key along a walk. For a position $v$ where an iteration of the site can
begin, let $B(v)$ be the bound of a record there, $\tau(v) = \min(\max(1, K(v)), B(v))$ the units of
a take, and $v^+$ the position, with the values of the key there, after the iteration. By
[Compute Units](../runtime/parsing.md#compute-units), $B(v) = 0$ where the iteration fails or
matches the empty string, and otherwise $B(v) = 1 + \tau(v^+)$. Call $v$ *live* if $B(v) > 0$. Then
$\tau(v) \ge 1$, and

$$\tau(v) - \tau(v^+) \le 1. \qquad (1)$$

Let $V$ be the set of the live $v$ of all sites whose element $S$ evaluates. If $v \in V$ and $v^+$
is live, then $v^+ \in V$ by the argument of Lemma 3. For $v \in V$ let $n^*(v)$ be the number of
walks that begin at $v$ among the starts of the **first** evaluations in $S$ of all frames and
elements, let $c(v)$ be the number of $u \in V$ of the same site with $u^+ = v$, and let

$$T^* = \sum_{v \in V} (n^*(v) + c(v) - 1)\, \tau(v).$$

Each term is at least 0: a walk of $S$ arrives at $v$ from some $u$ or begins there, and the first
evaluation of what begins it begins it too, by Lemma 2.

*Let no rule be on a left-recursion cycle. (a) Under (R1), (R5) and (R8), $P$ evaluates each element
at most once, and its takes count at most $T^*$. (b) The takes of $S$ and the own units of the
evaluations of $S$ that are not the first of their frame or element, together with the characters in
item (b) of Lemma 5 that belong to starts of such evaluations, count at least $T^*$.*

*Proof of (a).* Every walk of $P$ is outside lookaheads or inside one of its own rule, by (R1), so
each site has one set of records, and by (R8) these all hold elements. An element of a site does not
reach the site again at the same position, since that would be a left-recursion cycle. So a walk
that begins inside an iteration at $u$ visits only positions after $u$, and it ends before the outer
walk goes on. So when a walk arrives at $v$ and an earlier walk evaluated the element there, that
walk has ended and recorded $v$. This gives the first claim.

Join each live $v$ that $P$ or $S$ reaches to $v^+$. The live positions form trees, each with one
root, whose $v^+$ is not live. *A site with a key.* $P$ resumes no run there. Let $v$ be live and
reached by $P$. The first walk that arrives evaluates the element, and each later one takes the
record. The arrivals are the walks that begin at $v$, at most $n^*(v)$ by Lemmas 1 to 3, and one for
each $u$ with $u^+ = v$ whose element $P$ evaluated, at most $c(v)$. So the takes at $v$ count at
most $(n^*(v) + c(v) - 1)\,\tau(v)$.

*A site without a key.* Here $\tau(v) = 1$ at every live $v$, and a walk takes at most one record.
In a tree with $m$ walks of $P$, $m \ge 1$, at least one walk passes the root by evaluating or
resuming its iteration, since a record in the tree comes from a walk that did. So the takes count at
most $m - 1$. In $T^*$ the tree has the terms $\sum (n^*(v) + c(v) - 1)$. The sum of the $c(v)$ is
the number of its positions less one, so the terms sum to $\sum n^*(v) - 1 \ge m - 1$.

*Proof of (b).* For $v \in V$ let $e(v) \ge 1$ be the evaluations of the element in $S$ and $n'(v)$
the walks of $S$ that begin at $v$ and are not counted in $n^*(v)$. Each arrival at $v$ evaluates
the element or takes a record, so the takes at $v$ are

$$n^*(v) + n'(v) + \sum_{u^+ = v} e(u) - e(v)
  = (n^*(v) + c(v) - 1) + n'(v) + \sum_{u^+ = v} (e(u) - 1) - (e(v) - 1).$$

This holds whichever records $S$ keeps, by lookahead state, by values or none before a site is hot.
Multiply by $\tau(v)$ and sum. With (1), and with $\tau(u^+) = 0$ where $u^+$ is not live, the takes
count at least

$$T^* + \sum_v n'(v)\,\tau(v) - \sum_u (e(u) - 1).$$

It remains to find one unit for each of the $e(u) - 1$ later evaluations of the element at a live
$u$. Its iteration advances. If it does so by a terminal or a call in its own steps, that is one of
its own units. Otherwise it does so by a walk that it begins. At a run site or a skip run that walk
begins at a live $w$ and is counted in $n'(w)$, so $\tau(w) \ge 1$ is that unit. At a scan site it
is one of the characters. Each walk is begun by one evaluation, so no unit is used twice. $\square$

The sum $T^*$ does not depend on an order of the walks. This is why a record that $S$ made inside a
call that $P$ answers from an entry gives $S$ no advantage: $P$ evaluates the elements that this
record holds, and $S$ evaluated them where it made the record.

## Lemma 5 (Scan Sites)

Let a walk of a scan site from $w$ advance over $\ell(w)$ units, and over $a(w) \le \ell(w)$ units
in its first 16 characters, or in all of them if there are fewer.

*Let no rule be on a left-recursion cycle. With $m \ge 1$ walks from $w$: (a) under (R1), (R5) and
(R8), $P$ counts at most $\ell(w) + (m - 1)\,a(w)$ units for them. (b) $S$ counts at least that.*

*Proof.* In $P$ the site is hot and by (R1) and (R8) keeps one set of records, so each walk after
the first takes the record of $w$ after 16 characters, or ends before. A run that supplies
characters counts less. In $S$ a take needs a record of a walk from $w$ in the same state and of the
same kind, so the first of all walks from $w$ takes none, and every other one advances over at least
$a(w)$. $\square$

## Theorem 1 (Without Left Recursion)

*Let no rule that $t$ reaches be on a left-recursion cycle. Under (R1), (R5), (R7) and (R8),
$U_P \le U_S$.*

*Proof.* Let $F$ be the set of the frames and elements of $S$. By Lemma 3 those of $P$ are in $F$.
$P$ evaluates each at most once: a frame of a memoized rule by Lemma 1, a long evaluation of a
threshold rule by (R7), since its entry is found by the values of the key, and an element by Lemma
4. By Lemma 2 the own units of $P$ are at most $\sum_{x \in F} X(x)$. By Lemma 4 its takes count at
   most $T^*$. By Lemmas 2 and 5 its scan sites count at most
   $\sum_w (\ell(w) + (m^*(w) - 1)\,a(w))$, with $m^*(w)$ the walks from $w$ among the starts of the
   first evaluations in $S$. $S$ counts $\sum_{x \in F} X(x)$ for the own steps of the first
   evaluations, the same sum for the walks of scan sites that they begin, and $T^*$ for the rest, by
   Lemma 4 (b). $\square$

Nesting does not multiply anything here: the sums run over keys and not over paths of calls, and a
frame inside another one has a key of its own.

## Theorem 2 (With Left Recursion)

On a cycle an independent evaluation contains calls that read the growths open around them. Let
$\iota$ be an independent evaluation. A call or a step of a growth is **rooted** at $\iota$ if it
reads the result of a growth open at its start and $\iota$ is the innermost independent evaluation
around it.

**(1) The root is the first growth.** Let $c$ at $p$ be rooted at $\iota$ and read the growth of
$g$. This growth began inside $\iota$, or is that of $\iota$ itself: otherwise $\iota$ would lie
between the start of the growth at $p$ and $c$, so it would begin at $p$ and read a growth open at
its start. Let $g_1$ be the first growth at $p$ that began in $\iota$ and is open at $c$. The call
that began it read no growth that began in $\iota$, since none was open at $p$, and none that was
open before, since $\iota$ is independent. So it is independent and contains $c$, and it is $\iota$.
Hence $\iota$ is a call of a leader at $p$, and the sequence of the growths open at $c$ is that at
$\iota$, followed by a sequence $N$ that begins with the growth of $\iota$.

**(2) Extended keys.** The *extended key* of $c$ is the key of $\iota$, the sequence $N$, the key of
$c$ and the growing results that $c$ reads. For a step it holds the result from which the step
starts too. Assume

- **(L)** no call or step observes by its outcome a lookahead that reads a growing result.

Then the steps that $c$ makes outside the independent evaluations inside it are a function of its
extended key, since a step can differ only after a call is answered with a different growing result.

*Assume (L). Under (R1) to (R5), (R7) and (R8), with (R3) and (R4) for $S$ too, $U_P \le U_S$.*

*Proof.* Take as frames the evaluations of memoized rules by independent calls, the evaluations of
memoized rules rooted at some $\iota$, the evaluated steps of growths and the long evaluations of
threshold rules, each with its key or extended key. With (2), Lemma 2 holds as before. A run that
$P$ resumes hides no rooted call: a run of a seeded repetition read no growing result, and an
element of another one reads no growth open at its start.

*$P$ evaluates each frame at most once.* For independent calls this is Lemma 1. So $P$ evaluates
$\iota$ once. The results kept at $p$ live until the first growth there ends, which is not before
$\iota$ ends. A second call in $\iota$ with the same extended key has the same sequence of growths,
so by (R3) and (R4) the kept result of the first answers it, and by (R1) in either lookahead state.
The same holds of a step. A result of a transient rule can be kept too, which only leaves out steps.

*$S$ evaluates every frame that $P$ evaluates.* The induction of Lemma 3 goes on as before where the
call is independent: an entry holds an independent result, so an evaluation of the same key stored
it. Let the call $c$ be rooted at $\iota$, where $S$ evaluates $\iota$ and makes $c$. No entry
answers $c$, since then an evaluation of its key would be independent. If a kept result answers it,
that result was kept by (R3) under the same sequence, which contains the growth of $\iota$ with its
key. So it was made inside an evaluation of that key. This one took the same steps as $\iota$ and is
independent too, and the result read equal growing results. So $S$ evaluated the extended key of $c$
there. For a step the argument is the same.

The element of a site calls no rule of a cycle ([Run Sites](../runtime/parsing.md#run-sites),
[Skip Runs](../runtime/parsing.md#skip-runs)), and scan sites call no rule. So Lemmas 4 and 5 hold
with these frames, and the sum of Theorem 1 gives the claim. $\square$

**Why (R3) must hold for $S$.** If $S$ kept results under the set of the open growths, a result kept
under the sequence $(\iota, h)$ would answer a call under $(h, \iota)$, which has another root. $S$
would then not evaluate the extended key of that call, and $P$ might.

**Where the proof stops without (L).** Let a call $c$ observe the outcome of a lookahead, and let a
call in the lookahead read a growing result. A kept result of $c$ answers whenever the outcome is
the same, also where the lookahead would now read another result. So the steps inside the lookahead
are not a function of what the kept result records: item (2) fails, and with it Lemma 2. $P$ and $S$
can then evaluate $c$ first at different growing results. This needs a difference in what the two
parses keep in one growth, and two are known: $S$ leaves the first result of a memoized rule at a
position without an entry, and $P$ keeps the results of transient rules. So the open grammars are
those with a cycle that has a lookahead that calls a rule of the cycle at its own start position, as
`!(l "!")` in a rule that `l` calls, inside a rule that is transient or whose first evaluation $S$
does not keep. No grammar of this kind is known on which $P$ counts more.

## Recovered Errors

The theorems leave out the entries of recovered errors that a store takes. In a parse that recovers
no error there are none. Otherwise the proof stops at one step. Let a frame $x$ walk a run site
whose elements recover errors. Where $S$ takes a record in that walk, it records one entry for the
whole rest, and the store of $x$ takes one. $P$ evaluates the elements there if the record of $S$
was made in a frame that $P$ answers from an entry, and its store of $x$ takes an entry for each
error. The parse from scratch makes this store too, so (R6) does not apply. $S$ took the entries of
these elements where it evaluated them, but only if it stored that frame, and the first evaluation
of a rule at a position may leave no result. $S$ evaluates an element twice before a record holds
it, and the second evaluation counts the errors that it builds again, which suggests that $S$ pays
for the entries. This is not proved, and no grammar is known on which $P$ counts more.

Outside such walks each entry that $P$ takes is one that $S$ takes in the evaluation that stores the
result, by Lemma 2, or falls under (R6).

