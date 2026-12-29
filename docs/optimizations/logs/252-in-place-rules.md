# 252. Rules in Place

- **Status**: Experiment
- **Date**: 2026-12-29
- **Mechanisms**: [M224](../mechanisms/M224-rules-in-place.md)
- **Flags**: `in-place-rules`
- **Decides**: `in-place-rules` experiment

## Problem and Mechanism

After [growth loops](236-growth-loops.md), a parse of the left-recursive calculator still makes one generic call for each
rule on the way from an operand to its literal: `unary = neg / power`, `power = pow / primary`, `primary = ws p:(number /
group)`. Several of these rules are called from one place, so their functions share no code, and each call counts its
unit, takes its level, saves the position and returns a value through the call's protocol.

The setting `in-place-rules` makes the build mark such rules, and the function that makes the call evaluates the body itself, with the
same units, levels and restored position ([Rules in Place](../mechanisms/M224-rules-in-place.md)).

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Generated Go, ordinary typed parses | Partial | Rules called from one place, not memoized, without variables, bindings or recovery |
| Generated Go recognizer and Node parses | Not applied | The setting is lowered for the typed table only |
| Documents, observed parses, parses that insert missing tokens | Not applied | They record, report or number what each call does |
| Closure engine, VMs, TypeScript | Not applicable | Not built |

## Reproduction

```sh
go run ./bench/value-instructions -workloads calclr,calc,json -compare in-place-rules
go test -run 'TestInPlace' ./internal/ir/core ./internal/middleend/flowlower ./internal/backend/codegen/golang/print
go test -run 'TestVerifyModule' ./internal/ir/code/flow
```

## Results

Not measured: neither instructions, time, generated code size nor the time to compile the larger functions.

## Correctness and Tradeoffs

A call of an eligible rule makes four kinds of events: the unit of the call, the nesting level, the events of the body,
and the level given back. The function in place makes the same events in the same order with the same checks, so a limit
stops both at the same point. What a call isolates is kept: the captures are variables of the rule's own, cleared at
its entry, a cut in the body commits no choice outside it, and a failure restores the position. The conditions exclude
everything else that a call saves or stores: a memo entry, variables, recovered errors and the frame of a reader parse
that commit points belong to.

`TestInPlaceRules` compares the generated parsers with the setting on, alone and with `growth-loops`, with the engine in
values, errors and compute units; `TestInPlaceRulesLimits` compares them with the setting on and off under compute and
nesting limits, expectations, bytes and an observed parse, and with a Document in the parser; and `TestInPlace` checks
that each body is lowered at most twice.

The cost is code: at most one more copy of each marked body, and larger functions, in which the Go compiler may
allocate registers less well.

## Decision and Limits

An experiment, off in every profile, until instructions and time are measured on the corpus and code size is known.
