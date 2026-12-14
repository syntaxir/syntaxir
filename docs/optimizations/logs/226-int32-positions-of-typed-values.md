# 226. Int32 Positions of Typed Values

- **Status**: Implemented
- **Date**: 2026-12-14
- **Mechanisms**: none (the representation of the range of the typed values of generated Go parsers)
- **Flags**: none

## Problem and Mechanism

Every typed value of a generated Go parser with ranges embeds `input.Span`, whose `Start` and `End` were two `int`
fields: 16 bytes in each struct and each node. A string node, `TNode[string]`, was 32 bytes, half of it range, and a
tuple or list node of the library, `TSeq`, 88. The input of every parse is at most 2^31−1 position units
([Default Limits](../../../spec/runtime/parsing.md#default-limits)), so a position fits in an `int32`.

`Start` and `End` are now `int32`. `Range` returns them as ints, and the library's `TSpan` and `TSetSpan` keep their
`int` signatures, so the library and the generated code convert where they build a `Span` or read its fields. The
match cells of the parse (`TMatch`) already kept 32-bit positions; a published string node now takes them without
widening. The change of the fields is a change of the library protocol.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Generated Go typed parses and typed Documents, with ranges | Applied | Every struct, node, error and missing value |
| Generated Go typed parses with `spanless-values` | Applied | Only `Error` and `Missing`, which keep their `Span` |
| Generated Go Node trees, engine | Not applicable | Ranges of `valueimpl.Data`, already 32-bit (record 091) |
| Generated TypeScript | Not applicable | Ranges are numbers |

## Reproduction

The sizes on a 64-bit platform, which `TestTypedValueSizes` pins:

```sh
go test -run TestTypedValueSizes ./pkg/runtime/libgo
```

## Results

Sizes in bytes, before and after:

| Type | Before | After |
|:--|--:|--:|
| `input.Span` | 16 | 8 |
| `TNode[string]` | 32 | 24 |
| `TNode[any]` | 32 | 24 |
| `TNode[[]any]` | 40 | 32 |
| `TNode[int]` | 24 | 16 |
| `TErrorValue` | 32 | 24 |
| `TMissingValue` | 48 | 40 |
| `TSeq` | 88 | 80 |

A struct of a grammar's types package with ranges is 8 bytes smaller. The typed bytes of a parse of JSON, against
`encoding/json` decoding into `any`, are for a measurement window.

## Correctness and Tradeoffs

Every position of a parse is below 2^31, so the conversions never truncate. A program that reads `Start` and `End`
as ints converts them or calls `Range`; that is a break of the public type `input.Span`. The memory limit counts the
arenas of a typed parse at the sizes of their elements, so a typed parse counts fewer bytes than before and may
succeed under a limit at which it failed.

## Decision and Limits

A representation with no second form to choose, so it has no setting (record 080). 32-bit platforms are not
measured.
