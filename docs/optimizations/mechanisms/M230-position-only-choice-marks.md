<!-- generated:facts -->
# M230: Position-Only Choice Marks

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Choice marks of generated Go parsers whose state changes nothing but the position
- **Every parser of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_position_marks` | reference build tag | — | — | — | Go Node, Go recognizer, typed Go | [232](../logs/232-position-only-choice-marks.md) |
<!-- /generated:facts -->

A mark of a framed body in a generated Go Node parser saves the position, the variables, the capture trail, the
recovered errors and the missing-token path, and a return to it restores all of them. When the code between a mark
and its reset changes none of those parts besides the position, the printer writes the mark as a position-only mark
(`p.PosMark()`) and the reset as `p.Pos = x.Pos`. The printer decides from the parts that the lowering declares on
each mark, joined over every `markState` that sets it ([record 232](../logs/232-position-only-choice-marks.md)).

## Mechanism and Invariants

A mark is position-only when no `markState` that sets it declares a part besides the position: no variable that the
expression binds, no capture, no recovered error and no inserted missing token. The verifier of the lowered functions
already restricts a mark to its resets, the read of its position and, where it has the trail part, the drop of the
trail past it, so a position-only mark is never read for a part it does not save. A mark with any part keeps the whole
form. Both forms parse the same as the engine on every input: the same result, tree, errors and farthest failure.

## Scope

Marks of the framed bodies of generated Go parsers, in parses and recognizers. Direct bodies and typed values already
mark the position alone, the TypeScript printer already declares only the parts of each mark, and the engine and the
VMs keep their own representation of the state.

## Controls and Measurements

The mechanism has no setting: the two forms parse the same, so nothing chooses between them. The reference build tag
`sxir_reference_position_marks` builds the Go printer that prints every mark as `p.Mark()` and every reset as
`p.Reset(x)`, and the parsers of both builds must agree with the engine, so the comparison is same-source. Record 232
counts the instructions of generated `Parse`: 4.2% fewer on JSON, 7.1% on XML and 4.6% on CSV, with typed
`ParseValue` unchanged within the spread of the runs.

## Evidence and Implementation

`TestGeneratedPositionMarks` compares a grammar whose choice changes the position alone, and one grammar for each part
of a mark, with the engine; its negative control in the long tier prints every mark position-only and requires each of
the four to differ from the engine.

Evidence records:
[232](../logs/232-position-only-choice-marks.md).

Source owners: the Go printer package and the generated-parser library (`pkg/runtime/libgo`).

[Optimization Catalog](../README.md)
