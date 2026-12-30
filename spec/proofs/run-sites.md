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
after a constant number of them (Lemma 7). A rule whose repetitions are all
sites, one inside another or not, costs at most a constant times $L + 1$ from a
start with one combination of values of the variables that it reads, after a
constant number of evaluations there with these values (Lemma 9); $L$ is $0$
where no variable holds a string. It extends the [Skip Runs](skip-runs.md) proof, whose definitions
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
  the engine's Document does: a walk at which it may resume a run is no walk of
  the run site, and every other walk walks as in a fresh parse. The lemmas hold of them
  as of the engine: they rest on what a walk records and reuses, which the
  generated runtimes do as the engine's walk operations do.

## Scan Sites

This section covers the records of [scan sites](../runtime/parsing.md#scan-sites). Lemma 4 is the
exactness of a reused record, Lemma 5 bounds what the records add to the cost of a parse, and Lemma 6
bounds the walks again from one start. Lemma 7 bounds those of a run site, and Lemma 8 what evaluating
a scan-only rule, whose sites are of either kind, again at one position costs.

**Setting.** A scan site $\sigma$ repeats a character class $C$ (or any character) without an upper
bound, with minimum $c_{\min}$, in a rule that calls no rule; it is neither a site of a skip run nor
a `#stream` repetition. The iteration of $\sigma$ is the test of $C$ and nothing else: it calls no
rule, binds and reads no variable, and has no predicate, lookahead, capture or action inside it,
whatever the rule has around $\sigma$. So an iteration reads the one character at its position and
nothing else, and no state of the parse outside the input and the position changes what it gives.
What the rule does around $\sigma$ (a capture or label of it, an action that reads its list, a
predicate, a lookahead, an attribute) runs after the walk or before it and sees only what the walk
gives, so it is evaluated as without records once the walk gives the same. Positions are in the unit of the input
(characters, or bytes when the unit is bytes), and a character of the input takes one or more units.
For a position $r$ let $\mathrm{end}(r)$ be the least position $q \ge r$ at which the input holds no
character of $C$ (the end of the input counts as such a position). The walk of $\sigma$ from $r$
matches the characters that begin at $r, \dots, \mathrm{end}(r)$, up to $q = \mathrm{end}(r)$, and
nothing else. Define $\mathrm{Rest}(r)$ as the tuple of

- the end $q = \mathrm{end}(r)$, a position,
- the number $k$ of characters matched (the iterations that succeed), which equals $q - r$ only when
  every character takes one unit,
- the examined range, which ends at the furthest position that an iteration examined: just after the
  character at $q$ (or at the end of the input), since the iteration that fails at $q$ looks at that
  character and no later one, or further when an earlier iteration read an invalid byte of a
  bytes-unit input together with the bytes that follow it. It is a function of $r$ and the input too,
  and a record holds it whole, which the iteration at $q$ alone does not give,
- the elements: one value for each of the $k$ characters, which depends on the character and its
  position alone,
- the failure of the iteration at $q$: the expectation of $C$ at $q$.

$\mathrm{Rest}(r)$ is a function of $r$ and the input alone, by the setting. A parse with missing-token
insertion keeps no records, so assume it inserts none. The record holds $q$ and $k$ as separate fields,
so nothing below derives one from the other.

**Silence.** A lookahead only silences the expectations that a failed iteration reports
(`Expect` returns when `Silent` is positive). The walk puts none of them into the record, and
$\mathrm{Rest}(r)$ does not depend on them, so a walk in a lookahead and a walk outside it that begin
at $r$ make equal records. This is why a site keeps one table of records for both (the hot state is kept
apart for each, and decides only which walks look).

## Lemma 4 (Exactness of Scan Records)

Every record stored by $\sigma$ at $s$ equals $\mathrm{Rest}(s)$ without the failure, which a walk
that takes the record derives again. A walk that takes the record at its $T$-th iteration ends where the
walk that went on from there would end, with the same outcome, farthest failure and expectations,
examined range and count, and with the same elements if it matched $c_{\min}$. A record of fewer than
$c_{\min}$ characters holds no elements. No node that a record holds is changed after the record is made.

*Proof.* A walk of $\sigma$ that began at $s$ stores a record when it ends at $q$ after it matched at
least $T$ characters, whether or not it matched $c_{\min}$, and only if the input it examined, up to
just after $q$, is available (the parse has all of its input, or that range lies in the part of a stream
that is loaded; the input is filled up to each character before it is examined, so the second always
holds unless the input has ended, and the test only guards that). The iterations it ran are those of
the definition, so the record holds $q = \mathrm{end}(s)$, the count $k$ of characters it matched (not
$q - s$), the range it examined (the first $T$ iterations and the rest, whose union is the range of
$\mathrm{Rest}(s)$) and the elements it built, which are $\mathrm{Rest}(s)$'s, unless $k < c_{\min}$.
Then it needs none: only walks of $\sigma$ from $s$ take the record, $c_{\min}$ belongs to $\sigma$,
and so each of them matches $k < c_{\min}$ characters and fails. A walk that began before $s$ looks up
the record of its own start alone. The availability condition makes $q$ the same on any longer prefix
of a stream: the character at $q$ is in the loaded input, so it is not in $C$ whatever follows. This
proves the first claim.

A walk that began at $s$ and has matched $T$ characters is at $s'$, the position after those
characters, and would go on to match the remaining $k - T$ characters and fail at $q$. Taking the record
moves the position to $q$, examines the recorded range and sets the count to $k$ and the elements to the
record's, which hold the first $T$ iterations' as well; they equal those the walk had built (the same
characters at the same positions). The count is the stored $k$, which is the number of characters in
$[s, q)$, so it is the count of the walk that went on, in every unit; no position is subtracted from
another. The loop then runs the iteration at $q$, which fails there with the expectation of $C$ at $q$,
or at the end of the input with that of the end, and examines that character: the outcome, farthest
failure and expectations of the walk that went on. Examined ranges only grow, so touching the recorded
range and then that of the iteration at $q$ gives the range of the walk that went on. The check of the
minimum uses the count $k$. The walk that went on and the walk that took the record leave the same
result.

It remains that a node a record holds is not changed. The elements are nodes that the repetition made
for the characters, and a rule changes a node only if the node is still fresh when it receives it as
the value of its body, to label it or to attach captures; a node that the rule that made it may still
change is final before another holder can see it, as the elements of the records of run sites are
([Run Sites](../runtime/parsing.md#run-sites)). A walk marks every element final when it stores its record, before any other
walk can reach the record, and a walk that takes a record gets elements that are final already. The
element of a scan site is never the value of a rule body in any case: an iteration has no capture and
no action, so the value that the walk gives is the list node that it makes, and what the rule makes of
it is that list, a node that holds it, or the value of an action, which reads the elements and changes
none of them; a capture of the list attaches to the list or to a node around it, never to an element. The list node is new for each walk (it is the node a rule labels) and holds the
shared elements as children only. The same holds for the list node that a walk of a scan site makes at its end: it is made after the elements
are marked, and shares nothing else. So the lists of two walks share nodes that nothing changes, and the
sharing changes no list.

Last, the sharing across [document](../runtime/documents.md) parses. The records are in the tables of
one parse and are dropped with it; no record is carried to the next parse. What persists is a tree,
whose lists may share elements. A parse after an edit places a reused tree under a shift and changes
no node of it ([Shifts](../runtime/documents.md#work-of-a-document-parse)), and a backend that copies a
reused value instead makes new nodes, so no node that two lists share is written. Both lists cover the
same range, as the walks began at one position and ended at one, so the shift that an edit gives to the
one is the shift it gives to the other (the nodes of a reused result shift together; an edit never falls
inside the input that a reused result examined), and a copy that keeps the sharing of the value keeps
it within each copy. The same sharing of elements between lists already happens for the nodes that rule
memo entries and the records of run sites share. $\square$

Which positions have records, and the hot state of the site, decide only which walks find a record,
never what a record holds, so none changes the result of a parse. A record is looked up and made only
when no [document](../runtime/documents.md) run resumes the repetition, and the records last for one
parse.

## Lemma 5 (Cost of Scan Records)

A parse with the records of scan sites charges at most two steps more for each walk of a scan site
that reaches $T$ characters than the same parse without them, and no more for the other walks. So,
where the walks charge their tests, its steps are at most $1 + 2/(T + 1)$ times those of the parse
without them.

*Proof.* By Lemma 4 a walk that takes a record ends where it would have ended, with the same count,
elements, examined range and expectation, so the parse with records makes the same walks, at the
same positions and in the same order, as the parse without them, and differs only inside the walks
that reach $T$ characters. Without records a walk that matches $k$ characters charges one step for
each test of a character, $k + 1$ in all. (A build that charges no test of a character charges
only the steps of the records below, at most two for each walk, and the ratio is then not
claimed.) With records a walk that matches fewer than $T$ characters
is the same walk. A walk that reaches $T$ characters charges the first $T$ tests, then:

- at a site that is not hot, nothing more than the rest of its tests: noting the walk in the cold
  state charges no step, so it costs $k + 1$;
- at a hot site with a record of its start, one step for the lookup and one for the slot of the
  record, and one for the test of the character at the recorded end, which fails, so it costs
  $T + 3 \le k + 3$;
- at a hot site with no record, one step for the lookup, the rest of its tests and one step for the
  record that it makes, so it costs $k + 3$.

These are the charges that [Scan Sites](../runtime/parsing.md#scan-sites) states for every
backend that keeps records, and for parsers generated as Go or TypeScript source.

Each case costs at most $k + 3$, which is two steps above $k + 1$. A walk that reaches $T$ characters costs at least
$T + 1$ steps without records, which gives the ratio. $\square$

The bound is per walk, so it needs no count of the walks: the walks that start at different
positions of one run, which find no record, each pay at most the two steps, and the cold state,
kept apart for the walks inside lookaheads, only decides which walks look up.

## Lemma 6 (Walks Again From One Start)

Let a parse insert no missing tokens and resume no repetition of a document. For a scan site $\sigma$
and a start $s$, at most three walks of $\sigma$ from $s$ in each mode match more than $T$
characters, reach the minimum $m_\sigma$ of the repetition and do not take a record, where the modes
are the four pairs of whether the walk is
inside a lookahead and whether it builds a value. Every other walk of $\sigma$ from $s$ costs at most
$\max(T + 3, m_\sigma + 2)$ steps.

*Proof.* A walk that falls short of the minimum matches fewer than $m_\sigma$ characters, so with the
test that ends it and the two steps of Lemma 5 it costs at most $m_\sigma + 2$ steps. It is counted
apart, since one that builds a value fails before it makes its record or notes itself in the cold
state, in every parse, so each such walk from $s$ can go its whole length. All the walks from $s$ match
the same number of characters, so when one falls short, all do, and nothing more is to show. Let them
reach the minimum.

A walk takes a record of $s$ when its site is hot in its lookahead state and the table of
its value mode holds a record of $s$. The hot state of a pair of a site and a lookahead state only
turns on, and the record of a start, once stored, stays for the parse, since the stream drops only the
records of starts that no later walk reaches. A walk of $\sigma$ from $s$ that matches $T$ characters
or more at a site that is not hot notes itself in the cold state: the furthest end becomes at least
the end of the walk, $\mathrm{end}(s) \ge s + T$. So the next such walk from $s$ in the same
lookahead state starts below the furthest end and walks $T$ characters below it, and turns the site
hot. So at most two walks from $s$ in a mode find the site cold, and once it is hot, the first walk
from $s$ without a record stores one, which every later walk from $s$ in the value mode takes:
at most three walks in a mode take no record. A walk that takes one costs $T + 3$ steps by Lemma 5,
and a walk that matches fewer than $T$ characters costs at most $T$. $\square$

Walks from different starts each pay their own length, which this lemma does not bound.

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

Let $m$ be the greatest minimum of a scan site of $\rho$, a constant of the grammar. By Lemma 6, at
most $12w$ walks of scan sites in all the evaluations at $p$ match more than $T$
characters, reach their minimum and take no record, and by Lemma 7 at most $10w$ walks of run sites,
five in each
lookahead state, evaluate the element more than $c_{\mathrm{hot}}$ times and take no record. So at
most $22w$ evaluations make such a walk. In every other evaluation, a walk of a scan site costs at
most $\max(T + 3, m + 2)$ steps, one that falls short of its minimum included, and a walk of a run
site evaluates the element at most $c_{\mathrm{hot}}$
times and, by (R3) of the [linear-cost proof](linear-cost.md), makes at most a constant number of
steps besides, with no suffix copy: the evaluation costs a constant. An evaluation that makes such a
walk is the same evaluation as the first at $p$, and costs what the parse without records pays for
it, with the excess of Lemma 5 for the walks of scan sites and, for those of run sites, at most a
constant number of steps for each iteration (R3) and the suffix copies of a walk that takes a record
of a later position, at most one element for each iteration that the record answers. $\square$

A parse with missing-token insertion keeps no records and is outside the classes.

**Documents that resume repetitions.** Lemmas 6, 7 and 8 hold in a parse of a document that resumes
repetitions, for the walks and the evaluations that resume none. A walk that resumes its run is no
walk of the site ([Scope](#scope), *Documents* and *Generated parsers*): it looks up and stores no
record (Lemma 4 and *Which positions have records* after it). The hot state of a site only turns on
and a slot only moves from fresh to visited to recorded, so whatever such a walk notes there can only
let the other walks take records sooner, which the counts of the proofs allow. The other walks of
the site from a start therefore meet the hot states, slots and records that the proofs follow, and
the bounds hold of them as in a parse that resumes nothing. A walk of a scan site that falls short of
its minimum stores no record in any parse when it builds a value, and neither a run nor a record when
the document may resume a run at it. Lemma 6 counts such walks apart: each costs at most the minimum
and two steps, a constant, however often it is made. *Resumed repetitions in a rule that calls no
rule* in the [Setting](linear-cost.md#setting) of the linear-cost proof bounds the evaluations that
resume a repetition. Walks from different starts each pay their own length, which these lemmas do not bound:
(R2) of the [linear-cost proof](linear-cost.md) counts them, which Lemmas 2 and 3 show for run sites.

## Lemma 9 (Rules Covered by Records)

Let a parse insert no missing tokens and resume no repetition of a document, and let $\rho$ be a rule that
is [covered by records](../runtime/parsing.md#rules-covered-by-records) and $p$ a position. Let $\nu$ be a
combination of values of the variables that $\rho$ reads, and $L$ the number of
[Classification](../runtime/parsing.md#classification): the largest size of a value of a variable that a
copying operation copies or that a memo lookup or the lookup of a run-site record compares, $0$ when no
variable holds a string. All the evaluations of calls of $\rho$ at $p$ with the values $\nu$ but at most $N$
take at most $D$ steps and cost at most $D (L + 1)$ each. Each evaluation there takes at most $A$ times one more than the
steps that the first evaluation at $p$ with $\nu$ would take without records, and costs at most $A$ times
one more than what that one would cost, the hashes and comparisons of the values of the keys of its walks
left out, which cost at most $A (L + 1)$ for each step that it takes. $N$, $D$ and $A$ depend only on $\rho$
and on the constants of the sites. The steps are those of (R4′) of the [linear-cost
proof](linear-cost.md#setting): an operation on a value is one step, whatever its length. When $\rho$ reads
no variable, there is one $\nu$, no walk has a key to compare, and $D (L + 1)$ reads $D$.

Lemma 7 asks that the element of the run site has no repetition without an upper bound. Here it can have
them, one inside another to any depth. The lemma is shown from the inside out: it bounds the evaluations of
each scope of the body at each position, whatever contains it.

*Proof.* A **scope** is the body of $\rho$ or the element of a repetition without an upper bound in it.
Below, the evaluations of a scope at $q$ with $\nu$ are those that the whole parse makes while the variables
that $\rho$ reads have the values $\nu$, in both lookahead states and in $\rho$ and its value-free twin
alike.

**What an evaluation does is fixed by its start and the values.** $\rho$ calls no rule, binds no variable
and has no action or recovery. So the variables keep the values $\nu$ during an evaluation of $\rho$. A
predicate of a scope reads variables and the captures of its own scope alone, since a
[capture](../language/parser-expressions.md#capture) is not visible in the element of a repetition below it.
By Lemma 1 for the run sites and Lemma 4 for the scan sites, a walk that takes a record ends where the walk
that evaluates its iterations ends. So for a scope that is evaluated at $q$ with $\nu$, whether it matches,
where it ends, what its captures span, what its predicates answer, and which walks it makes from which
starts are functions of $q$, $\nu$ and the input alone, by induction on the depth of the scopes in it. An
expression inside a scope can do different things at one position, since a predicate after a capture can
read where the capture began; the scope as a whole cannot. The evaluations of a scope at $q$ with $\nu$ can
differ in the values that they build, in the expectations, which a lookahead silences, and in the iterations
that records answer.

**What a predicate costs.** Let $\pi$ be a predicate of $\rho$. It is a constant number of operations on
literals, values of variables and lengths of captures. A capture of $\rho$ is a node, a list of nodes or
`nil`, and not a string: $\rho$ has no action and calls no rule, so nothing in it gives a string value. The
length of such a capture costs a constant and counts no unit ([Compute
Units](../runtime/parsing.md#compute-units)), however far it spans. So an evaluation of $\pi$ takes a
constant number of steps and costs at most a constant times $L + 1$. An operation on the value of a variable
is a copying operation, whose operands have a size of at most a constant times $L + 1$ by the definition of
$L$, or a comparison with a literal, which costs a constant ([Cost](../runtime/parsing.md#cost)), or one
that costs a constant whatever the value. So a long value that no operation copies and no lookup compares
adds nothing, in $L$ or in the cost. This holds at each evaluation of $\pi$, in every
iteration again: a scope evaluates each of its predicates at most a constant number of times, and what that
adds up to is counted below with the evaluations of the scope. The records do not lower the cost of $\pi$,
and need not. Any other read of a capture would break this: the text of a capture costs its length in a
stream, and `text($x) + "."` builds a string of that length anywhere, at each evaluation from one start.

**Walks from one start.** Let $\sigma$ be a run site in the body of $\rho$ with the element $e$ and the
minimum $m$, and let $B_\sigma = \max(c_{\mathrm{hot}}, m + 1)$. Let $s$ be a start, $s = r_0 < r_1 < \dots$
the positions that a walk from $s$ with the values $\nu$ and without records visits and $t$ its end. These
are functions of $s$ and $\nu$. Claim: at most ten walks of $\sigma$ from $s$ with $\nu$ in the parse are
not of the following kind, five in each lookahead state. Each other walk evaluates $e$ at most $B_\sigma$
times, only at positions among $r_0, \dots, r_{B_\sigma - 1}$ and at most once at each, and copies fewer
than $c_{\mathrm{hot}}$ elements of a record behind its own.

$e$ calls no rule, so no walk of $\sigma$ begins inside an iteration of $\sigma$: the slots and the hot
state of $\sigma$ do not change during an iteration of its own walks, whatever the sites inside $e$ do. In
the four cases "walk from $s$" means one with $\nu$. The key of $\sigma$ is a set of variables that $\rho$
reads, since $e$ binds none and calls no rule. So all the visits of a walk have one key, which $\nu$ fixes,
and walks with $\nu$ find each other's records ([Setting](#setting), *Keys*).

1. The walk is short: $t - s < c_{\mathrm{hot}}$. Each iteration but the last one consumes input,
   so every walk from $s$ evaluates $e$ at most $t - s + 1 \le c_{\mathrm{hot}}$ times. The rest that a
   record gives it has at most $t - s$ elements that consumed input and one that did not. This holds
   for a walk of length $0$ whose only iteration examines far and fails.
2. The walk falls short of its minimum. Every walk from $s$ then does so. A walk looks a slot up only
   after $m$ iterations ([Lemma 1](#lemma-1-exactness)), so it takes no record, and it evaluates $e$ at
   most $m$ times.
3. The walk ends at $r_m$ or before, with its minimum reached. It evaluates $e$ at most $m + 1$
   times.
4. Otherwise $t - s \ge c_{\mathrm{hot}}$ and $t > r_m$. As in the proof of Lemma 7, at most two walks from
   $s$ in a lookahead state find the site not hot. This holds whatever walks with other values come between:
   the furthest end only grows, and the site stays hot once it is. Of the others, at most one finds the slot
   of $r_m$ fresh, and marks it when it moves past $r_m$, which it does since $t > r_m$. Every later one
   finds the slot visited or recorded when it reaches $r_m$, after its first $m$ iterations. A walk with
   other values may have marked the slot before any of them, and then none finds it fresh. If the slot holds
   a record for the key and the kind of the walk, the walk takes it; a record under another key is neither
   found nor replaced. Otherwise the walk records from there on at the latest, and when it ends it stores a
   record for $r_m$, which serves every later walk of its kind: at most one walk of each kind finds none.
   That makes five. Each other walk evaluates $e$ at $r_0, \dots, r_{m-1}$ and takes the record of $r_m$. If
   $m = 0$ it has no elements of its own, so its list is the recorded one, shared without a copy. If $m > 0$
   the walk builds no list, by the definition of a covered rule, as shown below: nothing is copied.

In case 4 a minimum above $0$ is no obstacle, because the record of $r_m$ says how the rest of the
walk goes, not how many iterations came before it: the walk that takes it has matched $m$ iterations
itself, so it has reached its minimum, and with no list no step reads the number of the iterations
that the record answers. With a list, the walk copies the rest of the recorded list each time, as
after Lemma 7.

A site with $m > 0$ builds no list for this reason. By the definition it stands in the expression of an
`#atomic`, a discard, a negative lookahead or a [value-free](../runtime/parsing.md#evaluations-of-rules)
positive lookahead, one with no capture outside its nested repetitions, with no capture between the two.
None of these uses the values of its expression, and below them only a capture, a recovery or a `#stream`
could ask for a value again, a predicate only through a capture: a sequence, a choice, an option, a
repetition, a label and a further construct of these four kinds pass on that no value is used, and so does a
positive lookahead that is not value-free. A capture in a nested repetition of a value-free lookahead is
read in its iteration alone, so it asks for the value of what it captures and of nothing beside it. A
capture between is excluded, in a repetition too, and $\rho$ has no `#recover`, no `#stream` and no action.
A predicate reads nothing of the match but captures. A positive lookahead that is not value-free is no such
place by itself: where the value of the body around it is used, it builds the values of its whole
expression. In `&(x:"q" ("a" / "-")+) "q"` the repetition builds its list, though the capture does not hold
it, and each later walk copies the rest of the recorded list.

**Costly evaluations.** For each scope $x$ of $\rho$ there are constants $N_x$ and $D_x$ such that, at each
position $q$ and for each $\nu$, at most $N_x$ evaluations of $x$ in the parse take more than $D_x$ steps or
cost more than $D_x (L + 1)$. The proof is by induction on the number of scopes inside $x$.

An evaluation of $x$ at $q$ with $\nu$ makes walks of the repetitions without an upper bound that stand in
$x$ and in no scope inside it. Their number is at most $w_x$, the product of the upper bounds of the bounded
repetitions around each, summed over them, and their starts are functions of $q$ and $\nu$. Outside these
walks the evaluation is a finite expression, with the predicates of the scope, so it takes at most $c_x$
steps and costs at most $c_x (L + 1)$, with $c_x$ a constant of the grammar.

- A walk of a scan site. By Lemma 6, all the walks from one start but twelve, three in each of its four
  modes, cost at most $\max(T + 3, m + 2)$, with $m$ the minimum of the site. The site reads no variable, so
  this holds of the walks with all values together.
- A walk of a run site $\sigma$ with the element $e$. By the claim, every walk from one start with $\nu$ but
  ten evaluates $e$ at most once at each of $B_\sigma$ positions that the start and $\nu$ fix. By the
  induction hypothesis at most $N_e$ evaluations of $e$ with $\nu$ at each of these positions are above
  $D_e$. So all but $10 + B_\sigma N_e$ of the walks make only evaluations of $e$ within $D_e$. With (R3) of
  the [linear-cost proof](linear-cost.md#setting) for the steps outside the iterations, such a walk takes at
  most $D_\sigma = B_\sigma (D_e + c_R) + c_R + c_{\mathrm{hot}}$ steps and costs at most $D_\sigma (L +
  1)$, its key included.

So $N_x$ is the sum of these numbers, $12$ or $10 + B_\sigma N_e$, over the at most $w_x$ walks, and $D_x$
is $c_x$ plus the sum of the bounds of the walks. For a scope with no repetition without an upper bound,
$N_x = 0$. An evaluation of a call of $\rho$ at $p$ is one of the body at $p$, with at most a constant for
the call, which gives $N$ and $D$.

**Against the first evaluation without records.** Let $F_x(q)$ be what an evaluation of the scope $x$ at $q$
with $\nu$ costs without records, the greater of the two with and without values. The two differ by at most
a constant factor, since $\rho$ has no action and each step of an evaluation builds at most a constant
number of nodes and list elements. With records, an evaluation of $x$ at $q$ with $\nu$ costs at most $A_x
(F_x(q) + 1)$, the keys left out, by induction on the scopes inside $x$. For a walk of a scan site this is
Lemma 5. A walk of a run site evaluates some of the iterations that the walk without records evaluates, each
at most $A_e$ times its cost and one more, with at most $c_R$ steps for each and $c_R$ besides, and it
copies at most one element for each iteration that a record answers, each of which costs at least one step
without records. What stands outside the walks is evaluated as without records, its predicates on the same
values. The same holds of the steps, with a hash and a comparison of a key counted as steps. By (R3) of the
linear-cost proof a walk of a site that is not free of the environment hashes and compares values of its key
at most a constant number of times, and a constant number more for each iteration that it evaluates, each at
a cost of at most $L + 1$. This gives $A$. $\square$

**The key of a walk.** A walk of a run site that is not free of the environment counts one unit for each
variable of its key and one for each byte of each string value among them, once, when it starts ([Compute
Units](../runtime/parsing.md#compute-units)), since the element of a covered rule binds no variable. A
lookup compares the values of a constant number of records, whatever the number of combinations at the
position, and a store keeps the strings that the variables hold and copies none. The units that count the
building of a string by its length do not pay for this: one assignment can stand before any number of walks.
So the keys have a bound of their own. In an evaluation that is not costly they are in $D (L + 1)$. In the
others they cost a constant times $L + 1$ for each step, and Lemma 17 of the linear-cost proof counts them
over the parse, with those of all the other walks, in its parts 2 and 3: at most a constant times $L + 1$
for each activation, which is the factor $K (L + 1) \hat{n}$ of its theorem.

**How many combinations.** Without the records, a parse would store the long evaluations of $\rho$ as
threshold entries under the start and the values of the same variables ([Threshold
Entries](../runtime/parsing.md#threshold-entries)). With either, at each start and for each combination a
constant number of evaluations are costly, and the others cost at most a constant times $L + 1$. So the
number of combinations enters both bounds as the same factor, the $K$ of the linear-cost theorem, and what a
parse with the entries is shown to cost, one without them is shown to cost too, with other constants.
Neither bounds $K$. In `e = "(" {v := v + 1} e? (w ")")?` with an `int` variable `v`, on `(` $n$ times and
`ab` $n$ times, each of the $n$ levels calls `w` at the one position behind the last `(`, each with its own
value of `v`, so $K = n$. With `w = ("ab" {v > 0})*`, whose element reads `v`, each of the $n$ values has
its costly walk of $n$ iterations, and with entries its long evaluation. With `w = ("ab")* {v > 0}` the
entries still ask for one long evaluation for each value. The site is free of the environment, so its
records serve all the values, and at most ten walks are costly in all.

**Records that are dropped, and Documents.** The shared hot state and marks of a site serve all the values,
and the claim uses of them only that the site stays hot and that a slot never returns from visited to fresh
while a walk can still start there. In a stream and in a parse from a reader, a drop removes the slots and
the records of the positions before the input that is given up, where no later walk starts, and leaves the
hot state (*When the records are not there* below). No edit comes between two walks of a parse, and the hot
state, the marks and the records last for one parse: the next parse of a Document starts with none of them,
for any value. What the runs that a Document carries do is no part of this lemma, which leaves out resumed
repetitions; for a rule that reads a variable, the [linear-cost proof](linear-cost.md#setting) claims
nothing in a Document but what it claims of a threshold rule.

For a rule in which no repetition without an upper bound holds another, $N$ is $12$ for each walk of a
scan site and $10$ for each walk of a run site that one evaluation makes. A run site that holds others
adds $B_\sigma$ times what its element adds.

**Rules that build a list, evaluated without a value.** A **list rule** is a rule that calls no rule,
is not covered by records, and would be if every run site were admitted whatever its minimum, and in
whose body no capture contains a run site with a minimum above $0$. So its one fault is a list, as in
`("a" / "-")+` and in `&(x:"q" (!"*/" .)+) "q"`, whose capture stands beside the repetition. It has no
action, no `#stream` and no operators, and a rule that calls no rule is on no left-recursion cycle, so
it has a value-free twin. The lemma holds of a list rule $\rho$ with "evaluations of the twin of
$\rho$" in place of "evaluations of $\rho$". Of the evaluations of $\rho$ itself it does not hold.

For the twin the proof is the one above, with the walks and the evaluations of expressions read as
those that evaluations of the twin make. What the walks of $\rho$ itself do to the slots only makes a
later walk find a site hot, a slot visited or a record stored sooner. In case 4 a walk with $m > 0$
builds no list because the twin uses the value of nothing outside its captures, and no capture
contains the site; the definition of a covered rule is used for nothing else there. For $\rho$ itself, a
walk that takes a record after $m > 0$ iterations copies the rest of the recorded list, so each of its
evaluations at one start costs as much as the list is long. A rule with a capture around such a
site builds the list in its twin too, and is no list rule.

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
  ([Results that are stored](../runtime/documents.md#reuse-model)), and a lookup finds the entry of its
  key whatever else stands at the position. So for a rule that reads no variable, in one parse at most one
  evaluation of each completes
  from a start in each lookahead state, whether it resumes a repetition or not. The records bound the
  evaluations of such a rule without the entries too, as *Resumed repetitions in a rule that calls no rule* in the
  [Setting](linear-cost.md#setting) of the linear-cost proof shows.
