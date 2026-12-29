# Run Sites

Arata Furukawa · Last revised 2026-12-28

This proof covers the records of [run sites](../runtime/parsing.md#run-sites).
A reused record gives what the rest of the walk would have given, in the
environment where the walk reuses it (Lemma 1). The walks of a site evaluate
its element a number of times linear in the input and the number of walks,
once the site keeps records (Lemma 2). A walk of a site that is not hot costs
its length, and those lengths add up to the input plus a constant per walk
(Lemma 3). The walks again from one start of a run site free of the
environment with no minimum, whose element costs a constant, take its record
after a constant number of them (Lemma 7). It also covers the stride records of
[scan sites](../runtime/parsing.md#scan-sites): they are exact (Lemma 4), and the
walks of a scan site test the characters of the input a number of times linear in
the input and the number of walks, in every order of their starts (Lemma 5). A rule
whose repetitions are all sites, one inside another or not, costs a constant from a
start after a constant number of evaluations there (Lemma 9).
It extends the [Skip Runs](skip-runs.md) proof, whose definitions
of outcomes, ranges, slots and walks it uses. It differs from that proof where a
run site differs from a skip-run site: the element calls rules, captures,
builds values, recovers errors, reads and binds variables, and the walks of a
site nest.

## Setting

Fix a parse, a run site $\sigma$ and a lookahead state $\lambda$. Let $n$ be
the length of the input. The element of $\sigma$ is $e$, and its minimum is
$c_{\min}$. By the conditions on run sites, $e$ contains no Operators Rule,
`#stream` or `#missing`, and no [`@error`](../language/attributes.md#error) or [`@diagnostic`](../language/attributes.md#diagnostic)
attribute. Every repetition without an
upper bound in $e$ or in a rule that $e$ calls, directly or indirectly,
`skip` expressions included, is a run site, a skip-run site or repeats a
single character. Every rule
that $e$ calls, directly or indirectly, is called without a level, is in no
left-recursion cycle, and contains no `#stream` or `#missing` and no
[`@error`](../language/attributes.md#error) or [`@diagnostic`](../language/attributes.md#diagnostic) attribute; such a rule may be an Operators Rule. No `#cut` in $e$
applies to $\sigma$. A parse with missing-token insertion keeps no records, so
assume that this parse inserts none.

**Iterations.** Let $E(r, \eta)$ be the evaluation of $e$ at position $r$ in
the environment $\eta$. It fails or matches up to some $r' \ge r$. It has a
farthest failure $f$ with expectations $X$, examines a range $[l, h]$, and
recovers a sequence of errors $R$. When it matches, it also leaves an
environment $\eta'$ and a value $v$, or no value when the iterations of
$\sigma$ build none. What $E(r, \eta)$ gives depends only on $r$, $\eta$,
$\lambda$ and the input:

- a capture of $e$ is visible to the iteration alone, so no iteration reads
  what an earlier one captured;
- no rule that $e$ calls is in a left-recursion cycle, so no growth in progress
  outside $e$ changes what a call inside it returns, and a call of such a rule
  at $r$ does not reach $\sigma$ again at $r$ before it consumes input;
- an Operators Rule that $e$ calls is called without a level, so it parses
  the operators of all its levels, and what it gives at a position depends
  only on the position, the environment, $\lambda$ and the input, as for any
  other rule;
- memoized results that $E(r, \eta)$ reads or stores change its cost, never
  what it gives ([Memoization](memoization.md)), and neither do the records
  of other sites, by Lemma 1 for them and by the
  [Skip Runs](skip-runs.md#lemma-1-exactness) proof;
- a value that $E(r, \eta)$ adds to the walk is final, since a node in a
  record is not changed by a later step
  ([Run Sites](../runtime/parsing.md#run-sites));
- a rule and its value-free twin match the same input in the same way
  ([Value-free twins](../bytecode/README.md#rule-table)), so an evaluation of
  $e$ in a walk of the twin gives what $E(r, \eta)$ gives apart from $v$:
  the same outcome, end, farthest failure and expectations, range,
  environment and errors.

**Environments.** The site is **free of the environment** when $e$ has no
predicate that reads or binds a variable, no inline action that reads one,
and calls no rule that reads one, directly or indirectly, in a predicate or
an action. (An inline action is a call of a hidden rule whose action is the
inline action, so the last condition covers it.) Then $E(r, \eta)$ gives the same for every $\eta$,
and when it matches, $\eta' = \eta$:

- a predicate or action of $e$ or of a rule that $e$ calls reads no variable,
  so its outcome and value do not depend on $\eta$;
- a call of a rule that reads no variable is memoized without the
  environment in its key ([Interaction With
  Memoization](../language/predicates.md#interaction-with-memoization)), so a
  result that it reuses was stored under any environment and is the same;
- $e$ binds no variable outside its calls, and a binding that a called rule
  makes is undone when that rule returns, so the environment after an
  iteration is the one before it.

For such a site, write $E(r)$ for $E(r, \eta)$. Every skip-run site is free of
the environment by its conditions.

For any other site, its **key** $V_\sigma$ is the set of the variables that
the predicates of $e$ read or bind and those that the rules that $e$ calls
read, directly or indirectly, in a predicate or an action, and
$B_\sigma \subseteq V_\sigma$ is the set of the variables that the predicates
of $e$ bind. Write $\eta|_V$ for the values that $\eta$ gives the variables
of $V_\sigma$. Then $E(r, \eta)$ gives the same for every two environments
with the same $\eta|_V$, and when it matches, $\eta'$ agrees with $\eta$
outside $B_\sigma$:

- a predicate of $e$ reads only variables of $V_\sigma$, and a predicate or
  action of a rule that $e$ calls only variables that the rule reads, which
  are in $V_\sigma$;
- a call of a rule is memoized with the values of the variables that the rule
  reads in its key ([Interaction With
  Memoization](../language/predicates.md#interaction-with-memoization)), so a
  result that it reuses was stored under the same values and is the same;
- a binding that a called rule makes is undone when that rule returns, so
  an iteration changes only the variables that the predicates of $e$ bind.

**The rest of a walk.** Define $\mathrm{Rest}(r, \eta)$, the end, end
environment, outcome, range, values and errors of the walk from $r$ on in
$\eta$, as in the Skip Runs proof:

- if $E(r, \eta)$ fails or matches up to $r$, then
  $\mathrm{Rest}(r, \eta)$ ends at $r$ in $\eta$, with the outcome and range
  of $E(r, \eta)$, no values, and the errors $R$ that the iteration recovered;
- if $E(r, \eta)$ matches up to $r' > r$ in $\eta'$ with value $v$, and
  $\mathrm{Rest}(r', \eta')$ ends at $\mathrm{end}'$ in $\eta''$ with outcome
  $o'$, range $\rho'$, values $V'$ and errors $R'$, then
  $\mathrm{Rest}(r, \eta)$ ends at $\mathrm{end}'$ in $\eta''$, with outcome
  $(f, X) \cdot o'$, range $[l, h] \sqcup \rho'$, values $v\,V'$ and errors
  $R\,R'$.

An iteration that fails recovers no error that survives, since its errors are
dropped with the failure. The recursion terminates because $r' > r$. For a
site free of the environment, $\mathrm{Rest}(r, \eta)$ does not depend on
$\eta$, by induction on $n - r$, and its end environment is $\eta$. Write
$\mathrm{Rest}(r)$ for it, without the end environment. For any other site,
by induction on $n - r$ in the same way, $\mathrm{Rest}(r, \eta)$ is the same
for every two environments with the same $\eta|_V$, apart from its end
environment, which agrees with $\eta$ outside $B_\sigma$ and gives the
variables of $B_\sigma$ values that depend only on $\eta|_V$: by the above,
$E(r, \eta)$ depends only on $\eta|_V$, and so does $\eta'|_V$, which agrees
with $\eta|_V$ outside $B_\sigma$ and takes the values that $E(r, \eta)$
binds on it. Call those values of the variables of $B_\sigma$ the **end
values** of $\mathrm{Rest}(r, \eta)$.

**Keys.** A record of a site that is not free of the environment is stored
under its position and the values $\eta|_V$ of its key in the environment
$\eta$ in which the walk visited that position, and holds, besides what a
record of a skip-run site holds, the end values of the rest of the walk. A
walk looks one up under its position and the values of the key in its
current environment, compared as the values of a memo key are: a record
under the same position and other values is neither found nor replaced, and
environments with equal values of the key find the same records, whatever
their other variables and whether or not they were built apart
([Run Sites](../runtime/parsing.md#run-sites)). A record of a site free of
the environment is stored and looked up under its position alone.

### Record Kinds

The records of a site are kept apart for each lookahead state, so
all the records that the walks of $(\sigma, \lambda)$ find were made by walks
of $(\sigma, \lambda)$. A rule and its value-free twin walk the same site, so
a record also notes whether the walk that made it built values. A walk that
builds values finds only a record that notes values, and treats a slot whose
record notes none as not recorded under its key; a walk that builds none
takes a record of either kind and ignores its values, which the rest of its
walk does not use. A key holds one record at a time, and a later store
under it replaces it, except that a record that notes no values never
replaces one that notes values: a walk without values that records such a
key, as in its first $c_{\min}$ iterations, leaves the record in place,
which holds everything it would store besides the values (Lemma 1). A walk
that builds values stores records that note values. So a key holds a record
without values only until a walk that builds values records it, and never
after.

## Lemma 1 (Exactness)

For a site that is not free of the environment, every record stored under
$(r, \eta|_V)$ equals $\mathrm{Rest}(r, \eta)$, end values included, which
is the same for every environment with the values $\eta|_V$ of the key
([Setting](#setting)). For a site free of the environment, every record
stored under $r$ equals $\mathrm{Rest}(r)$. A walk that reuses a record ends
where the walk that evaluated the iterations from there would end. Its
environment is then its own with the variables of $B_\sigma$ bound to the
record's end values, or its own for a site free of the environment. It leaves the enclosing result with
the same outcome and range, lists the same values after its own, recovers the
same errors after its own, and succeeds or fails as that walk would.

*Proof.* By induction on the order in which records are stored, as for
[Lemma 1](skip-runs.md#lemma-1-exactness) of the Skip Runs proof.

A recording walk visits $r_j < \dots < r_k$ while recording, in the
environments $\eta_j, \dots, \eta_k$ in which the iterations at those
positions begin. Each visit is an iteration that the parser isolates: its
expectations and examined range are set aside and then recorded into the
enclosing result. The walk notes the number of values that it has collected
and the errors that the iteration recovered. Each $\eta_{m+1}$ is the
environment that $E(r_m, \eta_m)$ left. The walk ends in one of two ways.

- At an iteration that fails or matches up to its own start. That is the last
  visit $r_k$. Its record ends at $r_k$ in $\eta_k$ with the outcome, range and
  errors of $E(r_k, \eta_k)$ and no values, which is
  $\mathrm{Rest}(r_k, \eta_k)$.
- At a position $r_{k+1}$ with a record found under its key, which notes
  values if the walk builds them ([Record Kinds](#record-kinds)). The record was
  stored earlier, under the values $\eta_{k+1}|_V$, so it is
  $\mathrm{Rest}(r_{k+1}, \eta_{k+1})$ by the induction hypothesis, end values
  included, with its values when the walk builds them. For a site free of the
  environment it is $\mathrm{Rest}(r_{k+1})$, which is the same.

The other records are stored from $r_k$ back to $r_j$. Each combines the
iteration at $r_m$ with the record just stored for $r_{m+1}$:

- the outcome and range by $\cdot$ and $\sqcup$;
- the end values of the record after it;
- the values as the suffix of the walk's list from the value of the iteration
  at $r_m$ on, whose tail is the list that the next record holds;
- the errors as those of the iteration followed by those of the next record.

That is the second case of the definition, so the record is
$\mathrm{Rest}(r_m, \eta_m)$: its end environment is that of the record
after it, which agrees with $\eta_{m+1}$, and so with $\eta_m$, outside
$B_\sigma$, and gives $B_\sigma$ the end values of that record. The walk
stores it under $(r_m, \eta_m|_V)$. For a site free of the environment, the
walk keeps no end values in the record, and the record is
$\mathrm{Rest}(r_m)$. This proves the first claim.

A walk looks up a slot only after it has matched $c_{\min}$ iterations, so the
walk that evaluates on from there succeeds, and so does the walk that reuses
the record. The evaluating walk records the outcome and range of each
iteration into the enclosing result in order, appends each value, and
recovers each error. By associativity, a reuse that does these at once leaves
the same result. A reuse in a site free of the environment keeps the walk's
environment, and a reuse in any other site binds the variables of
$B_\sigma$ to the end values of the record and keeps the others. By the
setting, that is the environment that evaluating the iterations would leave:
the end environment of $\mathrm{Rest}(r, \eta)$ agrees with $\eta$ outside
$B_\sigma$ and gives $B_\sigma$ its end values. $\square$

The walks of run sites nest. An iteration of $\sigma$ can call rules that walk
other sites, or $\sigma$ itself at a later position. Lemma 1 holds for each
site, because the records that an inner walk stores are stored before the
iteration around it ends, and the induction runs over the order of storing,
across all the walks of the parse. Whether a walk is plain or recording, and
whether the site is hot, decides only which positions get records. So neither
changes the result of a parse.

## Lemma 2 (Cost Once Hot)

A **class** of a visit of a walk to a position is the key under which the
walk looks up and stores the record of that position: for a site free of the
environment, all visits share one class; otherwise, the class is the values
of the key $V_\sigma$ in the environment of the visit, and two visits with
equal values share it. Let $P$ be the number of pairs of a position and a
class in which the walks of $(\sigma, \lambda)$ visit that position while
the site is hot. In a parse with $W$ walks of $(\sigma, \lambda)$ while the
site is hot, the element is evaluated in those walks at most $n + 1$ times at
positions whose slot is fresh, at most $2P$ times at positions whose slot is
not yet recorded under the class of the visit for the kind of the walk
([Record Kinds](#record-kinds)), or $P$ when the walks of
$(\sigma, \lambda)$ are of one kind, plus $W (c_{\min} + 1)$ times. The
walks look up at most $2P + W (c_{\min} + 1)$ slots and store at most as
many records as they evaluate iterations while recording.

*Proof.* The marks of visited positions are one bit for each position, for
every class. A mark moves a slot from fresh to visited for all classes at
once. A record moves the slot of its key to recorded. Sort the evaluations as
in [Lemma 2](skip-runs.md#lemma-2-cost) of the Skip Runs proof.

1. *A plain walk at a fresh slot.* Each position is marked at most once, so
   there are at most $n + 1$ such evaluations at positions that the walk
   marks, plus at most one per walk at the position that it does not mark.
2. *A recording walk at a slot not recorded under the class of its visit.* The
   walk stores a record under the class of each visit for every position it
   visited while recording, once it ends. While it runs, an inner walk of
   $\sigma$ can begin, but only inside an iteration at $r_m$ and at a position
   after $r_m$. A walk at $r_m$ itself
   would be a call that reaches $\sigma$ again at $r_m$ before it consumes
   input, which the conditions exclude. The inner walk ends, and stores its
   records, before the iteration at $r_m$ ends. The outer walk visits its later
   positions only after that, so where it visits a position of the inner walk
   in the class of the inner walk's visit there, it finds the inner walk's
   record. So each pair of a position and a class is evaluated this way at most
   once before it is recorded for each kind of walk, since a record that
   notes values serves both kinds and no later store takes it back to one
   without ([Record Kinds](#record-kinds)): at most $2P$ evaluations, and at
   most $P$ when the walks of $(\sigma, \lambda)$ are of one kind.
3. *A recording walk at a recorded slot.* This happens only within the first
   $c_{\min}$ iterations of the walk: at most $W c_{\min}$ evaluations.

A walk that a limit or a cancellation stops stores nothing, and no evaluation
follows it. Lookups precede evaluations of cases 2 and 3 or end a walk.
$\square$

For a site free of the environment there is one class, so $P \le n + 1$ and
the walks of $(\sigma, \lambda)$ evaluate the element at most
$3(n + 1) + W(c_{\min} + 1)$ times while hot, and at most
$2(n + 1) + W(c_{\min} + 1)$ when they are of one kind. For a site that is
not free of the environment, let $K_\sigma$ be the largest number of distinct
combinations of the values of the variables of its key among the visits
that its walks make to one position. Then $P \le K_\sigma (n + 1)$, and the
walks evaluate the element at most
$(2 K_\sigma + 1)(n + 1) + W(c_{\min} + 1)$ times while hot. $K_\sigma$ is
at most the product of the sizes of the value sets of the variables of the
key when each has finitely many values. Otherwise nothing bounds it by the
input: a binding of a new value before each walk makes a new combination at
every position that the walks visit.

## Lemma 3 (Cost Before Hot)

In a parse with $W$ walks of $(\sigma, \lambda)$ before the site turns hot,
those walks evaluate the element at most
$2(n + 1) + (c_{\mathrm{hot}} + 1) W$ times.

Here $c_{\mathrm{hot}}$ is the minimum length of
[Run Sites](../runtime/parsing.md#run-sites), a constant.

*Proof.* A walk from $s$ that ends at $t$ evaluates the element at most
$t - s + 1$ times: each iteration that matches consumes input, and the last
one fails or consumes none. The site tells its state of a walk only when
$t - s \ge c_{\mathrm{hot}}$, and keeps the furthest end $F$ of those
walks ([Run Sites](../runtime/parsing.md#run-sites)). Sort the walks that do
not turn the site hot.

- A walk with $t - s < c_{\mathrm{hot}}$ evaluates the element at most
  $c_{\mathrm{hot}}$ times.
- A walk with $t - s \ge c_{\mathrm{hot}}$ walks less than
  $c_{\mathrm{hot}}$ of the input below $F$, since otherwise it would turn
  the site hot. Above $F$ it walks the input from $\max(s, F)$ to $t$ and moves
  $F$ to $t$. These ranges above $F$ are disjoint across the walks, so they
  add up to at most $n$.

The walk that turns the site hot evaluates the element at most $n + 1$ times,
and it is the last walk before the site is hot. Later walks fall under
Lemma 2. $\square$

So the walks of a site cost, before and after it turns hot, at most a constant
times $K_\sigma (n + 1) + W$ evaluations of the element, with $K_\sigma = 1$
when it is free of the environment.

## Values

Lemma 2 counts evaluations of the element, not the cost of the list of values
that a walk returns. A walk of a site whose iterations build values places its
own values before the recorded suffix that it reaches. When that suffix
starts at the front of its buffer, the walk writes them in place. Otherwise it
copies the suffix. Walks that reach a record in the middle of another walk's
buffer, as walks from positions of different parity do in
`rule main = (r "!" / [ab])* $$; rule r = ("ab" / "b")*` on `ab` repeated
$n$ times, each copy a suffix of length $\Theta(n)$, so the copies cost
$\Theta(n^2)$. The bounds above hold for sites whose walks build no value. A
site whose walks build values is bounded only by the copies of its lists.

## Scope

The lemmas cover the engine's three backends, which keep records for run
sites, in every kind of parse they run, and the generated parsers:

- **Loaded programs.** A [compiled grammar](../runtime/compiled-grammars.md)
  marks in the [instruction](../bytecode/README.md) of each site whether it
  is free of the environment, and lists the variables of the key of every
  other site, and those that it binds, in its
  [run key table](../bytecode/README.md#run-key-table). A program loaded from
  one keys the records of a site by the values of the variables that its
  entry lists unless its instruction marks it free, and binds those that the
  entry lists as bound when it reuses a record, so it keeps the keys of the
  program it was compiled from.
- **Streams.** A [stream](../runtime/streaming.md) drops the records of the
  positions before the input it commits. A dropped record is never looked up
  again, since no walk returns before a commit, so Lemma 1 holds of the
  records that remain, and Lemmas 2 and 3 count fewer evaluations.
- **Documents.** The records of a parse last for that parse: a parse of an
  [incremental document](../runtime/documents.md) starts without them. A
  repetition that the document resumes is not walked as a run site in that
  parse, and runs as an ordinary repetition, which the lemmas do not need.
  Every other site walks as in a fresh parse.

- **Generated parsers.** Parsers generated as Go or TypeScript source keep
  the records of run sites as the engine does, with the same threshold, keys
  and records, in a batch parse, a typed parse (Go), a stream (Go), whose
  records are dropped as above, and a Document, which resumes repetitions as
  the engine's Document does: a walk that resumes its run is no walk of the
  run site, and every other walk walks as in a fresh parse. The lemmas hold of them
  as of the engine: they rest on what a walk records and reuses, which the
  generated runtimes do as the engine's walk operations do.

## Scan Sites

This section covers the records of [scan sites](../runtime/parsing.md#scan-sites). Lemma 4 is the
exactness of a reused record. Lemma 5 bounds the tests that the walks of a site make together, in
every order of their starts, and what the records add to each walk. Lemma 6 bounds the walks again
from one start. Lemma 7 bounds those of a run site, and Lemma 8 what evaluating a scan-only rule,
whose sites are of either kind, again at one position costs. Lemma 10, whose proof uses Lemma 4
alone, covers the sequence of elements that the lists of a run share, and bounds what moving it
costs.

**Setting.** A scan site $\sigma$ repeats a character class $C$ (or any character) without an upper
bound, with minimum $c_{\min}$, in a rule that calls no rule; it is neither a site of a skip run nor
a `#stream` repetition. The iteration of $\sigma$ is the test of $C$ and nothing else: it calls no
rule, binds and reads no variable, and has no predicate, lookahead, capture or action inside it,
whatever the rule has around $\sigma$. So an iteration reads the one character at its position and
nothing else, and no state of the parse outside the input and the position changes what it gives.
What the rule does around $\sigma$ (a capture or label of it, an action that reads its list, a
predicate, a lookahead, an attribute) runs after the walk or before it and sees only what the walk
gives, so it is evaluated as without records once the walk gives the same. A parse with
missing-token insertion keeps no records, so assume it inserts none. A repetition that a
[document](../runtime/documents.md) resumes neither looks up nor makes records, so it is no walk of
$\sigma$ below. If it moves the furthest end of a hot state or turns the state hot, other walks only
find the site hot sooner, which the proofs below allow.

Positions are in the unit of the input (code points, or bytes when the unit is bytes), and $n$ is
the length of the input in that unit. A character takes one or more units. The input is decoded in
one way into characters, an invalid byte being one character of one unit, and a **boundary** is a
position between two characters, or the start or the end of the input. Every walk starts at a
boundary, since the parse reaches no other position, so the walks through one part of the input read
the same characters there.

For a boundary $r$ let $\mathrm{end}(r)$ be the least boundary $q \ge r$ at which the input holds no
character of $C$ (the end of the input counts as such a position). The walk of $\sigma$ from $r$
matches the characters between $r$ and $q = \mathrm{end}(r)$, and nothing else. Define
$\mathrm{Rest}(r)$ as the tuple of

- the end $q = \mathrm{end}(r)$, a position,
- the number $k(r)$ of characters matched (the iterations that succeed), which equals $q - r$ only
  when every character takes one unit,
- the examined end: the furthest position that an iteration from $r$ on examines. It is just after
  the character at $q$ (or at the end of the input), since the iteration that fails at $q$ looks at
  that character and no later one, or further when an earlier iteration read an invalid byte of a
  bytes-unit input together with the bytes that follow it. It is a function of $r$ and the input,
  which the iteration at $q$ alone does not give, and it can be less for a later $r$ of the same run,
- the elements: one value for each of the $k(r)$ characters, which depends on the character and its
  position alone,
- the failure of the iteration at $q$: the expectation of $C$ at $q$.

$\mathrm{Rest}(r)$ is a function of $r$ and the input alone.

**Crossings.** $T = 16$ is a number of characters and $S = 16$ a number of position units. Let a walk
of $\sigma$ from $s$ match at least $T$ characters. Its **first crossing** $f(s)$ is the boundary
after its $T$-th character. Its other crossings are its **stride crossings**: the boundaries $c$
with $f(s) < c \le \mathrm{end}(s)$ such that a multiple of $S$ lies in $(b, c]$, where $b$ is the
boundary before $c$. A walk that matches fewer than $T$ characters has no crossing. Three facts
follow.

- **(X1)** The crossings of a walk are a function of its start and the input, so two walks from one
  start have the same ones.
- **(X2)** Let two walks start at $s < s'$ in one run of the class, so that
  $\mathrm{end}(s) = \mathrm{end}(s')$, and let both match at least $T$ characters. Then
  $f(s) < f(s')$, and the crossings of the two after $f(s')$ are the same. For a boundary
  $c > f(s')$ lies after both first crossings, and whether it is a stride crossing depends on $c$,
  the boundary before it and $S$. The first crossing $f(s')$ itself is a crossing of the walk from
  $s$ only if a multiple of $S$ lies in $(b, f(s')]$ for the boundary $b$ before it.
- **(X3)** A walk matches at most $S$ characters from one of its crossings to the next, or from its
  last one to its end. Let $c$ be the crossing and $mS$ the least multiple of $S$ above $c$. The next
  crossing is the first boundary at or past $mS$, so every character between the two starts at a
  position in $[c, mS)$, which has at most $S$ positions, and no two characters start at one position.
  If the run ends before that boundary, the same count holds for the characters up to its end.

**Walks.** A walk of $\sigma$ tests its first $T$ characters as an ordinary repetition, and ends as
one if a test fails there. When it has matched $T$ characters:

- If the site is not hot, the walk goes on as an ordinary repetition. When it ends, it is **noted**:
  the site turns hot if at least $T$ position units of the walk lie below the furthest end $F$ of the
  walks noted before, and otherwise $F$ becomes the larger of $F$ and the end of the walk.
- If the site is hot, the walk looks up the record of its first crossing and then of each stride
  crossing that it reaches. If there is none, the walk **misses** the crossing and goes on. If there
  is one, the walk **takes** it: it moves to the recorded end, adds the recorded number of characters
  to its own, examines the input up to the recorded examined end, and makes one more test, at the
  recorded end; it looks nothing up after that. When the walk ends, it stores a record for each
  crossing that it missed, except those below the base that a stream or a parse from a reader has
  committed. A walk that commits as it goes drops the crossings that it noted below the base when it
  notes the next one, and keeps the end of the input that it examined before them.

The record of a crossing holds an end, a number of characters, an examined end and, where the
walk builds values, its elements, as the last ones of a sequence that records share (Lemma 10). It
holds no expectation. The ends and the numbers of characters are separate fields, so nothing below
derives one from the other. Whether a walk ends with fewer characters than $c_{\min}$ is decided
after this, from its number of characters, and the walk notes or stores in either case.

**Tables.** The site has one table of records for the walks that build values and one for those that
do not. Each serves the walks inside lookaheads and those outside them. A lookahead only silences the
expectations that a failed iteration reports, the walk puts none of them into a record, and
$\mathrm{Rest}(r)$ does not depend on them, so walks inside and outside a lookahead make equal
records. Whether the site is hot, with its furthest end, is kept apart for the walks inside and
outside lookaheads, and is one state for the walks that build values and those that do not. So a site
has two **hot states**, each of which only turns on, and the walks of one **mode**, one of the four
pairs of whether a walk is inside a lookahead and whether it builds a value, use one hot state and one
table.

**Base.** A stream and a parse from a reader drop the records of the crossings below their base. No
walk that starts later starts below it, and a walk in progress is past it, so no walk looks up a
crossing below the base ([Reader Input](reader-input.md#corollary-no-record-below-a-commit-point-is-taken)
for a parse from a reader). A record that is dropped, or not stored, for this reason is one that no
walk would look up. No other record is dropped or replaced during the parse.

## Lemma 4 (Exactness of Scan Records)

Every record stored by $\sigma$ at a crossing $c$ equals $\mathrm{Rest}(c)$ without the failure, which
a walk that takes the record derives again. A walk of $\sigma$ from any start that takes a record, at
its first crossing or at a stride crossing, ends where the walk that went on from there would end,
with the same outcome, farthest failure and expectations, examined range, count and elements. No node
that a record holds is changed after the record is made.

*Proof.* By induction on the order in which the walks of $\sigma$ end. Walks of $\sigma$ do not nest,
since an iteration calls nothing, so the records that a walk finds were stored by walks that ended
before it began, and are exact by the induction hypothesis.

*A walk that takes a record.* Let a walk from $s$ take the record of the crossing $c$, having matched
$j$ characters, those between $s$ and $c$. If it went on, it would match the $k(c)$ characters between
$c$ and $\mathrm{end}(c) = \mathrm{end}(s)$, build the elements of $\mathrm{Rest}(c)$ for them, examine
input up to the examined end of $\mathrm{Rest}(c)$, and fail at $\mathrm{end}(c)$. All of this is
$\mathrm{Rest}(c)$, a function of $c$ and the input, and depends on $s$ in nothing. With the record,
which is exact, it moves to $\mathrm{end}(c)$, has the count $j + k(c) = k(s)$ and examines up to the
same end. No position is subtracted from another, so the count is right in every unit. Its elements
are the $j$ that it built and then those of $\mathrm{Rest}(c)$ (Lemma 10). The test at
$\mathrm{end}(c)$ fails there with the expectation of $C$, or at the end of the input with that of the
end, and examines that character, which the recorded examined end covers. So the outcome, the farthest
failure, the expectations and the examined range are those of the walk that went on, and the check of
the minimum reads the same count.

*A walk that stores records.* Let the walk from $s$ end, after it took a record or not. By the
above it ends at $q = \mathrm{end}(s)$ with the count $k(s)$. For a crossing $c$ that it missed, it had
matched $j$ characters at $c$, so there are $k(s) - j = k(c)$ characters between $c$ and $q$, and it
stores that number and the end $q = \mathrm{end}(c)$. The examined end that it stores is the furthest
of what it examined after it reached $c$: by its own tests from $c$ on, by the record that it took, if
it took one, and by the last test. The tests before $c$ are left out. The record that it took, at a
crossing $c' > c$, is exact, so the ends examined from $c'$ on are those of $\mathrm{Rest}(c')$, and
with its own tests between $c$ and $c'$ they are those of $\mathrm{Rest}(c)$. The elements are those of
$\mathrm{Rest}(c)$ by Lemma 10.

In a stream, the walk stores only if the input that it examined is loaded or the input has ended. The
input is filled up to each character before it is examined, so this always holds, and the test only
guards it. Then the character at $q$ is loaded and is not in $C$ whatever follows, or the input ends
at $q$, so the record is that of the whole input. This proves the first two claims.

*Nodes.* The elements are nodes that the repetition made for the characters, and a rule changes a
node only if the node is still fresh when it receives it as the value of its body, to label it or to
attach captures; a node that the rule that made it may still change is final before another holder can
see it, as the elements of the records of run sites are ([Run Sites](../runtime/parsing.md#run-sites)).
A walk makes an element final when it places the element in a sequence, before any other walk can reach
it, and the elements that a walk gets from a record are final already. The element of a scan site is
never the value of a rule body in any case: an iteration has no capture and no action, so the value
that the walk gives is the list node that it makes, and what the rule makes of it is that list, a node
that holds it, or the value of an action, which reads the elements and changes none of them; a capture
of the list attaches to the list or to a node around it, never to an element. The list node is new for
each walk (it is the node a rule labels) and holds the shared elements as children only. So the lists of
two walks share nodes that nothing changes, and the sharing changes no list.

Last, the sharing across [document](../runtime/documents.md) parses. The records are in the tables of
one parse and are dropped with it; no record is carried to the next parse. What persists is a tree,
whose lists may share elements, and lists of walks from different starts of one run share the elements
of the part that both cover. A parse after an edit places a reused tree under a shift and changes no
node of it ([Shifts](../runtime/documents.md#work-of-a-document-parse)), and a backend that copies a
reused value instead makes new nodes. So no node that two lists share is written, whatever the shift
of each. An edit can leave one of the two lists reused and the other not, as when it falls between
their starts: the one that is reused reads its elements under its own shift, and the other is built
again. The same sharing of elements between lists already happens for the nodes that rule memo entries
and the records of run sites share. $\square$

Which crossings have records, and the hot state of the site, decide only which walks find a record,
never what a record holds, so none changes the result of a parse.

## Lemma 5 (Cost of Scan Records)

Let $\sigma$ be a scan site of a parse that inserts no missing tokens, $n$ the length of the input,
and $W$ the number of the walks of $\sigma$.

1. **Each walk.** A walk makes at most the tests that it would make without records, and charges at
   most the [compute units](../runtime/parsing.md#compute-units) that it would charge. Besides the
   tests it makes at most a constant number of steps for each crossing that it reaches, to look up its
   record and to store or drop one, and at most a constant number of others, apart from the moves of
   Lemma 10. It reaches at most as many crossings as it makes successful tests.
2. **Each hot walk.** A walk that finds the site hot and misses $j$ crossings makes at most $T + jS$
   successful tests and one that fails.
3. **All walks.** The walks of $\sigma$ make at most $(T + S + 1)W + 6n$ tests, in every order of
   their starts.

*Proof.* *Claim 1.* By Lemma 4 the parse with records makes the same walks, at the same positions
and in the same order, as the parse without them, and differs only inside the walks. Without records
a walk from $s$ makes $k(s) + 1$ tests, of which the last fails. With records it makes the same tests
up to a crossing $c$ whose record it takes, omits the $k(c) \ge 0$ successful tests from $c$ on, and
makes the one that fails. The lookups, the records and the characters that a record answers count no
unit. A crossing that the walk notes is stored or dropped once. A walk commits at its own position, so
when it notes a crossing after a commit, at most the crossing at the base is kept below the new one,
and dropping the others moves at most that one. A walk reaches its first crossing after $T \ge 1$
successful tests and each later one after at least one more, and after it takes a record it reaches
none.

*Claim 2.* The walk matches $T$ characters up to its first crossing. It goes on only from a crossing
that it misses, and then matches at most $S$ characters up to its next crossing or its end (X3).

*Claim 3.* Take the walks that match at least $T$ characters and find the site hot, and one of the
two tables. A walk that misses a crossing $c$ stores its record when it ends, and no other walk of the
site runs in between. A later walk that reaches $c$ takes the record, unless it was dropped or not
stored because $c$ is below the base, and then no later walk reaches $c$ ([Setting](#scan-sites),
Base). So each boundary is missed at most once in a table. The boundaries that a walk misses are its
first crossing, at most one for each walk, and stride crossings. Different stride crossings have
different multiples of $S$ between them and the boundary before them, and each of these is positive
and at most $n$, so there are at most $n / S$ of them. With $W_t$ such walks in the table, claim 2
gives at most
$$T W_t + S\,(W_t + n/S) = (T + S)\,W_t + n$$
successful tests, and at most $2n$ besides the terms of the walks in the two tables.

Take next the walks that match at least $T$ characters and find the site not hot, in one of the
two hot states. At most one of them turns the state hot, and it matches at most $n$ characters.
Any other has fewer than $T$ position units below the furthest end $F$, so it matches at most $T$
characters that start below $F$, and the others start in $[F, q)$, where $q$ is its end. If there are
any, $q$ is the furthest end from then on, so these parts of different walks are disjoint and hold at
most $n$ characters together. So the successful tests are at most $T$ for each walk and $2n$ besides,
and $4n$ for the two hot states.

A walk that matches fewer than $T$ characters makes fewer than $T$ successful tests. Every walk is of
one of the three kinds and makes at most one test that fails, which gives the claim. $\square$

Claim 3 needs no order of the starts and no bound on the walks from one start. When the walks start
at each boundary of a run from the last one to the first, each misses its first crossing and at most
one stride crossing, and takes the record after it. The bound counts characters as at most one for
each position unit, so it holds in both units.

**Guards through trivia.** A choice can skip an alternative that begins with the walk of a scan site by
reading the run of the class first
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). The reading is no walk, counts no
unit and changes nothing that a walk reads. It tests the characters from the position as the walk would,
and where the walk would look up a record, at its first crossing and then at each stride crossing if
the site is hot, it looks up the same record and, if there is one, moves to the recorded end. The walk
from that position follows it, as the walk that the skip makes or in the evaluation of the
alternative, which evaluates nothing before it but the calls on the way. No other walk of $\sigma$ runs in
between, so the walk finds the hot state and the records that the reading found, and makes the same
tests and lookups. So the readings make as many tests and lookups as the walks after them, and claims 2
and 3 bound them too. Without the lookups a reading would test $k(s) + 1$ characters whatever the walk
after it takes from a record.

Every character that a record answers was tested by an earlier walk of $\sigma$ in the same parse: the
walk that stored the record tested the characters after the crossing itself or took them from an
earlier record, and the first of these walks tested its own.

## Lemma 6 (Walks Again From One Start)

Let a parse insert no missing tokens and resume no repetition of a document. For a scan site $\sigma$
and a start $s$, at most three walks of $\sigma$ from $s$ in each mode match at least $T$ characters
and are not **short**. A walk is short when it takes the record of its first crossing and its list, if
it builds one, is a part of the sequence of the record as it was, with no element placed or moved.
So a short walk makes $T + 1$ tests, one lookup and a constant number of other steps, and stores no
record. A walk that matches fewer than $T$ characters makes at most $T$ tests.

*Proof.* If $k(s) < T$, there is nothing to show. Let $k(s) \ge T$, so that every walk from $s$ has the
first crossing $f = f(s)$ (X1) and $\mathrm{end}(s) \ge s + T$. A walk from $s$ that finds the site not
hot and does not turn it hot moves the furthest end to at least $\mathrm{end}(s)$. The next one from $s$
that uses the hot state then has at least $T$ position units below the furthest end, so it turns the
state hot. So at most two walks from $s$ in a mode find the site not hot.

Consider the walks from $s$ of one table that find the site hot. The first of them misses $f$ or takes
its record. If it misses $f$, it stores the record of $f$ when it ends, or $f$ is below the base
and no later walk starts at $s < f$. So every later one takes the record of $f$, and it is the same
record, since no record is replaced. If the walks build values, then once the first one has ended the
sequence of this record covers the positions from $s$ on: a walk that ends after it took a record leaves
the elements of its whole list in the sequence of that record, which its new records share, and a walk
that took none makes the sequence of its own list (Lemma 10). A sequence never shrinks. So every later
walk from $s$ takes its list from the sequence as it is. So at most one walk from $s$ in the table,
and so at most one in each mode, finds the site hot and is not short. Together these are at most three in
each mode. $\square$

Walks from different starts are not bounded by this lemma, but by claim 3 of Lemma 5.

## Lemma 7 (Run Site Walks Again From One Start)

Let a parse insert no missing tokens and resume no repetition of a document. Let $\sigma$ be a run
site free of the environment with $c_{\min} = 0$, whose element calls no rule and has no repetition
without an upper bound, and let $s$ be a start. Then at most five walks of $\sigma$ from $s$ in each
lookahead state $\lambda$ evaluate the element more than $c_{\mathrm{hot}}$ times and take no
record of $s$. Every other walk of $\sigma$ from $s$ evaluates the element at most
$c_{\mathrm{hot}}$ times, or takes the record of $s$ before its first iteration and evaluates it
not at all, and makes no suffix copy.

*Proof.* The site is free of the environment, so $E(r)$ gives the same in every environment, and
a walk of the value-free twin of the rule gives what a walk with values gives apart from the values
([Setting](#setting)). By Lemma 1, a walk that takes a record ends where the walk that evaluated the
iterations from there would end. So every walk of $(\sigma, \lambda)$ from $s$, of either kind and
with records or without, visits the positions of $\mathrm{Rest}(s)$ and ends at its end $t$. The
element calls no rule, so no walk of $\sigma$ begins inside an iteration of $\sigma$. A walk from
$s$ evaluates the element at most $t - s + 1$ times, as in Lemma 3; if $t - s < c_{\mathrm{hot}}$,
every walk from $s$ evaluates it at most $c_{\mathrm{hot}}$ times, and there is nothing more to
show. Let $t - s \ge c_{\mathrm{hot}}$.

Before the site is hot in $\lambda$: a walk from $s$ that does not turn the site hot moves the
furthest end $F$ to at least $t$ ([Run Sites](../runtime/parsing.md#run-sites)). The next walk from
$s$ in $\lambda$ starts below $F$ and walks $t - s \ge c_{\mathrm{hot}}$ of the input below it, so
it turns the site hot. At most two walks from $s$ find the site not hot.

Once the site is hot, which it stays: a walk from $s$ whose slot of $s$ is fresh starts plain and
marks $s$ visited when it moves past it, which it does since $t > s$. So at most one walk from $s$
finds the slot fresh. Every later walk from $s$ finds it visited or recorded, records from its first
iteration and, since $c_{\min} = 0$, looks up the slot of $s$ before that iteration. If the slot holds a
record for the kind of the walk ([Record Kinds](#record-kinds)), the walk takes it there and
evaluates no iteration. Otherwise it evaluates on, and when it ends it stores a record for every
position that it visited while recording, $s$ among them; a walk that a limit or a cancellation stops
stores nothing, and no step of the parse follows it. A record that notes values serves both kinds
and is never replaced by one without, and the stream drops only the records of positions that no
later walk reaches. So at most one walk of each kind finds no record for its kind: at most two.

So at most $2 + 1 + 2 = 5$ walks from $s$ in $\lambda$ take no record of $s$ and evaluate the
element more than $c_{\mathrm{hot}}$ times. A walk that takes the record of $s$ before its first
iteration has no elements of its own, so its list is the recorded suffix, shared without a copy
([Run Sites](../runtime/parsing.md#run-sites)), and no other walk from $s$ takes a record. $\square$

With $c_{\min} > 0$ a walk takes no record before it has matched $c_{\min}$ iterations, and one
whose iterations build values copies the rest of the recorded list behind its own elements, which
costs the length of that rest each time: walks again from one start of `" "+` whose values a
postfix operator part captures, in the levels of an Operators Rule that nests, cost quadratic
time.

## Lemma 8 (Scan-Only Rules)

Let a parse insert no missing tokens and resume no repetition of a document, and let $\rho$ be a
scan-only rule ([Conditions for Linear Cost](../runtime/parsing.md#conditions-for-linear-cost)) and
$p$ a position. All the evaluations of calls of $\rho$ at $p$ but a constant number cost at most a
constant each, and each of the others costs at most a constant factor of what the first evaluation
at $p$ would cost without records.

*Proof.* Each repetition without an upper bound in $\rho$ is a scan site or a run site of
Lemma 7: $\rho$ calls no rule, so neither does the element of a run site in it. Since $\rho$ calls
no rule and reads no variable, and the walks give what they give without records (Lemma 4 for scan
sites, Lemma 1 for run sites), every evaluation of $\rho$ at $p$ takes the same path through the
body and gives the same result; only the expectations differ, which a lookahead silences. An
iteration of a scan site calls nothing, and one of a run site of $\rho$ evaluates an element with
no repetition without an upper bound and no call, a constant cost. So the path makes the same walks
of sites, from the same starts, in each evaluation, a number $w$ of them bounded by the grammar (the
product of the upper bounds of the bounded repetitions around each site), and outside the walks it
is a finite expression that examines a constant amount of the input, with no scanning source other
than the sites. So an evaluation costs a constant $c$ outside its walks.

By Lemma 6, at most $12w$ walks of scan sites in all the evaluations at $p$ match at least $T$
characters and are not short, and by Lemma 7 at most $10w$ walks of run sites, five in each lookahead
state, evaluate the element more than $c_{\mathrm{hot}}$ times and take no record. So at most $22w$
evaluations make such a walk. In every other evaluation, a walk of a scan site makes at most $T + 1$
tests, one lookup and a constant number of other steps, and copies no element, and a walk of a run
site evaluates the element at most $c_{\mathrm{hot}}$ times and, by (R3) of the
[linear-cost proof](linear-cost.md), makes at most a constant number of steps besides, with no suffix
copy: the evaluation costs a constant. An evaluation that makes such a walk is the same evaluation as
the first at $p$, and costs at most a constant factor of what the parse without records pays for it. By
claim 1 of Lemma 5 its walks of scan sites make no more tests than without records and at most a
constant number of record steps for each. Such a walk also places at most the elements that it gathered,
and moves its sequence at most once, which copies fewer elements than its list has (Lemma 10), one for
each test without records. For the walks of run sites the evaluation pays besides at most a constant
number of steps for each iteration (R3) and the suffix copies of a walk that takes a record of a later
position, at most one element for each iteration that the record answers. $\square$

A parse with missing-token insertion keeps no records and is outside the classes.

**Documents that resume repetitions.** Lemmas 6, 7 and 8 hold in a parse of a document that resumes
repetitions, for the walks and the evaluations that resume none. A walk that resumes its run is no
walk of the site ([Scope](#scope), *Documents* and *Generated parsers*): it looks up and stores no
record (Lemma 4 and *Which positions have records* after it). The hot state of a site only turns on
and a slot only moves from fresh to visited to recorded, so whatever such a walk notes there can only
let the other walks take records sooner, which the counts of the proofs allow. The other walks of
the site from a start therefore meet the hot states, slots and records that the proofs follow, and
the bounds hold of them as in a parse that resumes nothing. A walk that falls short
of its minimum where the document may resume a run stores neither a run nor a record. However often it
is made, it costs at most a constant for each of the fewer characters than the minimum that it matches.
*Resumed repetitions in a rule that calls no rule* in the [Setting](linear-cost.md#setting) of the
linear-cost proof bounds the evaluations that resume a repetition. Walks from different starts are not
bounded by Lemmas 6 to 8. (R2) of the [linear-cost proof](linear-cost.md) counts them, which Lemmas 2
and 3 show for run sites and claim 3 of Lemma 5 for scan sites.

## Lemma 9 (Rules Covered by Records)

Let a parse insert no missing tokens and resume no repetition of a document, and let $\rho$ be a
rule that is [covered by records](../runtime/parsing.md#rules-covered-by-records) and $p$ a
position. All the evaluations of calls of $\rho$ at $p$ but at most $N$ cost at most $D$ each, and
each evaluation there costs at most $A$ times one more than what the first evaluation at $p$ would
cost without records. $N$, $D$ and $A$ depend only on $\rho$ and on the constants of the sites.

Lemma 7 asks that the element of the run site has no repetition without an upper bound. Here it can
have them, one inside another to any depth. The lemma is shown from the inside out: it bounds the
evaluations of each expression of the body at each position, whatever contains them.

*Proof.* Below, an expression is a part of the body of $\rho$, the body included, and the
evaluations of an expression at $q$ are those that the whole parse makes, in both lookahead states
and in $\rho$ and its value-free twin alike.

**What an evaluation does is fixed by its position.** $\rho$ calls no rule, reads and binds no
variable and has no predicate, action or recovery. By Lemma 1 for the run sites and Lemma 4 for the
scan sites, a walk that takes a record ends where the walk that evaluates its iterations ends. So
whether an evaluation of an expression at $q$ matches, where it ends, and which expressions it
evaluates at which positions, apart from the iterations that records answer, are functions of $q$
and the input alone. The evaluations at $q$ can differ in the values that they build, in the
expectations, which a lookahead silences, and in the iterations that records answer.

**Walks from one start.** Let $\sigma$ be a run site in the body of $\rho$ with the element $e$ and
the minimum $m$, and let $B_\sigma = \max(c_{\mathrm{hot}}, m + 1)$. Let $s$ be a start,
$s = r_0 < r_1 < \dots$ the positions that a walk from $s$ without records visits and $t$ its end.
These are functions of $s$. Claim: at most ten walks of $\sigma$ from $s$ in the parse are not of the
following kind, five in each lookahead state. Each other walk evaluates $e$ at most $B_\sigma$ times,
only at positions among $r_0, \dots, r_{B_\sigma - 1}$ and at most once at each, and copies fewer
than $c_{\mathrm{hot}}$ elements of a record behind its own.

$e$ calls no rule, so no walk of $\sigma$ begins inside an iteration of $\sigma$: the slots and the
hot state of $\sigma$ do not change during an iteration of its own walks, whatever the sites inside
$e$ do.

1. The walk is short: $t - s < c_{\mathrm{hot}}$. Each iteration but the last one consumes input,
   so every walk from $s$ evaluates $e$ at most $t - s + 1 \le c_{\mathrm{hot}}$ times. The rest that a
   record gives it has at most $t - s$ elements that consumed input and one that did not. This holds
   for a walk of length $0$ whose only iteration examines far and fails.
2. The walk falls short of its minimum. Every walk from $s$ then does so. A walk looks a slot up only
   after $m$ iterations ([Lemma 1](#lemma-1-exactness)), so it takes no record, and it evaluates $e$ at
   most $m$ times.
3. The walk ends at $r_m$ or before, with its minimum reached. It evaluates $e$ at most $m + 1$
   times.
4. Otherwise $t - s \ge c_{\mathrm{hot}}$ and $t > r_m$. As in the proof of Lemma 7, at most two
   walks from $s$ in a lookahead state find the site not hot. Of the others, at most one finds the
   slot of $r_m$ fresh, and marks it when it moves past $r_m$, which it does since $t > r_m$. Every
   later one finds the slot visited or recorded when it reaches $r_m$, after its first $m$ iterations.
   If the slot holds a record for the kind of the walk, the walk takes it. Otherwise the walk records
   from there on at the latest, and when it ends it stores a record for $r_m$, which serves every
   later walk of its kind: at most one walk of each kind finds none. That makes five. Each other walk
   evaluates $e$ at $r_0, \dots, r_{m-1}$ and takes the record of $r_m$. If $m = 0$ it has no elements
   of its own, so its list is the recorded one, shared without a copy. If $m > 0$ the walk builds no
   list, by the definition of a covered rule, as shown below: nothing is copied.

In case 4 a minimum above $0$ is no obstacle, because the record of $r_m$ says how the rest of the
walk goes, not how many iterations came before it: the walk that takes it has matched $m$ iterations
itself, so it has reached its minimum, and with no list no step reads the number of the iterations
that the record answers. With a list, the walk copies the rest of the recorded list each time, as
after Lemma 7.

A site with $m > 0$ builds no list for this reason. By the definition it stands in the expression of an
`#atomic`, a discard, a negative lookahead or a [value-free](../runtime/parsing.md#evaluations-of-rules)
positive lookahead, one with no capture outside its nested repetitions, with no capture between the two.
None of these uses the values of its expression, and below them only a capture, a recovery or a `#stream`
could ask for a value again: a sequence, a choice, an option, a repetition, a label and a further
construct of these four kinds pass on that no value is used, and so does a positive lookahead that is not
value-free. A capture in a nested repetition of a value-free lookahead is read in its iteration alone, so
it asks for the value of what it captures and of nothing beside it. A capture between is excluded, in a
repetition too, and $\rho$ has no `#recover` and no `#stream`. A predicate or an action reads nothing but
captures, and $\rho$ has none. A positive lookahead that is not value-free is no such place by itself:
where the value of the body around it is used, it builds the values of its whole expression. In
`&(x:"q" ("a" / "-")+) "q"` the repetition builds its list, though the capture does not hold it, and each
later walk copies the rest of the recorded list.

**Costly evaluations.** For each expression $x$ there are constants $N_x$ and $D_x$ such that at each
position $q$ at most $N_x$ evaluations of $x$ in the parse cost more than $D_x$. The proof is by
induction on the structure of $x$.

- $x$ is a scan site. By Lemma 6, $N_x = 12$, three walks in each of its four modes, and $D_x$ is
  the cost of a short walk: $T + 1$ tests, one lookup and a constant number of other steps. A walk that
  falls short of the minimum of the site is counted as any other.
- $x$ is a run site with the element $e$. By the claim, every walk from $q$ but ten evaluates $e$ at
  most once at each of $B_x$ positions that $q$ fixes. By the induction hypothesis at most $N_e$
  evaluations of $e$ at each of these positions cost more than $D_e$. So all but
  $N_x = 10 + B_x N_e$ of the walks make only evaluations of $e$ that cost at most $D_e$. With (R3) of
  the [linear-cost proof](linear-cost.md#setting) for the steps outside the iterations, such a walk costs at most
  $D_x = B_x (D_e + c_R) + c_R + c_{\mathrm{hot}}$.
- $x$ is any other expression. It is no repetition without an upper bound, so an evaluation of it
  at $q$ evaluates its direct parts at most $w_x$ times, a constant of the grammar, at positions
  that $q$ fixes, and costs at most a constant $c_x$ besides. It costs more than
  $D_x = c_x + w_x \max_y D_y$, over the parts $y$ of $x$, only if one of those evaluations of a part
  is costly. So $N_x = w_x \max_y N_y$ suffices, and $0$ when $x$ has no parts.

An evaluation of a call of $\rho$ at $p$ is one of the body at $p$, with at most a constant for the
call, which gives $N$ and $D$.

**Against the first evaluation without records.** Let $F_x(q)$ be what an evaluation of $x$ at $q$
costs without records, the greater of the two with and without values. The two differ by at most a
constant factor, since $\rho$ has no action and each step of an evaluation builds at most a constant
number of nodes and list elements. With records, an evaluation of $x$ at $q$ costs at most $A_x
(F_x(q) + 1)$, by induction on $x$. For a scan site this is claim 1 of Lemma 5, with the elements that
the walk places and those that a move copies, at most two for each iteration that the walk without
records evaluates (Lemma 10). A walk of a run site evaluates some of the iterations that the walk
without records evaluates, each at most $A_e$ times its cost and one more, with at most $c_R$ steps
for each and $c_R$ besides, and it copies at most one element for each iteration that a record
answers, each of which costs at least one step without records. Any other expression evaluates the
same parts at the same positions as without records. This gives $A$. $\square$

For a rule in which no repetition without an upper bound holds another, $N$ is $12$ for each walk of a
scan site and $10$ for each walk of a run site that one evaluation makes. A run site that holds others
adds $B_\sigma$ times what its element adds.

**When the records are not there.** The bound counts a walk as costly whenever it finds no record,
whatever the reason. The ways in which a record of a start can be missing are these:

- *An iteration fails or examines far without matching.* The walk still ends, with its failed iteration as its last
  attempt, and stores its records then. A walk that is short, of length $0$ for example, may leave its
  site cold for ever and store nothing: in `("x"* "y")*` on `x` n times, every evaluation at one start
  tries the iteration again. That is case 1: the attempt is an evaluation of the element at one
  fixed position, and by the induction all but a constant number of these take the record of `"x"*`
  there. The outer site needs no record.
- *A mark or a record ends inside an inner run.* Slots belong to one site and stand at the starts of
  its own iterations. A walk of an inner site begins and ends inside one iteration of the outer one, so no
  outer walk stops in the middle of an inner one, unless a limit or a cancellation stops the parse. What
  fails or is abandoned after a walk ended, an iteration of the outer site included, removes none of
  its records.
- *Another lookahead state.* The hot state, the marks and the records are kept for each state. The
  bounds count both states.
- *A stream.* It drops the records of the positions before its commit, where no later walk starts
  ([Scope](#scope)).
- *A parse from a reader.* It drops the records of the positions before the input that it drops. A
  later evaluation can start there only as a later alternative of a choice whose start the parse
  keeps, and it fails at its first terminal, before it enters a repetition, by the conditions of a
  commit site ([Lemma 3](reader-input.md#lemma-3-later-alternatives-read-only-the-anchor) of the Reader
  Input proof). It costs a constant and needs no record.
- *A Document.* Records of sites last for one parse, so an edit leaves none, inside a run or not. A
  Document memoizes $\rho$, and its twin with it, at every call
  ([Results that are stored](../runtime/documents.md#reuse-model)), so in one parse at most one
  evaluation of each completes from a start in each lookahead state, whether it resumes a repetition or
  not, and the records are not needed for the bound.

## Lemma 10 (Shared Elements of Scan Sites)

Consider the walks of a scan site $\sigma$ that build values. The records that a walk stores when it
took no record share a new **run**, and those that it stores when it took one share the run of that
record. A run has the end $q$ of its walks and a **sequence**: the elements of the characters between
some boundary $l$ and $q$, in order, held at the end of a buffer that may have free places in front.
When a walk that has gathered $j$ elements ends:

- if it took no record and stores one, the sequence of the new run is its elements, and so is its list;
- if it took a record of $k$ characters, let $h$ be the length of the sequence of its run and
  $d = j + k$. If $h < d$, the walk places the first $d - h$ of its elements in front of the sequence.
  If the buffer has fewer free places, the walk first **moves** the sequence to the end of a new buffer of
  $2d$ places. Its list is the last $d$ elements of the sequence, which no step copies.

Then:

1. The last $k(c)$ elements of the sequence of a record of a crossing $c$ are the elements of
   $\mathrm{Rest}(c)$, at every time after the record is stored, and the list of every walk is the
   list that it would build without records. No list changes after it is made.
2. The moves of the sequence of a run copy together fewer than $2L$ elements, and its buffers have
   together fewer than $5L$ places, where $L$ is the length of the sequence at the end of the parse. So
   all the moves of $\sigma$ in a parse copy fewer than twice as many elements as the walks of $\sigma$
   make successful tests, and the walks place each element that they gather at most once.

*Proof.* *Claim 1.* The invariant is: the sequence of a run holds the elements of the characters between
$l$ and $q$ in order, and for every record of a crossing $c$ with the run, $q = \mathrm{end}(c)$ and
$k(c)$ is at most the length of the sequence. The element of a character depends on the character and
its position alone, so the invariant gives the first part of the claim: the last $k(c)$ elements are
those of the characters between $c$ and $q$.

A walk from $s$ that took no record gathered the elements of all the characters between $s$ and $q$.
The crossings that it stores are past $s$, so the invariant holds for the new run. A walk from $s$ that
takes the record of $c$ has gathered the elements of the $j$ characters between $s$ and $c$, and $k$ is
$k(c)$ (Lemma 4 for the number, which does not rest on the elements), so $d = k(s)$. If $h \ge d$, the
sequence begins at or before $s$ and is left as it is. If $h < d$, it begins at the boundary $l > s$
with $d - h$ characters between $s$ and $l$. By the invariant $h \ge k$, so $d - h \le j$, and the walk
has gathered the elements of these characters: they are its first $d - h$. After it places them, the
sequence holds the elements between $s$ and $q$ in order. A move changes where the sequence is and not
what it holds. The crossings that the walk stores are past $s$, so their numbers are at most
$k(s) \le$ the new length, and the invariant holds. In both cases the last $d$ elements are those of the
characters between $s$ and $q$, which is the list of the walk without records.

A list is a part of a buffer that begins at or after the start of the sequence at that time. A later walk
writes only to the free places in front of the sequence or to a new buffer, so no place of a list is
written, and a list made before a move keeps the old buffer. Dropping a record writes nothing.

*Claim 2.* Let the moves of a run make the lengths $d_1, d_2, \dots, d_m$, and let $h_i$ be the length
that move $i$ copies. A move happens only when $h_i < d_i$. After move $i$ the buffer has $2d_i$ places,
and the sequence and the free places in front of it fill it until the next move, so $h_{i+1} \le 2d_i$.
The next move happens only when $d_{i+1}$ exceeds the places of the buffer, so $d_{i+1} > 2d_i$. So
$d_i \le d_m / 2^{m-i}$, and the moves copy
$$\sum_i h_i < \sum_i d_i < 2 d_m \le 2L.$$
The buffers of the moves have $\sum_i 2 d_i < 4L$ places together, and the first buffer has at most $L$.

Each element of the sequence of a run was gathered by one successful test and placed by the walk that
made that test, in the one run whose record the walk took or that it made. So the lengths $L$ of the
runs of $\sigma$ add up to at most the number of successful tests of its walks. $\square$

The records in one run of the class can belong to more than one run of records, as when the first
crossing of a walk lies after the last stride crossing and no walk has recorded it: the walk meets no
record and makes a run of its own. Neither the lemmas nor their bounds use that there is only one.

A list that shares a part of a sequence keeps the buffer alive. A parser may represent the children of
a list so that reading them the first time copies them out of the sequence. The lemma does not count
that copy: it is a cost of the reader of the list and not of the walk.
