package state

import "sync/atomic"

// The thresholds of the charge model ("Run Sites" and "Scan Sites" in spec/runtime/parsing.md). They
// decide which walks look up and store records and which runs a Document records, so they decide
// the charged units; every backend uses the same values, and no option changes them.
const (
	// runHotSpan is the length of input that a walk of a run site may walk again, below the
	// furthest point that the walks before it reached, before the site turns hot. A walk shorter
	// than that changes nothing at the site, not even the furthest point, so a caller does
	// not pass it to RunWalked.
	runHotSpan = 64
	// scanHotSpan is the number of characters that a walk of a scan site matches before it looks
	// for the record of its start, and the length of a walk that can turn the site hot. A smaller
	// value lowers the cost of each call that a record answers and raises the cost of the walks that
	// find none: the steps of a parse with records exceed those of a parse without by two for each
	// walk of at least scanHotSpan characters. It equals flow.ScanHotSpan, which the Flow lowering
	// writes into generated code.
	scanHotSpan = 16
	// minRecordedLen is the number of elements below which a Document does not record a run: a
	// short repetition costs little to run again. It equals exec.MinRecordedRun, which the Go library
	// of generated parsers is printed with.
	minRecordedLen = 16
)

// Tuning holds the test-only settings of one parse: thresholds lowered below those of the charge
// model, so that short inputs reach the hot paths, and switches that turn records off or break one
// check on purpose, for the negative controls. A parse reads the settings of its own Parser only,
// and the zero value, which every parse outside tests has, selects the charge model and the
// correct algorithm. Nothing in a parse writes them.
type Tuning struct {
	// RunHot, when not 0, replaces the run-site hot span (runHotSpan).
	RunHot int
	// ScanHot, when not 0, replaces the scan-site hot span (scanHotSpan).
	ScanHot int
	// MinRec, when not 0, replaces the number of elements below which a run is not recorded
	// (minRecordedLen).
	MinRec int
	// SkipOff disables skip-run, run-site and scan-site records, for tests that compare parses
	// with and without them.
	SkipOff bool
	// SkipMut, when not 0, breaks the records: a reused record leaves out one part of what it
	// records (SkipKeepPos and the other Skip constants), or walks never record (SkipNeverRecord).
	SkipMut int
	// RunMut, when not 0, breaks the condition on seed reads (RunOpenGrowthsOnly,
	// RunForgetsEntryReads) or on insertions (RunIgnoresInsertions, RunIgnoresSilentSites) under
	// which a run is recorded.
	RunMut int
	// MemoMut, when not 0, breaks one check of the dependency memo (the Ctx constants name the
	// checks).
	MemoMut int
	// MissingMut, when not 0, breaks the missing-token limit of a stream parse
	// (MissingLimitPerElement).
	MissingMut int
	// ShareChunks makes a Document parse that starts with results of earlier parses take its values from
	// chunks and its texts from the text, as a parse from scratch does (Parser.OwnValues), for a test
	// that shows the storage that the Document then keeps.
	ShareChunks bool
	// Commits, when not nil, receives the position of each commit point that the parse marks, in
	// order, for tests of the exact commit points. Nothing in a parse reads it.
	Commits *[]int
	// CommitMut, when not 0, breaks the watermark of a reader parse: it drops the unit before the
	// commit point too (CommitDropBefore), keeps none of the units of the anchors of choices
	// (CommitDropKept), or drops the memo entries at the anchors' positions (CommitDropAnchorMemo);
	// or it keeps the insertions before the commit point of a reader or stream parse
	// (CommitKeepInsertions).
	CommitMut int
	// PoisonDropped makes the watermark of a reader parse overwrite the input that it drops with
	// PoisonUnit while the window still holds it, so that a read below the floor that the floor
	// missed changes the result.
	PoisonDropped bool
	// PassMut, when not 0, selects the reference of the passes of a batch parse with recovery
	// enabled (PassRecoveryOnly, the single recovering parse that the passes replace) or breaks the
	// driver of the passes (the other Pass constants), for the tests of the passes.
	PassMut int
	// PassEnd, when not nil, receives the parser of each pass of a whole-input parse, a stream or a
	// Document parse and the error that the pass ended with when the pass ends, before the parser is moved to
	// the next pass or released, so that the tests that check the state of a parse, or a stop inside
	// a pass that the driver replaces with the strict error (MissingLimitStop), read it from the
	// parse that the entry points run.
	PassEnd func(p *Parser, err error)
	// DocPassMut, when not 0, breaks the two memos of a Document with recovery enabled (the DocPass
	// constants), for the tests of the Document's passes.
	DocPassMut int
	// StrictRead, when not nil, receives the copy of each strict entry that a recovery pass of a
	// Document reads with edits to apply, after they are applied, so that a test can count the reads
	// or give each a value of its own.
	StrictRead func(e *MemoEntry)
	// ShareMut, when not 0, turns off the entries that the strict pass of a batch parse or a stream
	// hands to its recovery pass (ShareOff, the reference with a fresh memo) or breaks the hand-off (the
	// other Share constants), for the tests of the hand-off (Parser.TakeStrictEntries).
	ShareMut int
	// Handoff, when not nil, receives what the hand-off of a batch parse or a stream did
	// (HandoffStats), or the memory counts around the hand-off of a Document parse, for the tests of
	// its memory. Nothing in a parse reads it.
	Handoff *HandoffStats
	// ShareMeasure makes the recovery pass also evaluate the body of each call whose result it takes
	// from the strict memo (Parser.measureReplaced). The parse then counts the units of those
	// evaluations, which HandoffStats.Replaced sums, and so exactly the units of the parse whose
	// recovery pass reads no strict entry (ShareOff). It is for tests, with Handoff set.
	ShareMeasure bool
	// Stats, when not nil, counts the sites that turn hot and the walks answered from a record in
	// the parses that carry it, for tests that check a parse reaches the hot paths. Nothing in a
	// parse reads it.
	Stats *HotStats
}

