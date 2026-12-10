# 192. Heap-Stack Rule Calls of Deep TypeScript Nesting

- **Status**: Implemented
- **Date**: 2026-12-10
- **Mechanisms**: [G350](../mechanisms/G350-heap-stack-rule-calls.md)
- **Flags**: `ts-deep-calls`
- **Decides**: `ts-deep-calls` adopted

## Problem and Mechanism

A generated TypeScript parser called the body of every rule as a JavaScript function, so a nesting of a few thousand
recursive rule calls ended the parse with the error of the JavaScript stack, far below the 100,000 nested recursive
calls that the Go parsers and the VMs reach. The limit was a property of the host, not of the grammar or the
configured depth limit.

The parser now recurses on the host stack only while the nesting of recursive rule calls (`Parser.depth`) is at
most `deepAt` (128, `deepFrom` in the library). Beyond it, the body of a recursive rule runs as a generator on a
stack that the parser holds on the heap (`Parser.drive`): a resumable form of a rule asks for the call of a rule's body
by yielding 0 with the body and the binding level in `reqGen` and `reqMin`; the driver pushes the body's generator, runs it, and
resumes the asker with the result in `ret`. An exception that a body throws is delivered to the generator below it, so
the `finally` blocks of the resumable forms run as in the recursive form. The host stack then holds a bounded number of
frames whatever the nesting, and the depth limit is the only limit of the nesting, with the error of the limit when it is
passed.

The resumable forms are the second printed form of the rules that lie on a cycle of the rule call graph (a nontrivial
strongly connected component, or a rule that calls itself: the recursion flag of the rule policy) and call a rule of their own cycle, and of the
outlined functions and the lines of those rules. Only a cycle nests without bound. A rule off every cycle, and a call from a
rule to a rule of another component, add a nesting that is bounded by the longest chain of calls between components of the
call graph, `L` rules at most; the parser runs them on the host stack, in place, and a rule of a cycle that such a rule
calls at the nesting of the threshold starts its own driver. The host stack of a parse therefore holds at most
`deepFrom` nested recursive calls on the host (those below the threshold) plus the `L` rules of the longest chain,
whatever the input. `L` is at most the number of rules of the grammar; it depends on the grammar and never on the
input. The analysis (`Resumable`, in flowplan) is the one of the stream, which marks every function that reaches a demand
of input: a table that is a stream's keeps that closure, and a table that is only deep marks the functions of the cycles.
A stream and a deep nesting share one driver, and the stream's driver forwards the demands for input.

`Unlimited` stays an option error on TypeScript. The heap stack lets a parse go as deep as its limit allows, but the
memory it takes is then bounded only by the memory limit, which a parser without limit controls does not have, and
the host's own recursive helpers (a user's `JSON.stringify` of the tree) are not bounded by either.

Off means that the rule calls of the parser never use the heap stack: the printer prints no second form of a rule and no
switch to it, so the parser is the recursive-only parser that earlier versions printed, and the library lacks
`Parser.deepBody` and `Parser.drive`. The resumable forms of the library's methods are printed only for a parser with a
stream or a deep nesting; a parser with neither carries none of them. What stays in its library text is the protocol
that the stream classes the library keeps override: the empty `enter`, `callBodyGen` and `invokeGen` methods, the
fields of the driver, and the rule's `gen` field, about a hundred lines.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| speed, memory, size | Applied | A parser on the default is correct at the nesting of the limit; the cost is in Results |

## Reproduction

`go test ./internal/backend/codegen/typescript/print -run TestDeepCalls` pins:

- the parse of nested parentheses to each depth of 3, 400, 50,000, 99,998 and the limit, in every mode that has its own forms
  of the call (plain, types, limits, observability, Document) and for a stream with several chunk sizes, with the
  error of the limit past it;
- the parity of every parser of the corpora of the flag tests with the engine, values, errors, units and insertions,
  with `deepAt` set to -1 so that every rule body runs on the stack of generators;
- the printed text with the setting on and off.

The sizes below are `sxir gen -lang ts` of the grammars of `testdata/grammars`, without and with `-no-opt ts-deep-calls`.

## Results

Size of the generated files (bytes, `parser.ts` and the embedded `lib.ts`; gzip is the three files of the parser together at level 9):

| Grammar | parser.ts off | parser.ts on | lib.ts off | lib.ts on | gzip off | gzip on |
|:--|--:|--:|--:|--:|--:|--:|
| cel | 174,951 | 214,629 | 339,448 | 353,219 | 107,376 | 114,202 |
| csv | 15,292 | 15,349 | 307,232 | 308,845 | 85,227 | 85,675 |
| cue | 594,420 | 703,284 | 343,474 | 357,245 | 151,483 | 164,363 |
| duckdb | 2,604,215 | 2,966,614 | 342,745 | 356,516 | 278,074 | 311,762 |
| golang | 856,987 | 1,122,917 | 340,172 | 353,943 | 163,658 | 186,943 |
| json | 31,601 | 39,638 | 304,018 | 305,631 | 86,047 | 86,841 |
| python | 935,949 | 1,172,730 | 343,879 | 357,650 | 183,298 | 208,373 |
| typescript | 1,463,361 | 1,893,391 | 342,250 | 356,021 | 218,968 | 260,218 |
| xml | 158,737 | 174,193 | 325,171 | 326,784 | 103,321 | 105,906 |
| yaml | 323,255 | 375,677 | 327,137 | 328,750 | 119,733 | 126,063 |

