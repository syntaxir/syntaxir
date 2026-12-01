# 087. Operator Terminals and Operator Selection

- **Status**: Proposed
- **Author**: @ornew
- **Date**: 2026-12-01

## Summary

On the benchmark input of 20,000 terms, the generated Go `Parse` of the calculator written as an Operators Rule
(`examples/calculator/calc.sxir`) builds 58,684 string nodes and keeps 42,438. The 16,246 that it drops are all
operator terminals. Record 085 assumed they came from candidates that the longest match tries and discards. They do
not. Each is the operator after the end of a right operand. The inner level matches it, refuses it by its binding
level, and backtracks. The enclosing level then evaluates the `skip` and every operator part at the same position
again, and gets the same match. A third of the longest matches that follow an operand are such refused repeats.
With the repeats that found no operator, 46% of those matches repeat one that an inner level made, and four of every
five operator parts that the parse runs fail at their first character.

This record proposes three mechanisms for the Operators Rule:

- **A. Operator terminals built on application.** The longest match of an operator part whose value is the string
  node of its own match runs the part's value-free form. The node is built from the match's range when an operator
  is applied. A candidate that is never applied builds nothing.
- **B. A settled match carried to the enclosing levels.** When a level ends at a position after trying the operator
  parts there, the enclosing levels that go on at that position take its outcome instead of evaluating the `skip`
  and the parts again.
- **C. Operator selection by the next character.** The longest match runs only the operator parts that can begin
  with the next character. It skips the others as a guard skips an alternative, with the same units and
  expectations.

