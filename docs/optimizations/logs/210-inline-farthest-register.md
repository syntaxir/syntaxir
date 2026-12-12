# 210. Inline Farthest Register

- **Status**: Adopted
- **Date**: 2026-12-13
- **Mechanisms**: [M210](../mechanisms/M210-inline-farthest-register.md); it supersedes M170 ([166](166-placeholder-expectation-advance.md))
- **Reference control**: `sxir_reference_inline_farthest`

## Problem and Mechanism

Every parse tracks its farthest failure, which its error reports, and most
parses do not record expectations. The position lived in the record of
expectations: a parse without them kept a placeholder entry there, a failure
at a new farthest position reset the record and added the entry again (record
166 cut that to a move of the position when the entry was there), and every
isolation, merge and memo hit went through the record's operations to carry a
position. Inside a lookahead every failure still paid for the test of the
silent depth before anything else.

The position is now one register, the same in a parse that records
expectations and one that does not, and the record holds entries only in a
recording parse. A record in which nothing failed has the position -1. The
order of the tests in `expect` is: a failure before the position returns; in
a parse that does not record, one at or past it moves it; in a recording parse
the record path runs. A lookahead saves the position and sets it past every
position (`exp.silence`, `flow.silence`, the VM instruction `SILENCE`), so
the first test drops every failure inside it, and restores it at its end
(`exp.unsilence`, `UNSILENCE`). An isolation inside a lookahead still starts
at -1, so a label or a recovery there sees the failures inside it; it records
no expectation while the silent depth is positive. A merge past the position
moves it even when it brings no expectation, so a memo hit, the end of an
isolation and a carried outcome reduce to a maximum of two positions in a
parse that does not record. Where a label of `@error` or a recovery reports
an error, it takes the farthest failure inside it when that is past its start,
which a position of -1 never is.

Why this is exact is the projection lemma of the errors proof
([Lemma 4](../../../spec/proofs/errors.md#lemma-4-projection)): the farthest
failure of a combination of records is the maximum of theirs, whatever their
items, so the register computes the position the specification defines in
either recording mode. No unit changes: the record charges none.

The reference build tag `sxir_reference_inline_farthest` makes a parse that
does not record expectations record them as a recording parse does, in the
engines and the generated Go library, and drops them when the parse makes its
error. Its witnesses are the corpus cases `capture frames`, `many memoized
rules`, `guards` and `recovery`, which fail at many positions, hit the memo,
run lookaheads and recover.

## Reproduction

```sh
go test -run 'Exp|InlineFarthest|MakeErrorWithout' ./internal/ir/code/exec/... ./internal/runtime/state ./pkg/runtime/libgo ./internal/backend/codegen/common
go test -tags sxir_long -run '^TestExpectationRecordMutantsFail$' ./internal/runtime/engine
hack/test-reference-tags.sh sxir_reference_inline_farthest
```

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Results, units | Conformance cases; the corpus of the backend-claims test; the reference-tag transcript | Identical |
| Instructions | `go tool objdump` of `cmd/sxir` (arm64), before (`e1684b5ee`) and after | Engine `Expect` 196 → 40 with a split cold path of 88; engine and Go library `MergeExpected` 116 → 36 with a cold path of 48; Go library `Expect` 44 + 168 → 40 + 88 |
| Record operations | Successful parses of the benchmark workloads, counted per call | See Operation Counts |
| Time | — | Not measured; needs a measurement window |

## Operation Counts

Counted per call on successful parses of the benchmark workloads, at `e1684b5ee` and with this
change, by counters added to a scratch copy of each (not part of the tree). A record-path call is a
call of the part of `expect` past its guards; a silent-depth test is a failure that the test of the
silent depth dropped, which the position past every position now drops in the first test. The
engine's parses without expectations count the same as generated Go. Parses that record
expectations add exactly the same entries; their resets of the record differ only by where a merge
resets it.

| Workload | Failures | Record-path calls, generated Go without expectations | Placeholder entries added | Silent-depth tests | Entries added with expectations (closure) |
|:--|--:|--:|--:|--:|--:|
| JSON | 258,541 | 258,541 → 0 | 1 → 0 | 0 → 0 | 219,888 → 219,888 |
| JSON_CJK | 85,094 | 85,094 → 0 | 1 → 0 | 0 → 0 | 70,828 → 70,828 |
| CSV | 104,168 | 99,167 → 0 | 1 → 0 | 5,001 → 0 | 99,167 → 99,167 |
| XML | 184,888 | 171,869 → 0 | 575 → 0 | 11,309 → 0 | 114,663 → 114,663 |
| Arith_OperatorsRule | 286,071 | 230,356 → 0 | 1 → 0 | 55,715 → 0 | 230,356 → 230,356 |
| Arith_LeftRec | 330,207 | 330,207 → 0 | 55,715 → 0 | 0 → 0 | 587,791 → 587,791 |
| Minilang | 421,686 | 292,626 → 0 | 21,890 → 0 | 122,158 → 0 | 677,559 → 677,559 |
| Recovery | 402,164 | 277,232 → 0 | 21,589 → 0 | 117,428 → 0 | 638,558 → 638,558 |
| Outline | 39,962 | 24,962 → 0 | 1 → 0 | 15,000 → 0 | 20,004 → 20,004 |

## Decision

Adopted, and on in the default build. A parse that does not record
expectations does no record work, and a lookahead drops its failures with the
test that every failure makes first. The cost is two VM instructions per
lookahead, which save and restore the position.
