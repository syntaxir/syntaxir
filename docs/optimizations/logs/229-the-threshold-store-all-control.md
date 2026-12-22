# 229. The Threshold Store-All Control

- **Status**: Experiment
- **Date**: 2026-12-22
- **Mechanisms**: [M210](../mechanisms/M210-threshold-entries.md)
- **Flags**: `threshold-store-all`
- **Decides**: `threshold-store-all` experiment

## Problem and Mechanism

A rule that calls no rule is not memoized at every call, since an entry for each of its evaluations costs more than the
evaluations that it saves. A grammar can still evaluate such a rule from one start once for each alternative that calls
it, and when its body holds a repetition that no site record answers, the evaluations of a chain of alternatives add up
to more than a constant for each input position. The language therefore keeps **threshold entries**
([Threshold Entries](../../../spec/runtime/parsing.md#threshold-entries),
[design record 097](../../design/records/097-threshold-entries-for-leaf-rules.md)): an evaluation of a threshold rule
that went 16 position units or more past its start is stored, and a call looks an entry up only at a start that the
start table marks.

The threshold policy is part of the language: it decides the compute units and the Memory count of a parse, so no
setting turns it off. `threshold-store-all` is its experiment control. With it on for a rule, every evaluation of the
rule is long, as with a threshold of 0 position units: each one stores an entry and marks its start, which is the form
that memoizes the rule at every call. It is off in every profile, and it exists for the comparison of the policy with
that form.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Closure engine, VMs, Go Node, typed Go, Go recognizer, TypeScript | Applies | The control is a mark of the rule that every backend reads at the start of an evaluation |
| Documents and parses that insert missing tokens | Not applicable | They keep no threshold entry; they memoize a threshold rule at every call with or without the control |

## Reproduction

```sh
go test -run 'TestThreshold' ./internal/runtime/engine
go test -run 'TestBackendClaims/threshold-store-all' ./internal/testing/opttest
```

## Results

The control changes the compute units and the Memory count of a parse, since a stored evaluation counts its key and its
entry, so it is compared within its own mode: the results, the errors and the expectations of a parse are the same with
it on and off on every backend, and the units and the Memory count are the same on every backend for each state of the
control. No timing is claimed for it.

## Decision

`threshold-store-all` stays an experiment, off in every profile. It is the control of the comparison that a change of
the threshold or of the definition of a long evaluation needs.

[Optimization Catalog](../README.md)
