# 155. The Value-Free-Lines Setting

- **Status**: Adopted
- **Date**: 2026-11-28
- **Mechanisms**: [E030](../mechanisms/E030-operators-line-value-elision.md)
- **Flags**: `value-free-lines`
- **Decides**: `value-free-lines` adopted

## Problem and Mechanism

An operand line of an Operators Rule whose action reads only captures leaves the value of the line unused. Every
backend therefore runs such a line value-free, and only the captures build the values that the action reads
([Operators Rule line value elision](../mechanisms/E030-operators-line-value-elision.md)). The route could not be
turned off. The checker found the lines that may take it, and each backend read that finding as the decision.

The build of the Core IR now decides it per line and writes it into the line's Want, which every backend, typed Go
included, reads. `value-free-lines` off gives every such line its value: the line builds the value that the action
leaves unused, with the same results and the same units. Operator lines, whose value is `$op` or its element, are
unchanged. Bisection asks once per line, in the order of the rules and then of their lines. A Go recognizer builds no
values, so the setting leaves it unchanged.

## Reproduction

The deterministic figures come from the settings part of the metrics on `52897f41a` with the plain-calls setting and
this change (Go 1.27.1, Apple M3 Max):

```sh
go run ./bench/metrics collect -parts settings -o settings.txt
```

For each profile, the part generates the ten language grammars of `testdata/grammars` and the witness `text-compare`
twice: once with the profile's own values and once with `-no-opt value-free-lines`. It records the variant's value
minus the profile's. The engines are covered by a test instead of by the metrics: with the setting off, the closure
engine and both VMs give the same results, units and Document statistics as with it on, for every case of the corpus
of the backend-claims test, and the generated Go and TypeScript parsers match the engine with it off.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Time | — | Not measured. Parse time needs a measurement window, and the next window times the setting |
| Generated parsers | All eleven grammars | Only `python` has an operand line that the setting changes; the other ten grammars generate the same Go and TypeScript in every profile |
| Generated Go source | `python` | 125 bytes larger with the setting off |
| Generated TypeScript source | `python` | 114 bytes larger with the setting off |
| Stripped Go binary | All eleven grammars | No difference |
| Compile steps | `python` | 21 more steps (17 in `size`) with the setting off |
| Allocations, bytes allocated | The inputs of the language-grammar matrix | No difference in any profile |
| Retained memory | `ParseValue` | Within the part's noise: `python` +96 bytes and +2 objects in `speed`, −48 bytes and −1 object in `memory`, none in `size` |

## Decision

Adopted in every profile, where it stays on. On the language grammars, only one operand line takes the route, and
turning it off costs a little source and compilation and saves nothing. The route saves a value per match of such a
line, which grammars with value-free operand lines in hot expressions rely on. Its parse time is measured by the next
window.
