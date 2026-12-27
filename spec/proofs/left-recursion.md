# Left-Recursion Growth

Arata Furukawa · Last revised 2026-12-28

This proof shows that the growth of a left-recursive rule at a position ends,
after a number of steps that the input it consumes bounds, and that its result
is unique: a growth with a given key, start state and context has one result,
which every parse gives, with or without
[memoization](../runtime/parsing.md#memoization), in a parse with or without insertion
of [`#missing`](../language/pragmas.md#missing) tokens that no limit stops. It covers a growth of
one leader, growths of several leaders of one cycle that are open at the same
position, the members of a cycle that are not leaders, and the dependency memo
that [Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)
describes, with its jumps over runs of steps. The definitions are those of the
[Memoization proof](memoization.md#setting), which this proof extends, and its
scope carries over: the proof covers parses with and without insertion of
[`#missing`](../language/pragmas.md#missing) tokens. A parser that does not memoize a call in a context
evaluates it, as [Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)
allows; that is a subset of what $\mathcal{M}$ may do, so the proof covers it.

## Definitions From the Specification

The proof cites the following and the rules of [Growth Rules](#growth-rules), and no
other rule about growth.

- **(G1) Growing a seed.**
  [Left Recursion](../language/parser-expressions.md#left-recursion), steps 1
  and 2. While a leader $L$ is evaluated at $p$, a call of $L$ at $p$ fails.
  If the body then fails, the call fails. Otherwise its value is the current
  result, the body is evaluated again with calls of $L$ at $p$ succeeding with
  the current result, and a body that succeeds and ends farther than the
  current result becomes the current result, until one does not. Then the
  current result is the value of the call. A call at $p$ reads the current
  result whatever the values of the variables that $L$ reads. The calls of
  $L$ at $p$ here are those of one growth, as (A4) tells growths apart. The
  evaluation of the body that ends the growth leaves only what it recorded and
  examined: its value, its captures, its bindings and the errors recovered in it
  are dropped, its farthest failure and expected items stay recorded, and the
  input that it examined counts as examined by the call.
- **(G2) Cycles.** The same section: in an indirect left recursion one rule of
  the cycle is grown and the others are evaluated again in each iteration. A
  left-recursion cycle is a set of rules that call one another before
  consuming input, as static analysis finds them.
- **(G3) Left calls and leaders.**
  [Conditions for Linear
  Cost](../runtime/parsing.md#conditions-for-linear-cost):
  a left call is a call of a rule of a cycle, in the body of a rule of the same
  cycle, that can run before the body consumes input. The rules that grow are
  the leaders, fixed by the grammar: while some cycle of left calls passes
  through no leader, the rule declared first among the rules on such cycles
  becomes a leader. Given the graph of left calls, the leaders depend on
  declaration order only.
- **(G4) Termination.** [Termination](../runtime/parsing.md#termination): a
  call of a leader where it grows reads its current result, of the growth
  that (A4) gives it; a repetition stops at the first iteration that consumes no
  input; a recovery applies only when its skip expression consumes input;
  actions have no recursion. In an Operators Rule an infix operator applied
  without consuming input ends the expression, and the right operand of an
  operator part that consumed no input does not apply such a part itself until
  it has consumed input ([Termination](termination.md#evaluation), (E9)).
  [Parsing Rules](../language/operators-rule.md#parsing-rules) of the Operators
  Rule add that a prefix or postfix operator part that matches the empty string
  is not a candidate, and that an operator whose right operand cannot be parsed
  is not applied, so that its expression ends before it, fails, or, for a prefix
  operator, tries the operand lines at the same position.
- **(G5) Steps and contexts.**
  [Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules): a
  growing rule evaluates its body once for each step, and the number of steps
  is at most two more than the length of the input it consumes. Only the
  growths of the rule's own cycle form the context of a call. A leader that
  grows where another growth of its cycle is in progress grows again in each
  context in which it is called there, unless the call reuses a memoized
  result or a result kept in a context of the same growths; a step of such a growth may reuse an
  earlier step under the same condition, and a run of steps that read no other
  growing result may be taken at once.
- **(G6) Growth with insertion.** [`#missing`](../language/pragmas.md#missing):
  in a parse that inserts missing tokens, a current result keeps the
  insertions of its step. Every step of a growth starts on the insertion path
  that the call of the leader started with. A call that takes the current
  result records its insertions on the path again, and the call that grew
  records those of its result when the growth ends. The insertions of the
  step that stopped the growth are dropped, as its recovered errors are. No
  attempt is given back. Inside a lookahead and inside the `skip` of an
  Operators Rule no literal inserts, and a call there of an inserting leader
  reads a growth that began outside only while its current result holds no
  insertion (A4), so a lookahead reads no current result that holds an
  insertion.

## Setting

Fix a grammar, a start rule, an input of length $n$ and a position unit. The
reference parse $\mathcal{R}$ and the memoized parse $\mathcal{M}$ are those of
the Memoization proof, with its outcomes $\omega = (s, q, v, \varepsilon, o)$,
its growths, current results, contexts $\Gamma$ and present sets. No compute
limit, memory limit, nesting limit or cancellation stops the parse; the limit
of missing tokens is treated in the next paragraph.

**Insertion.** In a parse with insertion, the insertion state, the events and
the inserting rules are those of the
[Memoization proof](memoization.md#setting): the state of a call includes the
insertion path, the activation and the label, and an outcome includes the
events that the evaluation appends to the path. Write $\lambda$ for the
lookahead state of that proof: $\lambda = 1$ inside a lookahead and inside
the `skip` of an Operators Rule, where no literal inserts (G6), and
$\lambda = 0$ elsewhere. Whether a literal inserts depends on $\lambda$
(Memoization, (A4)), so the outcome of a call of an inserting rule depends on
it, and $\lambda$ is part of the state of such a call. The outcome of a call
of a rule that is not inserting depends on $\lambda$ only as Memoization
[Lemma 1](memoization.md#lemma-1-context) says: its outcomes in the two
states agree. The left calls, the cycles and
the leaders are those of the analysis with insertion, in which a `#missing`
literal may consume no input
([Left Recursion](../language/parser-expressions.md#left-recursion)).
$\mathcal{M}$ answers no call and no step of an inserting rule from what it
stored, which is condition (N) of that proof. A parse that the limit of
missing tokens stops makes the evaluations of this proof up to the insertion
that passes the limit, the same one in $\mathcal{R}$ and in $\mathcal{M}$
([Memoization](memoization.md#theorem-memoization-never-changes-the-result)),
so the bounds below hold for it and the theorem on the result is about the
parses that the limit does not stop.

**The graph of calls before input.** Let $G$ be the graph whose nodes are the
rules and which has an edge $A \to B$ for each call of $B$ in the body of $A$
that the analysis of
[Left Recursion](../language/parser-expressions.md#left-recursion) finds as a
call that may run before consuming input, whether or not $A$ and $B$ are on a
cycle. The rules of a cycle of $G$ call one another before consuming input,
so they are on one left-recursion cycle (G2), and the edges of the cycle are
left calls (G3). Let $\Lambda$ be the set of leaders and $R$ the number of
rules.

**Keys.** A growth is open for a key $\kappa = (L, \ell)$ of a leader $L$ and a
binding level $\ell$, where $\ell$ is none or the level of a
`level(L, name)` call. With the position of the growth, this is the identity
of the growth in the Memoization proof, for a parse without insertion; it is
written $\kappa$ here and is not
the key of a memo entry. The grammar has finitely many levels, so the set $K$
of keys has at most $N = |\Lambda| \cdot (1 + \text{levels})$ elements. A call
reads the current result of the open growth of its own key at its position.

In a parse with insertion, the key of an inserting leader also holds the
state $\lambda$ of the call, $\kappa = (L, \ell, \lambda)$
([Growths of Left Recursion](../runtime/parsing.md#growths-of-left-recursion)):
a call at $\lambda = 1$ of an inserting leader with no open growth of its own
key reads the growth of $(L, \ell, 0)$ at its position while the current result
of that growth holds no insertion ([Memoization](memoization.md#setting)), and
otherwise opens a growth of its own key. A result can hold an insertion and have
no event, so the call asks the former. So a
lookahead reads no current result that holds an insertion, and reads a current
result that holds none as it does without insertion. The call decides by the
current result at the time of the call. A current result changes only between
the steps of its growth, so a later step that puts the first insertion into it
changes what later calls do, not what an earlier call read. Along nested
evaluations $\lambda$ never returns from $1$ to $0$. The set of keys has at most
$N' = 2N$ elements in a parse with insertion; in a parse without insertion let
$N' = N$.

**Growth.** Let a call of $L$ with key $\kappa$ start at $p$ in a state $\sigma$
(the position, variables, captures and cut state that Memoization
[Lemma 1](memoization.md#lemma-1-context) names and, for an inserting leader,
the insertion path, the activation, the label and $\lambda$) and a context
$\Gamma$. For a
result $r$, let $B(r)$ be the outcome of evaluating the body of $L$ at $p$ in
$\sigma$ and $\Gamma$ with the calls that read this growth at $p$ (**Keys**)
answered with $r$, and let $\bot$ be the failure. The **growth** is the sequence

$$r_0 = \bot,\qquad \omega_1 = B(r_0),\qquad \omega_{i+1} = B(r_i)$$

where $r_i = \omega_i$ for $i \ge 1$ as long as $\omega_i$ matches and, for
$i \ge 2$, ends farther than $r_{i-1}$. It stops at the first $\omega_j$ that
fails ($j = 1$) or does not end farther than $r_{j-1}$ ($j \ge 2$), and then
$k = j - 1$ and the result of the call is $r_k$ (the failure if $k = 0$). This
is (G1). Each $\omega_i$ is a **step**, so the growth makes $k + 1$ steps. The
step $\omega_1$ is the **seed**.

The result of the call is the value, end and recovered errors of $r_k$: the
recovered errors of the step that stopped the growth are dropped, and its
farthest failure and examined range are kept, as (G1) states for the
evaluation that ends a growth.

In a parse with insertion each $r_i$ keeps the events that its step appended and
whether it holds an insertion.
Every step is evaluated on the insertion path that the call started with, so
$B(r)$ has that path in its state. A call of $\kappa$ at $p$ that is answered
with $r$ records the events of $r$ on the path again, and the call that grew
records those of $r_k$ when the growth ends; the events of the step that
stopped the growth are dropped with its recovered errors. This is (G6). By (A4) of the Memoization
proof, what recording the events of a result again appends to the path, and
which of the recovered errors of the result it leaves out, depend on those
events and on the path alone.

## Growth Rules

The proof cites the following rules of
[Growths of Left Recursion](../runtime/parsing.md#growths-of-left-recursion),
numbered as the proofs below use them.

- **(A1) Left calls are complete.** Every call that an evaluation makes at the
  position where the body of its rule started is found by the analysis of
  [Left Recursion](../language/parser-expressions.md#left-recursion) as a call
  that may run before consuming input, so each such call is an edge of $G$,
  whether or not it is a call of a rule of the caller's cycle. In a parse with
  insertion the analysis is the one with insertion, which counts a `#missing`
  literal as an expression that may consume no input, so a call that follows an
  insertion at the start of a body is found too.
- **(A2) Leaders cut every cycle.** Every cycle of left calls passes through a
  leader. Every cycle of $G$ is a cycle of left calls, by the definition of
  $G$, so it passes through a leader.
- **(A3) Positions do not decrease.** A call is made at a position that is not
  before the start of the body that contains it. Memoization Lemma 2 takes the
  same.
- **(A4) Growths are keyed per level.** A call reads the current result of a
  growth only if it has the same leader and the same binding level and, in a
  parse with insertion for an inserting leader, was made in the same lookahead
  state as the call that opened the growth (both inside a lookahead or the
  `skip` of an Operators Rule, or both outside), or was made inside one, the
  opening call outside, while no growth of the leader and level opened inside
  one is open and the current result holds no insertion.
- **(A5) Runs taken at once consist of steps that adopted their result.**
  A run of steps that (G5) allows to be taken at once contains only steps
  whose result became the current result. The step that stops a growth is
  evaluated, or answered from a memoized step, singly.
- **(A6) A leader always grows.** A leader is memoized whatever the number of
  places that call it, so a call of a leader whose result at the position is
  not yet in the memo grows there.

## Lemma 1 (Chains at One Position)

Let a **chain** be calls $c_1, \dots, c_m$ in $\mathcal{R}$ where each $c_{j+1}$
is made within the evaluation of $c_j$, at the position where the body of $c_j$
started. Then $m \le B$, a number that depends only on the grammar and on
whether the parse inserts: $B = (N' + 1) \cdot R + N' + 1$, which is
$(N + 1) \cdot R + N + 1$ in a parse without insertion and
$(2N + 1) \cdot R + 2N + 1$ in a parse with it.

*Proof.* Let $p$ be the position of the chain. A call on the way from $c_j$
to $c_{j+1}$, made within $c_j$ and containing $c_{j+1}$, starts at $p$: not
before, since it is made within $c_j$, and not after, since $c_{j+1}$ is made
within it (A3). Adding these calls gives a chain that is at least as long, in
which each $c_{j+1}$ is made by the body of $c_j$ itself and not within
another call, so assume this of the chain. By (A1) each pair $c_j, c_{j+1}$ is
then an edge of $G$, whatever the cycles of the two rules, so the rules of the
chain form a walk in $G$. [Lemma 6 of the Termination
proof](termination.md#lemma-6-calls-at-one-position) counts the calls on the
stack at one position in the same way. A call of a leader that reads a growth
open at that position (**Keys**) is answered with the current result (G1) and
makes no further call, so it can only be the last call of the chain. Every other
call of a leader opens a growth of its key, which stays open until the call
ends, so no key occurs twice among those calls: at most $N'$ calls of the chain
are calls of leaders that evaluate a body. Remove them from the walk. The pieces
that remain are walks in $G$ without its leaders, which has no cycle by (A2), so
no rule repeats in a piece and a piece has at most $R$ calls. There are at most
$N' + 1$ pieces. Counting the removed calls and a last call that reads a seed,
$m \le (N' + 1) R + N' + 1$.

With insertion the walk is one of the graph of the analysis with insertion
(A1). A call at $\lambda = 1$ of an inserting leader whose growth is open only
with $\lambda = 0$ either reads that growth, when its current result holds no
insertion, and is then the last call, or opens the growth of another key. The
calls of a chain are nested and $\lambda$ never returns to $0$ along them, so
that key does not occur before it in the chain, and the count of at most one
call for each of the $N'$ keys stands. $\square$

## Lemma 2 (Steps of a Growth)

A growth makes at most $e - p + 2$ steps, where $e$ is the end of its result and
$p$ the position of the call, and so at most $n - p + 2$ steps, whatever the
step evaluations do.

*Proof.* If $k = 0$ the growth makes one step, and $e = p$. Otherwise
$r_1 = \omega_1$ matches, so its end $e_1 \ge p$, and for $i \ge 2$ the end
$e_i$ of $r_i$ is greater than $e_{i-1}$, so $e_i \ge p + i - 1$. The result
is $r_k$ with $e = e_k \ge p + k - 1$, so $k + 1 \le e - p + 2$. Every end is
at most $n$. The argument reads only the ends of the adopted results, so it
holds with insertion: a seed that inserts is adopted if it matches, as any
seed is, and a later step that inserts is adopted only if it ends farther
than the current result, as any later step is (G1). $\square$

This is the bound of (G5): at most two more than the length consumed. Both
bounds count the steps that the growth makes, whether $\mathcal{R}$ evaluates
them or $\mathcal{M}$ takes some from the memo.

## Lemma 3 (Termination of Evaluation)

In $\mathcal{R}$ every evaluation of an expression and of a call ends, for an
input of finite length.

*Proof.* By induction on the pair $(n - p, B - m)$ in lexicographic order,
where $p$ is the position where the evaluation starts, and $m$ is the length of
the chain, of the calls made at one position as in Lemma 1, that ends in the
evaluation. By Lemma 1, $B - m \ge 0$.

A body is a finite expression or an Operators Rule expression. An evaluation
of a finite expression ends if every call and every iteration in it ends. A
repetition has at most $n - p + 1$ iterations,
because it stops at the first iteration that consumes no input (G4), and an
action ends because it has no recursion (G4). A call made at a position
$p' > p$ has $n - p' < n - p$. By (A3) no call is made at $p' < p$. A call
made at $p$ is the next call of the chain, with $m + 1$. By the induction
hypothesis these calls end. A call of a leader that reads an open growth is
answered at once (G4). A call that opens a growth makes at most $n - p + 2$
steps (Lemma 2); each is the evaluation of the body of the call, whose calls at
$p$ extend the chain by one and whose calls at later positions are smaller in
the first component, so each step ends.

An evaluation of an Operators Rule expression that starts at $p$ evaluates
its lines, each a finite expression, at positions at or after $p$ (A3), and a
right operand is not a call: it is a **level** of the same evaluation, which
evaluates the lines again, so the chain is as long inside it. Each evaluation
of a line ends by the argument above, its calls at $p$ extending the chain and
its calls at later positions being smaller. It remains to show that the
evaluation makes finitely many of them, by (G4).

- *A level has finitely many rounds.* A level evaluates the `skip`, the prefix
  parts and the operand lines at its start, each at most once: the operand
  lines are tried after the prefix parts, when no prefix operator is applied.
  It then repeats a round: the `skip` and each infix and postfix part once at
  the position that it has reached, and the application of the selected part.
  A postfix part that is applied consumed input, since one that matches the
  empty string is not a candidate. An infix part that is applied with its
  right operand consumed input, or ends the expression. A part that is not
  applied ends the level or fails it. So the positions of the rounds of a
  level increase, and a level has at most $n - p + 2$ rounds.
- *Levels nest finitely deep.* The right operand of a prefix part starts after
  the part, which consumed input, so it starts after its level does. The right
  operand of an infix part starts where the part ended, at or after the start
  of its level, and at that start only if the operand, the `skip` and the part
  consumed nothing. Such a right operand applies no infix part without
  consuming input until it has consumed input, so every right operand inside
  it follows a part that consumed input, or a round at a later position, and
  starts after it does. So along the levels nested in one another the starts
  do not decrease and no start occurs three times, and at most $2(n - p + 1)$
  levels are nested.

A round parses at most one right operand and the start of a level at most
one, so a level has finitely many levels directly inside it; with the bound
on the nesting, the evaluation has finitely many levels, each with finitely
many rounds, and it ends. [Lemmas 7 and 8 of the Termination
proof](termination.md#lemma-7-depth) count the same levels and rounds.

With insertion, a `#missing` literal that inserts is one step that makes no
call, and recording the events of a result again is a finite pass over them.
A repetition still stops at the first iteration that consumes no input,
whether or not the iteration inserted
([`#missing`](../language/pragmas.md#missing)), so it has at most $n - p + 1$
iterations, and the analysis with insertion gives (A1) and Lemma 1 for the
calls made after an insertion. An operator that is inserted consumes no input,
and (E9) bounds it as it bounds every part that consumes none. The induction is
otherwise unchanged. It does not use the rule that a site inserts once for an
activation and a position: that rule bounds the attempts, not the evaluations.
$\square$

## Theorem 1 (Growth Terminates)

Every growth ends, in $\mathcal{R}$ and in $\mathcal{M}$, after at most
$e - p + 2$ steps. $\mathcal{M}$ evaluates the bodies of at most those steps.

*Proof.* For $\mathcal{R}$ this is Lemmas 2 and 3. $\mathcal{M}$ differs only
by answering a call, a step or a run of steps from what it stored, and each
such answer is a finite lookup (a hash or a scan of an entry chain) that makes
no call. Where $\mathcal{M}$ evaluates a body, the evaluation is nested in the
same calls as in $\mathcal{R}$, so the induction of Lemma 3 holds for
$\mathcal{M}$ with the same measure, taking the growths that end as given.
Each pass of the loop of a growth in $\mathcal{M}$ evaluates one step, answers
one from a memoized step, or takes a run. A step that does not end farther than
the current result stops the growth. Any other step, and by (A5) a run of
$m \ge 1$ steps, moves the current result strictly farther, and an end is at
most $n$. So the loop has at most $n - p + 2$ passes, and at most $e - p + 2$
where $e$ is the end of its result, by the argument of Lemma 2. In a parse
with insertion $\mathcal{M}$ evaluates every step of an inserting leader (N),
so each pass of such a growth evaluates one step, and the same count holds.
$\square$

## Theorem 2 (Unique Result)

Let a call of a leader with key $\kappa$ start at $p$ in a state $\sigma$ and a
context $\Gamma$. There is exactly one growth $r_0, \dots, r_k$ for it, which
is a function of $\kappa$, $\sigma$, $\Gamma$ and the current results in
$\Gamma$ alone, where for an inserting leader $\sigma$ includes the
insertion state and $\lambda$, and a current result its events.
$\mathcal{M}$ passes through the same current results, in the same order,
with the same $k$, however it chooses what to store and reuse; in lookahead
state $1$ its current results agree with them, as (I1) of the
[Memoization theorem](memoization.md#theorem-memoization-never-changes-the-result)
allows there, and hold the same events. The growths of a leader that is not
inserting in the two lookahead states have results that agree (Memoization
Lemma 1). No such relation holds for an inserting leader, whose growth at
$\lambda = 1$ inserts nothing: its result is a function of a state that
includes $\lambda$, and the two parses are compared in the same $\lambda$.

*Proof.* **The growth is a function.** Let a call $c$ at $p$ be at chain
length $m$ (Lemma 1). Its context is the sequence of the open growths at $p$ of
the cycle of its rule, each with its leader's key and current result (G5);
by Memoization Lemma 2 it reads no other open growth, so a call in another
cycle gets only the growths of its own cycle. Define the outcome of $c$ by
recursion on $(n - p, B - m)$, the measure of Lemma 3. The outcome $B(r)$ of
a body evaluation is determined by $\sigma$, by the calls it makes at later
positions, which have a smaller first component and depend on their own keys
and states only (Memoization Lemma 1 for a rule that is not inserting; for
an inserting rule, see below), and by its calls at $p$, which have chain length
$m + 1$ and so a smaller second component. This holds of the body of an
Operators Rule as well: its levels are part of the one body evaluation and make
finitely many evaluations of its lines (Lemma 3), each determined in the same
way. A call at $p$ is one
of

1. a call of a leader that reads a growth open at $p$ in the cycle of the rule
   (**Keys**): answered with the current result of that growth, which is $r$ for
   the growth of $\kappa$ and is given in the context for another;
2. a call of a leader $L'$ that reads no open growth: it starts a growth whose
   context is the growths of the cycle of $L'$ among those open at $p$,
   that is, the context of the caller with $(\kappa, r)$ added if $L'$ is in
   the cycle of $L$, and the growths of its own cycle otherwise;
3. a call of a rule that is not a leader: it evaluates its body in the context
   of the growths of its own cycle, again with $(\kappa, r)$ added if it is in
   the cycle of $L$.

In cases 2 and 3 the callee has a smaller measure, so by the recursion its
outcome is a function of its key, its state and its context. By Lemma 2 a
growth makes at most $n - p + 2$ steps, each a body evaluation of a smaller
measure, so each growth is defined. So $B(r)$ is a function of $\sigma$, the
context, $\kappa$ and $r$, and so are the sequence and $k$: (G1) computes each
$r_{i+1}$ from $r_i$ alone. Keys are distinct on a chain (Lemma 1), so a
context has at most $N'$ growths.

In a parse with insertion the same recursion defines the outcome with its
events. For an inserting rule the insertion path, the activation, the label
and $\lambda$ are part of $\sigma$, and each step of a body that reads or
changes them does so as a function of them (Memoization, (A4)): a `#missing`
literal inserts or not and appends its event, a lookahead and a `skip`
evaluate their parts at $\lambda = 1$, a call of case 1 records the events
of the current result that answers it, and a growth of case 2 starts each
step on the path of its call and records the events of its result at its end
(G6). Which of the cases 1 and 2 a call of a leader is depends on its key and,
for an inserting leader at $\lambda = 1$, on whether a current result in the
context holds an insertion; $\lambda$ is part of the state of the caller, so the
case is a
function of that state and the context. A call at a later position is a function
of its key and state. For a rule that is not inserting this is Memoization Lemma
1, which that proof states for such rules only, and the call reads no insertion
state ([Rules That Do Not Insert](memoization.md#rules-that-do-not-insert)). For
an inserting rule it is this recursion, with the insertion state and $\lambda$
in the state: the call has a smaller first component. So $B(r)$, with the events
that it appends and whether its result holds an insertion, is a function of
$\sigma$, the context, $\kappa$ and $r$.

Several leaders of one cycle at $p$ give nested growths. The growth of $L'$ in
step $i$ of the growth of $L$ reads $r_{i-1}$ and so can be a different
function of its start in each step; it is not shared between steps, which is
(G5) "grows again in each context", except where a call reuses a memoized
result or a result kept in a context of the same growths. A memoized result
answers the call only if the present set of the call, the identities of the
growths of its cycle open at $p$, is contained in the present set of the
entry, by (C) of the Memoization proof; the entry is sound, which includes
that each identity of its present set is in the present set of a call of its
key that reads no growth open at its start, so the call reads no growth open
at its start either, and the entry holds what it grows to ([Lemma 3 of the
Memoization proof](memoization.md#lemma-3-answering-from-a-sound-entry)). A
kept result answers it only with the same present set, each growth that the
result read open with an equal current result, and each observed lookahead
with the same observation, and is then what it grows to ([Lemma
4](memoization.md#lemma-4-answering-from-a-dependent-result)). Its result is
determined as above.

**$\mathcal{M}$ passes through the same results.** By induction on the steps
of the growth, $\mathcal{M}$ and $\mathcal{R}$ have the same current result
$r_{i-1}$ before step $i$, or in lookahead state $1$ current results that
agree. Suppose they do. Below, "the outcome of $B(r_{i-1})$" means that outcome
in state $0$ and one that agrees with it in state $1$. The step is one of:

- *Evaluated.* The body evaluation in $\mathcal{M}$ has the outcome of
  $B(r_{i-1})$ by the Memoization theorem, item 5 (its nested evaluations
  satisfy (I1)).
- *Answered from a memoized step.* $\mathcal{M}$ takes it under the conditions
  of (D) of the Memoization proof, with the same present set, the same set of
  growth identities, and each growth that the step read open with an equal
  current result, and each observed lookahead with the same observation. By Memoization Lemma 4 the outcome is
  that of $B(r_{i-1})$: equal to it in state $0$, and in state $1$ one that
  agrees with it.
- *Taken in a run.* $\mathcal{M}$ takes steps $i, \dots, i + m - 1$ at once from
  a current result equal to $r_{i-1}$, with the observations of their
  lookaheads unchanged. By the Memoization theorem, item 4, the run has the
  outcomes of the steps $B(r_{i-1}), \dots$. By (A5) each of them adopted its
  result, so $\mathcal{M}$'s current result is $r_{i+m-1}$ as in
  $\mathcal{R}$, or agrees with it in state $1$, and the step $i + m$ is next.

In each case the outcome is $\omega_i$, or in state $1$ one that agrees with
it. Agreeing outcomes both match or both fail and end at the same position, so
the decision whether to adopt it (a match that ends farther than $r_{i-1}$) is
the same, and so is the stop. The
two parses stop after $k + 1$ steps with the result $r_k$.

In a parse with insertion, the steps of a leader that is not inserting are
the three cases above, and none of them reads the insertion state or appends
an event ([Rules That Do Not Insert](memoization.md#rules-that-do-not-insert)).
A step of an inserting leader is evaluated, by (N), and its body evaluation
has the outcome of $B(r_{i-1})$ with the same events, by the Memoization
theorem, item 5, whose (I1) includes the insertion state and compares the two
parses in the same lookahead state. So the current results of the two parses
keep the same events and hold an insertion in both or in neither, and by (A4) of
that proof the path is the same in both after each answer with a current result
and at the end of the growth. Both parses also drop the recovered errors of the
step that stopped the growth and keep its farthest failure and its examined
range (G1). $\square$

## Consequences

**The result is the farthest.** The end of the result of a growth is the
greatest end among the outcomes $\omega_1, \dots, \omega_{k+1}$ that match,
because the ends of the adopted results increase and $\omega_{k+1}$ does not
end farther than $r_k$. The growth stops at the first step that does not end
farther than the current result, which is how (G1) ends it.

**Lookaheads under insertion.** The rule of **Keys** for a call at $\lambda =
1$ makes no difference of its own between the parses with and without
insertion. Let a call at $\lambda = 1$ read a growth opened at $\lambda = 0$,
whose current result $r$ then holds no insertion. In a parse with insertion no
growth of the leader and level opened at $\lambda = 1$ is open, or the call
would read that one, and the call is answered with the value, the end and the
recovered errors of $r$ and appends nothing to the path. That is what the call
is given from the same current result in a parse without insertion (G1). This
is a statement about one read, of a leader that grows in both parses. It does
not say that the two parses make the same growths: the analysis with insertion
keeps the leaders of the analysis without it and can add more (G3), and ordered
choice takes an alternative that inserts.

**Memoized members.** A rule of a cycle that is not a leader is evaluated in
the context of the growths open at $p$. By (S) and (C) of the Memoization proof
it is answered from a stored result only if that result read no growth that
was open when it started, so such an answer is the result of evaluating the
member, and by (D) a result that read a growth is reused only under an equal
current result. A member therefore never gives a growth another seed than
evaluating it would. In a parse with insertion a member that is inserting is
answered from no stored result (N), so it is evaluated in every step.

**Several leaders.** A leader that is called at $p$ in a context $\Gamma$ in
which another leader of the cycle grows is a new growth for each context. The
number of nested growths at one position is at most $N'$ (Lemma 1), and each
ends, so a growth in a context ends too. Which rule of a cycle is the leader is
decided by the grammar (G3) and enters the proof as given; this proof does
not show that two choices of leaders give the same results.

**Cost.** A growth of a leader costs one evaluation of its body for each of at
most $e - p + 2$ steps, which is the count that
[Cost](../runtime/parsing.md#cost) uses for a growing left-recursive rule.