// HotStats counts what the hot paths of the parses that share it did (Tuning.Stats). The counters
// are atomic because the parses of one test may run concurrently; the tests of a package each
// make their own, so that parallel tests do not see each other's parses.
type HotStats struct {
	// RunHotTurns counts the run sites that turned hot: once for each site and lookahead state of
	// a parse, so counting it costs nothing on the hot path.
	RunHotTurns atomic.Int64
	// ScanHits counts the walks answered from a record.
	ScanHits atomic.Int64
}

// MissingLimitPerElement gives each element of a stream the whole missing-token limit, rather
// than the stream one limit (Tuning.MissingMut).
const MissingLimitPerElement = 1

// RunHotSpan returns the run-site hot span of the parse; that of the zero value is the charge
// model's.
func (t *Tuning) RunHotSpan() int {
	if t.RunHot == 0 {
		return runHotSpan
	}
	return t.RunHot
}

// ScanHotSpan returns the scan-site hot span of the parse; that of the zero value is the charge
// model's.
func (t *Tuning) ScanHotSpan() int {
	if t.ScanHot == 0 {
		return scanHotSpan
	}
	return t.ScanHot
}

// minRecorded returns the number of elements below which a run is not recorded in the parse.
func (t *Tuning) minRecorded() int {
	if t.MinRec == 0 {
		return minRecordedLen
	}
	return t.MinRec
}

// Tuning returns the settings of the parse, which the backends read for the hot spans.
func (p *Parser) Tuning() *Tuning { return &p.tune }

// SetTuning sets the settings of the parse. The engine sets them from ParseOptions.Tune, which only
// tests set, and the tests of this package set them on their own parsers.
func (p *Parser) SetTuning(t Tuning) { p.tune = t }

