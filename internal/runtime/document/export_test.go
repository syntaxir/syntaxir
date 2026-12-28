package document

import (
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The external tests of this package parse with the engine's programs, which import this
// package, so they cannot be internal tests. These declarations give them the state that a
// Document and a Snapshot keep between parses.

var (
	CopySnapshotError     = copySnapshotError
	CheckedDocumentLength = checkedDocumentLength
)

const (
	ReuseDocumentVMValues      = reuseDocumentVMValues
	SnapshotSharingEnabled     = snapshotSharingEnabled
	SnapshotChildChunksEnabled = snapshotChildChunksEnabled
)

// SetMaxEdits sets the bound of the edit log to n and returns a function that restores it.
func SetMaxEdits(n int) (restore func()) {
	old := maxEdits
	maxEdits = n
	return func() { maxEdits = old }
}

// The memo and records of the strict pass, which is the one pass of a Document without recovery
// enabled.
func (d *Document) Memo() *state.MemoTable                  { return d.strict.memo }
func (d *Document) PendingEdits() int                       { return len(d.edits) }
func (d *Document) RetainedBytes() uint64                   { return d.retainedBytes() }
func (d *Document) Runs() map[state.RunKey]*state.RunRecord { return d.strict.runs }
func (d *Document) SetRuns(r map[state.RunKey]*state.RunRecord) {
	d.strict.runs = r
}
func (d *Document) RunGen() uint32 { return d.strict.runGen }

// HasRecoveryMemo reports whether the Document keeps a recovery memo.
func (d *Document) HasRecoveryMemo() bool { return d.recovery != nil }

// RecoveryMemo returns the recovery memo, or nil.
func (d *Document) RecoveryMemo() *state.MemoTable {
	if d.recovery == nil {
		return nil
	}
	return d.recovery.memo
}

// RecoveryHeldBytes returns what the recovery memo and its stacks add to RetainedBytes, as the memory
// count of a parse has them.
func (d *Document) RecoveryHeldBytes() uint64 { return d.recovery.heldBytes() }

// RecoveryRuns returns the run records of the recovery memo, or nil.
func (d *Document) RecoveryRuns() map[state.RunKey]*state.RunRecord {
	if d.recovery == nil {
		return nil
	}
	return d.recovery.runs
}
func (d *Document) Kids() []*valueimpl.Node                  { return d.strict.kids }
func (d *Document) SetKids(k []*valueimpl.Node)              { d.strict.kids = k }
func (d *Document) Machine() state.BackendState              { return d.strict.machine }
func (d *Document) SetMachine(m state.BackendState)          { d.strict.machine = m }
func (d *Document) Input() *state.Input                      { return &d.in }
func (d *Document) Resumed() int                             { return d.strict.resumed }
func (d *Document) Edits() []state.DocEdit                   { return d.edits }
func (d *Document) SetEdits(e []state.DocEdit)               { d.edits = e }
func (d *Document) SetSequence(n uint64)                     { d.sequence = n }
func (d *Document) SetDefaultTrace(f func(state.TraceEvent)) { d.defaults.Trace = f }
func (d *Document) Start() string                            { return d.start }
func (d *Document) Runner() Runner                           { return d.strict.runner }
func (d *Document) HasPreviousSnapshot() bool                { return d.previousSnapshot.Value() != nil }
func (d *Document) ChangeBaseline() *Snapshot                { return d.changes.previous }
func (d *Document) ParseWithCapture(o state.ParseOptions, capture func(*state.Parser, value.Node, error) error) (value.Node, error) {
	n, err := d.parseWithCapture(o, func(p *state.Parser, n *valueimpl.Node, err error) error { return capture(p, value.NodeOf(n), err) })
	return value.NodeOf(n), err
}

// SnapshotRecord identifies one record of a snapshot graph; records compare by identity.
type SnapshotRecord = *snapshotRecord

// SnapshotGraph is the record graph of a snapshot.
type SnapshotGraph struct{ g *snapshotGraph }

func (s *Snapshot) Graph() SnapshotGraph { return SnapshotGraph{&s.graph} }

func (g SnapshotGraph) Shared() bool                        { return g.g.refs != nil }
func (g SnapshotGraph) Count() int                          { return g.g.count() }
func (g SnapshotGraph) At(i int) SnapshotRecord             { return g.g.at(i) }
func (g SnapshotGraph) ChildCount(r SnapshotRecord) int     { return g.g.childCount(r) }
func (g SnapshotGraph) ChildID(r SnapshotRecord, i int) int { return g.g.childID(r, i) }
func (g SnapshotGraph) Handle(id int) SnapshotNode          { return snapshotHandle(g.g, id) }

func (g SnapshotGraph) NodeCount() int { return len(g.g.nodes) }

// Chunked reports whether r keeps its children in shared child runs.
func (g SnapshotGraph) Chunked(r SnapshotRecord) bool { return r.childChunked }

// ChildChunks returns the shared child runs of r, or nil.
func (g SnapshotGraph) ChildChunks(r SnapshotRecord) *snapshotChildChunks { return g.g.childChunks[r] }

// HasChildSlice reports whether r keeps its children in a slice of its own.
func (g SnapshotGraph) HasChildSlice(r SnapshotRecord) bool { return r.children != nil }

// ChunkChildID returns child i of part p of the child runs c.
func ChunkChildID(c *snapshotChildChunks, p, i int) int { return c.parts[p][i] }

var EqualChangeSnapshots = equalChangeSnapshots
