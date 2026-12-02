<!-- generated:facts -->
# G230: Lazy Input Count

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Default compute budget of a parse in code points
- **An eligible subset, named under Scope, of**: closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `lazy-input-count` | setting (printer) | on | speed on, memory on, size on | adopted (speed, memory, size) | Go Node, Go recognizer, typed Go | [171](../logs/171-the-lazy-input-count-setting.md) |
| `sxir_reference_eager_input_count` | reference build tag | — | — | — | closure, recursive VM, iterative VM | [171](../logs/171-the-lazy-input-count-setting.md) |
<!-- /generated:facts -->

The default compute budget of a parse depends on the length of its input in its position unit. A
parse in code points that reads its UTF-8 input in place does not know that length without a pass
over the whole input, which a parse that ends well within its budget, as nearly every parse does,
never needs.

## Mechanism and Invariants

A parse in code points under the default budget starts with the budget of a lower bound of its
length, ⌈L/4⌉ for an input of L bytes, since a character of UTF-8 has at most four bytes. Its check
of the units compares them with that budget, as with any limit. When the units pass it, the parser
counts the code points of the input once, sets the budget of the count and makes the check again
against it, so that the decision and the limit error are those of the exact budget. The budget does
not decrease with the length, so the budget of the bound is at most the exact one, and a parse that
stays below it would stay below the exact one. An input of at most 1,024 bytes has the floor of the
budget either way and is not counted. Since the default budget is 1,024 units per code point above
its floor, the bound allows 256 units per byte, and a parse counts its input only once it has spent
more than that.

## Scope

Generated Go parses in code points under the default compute budget, with limit controls, of a string
or of a source with a size, and the engines' parses of a source with a size in code points under the
default budget. A parse in the `Bytes` unit knows its length; an explicit compute limit or a parser
without limit controls needs none. The engines and TypeScript decode a string before the parse and
know its length. A reader of chunks has no length before its end and takes the budget of the
furthest position that the parse demands.

## Controls and Measurements

`lazy-input-count` off makes the parser declare that it counts the code points of its input before
the parse and starts with the exact default budget. The decision is one for the parser. The engines
take no settings from the pipeline; their reference build `sxir_reference_eager_input_count` counts a
source with a size before the parse. Record 171 holds the measurements.

## Evidence and Implementation

Record [171](../logs/171-the-lazy-input-count-setting.md) introduces the setting. The design is
[design record 088](../../design/records/088-utf8-input-in-place.md).

The Go printer declares the eager count in the parser's grammar; the counter of logical units in the
Go library makes the count at its check. In the engines the budget control of the parse holds the
count and makes it at the check that finds the units past the limit.

Related mechanisms: [Direct Code-Point Access](M080-direct-code-point-access.md).

[Optimization Catalog](../README.md)
