package flowplan

import (
	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
)

// Commit points.
//
// A parse from a reader of chunks may drop the input below a commit point (corepass.ComputeCommits).
// Which repetitions, scans and calls of a table commit is a fact of the table's own Core IR after the
// Core passes, so each table of a program is analysed on its own module: the Node table, the
// recognizer and the typed table of one program can differ in their twins and forms, and with them in
// their commit sites. The lowering emits the operations of the commit points that the analysis finds
// (lowerdata.Options.Commits).

// Committing returns the table ir with the commit sites, committed calls and anchors of its module
// set as the commit points that its functions are lowered with (lowerdata.Options.Commits). ir is
// unchanged. It polls control, which may be nil.
func Committing(ir *plandata.TableIR, control *cancel.Control) *plandata.TableIR {
	out := *ir
	out.Opts.Commits = corepass.ComputeCommits(ir.M, corepass.Compute(ir.M, control), control)
	return &out
}
