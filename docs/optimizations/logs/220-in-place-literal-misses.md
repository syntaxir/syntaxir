# 220. In-Place Literal Misses

- **Status**: Adopted
- **Date**: 2026-12-13
- **Mechanisms**: [G560](../mechanisms/G560-in-place-literal-misses.md)
- **Flags**: `literal-misses`
- **Decides**: `literal-misses` adopted

## Problem and Mechanism

A generated Go parser compares a literal of at most four code points in place (`inline-literals`). When
the comparison misses, it calls the library's match (`MatchLiteralLogical`, or `MatchLiteralOrdinary` in a
parser without limit controls). The match tests whether the parse tracks the input it examines and whether
it reads a stream, compares the literal again, scans the literal's code points for U+FFFD and only then
records the expectation. A miss is the common outcome of a literal in a choice or after a repetition, so
the parse pays that path at most literals it tries.

The Flow pass `literal-misses` gives the miss of each such literal without U+FFFD a branch of its own: in
a parse that reads its whole input in place and does not track it (`flow.untrackedInPlace`, the field
`Parser.UntrackedInPlace`), the parser records the literal's expectation (`flow.expect`) and leaves as the
match's failure does. Elsewhere the match stays. A literal with U+FFFD keeps the match everywhere: an
invalid byte of the input decodes to U+FFFD, so the literal can match where the bytes differ.

The library sets `UntrackedInPlace` wherever it sets the input (`setSource`) or the tracking (`setTracking`)
of a parse. Tracking does not start during a parse: it is set where a parse begins and cleared where its
observation ends, after the parse.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| Generated Go, Node, recognizer and typed tables | Partial | Batch parses of a string; not Document, observed, stream or reader parses, and not literals with U+FFFD |
| Generated TypeScript | Not applicable | It compares no literal in place |
| Engine and VMs | Not applicable | They compare no literal in place |

## Reproduction

Baseline: `literal-misses=0` at the same revision. Candidate: the default. The workloads are the JSON,
CSV, XML and calculator rows (typed `ParseValue` and generated `Parse`).

## Results

Deterministic counts only; no timing window has been taken. Instructions retired per parse (the count at
40 parses less the count at none, over 40, with the garbage collector off; the mean of two runs, which
differ by less than 0.3%), for the calculator on `ArithInput(20000)`, JSON and XML on 256 KiB of
`JSONInput` and `XMLInput`, and CSV on `CSVInput(5000)`:

| Workload | `literal-misses=0` | Default | Change |
|:--|--:|--:|--:|
| Calculator, generated `Parse` | 103,170,580 | 97,541,466 | −5.5% |
| Calculator, typed `ParseValue` | 103,062,707 | 97,421,236 | −5.5% |
| JSON, generated `Parse` | 130,177,715 | 128,122,037 | −1.6% |
| JSON, typed `ParseValue` | 89,823,939 | 87,632,034 | −2.4% |
| XML, generated `Parse` | 138,580,352 | 136,746,726 | −1.3% |
| XML, typed `ParseValue` | 97,570,004 | 95,532,951 | −2.1% |
| CSV, generated `Parse` | 65,822,336 | 61,669,740 | −6.3% |
| CSV, typed `ParseValue` | 57,065,924 | 52,883,018 | −7.3% |

## Correctness and Tradeoffs

The pass changes only what `inline-literals` wrote, and only where the target prints the form: the
bytecode and TypeScript targets have no in-place literals, and their lowerings reject the operation. The
generated parsers are compared with the engine with the setting on and off: values, errors, expectations
and exact compute units in Node and typed parsers, Documents and reader parses, on literals with and
without U+FFFD and inputs with invalid bytes
(`internal/backend/codegen/golang/print/literal_misses_test.go`). A library that lets a Document parse
take the branch fails that comparison. The pass test `TestLiteralMissesReplacement` requires that a
literal with U+FFFD keeps the match, and `TestLiteralMissesNeedsTheMiss` that the pass rewrites only a
match that leaves exactly where it misses. A pass that gave a literal with U+FFFD the branch failed the
comparison with the engine in a one-off run on a copy; that mutant is not part of the suite. Each
literal compared in place grows by a field test, the expectation and a jump.

## Decision and Limits

On by default.
