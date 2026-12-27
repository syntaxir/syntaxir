package state

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// memoryParser returns a parser under a memory limit that admits everything.
func memoryParser(t *testing.T) *Parser {
	t.Helper()
	if !BudgetControlsEnabled {
		t.Skip("a build without budget controls counts no memory")
	}
	p := &Parser{Memo: NewMemoTable()}
	p.Control = NewBudgetControl(nil, runtime.Limits{Memory: 1 << 40})
	return p
}

// A scan record that holds elements is a holder, as a memo entry is: its store raises the highest
// position of a holder, so that a stream's prune keeps the elements counted while the record remains.
// A record without elements holds nothing that a commit lets go of, and raises nothing.
func TestScanRecordWithElementsIsHolder(t *testing.T) {
	p := memoryParser(t)
	p.Eof = true
	p.Pos = 40
	p.ScanStore(0, 20, 40, 3, nil)
	if p.Control.memoHigh != 0 {
		t.Fatalf("a record without elements raised the holders to %d", p.Control.memoHigh)
	}
	kid := p.NewNode(nodes.Data{})
	p.ScanStore(0, 30, 40, 3, []*valueimpl.Node{kid})
	if p.Control.memoHigh != 30 {
		t.Fatalf("a record with elements at 30 left the holders at %d", p.Control.memoHigh)
	}
}
