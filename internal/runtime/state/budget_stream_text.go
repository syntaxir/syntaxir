package state

// Snapshot materialization follows the bounded detached-text path. Build a new
// source and offsets privately: interruption must not corrupt the previous
// cache record or any immutable string already returned from it.
func (in *Input) controlledSnapshotText(start, end int) string {
	if end-start > StreamTextChunk || in.Loaded()-start < 64 {
		return in.detachedText(start-in.Base, end-in.Base)
	}
	candidate := StreamTextSnapshot{Base: start, End: start + min(StreamTextChunk, in.Loaded()-start)}
	in.Control.chargeValueBytes(candidate.End - candidate.Base)
	candidate.Source = string(in.Bs[candidate.Base-in.Base : candidate.End-in.Base])
	in.StreamText = candidate
	return normalizedString(candidate.Source[:end-start], in.Unit)
}
