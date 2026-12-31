//go:build sxir_long && !sxir_budget_controls_reference

package state

import (
	"fmt"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
	"syntaxir.dev/sxir/internal/testing/visitcount"
)

func pruneVisits(t *testing.T) *visitcount.Workload {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return visitcount.New(t, root, "./internal/runtime/state", "TestPruneVisitsWorkload", "syntaxir.dev/sxir/internal/runtime/state")
}

// pruneStatements returns the statements that the prunes of TestPruneVisitsWorkload run for n positions and for
// twice as many: those of the whole workload less those of the same one without prunes.
func pruneStatements(t *testing.T, w *visitcount.Workload, edit *mutanttest.Edit) (once, twice uint64) {
	t.Helper()
	prunes := func(n int) uint64 {
		env := fmt.Sprintf("%s=%d", pruneVisitsEnv, n)
		all, fill := w.Statements(t, edit, env+" prune"), w.Statements(t, edit, env)
		if all < fill+uint64(n) {
			t.Fatalf("the prunes of %d positions run %d statements and %d without them", n, all, fill)
		}
		return all - fill
	}
	const n = 128 * 1024
	return prunes(n), prunes(2 * n)
}

// pruneVisitsGrowth is the most that the statements of the prunes may grow, in percent, when the positions
// double: twice, and a tenth for what a random hash and the order of a map change.
const pruneVisitsGrowth = 220

// TestPruneVisits checks that all prunes of the engine together run statements that grow as the input does, while
// most of what the parse holds stays at each, the anchors of a reader parse among it: a walk over what stays fails
// it whether or not the walk counts in the steps that a prune returns.
func TestPruneVisits(t *testing.T) {
	if once, twice := pruneStatements(t, pruneVisits(t), nil); 100*twice > pruneVisitsGrowth*once {
		t.Errorf("the prunes run %d statements, and %d for twice the positions", once, twice)
	} else {
		t.Logf("%d and %d statements", once, twice)
	}
}

// TestPruneVisitsMutants is the negative control of TestPruneVisits: walks that return no steps.
func TestPruneVisitsMutants(t *testing.T) {
	w := pruneVisits(t)
	for _, m := range []struct {
		name string
		edit mutanttest.Edit
	}{
		{"the anchors", mutanttest.Edit{File: "internal/runtime/state/reader_commits.go", Old: "\tp.pruneSkipRecords(w)\n\treturn steps\n",
			New: "\tp.pruneSkipRecords(w)\n\tfor i := range p.Anchors {\n\t\tif p.Anchors[i].Pos < 0 {\n\t\t\treturn steps\n\t\t}\n\t}\n\treturn steps\n"}},
		{"the trail", mutanttest.Edit{File: "internal/runtime/state/stream_ops.go", Old: "\t\tp.Trail, _ = clearSpare(p.Trail)\n",
			New: "\t\tfor i, all := 0, p.Trail[:cap(p.Trail)]; i < len(all); i++ {\n\t\t\tall[i] = Undo{}\n\t\t}\n"}},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			once, twice := pruneStatements(t, w, &m.edit)
			if 100*twice <= pruneVisitsGrowth*once {
				t.Errorf("the mutant passes: %d statements, and %d for twice the positions", once, twice)
			}
		})
	}
}
