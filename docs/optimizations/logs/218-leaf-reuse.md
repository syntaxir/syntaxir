# 218. Leaf Reuse

- **Status**: Rejected
- **Date**: 2026-12-22
- **Mechanisms**: none
- **Result**: Slots would answer at most 2.2% of the rule evaluations of the corpus samples and 0.14% of their work, as an upper bound, for a slot per leaf rule on every backend
- **Revisit when**: A workload evaluates rules without unbounded repetitions again at the same position often enough that the bound of this measurement, taken on that workload, reaches a share a timed run can show

The leaf policy of rules and the program of the measurement are kept as the signed tag
[`attempt/leaf-reuse`](https://github.com/syntaxir/syntaxir/tree/attempt/leaf-reuse).

## Problem and Mechanism

A rule that an ordinary parse does not memoize is evaluated again after every backtrack that calls it at the same
position. [Design record 095](../../design/records/095-first-set-guards-and-leaf-reuse.md) proposed leaf reuse
(the setting `leaf-reuse`, mechanism G540): for a **leaf rule**, one that is not memoized, no leader, on no cycle of
the call graph, reads no variable, has no `#recover`, `#missing` or `#stream`, no unbounded repetition (scan, run and
skip-run sites and the threshold rules of record 097 included), is no Operators Rule and calls only leaf rules, a
parser would keep a slot with the rule's last evaluation and answer a later call at the same position from it,
counting the units and the storage of the evaluation again, where the expectations and the farthest position that
the evaluation would record are already recorded or would be dropped. The slots are storage of the parse, so the
`Memory` count would grow by them. The record builds leaf reuse only if the share of the evaluations that the slots
would answer, measured first, shows a real benefit (its Decision 2); otherwise leaf reuse alone is dropped.

## Reproduction

On the tag:

```sh
go run ./hack/leafshare "$PWD" json csv cel cue duckdb golang python typescript xml yaml
```

The program builds the Core IR of each corpus grammar in `testdata/grammars/` with the default settings, takes its
leaf rules from the analysis, and parses every sample input of the grammar (the `.txt` files beside it) with the
reference parser and a trace. A call is counted as answered when it evaluates a leaf rule at the position of that
rule's last evaluation in the same parse; the conditions on expectations, limits and growths that a reuse also
needs are ignored, so the count is an upper bound. The work of an evaluation is the number of rule evaluations
nested in it, itself included.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Evaluations a slot would answer | The sample inputs of 10 corpus grammars, 27,554 rule evaluations | 606 (2.2%): duckdb 316 of 6,008 (5.3%), golang 89 of 3,296 (2.7%), yaml 60 of 2,222 (2.7%), typescript 85 of 3,235 (2.6%), python 35 of 7,301 (0.5%), cue 20 of 3,396 (0.6%), xml 1 of 500, json, csv and cel none |
| Work of those evaluations | The same parses | 0.14% of the nested evaluations of all parses; at most 0.4% on one grammar (duckdb) |
| Leaf rules | The same grammars | 4,332 of the evaluations are of leaf rules (15.7%); the rules answered most are keyword and operator-token rules of one terminal |

A leaf has no unbounded repetition, so its evaluation is short: the answered calls are almost all calls of rules
that match one keyword, operator or character class, and each answer would save about one evaluation. The record's
own first estimate, 8 to 20% of node evaluations, counted the rules with scan sites, such as `ws`, which leaf reuse
excludes because their walks keep state; the scan mechanism already makes those calls cheap.

## Decision

Rejected. Even as an upper bound, the share of work is too small to show in a timed run, while leaf reuse would add
a slot per leaf rule to every parse, counted toward `Memory`, a setting with its own conditions on expectations and
limits, and a protocol and instruction-set change on every backend. The first-set guards and the line guards of
record 095 stand without it.
