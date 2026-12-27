package runtime

import (
	"fmt"
	"reflect"
)

// CacheStats describes the incremental history a Document retains. EstimatedBytes includes
// backing buffers and run records, but excludes map buckets, allocator metadata, the document
// text, result trees, shared expectation, error and environment payloads, and strings shared with
// results the caller holds.
//
// The counts are the totals over the memos of the Document: a Document with recovery enabled keeps a
// strict memo and a recovery memo, each with its run records, and Strict and Recovery describe each
// with what it retains beside it (its runs and its backend's buffers). EstimatedBytes also counts
// what the memos share, the edit log and the child stack. A Document without recovery enabled, or
// strict-only, has its one memo in Strict and a zero Recovery.
type CacheStats struct {
	LiveMemoEntries    int
	RetiredMemoEntries int
	RepetitionElements int
	EstimatedBytes     uint64
	// Strict and Recovery describe the strict memo and the recovery memo.
	Strict, Recovery MemoCacheStats
}

// MemoCacheStats describes one memo of a Document and the records kept beside it, as CacheStats
// describes the whole history.
type MemoCacheStats struct {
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
//
// A parse with recovery enabled runs a strict pass and, when that pass fails, a recovery pass. The
// counts are then the totals of the passes, and Strict and Recovery hold the counts of each; Recovery
// is zero when the recovery pass did not run. A parse of a Document without recovery enabled, or
// strict-only, has its one pass in Strict.
type ParseStats struct {
	Evaluated       int // rule bodies evaluated by the parse
	Reused          int // memo hits and resumed repetition elements
	MemoHits        int // memo results reused
	ResumedElements int // repetition elements reused
	// Strict and Recovery are the counts of the strict pass and of the recovery pass.
	Strict, Recovery PassStats
}

// PassStats counts the rule evaluations and reuses of one pass of a parse, as ParseStats counts
// those of the parse.
type PassStats struct {
	Evaluated       int
	Reused          int
	MemoHits        int
	ResumedElements int
}

// ComputeReport receives the compute units that a parse spent (WithComputeReport). Units is the
// total that the Compute limit counts. StrictUnits and RecoveryUnits split it by pass
// (spec/runtime/parsing.md#strict-first-recovery): the units of the strict pass, the parse with
// recovery off, and those of the recovery pass, which a parse with recovery enabled runs only after
// a strict pass that failed with a syntax error, so StrictUnits + RecoveryUnits = Units. A parse
// without recovery enabled, and a strict-only parse (WithoutRecovery), run their strict pass alone
// and report all their units as StrictUnits. A parse rejected before it starts reports zeros.
type ComputeReport struct {
	Units         uint64
	StrictUnits   uint64
	RecoveryUnits uint64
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
