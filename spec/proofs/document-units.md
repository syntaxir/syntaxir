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
$U_S$ are the units of $P$ and $S$, without two kinds of events: the entries of recovered errors that
a store takes, which [Recovered Errors](#recovered-errors) discusses, and the comparisons of the
strings of a key that a lookup makes.

All three parses give the same outcome to each call and to each walk of a repetition, by the
[Documents](documents.md#theorem-document-parses-equal-fresh-parses),
[Memoization](memoization.md#theorem-memoization-never-changes-the-result),
[Run Sites](run-sites.md) and [Skip Runs](skip-runs.md) proofs. The lookahead state changes no step of
an evaluation, only what it records ((A1) of the [Memoization](memoization.md#assumptions) proof).
The **key** of a call is its rule, position, binding level and the values of the variables that the
rule reads. A rule and its value-free twin make the same steps with the same units, except that the
twin calls twins ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)); in a key they
count as one rule here.

A call is **independent** if its full evaluation reads no result of a growth that was open when the
call began. A call of a rule on no left-recursion cycle is independent, and so is a call at a position
where no rule of its cycle grows. Two evaluations of one key take the same steps until one of them
reads the result of a growth open at its start, so if one of them is independent, both are.

A rule is **transient** if an ordinary parse does not memoize it. A **site** is a run site, a
skip-run site or a scan site.

### The Rules

- **(R1) Lookaheads.** A Document parse evaluates every call of a rule inside a lookahead or a
  `skip` as a call outside them, and memoizes every rule, so an entry answers in both states.
- **(R2) Called leaders.** An entry records the set of the pairs of a leader of the rule's cycle and a
  binding level that its evaluation, made without reuse, calls at its start position. It answers a
  call unless one of these pairs grows there now.
- **(R3) Nesting.** Every result kept while leaders grow at a position, a step of a growth and an
  outcome of a lookahead included, is kept under the sequence of the growths open at that position,
  from the first inwards, each with its leader, its binding level and the values of its variables, and
  answers only under that sequence. A step of a growth is kept under the sequence that includes this
  growth.
- **(R4) Values.** Growing results are compared by value and not by examined range, and every
  two equal ones are found equal.
- **(R5) Records.** In a Document parse every site is hot from the start, and every walk looks up and
  records from its first iteration, below its minimum too. A take of a record of a run site or a skip
  run counts $\min(\max(1, K), B)$, with $K$ the units of the site's key and $B$ the bound of the
  record. A take at a scan site and a resumed iteration count nothing.
- **(R6) Stores.** A store that the parse from scratch would not make at that call takes its recovered
  errors at no unit.
- **(R7) Threshold entries.** The entries of threshold rules are found by the values of all variables
  of the key, and the key counts no unit in a Document parse.
- **(R8) One kind of evaluation.** A Document parse evaluates a call of a twin as a call of its rule,
  and a walk without values as one with values.

## Lemma 1 (Evaluations of an Independent Call)

*Under (R1) and (R2), $P$ evaluates each key at most once by an independent call.*

*Proof.* No edit is made during $P$, so an entry that $P$ stored, or that a lookup of $P$ found, does
not begin to lag and stays. Let an independent call of the key be evaluated, and let a later
independent call have the same key. The first left an entry, which by (R1) answers in either lookahead
state. If it does not answer, by (R2) a pair that the full evaluation calls at the start position
grows there now. The later evaluation takes the same steps as the first until it reads the result of
a growth open at its start, so it either reads one earlier or calls that pair and reads its result.
Either way it is not independent. $\square$

A run that $P$ resumed inside the first evaluation can hide a call of a leader, so an implementation
that collects the set from the calls it makes can record fewer pairs than (R2) asks for. This is
harmless. A run is recorded only if no call in it read the result of a growth, so the hidden call of a
leader $\ell$ ran its body without reading $\ell$. Every evaluation of that key then does the same, and
no call within it can reach $\ell$ at that position. So no call that would need $\ell$ in its set is
made while $\ell$ grows there.

## Lemma 2 (Own Units)

A **frame** is the start of the parse, an evaluation of the body of a memoized rule by an
independent call, or a long evaluation of a threshold rule. An **element** is an evaluation of the
element of a run site or a skip run at a position, for given values of the site's key. The
**own steps** of a frame or an element are the steps that it makes outside the frames and elements inside it. The
evaluations of transient rules and the short evaluations of threshold rules belong to the own steps of
what contains them. Its **own units** are those of its own steps without the takes and without
the characters of the walks of scan sites. A call that starts a frame counts its unit and its
key in the own units around it. The **starts** of a frame or an element are the walks of sites that its
own steps begin.

*Let no rule be on a left-recursion cycle. For a frame or an element $x$ there are a number $X(x)$ and a
list of starts that depend only on its key, its position and $t$. Each evaluation of $x$ in $S$ has at
least these own units and exactly these starts, and each in $P$ has at most these own units and a part
of these starts.*

*Proof.* The evaluations of one key make the same steps and get the same results from their calls and
walks. $S$ memoizes no transient rule, so it performs all own steps, and it counts a suffix copy and
the key of a threshold rule besides, which $P$ does not. In $P$ an entry can answer a call of a
transient rule, whatever assignment bound its strings, and a run can supply iterations. Both leave out steps and add none.
$\square$

## Lemma 3 (The Parse From Scratch Makes Every Frame and Element)

*Let no rule be on a left-recursion cycle. Under (R8), $S$ evaluates every frame and every element
that $P$ evaluates.*

*Proof.* Each frame and element of $P$ is one of $\mathcal R$, since the calls and walks of $P$ have
the outcomes of $\mathcal R$. By induction on what contains it in $\mathcal R$: the start is a frame of
$S$. Let $S$ evaluate the frame or element around it. Then $S$ makes the call or begins the walk by
Lemma 2. A call is evaluated, or answered by an entry that an evaluation of the same key in $S$ stored. A
walk arrives at the position of the element, unless it takes a record before it, and at the position
it evaluates the element or takes a record. A record was made by an earlier walk of the same site
from the same position with the same values of the key, which evaluated the element there or took an
earlier record. The earliest walk of $S$ that has the element in its rest evaluated it.
That walk may be one with values where the walk of $P$ is one without, or the other way round. By
(R8) this makes no difference to $P$, and in a key a rule and its twin are one. $\square$

