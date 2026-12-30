# 087. Operator Terminals and Operator Selection

- **Status**: Accepted
- **Author**: @ornew
- **Date**: 2026-12-01

## Summary

On the benchmark input of 20,000 terms, the generated Go `Parse` of the calculator written as an Operators Rule
(`examples/calculator/calc.sxir`) builds 58,684 string nodes and keeps 42,438. The 16,246 that it drops are all
operator terminals, and none is a candidate that the longest match tries and discards. Each is the operator after
the end of a right operand. The inner level matches it, refuses it by its binding level, and backtracks. The
enclosing level then evaluates the `skip` and every operator part at the same position again, and gets the same
match. A third of the longest matches that follow an operand are such refused repeats.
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
units](../../../spec/runtime/parsing.md#compute-units) included, as record 083's mechanisms do. B is a change of
the cost contract: the enclosing levels do not evaluate the parts again, the repeated work leaves the Cost, and the
quadratic cases of the cost contract become linear. It changes the units of every grammar with an Operators Rule
(Decisions, item 1).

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
counted on generated Go only. The bytes of a dropped terminal depend on the route's node representation.

On the calculator:

- **The dropped nodes are the refused matches.** The longest match never discards a candidate there: no two operator
  parts match at one position. The 16,246 dropped string nodes are the terminals of the 16,246 refused matches, each
  built again by the enclosing level that applies the operator. At about 104 bytes a node, they are about 1.7 MB of
  the 12.56 MB of a parse.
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
- Record 085 names this record as the lever of the Operators Rule, with the count and the cause of the dropped nodes
  measured here. Its operator selection is mechanism C here.
- The cost contract already states the repeated matches. The Operators Rule paragraph of [Expressions That Repeat
  Cost](../../../spec/runtime/parsing.md#expressions-that-repeat-cost) says that each level that ends at a position
  evaluates the `skip` and tries the operator parts there again. It also says when the right operand of a refused
  part is parsed again. A part that scans, such as a postfix call whose arguments are not closed, makes the repeats
  quadratic in the number of levels that end at one position, as does the right operand in the paragraph's example. The
  conditions for linear cost exempt the repeats only where they cost a constant.
  This record decides that a level takes the outcome of the levels inside it and counts nothing for it (mechanism B,
  Decisions, item 1).

## Goals

- Build no operator terminal that the parse does not keep.
- Evaluate the `skip` and the operator parts once at each position where the levels of an expression end, and run
  only the parts that can match the next character.
- Keep, on every input, the outcome and the value, the ranges, the expectations at the farthest failure, the
  recovered errors and insertions, the nesting, and the memo state of the plain evaluation. Keep its units, except
  for the repeated work that mechanism B removes from the Cost.
- Implement every mechanism on every backend: the closure engine, both bytecode VMs, generated Go node and typed
  parsers, and generated TypeScript. Make A and C settings of [record 080](080-optimization-management.md), with a
  differential test against the plain evaluation.

## Non-Goals

- The node representation, which record 084 decides.
- The calls of rules inside operator parts and operands, which records 083 and 085 address.
- Changing which operator the longest match selects, the binding levels, the cut scope of an operator part, or the
  calls before consuming input that a nullable operand makes.

## Design

### Common Rule

Mechanisms A and C follow the common rule of [record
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

Mechanism B is not under the common rule. It changes the plain evaluation itself, and it is stated with the
obligations that it keeps and the units that it removes.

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

With mechanism B, that is where the memory goes down. The carry selects each operator once, so no repeated selection
builds a node that the parse then drops; an operator that is applied builds its node with the mechanism or without
it when its action reads `$op`, or when it has no action and its tuple holds the node. On a chain of operators, the
mechanism saves memory only for the operators whose actions ignore `$op`.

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
- the nesting at which it ran;
- the environment of the variables when the iteration began, by its identity: an assignment that gives a variable
  another value makes a new environment, and one of a value equal to the one the variable holds (`env.bind`) keeps
  it, in a Document parse too, where the binding of a string holds the stamp of its assignment, so a Document parse
  takes the carries of an ordinary parse and counts its units. (Amended 2026-12-02: the key first held only the variables that the `skip` and the parts read, directly or
  through the rules they call. Between a keep and a take in one activation, a variable can change only by an
  applied attempt that matches no input and binds it; every other path back to the position backtracks before
  it, which clears the carry. The two keys differ on such iterations, and they are reachable: with
  `operand "a"?`, `level { infix right { y := 2 } }`, `level { prefix "-" }` and
  `level { postfix "!" ("ab")* "?" }`, on `-a!abab` the level around the prefix takes the outcome of the parts from
  the carry and applies the empty infix part, which binds `y`, and its right operand, an empty operand at the same
  position and no deeper than the carry, tries the parts again, where a key of the read variables, which holds
  none, would take the carry. Holding the whole environment compares one identity in constant
  time on every backend, needs no read set in the compiled grammar and no identity for the assignments of an
  ordinary parse. It takes no carry across such an attempt, whatever variable the attempt binds, which costs at
  most one evaluation of the `skip` and the parts for each application of such an attempt.)
- the newest insertion of a missing token on the path when the iteration began, or none. Each insertion recorded on
  the path is a new one, also when an attempt is applied or a seed installs its insertions, so the newest insertion
  identifies the whole path. (Amended 2026-12-01: the key first left out the insertion path. Whether a literal may
  insert its text depends on the insertions on the path, so an iteration on another path can settle another
  outcome: with `infix left #cut "+" #missing` below `infix left "*"` and the operand `"x" #missing`, the right
  operand of `*` in `x*x` inserts `x` after the enclosing level applied the carried `+`, and an evaluation there
  cannot insert `+` again, which fails the expression through the cut. An identity of the newest insertion
  compares in constant time and needs no work when an insertion is recorded; invalidating the carry at each
  insertion would also have to see the insertions that a backtrack removes, which change the path as well.)
- the failure of the right operand of the attempt's part, if one was parsed and failed, keyed by the part and the
  minimum binding level at which the right operand was parsed.

**Scope.** An activation is one evaluation of the rule's body: a call that the memo does not answer, or one step of
a growth. An Operators Rule whose operands are nullable is grown as left recursion, and each growth step evaluates the
body anew, so each step is an activation of its own and begins with an empty carry. The carry is saved at every call
of a rule and restored when the call returns, as the cut state of the operator parts is. So a carry never passes into
a nested activation, such as an operand `"@" f:other` where `other` is another Operators Rule, or the same rule
called through a level, and never passes out of one that ends at the same position. A memo answer therefore leaves
the carry of the caller as an evaluation of the call would.

**Taking and replacing.** An iteration of the loop after an operand takes the carry instead of evaluating if it begins
at p, at a nesting no deeper than the carried one, with the same newest insertion on the path and in the environment
that the carry holds: no assignment since gave a variable another value, other than one that backtracking undid.
Any other iteration evaluates and replaces the carry with its own outcome, and a backtrack of the activation to a
position before p clears it. Each level still makes its own checks with the carried attempt: its minimum, its bound,
the last non-associative level and the guard of an empty application. A level that refuses the attempt again leaves
the carry in place for the level around it.

**Right operands.** A level that applies the carried attempt's part parses its right operand at other positions, and
the iterations there replace the carry. The level saves the carry before the right operand and decides after it:

- if the right operand matches and ends at q, the carry that it left stays: it is the outcome at q, which the level
  takes in its next iteration;
- if the right operand fails, the level restores the saved carry and records the failure in it, keyed by the part
  and the minimum binding level of the right operand.

An enclosing level that would parse the right operand of the carried attempt's part takes the recorded failure if
its key matches. The minimum binding level of a right operand depends only on the part, so the key always matches at
one position; it is kept in the key so that a mismatch cannot pass unseen. Reaching the nesting limit ends the parse,
so a recorded failure is never one that a shallower parse would turn into a match. A level never takes the recorded
failure of a part that passed a cut: that failure fails every level up to where the carry is restored, cleared by a
backtrack or dropped with the activation, so taking a recorded failure needs no check of a cut.

The saved carries are held where each form keeps the parse of a right operand: on the call stack of the recursive
forms, in the record of the expression on the iterative VM. Their number is bounded by the nesting of the levels.

**Contract.** Every outcome is carried, whatever the parts and the `skip` call or read, in every parse: ordinary,
Document, stream, observed and inserting parses alike. Taking a carry or a recorded failure counts nothing. The plain
evaluation is defined with the carry: the specification states that the levels of one activation that end at one
position share one evaluation of the `skip` and the operator parts there, and one parse of the right operand of a
refused part. That is a reuse in the cost contract, keyed by the activation, the position, the insertion path and
the environment of the variables.

- **Units** drop by the repeated work: on the calculator by 54,930 units, from 284,019 to 229,089.
- **The quadratic cases of the cost contract become linear.** In the example of Expressions That Repeat Cost, the
  right operand of `*` fails once, and each `^` level around takes the recorded failure. With a part that passes a cut
  in that right operand, such as `level top { infix left "!" #cut "x" }` on the input `a^-a^-b*a!;`, the right
  operand runs iterations of its own before it fails; the saved carry is restored after them, so the levels around
  still take the failure. The conditions for linear cost lose the exemption of the repeated matches: the enclosing
  levels repeat nothing.
- **Value and success** are those that the evaluation again would give: the outcome depends only on the input at p,
  the environment that the carry holds, the insertion path, and the nesting, and the enclosing level is no deeper.
- **Nesting:** the evaluation made no call deeper than the limit at the carried depth, and the enclosing level is no
  deeper.
- **Expectations:** the evaluation again would record the same items at the same positions. Those are already
  recorded, so the farthest position, the set of items and the first-recorded order of messages are unchanged.
- **Memo state:** the rules that a part calls make fewer calls, so the memo receives fewer lookups and stores. In a
  Document, the memo holds what the carried evaluation stored, as the plain evaluation now defines it.
- **Observability:** an observed or traced parse reports the calls that the carried evaluation made, once.
- **Recovered errors and insertions:** an outcome that recovered errors or inserted tokens carries its errors and
  insertions in the attempt, as the attempt of a longest match does today. The units of that attempt are counted
  once, where the level that evaluated the parts stores it: 1 for each insertion copied into the attempt and 1 for
  each entry of recovered errors taken there, under the rows of Compute Units for results that are stored. A level
  that takes the carry neither stores the attempt again nor reuses a stored result, so it counts nothing for them;
  applying the attempt records its insertions and errors on the path as the application of an attempt does today.
  Taking a carry or a recorded failure evaluates nothing, so it attempts no insertion and charges nothing to the
  budget of missing tokens.

The carry holds no value but the attempt's. With mechanism A, a carried span-valued attempt holds none at all.

### Returned Outcomes

*(Amended 2026-12-29: this section is new.)*

The carry answers one question at each iteration: was the outcome at this position settled already, in the same
state? It pays for the question with a key, which every iteration compares, and with copies: a level saves the carry
before each right operand, and an activation saves the carry of its caller. In a rule in which every operand line and
every infix part consumes input whenever it matches, with token insertion or without, the place in the loop answers
the question, and the form below makes the same matches with no key and no saved carry.

**Condition.** The rule has an infix or postfix part, and no operand line and no infix part is nullable, in a parse
that inserts tokens or in one that does not. An empty match of a prefix or postfix part is no match, so it does not
matter.

**Form.** The outcome that ends a level is left in one register of the parser, the *settled outcome*:

- An iteration that follows an operand line or a postfix part evaluates the `skip` and the parts, and records the
  outcome.
- An iteration that follows a right operand, or the first iteration after a prefix application, takes the recorded
  outcome without a test.
- A level whose right operand fails records that no operator applies, and ends before the operator; if the part passed
  a cut, the expression fails instead.
- An activation leaves no outcome when it ends.

**Why it is the same loop.** Under the condition an application moves the position, so the iterations of one activation
begin at positions that never repeat without a backtrack.

1. *Each iteration that the form takes, the carry gives.* A right operand or the operand of a prefix part ends after
   its last iteration settled an outcome at q, or took one there, and refused it or found none. Nothing runs between
   that iteration and the next one of the level around it: the application builds a value and evaluates no part. So the
   position, the environment and the insertion path are those of the carry, the nesting is no deeper, and the carry is
   valid.
2. *Each iteration that the form evaluates, the carry does not give.* An operand line or a postfix part ended at q
   after consuming input, and no iteration of the activation has begun at q since the last backtrack before q, which
   cleared the carry.
3. *A recorded failure.* After a right operand of a part fails without a cut, the carry holds the attempt with its
   failure. Each level around refuses the attempt by its level, or takes the failure, since the minimum binding level
   depends only on the part. Both end the level before the operator, as no operator does. No level around reads the
   attempt otherwise.

The matches, their order, the units, the expectations, the recovered errors and the insertions are therefore those of
the loop with the carry, and the contract of this mechanism does not change.

**Scope.** The form is an equal form of generated Go parsers, for the Operators Rules that run through functions of
their own, under the setting `returned-operators` (kind `backend`). It is off, and its counts, which decide the
default, are in [optimization record 253](../../optimizations/logs/253-returned-operator-outcomes.md). Every other rule
and backend keeps the loop with the carry.

**Rejected:** results in registers for the operator, its start and its end. That covers only parts without captures,
cuts, bindings and recovered errors, which among the grammars of the repository is the calculator alone; one register
of the parser holds the whole attempt.

### Mechanism C: Operator Selection by the Next Character

For each list of operator parts (the prefix parts, and the infix and postfix parts), the compiler computes the first
characters of each line. These are the characters with which it can examine the input first, as the guards compute
them. From them it computes a table from the next character, or the end of input, to the lines that can match there:

- every line whose first characters include the character;
- every line that can match nothing, or whose first terminal is not reached through the first items of sequences,
  captures, discards, `#atomic` and the alternatives of choices alone, with no call and no `#cut` on the way;
  (Amended 2026-12-22: the way first passed no choice. A line such as `"<=" / "<"` or `[+\-] / "or"` is a choice
  of terminals, and most operator lines of real grammars are; a choice all of whose alternatives have first
  terminals fails at each of them in turn where the next character begins none, so it is left out as one terminal
  is, and it records their expectations in the order of the alternatives. A choice with one alternative that has no
  first terminal is always tried.)
- every line whose first terminal is a literal under `#missing`, since a parse that inserts missing tokens can
  match it where the next character is not its own.

The second group is always tried. The table decides on an ASCII character and on the end of the input only: at any
other character, and at a byte that is no character, every line of the list is tried. (Amended 2026-12-22: a
character outside the table's range first mapped to the lines that can begin with such a character. A terminal
that fails at an ASCII character or at the end of the input examines exactly the one unit at the position on every
backend and in both position units, which the read of the table examines too, so the examined input and the input
that a reader or a stream has demanded are the same with the table and without it. At another character they
depend on the terminal and on the unit: a literal compares its first byte, a class decodes the whole character,
and a broken encoding ends where it breaks. A table that decided there would have to reproduce each of these, for
the operators of text that is seldom an operator's.)

A row of the table is one 64-bit word, a bit for each line of the list, so a list of more than 64 lines has no table
and its longest match tries every line. (Amended 2026-12-22. One word keeps the read of the row and the test of a
line a load and a mask in every backend; no grammar of the corpus has a list of half that length. Rows of more words
would change no event, so the limit can be lifted without a change of the specification. A loaded module that gives
a longer list a table is refused.)

The longest match then runs the lines of the table's entry, in declaration order, and skips the rest. A skipped line
would fail at its first terminal: it would consume nothing, count no unit, pass no cut and record only the
expectations of that terminal at the position. The skip records those expectations, in declaration order among the
lines that run, where recording them can change the reported ones. In a parse that does not record expectations, it
moves the farthest position to the position as the failure would. The test of the next character is no event. The
check of the compute limit that the match makes before each line stays before a skipped line, so a parse that the
limit ends, ends at the same line.

The read of the row demands the character at the position ([Checks and
Interruptions](../../../spec/runtime/parsing.md#checks-and-interruptions), check 5): a reader's error, the `Input`
limit, the wait of a stream and the rise of a stream's default compute limit happen there. The match therefore
reads the row at the first line that some row of the table leaves out, after the lines before it ran and after the
check of that line. A line that every row holds may begin with a call, which counts a unit and can reach the
compute limit before anything demands the character; a row read before it would end such a parse with the reader's
error in place of the limit's. The first line that a row can leave out begins with a terminal on every way into it,
and the first demand of that terminal is the one unit that the read demands, whether the line then matches or
fails. So the demands are those of the match that tries every line, in the same order among the units, the calls
and the checks, with one exception in the resumable TypeScript parsers.

A stream of a TypeScript parser that suspends before a literal waits for the length of the whole literal, not for
its first unit. Where the table passes over a line that begins with a literal of several units, the stream waits
for the one unit of the read alone, so it can deliver an element, or end, after an earlier feed than without the
table: with the lines `"<="` and `"-"` and the elements `e:expr ";"`, the chunk `1;` completes an element with the
table, and without it the stream first waits for a second unit at the `;`. It never does so after a later feed,
since the literal's demand includes the unit of the read. The elements, the error, the units and the decisions of
the limits are the same; the specification of [the generated
parsers](../../../spec/runtime/generated-parsers.md) promises those and not the feed that delivers an element. The
exception is accepted: a longer wait in the table's place would delay an element for input that no line needs.

Which line reads is known when the table is built: a function printed for one rule has the read in its place and
tests nothing for it, and a list whose first line begins with a terminal reads the row at the start of the match.
The loop over the table of a rule tests whether a line has first terminals, and a step of the split form reads the
row again when it needs it, at the same position, where a repeated demand changes nothing.

The alternative is to read the character at the start of the match without demanding it, and to try every line when
the character is not loaded. It is refused:

- What is loaded depends on the chunks of the reader and on what was read ahead, so the lines that a parse tries
  would depend on them, and each read would have to compare the position with the demands made so far, not with the
  loaded input, for the skip to demand what the evaluation demands.
- The end of the input is known only by demanding the position after the last character, so the row of the end could
  never be taken without a demand.
- A reader of small chunks, and a stream that is fed as its input arrives, would seldom find the character loaded
  after an operand, and would try every line there.
- Every backend would need both paths and a test at every match to choose one.

The common case of one candidate needs no backtracking between candidates. A list whose lines are all single
literals, such as `"<" / "<=" / "<<"` spread over several levels, can match them in one pass over a table of their
characters. The units of each literal that matches are counted and the expectations of each that fails are recorded,
as the evaluation of the lines would count and record them. (Amended 2026-12-22: the implementation has no such
pass. A line that the row holds is evaluated as it is without the table; a list of literals that share a first
character still tries each of them there.)

This is the skip by the next character that [Evaluations of
Rules](../../../spec/runtime/parsing.md#evaluations-of-rules) admits for the alternatives of a choice, applied to the
lines of a longest match. Every parse runs it, a Document parse included. The skip of a guard in a Document must
leave the memo as the evaluation would, and the way to a skipped line's terminal passes no call, so the memo is not
involved. The trivia skip, which passes calls, is the one that a Document parse evaluates instead, and C has no such
form.

### Settings and Backends

| Setting | Kind | Mechanism |
|:--|:--|:--|
| `operator-terminals` | build | A: the elaboration marks span-valued operator lines in Core IR. Every backend runs their value-free forms and builds the node at the application. |
| `operator-dispatch` | pass | C: a Core pass computes the table of each operator list. Flow carries it in the Operators Rule table, and the lowering selects the dispatching form of the longest match. |

The kinds follow record 080 and the settings that exist:

- A is `build`: the build of the Core IR decides, from the checked program, the form in which Core runs the line
  before any pass rewrites it, where the elaboration decides today whether an operand line is compiled with its
  value. It does not rewrite Core, which is why `pass` does not fit.
- C is `pass`, as `guards` and `dispatch` are: it computes from Core the data of a dispatch, the first characters of
  each line, after the passes that can change them.

B is the contract and no setting. The loop with the carry is the only form of the Operators Rule on every
backend.

(Amended 2026-12-29: B stays the contract without a setting. A generated Go parser may
run a rule through a second form of the same loop, in which each level leaves its settled outcome to the level that
called it; see [Returned Outcomes](#returned-outcomes).)

Each setting selects a form when the parser is built or generated. The library function or composition that the
generated code calls differs by setting; no test is added at run time on the path without the mechanism, as record
080 requires of a setting. The compositions gain the forms as feature specializations, as `units` and `missing`
specialize them today.

Backends:

- **Closure engine, generated Go and TypeScript:** the compositions print the forms. The libraries hold the carry in
  the parser state, and the call of a rule saves and restores it with the cut state, so that it belongs to one
  activation.
- **Bytecode VMs:** the Operators Rule table gains, per line, whether it is span-valued, and per list the dispatch
  table. That is an instruction-set version change in
  `spec/bytecode/README.md`. The iterative VM's split forms gain the carry in the record of the expression
  and the selection in `longestNext` and `longestStep`. `exprLoop` asks `opr.canTake` whether the iteration takes
  the carry, and `exprLed` then takes it with `opr.take` or keeps the outcome that the iteration evaluated. The query
  exists for the step that the VM runs at every iteration: taking there would copy the carried match into the record
  and put the step past the inlining budget of the Go compiler, while the query compares the key and copies nothing.
  A loaded module
  without the new fields runs A and C the plain way. B needs no field: every module of the new instruction-set
  version runs the loop with the carry.

### Specification Changes

- **[Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules):** admit the skip of mechanism C
  for the lines of a longest match.
- **Mechanism B:**
  - rewrite the Operators Rule paragraph of [Expressions That Repeat
    Cost](../../../spec/runtime/parsing.md#expressions-that-repeat-cost) and the operator-part continuations of
    [Conditions for Linear Cost](../../../spec/runtime/parsing.md#conditions-for-linear-cost);
  - state in [Compute Units](../../../spec/runtime/parsing.md#compute-units) that a carried outcome counts nothing;
  - in Compute Units, state that an attempt carried to a level counts its insertions copied into it and its entries
    of recovered errors once, where the level that evaluated the parts stores it, and that taking it is not a reuse
    of a stored result;
  - state in [`#missing`](../../../spec/language/pragmas.md#missing) that a level that takes a carry or a recorded
    failure attempts no insertion and charges nothing to the budget;
  - state in [Observability](../../../spec/runtime/observability.md) that the levels that take a carry report no
    calls of their own for it;
  - update the linear-cost proof (`spec/proofs/linear-cost.md`) and the negative control of the right-associative
    and prefix parts.
  - The code that classifies the cost changes with it:
    - the classifier of the cost contract and its rewrite of the conditions, in the complexity analysis package
      (`internal/analysis/complexity`): the exemption of the repeated matches becomes unconditional, and a unit
      whose operator part cannot fail after a source of its own is checked only against what follows a refusal,
      whatever its `skip` scans, since the other parts of its round share that `skip` and the enclosing levels take
      the carry. (Amended 2026-12-03: such a unit was first checked against every continuation when its `skip`
      scanned and its part could fail; the check against what follows a refusal still covers a rule that nests
      through a call, whose enclosing rounds evaluate the `skip` again.)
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

These decisions were made on 2026-12-01. This section records the options considered and the reasons for the
choices made.

### 1. A Carried Match Counts Nothing and Is the Contract

The levels of one activation that end at one position share one evaluation of the `skip` and the operator parts
there, and one parse of the right operand of a refused part. The repeated work leaves the Cost.

- **Adopted:** mechanism B as the contract, in every parse.
  - The repeated `skip` and operator parts are work that the parser need not do, so the units, which bound the
    attack surface, should not count them.
  - It makes the quadratic cases of the cost contract linear, which no unit-preserving form can do: their parts
    call rules and scan, so their events are not fixed.
  - It removes a special case from the conditions for linear cost, whose exemption of the repeated matches becomes
    unconditional.
  - It is one mechanism for both the speed and the contract.
  - Its cost: the units of every grammar with an Operators Rule change on every backend, and the classification,
    the linear-cost proof and the deterministic metrics change with them. The mechanism is not a setting, so it
    cannot be bisected.
- **Rejected:** equal units, with no reuse in the cost contract. The carry would hold only outcomes whose events are
  fixed, outside Documents, observed parses and parses that insert, and count their units again. It needs no change
  of the units and could be a setting, and on the calculator it removes the same work in an ordinary parse. But the
  quadratic cases stay in the contract, the classifier's exemption stays conditional, and Documents and grammars
  whose parts call memoized rules keep the repeated work.
- **Rejected:** no carry, only mechanisms A and C. It keeps the 46% of repeated matches, the largest part of the
  lever.

### 2. Settings `operator-terminals` and `operator-dispatch`

- **Adopted:** `operator-terminals` (build) for A and `operator-dispatch` (pass) for C. B has no setting.
- **Rejected:** one setting for all three, named for the Operators Rule. It could not isolate their effects, which
  record 080 requires of separable mechanisms.

## Alternatives Considered

- **Lazy terminals alone, as record 085 named them.** On the calculator they remove the 16,246 nodes, and nothing
  else. The repeated match still evaluates the `skip` and three lines. Mechanism B removes the same nodes and the
  work. A is still needed for the candidates that overlapping operators discard, as in `<` and `<=`, for refusals
  that no enclosing level applies, and for failed right operands.
- **Reordering the lines so that the common operator comes first.** It changes nothing: each line fails at its guard
  anyway, and the longest match must try them all.
- **Compiling the Operators Rule to precedence climbing with a single operator scan.** It is the plain algorithm
  without the repeated levels, so it is mechanism B without the scope of the carry: an outcome would cross
  activations and assignments of variables, and the right-operand failure of a cut would not be kept.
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

   For A and C, it compares outcomes, values, ranges, expectations and messages, errors, units, limit decisions at a
   range of limits, nesting at `Limits.Depth`, and memo states, for each setting on and off and on every backend.
   For B, it compares every backend with the reference interpreter of Exec IR, and with the loop without the carry
   kept as a test-only reference: everything but the units, the memo lookups and the observed calls is equal, and
   the units drop by exactly the repeated events that the reference counts. Mutants must fail it:
   - a carry taken at another position, at a deeper nesting, on another insertion path, or in another environment,
     such as after an applied attempt that matches no input and binds a variable;
   - a carry not cleared by backtracking;
   - a carry leaked across activations: not saved and restored at a call, so that a nested activation that ends at
     the same position hands its outcome to its caller, or a growth step takes the carry of the step before;
   - a carry lost across a failing right operand: not restored after it, so that the levels around parse the right
     operand again;
   - a recorded right-operand failure taken under another part or minimum binding level;
   - a carried attempt whose insertions or recovered errors are counted again where a level takes it;
   - a skipped line whose expectations are not recorded;
   - a table that drops a line;
   - a span-valued value built with the wrong range.
2. **Mechanism A** on every backend. It changes no event, so the harness and the byte counts decide it.
3. **Mechanism B**, with the specification change and the proofs.
4. **Mechanism C** with its specification change.
5. **Record 076, the optimization catalog and `spec/exec-ir`**, with each step. Each setting's measurements go in the
   optimization log.

## Testing

- The differential harness above: the calculator and a short corpus in the default tier, the full corpus in the long
  tier.
- The deterministic metrics: units on every route (unchanged by A and C, lower by the counted repeated work for
  B), and allocations and bytes of `Parse` and `ParseValue`, which A and B lower.
- The counts of this record as a test of the calculator: string nodes built equal those kept, and matches after an
  operand equal the positions where one ends.
- For B, the quadratic inputs of the cost contract are measured linear on every backend: the
  right-operand example of Expressions That Repeat Cost, the same with a cut in the right operand, and a postfix
  call part whose arguments are not closed.

## Performance and Results

### Expected Results

On the calculator, with every mechanism:

- **Matches after an operand:** 49,076 → 26,638. The 22,438 repeats go, and their `skip` calls with them.
- **Operator parts run:** 176,305 → about 22,438, one per candidate that can match.
- **String nodes built:** 58,684 → 42,438, about 1.7 MB less per parse (14%). The bytes of generated Go `Parse` in
  the deterministic metrics drop from 12.56 MB to about 10.9 MB before record 084.
- **Units:** 284,019 → 229,089 on every route, by mechanism B. A and C change none.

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
  parses that A, B and C run.

Generated TypeScript has no timing row in the benchmarks of this repository. Its units are checked by the
deterministic metrics, and its time is not measured by this plan.

Each `-bench` pattern is run on its own, since a slash applies to every level. Each setting is measured alone against
the profile's defaults. B, which is no setting, is measured as its own change against its base, and all three
together. The deterministic metrics (`go run ./bench/metrics collect -parts
workloads`) give units, allocations and bytes on every route, before and after.

## Limitations and Open Questions

- Mechanism A covers only span-valued lines. A line whose operator part is a sequence, such as `"!" "="`, keeps
  building its tuple node, since its inner ranges are not a function of its own range. Overlapping operators are
  usually written as single literals, which A covers.
- The time estimate rests on the profile shares of record 085, taken on another machine under load.
