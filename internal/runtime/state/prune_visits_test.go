//go:build !sxir_budget_controls_reference

package state

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// pruneVisitsEnv holds the positions and whether to prune, "n" or "n prune", for TestPruneVisitsWorkload.
const pruneVisitsEnv = "SXIR_PRUNE_VISITS"

// TestPruneVisitsWorkload is the parse whose statements TestPruneVisits counts: the engine's memo and scan sites
// hold a record at every position of n, a reader parse holds an anchor at every position that it has passed, and
// with "prune" both prune each 1024 positions, so that most of what they hold stays at most prunes.
func TestPruneVisitsWorkload(t *testing.T) {
	size, prune := strings.CutSuffix(os.Getenv(pruneVisitsEnv), " prune")
	if size == "" {
		size, prune = "4096", true
	}
	n, err := strconv.Atoi(size)
	if err != nil {
		t.Fatal(err)
	}
	p := &Parser{Input: Input{Control: NewBudgetControl(nil, runtime.Limits{Memory: 1 << 60})}, Memo: NewMemoTable()}
	p.Eof, p.Pos, p.Trail = true, n, make([]Undo, 0, 3*n)
	for pos := range n {
		list := recEntry{list: &errList{entries: []recEntry{{err: &value.SyntaxError{Pos: pos}}}, n: 1}}
		p.Memo.Store(MemoStored{Key: MemoKey{Rule: 1, Pos: pos, Env: []any{pos}}, CtxResult: CtxResult{Errs: list}})
		p.ScanStore(0, pos, pos, 1, make([]*valueimpl.Node, 3))
	}
	p.Control.memoHeld = 1
	reader := readerWatermarkParser(1, input.Bytes, 0)
	for pos := 1024; pos <= n; pos += 1024 {
		for at := pos - 1024; at < pos; at++ {
			reader.Anchor(at, 0)
		}
		if prune {
			p.streamDropRecords(pos)
			p.PruneStreamMemo(pos)
			reader.CommitPoint = pos
			reader.pruneBelow(pos)
		}
	}
	if prune && (p.Memo.base != n || reader.Memo.base != n) {
		t.Fatalf("the floors are %d and %d after the last prune, want %d", p.Memo.base, reader.Memo.base, n)
	}
}
