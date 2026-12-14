// The files proto_*.go are not generated: they hold the hand-lowered prototype of design record 102
// (docs/design/records/102-typed-lowering.md, Implementation Sequence, stage 0) beside the generated
// parser of the same commit, whose unexported tables and scanners they reuse.
//
//   - ParseValueLowered is the JSON typed table written as record 102 prints it: typed returns, string
//     nodes held as two offsets until they are stored, lists gathered on typed scratch stacks and taken
//     once into exact-size storage, and the units of each action as separate sized events at the points
//     where the generated parser counts them.
//   - ParseValueSkeleton is the same functions, signatures, wrappers and memo doors with every value
//     operation removed, each rule returning its zero value: the control whose instructions less
//     Recognize's are the skeleton residue.
//
// The prototype measures the JSON grammar only, in the form of the record's excerpt: flat rules, memo
// doors, offsets and scratch stacks. It has no framed body, Operators Rule or island. The split memo
// door of the record does not exist yet: both variants call today's CallMemo through an adapter that
// boxes the lowered result, so their door cost is an upper bound on that of the split door. Neither
// variant runs under observation (WithTrace, WithProfile), which needs traced copies of its rules.
//
// bench/value-instructions -prototype measures the three typed parses of this package and its
// Recognize; the parity test compares the lowered variant with ParseValue.

package json
