//go:build !sxir_snapshot_position_overlays

package document

import "syntaxir.dev/sxir/internal/runtime/state"

const snapshotPositionOverlayEnabled = false

// SnapshotNode is a comparable read-only handle. Its zero value denotes nil.
type SnapshotNode struct {
	graph  *snapshotGraph
	ref    *snapshotRecord
	chunks *snapshotChildChunks
}

func newSnapshotHandle(g *snapshotGraph, ref *snapshotRecord, _ int) SnapshotNode {
	return SnapshotNode{graph: g, ref: ref}
}

// Start returns the inclusive start position.
func (n SnapshotNode) Start() int32 { return n.graph.published(n.record().start) }

// End returns the exclusive end position.
func (n SnapshotNode) End() int32 { return n.graph.published(n.record().end) }

// The empty state keeps the default graph layout unchanged.
type snapshotPositionState struct{}

func (g *snapshotGraph) position(_ int, r *snapshotRecord) snapshotPosition {
	return snapshotPosition{r.start, r.end}
}

func (g *snapshotGraph) setPositions(_ *state.Parser, _ *snapshotGraph) {}
