# 211. Typed-Direct-Rules in TypeScript

- **Status**: Adopted
- **Date**: 2026-12-13
- **Mechanisms**: [A060](../mechanisms/A060-direct-typed-output-construction.md)
- **Flags**: `typed-direct-rules`
- **Decides**: `typed-direct-rules` adopted

## Problem and Mechanism

The typed entry points of a generated TypeScript parser (`parseValue`, `parseRuleValue` and their options forms) parsed
with the Node rules and then converted the Node result with an interpreter of the conversion recipes. Every call paid
for both graphs: the Node tree with its frames, trail records and kid stacks, and the conversion walk with its
per-call cache of converted nodes. Generated Go builds the values of such rules directly
([direct typed output](../mechanisms/A060-direct-typed-output-construction.md), [record 160](160-the-typed-direct-rules-setting.md)).

The TypeScript generator now takes the same route. A start rule whose every value has a TypeScript type of its own runs
the typed tables, which typed Go prints from the same plan and lowering, printed by the TypeScript printer with the
typed forms of the value operations and run on the typed library's parser (`TParser` of `typed.ts`). Flat rules build
their values in place; framed bodies (left-recursion leaders, rules that recover, Operators Rule lines) run under the
library's frames, and the library's Operators Rule compositions are printed a second time in their typed forms. The
entry point publishes the result once: each value becomes the object that the conversion of the Node result gives, in
the same key order, through the same recipes. The setting `typed-direct-rules` now also acts on TypeScript: with it
off, every typed entry point converts the Node result, as before. Documents and streams keep the conversion.

Both routes run the same Core IR, so results, errors and compute units are the same. The memory count of a parse
follows the values each route builds.

## Reproduction

Node 24.13.0, Apple M5 Max. The parsers are generated from `testdata/grammars/json/json.sxir` with
`sxir gen -lang ts -types`, and with `-no-opt typed-direct-rules` for the conversion route. The input is the JSON input
of `BenchmarkParse` (262,220 bytes). The instruction counts are those of a process that calls the entry point 60 times
minus one that calls it 10 times, over 50 (`/usr/bin/time -l`, "instructions retired"), in two repetitions. The
allocation is the growth of the V8 heap spaces over one warm call, with a new space large enough that no collection
runs during the call, in five repetitions.

```sh
sxir gen -lang ts -types -o direct -g testdata/grammars/json/json.sxir
sxir gen -lang ts -types -no-opt typed-direct-rules -o convert -g testdata/grammars/json/json.sxir
go test -run 'TypedDirectRules|TypedValuesMatchEngine' ./internal/backend/codegen/typescript/print
go test -tags sxir_long -run 'TestTypedValuesDetectBrokenConversion' ./internal/backend/codegen/typescript/print
```

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Time | — | Not measured. Parse time needs a measurement window |
| Instructions | JSON `parseValue`, 262 KB | 610 and 599 M per call with the setting off, 279 and 283 M with it on: 2.2× fewer. `parse` is unchanged (402 to 410 M on both) |
| Heap allocated | JSON `parseValue`, 262 KB | 62.9 to 65.0 MB of new space and 3.4 MB of large objects per call with the setting off, 21.1 to 22.7 MB with it on: about 3× less. `parse` is unchanged (37.1 to 39.2 MB on both) |
| Generated TypeScript source | All ten language grammars | With `-types`, the typed table and the typed library add 108 KB (`csv`) to 4.4 MB (`duckdb`) to the three files; with `-types -typed-only`, 69 KB (`cel`) to 1.4 MB (`duckdb`), since the Node rules that only the conversion needed go |

## Correctness and Tradeoffs

The typed values of both routes are compared with the engine's on the grammars of the typed Go corpora and the typed
insertion corpus, in each unit and form of each input, with and without a limit of missing tokens that inserts
(`TestTypedValuesMatchEngine`, one subtest per route). The two routes are compared with each other under depth limits
below, at and above the nesting of the input, under compute limits that stop the parse at several points and under an
input limit, on a grammar whose values nest as deep as its input, with an Operators Rule and left recursion: values,
errors and compute units agree (`TestTypedDirectRulesMatchConversionUnderLimits`). The tests of the printer check that
the setting off generates the conversion route in the typed, typed-only, Document and observed forms, and that with it
on every typed entry point of each form builds its values directly, the converter staying only for the typed values of
a Document (`TestTypedDirectRulesOffConvertsTS`). An interruption while the value is handed over fails the parse on
both routes (`TestParseValuePublicationInterrupted`). The mutants of the
publication and of the finishing of the values of the direct route each make a typed value differ from the engine's
(`TestTypedValuesDetectBrokenConversion`). On the inputs of the ten language grammars (`testdata/grammars/*/*.txt`)
and on nesting 3,000 to 5,000 levels deep in `cel`, both routes return the same values, errors and units.

The direct route costs source: the typed table sits beside the Node rules that `parse` needs, and the typed library
(36 KB) and the typed compositions are added to `lib.ts`.

## Decision and Limits

Adopted in every profile, where it stays on, as for typed Go: the direct route halves the instructions of `parseValue`
on JSON and allocates a third of the heap. The source it adds is what typed Go adds for the same tables. The call
protocol of the library (a `Rule` object per call, the frames of framed bodies) is the same on both routes and is most
of what remains. Parse time is pending a measurement window; one grammar is measured.
