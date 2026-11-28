# Projected Repetitions

<!-- former-mechanism E050: The specification defines projected repetitions, whose elements build no value of their own, so their calls outside captures evaluate value-free twins; building the elements changes compute units -->

A captured repetition often builds a record for each element only so that the action can take one field out of
each: `first:x rest:(-"," r:x)* => concat(list($first), map($rest, (e) => e.$r))`. A projected repetition gathers
the values of that field while it matches, and the `map` call takes the list as it is. No element record is built,
and the action never walks the records.

## Design and Invariants

The specification defines which repetitions are projected
([Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)). The action must read the capture only
as `map($x, (e) => e.$f)`, with one field throughout, and no predicate may read `$x`. Both names must be captured once.
Every element must capture `f` directly, with a value that is never nil, so that a field access that would fail
never becomes a successful projection. Operators Rules are excluded. Both forms give the action the same list of
values, and only the action can see the list that the repetition makes.

The element of a projected repetition builds no value of its own. Its captures still build their values, but its
calls outside captures do not use their values, so they evaluate value-free twins
([Value-Free Twins](value-free-twins.md)), as calls under a discard do. Matching and the rollback of captures run as
for the repetition as written.

A Document parse resumes a projected repetition where it would resume the repetition as written. Its run records the
projected value of each element, which the resuming walk gathers for the elements it reuses, so the projection does
not change which elements a reparse reuses.

## Scope

All backends: the closure engine, both VMs, generated Go Node and typed Go, and TypeScript. The VMs gather through a
mode of their repetition instruction. Generated Go and TypeScript lower the projected repetitions of Flow IR. A Go
recognizer builds no values. Arbitrary `map` calls are not fused.

## Why It Is a Design

Which calls of an element evaluate twins is part of the units the specification defines. A rule and its twin have
memo entries of their own, so a parser that built the elements would call the valued rules there, and the memo would
answer other calls. The parse would then count other units: on a grammar where a memoized rule is called at one
position by two valued alternatives and then from a projected element, the projected parse counts 23 units, and one
that builds the elements counts 19. Record 158 measured a setting that turned projections off and found that it
changes units on every backend, so the projection has no control.

The internal compilation option `NoProjections` remains for tests that compare a program with and without
projections: the structural tests of the front end, and the test that a Document resumes as many elements of a
projected repetition as of the repetition as written. The differential tests take their reference values and units
from the projected program.

## Evidence

Historical record 052 reports generated CSV going from 3.9 to 2.7 ms and from 14.0 to 8.7 MB, and record 053 reports
closure CSV going from 6.1 to 4.7 ms, with smaller improvements in both VMs. Those timings do not establish the
current isolated effect or the TypeScript timing. Record 157 makes Documents resume projected repetitions. Record 158
gives the allocations, retained memory and code size that projections save on the language grammars.

Evidence records: [052](../../optimizations/logs/052-projected-repetitions-in-generated-parse.md),
[053](../../optimizations/logs/053-projected-repetitions-in-the-engine-and-the-vms.md),
[157](../../optimizations/logs/157-resuming-projected-repetitions-in-documents.md),
[158](../../optimizations/logs/158-the-projections-setting.md).

Packages: `internal/frontend/check` (the projected captures), `internal/frontend/elaborate` (the projected
repetitions of the Core IR), the closure builder, the bytecode compiler and the Flow lowering of generated Go and
TypeScript.

Related: [value-free twins](value-free-twins.md),
[Document repetition records](document-repetition-records.md),
[concat input fusion](../../optimizations/mechanisms/E060-concat-input-fusion.md).
