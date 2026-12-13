# 208. Carry Fields of TypeScript Parsers

- **Status**: Experiment
- **Date**: 2026-12-13
- **Mechanisms**: [G470](../mechanisms/G470-carry-fields.md)
- **Flags**: `ts-carry-fields`
- **Decides**: `ts-carry-fields` experiment

## Problem and Mechanism

The loop of an Operators Rule keeps a carry (Expressions That Repeat Cost in the parsing specification): the
settled outcome of its last iteration that matched the operators, with the position, nesting, insertion and
environment it was kept at, and the failure of a right operand recorded in it. A TypeScript parser held the carry
as an object, and made a new one for each iteration that matched the operators, and for each recorded failure, since
an activation and a right operand save the carry and give it back.

With `ts-carry-fields`, the parser holds the carry in eight fields, with the position -1 for no carry. The printed
code of the library saves a carry where the compositions save it, at the start of an activation and before a right
operand, as eight locals, and gives it back by copying them to the fields. Keeping a carry and recording a failure
write the fields, and the loop allocates nothing for its carry.

With `ts-carry-fields` off, each carry is an object, the reference form.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| speed, memory, size | Partial | Operators Rules of generated TypeScript parsers |

## Reproduction

Each bundle of the TypeScript benchmarks (`sxir gen -lang ts -types -recognize`, the grammars and inputs of the
TypeScript workloads of the benchmarks) parsed its input with the setting on and off; the results of `parse` and of
`parseValue` have the same SHA-256. The carries were counted by instrumenting the bundles' library.

`go test ./internal/backend/codegen/typescript/print -run 'TestCarryFields|TestOperatorCarryTSUnits'` pins the
forms of the library on and off and runs the carry cases with both: the parsers give the results and the compute
units of the engine, and without the carry they count the repeated units of each case. In the long tier, the parsers
with the carry of the caller kept by an activation or not given back to it, a failed right operand that does not
restore the carry or is not recorded, a backtrack that keeps the carry, a dropped carry that keeps its position, a
kept carry with the failure recorded before it, a carry taken at a deeper nesting, or a taken carry that leaves the
cut failure, differ from the engine. The conformance suite of the Operators Rule runs on the library in both forms.

## Results

| Workload | Carry objects, off | Carry objects, on | Uncertainty |
|:--|--:|--:|:--|
| Arith_OperatorsRule | 26,638 | 0 | Exact count |
| Minilang | 10,504 | 0 | Exact count |
| JSON, CSV, XML, Arith_LeftRec, Outline | 0 | 0 | Exact count: no Operators Rule |
| Time of TypeScript Parse | not measured | not measured | No window has run |

## Correctness and Tradeoffs

The carry has the same parts and the same meaning in both forms, and the compute units of a parse are the same. A
saved carry is eight locals instead of one, copied at each activation and before each right operand, where the
object form copies one reference. The fields of a dropped carry release its outcome and environment, as the object
form releases the object.

## Decision and Limits

An experiment, off in every profile until the timed run (`-base`, 20 rounds, with the setting on and off) decides its
adoption; adopting it turns its default on.
