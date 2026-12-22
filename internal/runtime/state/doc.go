// Package state is the part of the parse runtime that every backend of the engine shares: the
// parser state (Parser), its input, memo table, expectation record, capture frames, values,
// compute limits, tracing and stream state, and the protocol by which rules are called and grown.
// The result, error, limit and trace types it uses are those of the public package core.
//
// # Backends
//
// A backend runs rule bodies; state runs everything around them. A backend provides:
//
//   - a body for every rule it runs (Rule.Body). A body matches at p.Pos and returns the value
//     and whether it matched; on failure the position is unspecified, as for a Matcher, and the
//     caller restores it. Rule.Act, Rule.Value and the other executable fields of Rule are set by
//     the backend that built the rule;
//   - optionally, state it keeps beside the parser for a parse, such as the stacks of a VM, as a
//     BackendState in Parser.Backend. The package calls it where it lets go of parse state
//     (BackendState.SplitChunks, BackendState.ClearInactive); a Document keeps it from one parse
//     to the next (BackendState.Keep, BackendState.Attach, BackendState.Release). A backend
//     installs its state when a parse first needs it and finds it again through Parser.Backend.
//
// A backend may use the exported state and methods of Parser: it calls rules through Parser.Call
// (or the steps CallBegin, GrowBegin, GrowNextVM, GrowStepVM, GrowEndVM, InvokeBegin, InvokeEnd and
// CallEnd when it keeps its own call stack, as the iterative VM does), records expectations (Parser.Expect,
// Parser.Isolate, Parser.Unisolate), saves and restores the backtracking state (Parser.Mark,
// Parser.Reset), allocates values and frames from the parser's chunks, and spends its budget on
// the parser's BudgetControl. A backend does not change the memo table, the input or the
// expectation record by other means, so that every backend produces the same results, errors and
// trace events for the same grammar and input.
//
// The package stays one package: its parts share the unexported state of the parser, and no seam
// between them would be narrower than the exported surface that a split adds.
package state
