//go:build sxir_long

package libgo_test

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
	"syntaxir.dev/sxir/internal/testing/visitcount"
)

func streamVisits(t *testing.T) *visitcount.Workload {
	t.Helper()
	return visitcount.New(t, codegentest.ModuleRoot(), "./pkg/runtime/libgo", "TestStreamVisitsWorkload",
		"syntaxir.dev/sxir/pkg/runtime/libgo", "syntaxir.dev/sxir/pkg/runtime/instrument")
}

// commitStatements returns the statements that the commits of TestStreamVisitsWorkload run for n positions and for
// twice as many: those of the whole workload less those of the same one without commits.
func commitStatements(t *testing.T, w *visitcount.Workload, edit *mutanttest.Edit) (once, twice uint64) {
	t.Helper()
	commits := func(n int) uint64 {
		env := fmt.Sprintf("SXIR_STREAM_VISITS=%d", n)
		all, fill := w.Statements(t, edit, env+" commit"), w.Statements(t, edit, env)
		if all < fill+uint64(n) {
			t.Fatalf("the commits of %d positions run %d statements and %d without them", n, all, fill)
		}
		return all - fill
	}
	const n = 128 * 1024
	return commits(n), commits(2 * n)
}

// visitsGrowth is the most that the statements of the commits may grow, in percent, when the positions double:
// twice, and a tenth for what a random hash and the order of a map change.
const visitsGrowth = 220

// TestStreamCommitVisits checks that all commits of a stream together run statements that grow as the input does,
// while most of what the stream holds stays at each: a walk over what stays fails it whether or not the walk counts
// in the steps that a prune returns.
func TestStreamCommitVisits(t *testing.T) {
	if once, twice := commitStatements(t, streamVisits(t), nil); 100*twice > visitsGrowth*once {
		t.Errorf("the commits run %d statements, and %d for twice the positions", once, twice)
	} else {
		t.Logf("%d and %d statements", once, twice)
	}
}

// TestStreamCommitVisitsMutants is the negative control of TestStreamCommitVisits: walks that return no steps.
func TestStreamCommitVisitsMutants(t *testing.T) {
	w := streamVisits(t)
	for _, m := range []struct {
		name string
		edit mutanttest.Edit
	}{
		{"the slots of the memo", mutanttest.Edit{File: "pkg/runtime/libgo/stream.go", Old: "\tp.memo.prune(k)\n",
			New: "\tp.memo.prune(k)\n\tfor i := range p.memo.slots {\n\t\tif p.memo.slots[i] == ^p.memo.slots[i] {\n\t\t\treturn\n\t\t}\n\t}\n"}},
		{"the recovered errors", mutanttest.Edit{File: "pkg/runtime/libgo/stream.go", Old: "\tp.pruneScanRecords(pos)\n",
			New: "\tp.pruneScanRecords(pos)\n\tfor i := range p.Recovered {\n\t\tif i < 0 {\n\t\t\treturn\n\t\t}\n\t}\n"}},
		{"the trail", mutanttest.Edit{File: "pkg/runtime/libgo/stream.go", Old: "\tp.Trail, _ = clearSpare(p.Trail)\n",
			New: "\tfor i, all := 0, p.Trail[:cap(p.Trail)]; i < len(all); i++ {\n\t\tall[i] = undo{}\n\t}\n"}},
		{"the counts of the profile", mutanttest.Edit{File: "pkg/runtime/instrument/profile.go", Old: "\tr.floor = pos\n\treturn steps\n",
			New: "\tr.floor = pos\n\tfor k := range r.seen {\n\t\tif k.pos < pos {\n\t\t\tdelete(r.seen, k)\n\t\t}\n\t}\n\treturn steps\n"}},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			once, twice := commitStatements(t, w, &m.edit)
			if 100*twice <= visitsGrowth*once {
				t.Errorf("the mutant passes: %d statements, and %d for twice the positions", once, twice)
			}
		})
	}
}
