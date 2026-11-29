# 155. The Value-Free-Lines Setting

- **Status**: Rejected
- **Date**: 2026-11-29
- **Mechanisms**: none; value-free lines, once E030, are part of the design of [value-free twins](../../design/implementation/value-free-twins.md)
- **Flags**: `value-free-lines`
- **Result**: Turning value-free operand lines off changes compute units, as turning value-free bodies off does (record 154): the lines then call the valued rules where they called their twins, which the memo answers separately
- **Revisit when**: The specification no longer gives a rule and its twin memo entries of their own, or no longer decides by the action of an operand line which of its calls evaluate twins

The candidate is kept as the signed tag
[`attempt/value-free-lines-setting`](https://github.com/syntaxir/syntaxir/tree/attempt/value-free-lines-setting).

## Problem and Mechanism

An operand line of an Operators Rule whose action reads only captures leaves the value of the line unused. Every
backend therefore runs such a line value-free, its calls outside captures take the value-free twins, and only the
captures build the values that the action reads. The route had no control, and the catalog classified it as an
optimization.

The candidate added the build setting `value-free-lines`: the build of the Core IR decided per line whether the line
ran value-free, and with the setting off every such line built the value that its action leaves unused. As for rule
bodies ([record 154](154-the-value-free-bodies-setting.md)), a line that builds its value calls the valued rule where
the value-free line called the twin, and the memo answers the two separately
([Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)).

## Units With the Setting Off

On the language grammars, only one operand line of `python` takes the route, and it never meets a valued call of the
same memoized rule at the same position, so the engines count the same units with the setting off on every grammar
and input. A grammar that calls a memoized rule from two valued alternatives and then from an operand line with an
action, on `12 `, counts 19 units with the setting on and 15 with it off on the closure engine and both VMs, with 8
evaluations and 1 memo hit against 6 and 2 in a Document. The setting changes units wherever a grammar has that
shape.

The figures below are what value-free lines save on the language grammars, measured on the candidate.

## Reproduction

The deterministic figures come from the settings part of the metrics on `52897f41a` with the plain-calls setting and
the candidate (Go 1.27.1, Apple M3 Max):

```sh
go run ./bench/metrics collect -parts settings -o settings.txt
```

For each profile, the part generates the ten language grammars of `testdata/grammars` and the witness `text-compare`
twice: once with the profile's own values and once with `-no-opt value-free-lines`. It records the variant's value
minus the profile's. The units above come from the engine test of build settings, run on the language grammars and
on the grammar above.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Time | — | Not measured. Parse time needs a measurement window |
| Generated parsers | All eleven grammars | Only `python` has an operand line that the setting changes; the other ten grammars generate the same Go and TypeScript in every profile |
| Generated Go source | `python` | 125 bytes larger with the setting off |
| Generated TypeScript source | `python` | 114 bytes larger with the setting off |
| Stripped Go binary | All eleven grammars | No difference |
| Compile steps | `python` | 21 more steps (17 in `size`) with the setting off |
| Allocations, bytes allocated | The inputs of the language-grammar matrix | No difference in any profile |
| Retained memory | `ParseValue` | Within the part's noise: `python` +96 bytes and +2 objects in `speed`, −48 bytes and −1 object in `memory`, none in `size` |

## Decision

Rejected, as the value-free-bodies setting is: a setting must leave the units of every parse unchanged on every
backend, and which calls of an operand line evaluate twins is part of the units the specification defines. The
specification now says so for operand lines, value-free lines are classified as part of the design of value-free
twins, with no control, and the grammar above is a regression case of the engine test of build settings and of the
TypeScript comparison.

## Correction of 2026-11-30

The retained memory above was measured after one collection. A collection moves the values of a `sync.Pool` to a
victim cache, which stays live until the next collection, so the figures counted the scratch memory that a parser
keeps in a pool for its next parse as memory that the parse retains. The measurement now collects until the pools are
empty (`LiveHeap` of `internal/bench/allocs`, [record 160](160-the-typed-direct-rules-setting.md)). The setting was
withdrawn before the correction, so its retained figures, which showed no difference, were not measured again. The
other axes are not affected.
