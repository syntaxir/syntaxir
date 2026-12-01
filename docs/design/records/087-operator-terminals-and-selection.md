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
again, and gets the same match. A third of the longest matches that follow an operand are such repeats, and four of
every five operator parts that the parse runs fail at their first character.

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
  operator selection is mechanism C here. It also expected selection to cover the repeated matches, which mechanism B
  does.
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

Its run-time conditions are those of record 083: not a parse that inserts missing tokens, and not an observed or
traced parse where the mechanism removes calls. The exceptions are stated with each mechanism.

### Mechanism A: Operator Terminals Built on Application

An operator line is **span-valued** when the value of its operator part is one string node that covers exactly the
part's match. That holds when the part is a literal, a character class, `.`, a choice of those, or an expression
under `#atomic`, and the line has no capture. Its value is then a function of the start and end of the match: the
string node of the input in that range ([Parser Expressions](../../../spec/language/parser-expressions.md)), with
the operator's node kind. The node holds the matched text, so a case-insensitive literal needs no other data.

For a span-valued line, the longest match runs the value-free form of the line. The attempt keeps the range and no
value. The application builds the string node from the range when it shapes the operator's value, as the operation
`opr.build` and the instruction `SHAPESINGLE` shape the value of the line today. Where the operator has an action
that does not read `$op`, nothing reads the node, and it is not built at all.

Equivalence: the value-free form of a line matches the same input with the same units, expectations, nesting and
memo effects, as the value-free twins of rules do. The value built from the range is the value that the line would
have built. Units do not count the values that the parse builds rather than an action. Ranges and source information
come from the same range and the same rule name.

A line whose literal may insert its text (`#missing`) is not span-valued, because the value of an inserted literal
is not its range. Every other line may insert nothing, so the parse that inserts missing tokens runs the mechanism
too, and no condition is tested at run time. Documents, streams and observed parses run it as well, since it removes
no event.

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

The level that computes the outcome keeps it in a **carry** of the Operators Rule's activation (one call of the
rule). The carry holds:

- the position p;
- the attempt;
- whether a candidate failed after a cut;
- the units that the evaluation counted from the start of the iteration;
- the nesting at which it ran.

The next iteration of the activation takes the carry instead of evaluating, if it begins at p at a nesting no deeper.
Any other iteration, and any backtracking of the activation to a position before p, clears it. Each level still
makes its own checks with the carried attempt: its minimum, its bound, the last non-associative level and the guard
of an empty application. A level that refuses the attempt again passes the carry on.

The two forms of the contract differ in what the carry may hold and what it counts.

**Equal units (no change of the contract).** The carry is kept only when the outcome's events are fixed by the
input at p. The `skip` and every operator part that the match evaluated beyond the test of its first character must
call only unmemoized rules that are not on a
left-recursion cycle, read no variable, and contain no `#recover`, `#missing` or `#stream`. Taking the carry counts
the units recorded in it, with one check of the counter after them.

- Units: the evaluation again would count the same events, so it counts the same total. A check sits after the
  events counted together, as record 083 allows.
- Nesting: the enclosing level is no deeper, and the evaluation made no call deeper than the limit at the carried
  depth.
- Memo state: the events touch no memo.
- Expectations: the evaluation again would record the same items at the same positions. Those are already recorded,
  so the farthest position, the set of items and the first-recorded order of messages are unchanged.
- Recovered errors and insertions: none are possible.
- Captures and the variable environment: those of the carried attempt are what the evaluation would rebuild, since
  the parts read no variable.

The carry does not cover the right operand. A part that the enclosing level applies has its right operand parsed by
that level, as today.

**Carried outcomes count nothing (a change of the contract).** Every outcome is carried, whatever the parts and the
`skip` call or read. The right operand is also covered. When a level's right operand of the carried attempt fails, the
carry records that failure. An enclosing level that would parse the same right operand at the same minimum level
takes the failure instead: the right operand's minimum depends only on the part. Taking a carry counts nothing. The
plain evaluation is defined with the carry: the specification states that the levels that end at one position share
one evaluation of the `skip` and the operator parts there, and one parse of the right operand of a refused part. That
is the reuse proposed for the cost contract, keyed by the activation and the position.

