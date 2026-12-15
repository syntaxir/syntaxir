# Reader Input

Arata Furukawa · Last revised 2026-12-31

A parse that reads its input from a reader may drop the input below a
**commit point**, the end of an iteration of a repetition that the compiler
marks as a **commit site**, once no evaluation can read that input again. The
Setting states the conditions that make a repetition a commit site. This
proof shows that under them no evaluation resets below a commit point,
that the later alternatives of a choice on the way to a commit site read only
the offsets that the choice's anchor keeps, and that no text taken after a
commit point begins before it. It covers paths that cross the frames of rule
calls, repetitions whose element has a cut, and paths through discards and
labels. From these it shows the five conditions that the specification puts on
a commit site ([Commit Points](../runtime/parsing.md#commit-points)), and then
the theorem: a reader parse that drops what the specification lets it drop
makes the steps of the parse of its input as a string, and returns what that
parse returns, however the reader splits the input.

**Status.** Proved from the rules of the specification that it cites and the
Termination proof, for parses that no limit, cancellation or read error stops
and that insert no `#missing` token. Lemmas 1 to 5 were checked against the
analysis of the reference compiler and the reader parses of the reference
engine; [Conformance](#conformance) lists what the check found. The lemmas and
the theorem await an independent review.

## Setting

Fix a grammar, a start rule $S$, a position unit, a recording mode and an
input $t$. Three parses are compared:

- the **string parse** $\mathcal{P}$, the parse of $t$ as a string;
- the **keeping parse** $\mathcal{K}$, a reader parse of $t$, whose reader
  splits $t$ into reads in some way, that drops nothing;
- the **reader parse** $\mathcal{R}$, a reader parse of $t$ with the same or
  another split that drops, after each commit point, any part of what (W)
  below lets it drop.

All three run the same program under the same settings and options. A **step**
of a parse is one evaluation step of that program: it examines input, looks up
or stores a memo entry, a first evaluation, a record or a slot, records a
failure, builds a value, takes a text, or records or releases an anchor. The
operations of commit points are steps of all three parses. In $\mathcal{P}$
no frame is committed, so they do nothing; in $\mathcal{K}$ they mark the
commit points and record the anchors, and nothing is dropped.

**Scope.** The proof covers parses without the insertion of
[`#missing`](../language/pragmas.md#missing) tokens, as the
[Memoization](memoization.md) proof does, that run to their end: no limit
stops them (nesting, compute, input or memory), no cancellation stops them and
the reader returns no error but the end of its input. Lemmas 1 to 4 and the
corollary [Calls Below a Commit Point](#corollary-calls-below-a-commit-point)
hold with insertion too, as the text after that corollary shows. *What the Proof
Does Not Show* says what holds of the limits.

The analysed object is the program that the backends run: the Core IR module
of the parse after the Core passes, with the value-free twins of rules, the
inlined calls and the forms that the passes put in place of expressions. The
proof speaks of grammar expressions; each Core form the analysis can see is one
of them, or a form whose evaluation the proof covers as follows.

- A sequence, choice, optional, repetition, capture (of a value or of a text),
  discard, label, lookahead, `#atomic`, `#recover`, `#missing` terminal,
  predicate, binding, cut, `_`, bottom, anchor, literal, class, `.`, call and
  Operators Rule is the expression of that name. A `#stream` repetition is its
  repetition; the delivery of its elements is a commit of its own.
- A twin is a rule: the rule of the same body evaluated without building
  values. It reads the input and fails exactly where its rule does, and its
  calls are calls of a rule, with the frames and conditions of any rule; it
  declares the type of its rule.
- An inlined call evaluates the callee's body in the caller's frame. It is not a
  path node, so it ends a committed path; its first characters are those of
  the rule and of its body.
- A guard of an alternative skips the alternative where its evaluation would
  fail at its first terminal, making the events that the evaluation makes. It
  reads only the character at the alternative's start, which the anchor of
  (C) keeps. A guard through trivia reads the trivia first, and an
  alternative that starts with a trivia skip is not first-terminal, so no
  such guard is on a later alternative of a choice on a committed path.
- A scan is a value-free repetition of one class or of `.`, evaluated as one
  operation. It is a commit site when the repetition it replaces is one, and
  its commit points are the ends of the chunks of 1,024 characters that it
  scans and its end ([Commit Points](../runtime/parsing.md#commit-points)),
  once it has reached its minimum and, if it is a scan site that is hot, its
  first $T$ characters, after which it looks up the record of its start: each
  is the end
  of an iteration of the repetition at which (M) holds, so the lemmas below
  hold of it as of any commit point. A scan that takes the record of its start
  jumps to the record's end, which is the end of its last iteration, and
  commits there. A run of classes is the sequence of those classes, and a
  terminal region the sequence of its terminals. No Core pass makes inlined
  calls, runs of classes or terminal regions today; their coverage is
  defensive.
- A repetition marked as a run site (`Repeat.Run`) or a scan site
  (`Repeat.ScanSite`, `Scan.Site`) is that repetition; its walks keep records
  of the positions they visited, which change no result and are taken only by
  a walk that reaches their position (Run Sites and Scan Sites of the parsing
  specification). In a reader parse a walk drops the slot marks and records
  below the base instead of storing them, as a stream does. The skip-run sites
  (`Repeat.Site`) lie in the skip expressions of `#recover`, which no
  committed path enters. A walk of a hot scan site, a scan or a repetition
  with `Repeat.ScanSite`, looks up the record of its start once it has matched
  $T$ characters, and makes no commit point before that lookup: a scan-site
  repetition that is a commit site has its commit points at the iteration ends
  at which it has reached both its minimum and $T$ iterations, and a walk of a
  site that is not hot, which looks up nothing, at those at which it has
  reached its minimum. Each is still an iteration end at which (M) holds.
  Whether the site is hot is fixed for the walk, since its element calls
  nothing, so no other walk of the site ends during it.

A form that a later pass introduces, and that this list does not cover, is not
a path node, has no first terminal and counts as every character, so the
analysis refuses a commit site where it would have to look through it.

A **frame** is the evaluation of a rule's body by a call. The **committed
frames** are the call of $S$ at depth 1 and every call made at a committed
place (below) of a committed frame. The rule of a committed frame is on no
left-recursion cycle, in any mode of the parse, and is not an Operators Rule.

A **path node** is a sequence, a capture, a group, a discard (`-`), an
`@error` or `@diagnostic` label, an optional, a repetition or a choice. The
**committed path** of a node $R$ is the chain of path nodes from the body of
$S$ to $R$, through the call sites of the committed frames between them. A
**$Q$-node** is an optional or a repetition. A node of the committed path is
**below** a $Q$-node $Q$ when it lies inside $Q$'s body, in $Q$'s frame, or in
a frame whose call site is below $Q$; the relation is transitive, so it
reaches through any number of frames.

For a node $E$ on the committed path, the **rest after the path** at $E$ is
the items of the sequences on the committed path between $E$ and $R$ that
follow the item on the path. An item is **safe** when it is a repetition with
minimum $0$, an optional, or a capture or group of safe items, with no
predicate and no binding in it, and it always succeeds by the rule (S) of
[Termination](termination.md), whose
[Lemma 3](termination.md#lemma-3-sure-success-and-failure) shows that an
evaluation of such a node that completes succeeds. The shape alone does not
suffice: a repetition with minimum $0$ whose element has a loose cut (below)
fails when an iteration fails after the cut, and (S) does not hold of it. A
**loose cut** of a repetition is a cut in its element outside nested choices,
optionals, repetitions, lookaheads and calls: by
[Cut](../language/parser-expressions.md#cut), an iteration that fails after
passing it fails the repetition instead of ending it.

A repetition $R$ is a **commit site** when these conditions hold:

- **(P) Path.** Every node on the committed path of $R$ is a path node or a
  call site of a committed frame. No lookahead, `#atomic`, `#recover`,
  Operators Rule or rule on a left-recursion cycle is on it.
- **(Q) Safe rests.** For each $Q$-node $Q$ on the committed path, every item
  of the rest after the path below $Q$ is safe, in every frame below $Q$ up to
  the end of that frame's body; and each repetition on the committed path
  below a $Q$-node, $R$ included, has no loose cut. The analysis meets the
  part about frames with the guarded rules (below), requiring safe rests up
  to the end of the body of a guarded rule.
- **(M) Minimum.** At a commit point, each repetition on the committed path is
  in an iteration whose count has reached its minimum, and $R$ has completed
  at least its minimum number of iterations.
- **(C) Choices.** For each choice on the committed path, entered at $s$ with
  alternative $i$ taken, every later alternative is first-terminal and not
  nullable, $F$ is the union of the characters that their first terminals
  match, $k$ is the longest of those terminals in offsets, counting each as
  at least the longest encoding of one character, and the first characters of
  alternative $i$ are disjoint from $F$.
- **(T) Texts.** No predicate or action that runs after the commit point takes
  the text of a range that begins before it, unless the value is a string
  node that the parser built before the commit point. A typed parser that
  holds a string node as offsets builds it at its match when a commit site
  lies between the match and a read of it.

A rule $X$ is **guarded** when some call site of $X$ in a rule $Y$ lies on
a structural path of $Y$, $Y$ is reached from $S$ along such call sites, and
the call site lies inside an optional or a repetition of $Y$'s body or $Y$ is
guarded. A structural path is a committed path on which only (P) and the
conditions on the rules of committed frames are checked, so the call sites
that count do not depend on which rules are guarded. The guarded rules are the
least set closed under this rule; the operator is monotone, so the least
fixpoint exists. Every committed frame whose call site is below a $Q$-node is
then a frame of a guarded rule: by induction on the number of frames between
$Q$ and the call site, the frame that contains $Q$ makes a call inside $Q$'s
body, which guards its rule, and each frame below calls from a guarded rule.

A later alternative is **first-terminal** when each way from its start to a
terminal goes through calls of rules that are on no left-recursion cycle, in any
mode of the parse, and are not Operators Rules, captures, groups, discards, labels, the first items
of sequences and choices only, and ends at a terminal that consumes a
character: a non-empty literal, a class or `.`, not a `#missing` terminal. No
node on such a way is nullable, so `_` and `""` are not first terminals.

The **first characters** of a node are a set of characters that contains every
character the node can consume at its start. Any such set will do; the proofs
below use only that it contains them. The analysis computes the following
sets, each of which contains the characters that the node can consume at its
start. A literal has its first character, and both cases of it when the
literal ignores case; the empty literal has none. A class has its characters,
and `.` every character. A sequence has the union over its items up to the
first that is not nullable, counting a `#missing` terminal as nullable. A
choice has the union over its alternatives. A repetition has the first
characters of its body if its maximum is above $0$, and none otherwise. An
optional, a capture, a group, a discard, a label, `#atomic` and a `#missing`
terminal have those of their bodies. A call of a rule that is on no
left-recursion cycle and is not an Operators Rule has the rule's, the least
fixpoint over the rule bodies. A lookahead, an anchor, a predicate, a binding,
a cut, `_` and bottom have none. The forms that the compiler gives these
expressions keep their sets: a `#stream` repetition has its repetition's, a
repetition of a class run as a scan has the class, a sequence of single
classes its first class, an inlined call the rule's and its body's, and a
terminal region those of its parts. Every other node counts as every
character: a `#recover`, a call of a rule on a left-recursion cycle or of an
Operators Rule, and an Operators Rule's body. A trivia skip is a call of its
rule and has that rule's characters.

A **commit point** $c$ is the end of an iteration of $R$ in a committed frame
at which (M) holds. An evaluation **fails after $c$** when it fails at a step
after $c$ was reached.

## Lemma 1 (Open Evaluations at a Commit Point)

At a commit point $c$, the open evaluations are the committed frames, and in
each of them the nodes on the committed path of $R$ in that frame, and $R$.

*Proof.* Each frame on the call stack at $c$ was entered by a call made in the
frame below it. By definition $R$'s frame is committed, and a committed frame
other than the call of $S$ at depth 1 was called at a committed place of a
committed frame. So the call stack is the chain of committed frames from the
call of $S$. Inside a frame, the open evaluations are the nodes that enclose
the point of evaluation, which for a frame other than $R$'s is the call site
of the frame above it, and for $R$'s frame is the end of an iteration of $R$:
these are the nodes on the committed path. The iteration of $R$ that ends at
$c$ is complete, so nothing inside $R$ is open. $\square$

## Lemma 2 (Nothing Below a $Q$-Node Fails After a Commit Point)

Let $Q$ be a $Q$-node on the committed path at a commit point $c$. No node of
the committed path below $Q$ fails after $c$, and the iteration of $Q$ (or
the body of an optional $Q$) that contains the path succeeds.

*Proof.* By induction on the nodes of the committed path from $R$ upward.

- $R$, below $Q$: by (M), $R$ has completed at least its minimum number of
  iterations. A later iteration that fails ends $R$ at that iteration's start,
  unless it passed a loose cut, and $R$ has none below $Q$ by (Q). An empty
  iteration or the maximum stops $R$ with at least its minimum. So $R$
  succeeds.
- A sequence: its item on the path succeeds by induction, and the items after
  it are rests after the path below $Q$, safe by (Q), so they cannot fail. A
  predicate or binding among them would be evaluated after $c$; (Q) excludes
  them.
- A capture, group, discard or label succeeds when its body does; a label
  changes only the message of an error.
- An optional below $Q$: its body succeeds by induction, so it succeeds.
- A repetition $Q'$ other than $R$, below $Q$: the iteration that contains the
  path succeeds by induction. Its count has reached the minimum by (M), and
  $Q'$ has no loose cut by (Q), so a later iteration that fails ends $Q'$, at a
  position of at least $c$, and $Q'$ succeeds.
- A choice: its taken alternative succeeds by induction, so no later
  alternative is tried and the choice succeeds.
- A call site of a committed frame below $Q$: the frame's rule is guarded
  (Setting), so the rests after the path in its body are safe up to the end of
  the body, and by the cases above the body succeeds. The rule's action, if
  any, does not fail: an action ends the parse with a run-time error or gives
  a value. So the call succeeds.

The iteration of $Q$ that contains the path is a node below $Q$ and succeeds
by the same cases. $\square$

Without the part of (Q) about frames, the lemma fails. In
`rule main = (r)? "x"` with `rule r = items:item* "end"`, the repetition
`item*` would commit inside `r`, `"end"` would fail, `r` would fail, and the
optional would reset to its start, below the commit point. In `rule main = r*`
with `rule r = item+ ";"`, the iteration of `r*` that fails at `";"` would end
`r*` at its start, below the commit point. Without the transitive guarded
rules, in `rule main = (a)? "x"` with `rule a = b`, `rule b = c` and
`rule c = items:item* "end"`, the call of `c` would not count as below the
optional. Without the part about loose cuts, in
`rule main = ("<" xs:(a #cut b)*)? tail`, an iteration that fails after its
cut would fail the repetition and reset the optional. Without (S) for the
rests, in `rule main = (xs:item* (";" #cut item)*)? tail` on `ab;;`, the rest
after `xs:item*` has the shape of a safe item but fails after its cut and
resets the optional below the commit point at offset 2.

## Lemma 3 (Later Alternatives Read Only the Anchor)

Let $C$ be a choice on the committed path, entered at $s$ with alternative
$i$ taken, and $c > s$ a commit point. If alternative $i$ fails after $c$,
each later alternative reads only the offsets in $[s, s + k)$ and fails,
consuming nothing.

*Proof.* Alternative $i$ consumed the input in $[s, c)$ before $c$, so it
consumed the character at $s$. The first characters of alternative $i$
(Setting) over-approximate the characters it can consume at $s$: a predicate
that is ignored only removes matches, a nullable item lets in the characters
of the item after it, and a node whose consumption at $s$ the definition does
not follow, such as a recovery that skips input after its body fails, counts
as every character. So the character at $s$ is outside $F$ by (C). A later
alternative $j$ is evaluated at $s$. Each way from its start to a terminal
goes through calls, captures, groups, discards, labels, first items of
sequences and choices. None of these consumes input or reads it, and a guard
that skips the alternative reads only the character at $s$, so the first input
that $j$ reads is a test of a first terminal at $s$. That terminal matches
only characters in $F$, so it fails. Its test, or a guard that tests it, reads
at most the longer of the terminal's length and the encoding of the character
at $s$, which is at most $k$ offsets by (C). Every way through $j$ reaches a
first terminal through nodes that are not nullable, so none succeeds before
reaching one, and $j$ fails without consuming. $\square$

If $c = s$, alternative $i$ consumed nothing before $c$, and nothing below $s$
is dropped at $c$.

A later alternative therefore reaches no repetition: it fails at its first
terminal, and every node on the way to that terminal is one that the
definition of first-terminal lists.

## Lemma 4 (No Reset Below a Commit Point)

After a commit point $c$, every reset of the position is to an offset of at
least $c$, or to the start $s$ of a choice on the committed path, from which
only $[s, s + k)$ is read before the choice fails.

*Proof.* An evaluation that begins after $c$ begins at a position of at least
$c$, and it resets only to positions it has reached, so to positions of at
least $c$. The evaluations open at $c$ are those of Lemma 1. By (P) no
lookahead, `#atomic`, recovery, Operators Rule or growth of left recursion
is among them. A $Q$-node on the committed path resets to the start of the
iteration that contains the path only if that iteration fails, which Lemma 2
excludes. A choice on the committed path resets to $s$ when its taken
alternative fails, and Lemma 3 bounds what it reads there. It then fails. A
failure after $c$ travels up the committed path through sequences, captures,
groups, discards, labels and choices, and from a failed frame to its call
site. By Lemma 2 it never reaches a node below a $Q$-node, and so never
reaches a $Q$-node: a failure that starts below one is excluded, and a
failure that starts in a part of the path with no $Q$-node above it stays in
that part. It ends the parse when it reaches the call of $S$. $\square$

The error of a parse that ends this way is at the farthest failure, which can
lie below $c$: a repetition that stops at its maximum records no failure, and
a predicate that fails does not move the farthest position, whether or not the
parse records expectations
([Syntax Errors](../runtime/parsing.md#syntax-errors)). In `rule main = xs:(item #repeat(0, 2)) { false }`
on `abc` the error is at 1:1, below the commit point at offset 2. The parser
therefore keeps the farthest failure as it keeps an anchor (rule (F) below):
its offset and its position in the position unit, with its line and column. It
keeps as well the farthest
failure that each open expectation record set aside when it began (such as a
memoized call or an `@error` or `@diagnostic` label), since the record
restores that position when it ends and the error can lie there: in
`rule main = "a" "b"? "c" xs:(("b" #repeat(0, 3)) @error("m")) { false }` on
`acbbb` the label's record commits at offset 5 and the error is at 1:2.

## Corollary (No Record Below a Commit Point Is Taken)

After a commit point $c$, no walk of a run site or a scan site takes a record
of a position below $c$. So a walk that drops its slot marks and records below
the base, instead of storing them, changes neither the result nor the units of
the parse, and nothing is stored below the base except at an anchor.

*Proof.* A walk looks up the slot of its current position, which it has
reached by its own iterations, and a walk of a hot scan site, a scan or a
scan-site repetition, looks up the record of its start once it has matched $T$
characters. Take a walk that looks up a record after $c$. If it starts after
$c$, then by Lemma 4 it starts at an offset of at least $c$, so every position
it looks up is at least $c$: the only evaluations after $c$ that start below
$c$ are the later alternatives of a choice on the committed path, which fail
at their first terminals without reaching a repetition (Lemma 3). If it is in
progress at $c$, its current position after $c$ is at least $c$, and the start
that a walk of a scan site looks up is below $c$ only if $c$ is a commit point
of that walk before its $T$-th character, which the Setting excludes for both
forms, or a commit point of another site, which a walk of a scan site, whose
element calls no rule, never contains. A walk of a run site looks up only
positions it reaches. So no walk takes a record below $c$. A record that no
walk takes changes no unit, and records change no result. The memo entries and
bits of first evaluation that committed calls and later alternatives store or
look up below $c$ lie at the anchors of their frames and choices. $\square$

## Corollary (Calls Below a Commit Point)

At each position $s$, the calls that start at $s$ and look up or store a memo
entry after a commit point $c > s$ are at most a constant of the grammar.

*Proof.* Let $c$ be the first commit point above $s$: what follows a later one
follows $c$ too. A call that starts at $s$ and looks up or stores an entry after
$c$ is open at $c$ or starts after $c$.

- The calls open at $c$ are the committed frames (Lemma 1). If two of them that
  start at $s$ were of one rule, that rule would call itself, through the
  frames between them, with no input consumed, so it would be on a
  left-recursion cycle, which the Setting excludes for a committed frame. So
  at most one for each rule starts at $s$, a twin counted as a rule.
- A call that starts at $s$ after $c$ is, by Lemma 4, made by a later
  alternative of a choice that was entered at $s$ and is on the committed path
  at $c$. Such a choice lies in a frame that starts at $s$ or in the topmost
  frame that started before $s$, and in each frame the committed path is one chain of nodes
  of a rule body, so these choices are at most a constant. Each tries each
  later alternative at most once after $c$, since each fails (Lemma 3). A later
  alternative reaches its first terminals only through nodes and calls that
  start at $s$, and the rules called are on no left-recursion cycle. So its
  calls nest at most once for each rule, and it makes at most a constant number
  of them.

A call looks up at most once and stores at most once. $\square$

*With insertion.* In a parse that inserts `#missing` tokens, Lemmas 1 to 4 and
this corollary hold as well. An insertion consumes nothing, and the parse that
exceeds its limit of insertions ends, so it resets nothing. The proofs read as
follows.

- Lemma 1: a `#missing` terminal is no path node, so none is open at $c$.
- Lemma 2: its cases hold whether the evaluations inside them insert or not,
  and (S), which makes the rests succeed, holds in a parse with insertion too
  ([Lemma 3](termination.md#lemma-3-sure-success-and-failure) of Termination).
- Lemma 3: $c > s$, so alternative $i$ consumed the character at $s$, whatever it
  inserted before, and the first characters of $i$ contain it, since they count
  a `#missing` terminal as nullable. The first terminals of a later alternative
  are no `#missing` terminals, and no node on the way to one is nullable,
  counting a `#missing` terminal as nullable. So the later alternative inserts
  nothing before its first terminal, and it fails there.
- Lemma 4: a `#missing` terminal that begins after $c$ and fails to match resets
  to its own start, which is at least $c$, and inserts there. The rest follows
  from Lemmas 1 to 3.
- The corollary: two committed frames of one rule that start at $s$ have only
  insertions between them, so the rule is on a cycle of left calls that counts a
  `#missing` terminal as nullable. The rules of committed frames, and those that
  a later alternative calls before its first terminal, are on no left-recursion
  cycle in any mode of the parse.

## Lemma 5 (No Text Begins Before a Commit Point)

After a commit point $c$, every text taken by a predicate or an action is the
text of a string node or of a range that begins at an offset of at least $c$.

*Proof.* A predicate or action reads the captures of its own scope, the
variables, which hold integers, strings, booleans or `nil`, and the
parameters of its lambdas, which are elements of values it reads. A
predicate or action that runs after $c$ in a frame that begins after $c$, or
in a scope that begins after $c$ (an iteration of a repetition with an
element scope), reads only captures that begin at or after $c$. The others
run in the
committed frames, after the nodes of the committed path, in the frame's
scope: the predicates of the items after the path, the predicates in later
iterations of repetitions on the path that share the frame's scope, and the
rule actions. (T) excludes every text that one of them takes of a capture
that began before $c$, the captures on the committed path included, or of a
lambda parameter of a statement that reads one,
unless the capture holds a string node, whose text the parser copies when it
builds it, and the parser built it before $c$: a node that a typed parser holds
as offsets is built at its match wherever a commit site lies between the match
and a read of it. $\square$

## Rules of the Specification

The theorem uses these rules of the specification, cited by letter.

- **(D) Demand.** A reader parse reads its input as its evaluation demands it.
  A step that examines the unit at an offset $i$ demands it, and is answered
  by the unit of $t$ at $i$ if $i < |t|$ and by the end of the input
  otherwise, whatever reads supplied it; a character whose units arrive in
  several reads is decoded from the units of $t$
  ([Reader Input](../runtime/parsing.md#reader-input)).
- **(U) Units.** Compute units count the logical events of the evaluation.
  Reading and decoding the input, marking a commit point, recording and
  releasing an anchor and dropping are none of them
  ([Compute Units](../runtime/parsing.md#compute-units)).
- **(A) Anchors.** A committed frame records an anchor at its start and at the
  start of each path node that it enters on the way to a commit site or a
  committed call, the commit site included. The anchor is held until its
  expression matches or an anchor recorded before it is released; a committed
  call releases its own anchor and those of its callee after it has returned
  and stored its result. A held anchor keeps its position with the line and
  column there, the memo entries and first evaluations at its position, and,
  for a choice with later alternatives, the input in $[s, s + k)$
  ([Anchors](../runtime/parsing.md#anchors)).
- **(F) Farthest failures.** The parse keeps the position, line and column of
  its farthest failure and of the farthest failure that each open evaluation
  set aside when it began, from the time a commit point passes them. A failure
  that becomes the farthest at the position of a held anchor takes the line
  and column of the anchor, and the parse keeps them after the anchor is
  released
  ([Anchors](../runtime/parsing.md#anchors)).
- **(W) Window.** After a commit point $c$ has become the commit point of the
  parse, the parse may drop the input before offset $c - 1$, the memo entries
  and first evaluations at positions before $c$, the records and slots of run
  sites, scan sites and skip runs at positions before $c$, which a walk that
  ends after $c$ does not store either, and what converts the positions before
  $c - 1$ to lines and columns; in each case except what (A) and (F) keep. It
  drops nothing else: not the values, the state of the open evaluations, the
  expected items, the recovered errors or the state of missing-token insertion
  ([Window](../runtime/parsing.md#window)).
- **(N) String nodes.** A string node holds its text from the time the parse
  builds it, so taking its text reads no input
  ([Commit Points](../runtime/parsing.md#commit-points), condition 4).
- **(X) Accesses below the window.** An access to what (W) lets the parse drop
  ends the parse with the error of invalid bytecode, whether or not the parse
  has dropped it
  ([Accesses Below the Window](../runtime/parsing.md#accesses-below-the-window)).

A runtime may run the callee of a committed call in a frame that is not
committed, as the specification does while a repetition with a minimum of 2 or
more around the call has not completed its minimum. This only removes commit
points: the lemmas speak of the commit points that a parse reaches, and each
of them satisfies the Setting.

## Lemma 6 (Steps Below a Commit Point Are at Held Anchors)

Let $c$ be a commit point of $\mathcal{K}$. Every step after $c$ that looks
up or stores a memo entry or a first evaluation at a position below $c$,
records a failure there, records an anchor there, or gives a node, an error or
a text a range that starts there, does so at the position of an anchor that is
held at that step. No growth of left recursion is open at a position below
$c$.

*Proof.* The evaluations that take steps after $c$ are of three kinds.

Evaluations that begin after the commit point, at or after it: they reset
only to positions they have reached, and their calls, failures, anchors and
values are at positions between their start and their current position, so at
least $c$.

Evaluations that begin after the commit point, below it: by Lemma 4 these are the later
alternatives of a choice $C$ on the committed path, evaluated at its start $s$
after the taken alternative failed, and by Lemma 3 each fails at its first
terminal at $s$ without consuming. Its calls are therefore calls at $s$, of
rules on no left-recursion cycle (first-terminal), so their memo entries and
first evaluations are at $s$ and no growth begins; the failure of its terminal
is recorded at $s$; and the anchors that it records, if it lies on the way to
another commit site, are at $s$. $C$ recorded an anchor at $s$ when its frame
entered it (A). $C$ has not matched, and no anchor recorded before that of $C$
has been released, since the expressions and committed calls that recorded
them enclose $C$ and are open by Lemma 1. So the anchor of $C$ is held.

Evaluations open at the commit point: by Lemma 1 these are the committed frames and the
path nodes in them. A path node, when it ends, gives its value the range from
its start, where it recorded an anchor (A) that it releases only when it has
matched; a path node that fails builds nothing. A committed frame, when its
body ends, runs the action of its rule, whose result and whose run-time
errors take the start of the frame, and its call stores the result at that
start, with its first evaluation; the call released neither its anchor nor
those of the frame before that store (A). A committed frame's rule is on no
left-recursion cycle (Setting), so no growth was open at $c$, and none begins
below $c$ by the two cases above. A failure that travels up the committed path
records nothing in sequences, captures, groups, discards and choices: a
failure is recorded by the terminal that fails. An `@error` label on the path
that fails records its message at the farthest position reached inside it:
a failure of the cases above, one that (F) keeps, a position of at least $c$,
or its own start, where its anchor is held (A). $\square$

## Lemma 7 (Five Conditions of a Commit Site)

Every commit point $c$ of $\mathcal{K}$ satisfies the five conditions of
[Commit Points](../runtime/parsing.md#commit-points) for the rest of the
parse.

*Proof.*

1. *Input.* By Lemma 4, an evaluation after $c$ is at a position of at least
   $c$, or is a later alternative of a choice on the committed path, which
   reads only $[s, s + k)$ and fails (Lemma 3); the anchor of the choice is
   held (Lemma 6) and keeps that input (A). A step at a position $p \ge c$
   examines units at offsets of at least $p$, except a beginning-of-line
   anchor, which examines the unit at $p - 1 \ge c - 1$.
2. *Memo entries and first evaluations.* Lemma 6.
3. *Records and slots.* The Corollary.
4. *Texts.* Lemma 5 and (N).
5. *Failures.* By Lemma 6 a failure recorded after $c$ is at a position of at
   least $c$ or at the position of a held anchor. The syntax
   error of the parse is at its farthest failure when it ends: one recorded
   after $c$, or one recorded before $c$, which was then the farthest failure
   of the parse or one that an open evaluation had set aside and restored.
   $\square$

## Theorem (Reader Parses Follow String Parses)

Within the scope of the Setting:

1. **Steps.** $\mathcal{K}$ and $\mathcal{R}$ take the steps of $\mathcal{P}$,
   apart from the operations of commit points, and no step of $\mathcal{R}$
   is an access below the window (X).
2. **Outcome.** $\mathcal{R}$ ends as $\mathcal{P}$ ends: with the same value,
   whose nodes have the same ranges and texts, and the same recovered errors
   in the same order, or with the same syntax error (position, line, column,
   expected items and messages), or with the same run-time error.
3. **Units.** The compute units of $\mathcal{R}$ are those of $\mathcal{P}$.
4. **Reads.** The steps, the outcome and the units of 1 to 3 do not depend on
   how the reader splits $t$, nor on which part of what (W) allows
   $\mathcal{R}$ drops, nor on when it drops it. The memory that
   $\mathcal{R}$ holds does depend on what it drops; the specification fixes
   when it discards input, and the theorem says nothing of the memory limit.

*Proof.* First, $\mathcal{K}$ follows $\mathcal{P}$, by induction on the steps. The
two parses run one program from one initial state. A step that examines the
input is answered by the units of $t$ in both (D). The operations of commit
points read and write only the marks of committed frames, the commit point of
the parse and the anchors, which no other step reads in a parse that drops
nothing: $\mathcal{K}$ answers every lookup from the tables that $\mathcal{P}$
has, and converts every position from the whole of $t$. So every other step
finds the same state in both and has the same result. The operations count no
unit (U). So $\mathcal{K}$ takes the steps of $\mathcal{P}$, ends as it ends
and counts its units, whatever the reads.

Second, $\mathcal{R}$ follows $\mathcal{K}$, by induction on the steps, with the
invariant that the two parses are in the same state except for what
$\mathcal{R}$ has dropped under (W), and that $\mathcal{R}$ has reached the
same commit points and holds the same anchors. The commit points depend only
on the steps, so they agree while the steps do. Let $c$ be the commit point of
the parse at a step; every earlier commit point is at most $c$, so what
$\mathcal{R}$ has dropped lies within what (W) allows for $c$. Each kind of
step finds in $\mathcal{R}$ what it finds in $\mathcal{K}$:

- **Input.** A step examines offsets of at least $c - 1$, which (W) keeps, or
  offsets in $[s, s + k)$ of a choice whose anchor is held and keeps them
  (Lemma 7, condition 1; A).
- **Memo entries, first evaluations and growths.** A lookup or a store is at a
  position of at least $c$, where nothing is dropped, or at the position of a
  held anchor, which keeps the entries of its position, those stored after
  $c$ passed it included (Lemma 7, condition 2; A). An entry that
  $\mathcal{R}$ has dropped is at a position below $c$ with no held anchor;
  an anchor recorded later at such a position would be a step of Lemma 6
  there, which requires an anchor already held. So no later step looks the
  entry up. No growth is open below $c$ (Lemma 6).
- **Records and slots.** No walk looks up a record or a slot below $c$, and the
  marks and records that $\mathcal{R}$ does not store there are never looked
  up, in $\mathcal{K}$ either (Corollary). Whether a site is hot depends on
  the walks that the parse has made, which are the same.
- **Texts.** A text is that of a string node, which holds it (N), or of a
  range that begins at or after $c$ (Lemma 5), which the window holds.
- **Failures and errors.** A failure is recorded at a position of at least
  $c$ or at a held anchor (Lemma 7, condition 5). The expected items and the
  recovered errors are not dropped (W); a recovered error took its line and
  column when the parse made it. The syntax error of a failed parse is at the
  farthest failure, whose line and column $\mathcal{R}$ converts from the
  window if it is at or after $c - 1$, and otherwise holds by (F): the failure
  was the farthest, or set aside, when a commit point passed it, or it became
  the farthest at a held anchor. The position of a run-time error of an
  action is the start of the frame that runs it, a held anchor or a position
  of at least $c$ (Lemma 6).
- **Values and ranges.** A node built after $c$ starts at a position of at
  least $c$ or at a held anchor, which keeps the position (Lemma 6; A). The
  values built before are not dropped (W).

So no step of $\mathcal{R}$ reaches anything that it has dropped, and by the
same cases no step is one of the accesses that (X) ends the parse for: (X)
answers exactly the accesses at held anchors and kept farthest failures.
$\mathcal{R}$ therefore takes the steps of $\mathcal{K}$ in the same states
apart from what is dropped, ends as it ends and counts its units, since
dropping counts none (U). With the first part this gives 1 to 3. The argument
used nothing about the reads but (D), and nothing about what $\mathcal{R}$
drops but (W), which gives 4. $\square$

So a module that the compiler wrote never ends with the error of (X) for an
access below the window, and (X) is what keeps a loaded module that marks
other repetitions from reading outside what the parse holds.

## Conformance

The lemmas were checked against the analysis that marks commit sites in the
reference compiler and against the reader parses of the reference engine, the
only parsers that drop: the closure engine and the generated parsers mark no
commit point and are instances of $\mathcal{K}$.

- The analysis is stricter than the Setting in places, which only leaves out
  commit sites or commit points: it requires the
  repetitions with a minimum of 2 or more around a commit site or a committed
  call to have completed their minimum, where (M) asks only that their
  current iteration has reached it; and it refuses a committed call inside a
  capture whose value a later predicate or action reads as text, unless the
  callee builds a string node, in which case the callee has no commit site.
- A text capture, whose value the parser builds from the match of the twin
  that it calls, is such a capture: every reader of it takes its text, so the
  twin's frame is never committed and the match begins at or after the commit
  point of the parse when its text is taken. A parser that holds the value of
  a capture as a range and takes its text on demand does not satisfy (N) for
  that capture; (T) must then refuse the readers of every capture made before
  the commit point, string node or not.
- The engine keeps the first evaluations of the whole parse, which (W) allows.
- Lemma 6 lets the held anchors grow with the nesting of the input: a
  committed call can recurse, and each of its frames holds its anchors until
  it returns.

## What the Proof Does Not Show

Apart from Lemmas 1 to 4 and the corollary [Calls Below a Commit
Point](#corollary-calls-below-a-commit-point), it does not cover the insertion
of `#missing` tokens, of which the specification says only that a commit point
keeps the count of attempts and the insertions on the path. It does not cover
push streams.
It does not cover a parse that a limit, a cancellation or a read error stops.
Of the limits it shows only what the theorem gives: a reader parse counts the
units of the string parse, so a compute limit of one value stops both at the
same event, and the specification says where the defaults of a reader of
chunks differ ([Reader Input](../runtime/parsing.md#reader-input)). The
memory limit counts the window, so its decision in a parse that drops is not
that of the string parse, and the proof bounds neither the window nor what
the anchors hold.
It does not cover observation: a trace source answers the text below the
window as empty.
It does not show that the analysis finds every repetition that could be a
commit site: the analysis over-approximates the guarded rules and the reads
of texts, which can only leave out commit sites.
