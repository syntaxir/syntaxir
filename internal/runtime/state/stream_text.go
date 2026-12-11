package state

const StreamTextChunk = 1024

// StreamTextSnapshot owns a small immutable copy of already loaded input.
// Returned substrings retain at most one chunk; offsets remain parser-owned.
type StreamTextSnapshot struct {
	Base, End int
	// Source holds the window bytes of [Base, End), which text normalizes (normalizedString).
	Source string
}

func (in *Input) snapshotText(start, end int) string {
	if start == end {
		return ""
	}
	c := &in.StreamText
	if start >= c.Base && end <= c.End && c.Source != "" {
		return normalizedString(c.Source[start-c.Base:end-c.Base], in.Unit)
	}
	if BudgetControlsEnabled && in.Control != nil {
		return in.controlledSnapshotText(start, end)
	}
	// Do not read ahead for text or repeatedly copy tiny reader fragments.
	// Oversized ranges use the ordinary detached-string path.
	if end-start > StreamTextChunk || in.Loaded()-start < 64 {
		return normalizedText(in.Bs[start-in.Base:end-in.Base], in.Unit)
	}
	c.Base, c.End = start, start+min(StreamTextChunk, in.Loaded()-start)
	c.Source = string(in.Bs[c.Base-in.Base : c.End-in.Base])
	return normalizedString(c.Source[:end-start], in.Unit)
}
