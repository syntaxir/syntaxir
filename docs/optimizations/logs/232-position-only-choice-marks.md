# 232. Position-Only Choice Marks

- **Status**: Implemented
- **Date**: 2026-12-22
- **Mechanisms**: M230 (position-only choice marks of generated Go Node parsers)
- **Flags**: none (reference control `sxir_reference_position_marks`)

## Problem and Mechanism

A framed body of a generated Go Node parser marks the state before each alternative of a choice, and before each
other expression that may have to be undone, and goes back to the mark when the expression fails. The printer wrote
every mark as `p.Mark()`, which saves the position, the variables, the length of the capture trail, the number of
recovered errors and the length of the path of missing tokens, and every return to it as `p.Reset(x)`, which restores
all five and undoes the captures past the trail mark.

The Flow lowering already states which parts a mark needs: the immediate of `markState` holds the
parts of the state besides the position that the code between the mark and its reset may change, as the effects of
the expression give them (bindings, captures, recovery, and insertions where recovery inserts). The TypeScript printer
declares only those parts. The Go printer now prints a mark whose parts are all absent, over every `markState` that
sets its local, as a position-only mark: `p.PosMark()`, which saves the position alone, and a reset to it as
`p.Pos = x.Pos`. A mark with any part keeps `p.Mark()` and `p.Reset(x)`. The verifier of the lowered functions
already restricts a mark to its resets, the read of its position and, where it has the trail part, the drop of the
trail past it, so a position-only mark is never read for another part.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Generated Go Node parses and recognizers, framed bodies | Applied | Marks whose expression binds no variable, makes no capture and recovers nothing |
| Generated Go typed parses | Not applicable | Their marks are already positions |
| Generated Go direct bodies | Not applicable | Their marks are already positions |
| Generated TypeScript | Not applicable | Its printer already declares only the parts a mark has |
| Closure engine, VMs | Not applicable | They have their own representation of the state |

## Reproduction

```sh
go test -run 'TestGeneratedPositionMarks' ./internal/backend/codegen/golang/print
go test -tags sxir_long -run 'TestGeneratedPositionMarksMutant' ./internal/backend/codegen/golang/print
```

The counts compare the parsers that `sxir gen -lib import -recognize -types` writes at the parent revision
`14d494b13` (main) and at revision `505477727`, each built against its own library, with the same program and inputs.
The instruction counts were taken with the harness of the work tree, the counting command being:

```sh
GOGC=off /usr/bin/time -l ./prof.bin json-parse 40 2>&1 >/dev/null | awk '/instructions retired/ {print $1}'
GOGC=off /usr/bin/time -l ./prof.bin json-parse 0 2>&1 >/dev/null | awk '/instructions retired/ {print $1}'
```

The instructions per parse are the difference of the two counts over 40. The harness is not in the repository; its
programs are built from the two revisions with `sxir gen -lib import -recognize -types`.

## Results

Deterministic counts only; no timing window has been taken. Instructions retired per parse (the count at 40 parses
less the count at none, over 40, with the garbage collector off; the mean of two runs, which differ by less than
0.3%), Go 1.27.4 on an Apple M5 Max, for JSON and XML on 256 KiB of `JSONInput` and `XMLInput`, and CSV on
`CSVInput(5000)`:

| Workload | Before | After | Change |
|:--|--:|--:|--:|
| JSON, generated `Parse` | 113,954,607 | 109,175,655 | −4.2% |
| XML, generated `Parse` | 120,913,917 | 112,318,610 | −7.1% |
| CSV, generated `Parse` | 52,332,950 | 49,928,925 | −4.6% |
| JSON, typed `ParseValue` | 76,598,955 | 76,677,689 | within the spread of the runs |
| XML, typed `ParseValue` | 83,775,197 | 83,825,285 | within the spread of the runs |
| CSV, typed `ParseValue` | 46,427,188 | 46,411,906 | within the spread of the runs |

Per byte of input, generated `Parse` goes from 434.6 to 416.4 instructions on JSON, 461.2 to 428.4 on XML and 247.5
to 236.2 on CSV. Of the marks of the framed bodies, the JSON parser prints 10 of 12 as position-only marks, the XML
parser 63 of 91 and the CSV parser 6 of 7.

## Correctness and Tradeoffs

`TestGeneratedPositionMarks` generates a grammar whose choice changes nothing but the position, which must print
position-only marks alone, and one grammar for each part of a mark (variables, captures, recovered errors, missing
tokens) whose first alternative changes that part and then fails, which must keep a whole mark; it compares all of
them with the engine. Its negative control, `TestGeneratedPositionMarksMutant` in the long tier, prints every mark of
those parsers as a position-only mark and requires that each of the four differs from the engine. The verifier of
the lowered functions does not refuse that mutant, since it checks the operations of the functions and not how the
printer writes them.

## Decision and Limits

The position-only form is a separable mechanism (M230), so it is on by default and has a reference control,
`sxir_reference_position_marks`, which prints every mark in the full form (`p.Mark()`, `p.Reset(x)`). It is not a
setting: the two forms parse the same, so no setting needs to choose one, and the reference build is the comparison
([design record 080](../../design/records/080-optimization-management.md)). Its catalog entry is generated from the
registry.

Deferred: a switch on the next byte over the guarded alternatives of a choice, which would replace their sequential
guard tests and make the skips of the alternatives it passes over in order. A hand prototype on the JSON `value`
rule saved 0.5% of the instructions of generated `Parse` and 0.9% of typed `ParseValue`. It is to be counted again
on the whole corpus once guards skip alternatives by their whole first sets, which lets more choices take it.
