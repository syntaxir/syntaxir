package flowplan

import (
	"slices"

	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/pass/pipe"
)

// Commit points.
//
// A parse from a reader may drop the input below a commit point (corepass.ComputeCommits). Which
// repetitions, scans and calls of a table commit is a fact of the table's own Core IR after the Core
// passes, so each table of a program is analysed on its own module: the Node table, the recognizer
// and the typed table of one program can differ in their twins and forms, and with them in their
// commit sites. The pass reader-commits sets the commit points of each table (Committing), and the
// lowering emits their operations (lowerdata.Options.Commits). Without it the tables have none, and
// a reader parse keeps its whole input.

// PassReaderCommits is the name of the pass reader-commits (Committing), and of the flag that turns it
// on.
const PassReaderCommits = "reader-commits"

// CounterCommitSites is the counter of reader-commits: the commit sites of the tables.
const CounterCommitSites = "commit sites"

func init() {
	pass.Register(pass.Flag{Name: PassReaderCommits, Kind: pass.KindCorePass, Experiment: true,
		Doc:       "a parse from a reader drops the input below the commit points that the analysis of the grammar finds",
		Tradeoff:  "A reader parse holds a window of its input instead of all of it, against a test of the committed frame at each commit point, anchor and committed call of every parse",
		Mechanism: "A290", Record: 172, Backends: pass.On(pass.BackendRecursiveVM, pass.BackendIterativeVM),
		Witnesses: []string{"guards"}})
}

// Committing is the pass reader-commits: it sets the commit sites, committed calls and anchors of the
// module of each table of the program as the commit points that its functions are lowered with
// (lowerdata.Options.Commits). The units that share a table keep sharing it. The tables it is given are
// unchanged.
var Committing = pipe.New(pipe.Def[*plandata.Cores, *plandata.Cores]{
	Decl: pipe.Decl{Name: PassReaderCommits, Counters: []string{CounterCommitSites},
		Obligation: "No evaluation of a reader parse reads input below a commit point of a committed frame, except what the anchors keep (spec/proofs/reader-input.md)."},
	In: plandata.CoresIR, Out: plandata.CoresIR,
	Run: func(x *pipe.Ctx[*plandata.Cores], c *plandata.Cores) (*plandata.Cores, pass.PreservedSet, error) {
		out := *c
		out.Units = slices.Clone(c.Units)
		tables := map[*plandata.TableIR]*plandata.TableIR{}
		for i, u := range out.Units {
			ir, ok := tables[u.IR]
			if !ok {
				ir = commitTable(u.IR, cancel.New(x.Context()))
				x.Count(CounterCommitSites, len(ir.Opts.Commits.Sites))
				tables[u.IR] = ir
			}
			out.Units[i].IR = ir
		}
		return &out, pass.PreserveNone(), nil
	},
})

// commitTable returns the table ir with the commit sites, committed calls and anchors of its module
// set as the commit points that its functions are lowered with (lowerdata.Options.Commits). ir is
// unchanged. It polls control, which may be nil.
func commitTable(ir *plandata.TableIR, control *cancel.Control) *plandata.TableIR {
	out := *ir
	corepass.Query(ir.M, control, func(f *corepass.Facts) {
		out.Opts.Commits = corepass.ComputeCommits(ir.M, f, control)
	})
	return &out
}