// The settings of Tuning.PassMut.
const (
	// PassRecoveryOnly runs a parse with recovery enabled as one recovering pass, without a strict
	// pass: the parse that the passes replace, which the tests compare the recovery pass with.
	PassRecoveryOnly = iota + 1
	// PassStrictRecovers leaves #recover active in the strict pass (Parser.Strict unset).
	PassStrictRecovers
	// PassStrictInsertionProgram runs the strict pass on the program with insertion, without
	// inserting.
	PassStrictInsertionProgram
	// PassStrictPlainProgram runs the strict pass on the program of the parse instead of the strict
	// program, whose leaders leave out the left calls of the skips of recoveries.
	PassStrictPlainProgram
	// PassRecoveryError returns the recovery pass's syntax error when both passes fail.
	PassRecoveryError
	// PassRecoveryLimitError returns the missing-token limit error of a recovery pass that the limit
	// stops, instead of the strict pass's error.
	PassRecoveryLimitError
	// PassRecoveryOneBudget keeps the default compute limit of the strict pass alone for both passes.
	PassRecoveryOneBudget
	// PassRecoveryCumulativeBudget gives the recovery pass, under the default compute limit, what
	// the strict pass left of its default as well as its own.
	PassRecoveryCumulativeBudget
	// PassRecoveryBitsJoined enables recovery in a parse without insertion when a #recover can fail
	// by the analysis of either recovery program, not that of the program the parse runs.
	PassRecoveryBitsJoined
	// PassRereadCounted keeps the whole input of a reader parse in the window of its strict pass,
	// which it can never drop, instead of keeping what the watermark drops aside.
	PassRereadCounted
	// PassRereadUncounted keeps the units that the strict pass of a reader parse keeps for its
	// recovery pass outside its memory count, and never drops them.
	PassRereadUncounted
	// PassReaderAtKept makes the strict pass of a parse of an io.ReaderAt keep the input for its
	// recovery pass, as that of a reader of chunks does, instead of the recovery pass reading the
	// source again.
	PassReaderAtKept
	// PassRecoveryErrorBuilt builds and charges the final error of a recovery pass that fails.
	PassRecoveryErrorBuilt
	// PassRecoveryNoStrictDiagnostic leaves the strict pass's error out of the diagnostics of a
	// recovery pass that succeeds.
	PassRecoveryNoStrictDiagnostic
	// PassRecoveryUnits drops the units of the strict pass when the recovery pass starts.
	PassRecoveryUnits
	// PassStrictOwnID looks up the strict entries of a pass-independent rule under the rule's ID in
	// the recovery program instead of its ID in the strict program (Rule.StrictID).
	PassStrictOwnID
	// PassRecoveryDuplicates reports the first error of the recovery pass equal to the strict pass's
	// error, which the parse leaves out (Parser.StrictError unset).
	PassRecoveryDuplicates
	// PassNoCheckpoints keeps no checkpoint in the strict pass of a start rule with a #stream
	// repetition, so that its recovery pass starts at the beginning of the input.
	PassNoCheckpoints
	// PassRestartStream starts the recovery pass at the beginning of the input although the strict
	// pass kept a checkpoint.
	PassRestartStream
	// PassStreamFreshMemo gives the recovery pass of a stream no access to the strict pass's memo.
	PassStreamFreshMemo
	// PassUncountedCheckpoint leaves the checkpoint of a start rule with a #stream repetition, and what
	// it keeps of the strict pass, out of the memory count, and never drops it.
	PassUncountedCheckpoint
	// PassForeignInitEnv makes the recovery pass of a start rule with a #stream repetition resume in the
	// initial environment of the strict pass's program, as if a variable had been rebound.
	PassForeignInitEnv
	// PassReusedNoCheckpoint records no checkpoint at an element that a Document reuses from the run of
	// a #stream repetition (ResumeRepeat, on the closure backend; the VMs run what the Flow lowering
	// emits, whose mutant is flowlower.ResumeReusedNoCheckpoint).
	PassReusedNoCheckpoint
	// PassRunFromStart takes the run of a #stream repetition from its start in a recovery pass of a
	// Document that resumes at a commit point (ResumeRepeat, on the closure backend; that of the Flow
	// lowering is flowlower.ResumeRunFromStart).
	PassRunFromStart
)

