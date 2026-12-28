<!-- generated:facts -->
<!-- /generated:facts -->

A generated Go parser that does not compare a literal in place calls the library's match for it. The call
gives the terminal node of the literal and whether it matched, though such a call never asks for the node.
This mechanism calls a match that gives only whether the literal matched, and tests a literal of one byte in
an inlined call before it.

## Mechanism and Invariants

`flow.skipLit` replaces `flow.matchLit` where the match only decides where to go on. The parser prints it as
`SkipLiteral`, which compares the literal with the input read in place, or as `MatchLiteral` does in a parse
that tracks the input it examines or reads a stream. For a literal of one byte the parser first calls
`SkipByte`, which the compiler inlines: it moves past the byte if the input read in place has it at the
position. A one-byte literal that matches so costs no call, and the text of the parser stays one line for
each literal. With the limit controls both have a `Logical` form that counts what the match advances over.

The position after the match, the expectation of a miss and the units counted are those of the library's
match.

## Scope

Literals that `inline-literals` ([M130](M130-short-literal-comparisons.md)) does not compare in place, in the
functions of a generated Go parser other than the traced copies. A literal with U+FFFD can match an invalid byte
of the input and a case-insensitive one folds its text; both keep their own matches. A parser with Documents
calls `SkipLiteral` alone, which records the input that the match examines.

## Controls and Measurements

`literal-skips` turns it on. Record [243](../logs/243-size-profile-calls.md) holds the size and the
instructions.

## Evidence and Implementation

Source owners: the Flow pass `literal-skips` in internal/middleend/flowpass, the operation `flow.skipLit`,
and `SkipLiteral` and `SkipByte` of the Go library.

[Optimization Catalog](../README.md)
