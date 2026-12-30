package flowplan

import (
	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/middleend/flowlower"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
)

// TableBuild returns the build of the Core IR of the Node or recognizer table of the program prog, as
// c selects: the elaboration of the table, whose rules build values only if c.Values is set, with its
// origin map if origin and the sites of the optimizations of the build decided by decide
// (common.TableSource).
func TableBuild(prog elaborate.Program, c plandata.TableConfig) func(*cancel.Control, bool, func(string, any) bool) (*core.Module, error) {
	return func(control *cancel.Control, origin bool, decide func(param string, site any) bool) (*core.Module, error) {
		return elaborate.CoreDecided(prog, origin, c.Values, control, decide)
	}
}

// TableOf returns the Node or recognizer table whose Core IR m the Core passes made of the build of
// TableBuild, with the lowering options that c selects. Every backend that runs the Node or recognizer
// table from Flow IR builds it with TableBuild and TableOf, so that, with the same optimizations, they
// lower the same Core IR with the same options. Classes are inline tests in these tables; the forms
// that only typed rules print are the Flow passes' (flowpass.Target). The table outlines no node; the
// pass outline chooses the outlined nodes of a backend that runs it (Outlining). It polls control,
// which may be nil.
func TableOf(m *core.Module, c plandata.TableConfig, control *cancel.Control) *plandata.TableIR {
	inserts := c.Inserts && flowlower.Inserts(m)
	opts := lowerdata.Options{Logical: c.Logical, Guards: c.Guards, Recovers: flowlower.Recovers(m), Inserts: inserts, Sure: SureRecoveries(m, inserts, control), Observe: c.Observe, Node: true,
		Document: c.Document, Resume: c.Resume, Checkpoints: c.Checkpoints, Traced: c.Traced, Suspend: c.Suspend, Deep: c.Deep}
	return &plandata.TableIR{M: m, Values: c.Values, Opts: opts}
}

// SureRecoveries returns the recoveries of m, the Core IR of a table after the Core passes, whose
// expression the facts of m prove always succeeds in the parses that insert missing tokens or not,
// as inserts says (lowerdata.Options.Sure), or nil if there is none. The facts are those of the
// module that the table lowers, whose nodes the Core passes may have made anew, so that the lowering
// and the facts read the same nodes. m is unchanged. It polls control, which may be nil.
func SureRecoveries(m *core.Module, inserts bool, control *cancel.Control) map[*core.Recover]bool {
	var recs []*core.Recover
	for _, r := range m.Rules {
		if r != nil {
			core.Walk(r.Body, func(n core.Node) {
				if n, ok := n.(*core.Recover); ok {
					recs = append(recs, n)
				}
			})
		}
	}
	if len(recs) == 0 {
		return nil
	}
	var sure map[*core.Recover]bool
	corepass.Query(m, control, func(f *corepass.Facts) {
		for _, n := range recs {
			if f.RecoverySure(n, inserts) {
				if sure == nil {
					sure = map[*core.Recover]bool{}
				}
				sure[n] = true
			}
		}
	})
	return sure
}
