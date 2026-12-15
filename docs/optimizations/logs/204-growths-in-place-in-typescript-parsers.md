# 204. Growths in Place in TypeScript Parsers

- **Status**: Adopted
- **Date**: 2026-12-12
- **Mechanisms**: [G430](../mechanisms/G430-growths-in-place.md)
- **Flags**: `ts-growth-in-place`
- **Decides**: `ts-growth-in-place` adopted

## Problem and Mechanism

A TypeScript parser that grows the seed of a left-recursive leader made four objects for each growth: its state, the
array of its run of steps, its record on the stack of growths and its failed seed; and one more, a new seed, for each
step that grew. Each memoized call of a rule of a cycle while a growth was in progress made a context state, whether
or not the call was in a context. The Go library writes the records of the growths in place, holds the seed of a growth
outside a context in its record, and keeps the context state of a call on the stack.

With `ts-growth-in-place`:

- A growth reuses the record and the state of the last growth at its index in the stack of growths, which has ended:
  the stack is as deep as the nesting of growths, so a parse keeps as many as its deepest nesting. Only the failed
  seed is new, as the result that the end of the last growth returned stays unchanged.
- A step that grows a growth outside a context overwrites the seed in place. No table of a context keeps such a seed,
  and the seed it replaces is no longer a valid result (the contract of `grow.adopt`), as in the Go library. The seeds
  of a growth in a context stay new objects: a table can keep them, and equal results share one (canonical seeds).
- The entry of a memoized call of a rule of a cycle makes a context state only for a call in a context, where
  another growth of the rule's cycle is in progress at the position. Every other call has `noCtx`: the state of a
  call outside a context is read only for whether it is in one, so it is the same as `noCtx` whatever index it
  holds.

With `ts-growth-in-place` off, each of them is a new object, the reference form.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| speed, memory, size | Partial | Parses of grammars with left recursion; the seeds of growths in a context and the states of calls in a context are still made |

## Reproduction

The bundles of the TypeScript benchmarks (`sxir gen -lang ts -types -recognize`, the grammars and inputs of the
TypeScript workloads of the benchmarks), on this revision and the previous one, counted the growths that began, the
seeds adopted and the memoized calls of rules of a cycle entered in one `parse` of each input, and whether each
entered call was in a context; the objects follow from them. The results, written with `marshal`, have the same
SHA-256 on both revisions.

`go test ./internal/backend/codegen/typescript/print -run 'TestGrowthInPlace'` pins the forms of the library on and off,
and runs a grammar with two leaders of one cycle, a growth outside a context at the index where one grew in a
context, and recovered errors in steps of a growth, with the library changed in one way each: a grown seed that keeps
its value or its errors, a reused record that keeps the seed or the position of the last growth, a reused state that
keeps its start, and a call in a context without a context state each fail.
The long tier (`-tags sxir_long`, `TestGeneratedTSLeftRecursionDependencyMemoControls`) runs the grammars whose
leaders grow inside the growths of other leaders of their cycle with a reused state that keeps the start of its
context, stays in a context, keeps its leader, or keeps the steps of its last run of jumps; each fails or does not
end.

## Results

| Workload | Growths | Steps grown | Calls entered | In a context | Objects, off | Objects, on | Uncertainty |
|:--|--:|--:|--:|--:|--:|--:|:--|
| Arith_LeftRec | 21,340 | 41,339 | 28,505 | 0 | 155,204 | 21,340 | Exact count |
| JSON, CSV, XML, Arith_OperatorsRule, Minilang, Outline | 0 | 0 | 0 | 0 | 0 | 0 | Exact count |
| Time of TypeScript Parse | | | | | not measured alone | not measured alone | See Decision and Limits: the five settings together |

The Arith_LeftRec parse keeps the records and states of 50 nested growths.

## Correctness and Tradeoffs

Compute units do not change: the objects were no event of a parse. A reused state keeps its index, the run of steps,
which the end of every growth empties, and the fields that a step in a context sets before it reads them. The memory
count of the stacks of a parse counts the records of the growths in progress, as before: the records that the parse
keeps past their growths are no more than those of its deepest nesting.

## Decision and Limits

Adopted: on in every profile. The timed run of 2026-12-15 (M5 Max, Node 24, 6 to 20 rounds with an A/A control)
compared the parser with this setting and the other four of records 202 to 206 on against the same parser with all
five off. With the five on, the time is 0.886 of that without them for ParseValue of JSON (95% interval 0.854 to
0.959), 0.868 for ParseValue of Arith_LeftRec (0.823 to 0.947), 0.911 for ParseValue of Outline (0.897 to 0.935) and
0.929 for Parse of Minilang (0.896 to 0.987). No other workload gives a claim: its interval holds 1, its control is
noisy, or it had no control. The run measured the five together, so it gives no time for this setting alone.

The memo entries of the calls are unchanged: they are the larger allocation of the memoized calls, and their layout is
the layout of the Document memo as well.