// The settings of Tuning.DocPassMut.
const (
	// DocPassShareNone runs the recovery pass of a Document without reading the strict memo.
	DocPassShareNone = iota + 1
	// DocPassOneMemo runs both passes of a Document on the strict memo.
	DocPassOneMemo
	// DocPassEditStrictOnly applies an edit of a Document to the strict memo only.
	DocPassEditStrictOnly
	// DocPassAbortKeepsOther drops only the memo of the pass that an interruption stops.
	DocPassAbortKeepsOther
	// DocPassStatsLast reports the counts of the last pass of a parse as the parse's.
	DocPassStatsLast
	// DocPassMemoryOwnOnly leaves the memo of the other pass out of the memory of a pass.
	DocPassMemoryOwnOnly
	// DocPassLimitDropsBoth drops both memos when the missing-token limit stops the recovery pass.
	DocPassLimitDropsBoth
	// DocPassStreamTopHit answers the top call of a start rule with #stream from the strict memo in
	// the strict pass of a Document also when the entry is a failure.
	DocPassStreamTopHit
	// DocPassStreamTopShort reuses a success of the top call of a start rule with #stream that ends
	// before the end of the input in the strict pass of a Document.
	DocPassStreamTopShort
	// DocPassReleaseBoth drops both memos of a Document whose caches pass its memory limit, where
	// releasing the recovery memo would bring them within it.
	DocPassReleaseBoth
	// DocPassDropKeepsRecovery leaves the recovery memo in place where the Document drops its history
	// (Document.dropHistory).
	DocPassDropKeepsRecovery
	// DocPassRecoveryDropsLog clears the edit log of a Document where it drops the recovery memo alone
	// (Document.dropRecovery), so that the strict entries miss the edits that no parse has applied.
	DocPassRecoveryDropsLog
	// DocPassRecoveryKeepsSnapshot keeps the previous snapshot of a Document for sharing where it drops
	// the recovery memo alone (Document.dropRecovery).
	DocPassRecoveryKeepsSnapshot
	// DocPassStrictKeepsRecovery keeps the recovery memo of a Document during the strict pass when
	// the memory count passes the limit, and stops for memory instead.
	DocPassStrictKeepsRecovery
	// DocPassStatsBeforeSetup clears the statistics of a Document parse before its setup, so that a
	// stop there loses the last statistics.
	DocPassStatsBeforeSetup
	// DocPassBetweenKeeps keeps both memos of a Document when an interruption or a setup error ends
	// the parse between its strict and its recovery pass.
	DocPassBetweenKeeps
	// DocPassStrictUncounted leaves out of the memory of the recovery pass of a Document the storage
	// of the strict pass's values.
	DocPassStrictUncounted
	// DocPassCaptureKeepsRecovery keeps the recovery memo of a Document after the strict pass of a
	// parse that it decides, so that the capture of a snapshot stops for memory instead.
	DocPassCaptureKeepsRecovery
	// DocPassStrictReadWrites lets a recovery pass's read of the strict memo of a Document change the
	// entry that it reads: stamp it as seen, apply the pending edits to it in place and read the index
	// of the position.
	DocPassStrictReadWrites
	// DocPassStampsApart numbers the assignments of the recovery pass of a Document in its own memo,
	// so that their stamps repeat those of the strict pass's assignments.
	DocPassStampsApart
	// DocPassReachPerPass takes the reach of the recovery pass of a Document at its own start instead of
	// the start of the parse (Parser.Reach), so that the assignments of the strict pass are out of it.
	DocPassReachPerPass
	// DocPassStrictStamps lets a recovery pass's read of the strict memo of a Document stamp the entry
	// that it finds as seen, and nothing else of DocPassStrictReadWrites.
	DocPassStrictStamps
	// DocPassStrictAdvances lets a recovery pass's read of the strict memo of a Document apply the
	// pending edits to the entry that it finds in place, and nothing else of DocPassStrictReadWrites.
	DocPassStrictAdvances
	// DocPassStrictIndex lets a recovery pass's read of the strict memo of a Document go on past the
	// entries that it compares and read the index of the position.
	DocPassStrictIndex
	// DocPassStopKeepsMemos keeps both memos of a Document when a parse returns the memory stop of its
	// recovery pass because the strict pass dropped the checkpoint (Parser.RecoveryStop).
	DocPassStopKeepsMemos
	// DocPassTopRunSite makes the call of a start rule with a #stream repetition in a Document that keeps
	// no checkpoint walk the repetition as every other call of the rule does (Parser.CallTop).
	DocPassTopRunSite
	// DocPassStartKeeps keeps the caches of a Document when the check at the start of its strict pass
	// stops the parse for memory.
	DocPassStartKeeps
	// DocPassSlotStays keeps the slot of a position in a packed chunk of a memo of a Document where a
	// lookup removes its last entry.
	DocPassSlotStays
	// DocPassStoreUnmarked stores through the slot that a lookup finds (MemoTable.at), which does not mark
	// the position as one with entries.
	DocPassStoreUnmarked
	// DocPassStrictOpen leaves the chunks of the strict memo of a Document that a recovery pass opens as
	// they are when that pass ends.
	DocPassStrictOpen
)

