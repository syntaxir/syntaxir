package runtime

import (
	"fmt"
	"reflect"
)

// CacheStats describes the incremental history a Document retains. EstimatedBytes includes
// backing buffers and run records, but excludes map buckets, allocator metadata, the document
// text, result trees, shared expectation, error and environment payloads, and strings shared with
// results the caller holds.
type CacheStats struct {
	LiveMemoEntries    int
	RetiredMemoEntries int
	RepetitionElements int
	EstimatedBytes     uint64
}

// ParseStats counts the rule evaluations and reuses of the last parse. Reused is MemoHits plus
// ResumedElements. Evaluated counts the rule bodies that the parse actually evaluated: an
// alternative that a parse skips without evaluating it, as the skip of a guard does, counts no
// evaluation, while it counts the compute units of the evaluation it skips. A parse that observes
// or keeps every call, as a Document's does, takes fewer such skips, so it may count more
// evaluations than another parse of the same input, with the same result and compute units.
type ParseStats struct {
	Evaluated       int // rule bodies evaluated by the parse
	Reused          int // memo hits and resumed repetition elements
	MemoHits        int // memo results reused
	ResumedElements int // repetition elements reused
}

// SnapshotCaptureError reports a field value of a type that a snapshot cannot capture. It
// retains the type and the parse error, never the value.
type SnapshotCaptureError struct {
	Path       string
	ValueType  reflect.Type
	ParseError error
}

func (e *SnapshotCaptureError) Error() string {
	return fmt.Sprintf("cannot capture snapshot field %s with type %v", e.Path, e.ValueType)
}

// Unwrap returns the parse error.
func (e *SnapshotCaptureError) Unwrap() error { return e.ParseError }
