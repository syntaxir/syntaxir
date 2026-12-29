# 230. The Operator-Dispatch Setting

- **Status**: Adopted
- **Date**: 2026-12-22
- **Mechanisms**: [M220](../mechanisms/M220-operator-dispatch-by-the-next-character.md)
- **Flags**: `operator-dispatch`
- **Decides**: `operator-dispatch` adopted

## Problem and Mechanism

The longest match of an Operators Rule tries every operator of its list after every operand, at
every level that ends there. On the 20,000-term calculator input the typed parse spends about a
tenth of its instructions on operator lines that fail at their first character: each pays a capture
frame, the call of its expression and the settling of a failed candidate.

The setting `operator-dispatch` gives each list of operators a table from the next character to the
operators that can begin with it ([operator dispatch by the next
character](../mechanisms/M220-operator-dispatch-by-the-next-character.md), [design record
087](../../design/records/087-operator-terminals-and-selection.md), Mechanism C). The longest match
runs the operators of the row of the character at the position in declaration order and passes over
the others, recording the expectations that their first terminals would record and making the check
of the compute limit that precedes every line. It reads the row at the first operator that some row
leaves out, where the evaluation of every line would demand the character. The table decides on an ASCII
character and on the end of the input; at any other character every operator runs. A list of more
than 64 operators, and a list in which no line begins with a terminal, has no table.

Every backend takes the table. The engines read it from the rule's table, which a compiled module
carries in its operator information (instruction set 52). The generated Go parsers print the
functions of each Operators Rule with the test of each operator as a constant mask of the row, and
the parsers that run the loop of the library read the table as the engines do. The TypeScript
library keeps a row as two 32-bit words.

## Reproduction

```sh
go test -run 'TestLineFirsts|TestNewOpTable|TestVerifyRefusesAWrongOpTable' ./internal/ir/core
go test -run 'TestOperatorDispatchEngines|TestOperatorDispatchLimits|TestOperatorDispatchStream|TestOperatorDispatchDemand' ./internal/testing/opttest
go test -run 'TestOperatorDispatchUnits|TestOperatorDispatchDemandGo' ./internal/backend/codegen/golang/print
go test -run 'TestOperatorDispatchTSUnits|TestOperatorDispatchDemandTS' ./internal/backend/codegen/typescript/print
go test -run 'TestModelPassesOprCases|TestOprMutantsFail' ./internal/ir/code/exec/conform
go test -run 'TestEngineOprConformance' ./internal/runtime/state
go test -run 'TestLibExecConformance' ./pkg/runtime/libgo
go test -run 'TestTypeScriptConformanceOpr' ./internal/backend/codegen/common
go test -run 'TestEnginePerturbation' ./internal/testing/examinedref
```

The Core tests check which lines have first terminals, the rows of a table, the limit of 64
operators, and that the verifier refuses a table that drops an operator from a row, records other
expectations or belongs to the other list. The engine test compares the closure engine and both VMs
with the setting on and off on the grammars at the edges of a table and on the Operators Rules of
record 087: parses, recognitions and parses that insert tokens with their expectations and units,
the exits of a traced parse with the input that each call examined, and Documents parsed again after
an insertion at every position. It also compares, with the setting on and off, the result, error and units
of every parse at each compute limit from 1 to the units of the unlimited parse and at each nesting limit up to
the depth at which the parse succeeds, of the input read one byte at a time, and of a stream parse of an Operators
Rule under `#stream`, unlimited and at each compute limit. The demand tests compare a reader that fails after each
prefix of an input, at each compute limit, with the setting on and off: on the engines, which also take each
`Input` limit, in the generated Go parsers against the engine, and in the streams of the TypeScript parsers, which
wait where a reader would fail. A TypeScript stream waits for the length of a whole literal, so on operators that
begin with literals of several units the test accepts an element or an end after an earlier feed with the setting
on, never after a later one. The edges are a next character that is not ASCII, a byte that is no
character, the end of the input, lines that begin with choices, classes, negated classes,
case-insensitive literals, calls, predicates and empty literals, a cut after a first terminal, and
lists of 64 and of 65 operators. The units tests compare the generated Go parsers, in the form
printed per rule and in the form that runs the library's loop, and the TypeScript parsers with the
engine, with the setting on and off. The conformance cases run the operations of the table on the
reference model, the engine, the Go library and the TypeScript library, and their mutants (a row
that leaves out an operator it holds, a row of every operator, the table of the other list, a test
of the next operator, expectations dropped, repeated or added) fail them. The perturbation test
checks the examined input of an Operators Rule at the edges of a table against the changes of the
input that a parse must and must not notice.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Compute units, results, expectations, examined input | The grammars at the edges of a table, the Operators Rules of record 087 | Equal with the setting on and off |
| Instructions per parse (counted, one thread, no collection) | The 20,000-term calculator input, generated Go | With the setting off and on: typed parse 91.9 M and 82.7 M (0.900); node parse 95.3 M and 87.3 M (0.916); recognition 52.9 M and 45.0 M (0.850) |
| Time | — | Not measured yet; the next measurement window times the setting |
| Memory (the count of the memory limit) | Every parse that passes over an operator | At most the count with the setting off: an operator passed over opens no capture frame, so the frame storage that its line would take is not counted. The memory limit can therefore end a parse with the setting off that fits with it on; counts depend on the generated artifact ([Memory Limit](../../../spec/runtime/parsing.md#memory-limit)) |
| Generated Go source | The calculator | Each operator list gains a table of 130 words and each operator the expectations of its first terminals |

## Decision

Adopted in every profile. The setting keeps the values, errors, units and examined input of every
parse and removes only attempts that fail at their first character. Its cost is one table of 130
words for each operator list with a line that begins with a terminal.
