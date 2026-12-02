package check

import "syntaxir.dev/sxir/pkg/grammar/ast"

// Commits is the commit-site analysis of a program: the repetitions at whose iteration ends a parse
// from a reader may drop the input before (see spec/proofs/reader-input.md). The analysis is one
// of the Core IR module of the rules (internal/middleend/corepass, ComputeCommits); the front end
// keys its result by the expressions of the grammar that the module's nodes were built from.
type Commits struct {
	// Sites holds the commit sites, each with the repetitions of a minimum of 2 or more on the path
	// from its frame's body to it, itself included, outermost first: an iteration end is a commit
	// point only while each has reached its minimum.
	Sites map[*ast.Repeat][]*ast.Repeat
	// Calls holds the call sites that commit the frames they open, each with the repetitions of a
	// minimum of 2 or more on the path from its frame's body to it.
	Calls map[*ast.Ref][]*ast.Repeat
	// Choices holds the choices on committed paths that have an alternative after the taken one,
	// with the offsets that their anchors keep.
	Choices map[*ast.Choice]CommitKeep
	// Refused holds, for each other repetition, why it is not a commit site.
	Refused map[*ast.Repeat]string
	// Rules holds, for each repetition, the rule whose body holds it.
	Rules map[*ast.Repeat]string
	// Frames holds the rules that can run in a committed frame.
	Frames map[string]bool
}

// CommitKeep is the number of offsets from a choice's start that its anchor keeps, in bytes and in
// UTF-16 units.
type CommitKeep struct {
	UTF8, UTF16 int
}