A and C keep every observable result of the plain evaluation, the [compute
units](../../../spec/runtime/parsing.md#compute-units) included, as record 083's mechanisms do. B can be built the
same way, for parts and a `skip` whose events are fixed. It can also be made the contract: the enclosing levels do
not evaluate the parts again, the repeated work leaves the Cost, and the quadratic cases of the cost contract become
linear. The second option changes the units of every grammar with an Operators Rule. It is the open decision of this
record (Decisions, item 1).

## Motivation

### Measurements

The counts come from generated parsers of current main (`39d79e99e`). Each is built with `-lib embed`, and its
embedded library is instrumented with counters in a scratch copy. Every count is deterministic. The workloads are the
benchmark inputs (`ArithInput(20000)`, 133,457 bytes, and `MinilangInput(300, 0)`, 88,888 bytes).

| Count | Calculator (Operators Rule) | Minilang |
|:--|--:|--:|
| Compute units of `Parse` | 284,019 | 284,767 |
| String nodes built / kept in the tree | 58,684 / 42,438 | 19,502 / 14,100 |
| Operator nodes built (all kept) | 22,438 | 5,101 |
| Longest matches after an operand / of prefix parts | 49,076 / 29,077 | — |
| Operator parts run / matched | 176,305 / 38,684 | 137,722 / 6,301 |
| Matches after an operand that found a part | 36,245 at 19,999 positions | 6,301 at 4,500 positions |
| Matches refused by the level's binding level | 16,246 | 1,200 |
| Units of the `skip` and the parts in refused matches | 48,738 | 9,600 |
| Matches after an operand that found no part | 12,831 at 6,639 positions | 8,402 at 6,000 positions |
| Bytes and allocations of `Parse` | 11.36 MB, 576 | 8.89 MB, 470 |

`Parse` and `Recognize` count the same 284,019 units on the calculator. `Recognize` builds no string node.

The deterministic metrics of the same main (`go run ./bench/metrics collect -parts workloads`, one processor, the
least of five rounds after warm runs) give each route's units, allocations and bytes:

| Route | Calculator units | Calculator allocations, bytes | Minilang units | Minilang allocations, bytes |
|:--|--:|--:|--:|--:|
| Closure engine, `Parse` | 284,019 | 127,869, 13.58 MB | 284,767 | 172,096, 18.60 MB |
| Recursive bytecode VM, `Parse` | 284,019 | 484,514, 22.50 MB | 284,767 | 868,545, 38.19 MB |
| Iterative bytecode VM, `Parse` | 284,019 | 484,675, 22.53 MB | 284,767 | 868,634, 38.22 MB |
| Generated Go, `Parse` | 284,019 | 644, 12.56 MB | 284,767 | 1,092, 15.76 MB |
| Generated Go, `ParseValue` | — | 250, 5.62 MB | — | 1,066, 14.76 MB |
| Generated Go, `Recognize` | — | 15, 0.62 MB | — | 131, 4.94 MB |
| Generated TypeScript, `parse` | 284,019 | — | 284,767 | — |

The units agree on every route, as the specification requires. The counts of matches, parts and terminals in the
first table are those of the compositions that every backend runs, so they are the same on every route. They were
counted on generated Go only. The bytes of a dropped terminal depend on the route's node representation. The
metrics' byte counts differ from the first table's because they are taken on one processor and keep the least
round.

On the calculator:

- **The dropped nodes are the refused matches.** The longest match never discards a candidate there: no two operator
  parts match at one position. The 16,246 dropped string nodes are the terminals of the 16,246 refused matches, each
  built again by the enclosing level that applies the operator. At about 104 bytes a node, they are about 1.7 MB of
  the 11.36 MB of a parse.
- **Every application repeats one match.** The repeated matches are 16,246 that found an operator and
  6,192 that found none (12,831 at 6,639 positions), 22,438 in all. That is one for each operator applied: each
  right operand ends with a match that the level applying the operator evaluates again. They are 46% of the 49,076
  matches after an operand. The `skip` and the parts that they evaluate again count 54,930 units, 19.3% of the parse.
- **Most parts fail at their first character.** Each match after an operand runs the three operator lines of `+ -`,
  `* / %` and `^`, and each start of an operand runs the line of the prefix `- +`. Of the 176,305 parts run, 137,621
  fail, each through a guard on its first character. Record 085 measured where the time of `Recognize` goes on this
  workload: 58% of its samples in the longest match, 23% in the match's own code, 9% in recording expectations and
  8% in resetting after failed candidates.

Minilang shows the same pattern at a smaller share. Its operator lines include parts that call rules, such as the
conditional `"?" t:operation ws ":"` and the postfix call `"(" xs:args? ws ")"`.

### Where Each Backend Builds the Terminal

Every backend runs the loop from the same Exec IR compositions (`longest`, `operatorsExpr`, `operatorsNud`, and the
split forms of the iterative VM). The composition runs an operator part's line with its value and keeps the value in
the attempt. The value is the operator's own node only when the operator is applied. So the terminal of every
candidate that matches is built by the line, on every backend:

- **Generated Go, node values:** the printed function of the line builds the string node where its literal matches.
  The application shapes it into the operator's value.
- **Generated Go, typed values:** the same, with the typed string value.
- **Generated TypeScript:** the printed function of the line, run by the library's `longest`.
- **Closure engine:** the line's compiled expression, run by the engine's copy of `longest`.
- **Recursive and iterative bytecode VM:** the line's Flow body, which returns the value of the operator's
  expression. The application shapes it as `SHAPESINGLE` does.

The front end already compiles each line with or without its value: an operand line whose action reads no local
is compiled without one, as is every line of a value-free twin of the rule. A line inside a rule that builds values
has only its valued form on every backend. The engine's recognition runs the valued program and drops the tree, and
a generated parser has a value-free form of a line only in the program of its recognizer, which is generated on
request. Mechanism A therefore adds no second form: it compiles a span-valued line without its value, so that every
backend runs the one form that the front end gives it.

### Relation to Other Work

- Record 084 shrinks the nodes that the parse keeps. It leaves the dropped nodes out of its scope. Mechanisms A and
  B remove them.
- Record 085 names this record as the lever of the Operators Rule. Its count of about 18,000 discarded nodes was
  close (16,246 here), but their cause is the repeated match, not the longest match's candidates. Record 085's
  operator selection is mechanism C here. The repeated matches are a lever that record 085 did not name; mechanism B
  takes it up.
- The cost contract already states the repeated matches. The Operators Rule paragraph of [Expressions That Repeat
  Cost](../../../spec/runtime/parsing.md#expressions-that-repeat-cost) says that each level that ends at a position
  evaluates the `skip` and tries the operator parts there again. It also says when the right operand of a refused
  part is parsed again. A part that scans, such as a postfix call whose arguments are not closed, makes the repeats
  quadratic in the number of levels that end at one position, as does the right operand in the paragraph's example. The
  conditions for linear cost exempt the repeats only where they cost a constant.
  Whether a level may take the outcome of the levels inside it, and count nothing for it, is an open decision of the
  contract. Mechanism B is where that decision lands.

## Goals

- Build no operator terminal that the parse does not keep.
- Evaluate the `skip` and the operator parts once at each position where the levels of an expression end, and run
  only the parts that can match the next character.
- Keep, on every input, the outcome and the value, the ranges, the expectations at the farthest failure, the
  recovered errors and insertions, the nesting, and the memo state of the plain evaluation. Keep its units, except
  where Decisions, item 1 changes the contract.
- Implement every mechanism on every backend: the closure engine, both bytecode VMs, generated Go node and typed
  parsers, and generated TypeScript. Make each one that is an optimization a setting of [record
  080](080-optimization-management.md), with a differential test against the plain evaluation.

## Non-Goals

- The node representation, which record 084 decides.
- The calls of rules inside operator parts and operands, which records 083 and 085 address.
- Changing which operator the longest match selects, the binding levels, the cut scope of an operator part, or the
  calls before consuming input that a nullable operand makes.

## Design

### Common Rule

Mechanisms A and C, and B in its equal-units form, follow the common rule of [record
083](083-fewer-evaluations-at-equal-units.md#common-rule-equivalence-to-the-plain-evaluation). Where one of them
runs, it must leave six things as the plain evaluation leaves them:

1. the position, value and success;
2. the unit total and the limit decision;
3. the nesting;
4. the expectations;
5. the memo state;
6. the recovered errors and insertions.

Record 083 applies its mechanisms only where these conditions hold:

- **Statically:** the rules involved contain no `#recover`, `#missing`, predicate, binding, variable read or
  `#stream`, and no call names a binding level.
- **At run time:** the parse is not a Document parse, is not observed or traced, and does not insert missing tokens.

Each mechanism here states which of them it needs and why it can do without the others:

- **A** needs none of them but one static condition of its own (no `#missing` literal in the line), because it
  removes no event and touches no memo.
- **C** needs no run-time condition and one static condition of its own (a line whose first terminal may insert its
  text is always tried), because it skips only lines that would fail at a terminal reached without a call.
- **B in its equal-units form** needs all of them, together with conditions of its own on the events that it
  carries.

### Mechanism A: Operator Terminals Built on Application

An operator line is **span-valued** when the value of its operator part is one string node that covers exactly the
part's match. That holds when the part is a literal, a character class, `.`, a choice of those, or an expression
under `#atomic`, and the line has no capture. Its value is then a function of the start and end of the match: the
string node of the input in that range ([Parser Expressions](../../../spec/language/parser-expressions.md)),
labelled with the rule's name in its source information, as the line labels it today. The node holds the matched
text, so a case-insensitive literal needs no other data.

An `#atomic` that contains `#recover` is span-valued: its value is still the string node of its range, and the
errors that it recovers are kept in the attempt, as for any line. A line that contains a literal under `#missing`, or
calls a rule that can reach one, is not span-valued, because the value of an inserted literal is not its range.

For a span-valued line, the longest match runs the value-free form of the line. The attempt keeps the range and no
value. The application builds the string node from the range when it shapes the operator's value, as the operation
`opr.build` and the instruction `SHAPESINGLE` shape the value of the line today. Where the operator has an action
that does not read `$op`, nothing reads the node, and it is not built at all.

Equivalence: the value-free form of a line matches the same input with the same units, expectations, nesting and
memo effects, as the value-free twins of rules do. The value built from the range is the value that the line would
have built. Units do not count the values that the parse builds rather than an action. Ranges and source information
come from the same range and the same rule name.

Since a span-valued line can insert nothing, the parse that inserts missing tokens runs the mechanism too, and no
condition is tested at run time. Documents, streams and observed parses run it as well, since it removes no event.

### Mechanism B: A Settled Match Carried to the Enclosing Levels

The **settled outcome** at a position p is what one iteration of the loop after an operand computes there before it
applies anything:

- the result of the `skip`;
- the longest match of the infix and postfix parts, or none;
- whether a candidate failed after a cut.

Each level that ends at p after computing it backtracks to p and returns. Every enclosing level whose right operand
or prefix operand ended at p then applies its operator. It begins its next iteration at p, where it computes the same
outcome. That outcome depends only on the input at p, on the variables that the parts and the `skip` read, and on the
nesting, which is shallower at the enclosing level.

The level that computes the outcome keeps it in the **carry** of the Operators Rule's activation. The carry holds:

- the position p;
- the attempt;
- whether a candidate failed after a cut;
- the units that the evaluation counted from the start of the iteration;
- the nesting at which it ran;
- in the contract form, the failure of the right operand of the attempt's part, keyed by the part and the minimum
  binding level at which the right operand was parsed.

**Scope.** An activation is one evaluation of the rule's body: a call that the memo does not answer, or one step of
a growth. An Operators Rule whose operands are nullable is grown as left recursion, and each growth step evaluates the
body anew, so each step is an activation of its own and begins with an empty carry. The carry is saved at every call
of a rule and restored when the call returns, as the cut state of the operator parts is. So a carry never passes into
a nested activation, such as an operand `"@" f:other` where `other` is another Operators Rule, or the same rule
called through a level, and never passes out of one that ends at the same position. A memo answer therefore leaves
the carry of the caller as an evaluation of the call would.

**Taking and replacing.** An iteration of the loop after an operand takes the carry instead of evaluating if it begins
at p, at a nesting no deeper than the carried one. Any other iteration evaluates and replaces the carry with its own
outcome, and a backtrack of the activation to a position before p clears it. Each level still makes its own checks
with the carried attempt: its minimum, its bound, the last non-associative level and the guard of an empty
application. A level that refuses the attempt again leaves the carry in place for the level around it.

**Right operands.** A level that applies the carried attempt's part parses its right operand at other positions, and
the iterations there replace the carry. The level saves the carry before the right operand and decides after it:

- if the right operand matches and ends at q, the carry that it left stays: it is the outcome at q, which the level
  takes in its next iteration;
- if the right operand fails, the level restores the saved carry. In the contract form it also records the failure,
  keyed by the part and the minimum binding level of the right operand.

The saved carries are held where each form keeps the parse of a right operand: on the call stack of the recursive
forms, in the record of the expression on the iterative VM. Their number is bounded by the nesting of the levels.

The two forms of the contract differ in what the carry may hold and what it counts.

**Equal units (no change of the contract).** The carry is kept only where the outcome's events are fixed by the input
at p:

- **statically,** the `skip` and every operator part that the match evaluated beyond the test of its first character
  meet the static conditions of the Common Rule, and call only rules that are not memoized in an ordinary parse and
  not on a left-recursion cycle;
- **at run time,** the parse meets the run-time conditions of the Common Rule. A Document parse memoizes the
  transient rules, so a call of `ws` in the `skip` is answered by the memo when the level around evaluates the `skip`
  again: on the calculator in a Document, `1*2 +3` counts 3 units for the inner level's `skip` and `+` at the space,
  and 2 for the level of `*`. An observed or traced parse reports the calls that the carry removes, and a parse that
  inserts missing tokens can insert in the parts.

Taking the carry counts the units recorded in it, with one check of the counter after them.

- Units: the evaluation again would count the same events, so it counts the same total. A check sits after the
  events counted together, as record 083 allows.
- Nesting: the enclosing level is no deeper, and the evaluation made no call deeper than the limit at the carried
  depth.
- Memo state: the events touch no memo, since the rules they call are not memoized in this parse.
- Expectations: the evaluation again would record the same items at the same positions. Those are already recorded,
  so the farthest position, the set of items and the first-recorded order of messages are unchanged.
- Recovered errors and insertions: none are possible.
- Captures and the variable environment: those of the carried attempt are what the evaluation would rebuild, since
  the parts bind and read no variable.

The carry does not cover the right operand in this form. A part that the enclosing level applies has its right
operand parsed by that level, as today.

**Carried outcomes count nothing (a change of the contract).** Every outcome is carried, whatever the parts and the
`skip` call or read, in every parse. The right operand is also covered: an enclosing level that would parse the right
operand of the carried attempt's part takes the recorded failure if its key matches. The minimum binding level of a
right operand depends only on the part, so the key always matches at one position; it is kept in the key so that a
mismatch cannot pass unseen. Reaching the nesting limit ends the parse, so a recorded failure is never one that a
shallower parse would turn into a match. Taking a carry or a recorded failure counts nothing.

The plain evaluation is defined with the carry: the specification states that the levels of one activation that end
at one position share one evaluation of the `skip` and the operator parts there, and one parse of the right operand
of a refused part. That is the reuse proposed for the cost contract, keyed by the activation and the position.

- Units drop by the repeated work: on the calculator by 54,930 units, from 284,019 to 229,089.
- The quadratic cases of the cost contract become linear. In the example of Expressions That Repeat Cost, the right
  operand of `*` fails once, and each `^` level around takes the recorded failure. With a part that passes a cut in
  that right operand, such as `level top { infix left "!" #cut "x" }` on the input `a^-a^-b*a!;`, the right operand
  runs iterations of its own before it fails; the saved carry is restored after them, so the levels around still take
  the failure.
- The rules that a part calls make fewer calls, so the memo receives fewer lookups and stores. In a Document, the
  memo holds what the carried evaluation stored, as the plain evaluation defines it.

Value, success, expectations, nesting, recovered errors and insertions are as in the equal-units form. An outcome
that recovered errors or inserted tokens carries its errors and insertions in the attempt, as the attempt of a longest
match does today. The units of that attempt are counted once, where the level that evaluated the parts stores it:
1 for each insertion copied into the attempt and 1 for each entry of recovered errors taken there, under the rows of
Compute Units for results that are stored. A level that takes the carry neither stores the attempt again nor reuses a
stored result, so it counts nothing for them; applying the attempt records its insertions and errors on the path as
the application of an attempt does today. The conditions for linear cost lose the exemption of the repeated matches:
the enclosing levels repeat nothing.

In either form, the carry holds no value but the attempt's. With mechanism A, a carried span-valued attempt holds
none at all.

### Mechanism C: Operator Selection by the Next Character

For each list of operator parts (the prefix parts, and the infix and postfix parts), the compiler computes the first
characters of each line. These are the characters with which it can examine the input first, as the guards compute
them. From them it computes a table from the next character, or the end of input, to the lines that can match there:

- every line whose first characters include the character;
- every line that can match nothing, or whose first terminal is not reached through the first items of sequences,
  captures, discards and `#atomic` alone, with no call and no `#cut` on the way;
- every line whose first terminal is a literal under `#missing`, since a parse that inserts missing tokens can
  match it where the next character is not its own.

The second group is always tried. A character outside the table's range, such as a non-ASCII code point, maps to the
lines that can begin with any such character, together with the second group.

The longest match then runs the lines of the table's entry, in declaration order, and skips the rest. A skipped line
would fail at its first terminal: it would consume nothing, count no unit, pass no cut and record only the
expectations of that terminal at the position. The skip records those expectations, in declaration order among the
lines that run, where recording them can change the reported ones. In a parse that does not record expectations, it
moves the farthest position to the position as the failure would. The test of the next character is no event.

The common case of one candidate needs no backtracking between candidates. A list whose lines are all single
literals, such as `"<" / "<=" / "<<"` spread over several levels, can match them in one pass over a table of their
characters. The units of each literal that matches are counted and the expectations of each that fails are recorded,
as the evaluation of the lines would count and record them.

This is the skip by the next character that [Evaluations of
Rules](../../../spec/runtime/parsing.md#evaluations-of-rules) admits for the alternatives of a choice, applied to the
lines of a longest match. Every parse runs it, a Document parse included. The skip of a guard in a Document must
leave the memo as the evaluation would, and the way to a skipped line's terminal passes no call, so the memo is not
involved. The trivia skip, which passes calls, is the one that a Document parse evaluates instead, and C has no such
form.

### Settings and Backends

| Setting (proposed name) | Kind | Mechanism |
|:--|:--|:--|
| `operator-terminals` | build | A: the elaboration marks span-valued operator lines in Core IR. Every backend runs their value-free forms and builds the node at the application. |
| `carried-operator-matches` | build | B in its equal-units form: the elaboration marks the lines and the `skip` whose events are fixed, and the Operators Rule is lowered to the loop with a carry. |
| `operator-dispatch` | pass | C: a Core pass computes the table of each operator list. Flow carries it in the Operators Rule table, and the lowering selects the dispatching form of the longest match. |

The kinds follow record 080 and the settings that exist:

- A and B are `build`: the build of the Core IR decides, from the checked program, the form in which Core runs the
  line or the rule before any pass rewrites it. A is decided where the elaboration decides today whether an operand
  line is compiled with its value. B is a property of the rule read from the classification (which rules are
  memoized, which are on a cycle), and the lowering only follows the mark, as `direct-left-calls` selects the form
  of a left-recursive rule. Neither rewrites Core, which is why `pass` does not fit.
- C is `pass`, as `guards` and `dispatch` are: it computes from Core the data of a dispatch, the first characters of
  each line, after the passes that can change them.

If B becomes the contract, it is no setting. The loop with the carry is then the only form, and it is an
implementation design.

Each setting selects a form when the parser is built or generated. The library function or composition that the
generated code calls differs by setting; no test is added at run time on the path without the mechanism, as record
080 requires of a setting. The compositions gain the forms as feature specializations, as `units` and `missing`
specialize them today.

Backends:

- **Closure engine, generated Go and TypeScript:** the compositions print the forms. The libraries hold the carry in
  the parser state, and the call of a rule saves and restores it with the cut state, so that it belongs to one
  activation.
- **Bytecode VMs:** the Operators Rule table gains, per line, whether it is span-valued and whether its events are
  fixed, and per list the dispatch table. That is an instruction-set version change in
  `spec/bytecode/README.md`. The iterative VM's split forms gain the carry in the record of the expression
  (`exprLoop` and `exprLed` take or set it) and the selection in `longestNext` and `longestStep`. A loaded module
  without the new fields evaluates the plain way.

### Specification Changes

- **[Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules):** admit the skip of mechanism C
  for the lines of a longest match.
- **Mechanism B, equal-units form:**
  - admit that the levels that end at a position may take the outcome of the `skip` and of the operator parts that
    an inner level computed there, counting its units, where those events are fixed;
  - [Compute Units](../../../spec/runtime/parsing.md#compute-units) needs no change.
- **Mechanism B, as the contract:**
  - rewrite the Operators Rule paragraph of [Expressions That Repeat
    Cost](../../../spec/runtime/parsing.md#expressions-that-repeat-cost) and the operator-part continuations of
    [Conditions for Linear Cost](../../../spec/runtime/parsing.md#conditions-for-linear-cost);
  - state in [Compute Units](../../../spec/runtime/parsing.md#compute-units) that a carried outcome counts nothing;
  - in Compute Units, state that an attempt carried to a level counts its insertions copied into it and its entries
    of recovered errors once, where the level that evaluated the parts stores it, and that taking it is not a reuse
    of a stored result;
  - update the linear-cost proof (`spec/proofs/linear-cost.md`) and the negative control of the right-associative
    and prefix parts.
  - The code that classifies the cost changes with it:
    - the classifier of the cost contract and its rewrite of the conditions, in the complexity analysis package
      (`internal/analysis/complexity`): the exemption of the repeated matches becomes unconditional;
    - the lint checks that report the cost classes (`internal/analysis/lint`);
    - the triage data of the complexity tests (`internal/testing/complexitytest`): the findings that enclosing levels
      repeat operator parts, and that an operator part does not commit against the parts that the enclosing levels
      try, as in the corpus grammars of CEL, CUE, Minilang and TypeScript, are checked again, those that the carry
      makes linear are removed, and the negative control is restated;
    - the reference and conformance interpreters of Exec IR (`internal/ir/code/exec/ref` and
      `internal/ir/code/exec/conform`), which run the loop with the carry.
- **`spec/exec-ir/compositions.md` and `spec/exec-ir/operations.md`:** the forms of the loop and of the longest
  match, and the operations of the carry.
- **Record 076, Obligations of Optimization Passes:** name the value-free run of a span-valued line, and the skip of
  a line, as forms that keep every event.

## Decisions

These are open. Each lists the options and the recommendation.

### 1. The Contract of the Carried Match

- **Recommended: the carry counts nothing, and it is the contract.**
  - The repeated `skip` and operator parts are work that the parser need not do, so the units, which bound the
    attack surface, should not count them.
  - It makes the quadratic cases of the cost contract linear, which no unit-preserving form can do: their parts
    call rules and scan, so their events are not fixed.
  - It removes a special case from the conditions for linear cost.
  - It is one mechanism for both the speed and the contract.
  - Its cost:
    - the units of every grammar with an Operators Rule change, on every backend;
    - the classification text, the linear-cost proof and the deterministic metrics change with it;
    - the mechanism is no longer a setting, so it cannot be bisected.
- **Alternative: equal units, and no reuse in the cost contract.** The carry holds only outcomes whose events are
  fixed, outside Documents, observed parses and parses that insert, and counts their units again. The cost contract
  decides that levels do not share the outcome at a position.
  - It needs no change of the units, keeps the units of record 085's constraint, and is a setting.
  - On the calculator it removes the same work in an ordinary parse. Its `skip` and parts are fixed.
  - The quadratic cases of the cost contract stay in it, and the classifier's exemption of the repeated matches
    stays conditional on their cost being constant.
- **Alternative: no carry.** Only mechanisms A and C. This drops the 46% of repeated matches, the largest part of the
  lever.

### 2. Setting Names and Kinds

- **Recommended:**
  - `operator-terminals` (build) for A;
  - `operator-dispatch` (pass) for C;
  - `carried-operator-matches` (build) for B only in its equal-units form.
- **Alternative:** one setting for all three, named for the Operators Rule. It could not isolate their effects, which
  record 080 requires of separable mechanisms.

## Alternatives Considered

- **Lazy terminals alone, as record 085 named them.** On the calculator they remove the 16,246 nodes, and nothing
  else. The repeated match still evaluates the `skip` and three lines. Mechanism B removes the same nodes and the
  work. A is still needed for the candidates that overlapping operators discard, as in `<` and `<=`, for refusals
  that no enclosing level applies, and for failed right operands.
- **Reordering the lines so that the common operator comes first.** It changes nothing: each line fails at its guard
  anyway, and the longest match must try them all.
- **Compiling the Operators Rule to precedence climbing with a single operator scan.** It is the plain algorithm
  without the repeated levels, so it is mechanism B, but without its conditions. It would change the units and the
  memo silently where the parts call rules.
- **Building the terminal from the attempt only in generated Go.** Every backend runs the same compositions.
  Splitting them would leave the other backends with the slower path for no reason of semantics.

## Implementation Sequence

1. **Differential harness for the Operators Rule.** It extends the harness of record 083 with:
   - the calculator and Minilang;
   - grammars with overlapping operators (`<`, `<=`, `<<`, `<<=` on several levels), `#ignorecase` operators,
     postfix and conditional parts that call rules, a `skip` that calls a memoized rule, parts that read variables,
     `#cut` parts, empty infix parts, nullable operands and level-restricted calls;
   - the quadratic inputs of the cost contract, and the same with a part that passes a cut in the right operand
     (`level top { infix left "!" #cut "x" }` added to the example's grammar, on `a^-a^-b*a!;` repeated);
   - Document parses of the calculator with trivia between operands, such as `1*2 +3`, edited and parsed again.

   It compares outcomes, values, ranges, expectations and messages, errors, units, limit decisions at a range of
   limits, nesting at `Limits.Depth`, and memo states, for each setting on and off and on every backend. Mutants must
   fail it:
   - a carry taken at another position, or at a deeper nesting;
   - a carry not cleared by backtracking;
   - a carry leaked across activations: not saved and restored at a call, so that a nested activation that ends at
     the same position hands its outcome to its caller, or a growth step takes the carry of the step before;
   - a carry lost across a failing right operand: not restored after it, so that the levels around parse the right
     operand again (contract form);
   - a recorded right-operand failure taken under another part or minimum binding level (contract form);
   - a carry taken in a Document parse, an observed parse or a parse that inserts (equal-units form);
   - a dropped or doubled carried charge (equal-units form);
   - a skipped line whose expectations are not recorded;
   - a table that drops a line;
   - a span-valued value built with the wrong range.
2. **Mechanism A** on every backend. It changes no event, so the harness and the byte counts decide it.
3. **Mechanism B**, after Decisions, item 1, with the specification change, and the proofs when it is the contract.
4. **Mechanism C** with its specification change.
5. **Record 076, the optimization catalog and `spec/exec-ir`**, with each step. Each setting's measurements go in the
   optimization log.

## Testing

- The differential harness above: the calculator and a short corpus in the default tier, the full corpus in the long
  tier.
- The deterministic metrics: units on every route (unchanged by A and C, unchanged or lower by the recorded
  difference for B), and allocations and bytes of `Parse` and `ParseValue`, which A and B lower.
- The counts of this record as a test of the calculator: string nodes built equal those kept, and matches after an
  operand equal the positions where one ends.
- For the contract form of B, the quadratic inputs of the cost contract are measured linear on every backend: the
  right-operand example of Expressions That Repeat Cost, the same with a cut in the right operand, and a postfix
  call part whose arguments are not closed.

## Performance and Results

### Expected Results

On the calculator, with every mechanism:

- **Matches after an operand:** 49,076 → 26,638. The 22,438 repeats go, and their `skip` calls with them.
- **Operator parts run:** 176,305 → about 22,438, one per candidate that can match.
- **String nodes built:** 58,684 → 42,438, about 1.7 MB less per parse (15%). The bytes of `Parse` drop from
  11.36 MB to about 9.7 MB before record 084.
- **Units:** unchanged in the equal-units form. In the contract form, 284,019 → 229,089.

Time is not supported by measurement yet. The longest match is 58% of the samples of `Recognize`. These mechanisms
remove nearly half of its matches and seven of eight of the parts it runs, so the estimate is 30–45% of the parser's
own work on this workload, above record 085's 20–35%. A timing window decides it.

### Measurement Plan

In one timing window, base and candidate built from the same main, interleaved:

- `BenchmarkParse/Arith_OperatorsRule/generated/codepoints`
- `BenchmarkParse/Arith_OperatorsRule/generated/bytes`
- `BenchmarkParse/Arith_OperatorsRule/generated_ast`
- `BenchmarkParse/Arith_OperatorsRule/go_parser`
- `BenchmarkRecognize/Arith_OperatorsRule/generated`
- `BenchmarkParse/Arith_OperatorsRule/closure/codepoints`, `bytecode/codepoints`, `iterative/codepoints`
- `BenchmarkParse/Minilang/generated/codepoints` and `BenchmarkRecognize/Minilang/generated`, as the second Operators
  Rule workload and a check that parts which call rules lose nothing.
- `BenchmarkIncremental/closure/document` and `BenchmarkIncremental/generated/document`, on Minilang, for the Document
  parses that A and C run (and B in its contract form).

Generated TypeScript has no timing row in the benchmarks of this repository. Its units are checked by the
deterministic metrics, and its time is not measured by this plan.

Each `-bench` pattern is run on its own, since a slash applies to every level. Each setting is measured alone against
the profile's defaults, and all three together. The deterministic metrics (`go run ./bench/metrics collect -parts
workloads`) give units, allocations and bytes on every route, before and after.

## Limitations and Open Questions

- Decisions, items 1 and 2 are open.
- Mechanism A covers only span-valued lines. A line whose operator part is a sequence, such as `"!" "="`, keeps
  building its tuple node, since its inner ranges are not a function of its own range. Overlapping operators are
  usually written as single literals, which A covers.
- The time estimate rests on the profile shares of record 085, taken on another machine under load.
