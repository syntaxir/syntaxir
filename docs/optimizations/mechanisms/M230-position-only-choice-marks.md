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

The printer checks `positionOnlyMarks` before it applies the rule, so the reference build (`sxir_reference_position_marks`)
prints every mark as `p.Mark()` and every reset as `p.Reset(x)`. Both forms must parse the same as the engine on every
input; the reference build exists to compare the two, not to be chosen by a setting.
