# 098. Fast Tier: Left Recursion, Predicates and Variables

- **Status**: Accepted
- **Author**: @ornew
- **Date**: 2026-12-13

## Summary

[Record 092](092-two-tier-generated-go-parsers.md) prints the fast tier for an entry point only when every rule that
its start rule reaches is in the stage's subset. The subset leaves out two kinds of construct that whole grammars
depend on:

- **Left recursion.** A call of a left-recursive rule is outside it. The calculator written with left-recursive rules,
  whose typed parse has the widest gap to the parser of the Go standard library on the performance board, never gets
  a fast tier.
- **Predicates, bindings and variables.** One predicate anywhere in a grammar keeps every entry point exact-only.
  The XML grammar has three predicates over capture texts and nothing else outside the subset.

This record widens the subset with three constructs. In each, the fast tier counts the same compute units, reaches the
same outcome and builds the same value as the exact tier:

- **Growth as a loop.** A leader whose cycle has the shape of record 083's direct left calls grows in a loop over
  locals. The left call reads the current end from a local and counts the unit of a call that a growing seed answers.
  Every other expression of a step is evaluated as record 092 lowers it, including the base alternatives of the
  final step, which the memo state can make cost differently from the first step.
- **Predicates in place.** Captures are pairs of offsets in locals. A predicate made of texts, lengths and comparisons
  of captures, literals and integer arithmetic that cannot fail is printed in place, with its units computed from the
  offsets. Other predicates go through the library's evaluator, over the values that the exact tier builds at the same
  calls.
- **Variables as scoped locals.** They are passed to the rules that read them, keyed in the memo and restored where a
  failure is absorbed.

The record also settles three points that record 092 leaves open:

- the grammars with `#stream` keep the fast tier in their batch entry points;
- a predicate that errs is a failure point and not a bail-out;
- the parts of this record belong to the fast tier of mechanism G480 and have no control of their own.

## Motivation

### What the subset excludes

Of the corpus grammars and the examples, only the left-recursive calculator has left recursion. Its two leaders
`expr` and `term` grow over the operators of each precedence level, so every operand of the input passes through a
growth. The exact tier answers each growth through the general growth protocol:
- the growth state;
- the context checks of the direct left call;
- a memo store per growth;
- expectations at every failure.

The fast tier would replace all of that with a loop on locals, but the subset rules it out for the whole grammar.

The XML grammar is in the subset except for three predicates:
- `{text($e) == text($n)}`, the element type match of an end tag;
- the reserved target of a processing instruction, an `&&` chain of eight `!=` comparisons with literals;
- `{len($ns) == 0}` in mixed content.

Each predicate reads only the range of a capture, or the number of iterations of a captured repetition, and builds no
value.

The other grammars of the corpus are blocked by Operators Rules (record 092, stage 5) and, for YAML and the outline
example, also by variables. Predicates over capture texts appear in most of them, so admitting predicates per
construct removes one blocker everywhere, though not the last one, except in XML.

### What the specification already fixes