- Units drop by the repeated work: on the calculator by 54,930 units, from 284,019 to 229,089.
- The quadratic cases of the cost contract become linear.
- The rules that a part calls make fewer calls, so the memo receives fewer lookups and stores.

Value, success, expectations, nesting, recovered errors and insertions are as in the equal-units form. An outcome
that recovered errors or inserted tokens carries its errors and insertions in the attempt, as the attempt of a longest
match does today. The conditions for linear cost lose the exemption of the repeated matches: the enclosing levels
repeat nothing.

In either form, the carry holds no value but the attempt's. With mechanism A, a carried span-valued attempt holds
none at all.

### Mechanism C: Operator Selection by the Next Character

For each list of operator parts (the prefix parts, and the infix and postfix parts), the compiler computes the first
characters of each line. These are the characters with which it can examine the input first, as the guards compute
them. From them it computes a table from the next character, or the end of input, to the lines that can match there:

- every line whose first characters include the character;
- every line that can match nothing, or whose first terminal is not reached through the first items of sequences,
  captures, discards and `#atomic` alone, with no call and no `#cut` on the way.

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
lines of a longest match. The specification admits it there as well. A Document parse follows the rule of the guards
and evaluates the lines.

### Settings and Backends

| Setting (proposed name) | Kind | Mechanism |
|:--|:--|:--|
| `operator-terminals` | build | A: the elaboration marks span-valued operator lines in Core IR. Every backend runs their value-free forms and builds the node at the application. |
| `carried-operator-matches` | build | B in its equal-units form: the elaboration marks the lines and the `skip` whose events are fixed, and the Operators Rule is lowered to the loop with a carry. |
| `operator-dispatch` | pass | C: a Core pass computes the table of each operator list. Flow carries it in the Operators Rule table, and the lowering selects the dispatching form of the longest match. |

If B becomes the contract, it is no setting. The loop with the carry is then the only form, and it is an
implementation design.

Each setting selects a form when the parser is built or generated. The library function or composition that the
generated code calls differs by setting; no test is added at run time on the path without the mechanism, as record
080 requires of a setting. The compositions gain the forms as feature specializations, as `units` and `missing`
specialize them today.

Backends:

- **Closure engine, generated Go and TypeScript:** the compositions print the forms. The libraries hold the carry in
  the parser state, next to the operator's cut flag.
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
  - update the linear-cost proof (`spec/proofs/linear-cost.md`) and the negative control of the right-associative
    and prefix parts.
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
- **Alternative: equal units.** The carry holds only outcomes whose events are fixed, and counts their units again.
  - It needs no change of the contract, keeps the units of record 085's constraint, and is a setting.
  - On the calculator it removes the same work. Its `skip` and parts are fixed.
  - It leaves the cost contract as it is, so the reuse of the cost contract still needs its own decision, and it
    would replace this form.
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
   - the quadratic inputs of the cost contract.

   It compares outcomes, values, ranges, expectations and messages, errors, units, limit decisions at a range of
   limits, nesting at `Limits.Depth`, and memo states, for each setting on and off and on every backend. Mutants must
   fail it:
   - a carry taken at another position, or at a deeper nesting;
   - a carry not cleared by backtracking;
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
  right-operand example of Expressions That Repeat Cost, and a postfix call part whose arguments are not closed.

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

Each `-bench` pattern is run on its own, since a slash applies to every level. Each setting is measured alone against
the profile's defaults, and all three together. The deterministic metrics (`go run ./bench/metrics collect -parts
workloads`) give units, allocations and bytes on every route, before and after.

## Limitations and Open Questions

- Decisions, items 1 and 2 are open.
- Mechanism C follows the guards in Document parses and evaluates the lines there. Extending guards to Documents is
  outside this record.
- Mechanism A covers only span-valued lines. A line whose operator part is a sequence, such as `"!" "="`, keeps
  building its tuple node, since its inner ranges are not a function of its own range. Overlapping operators are
  usually written as single literals, which A covers.
- The time estimate rests on the profile shares of record 085, taken on another machine under load.
