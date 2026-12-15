# 205. Settled Default Limits of TypeScript Parses

- **Status**: Adopted
- **Date**: 2026-12-12
- **Mechanisms**: [G440](../mechanisms/G440-settled-default-limits.md), [G110](../mechanisms/G110-one-pass-code-point-preparation.md)
- **Flags**: `ts-settled-limit`
- **Decides**: `ts-settled-limit` adopted

## Problem and Mechanism

The default compute limit of a parse is that of the length of its input in the parse's unit (spec/runtime/parsing.md,
Compute Units). A TypeScript parse under limit controls counted that length while it resolved its options, before the
parser existed: one pass over the input, in code points or the bytes of its UTF-8. The parser then prepared the input
in two more passes: it counted the code points of a string to size the arrays of its code points and their offsets,
and then decoded it. A parse of a string input read it three times before it matched a character.

With `ts-settled-limit`, the options leave the default limit at its floor and mark it as one to settle, and the parser,
once it has prepared its input, raises the limit to that of the length it prepared (`BudgetControl.settle`). The length
of the prepared input is the length in the parse's unit: its code points, or its bytes. No unit is charged before the
input is prepared, so the parse sees the limit it saw before.

The preparation of a string reads it once (G110): it sizes the array of code points to the code units of the string,
which are at least as many, and the offsets, which only a string with a surrogate pair has, to the code units plus
one; once it has read the string, a string with a pair, which has fewer code points than code units, gets both arrays
cut to their count.

With `ts-settled-limit` off, the options count the input, the reference form. The one-pass decoding has the reference
of G110, the build tag `sxir_reference_input_preparation`.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| speed, memory, size | Partial | Parses of generated TypeScript parsers with limit controls and the default compute limit; a stream already raises its limit with the input it demands |

## Reproduction

Each bundle of the TypeScript benchmarks (`sxir gen -lang ts -types -recognize`, the grammars and inputs of
the TypeScript workloads of the benchmarks) parsed its input on this revision and on the previous one; the
results, written with `marshal`, have the same SHA-256.

`go test ./internal/backend/codegen/typescript/print -run 'TestSettledLimit'` pins the forms of the library on and off,
and runs a grammar whose units grow with the square of its input, under the default limit, whose longer inputs exceed
the floor of the limit and one of them the limit of its code points but not that of its UTF-16 code units; the
parsers give the results of the engine, the errors of the limit included, and fail to with the limit left at its
floor, settled from the UTF-16 code units, or not left to settle.

## Results

| Workload | Passes over a string input, previous revision | Off | On | Uncertainty |
|:--|--:|--:|--:|:--|
| Every workload of the TypeScript benchmarks | 3 | 2 | 1 | Exact count of the code |
| Time of TypeScript Parse | not measured alone | not measured alone | not measured alone | See Decision and Limits: the five settings together |

An input with a surrogate pair copies its arrays once more when they are cut. The embedded `lib.ts` of the JSON parser
grows by 963 bytes.

## Correctness and Tradeoffs

The limit rises before any unit is charged: preparing the input is free, and the parser settles the limit in its
constructor, after the preparation and before the parse. The check at the start of a parse, which
observes the signal and the memory count, reads no compute limit. The error of
an exceeded limit states the settled limit and the requested limit, 0, as before. A Document parse prepares its input
again in each parse and settles its limit there; the options of a stream have no input, so the stream keeps the floor
and its adaptive rise.

## Decision and Limits

Adopted: on in every profile. The timed run of 2026-12-15 (M5 Max, Node 24, 6 to 20 rounds with an A/A control)
compared the parser with this setting and the other four of records 202 to 206 on against the same parser with all
five off. With the five on, the time is 0.886 of that without them for ParseValue of JSON (95% interval 0.854 to
0.959), 0.868 for ParseValue of Arith_LeftRec (0.823 to 0.947), 0.911 for ParseValue of Outline (0.897 to 0.935) and
0.929 for Parse of Minilang (0.896 to 0.987). No other workload gives a claim: its interval holds 1, its control is
noisy, or it had no control. The run measured the five together, so it gives no time for this setting alone.