The specification fixes every quantity that the fast tier must reproduce:
- the compute units of a growth step, of a call that a growing seed answers, of a string comparison, of `len`, and of
  a memo key with variables ([Compute Units](../../../spec/runtime/parsing.md#compute-units));
- the stop rule of a growth
  ([Left Recursion](../../../spec/language/parser-expressions.md#left-recursion));
- the memo inside and outside the contexts of growths
  ([Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules));
- the scoping of captures and variables ([Predicates and Variables](../../../spec/language/predicates.md)).

Nothing in this record changes them. Its proof obligation is that each new lowering performs the events of the plain
evaluation, or adds the units of events that it provably would perform.

### Actions and predicates are charged today

They are. The unit table charges the following, and the Go library charges them through the Exec IR functions that
every backend prints:
- each string comparison, by the length in bytes of the shorter operand;
- `len` of a string value, by its length in bytes;
- each element of a list and each byte of a string that an action, a predicate or a binding builds;
- each element that `map`, `filter`, `foldl` and `foldr` visit.

The following count nothing:
- `text` outside a stream;
- scalar arithmetic, Boolean and member operations, and literals;
- `len` of a node, which the library computes in constant time: the length of a string node's range, and the number
  of elements of any other node.
  [Decisions](#decisions), 1, puts this in the unit table.

A recognition runs only the actions of the rules that a capture read by a predicate reaches, and builds their values
as a parse does. So the predicates of a recognizer count their comparisons, and the actions those rules run count
what they build.

## Goals

- **Same contract as record 092.** On every input and option set that selects the fast tier, it either bails out for
  one of record 092's four reasons or returns the outcome, the value at the stage that builds values, the compute
  units and the limit decisions of the exact tier.
- **No new bail-out.** A construct that this record cannot lower makes the entry point exact-only, as record 092
  states, and the generator names the construct. Nothing in this record is decided at run time by abandoning the
  parse, so a grammar that it admits never pays a second parse on an accepted input.
- **No new analysis.** The fast tier consumes record 083's shape of step rules, record 095's start sets and failure
  summaries, and the Exec IR action lowering. It computes none of them itself.
- **Per construct, not per entry.** Inside the subset, a predicate outside the in-place fragment costs the evaluator
  call at that predicate only.

## Non-Goals

- Left recursion through an Operators Rule, through level-restricted calls, or through a cycle with several leaders,
  and leaders that read variables. They keep the exact tier until a record shows a grammar that needs them.
- Recovery, missing tokens, streams, Documents and observation, which record 092 leaves to the exact tier.
- Any change of the specification's units, memo policy or growth rules.
- The exact tier. Its direct left calls (M180) and literal text predicates (G070) are unchanged.

## Design

### Left recursion

#### Eligible leaders

A leader L is **eligible** when its cycle has the shape of mechanism C of record 083 (M180), with the inline form
added:

- L is a leader, reads no variables and is not nullable, and its body is a choice.
- Each alternative of the body is one of these:
  - a **step alternative**: either a call at level 0 of a step rule Bi, or a sequence whose first item is the left
    call of L at level 0. A step rule is not memoized in an ordinary parse, is no leader, reads no variables and is
    called from that alternative only, and its body is such a sequence. Either form may be captured. Its **suffix**
    S, the rest of the sequence, makes no left call that reaches L.
  - a **base alternative**: an expression none of whose left calls reaches L.
- Neither L nor any step rule contains `#recover`, a `#missing` literal, a predicate, a binding or a `#stream`
  repetition.
- `#cut` is outside the subset. Record 092 has no lowering of cuts, so under its subset rule an entry point that
  reaches any `#cut` stays exact-only, in a leader's body or anywhere else. A lowering of cuts, if one is wanted later,
  needs an amendment of its own, whose fixpoint treats a choice that a cut has committed as not absorbing the failures
  after the cut. That amendment must also decide the growth: a cut that commits L's choice ends a step that fails after
  it without evaluating the later alternatives, so `a = a "+" #cut "x" / "y"` on `y+z` evaluates no base alternative in
  its final step. The corpus has no cut in a leader's body.
- No step rule is a start rule. A parse that enters a step rule as its start rule makes the left call of L outside
  any growth of L, which is an ordinary call of L, and the step rule would need a second lowering.

The fast tier reads this shape from the Core IR whatever the value of the setting `direct-left-calls`, which keeps
choosing only the exact tier's direct calls. Record 092 states the same independence for the analysis of record 095.
The inline form is new: today the build marks only step rules, so the shape is extended where the build computes it,
for the fast tier. The exact tier may adopt the inline form later, under its own measurement.

A leader that is not eligible makes every entry point that reaches it exact-only.

#### Lowering

The lowered function of L keeps the memo door of the specification at its entry: a leader is memoized in every case,
with the same key, call counters and store. On a miss, it grows in a loop over locals. The sketch below is for
`Recognize`; a later stage adds the current value next to `cur`.

```go
// Growth of the eligible leader L at p, after a memo miss. cur < 0 is the failure that step 1 reads.
cur := -1
for {
	units += 1                                   // the step; checked
	end, ok := -1, false
	for each alternative a of L's body, in order { // stop at the first that succeeds
		if a is a step alternative {
			units += callUnit(a) + 1             // the call of Bi, if any, and the left call; checked
			if cur < 0 { continue }              // the left call fails in step 1
			end, ok = suffix(a, cur)             // S at cur, as record 092 lowers it
		} else {
			end, ok = base(a, p)                 // the base alternative at p, as record 092 lowers it
		}
		if ok { break }
	}
	if !ok || end <= cur {
		break                                    // the stop rule: the current result is the value
	}
	cur = end
}
store(p, cur)                                    // a growth of a leader always stores; cur < 0 is a failure
```

- **The left call** is a read of `cur`. It counts what the exact tier's direct answer counts: one unit, checked
  because L is recursive, and the key of L, which holds no variable and so counts nothing. It moves no memo
  counter. A leader stores every growth, so its counters decide nothing.
- **The body's order is kept.** Each step tries the alternatives of L's body in the order written and stops at the
  first that succeeds, as the plain evaluation does. A step alternative counts the call of its step rule, if it has
  one, and the left call, whether or not the left call then fails, so `a = "y" / a "x"` on `y` counts no left call at
  all: the base alternative succeeds first in both steps.
- **The step alternatives** evaluate their suffix S at `cur` by record 092's lowering, whose own decisions inside S
  are unchanged. The step alternatives themselves are not a decision: no step alternative is skipped by the next
  character. The specification permits a skip only of an alternative that begins with a terminal reached through
  calls of rules other than leaders ([Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)),
  and a step alternative begins with the left call of a leader. Evaluating it costs only the first test of S, which
  fails at once where a skip would have applied; its two call units are counted either way.
- **The base alternatives** are evaluated at `p` wherever the body's order reaches them, through the same lowering,
  memo doors and site walks. In particular the final step evaluates them; it does not replay the units that the
  first step counted for them.
- **Checks** are those of the specification: at each step of the growth, at the entry of each step rule, which is on
  a cycle, and at the points that record 092 lists inside the step.
- **Nesting.** The static peak of the depth bail-out counts the entry of L, the entry of the step rule and the left
  call. The left call does not nest in the exact tier, so counting it only makes the bail-out earlier, which is
  conservative.
- **Failures.** A failure inside a step alternative is absorbed by the next alternative or, after the last, by the
  growth, which then stops. A failure of every alternative in step 1 is a failure of the call of L, which is fatal
  or absorbed by the call sites of L as record 092's fixpoint decides. The restores are those of record 092. A step
  alternative starts at `cur` and a base alternative at `p`.

#### Units, outcome and value: proof sketch

Fix an eligible L, a position p and an input, and compare the fast tier with the plain evaluation that the exact tier
implements.

**Lemma A1. Only the left calls read the growing result.**
- A base alternative makes no left call that reaches L, so none of its calls is of L at p, directly or through left
  calls.
- In step 1 every left call fails, so no suffix is evaluated.
- In a later step, the left call succeeds with the current result, whose end is past p because L is not nullable.
  So the suffix starts after p, and every call in it is made at a position after p. Such a call of L finishes its
  own growth, outside the growth at p
  ([Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)).

**Lemma A2. The growth has no context besides the left calls.**
- The rules of L's cycle are L and its step rules: a rule on the cycle is called by left calls from L, and only step
  rules are, since the base alternatives' left calls do not reach L.
- A step rule is not memoized, so it neither stores nor reuses a result.
- Every other call at p is of a rule that is on no cycle of L, so it is in no context of the growth: the memo
  answers and stores it as outside every growth.
- A second growth of L's cycle at p would need a call of L at p that does not read the growing result, and Lemma A1
  excludes it.

So the kept results, the reused steps and the runs taken at once of the specification never apply. They apply only
inside contexts with several growths of one cycle at a position.

**Theorem A. The fast tier's growth makes the events of the plain evaluation in the same order.** The proof is by
induction on the steps, with the hypothesis that `cur` is the end of the current result.
- Each step counts its step unit.
- The alternatives are tried in the body's order, and the step stops at the first that succeeds, as in the plain
  evaluation. A step alternative counts the call of the step rule and the left call. By Lemma A1, the left call
  answers from the current result as the exact tier's direct answer does, with the same units, and it fails in step
  1, where the current result is the failure.
- The suffix and the base alternatives are evaluated by record 092's lowering. Record 092's own arguments give
  their units, including dispatch inside them with failure summaries and the memo bookkeeping of the calls that
  dispatch does not enter. By Lemma A2 the memo state that those calls see and leave is the exact tier's.
- The step's end is compared with `cur` by the stop rule of the language specification.
- The exact tier's comparison of growing results by value only decides which equal result is kept, and counts no
  unit.
- The growth stores its result as every growth of a leader does.

So the unit total, the memo after the growth, and the outcome and end of the call are the exact tier's.

At the stage that builds values, the value of each step is the action of the step alternative over the same
captures. Its left capture is the current value. The values are therefore equal by the same induction, under
`value.Equal` or typed equality.

**Why the final step evaluates the base alternatives.** Replaying the first step's units for the base alternatives,
without the work, is not exact. In the left-recursive calculator, the base alternative of `term` is a call of
`unary`, a memoized rule that is not a leader. At a position:
- the first call of `unary` either leaves no result under the adaptive policy, in which case the final step
  evaluates `unary` again and its inner calls meet a memo state that the first evaluation changed;
- or it stores a result, in which case the final step counts one unit and the key.

In neither case does the final step count what the first step counted. Scan sites and run sites give the same
counterexample: the final step's walk can take the record that the first step's walk made. The verification below
keeps this replay as a mutant that must fail.

### Captures, predicates and variables

#### Captures as offsets

Inside the subset, a capture that a predicate can read is held as its start and end offsets in locals, together with
the running count `adj` at both ends under `CodePoints`. A capture that did not match holds a marker that reads as
`nil`. Captures follow the scoping of [Capture](../../../spec/language/parser-expressions.md#capture):
- an iteration of a repetition has its own captures;
- a later capture of the same name replaces an earlier one;
- backtracking undoes the captures made after the point it returns to.

The fast tier therefore saves and restores the offsets of the captures that a construct can make at exactly the
constructs where it restores the position, the absorbing points of record 092's fixpoint. Holding a capture counts
nothing, since the values that the parse builds are not events.

A capture holds offsets only where building its value runs no action, at any depth: the captured expression contains
no inline action, and no rule that it calls, directly or through the rules those call, has an action. Its value is
then a node that the parse builds alone, whose text is the input of its range. In a recognition, the rules that such
a capture reaches build their values as a parse does; with no action among them, building those values counts
nothing and cannot fail, so holding offsets leaves out no event.

The memo identity of each call follows the exact tier's choice of the rule or its value-free twin, even where the fast
tier builds neither value: the two are two rules with memo entries of their own.

A memo entry of a fast parse that builds values holds the value with the outcome and the extent, so that a hit takes
the value and evaluates nothing again. The entries belong to that parse. None passes to the exact tier: after a
bail-out the exact tier starts with an empty memo.

#### The in-place fragment

A predicate is printed in place when it is a Boolean expression of this fragment:

- `text($x)` of a capture held as offsets, and `len($x)` of such a capture whose value is a string node or a list
  node (below);
- `$x == nil` and `$x != nil`;
- string, integer and Boolean literals;
- `==`, `!=`, `<`, `<=`, `>` and `>=` on two strings or two integers, and on Booleans with `==` and `!=`;
- `&&`, `||` and `!`;
- integer `+`, `-`, `*` and unary `-`, which wrap, and `/` and `%` by a non-zero constant;
- at the stage that adds variables, reads of scalar variables.

Every operation in the fragment is total: no evaluation in it is an error. A predicate outside the fragment goes
through the evaluator (below).

- **Texts.** `text($x)` is the input from the start to the end offset, and the empty string for `nil`.
- **Lengths.** `len` of a node is the length of its range only for a string node, and its number of elements for
  every other node ([Built-In Functions](../../../spec/language/actions.md#built-in-functions)). The fragment
  takes `len($x)` in place in two cases, decided from the captured expression:
  - a **string node**: a literal, a character class, `.` or an `#atomic` expression, or a call of a rule without an
    action whose body's value is one, through any number of such calls. `len($x)` is the end less the start in the
    position unit, which under `CodePoints` subtracts the continuation bytes counted by `adj`;
  - a **list node**: a repetition, whose list has one element for each iteration, the unit included. `len($x)` is the
    number of iterations, a local counter of the repetition.

  For `nil` it is 0. `len` of any other capture, a sequence's tuple or a call of a rule whose body is a sequence, is
  its number of elements, which depends on the elements that have a value: `x:("ab" "cde")` has length 2, not 5. Such
  a predicate goes through the evaluator.
- **Comparisons.** A comparison of two texts compares the input slices, such as `src[es:ee] == src[ns:ne]`.
- **Literal sets.** A comparison of one text with several literals is taken as the exact tier's text dispatch (G070)
  takes it: one dispatch on the text in a parse without limit controls, where G070 applies, and the chain of
  comparisons otherwise (see [Stage F1 as Implemented](#stage-f1-as-implemented)).

**Units of the fragment.** The fragment builds no value. Its only events are the string comparisons that its
evaluation performs, in its order and with its short-circuits.
- Each comparison adds the length in bytes of the shorter operand, before its work, and is followed by a check, as
  the specification requires of a sized event.
- A literal dispatch counts no unit, as G070's does: it runs only in a parse without limit controls. Under them the
  chain's comparisons count as above.
- `text` outside a stream, `len` of a node, integer operations and literals count nothing.

The units therefore come from the offsets, without a call.

**A false predicate** is a failure point under record 092's fixpoint. Where it is absorbed, the absorbing construct
restores the position, `adj` and the capture offsets, so the evaluation continues as the exact tier's does. In XML,
the element type match is absorbed: a mismatched end tag ends the content loop of the enclosing element, and the parse
then fails at that element's end tag, which bails out.

**Proof sketch, Theorem B1.** The proof is by structural induction on the fragment.
- On the same capture values, the in-place expression and the evaluator's give the same result. `text`, `len`,
  `nil` and the comparisons have the meanings of [Actions](../../../spec/language/actions.md). The evaluation order
  and the short-circuits are those of the source.
- A capture held as offsets has the value that the exact tier builds: a node of the same range, whose text is that
  range and whose construction runs no action and counts nothing. Its length in place is the library's: the
  range's length where the value is a string node, the iteration count where it is a list node, and no other case
  is taken in place.
- The in-place expression performs exactly the evaluator's string comparisons, so it adds the same units.
- The fragment has no error branch, so the evaluator would never fail by an error where the in-place form succeeds.

So the outcome of the predicate, its units and the state after it are the exact tier's.

#### Predicates through the evaluator

A predicate outside the fragment calls the library's evaluator of predicates. That evaluator is the code the exact
tier runs, with an evaluation context whose counter is the fast tier's counter. Its captures are values, and that
fixes when they are built:

- **The values are built at the calls, as the exact tier builds them, not when the predicate reads them.** A
  recognition builds, at the call, the values of the rules that a capture read by a predicate reaches, running their
  actions. An action counts what it builds and aborts the parse on a run-time error, even on a path that is
  abandoned later. A fast tier that built the value only when the predicate runs would leave out those units and
  that error on every path where the predicate is not reached. "Materializing only what the predicate reads" holds
  for *which* captures, the ones the specification lists, and not for *when*.
- **The value lowering comes from the typed and Node stages of record 092.** So the evaluator path lands after
  those stages. Before them, a predicate outside the fragment keeps the entry point exact-only.
- **Errors.** An evaluator error in a predicate makes it fail, as a false result does
  ([Predicate Actions](../../../spec/language/predicates.md#predicate-actions)). An action error aborts, which the
  fast tier turns into a bail-out so that the exact tier reports it.

**Proof sketch, Theorem B2.**
- The evaluator and the actions run in the same order as in the exact tier, on equal values (the value stages'
  equality).
- They charge the same counter through the same code.

So the units, the outcome, and an abort if there is one are the exact tier's.

#### Variables as scoped locals

A rule that reads variables, directly or through the rules it calls, receives their values as parameters of its
lowered function. A binding makes a new local that the rest of its sequence reads. The specification's rules map onto
locals as follows:

- **Scope.** A callee reads its caller's bindings and the caller never sees the callee's. Parameters passed by value
  give both.
- **Backtracking.** The absorbing points of record 092's fixpoint restore the variables bound inside the construct,
  together with the position. Bindings in an option or a loop element are copied out only when the construct
  succeeds.
- **Memo.** A memoized rule that reads variables has its entries keyed by their values, in the library's memo. A
  call counts the key's units: one per variable and one per byte of each string value. The fast tier computes them
  from its locals.
- **Run sites keyed by variables.** They count the key when the walk starts, or at each lookup when the element binds
  a variable of the key, through the library's site state.
- **Errors.** An evaluation error of a binding's expression fails the predicate.
- **Left recursion.** An eligible leader reads no variables. The compile-time rule on bindings before left calls is
  unchanged.

**Proof sketch, Theorem B3.** The fast tier's variable environment at each call equals the exact tier's, by the
scoping and restore rules above. So the memo keys, their units, the predicates' results and the bindings' values are
the same. Variables add no event of their own beyond keys and the values that bindings build, which the evaluator
or the fragment charges as above.

### `#stream` and the CSV grammar

`Parse` and every other entry point that is not a stream treat `#stream` as an ordinary repetition
([Streaming](../../../spec/runtime/streaming.md#grammar)). The static facts that `#stream` changes all come from the
Exec-stage module that both tiers read:
- a body with `#stream` has no value-free twin;
- no text capture in a grammar with `#stream`;
- a `#stream` repetition is no scan site.

So the fast tier serves the batch entry points of a grammar with `#stream`. Only the stream entry points keep the
exact tier, as record 092 states.

The CSV grammar is in record 092's first subset under this reading:
- It has no predicate, binding, variable, left recursion, Operators Rule or recovery.
- `!$$` is a negative lookahead, which is in the subset.
- No rule of it is memoized in an ordinary parse by record 092's policy. Once record 097 lands, its rules that call
  no rule and are not scan-only, such as `field`, store threshold entries for their long evaluations.
  Those are memo entries, which the fast tier keeps as it keeps the rest of the memo.

Its record loop has no failure summary: a lookahead has none, and the start set treats `!$$` as nullable before every
character. So the loop's exit is ordered: at the end of the input it evaluates the element, whose `!$$` fails at
once and adds the unit of the call of `record`. A refinement of the start set for `!$$` would save that one test per
input, which is not worth a change to record 095.

### TypeScript

TypeScript gets its fast tier in record 092's stage 8, and the subset of this record applies there unchanged: the
proofs argue from the events of the specification, which are the same on every backend. Until then, generated
TypeScript is unchanged.

One difference matters when that stage lands. TypeScript strings are UTF-16, and the library counts a comparison as
the smaller of the two operands' UTF-8 lengths, computed from each operand. The in-place comparison must count the
same, which an operand shorter in UTF-16 need not decide. Counting the longer operand can stop once it passes the
other's UTF-8 length, so the cost stays within that of the comparison.

### The control and record 092

The parts of this record are parts of the fast tier of G480 under the control `go-fast-tier`, for the reasons record
092 gives:
- they change the code of the same functions;
- they mean nothing without the fast tier's entry;
- they are tested together against the exact tier.

The fast tier prints its own predicate forms, so the settings `text-dispatch` (G070) and `field-compare` (M120) shape
only the exact tier.

Record 092 carries these amendments:
- **Subset.** Its subset paragraph links here.
- **Bail-out 1.** It covers an action's run-time error. A predicate's error is a failure point, which is fatal only
  where record 092's fixpoint makes it fatal.
- **Non-goals.** "Streams" there means the stream entry points.
- **Subset, clarified.** Captures, `#atomic`, and the attributes `@error` and `@diagnostic` are in it. The attributes
  change only diagnostics, which the fast tier never reports. Captures change more than values: whether a call's value
  is used decides whether it evaluates the rule or its value-free twin, two rules with memo entries and counters of
  their own, so captures change the units. The fast tier calls the rule or the twin exactly where the exact tier
  does, from the same Exec-stage module, so its memo and units are the same. The XML and CSV claims of this record
  rely on this.
- **Cuts.** Its subset excludes `#cut`, as [Left recursion](#left-recursion) states.

## Alternatives Considered

- **Replay the first step's units for the base alternatives in the final step.** This is unsound wherever a base
  alternative calls a memoized rule or walks a site (see [the proof](#units-outcome-and-value-proof-sketch)). The
  left-recursive calculator is a counterexample. A replay restricted to base alternatives with no memoized call and
  no site walk is exact, but the corpus has no such base alternative, so it is not built.
- **Dispatch over the step alternatives by the character at `cur`.** It would save the first test of the suffix for each
  skipped alternative, whose units are counted either way, but the specification permits a skip only of an alternative that
  begins with a terminal reached through calls of rules other than leaders. Admitting it would be a change of the
  specification for a saving of a few instructions per step.
- **Bail out at run time on a growth outside the shape.** A grammar with such a growth would parse every accepted
  input twice. Static eligibility costs nothing at run time and names the construct.
- **Lower general left recursion: several leaders, levels, contexts.** This needs the growth contexts, kept results
  and step reuse of the specification in the fast tier, which is the exact tier's protocol again. No corpus grammar
  needs it.
- **Materialize captures for the evaluator when the predicate reads them.** This leaves out action units and aborts
  on abandoned paths (see [Predicates through the evaluator](#predicates-through-the-evaluator)).
- **One subset check per entry point for predicates, as today.** One predicate outside the fragment would keep a
  whole grammar exact. A per-construct evaluator call costs only that predicate.
- **Extend G070 to the exact tier under limit controls instead.** This would help the exact tier and leave the
  fast tier's blocker in place. It is independent of this record and can follow with its own measurement.

## Testing

Each check compares against the exact tier: the outcome, the value at the stages that build values, the compute
units (`WithComputeReport`) and the memo report (`SetMemoReport`). It runs with limit controls and with `-no-limits`,
and in both position units. As in record 092, a fast-tier rejection is allowed only as a bail-out, and its rate is
reported per grammar.

**The left-recursive calculator.** The example's inputs, the equal-units corpus of record 083, and inputs generated by
`pkg/sample`, with:
- chains of each operator at the depth boundary (`Depth` at the peak and one less);
- runs of blanks of 16 characters or more, so that the `ws` sites turn hot;
- a `Compute` limit equal to the total and one less.

**A growth corpus.** Small grammars that each exercise one case of the proof, each with generated and mutated
inputs. The fuzzing runs in the long tier, with its seeds in the default tier.
- direct left recursion in the inline form, `a = a "x" / "y"`;
- step rules, as in the calculator;
- several step alternatives, with suffixes that share a first byte and suffixes that do not, all tried in order;
- a base alternative that calls a memoized rule that is not a leader, starting from a cold adaptive policy (the
  `unary` case);
- a base alternative that walks a scan site that turns hot;
- a base alternative that calls a rule that takes threshold entries, once record 097 lands, with an evaluation long
  enough to store one, so that the final step takes the entry;
- a cut in a step rule and a cut that commits the leader's choice, for which the generator must report the cut and
  print no fast tier;
- `a = "y" / a "x"`, whose base alternative comes first and whose steps count no left call;
- a suffix that succeeds empty;
- a right operand that calls L at a later position;
- L called inside and outside a lookahead at one position;
- lookaheads in the body of L and in that of a step rule;
- leaders that are not eligible, for which the generator must report the construct and print no fast tier: several
  leaders on one cycle, hidden left recursion, a predicate in a step rule, a nullable leader, a step rule that is a
  start rule.

**An independent outcome oracle.** The reference evaluator of record 077 reads the grammar through the frontend only.
On the growth corpus it checks the outcome and the value of both tiers, so an error of the shared Core IR shape (a
wrong eligible leader) cannot agree with itself.

**XML and mismatched tags.** The corpus documents, and mutants of each of them:
- end tags with one byte changed, with a letter's case flipped, cut short and extended, and with non-ASCII names
  under both position units;
- processing-instruction targets in all eight case variants of `xml`, and `xmlx`, `xm` and `x`;
- mixed content as `(#PCDATA)` and `(#PCDATA)*`, with and without names.

A predicate grammar adds a false comparison that is absorbed while the parse succeeds, which XML cannot produce, so
that the restore of capture offsets is checked on an accepted input. It also adds texts longer than 4096 bytes, for
the check after a sized event, and `len` of a captured sequence, of a call of a rule whose body is a sequence and of
an `#atomic` sequence, which give 2, the item count, and 5 on `abcde` split as `"ab" "cde"`.

**Mutants that must fail.**
- the replay of the first step's units in the final step;
- a left call that counts no unit;
- a growth that returns the end of the step that stopped it, and one that does not store its result;
- a comparison that counts the longer operand;
- a literal dispatch left on under limit controls, which counts none of the chain's comparisons, and one that leaves a
  literal out;
- capture offsets not restored at an absorbing choice;
- `len` under `CodePoints` without `adj`;
- `len` of a captured sequence taken in place as the length of its range instead of its number of elements, such as
  `x:("ab" "cde") {len($x) == 2}`, which the predicate grammar holds and which the mutant would reject.

**Instruction counts.** Record 092's method: instructions retired under `/usr/bin/time -l`, GC off, N=40 parses less
N=0, repeated twice, through the benchmark queue. It measures `Recognize` of the calculator, XML and CSV in each tier,
and the typed parse after the typed stage. Timings belong to a window that the stage's log records.

## Implementation Sequence

1. **This record**, reviewed and accepted. Record 092 is amended as above.
2. **Stage F1, after record 092's stage 3.** It admits `#stream` grammars in the batch entry points, and adds
   captures as offsets and the in-place fragment for `Recognize`. CSV and XML enter the fast tier. Its timed window
   is log 222 of G480.
3. **Stage F2.** The growth loop for eligible leaders in `Recognize`, with the inline form added to the shape. The
   left-recursive calculator enters. Its timed window is log 223 of G480.
4. **Stage F3, with record 092's stages 4 and 6.** Values of growths, and the evaluator path for predicates outside
   the fragment, with values built at the calls. The library gains an evaluation context over the fast tier's counter,
   which is a protocol change.
5. **Stage F4, after record 092's stage 5.** Variables as scoped locals, keyed memo entries and run sites keyed by
   variables. YAML and the outline example enter, and the variable-reading grammars that stage 5 admits.
6. **TypeScript**, with record 092's stage 8.

Each stage amends this record and lands on its own.

## Decisions

1. **Units of `len` of a node.** The unit table charged "`len` of a string" by its bytes and did not say whether that
   covers a string node. `len` of a node, a string node included, counts no unit: its length comes from its range or
   its element count in constant time, as the Exec IR function that every backend prints computes it: the range's
   length for a string node, and the number of elements for any other node, a tuple or a list node. The
   [Compute Units](../../../spec/runtime/parsing.md#compute-units) table states this. The alternative, charging a string
   node's length in bytes, would have changed every backend and made a constant-time operation count units linear in
   the text.

## Stage F1 as Implemented

Stage F1 implements the captures and the in-place fragment in the Go printer, with these choices of form:
- **Start of a capture.** `flow.setCapture` names the local of the position where the capture's match began, as an
  immediate of the operation, so the exact tier's liveness and printed code are unchanged
  ([operations](../../../spec/flow-ir/operations.md)). A slot is four locals of its frame: start, end, iteration
  count and whether it is set.
- **Widths.** `len` of a string node is the difference of the positions of its two offsets, computed by the host from
  the byte offsets, rather than a running `adj`.
- **Shapes.** `text` and the nil test need a capture whose value is a string node or a list node over the whole
  match, and `len` of a list node needs a repetition of the capture itself, whose iterations the fast tier counts;
  other captures go through the evaluator at stage F3.
- **Literal sets.** The fast tier takes a literal set exactly as the exact tier's text dispatch (G070) does. The
  alternative, one dispatch in every parse that adds the units of the literals up to the deciding one as one event,
  would check a Compute limit that falls inside the chain differently from the chain. G070 applies to a whole predicate of the
  form `text($x) == "a" || text($x) == "b" || ...`, and only in a parse without limit controls: there it tests the
  text against the distinct literals in one `switch` and counts none of the comparisons, and under limit controls the
  predicate is evaluated as written. The fast tier prints such a predicate when, and only when, the exact tier's
  lowering of it holds the dispatch, with the literals of that dispatch: a `switch` on the text under
  `p.Control == nil`, and otherwise the chain of comparisons in the source's order with its short-circuits, each
  counting its shorter operand and checking the counter, as the specification requires of each sized event. A
  negated set, `text($x) != "a" && ...`, which G070 does not take, is always the chain, as in the exact tier. Both
  tiers therefore count and check the same events in every parse, with and without limit controls, and a setting
  that turns G070 off turns the fast tier's dispatch off with it.
- **Frames.** The frame current at each capture and predicate is found by the control flow of the function, joining
  the frames of the paths that reach a point, not by the order of its statements. A capture or predicate that paths
  reach in different frames keeps the function out of the fast tier. A frame is cleared (`clearVals`) only for a projected
  repetition whose value is built, which a recognizer builds only for a capture that an action reads; reads of
  projected captures are outside the fast subset, and a function that clears a frame stays out too. A reset
  restores the slots of every frame, as the trail does; a predicate reads only those of the frame current at the
  reset before they are set again, since a frame entered after the mark is opened again before it is
  read, so a restore of that frame alone could not be told apart.
- **Named node types.** A rule whose declared type is a named node type converts its value, a string, tuple or list
  node, to a copy with the same base, range and content. The conversion changes no width, count, text or nil-ness,
  so such a rule's captures are taken in place like those of a rule without the type; XML's names are such
  captures.
- **Sites.** The walks of scan and run sites that build values keep their effects on the records: a run site's walk
  gathers one nil element per iteration, whose number is the count of its list.

## Stage F2 as Implemented

Stage F2 implements the growth loop in the Go printer, with these choices of form:
- **Shape.** One analysis of the Core IR gives the shape to both tiers. The direct left calls of the exact tier read
  it without the inline form, as before. The analysis of the fast tier's subset reads it with the inline form and
  leaves out a leader with a step rule that is a start rule.
- **Left calls.** The immediate of `flow.callRule` names the call that reads the growing result
  ([operations](../../../spec/flow-ir/operations.md)), from the same shape, so the fast tier tells it from a call of
  the same leader at a later position. The exact tiers leave the name out, and their printed code is unchanged. A
  function in which the lowering does not name every left call of the shape stays out of the fast tier.
- **Functions.** The leader's call function holds the memo door, the loop and the store. The end of the current
  result, or -1 for the failure that the first step reads, is a local of that function. The body of the leader and
  the functions of its step rules take it as a parameter, which every left call reads.
- **Nesting.** Each step enters the leader's body, and each call of a step rule enters its body, against the nesting
  limit as in the exact tier. The left call enters nothing. The limit is therefore reached at the same point, and no
  static peak is needed at this stage.
- **Store.** The last result is stored after the loop, with its end if it is a match. The entry of a failed growth has
  no end.
- **Parses that enter at a step rule.** The grammar's entry at a step rule is a start rule, so its leader is not
  eligible, and both entry points keep the exact tier only.

## Limitations

- **Unverified.**
  - Stages F3 and F4 and TypeScript are not implemented.
  - The growth corpus has a base alternative that begins with a threshold rule of record 097, evaluated to ends short of
    the threshold, at it and past it. Until that record is implemented, both tiers evaluate the rule again, and the case
    compares those evaluations only. Once both are implemented, the exact tier takes the entry, so the fast tier needs
    the lookup and the store of threshold entries, or an entry point that reaches a threshold rule must keep the exact
    tier only.
  - The reference evaluator checks the outcome of the growths only. `Recognize` builds no value, so the comparison of
    values belongs to stage F3.
  - The mutants of the end of a growth change its result and its store. A mutant that goes on after a step that does
    not end past the current result is not among them: the growth would not end.
  - The fast tier is compared with the exact tier of the same parser, with and without limit controls, in results,
    compute units and the memo that a parse leaves. On the grammars of the predicate cases, the exact tier is compared
    with the engine in results and compute units, so the fast tier meets the engine only through the exact tier; the
    memo is not compared with the engine's, and the generated parsers without limit controls are compared with the
    exact tier in results only, since they count no units.
  - A restore of the slots of the current frame only is not a mutant: it cannot be told apart from the restore of
    every frame (see Frames above).
  - The proofs are sketches against the specification and the Go library's direct left calls; they are not checked by
    a test.
  - The effect on instructions and time is inferred, not measured.
- **Calculator ratio.** The left-recursive calculator keeps the memo doors of its leaders and of the memoized rules
  below them, `unary` among them, until record 092's elision stage. Its fast tier therefore stays above the Operators-Rule calculator's.