| Workload | Baseline | Candidate | Change | Uncertainty |
|:--|--:|--:|--:|:--|
| Time of TypeScript Parse | not measured | not measured | | No window has run |
| Generated TypeScript size | `ts-deep-calls` off | on | see the table above | exact sizes of one generation |

The second printed form makes `parser.ts` 0.4 percent larger for a grammar whose recursion is rare (csv) and 10 to 31
percent larger for a grammar that is mostly recursive (xml 10, duckdb 14, yaml 16, cue 18, cel 23, json and python 25,
typescript 29, golang 31); the gzip of the three files grows 0.5 to 19 percent. The first version of the setting
printed the form for every rule that reaches a recursive call, which grew duckdb by 38 percent and cue by 26 percent; limiting it
to the rules of the cycles removes that growth, but not the growth of a grammar whose rules nearly all lie on the cycles of its
expression rules: every rule of a cycle needs the form, since a rule that stays on the host stack would recurse on it through the
nested driver. A profile that weighs size more than the nesting of its inputs can turn the setting off.

## Correctness and Tradeoffs

A call of a recursive rule pays one comparison of the nesting with the threshold, and a rule that a deep nesting
runs on the heap stack pays a generator object per call. The library functions that walk a tree recursively (result
conversion, `marshal`, `toString`, the typed conversions, the Document's reuse walks, observation) are bounded too; see
the deep tests of the deep-calls tests of the TypeScript printer package (a Document edit before a deep tail, two cycles joined by long chains of rules off every cycle, and the modes of the parse). A user's own recursion over a deep tree, such as
`JSON.stringify`, is outside the parser: it still uses the host stack.

### Recursion Inside the Library

The recursion of an Operators Rule does not pass through a call of a rule: the operand of a prefix operator and the right
operand of an infix operator are parsed by the library's own methods, one level of the recursion at a time. Past the
threshold a level runs as a generator on the heap stack, as the body of a recursive rule does, so a nesting of operators
reaches the same limit as a nesting of rules. The printer fails generation, with an internal error, if the library's
methods call one another on a cycle that this form does not cut, so a new recursion of the library cannot be added
without a form for it. The analysis of the rule cycles is checked in every deep table, suspended or not: a call that closes a cycle
of rules must be in a resumable function, or the pass ends with an internal error. The tests break each part in turn
(a seed dropped from the marking, the choice of the resumable call, the check itself) and each break fails a test.

## Alternatives Considered

The criterion for a resumable form is the module's own call graph (its strongly connected components and the cycles among them), not the recursion flag of the rule policy.
`Rec` merges a rule with its value-free twin: a rule that is recursive only through its twin has `Rec` set although its
own component of the call graph has no cycle. In the grammar of CUE, `attribute` calls `attr_body`, which lies on the cycle
with `attribute/value-free`; `attribute` itself is on no cycle, so it keeps the host stack and starts a driver where it
enters the cycle, while the twin, which is on the cycle, has the resumable form. The printer fails the generation of a
parser in which a rule on a cycle of the graph has none (`TestDeepCallsEveryCycleRuleHasAFormTS`).

| Design | Parser size | Cost below the threshold | Work |
|:--|:--|:--|:--|
| Two forms, the second only for rules on a cycle (this record) | +0.4% to +31%, see Results | one comparison of the nesting per recursive call: JSON, 192 KB, 20.4 ms against 20.6 ms with the setting off | done |
| One generator form for every recursive rule | about 0%: it replaces the direct form | a generator object and a driver step per recursive call: 35.5 ms against 20.1 ms, about +75% | small |
| One state-machine form (a pc and a frame, run directly or resumed) | about 0% to +10%: spill and reload code at each recursive call site | estimated between the two, not measured; V8 loses the structured loops of a flattened body | large: a new lowering to a basic-block form and a new printer |

The timings are single runs of Node.js 24 on one machine, each after a warm-up of 30 parses and a mean of 60, with
the parser's library text changed (`deepAt = -1`) to run every body on the heap stack: indicative only, not a
measurement in a window. The one generator form would cost every parse the generator figure, and parse speed ranks
first, so the two forms were kept. The state-machine form remains a possible follow-up if the size rows demand it.

## Decision and Limits

Adopted by default. No time is claimed: no window has measured the comparison on the first recursive call or the
generator cost at depth. The profile shares of the cost wait for a window.