// HandoffStats is what the hand-off of the strict pass's entries to the recovery pass of a batch
// parse or a stream did (Parser.TakeStrictEntries, Tuning.Handoff). A Document, whose recovery pass reads its
// strict memo instead, reports only the memory counts.
type HandoffStats struct {
	// Handed and Dropped count the entries handed to the recovery pass and those released.
	Handed, Dropped int
	// Strict is the memory count when the strict pass ended, and Recovery the count when the
	// recovery pass starts, with the handed entries; both are 0 without a memory limit.
	Strict, Recovery uint64
	// Replaced counts the units of the evaluations that the strict memo replaced, and Taken those
	// evaluations; Unlike describes the first of them that did not give the strict entry or that
	// stored an entry, or is "" (Tuning.ShareMeasure).
	Replaced uint64
	Taken    int
	Unlike   string
}

// The settings of Tuning.ShareMut.
const (
	// ShareOff hands no entry to the recovery pass, which starts with an empty memo.
	ShareOff = iota + 1
	// ShareDependent hands the recovery pass the entries of every rule, pass-dependent ones
	// included, as entries of its own memo.
	ShareDependent
	// ShareContextKept hands the recovery pass, beside the entries, the results of calls that read a
	// seed, which the dependency memo keeps in the contexts of their growths, as entries for every
	// context: for each call, the result for the first seed that it read, in place of its entry.
	ShareContextKept
	// ShareCommitDrop keeps no strict entry that the strict pass of a reader parse prunes or stores
	// below its commit point, so that its recovery pass finds only those above the last prune.
	ShareCommitDrop
	// ShareAnchorDrop drops, at a prune of the strict memo in the recovery pass of a reader parse,
	// the entries at the positions of anchors too, so that a lookup below the commit point misses
	// them.
	ShareAnchorDrop
	// ShareStrictHit asks, in the call protocol of a recovery pass that reads the strict memo,
	// whether the strict memo answers a call before the first call is recorded, so that a call it
	// answers is not recorded as a call (SetStrictHitRules).
	ShareStrictHit
	// ShareKeptStop releases the strict entries that a reader parse keeps for its recovery pass
	// together with its kept units when they pass the memory limit, and so stops the recovery
	// pass for memory, in place of releasing the entries alone first (dropKept).
	ShareKeptStop
	// ShareEveryRule adopts the entries of every pass-independent rule that the pass memoizes and
	// that is on no left-recursion cycle, and answers its deferred calls, whether or not the rule is
	// adoptable.
	ShareEveryRule
	// ShareDeferredAlways answers the deferred calls of every adoptable rule, also in a grammar with
	// a left-recursion cycle and for a call with a value.
	ShareDeferredAlways
	// ShareOverSilent takes an entry of the recovery memo that does not answer a call, as it was
	// stored in a lookahead, for no entry, so that the call adopts a strict entry.
	ShareOverSilent
	// ShareScanBound ends the lookup of a strict entry after memoScan entries of the position, as that
	// of a Document does, in every parse.
	ShareScanBound
)
