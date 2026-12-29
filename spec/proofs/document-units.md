# Units of a Document Parse

Arata Furukawa · Last revised 2026-12-29

This proof compares the [compute units](../runtime/parsing.md#compute-units) of a parse $P$ of a
[Document](../runtime/documents.md), the first one or one after edits, with those of a parse $S$ of
its text from scratch, under nine rules named (R1) to (R9). The principle behind the rules is that
what a parse counts for a set of calls must not depend on which of them comes first: a kept result
of an outer rule hides the calls inside it, so the calls that remain can come in another order than
in the parse from scratch.

**What is shown.** $P$ counts at most as many units as $S$

- without left recursion, under (R1), (R5) and (R7) to (R9)
  ([Theorem 1](#theorem-1-without-left-recursion));
- with left recursion, under (R1) to (R5) and (R7) to (R9), if $S$ follows (R3) and (R4) too and no
  result observes a lookahead that reads a growing result, which is assumption (L)
  ([Theorem 2](#theorem-2-with-left-recursion)).

**What is left out.** Both theorems leave out two kinds of units: the entries of recovered errors
that a store takes, and the comparisons of the strings of a key that a lookup makes. Neither covers
a parse with missing-token insertion or a parse in which a memory limit drops entries. So item 1 of
the [bound of a Document parse](../runtime/documents.md#bound-of-a-document-parse) is not proved in
full even under all the rules.

**What holds today.** The specification states (R1), (R5) and (R6), (R8) under
[Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules), (R9) under
[Scan Sites](../runtime/parsing.md#scan-sites), and (R4) up to a cap of 64 compared pairs. It does
not state (R2) and (R3). (R7) is about threshold entries; as long as no parse from scratch keeps
them, a threshold rule is an ordinary transient rule and (R7) is not needed. So with the same units
and parses left out, a parse of a Document counts at most the units of a parse from scratch for
every text whose parse reaches no rule on a left-recursion cycle. On a left-recursion cycle the
examples without [(R2)](#without-r2-one-more-for-each-leader) and
[(R3)](#without-r3-order-of-the-growths) are ones in which it counts more.
[Without One of the Rules](#without-one-of-the-rules) shows for the other rules where the proofs use
them, and on which texts $P$ counts more without them where that is known.

## Setting

$P$ is a parse of a Document on its current text $t$, after any edits and any earlier parses, or
the first one. $S$ is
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
that the twin calls twins ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). They
are two rules with keys of their own, except for the merged rules of (R8), where the two count as
one rule in a key, here also for $S$.

A call is **independent** if its full evaluation reads no result of a growth that was open when the
call began. A call of a rule on no left-recursion cycle is independent, and so is a call at a
position where no rule of its cycle grows. Two evaluations of one key take the same steps until one
of them reads the result of a growth open at its start. So two independent evaluations of one key
take the same steps, and an evaluation is independent if another one of its key is and no leader
that this one calls at the start position grows there.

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
- **(R8) Merged rules.** A Document parse evaluates a call of the twin of a merged rule as a call of
  the rule and leaves the value out, also where the call is that of a text capture.
- **(R9) Short walks.** A repetition of a scan site that resumed iterations of a run, ends below its
  minimum and has at least 16 iterations in all, records the walk from its own start: its end, the
  number of all its iterations, no elements, and an examined range that covers the resumed
  iterations too.

The *forms* of a rule are the rule itself and its twin, if it has one. A form is *reached* if a
start rule of the grammar is this form, or a reached form calls it, as
[Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules) decides which of the two a call
evaluates. A rule is **mixed** if both of its forms are reached and its body contains a run site
whose iterations have values in the rule. The **merged** rules are the least set that contains the
mixed rules and every rule with both forms reached that the body of a merged rule calls, wherever
the call stands. The grammar decides them. A rule on a left-recursion cycle has no twin, so it is
never merged.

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

*Let no rule be on a left-recursion cycle. Under (R8), $P$ walks each run site of a rule in one kind
only, with values or without, for each form of a rule that is not merged and for each merged rule.
$S$ evaluates every frame and every element that $P$ evaluates, where an element of a merged rule
counts as the same in both kinds.*

*Proof.* *Kinds.* In one form of a rule, the place of a repetition decides whether its iterations
have values. $P$ evaluates a merged rule as the rule only, and keeps its results under the key of
the rule only, so the first claim holds. Let a rule $f$ that is not merged contain a run site.
Either only one form of $f$ is reached, or the iterations of the site have values in neither form.
So all walks of the site, in $S$ and in $P$, are of one kind. Hence a record that a walk with values
makes and one without takes exists only at the sites of merged rules.

*Frames and elements.* Each frame and element of $P$ is one of $\mathcal R$, since the calls and
walks of $P$ have the outcomes of $\mathcal R$. By induction on what contains it in $\mathcal R$:
the start is a frame of $S$. Let $S$ evaluate the frame or element around it. Then $S$ makes the
call or begins the walk by Lemma 2. A call is evaluated, or answered by an entry that an evaluation
of the same key in $S$ stored. A walk arrives at the position of the element, unless it takes a
record before it, and at the position it evaluates the element or takes a record. A record was made
by an earlier walk of the same site from the same position with the same values of the key, which
evaluated the element there or took an earlier record. The earliest walk of $S$ that has the element
in its rest evaluated it.

It remains that $S$ evaluates it in the form that the key names. If the frame or element around is
one of a rule that is not merged, then $S$ and $P$ evaluate it in the same form, so they call the
same forms, and by the first part its walks are of the kind of those that made their records. If it
is one of a merged rule, $S$ may evaluate it in the other form. Every rule that it calls is merged
too, or only one of its forms is reached and both parses evaluate that one. In the keys of merged
rules and their elements the form does not count. $\square$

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
each site has one set of records, and by Lemma 3 these all come from walks of one kind, so every one
serves every later walk. An element of a site does not reach the site again at the same position,
since that would be a left-recursion cycle. So a walk that begins inside an iteration at $u$ visits
only positions after $u$, and it ends before the outer walk goes on. So when a walk arrives at $v$
and an earlier walk evaluated the element there, that walk has ended and recorded $v$. This gives
the first claim.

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

*Let no rule be on a left-recursion cycle, and let $m \ge 1$ walks of one kind begin at $w$; at a
site of a merged rule both kinds count as one. (a) Under (R1), (R5), (R8) and (R9), $P$ counts at
most $\ell(w) + (m - 1)\,a(w)$ units for them. (b) $S$ counts at least that.*

*Proof of (a).* The site is hot. By (R1) and (R8) all these walks look in the same set of records.
Without a resumed run, the first walk advances over $\ell(w)$ and records $w$, and every later one
ends or takes this record after 16 characters. A record without elements belongs to a walk that fell
short of the minimum, and a later walk from $w$ matches the same characters and falls short too, so
it takes it.

Let a repetition resume a run at $w$, and let $w'$ be the first position after the reused
iterations.

- (i) *The first repetition from $w$.* It begins a walk at $w'$, which advances over at most
  $\ell(w') \le \ell(w)$ units, also where the record of $w'$ has no elements and the walk needs
  them and goes on.
- (ii) *A later one, when the first matched its minimum.* If the repetition has at least 16
  iterations, its run was recorded in $P$, and the later one resumes it whole and counts nothing.
  Otherwise it advances over at most $\ell(w) = a(w)$ units.
- (iii) *A later one, when the first fell short of its minimum.* No run was recorded, and an edit
  lets a parse resume a record of an earlier one once only. With fewer than 16 iterations the later
  one advances over at most $\ell(w) = a(w)$ units. With more, by (R9) the first one recorded $w$.
  The later one falls short too, so it needs no elements and takes this record after 16 characters.

So the first repetition counts at most $\ell(w)$ and every later one at most $a(w)$.

*Proof of (b).* A take in $S$ needs a record of a walk from $w$, and $S$ records walks with values
and walks without them apart. So the first of these walks takes none and advances over $\ell(w)$,
and every other one advances over at least $a(w)$. $\square$

## Theorem 1 (Without Left Recursion)

*Let no rule that $t$ reaches be on a left-recursion cycle. Under (R1), (R5) and (R7) to (R9),
$U_P \le U_S$.*

*Proof.* Let $F$ be the set of the frames and elements of $S$. By Lemma 3 those of $P$ are in $F$.
$P$ evaluates each at most once: a frame of a memoized rule by Lemma 1, a long evaluation of a
threshold rule by (R7), since its entry is found by the values of the key, in both cases with one
key for the two forms of a merged rule by (R8), and an element by Lemma 4 (a). By Lemma 2 the own
units of $P$ are at most $\sum_{x \in F} X(x)$. By Lemma 4 its takes count at most $T^*$. By Lemmas
2 and 5 its scan sites count at most $\sum_w (\ell(w) + (m^*(w) - 1)\,a(w))$, with $m^*(w)$ the
walks from $w$ among the starts of the first evaluations in $S$. $S$ counts $\sum_{x \in F} X(x)$
for the own steps of the first evaluations, the same sum for the walks of scan sites that they
begin, and $T^*$ for the rest, by Lemma 4 (b). $\square$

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

This is a condition on the parse. A grammar meets it if no lookahead in a rule of a cycle calls a
rule of the cycle at its own start position, directly or through other rules. With (L), the steps
that $c$ makes outside the independent evaluations inside it are a function of its extended key,
since a step can differ only after a call is answered with a different growing result.

*Assume (L). Under (R1) to (R5) and (R7) to (R9), with (R3) and (R4) for $S$ too, $U_P \le U_S$.*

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
answers $c$: an entry answers a call in a growth only if the evaluation that stored it calls no
leader that grows there, and $c$ calls one. If a kept result answers it, that result was kept by
(R3) under the same sequence, which contains the growth of $\iota$ with its key. So it was made
inside an evaluation of that key. The growths open at its start are those at $\iota$, so it took the
same steps and is independent too, and the result read equal growing results. So $S$ evaluated the
extended key of $c$ there. For a step the argument is the same.

The element of a site calls no rule of a cycle ([Run Sites](../runtime/parsing.md#run-sites),
[Skip Runs](../runtime/parsing.md#skip-runs)), and scan sites call no rule. So Lemmas 4 and 5 hold
with these frames, and the sum of Theorem 1 gives the claim. $\square$

**What (R8) and (R9) change here.** (R8) leaves the growths alone. A rule of a cycle has one form,
so $P$ and $S$ evaluate the same body for it, and an extended key names no twin. A merged rule is on
no cycle, so its calls are independent, and Lemmas 1 to 3 treat them as in Theorem 1, also where a
rule of a cycle makes the call or a merged rule calls a leader. (R9) concerns scan sites, whose
rules call no rule and so are on no cycle. Neither rule bears on (L).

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
those that do not meet the condition on lookaheads above, as `!(l "!")` in a rule that `l` calls,
inside a rule that is transient or whose first evaluation $S$ does not keep. No grammar of this kind
is known on which $P$ counts more.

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

## Without One of the Rules

The grammars below are traced by hand. Where the text gives a measurement, the three backends of the
engine, generated Go and generated TypeScript counted the same units in it; the others are not
measured. `T` is one string literal of $W$ characters, and a text of segments has 100 equal ones. In
the *second round* the text begins with `B` in each segment; it is parsed, each `B` is replaced by
`A` in an edit of its own, it is parsed, each `A` is replaced by `B`, and it is parsed again. That
last parse is $P$. An entry that the parse in between found lags by 100 edits and answers. One that
no call reached there lags by 200, more than the 128 of the rule on lag
([Reuse](../runtime/documents.md#reuse)), and is absent.

### Without (R1): Twice

*Let no rule that $t$ reaches be on a left-recursion cycle, and let $S$ and $P$ walk no site. Under
(R7) and without (R1), $U_P \le 2\,U_S$.*

*Proof.* Lemmas 2 and 3 use (R1) nowhere, and without sites (R8) only says which of two keys a call
has, so let every twin have a key of its own in both parses. An entry fails to answer a call of its
key only where it was made inside a lookahead and the call is outside. The evaluation of that call
stores an entry that answers every later one. So $P$ evaluates a key at most twice, and
$U_P \le \sum 2 X(x)$ over the keys that it evaluates, which is at most $2\,U_S$. $\square$

The factor 2 is approached on segments `B.T;` in the second round:

```text
@start
rule main = s* $$
rule s = "A" "." o ";" / "B" "." (o "!" / &x:k k ";")
rule o = k
rule k = T e
rule e = "q"?
```

The entry of `o` answers and that of `k` is absent. $S$ evaluates `k` once in a segment, within `o`,
and $P$ twice, inside the lookahead and after it. The capture `x` makes the lookahead call `k`
itself. A plain `&k` calls the twin of `k`, whose key is its own, so $S$ evaluates it there too and
$P$ does not count more. *Measured* without (R1): 20,902 units for $P$ against 11,104 for $S$ at
$W = 100$ and 200,902 against 102,904 at $W = 1000$, which is 200 and 102 more for each character
of `T`. With (R1) $P$ counts 100,802 at $W = 1000$. With sites the proof stops at Lemma 4 (a), since
the walks inside and outside lookaheads keep records apart; no bound is shown.

### Without (R2): One More for Each Leader

*Let a rule be on a cycle with $m$ pairs of a leader and a binding level. With the entries that
[Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules) describes, which record the
growths open at their call, $P$ evaluates one of its keys by independent calls at most $m + 1$ times
under (R1), and at most $m + 2$ times without it.*

*Proof.* A lookup that finds an entry of the key and does not take it has a growth in its context
that the entry does not record, or is outside a lookahead while the entry was made inside one. The
entry that the store then keeps records the growths of both and answers in both states if one of
them does. So the number of growths that the entry records, plus 1 if it was made outside a
lookahead, grows with each evaluation after the first. The number is between 0 and $m$, and the
second term is always 1 under (R1). $\square$

$S$ can evaluate the key once where $P$ needs all of them, when its first call lies in all $m$
growths. The [example of nested growths](documents.md#example-nested-growths) has $m = 2$ and gives
a ratio near 3, $300/101$ for its 100 segments, and near 4, $400/101$, without (R1). *Measured* at
$W = 1000$: 303,002 units against 103,502, and 403,002 without (R1). By the same argument a cycle
with more leaders gives more, so no constant bounds the ratio.

### Without (R3): Order of the Growths

Let both parses keep results under the set of the open growths. Take segments `B.T;` in the second
round:

```text
@start
rule main = s* $$
rule s = "A" "." (o "!" / T ";") / "B" "." (o "!" / g "!" / h "!" / T ";")
rule o = g "1" / h "2"
rule g = x "3"
rule h = x "4"
rule x = g "5" / h "6" / T / o "7"
```

The leaders are `o`, `g` and `h`, and every growth fails at its first step. The entry of `o`
answers, those of `g` and `h` are absent. These are the scans of `T` in one segment, by the growths
open where `x` scans it:

| Growths open at `x` | $S$ | $P$ |
|:--|:--|:--|
| `o`, `g` | 1 | hidden by the entry of `o` |
| `o`, `g`, `h` | 1 | hidden |
| `o`, `h` | 1 | hidden |
| `o`, `h`, `g` | 0, the result kept for the same set | hidden |
| `g`, and `g`, `h` | 0, the entry of `g` | 2 |
| `h`, and `h`, `g` | 0, the entry of `h` | 2 |
| `T ";"` in `s` | 1 | 1 |
| Sum | 4 | 5 |

So the ratio tends to $5/4$. The failing step is that $S$ evaluates every extended key. Under (R3)
$S$ scans `T` once more, for `o`, `h`, `g`. No largest ratio is known.

### Without (R4): No Example Known

Let a Document parse take two equal growing results with different examined ranges as different. The
proof of Theorem 2 then fails, since $P$ can evaluate a frame once for each range. That the theorem
needs (R4) is not shown: no grammar is known on which $P$ then counts more by a factor. The grammar
below, on `T;` followed by $n$ letters `a`, shows the evaluations and refutes nothing:

```text
@start
rule main = l $$
rule l = &m l "a" / &m T ";"
rule m = m "c" / !(l "!") d
rule d = m "d" / T ";"
```

Each step of `l` tests `!(l "!")` one position further on, so `m` has an equal result in each step
and another range, and $P$ evaluates `d` on the new result and scans `T` again. But $S$ scans `T`
about once in each step too. *Measured* at $n = W = 400$: 167,634 units for a first Document parse
that compares the ranges, against 166,030 from scratch. The specification compares by value, but
finds two results different after 64 pairs of composites. For results that need more, the same step
of the proof fails. Whether $P$ can count more there is open.

### Without (R5): No Record Where $P$ Needs One

Lemma 4 (a) needs that $P$ evaluates an element once. With sites that are cold at first, or with
lookups only after the minimum of a walk, the walks that heat a site or that record its positions
can lie in calls that $P$ answers from entries, and then $P$ evaluates elements that $S$ takes.
Lemma 4 (a) and (1) also need the exact form of a take: if a take counted $K$ where the rest counts
less, $P$ would count more by taking a record where $S$ evaluates.

### Without (R6)

The theorems leave out these entries. If a store of a transient rule counted the errors that it
takes, $P$ would count entries at calls where $S$ stores nothing.

### Without (R7): No Bound

Let a call of a threshold rule count its key once its start is marked by a long evaluation of
another rule. The marks depend on the order of the calls. Schematically, with `v` a long string and
`w` a short one:

```text
rule main = h:[a-z]+ ";" {v := text($h)} {w := "k"} (r "!" / &((&u .)*) q ".")
rule r = q
rule q = (t .)*
rule t = "c"* {v != ""}
rule u = [x]* {w == "k"}
```

On $n$ letters `x`, the evaluations of `t` are short and those of `u` long at nearly every start.
$S$ evaluates `q` within `r`, before `u` marks a start, so its calls of `t` count no key. If the
entry of `r` answers and that of `q` is absent, $P$ evaluates `u` first, and each call of `t` then
counts the length of `v`: about $n \lvert v \rvert$ units more, against a constant times
$n + \lvert v \rvert$ in all.

### Without (R8): Records With Values

Without it the records of run sites are an exception. A walk without values takes a record that a
walk with values made, and a walk with values takes none that a walk without them made. So $S$ can
answer the first kind from the second, and never evaluate the twins that the element calls, while
$P$ meets the two kinds in the other order. Take segments of `B.`, $n$ times `T`, and `;`, in the
second round:

```text
@start
rule main = s* $$
rule s = "A" "." o ";" / "B" "." (o "!" / v / e e r) ";"
rule o = r "!" / e r "!" / e e r
rule v = e e r "?" => 1
rule r = e*
rule e = T c
rule c = "q"?
```

The rule `v` has an action that reads no capture, so it calls the twins of `e` and `r`. The entry of
`o` answers in $P$, and those of `r` and `e` are absent. In a segment after the site `e*` of `r` is
hot:

| Walk of `e*`, or call of `e` | $S$ | $P$ |
|:--|:--|:--|
| in `r`, from the first `T` | evaluates `e` $n$ times, marks the positions | hidden by the entry of `o` |
| in `e r`, from the second | records, `e` answered | hidden |
| in `e e r`, from the third | takes the record | hidden |
| in `v`, the twins of `e` before the walk | evaluated 2 times | evaluated 2 times |
| in `v`, from the third, without values | takes the record with values | evaluates the twin of `e` $n - 2$ times |
| in `e e r` of `s`, with values | answered | evaluates `e` $n$ times |

So $S$ scans `T` $n + 2$ times and $P$ $2n$ times. With $n = 17$ the walk in `v` has 15 iterations,
too few for a run record of the Document, and these are 34 scans against 19. In the first segment,
where the site is still cold, $S$ scans `T` more often. *Measured* without (R8) for the 100
segments: 1,367,802 units against 780,280 at $W = 400$, a ratio of 1.75. From $W = 100$ to $W = 400$
the units grow by 3400 and 1932 for each character of `T`, so the ratio tends to $3400/1932$. The
step that fails is in Lemma 3: the walk of $S$ that made the record evaluated the rules and not
their twins. Here `r` is mixed, and `r`, `e` and `c` are merged.

**Text captures.** (R8) includes their calls, since otherwise a key of a merged rule would have an
entry of the twin, from the text capture, and one of the rule. Let the entry of the twin answer the
other calls whose value is not used. A call that uses the value still evaluates the rule, and $S$
need not make one there. On segments `T#;`:

```text
@start
rule main = s* $$
rule s = (u / v / w / g "$") ";"
rule u = x:t "!" => text($x)
rule v = t "?" => 1
rule w = g "#" => 1
rule g = t e*
rule t = (T [0-9]*) #atomic
rule e = "ab" c
rule c = "q"?
```

The rule `g` is mixed, and `g`, `t`, `e` and `c` are merged. The text capture in `u` scans `T` in
the twin of `t`, and `v` takes that entry. In `w`, $P$ evaluates `g` in place of its twin, and `g`
calls `t` for its value: $P$ scans `T` a second time. Without (R8) `w` evaluates the twin of `g`,
whose call of `t` the entry answers. A parse from scratch that keeps the entries of threshold rules
scans `T` once too. With (R8) for the text capture as well, its evaluation leaves the entry of `t`,
which answers both later calls. The text of the capture is that of the match in either form.

Without (R8) the theorems still hold if no rule is mixed, since then no rule is merged. No upper
bound is shown for the other grammars.

### Without (R9): A Walk That Falls Short

A repetition that resumes a run begins its walk after the resumed iterations and records that
position. If it falls short of its minimum, it leaves no run record either, and nothing is known at
its start.

```text
var v string
@start
rule main = (item ";")* $$
rule item = {v := "a"} f "!" / {v := "b"} f "!" / [xy]*
rule f = [xy] #repeat(1000,) {v != ""}
```

The text is 20 letters `x`, `;`, 1000 letters `x` and `;`. The first item makes the site of `f` hot
in $S$. After a parse, an edit replaces the last 980 `x` of the second item by 979 letters `y`.
These are the characters that the walks in the second item advance over:

| | first `f` | second `f` | `[xy]*` | Sum |
|:--|--:|--:|--:|--:|
| $P$ | 979, after 20 resumed | 999 | 979 | 2957 |
| $S$ | 999 | 16 | 999 | 2014 |

The whole text has the first item besides, whose result $P$ reuses, and other units. *Measured*
without (R9): 2965 units for $P$ against 2086 for $S$.

With (R9) the second `f` counts 16 in $P$ too, and the sum is 1974. A site whose minimum is at most
16 needs no such record: a walk that falls short of it has fewer than 16 iterations.
