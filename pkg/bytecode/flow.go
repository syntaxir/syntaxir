package bytecode

import "fmt"

// Flow is the body of a rule that the VM runs from Flow IR (Module.Flows): a flat list of
// instructions over the registers of one frame, in which the operations of the Flow dialect
// (internal/ir/code/flow) are the instructions that touch the parser. The rule's entry and its
// value are those of the rule's bytecode form: a body returns its value and true, or nil and false.
//
// The immediates of the instructions are Go values of the types below; FlowShapes says which one each
// operation has and how many registers it names.
type Flow struct {
	// Regs is the number of registers of the frame.
	Regs int
	Code []FlowInstr
}

// FlowOp is the operation of a FlowInstr.
type FlowOp uint8

const (
	// FlowConst sets Dst[0] to the immediate (a bool, an int, or nil for the null value).
	FlowConst FlowOp = iota
	// FlowMove sets Dst[0] to Args[0].
	FlowMove
	// FlowNot sets Dst[0] to the negation of the bool Args[0].
	FlowNot
	// FlowPos sets Dst[0] to the position.
	FlowPos
	// FlowSetPos sets the position to the int Args[0].
	FlowSetPos
	// FlowJump continues at Target.
	FlowJump
	// FlowJumpFalse continues at Target when the bool Args[0] is false.
	FlowJumpFalse
	// FlowReturn returns the value Args[0] and the bool Args[1].
	FlowReturn
	// FlowMark sets Dst[0] to the mark of the whole parser state (flow.markState).
	FlowMark
	// FlowReset restores the parser state to the mark Args[0] (flow.reset).
	FlowReset
	// FlowPeek sets Dst[0] to the character, Dst[1] to its width and Dst[2] to whether there is one
	// (flow.peek); a Dst of -1 is discarded.
	FlowPeek
	// FlowGuard sets Dst[0] to whether the guard of a class of the immediate FlowGuardOf fails for
	// the character Args[0] that was read when Args[1] (the peek's ok) holds (flow.guardFails).
	FlowGuard
	// FlowExpect records the expectation of the immediate FlowExpectOf at the position Args[0]
	// (flow.expect).
	FlowExpect
	// FlowUnfresh clears the mark of the node Args[0] if it is a node with the mark (FlowImmOwn), and
	// writes nothing otherwise (flow.unfresh).
	FlowUnfresh
	// FlowCall calls the rule of the immediate FlowCallOf and sets Dst[0] to its value and Dst[1] to
	// its success (flow.callRule).
	FlowCall
	// FlowAdd sets Dst[0] to the sum of the ints Args[0] and Args[1].
	FlowAdd
	// FlowSub sets Dst[0] to the int Args[0] minus the int Args[1].
	FlowSub
	// FlowEq sets Dst[0] to whether Args[0] and Args[1] are equal.
	FlowEq
	// FlowNe sets Dst[0] to whether Args[0] and Args[1] differ.
	FlowNe
	// FlowLt sets Dst[0] to whether the integer Args[0] (an int or a character) is less than Args[1].
	FlowLt
	// FlowLe sets Dst[0] to whether the integer Args[0] is at most Args[1].
	FlowLe
	// FlowStep is the step of an iteration of a loop (flow.step): it requires the position to be past
	// the int Args[0], the position of the loop's last step or -1 before its first, and sets Dst[0],
	// the same register, to the position. Otherwise the code is invalid and the parse ends with an
	// error. The step counts no compute unit.
	FlowStep
	// FlowSilent enters or leaves the lookahead of the immediate FlowSilenceOf (flow.silent).
	FlowSilent
	// FlowAdvance moves the position forward by the int Args[0] (flow.advance).
	FlowAdvance
	// FlowInClass sets Dst[0] to whether the character Args[0] is in the class of the immediate, an
	// index of Module.Classes (flow.inClass).
	FlowInClass
	// FlowAtAnchor sets Dst[0] to whether the position is at the anchor of the immediate, an int: 0
	// the beginning of the input, 1 its end, 2 the beginning of a line, 3 the end of a line
	// (flow.atAnchor).
	FlowAtAnchor
	// FlowMatchLit matches the literal of the immediate FlowLitOf and sets Dst[0] to the null value
	// and Dst[1] to whether it matched (flow.matchLit).
	FlowMatchLit
	// FlowIsolate begins an expectation scope at the position and sets Dst[0] to its mark
	// (flow.isolate).
	FlowIsolate
	// FlowUnisolate ends the expectation scope Args[0] and sets Dst[0] to the farthest failure inside
	// it and Dst[1] to its expectations (flow.unisolate).
	FlowUnisolate
	// FlowMergeExpected merges the expectations Args[1], recorded at the int Args[0], into the
	// enclosing scope (flow.mergeExpected).
	FlowMergeExpected
	// FlowNewTerminal sets Dst[0] to a terminal node from the int Args[0] to the position with the
	// text Args[1], marked if the immediate holds (flow.newTerminalNode).
	FlowNewTerminal
	// FlowNewSeq sets Dst[0] to a sequence node from the int Args[0] to the position with the children
	// Args[1], marked if the immediate holds (flow.newBranchNode).
	FlowNewSeq
	// FlowNewList is FlowNewSeq for a list node (flow.newBranchNode of a list).
	FlowNewList
	// FlowNewVals sets Dst[0] to an empty list of values with room for the immediate, an int
	// (flow.newVals).
	FlowNewVals
	// FlowAppend sets Dst[0] to the list Args[0] with the value Args[1] appended (flow.append).
	FlowAppend
	// FlowSpread sets Dst[0] to the list Args[0] with the children of the node Args[1] appended
	// (flow.append of a spread value).
	FlowSpread
	// FlowText sets Dst[0] to the text of the input from the int Args[0] to the position (flow.text).
	FlowText
	// FlowLiteralText sets Dst[0] to the text of the literal of the immediate, a string index, matched
	// from the int Args[0] (flow.literalText).
	FlowLiteralText
	// FlowStr sets Dst[0] to the string of the immediate, a string index (flow.str).
	FlowStr
	// FlowKidsLen sets Dst[0] to the height of the stack of gathered values (flow.kidsLen).
	FlowKidsLen
	// FlowKids sets Dst[0] to the values gathered above the int Args[0], which it takes off the stack
	// (flow.kids).
	FlowKids
	// FlowDropKids truncates the stack of gathered values to the int Args[0] (flow.dropKids).
	FlowDropKids
	// FlowPushKid pushes the value Args[0] on the stack of gathered values (flow.pushKid).
	FlowPushKid
	// FlowShapeSingle sets Dst[0] to the value of Args[0], matched from the int Args[1] by an
	// expression of the shape of the immediate FlowShapeOf, and Dst[1] to whether it has one
	// (flow.shapeSingle).
	FlowShapeSingle
	// FlowScopeValue sets Dst[0] to the value of a scope whose body, of the shape of the immediate
	// FlowShapeOf, matched Args[0] from the int Args[1] (flow.scopeValue).
	FlowScopeValue
	// FlowSetCapture sets the capture slot of the immediate, a slot, of the current frame to the
	// value Args[0], recording the old value on the capture trail (flow.setCapture).
	FlowSetCapture
	// FlowMarkPos sets Dst[0] to the position of the mark Args[0] (flow.markPos).
	FlowMarkPos
	// FlowFrame sets Dst[0] to the current capture frame (flow.frame).
	FlowFrame
	// FlowNewFrame sets Dst[0] to a new capture frame with a slot for each name of the scope of the
	// immediate (flow.newFrame).
	FlowNewFrame
	// FlowSetFrame makes the frame Args[0] the current capture frame (flow.setFrame).
	FlowSetFrame
	// FlowClearVals sets the values of the frame Args[0] to nil (flow.clearVals).
	FlowClearVals
	// FlowFrameVal sets Dst[0] to the value of the slot of the immediate of the frame Args[0]
	// (flow.frameVal).
	FlowFrameVal
	// FlowAttachFrame sets Dst[0] to the value Args[0], matched from the int Args[1], with the values
	// of the frame Args[2] attached as the fields named by the scope of the immediate
	// (flow.attachFrame).
	FlowAttachFrame
	// FlowShapeCapture sets Dst[0] to the value of Args[0], matched from the int Args[1] by a
	// captured expression of the shape of the immediate FlowShapeOf: as FlowShapeSingle, or the unit
	// node of the range matched where the expression has no value (flow.shapeCapture).
	FlowShapeCapture
	// FlowRunHot sets Dst[0] to whether the walks of the run site of the immediate keep records
	// (flow.runHot).
	FlowRunHot
	// FlowRunBegin begins a walk of the hot run site of the immediate FlowRunWalkOf at the position
	// (flow.runBegin).
	FlowRunBegin
	// FlowRunWalked ends the walk of the run site of the immediate that was not hot and began at the
	// int Args[0] (flow.runWalked).
	FlowRunWalked
	// FlowSkipVisit ends the iteration of the walk before, if any, and begins one at the position
	// (flow.skipVisit).
	FlowSkipVisit
	// FlowSkipHit sets Dst[0] to whether the walk takes the rest from a record of the position, which
	// it then does (flow.skipHit).
	FlowSkipHit
	// FlowSkipValue adds the value Args[0] of the iteration that matched to the walk (flow.skipValue).
	FlowSkipValue
	// FlowSkipEnd ends the walk, recording the rest of it, and drops the values it holds
	// (flow.skipEnd).
	FlowSkipEnd
	// FlowSkipKids ends a walk that builds a value as FlowSkipEnd does and sets Dst[0] to the list of
	// the values of its iterations (flow.skipKids).
	FlowSkipKids
	// FlowScanReach sets Dst[0] to the count of a walk of the scan site of the immediate that began at
	// the int Args[0] and has matched the int Args[1] characters, taking the rest from a record of its
	// start where the site is hot and has one (flow.scanReach).
	FlowScanReach
	// FlowScanEnd ends a walk of the scan site of the immediate that began at the int Args[0], matched
	// the int Args[1] characters and leaves no elements (flow.scanEnd).
	FlowScanEnd
	// FlowScanKids sets Dst[0] to the elements of a walk of the scan site of the immediate that began
	// at the int Args[0], gathered on the stack from the int Args[1], which matched the int Args[2]
	// characters (flow.scanKids).
	FlowScanKids
	// FlowPred sets Dst[0] to whether the predicate whose action expression is the immediate holds in the current
	// frame (flow.pred).
	FlowPred
	// FlowBind binds the variable of the immediate FlowBindOf to the value of its action expression, evaluated in
	// the current frame, and sets Dst[0] to whether the
	// evaluation succeeded (flow.bind).
	FlowBind
	// FlowCut sets Dst[0] to the cut flag of the rule call the body runs in (the register prim.Cut).
	FlowCut
	// FlowSetCut sets the cut flag of the rule call the body runs in to the bool Args[0].
	FlowSetCut
	// FlowKeep sets Dst[0] to the expectations Args[0], kept beyond the scope that recorded them, as
	// those of a failed recovery body are (flow.keep).
	FlowKeep
	// FlowMakeError sets Dst[0] to the syntax error at the int Args[0] with the expectations Args[1]
	// (flow.makeError).
	FlowMakeError
	// FlowAppendError appends the syntax error Args[0] to the recovered errors (flow.appendError).
	FlowAppendError
	// FlowNewErrorNode sets Dst[0] to the error node of the syntax error Args[1] from the int Args[0]
	// to the position, marked if the immediate holds (flow.newErrorNode).
	FlowNewErrorNode
	// FlowRecLen sets Dst[0] to the number of recovered errors (flow.recLen).
	FlowRecLen
	// FlowRestore sets the position to the int Args[0] and drops the recovered errors after the first
	// int Args[1] (flow.restore).
	FlowRestore
	// FlowGuardLit sets Dst[0] to whether the guard of a literal of the immediate FlowLitGuardOf
	// fails: the input at the position does not begin with the literal's first character, compared
	// as the literal compares it (state.Parser.MatchChar), and the nesting limit allows the guard's
	// depth (flow.guardLitFails).
	FlowGuardLit

	// The superinstructions: each does what a sequence of the instructions above does, the sequence
	// that the bytecode lowering selects it for, in one dispatch. Each tests a match and, when it
	// fails, continues at Target.

	// FlowJumpTrue continues at Target when the bool Args[0] is true.
	FlowJumpTrue
	// FlowMatchClass reads the character at the position as FlowPeek does, into Dst[0], Dst[1] and
	// Dst[2]; if there is none or it is not in the class of the immediate FlowClassTestOf, it records
	// the immediate's expectation at the position, as FlowExpect does, and continues at Target.
	FlowMatchClass
	// FlowGuardJump tests the guard of the immediate FlowGuardTestOf as FlowGuard does, for the
	// character Args[0] and the peek's ok Args[1]; if it fails, it records the immediate's expectation
	// at the position and continues at Target.
	FlowGuardJump
	// FlowGuardLitJump tests the guard of a literal of the immediate FlowLitGuardTestOf as
	// FlowGuardLit does; if it fails, it records the immediate's expectation at the position and
	// continues at Target.
	FlowGuardLitJump
	// FlowAssertJump tests the anchor of the immediate FlowAnchorTestOf as FlowAtAnchor does; if the
	// position is not at it, it records the immediate's expectation at the position and continues at
	// Target.
	FlowAssertJump
	// FlowMatchLitJump matches the literal of the immediate FlowLitOf as FlowMatchLit does, with its
	// results in Dst[0] and Dst[1], and continues at Target if it does not match.
	FlowMatchLitJump
	// FlowCallJump calls the rule of the immediate FlowCallOf as FlowCall does, with its results in
	// Dst[0] and Dst[1], and continues at Target if the call fails.
	FlowCallJump

	// The operations of a stream body (Module.Streams).

	// FlowStreamOn sets Dst[0] to whether the call of the rule of the immediate delivers the elements
	// of its #stream repetition: the parse is a stream parse with a callback, the rule is its start
	// rule, and the call is its top call if the rule is recursive (flow.streamOn).
	FlowStreamOn
	// FlowStreamStart begins the stream: the repetition that delivers its elements is about to run, the
	// nodes of the elements are allocated apart from those of the prefix, and each commit gives back the
	// capture frames taken after it (flow.streamStart).
	FlowStreamStart
	// FlowEmitStream delivers the element Args[0], a node or nil for a value-free repetition, to the
	// callback of the stream parse, which has consumed the input up to the position, and commits it
	// (flow.emitStream).
	FlowEmitStream

	// The operations of a repetition whose run a Document parse resumes.

	// FlowResumeOn sets Dst[0] to whether the repetitions resume their runs: the parse is a Document's,
	// outside lookaheads and the evaluation of a skip expression (flow.resumeOn).
	FlowResumeOn
	// FlowResumeStart starts the run of the repetition of the immediate FlowResumeOf at the position,
	// with the record of the run that it takes over, and sets Dst[0] to the run (flow.resumeStart).
	FlowResumeStart
	// FlowResumeMore sets Dst[0] to whether the run Args[0] may take another element: no reused
	// element ended it, and it has fewer than its maximum (flow.resumeMore).
	FlowResumeMore
	// FlowResumeNext reuses the next element of the run Args[0] that its record holds, replaying what
	// evaluating it did, and sets Dst[0] to its value and Dst[1] to true; Dst[1] is false when the
	// repetition evaluates its element instead. A reuse polls the budget controls without charging
	// (flow.resumeNext).
	FlowResumeNext
	// FlowResumeBegin starts evaluating an element of the run Args[0], after the charge of its
	// iteration (flow.resumeBegin).
	FlowResumeBegin
	// FlowResumeEnd ends evaluating the element of the run Args[0] with the success of the bool
	// Args[1] and the value Args[2], and records the element if it matched (flow.resumeEnd).
	FlowResumeEnd
	// FlowResumeFinish records the run Args[0] of a repetition that matched (flow.resumeFinish).
	FlowResumeFinish
	// FlowMergeRenamed merges the expectations Args[1], recorded at the int Args[0], into the
	// enclosing scope, each that is no message renamed to the expectation of the immediate
	// FlowExpectOf (flow.mergeRenamed, for @diagnostic).
	FlowMergeRenamed
	// FlowScanReachAt sets Dst[0] to the count of a walk of the scan site of the immediate that began
	// at the int Args[0] and has matched the int Args[1] characters: when that count is the scan hot
	// span of the parse, as FlowScanReach does, and otherwise to Args[1]. It is the lowering's test
	// `if count == flow.ScanHotSpan { count = flow.scanReach(...) }`, with the span of the parse, which
	// is flow.ScanHotSpan but in tests that lower it.
	FlowScanReachAt
	// FlowScanEndAt ends a walk of the scan site of the immediate that began at the int Args[0],
	// matched the int Args[1] characters and leaves no elements as FlowScanEnd does when that count is at least the
	// scan hot span of the parse, and does nothing otherwise: the lowering's test
	// `if flow.ScanHotSpan-1 < count { flow.scanEnd(...) }`, with the span of the parse.
	FlowScanEndAt
	// FlowReturnOk returns the value Args[0] with success, as FlowReturn does with a true second
	// argument.
	FlowReturnOk
	// FlowReturnFail returns failure with the null value, as FlowReturn does with the null value and
	// false.
	FlowReturnFail
	// FlowScanClass runs a repetition of one character of a class that keeps no value: it tests the
	// character at the position as FlowMatchClass does with the immediate FlowClassTestOf, into
	// Dst[0], Dst[1] and Dst[2], and, if it is in the class, moves past it as FlowAdvance does and
	// repeats; the first character not in the class ends it, after its expectation is recorded. It is
	// the loop that steps (FlowStep) before each test: every pass but the last moves past a character,
	// so the step's check always holds and the repetition ends at the end of the input at the latest.
	FlowScanClass
	// FlowScanClassCount is FlowScanClass that also counts the characters: Dst[3] is the int Args[0]
	// plus one for each character it moved past.
	FlowScanClassCount
	// FlowScanClassAt is FlowScanClassCount for a walk of a scan site that began at the int Args[0],
	// with the count in Args[1] and Dst[3]: after each character, when the count is the scan hot span
	// of the parse, the count becomes that of flow.scanReach of the scan site of the immediate
	// FlowScanClassOf, as FlowScanReachAt sets it.
	FlowScanClassAt
	// FlowMatchClassNode matches one character of a class into a terminal node: it tests the
	// character at the position as FlowMatchClass does with the test of the immediate FlowClassNodeOf,
	// into Dst[0], Dst[1] and Dst[2], continuing at the target if it is not in the class; otherwise
	// Dst[3] is the position, as FlowPos sets it, the position moves past the character as FlowAdvance
	// moves it, and Dst[4] is the terminal node of the text from Dst[3], as FlowText and FlowNewTerminal
	// make it.
	FlowMatchClassNode
	// FlowMatchLitNode matches a literal into a terminal node: Dst[0] is the position, as FlowPos sets
	// it, and the literal of the immediate FlowLitNodeOf is matched into Dst[1] and Dst[2] as
	// FlowMatchLitJump matches it, continuing at the target if it did not match; otherwise Dst[3] is the
	// terminal node from Dst[0] with the string of the immediate, as FlowStr and FlowNewTerminal make it.
	FlowMatchLitNode
	// FlowInserting sets Dst[0] to whether the parse inserts missing tokens (flow.inserting).
	FlowInserting
	// FlowInsertMissing inserts the literal of the #missing site of the immediate FlowInsertionOf at
	// the position, for the activation of its rule that began at the int Args[0], where it did not match
	// with the expectations Args[1], and sets Dst[0] to the syntax error of the insertion and Dst[1] to
	// whether it inserted (flow.insertMissing).
	FlowInsertMissing
	// FlowNewMissingNode sets Dst[0] to the missing node at the int Args[0] of the insertion whose
	// syntax error is Args[1], of the literal of the immediate FlowInsertionOf (flow.newMissingNode).
	FlowNewMissingNode
	// FlowMissingScope enters the @error label whose message is the expectation of the immediate
	// FlowExpectOf around #missing sites, and sets Dst[0] to the label entered before
	// (flow.missingScope).
	FlowMissingScope
	// FlowMissingScopeEnd leaves the label that FlowMissingScope entered, restoring the label Args[0]
	// (flow.missingScopeEnd).
	FlowMissingScopeEnd
	// FlowMissingLen sets Dst[0] to the mark of the path of insertions (flow.missingLen).
	FlowMissingLen
	// FlowResetMissing drops the insertions on the current path after the mark in int Args[0]
	// (flow.resetMissing).
	FlowResetMissing
	// FlowTriviaGuard sets Dst[0] to whether the guard through trivia of the immediate FlowTriviaOf
	// skips its alternative, and then makes the events of its evaluation (flow.triviaSkips): only in
	// a parse that observes and memoizes no call and inserts no missing tokens, where the nesting
	// limit allows the immediate's depth, it reads the run of the class of the trivia from the
	// position and, where no term can begin after it, counts one unit for each call on the way,
	// makes the walk of the run as the scan makes it (with the records and the state of the scan
	// site of the immediate, if it has one), and records the expectation of the class and of each
	// term in order where the run stops. It leaves the position where it was.
	FlowTriviaGuard
	// FlowTriviaGuardJump tests the guard through trivia of the immediate FlowTriviaOf as
	// FlowTriviaGuard does, and continues at the target where it skips.
	FlowTriviaGuardJump
	// FlowTextValue sets Dst[0] to the value of the rule of the immediate that the rule's end makes
	// from a fresh terminal of the input from the int Args[0] to the position: the value of a text
	// capture, whose call evaluated the rule's value-free twin (flow.textValue).
	FlowTextValue
	// FlowMissingActivation sets Dst[0] to the start of the innermost activation of an Operators Rule
	// (flow.missingActivation).
	FlowMissingActivation

	// The operations of the commit points of a reader parse. A frame of a parse is committed when the
	// parse reads a reader in chunks and the frame is that of its top call, or the frame of a committed
	// call made in a committed frame whose guard, if any, held. In a frame that is not committed each of
	// them does nothing but write its destination.

	// FlowCommit marks a commit point: in a committed frame, the position becomes the parse's commit
	// point (flow.commit).
	FlowCommit
	// FlowCommitIf marks a commit point as FlowCommit does when the bool Args[0], the guard that a
	// FlowMinReached wrote, holds (flow.commit with a guard).
	FlowCommitIf
	// FlowMinReached sets Dst[0] to whether the int Args[0], the count of a repetition, has reached
	// the int Args[1], its minimum or the threshold of a scan site's walk (flow.minReached with one
	// pair).
	FlowMinReached
	// FlowMinReachedAnd sets Dst[0] to the bool Args[0] and whether the int Args[1] has reached the
	// int Args[2]: a further pair of flow.minReached.
	FlowMinReachedAnd
	// FlowScanHot sets Dst[0] to the threshold of the walk of the scan site of the immediate that
	// begins: the scan hot span if the frame is committed and the site is hot, and 0 otherwise
	// (flow.scanHot).
	FlowScanHot
	// FlowAnchor sets Dst[0] to the number of anchors of the parse and, in a committed frame, records
	// an anchor at the int Args[0], the start of an expression on a committed path, keeping the
	// offsets of the immediate FlowKeepOf after it (flow.anchor).
	FlowAnchor
	// FlowUnanchor releases, in a committed frame, the anchors recorded since the FlowAnchor that
	// wrote the int Args[0], which an ANCHOR of the same body wrote last on every path
	// (flow.unanchor).
	FlowUnanchor
	// FlowCallIf calls the rule of the immediate FlowCallOf, a committed call, as FlowCall does, with
	// the callee's frame committed only if the bool Args[0], its guard, holds (flow.callRule with a
	// guard).
	FlowCallIf
	// FlowCallJumpIf calls as FlowCallIf does, with its results in Dst[0] and Dst[1], and continues
	// at Target if the call fails.
	FlowCallJumpIf
	// FlowScanClassCommit is FlowScanClassCount of the count in Args[0] for a scan that is a commit
	// site, with the immediate FlowScanCommitOf: after each character, a walk of the scan site Site
	// (if not 0), begun at the int Args[2], reaches as FlowScanClassAt does, and then, in a committed
	// frame, once the count has reached Min, the int Args[3], the threshold of the walk that a
	// FlowScanHot wrote (unread if Site is 0), and the int Args[1], the count at which its chunk
	// ends, the position becomes the commit point of the parse and the next chunk ends Span
	// characters further. It is the lowering's loop of FlowScanClassAt or FlowScanClassCount with, after the
	// test of the scan site, `x = flow.minReached(count, Min, count, threshold, count, next);
	// flow.commit(x); if x { next = count + Span }`, whose x and next are read nowhere else; in a
	// frame that is not committed it is that loop of FlowScanClassAt or FlowScanClassCount.
	FlowScanClassCommit
	// FlowScanClassCommitIf is FlowScanClassCommit that commits only if the bool Args[4] also holds:
	// the guard of the repetitions around the scan, which a FlowMinReached or FlowMinReachedAnd wrote.
	FlowScanClassCommitIf
	// FlowStrict sets Dst[0] to whether the parse is a strict pass, in which every #recover is inert
	// (flow.strict).
	FlowStrict

	// The operations of the checkpoints of a start rule with a #stream repetition, which the strict
	// pass of a parse with recovery enabled records at each commit point and its recovery pass resumes
	// from (spec/runtime/streaming.md#recovery-in-a-stream). They run in a stream body.

	// FlowCheckpointOn sets Dst[0] to whether the call of the rule of the immediate records the
	// checkpoint: it is the top call of the start rule of a strict pass that keeps checkpoints
	// (flow.checkpointOn).
	FlowCheckpointOn
	// FlowResumeTop sets Dst[0] to whether the call of the rule of the immediate resumes from the
	// checkpoint: it is the top call of the start rule of a recovery pass that resumes, before its
	// #stream repetition has taken the state of the commit point (flow.resumeTop).
	FlowResumeTop
	// FlowCheckpointItem records in the checkpoint the value Args[0] of an item before the item on the
	// path to the #stream repetition, and its end, the position (flow.checkpointItem).
	FlowCheckpointItem
	// FlowCheckpointSlot records in the checkpoint the value Args[0] of a capture that the item
	// recorded last made (flow.checkpointSlot).
	FlowCheckpointSlot
	// FlowRestoreItem sets Dst[0] to the value of the next item that the resume replays, and moves the
	// position to its end (flow.restoreItem).
	FlowRestoreItem
	// FlowRestoreSlot sets Dst[0] to the value of the next capture that the resume replays
	// (flow.restoreSlot).
	FlowRestoreSlot
	// FlowCheckpoint records the checkpoint of the commit point at the position, the end of the
	// element Args[2] of the #stream repetition, the int Args[0]-th, which matched the empty string if
	// the bool Args[1] holds; a parse that does not deliver the elements keeps Args[2] if the bool
	// Args[3] holds (flow.checkpoint).
	FlowCheckpoint
	// FlowResumeStream makes the #stream repetition take the state of the commit point of the
	// checkpoint, the position and the variables, pushes the elements before it that the strict pass
	// kept, and sets Dst[0] to their number and Dst[1] to whether the repetition ended there, at the
	// int Args[0] elements (-1 for no bound) or after an empty element (flow.resumeStream).
	FlowResumeStream
)

// FlowImm is the kind of immediate of an operation.
type FlowImm uint8

const (
	// FlowImmNone is no immediate: Imm is nil.
	FlowImmNone FlowImm = iota
	// FlowImmConst is a constant: nil, a bool or an int.
	FlowImmConst
	// FlowImmGuard is a FlowGuardOf.
	FlowImmGuard
	// FlowImmExpect is a FlowExpectOf.
	FlowImmExpect
	// FlowImmCall is a FlowCallOf.
	FlowImmCall
	// FlowImmClass is a class: an int index of Module.Classes.
	FlowImmClass
	// FlowImmAnchor is an anchor: an int from 0 to 3.
	FlowImmAnchor
	// FlowImmLit is a FlowLitOf.
	FlowImmLit
	// FlowImmSilence is a FlowSilenceOf.
	FlowImmSilence
	// FlowImmCount is a count: an int that is not negative.
	FlowImmCount
	// FlowImmStr is a string: an int index of Module.Strings.
	FlowImmStr
	// FlowImmShape is a FlowShapeOf.
	FlowImmShape
	// FlowImmSlot is a capture slot: an int that is not negative, below the number of slots of the
	// largest frame the body may run with (its rule's scope or a scope of its FlowNewFrame).
	FlowImmSlot
	// FlowImmScope is a scope: an int index of Module.Scopes.
	FlowImmScope
	// FlowImmRunSite is a skip-run or run site, numbered as the compiler numbers the sites of the
	// grammar: an int from 1 to the number of instructions of the module's Flow bodies.
	FlowImmRunSite
	// FlowImmRunWalk is a FlowRunWalkOf.
	FlowImmRunWalk
	// FlowImmScanSite is a scan site, numbered as the compiler numbers the sites of the grammar:
	// an int from 1 to the largest scan site that a module of its Flow instructions can name.
	FlowImmScanSite
	// FlowImmAction is an action expression: an int index of Module.Actions.
	FlowImmAction
	// FlowImmBind is a FlowBindOf.
	FlowImmBind
	// FlowImmLitGuard is a FlowLitGuardOf.
	FlowImmLitGuard
	// FlowImmClassTest is a FlowClassTestOf.
	FlowImmClassTest
	// FlowImmGuardTest is a FlowGuardTestOf.
	FlowImmGuardTest
	// FlowImmLitGuardTest is a FlowLitGuardTestOf.
	FlowImmLitGuardTest
	// FlowImmAnchorTest is a FlowAnchorTestOf.
	FlowImmAnchorTest
	// FlowImmRule is a rule: an int index of Module.Rules.
	FlowImmRule
	// FlowImmResume is a FlowResumeOf.
	FlowImmResume
	// FlowImmScanClass is a FlowScanClassOf.
	FlowImmScanClass
	// FlowImmLitNode is a FlowLitNodeOf.
	FlowImmLitNode
	// FlowImmInsertion is a FlowInsertionOf.
	FlowImmInsertion
	// FlowImmTrivia is a FlowTriviaOf.
	FlowImmTrivia
	// FlowImmKeep is a FlowKeepOf.
	FlowImmKeep
	// FlowImmScanCommit is a FlowScanCommitOf.
	FlowImmScanCommit
	// FlowImmOwn is a bool: whether the node that the operation makes is the value of its rule or operand
	// line, which the end of the rule or line names. Such a node is marked, and no other node is.
	FlowImmOwn
	// FlowImmClassNode is a FlowClassNodeOf.
	FlowImmClassNode
)

// FlowShape is what the instructions of an operation hold: the number of destination and argument
// registers, whether the instruction has a jump target, its kind of immediate, and the types of its
// registers.
type FlowShape struct {
	Name      string
	Dst, Args int
	Target    bool
	Imm       FlowImm
	// DstTypes and ArgTypes are the types of the destination and argument registers, one for each
	// (FlowType). Poly marks an operation whose register types depend on its immediate (CONST) or on
	// what its arguments hold (MOVE, EQ, NE, LT and LE), as Flow.Types decides them; DstTypes is set
	// for those whose destination is a bool.
	DstTypes, ArgTypes []FlowType
	Poly               bool
}

// FlowShapes holds the shape of each operation, by FlowOp. A module file writes an instruction's
// registers, target and immediate as its shape says, and loading a module checks each instruction
// against it.
var FlowShapes = [...]FlowShape{
	FlowConst:             {Name: "CONST", Dst: 1, Imm: FlowImmConst, Poly: true},
	FlowMove:              {Name: "MOVE", Dst: 1, Args: 1, Poly: true},
	FlowNot:               {Name: "NOT", Dst: 1, Args: 1, DstTypes: []FlowType{tb}, ArgTypes: []FlowType{tb}},
	FlowPos:               {Name: "POS", Dst: 1, DstTypes: []FlowType{ti}},
	FlowSetPos:            {Name: "SETPOS", Args: 1, ArgTypes: []FlowType{ti}},
	FlowJump:              {Name: "JUMP", Target: true},
	FlowJumpFalse:         {Name: "JUMPFALSE", Args: 1, Target: true, ArgTypes: []FlowType{tb}},
	FlowReturn:            {Name: "RETURN", Args: 2, ArgTypes: []FlowType{tn, tb}},
	FlowMark:              {Name: "MARK", Dst: 1, DstTypes: []FlowType{tm}},
	FlowReset:             {Name: "RESET", Args: 1, ArgTypes: []FlowType{tm}},
	FlowPeek:              {Name: "PEEK", Dst: 3, DstTypes: []FlowType{tr, ti, tb}},
	FlowGuard:             {Name: "GUARD", Dst: 1, Args: 2, Imm: FlowImmGuard, DstTypes: []FlowType{tb}, ArgTypes: []FlowType{tr, tb}},
	FlowExpect:            {Name: "EXPECT", Args: 1, Imm: FlowImmExpect, ArgTypes: []FlowType{ti}},
	FlowUnfresh:           {Name: "UNFRESH", Args: 1, ArgTypes: []FlowType{tn}},
	FlowCall:              {Name: "CALL", Dst: 2, Imm: FlowImmCall, DstTypes: []FlowType{tn, tb}},
	FlowAdd:               {Name: "ADD", Dst: 1, Args: 2, DstTypes: []FlowType{ti}, ArgTypes: []FlowType{ti, ti}},
	FlowSub:               {Name: "SUB", Dst: 1, Args: 2, DstTypes: []FlowType{ti}, ArgTypes: []FlowType{ti, ti}},
	FlowEq:                {Name: "EQ", Dst: 1, Args: 2, Poly: true, DstTypes: []FlowType{tb}},
	FlowNe:                {Name: "NE", Dst: 1, Args: 2, Poly: true, DstTypes: []FlowType{tb}},
	FlowLt:                {Name: "LT", Dst: 1, Args: 2, Poly: true, DstTypes: []FlowType{tb}},
	FlowLe:                {Name: "LE", Dst: 1, Args: 2, Poly: true, DstTypes: []FlowType{tb}},
	FlowStep:              {Name: "STEP", Dst: 1, Args: 1, DstTypes: []FlowType{ti}, ArgTypes: []FlowType{ti}},
	FlowSilent:            {Name: "SILENT", Imm: FlowImmSilence},
	FlowAdvance:           {Name: "ADVANCE", Args: 1, ArgTypes: []FlowType{ti}},
	FlowInClass:           {Name: "INCLASS", Dst: 1, Args: 1, Imm: FlowImmClass, DstTypes: []FlowType{tb}, ArgTypes: []FlowType{tr}},
	FlowAtAnchor:          {Name: "ATANCHOR", Dst: 1, Imm: FlowImmAnchor, DstTypes: []FlowType{tb}},
	FlowMatchLit:          {Name: "MATCHLIT", Dst: 2, Imm: FlowImmLit, DstTypes: []FlowType{tz, tb}},
	FlowIsolate:           {Name: "ISOLATE", Dst: 1, DstTypes: []FlowType{tx}},
	FlowUnisolate:         {Name: "UNISOLATE", Dst: 2, Args: 1, DstTypes: []FlowType{ti, te}, ArgTypes: []FlowType{tx}},
	FlowMergeExpected:     {Name: "MERGEEXPECTED", Args: 2, ArgTypes: []FlowType{ti, te}},
	FlowNewTerminal:       {Name: "NEWTERMINAL", Dst: 1, Args: 2, Imm: FlowImmOwn, DstTypes: []FlowType{tn}, ArgTypes: []FlowType{ti, tt}},
	FlowNewSeq:            {Name: "NEWSEQ", Dst: 1, Args: 2, Imm: FlowImmOwn, DstTypes: []FlowType{tn}, ArgTypes: []FlowType{ti, tv}},
	FlowNewList:           {Name: "NEWLIST", Dst: 1, Args: 2, Imm: FlowImmOwn, DstTypes: []FlowType{tn}, ArgTypes: []FlowType{ti, tv}},
	FlowNewVals:           {Name: "NEWVALS", Dst: 1, Imm: FlowImmCount, DstTypes: []FlowType{tv}},
	FlowAppend:            {Name: "APPEND", Dst: 1, Args: 2, DstTypes: []FlowType{tv}, ArgTypes: []FlowType{tv, tn}},
	FlowSpread:            {Name: "SPREAD", Dst: 1, Args: 2, DstTypes: []FlowType{tv}, ArgTypes: []FlowType{tv, tn}},
	FlowText:              {Name: "TEXT", Dst: 1, Args: 1, DstTypes: []FlowType{tt}, ArgTypes: []FlowType{ti}},
	FlowLiteralText:       {Name: "LITERALTEXT", Dst: 1, Args: 1, Imm: FlowImmStr, DstTypes: []FlowType{tt}, ArgTypes: []FlowType{ti}},
	FlowStr:               {Name: "STR", Dst: 1, Imm: FlowImmStr, DstTypes: []FlowType{tt}},
	FlowKidsLen:           {Name: "KIDSLEN", Dst: 1, DstTypes: []FlowType{ti}},
	FlowKids:              {Name: "KIDS", Dst: 1, Args: 1, DstTypes: []FlowType{tv}, ArgTypes: []FlowType{ti}},
	FlowDropKids:          {Name: "DROPKIDS", Args: 1, ArgTypes: []FlowType{ti}},
	FlowPushKid:           {Name: "PUSHKID", Args: 1, ArgTypes: []FlowType{tn}},
	FlowShapeSingle:       {Name: "SHAPESINGLE", Dst: 2, Args: 2, Imm: FlowImmShape, DstTypes: []FlowType{tn, tb}, ArgTypes: []FlowType{tn, ti}},
	FlowScopeValue:        {Name: "SCOPEVALUE", Dst: 1, Args: 2, Imm: FlowImmShape, DstTypes: []FlowType{tn}, ArgTypes: []FlowType{tn, ti}},
	FlowSetCapture:        {Name: "SETCAPTURE", Args: 1, Imm: FlowImmSlot, ArgTypes: []FlowType{tn}},
	FlowMarkPos:           {Name: "MARKPOS", Dst: 1, Args: 1, DstTypes: []FlowType{ti}, ArgTypes: []FlowType{tm}},
	FlowFrame:             {Name: "FRAME", Dst: 1, DstTypes: []FlowType{tf}},
	FlowNewFrame:          {Name: "NEWFRAME", Dst: 1, Imm: FlowImmScope, DstTypes: []FlowType{tf}},
	FlowSetFrame:          {Name: "SETFRAME", Args: 1, ArgTypes: []FlowType{tf}},
	FlowClearVals:         {Name: "CLEARVALS", Args: 1, ArgTypes: []FlowType{tf}},
	FlowFrameVal:          {Name: "FRAMEVAL", Dst: 1, Args: 1, Imm: FlowImmSlot, DstTypes: []FlowType{tn}, ArgTypes: []FlowType{tf}},
	FlowAttachFrame:       {Name: "ATTACHFRAME", Dst: 1, Args: 3, Imm: FlowImmScope, DstTypes: []FlowType{tn}, ArgTypes: []FlowType{tn, ti, tf}},
	FlowShapeCapture:      {Name: "SHAPECAPTURE", Dst: 1, Args: 2, Imm: FlowImmShape, DstTypes: []FlowType{tn}, ArgTypes: []FlowType{tn, ti}},
	FlowRunHot:            {Name: "RUNHOT", Dst: 1, Imm: FlowImmRunSite, DstTypes: []FlowType{tb}},
	FlowRunBegin:          {Name: "RUNBEGIN", Imm: FlowImmRunWalk},
	FlowRunWalked:         {Name: "RUNWALKED", Args: 1, Imm: FlowImmRunSite, ArgTypes: []FlowType{ti}},
	FlowSkipVisit:         {Name: "SKIPVISIT"},
	FlowSkipHit:           {Name: "SKIPHIT", Dst: 1, DstTypes: []FlowType{tb}},
	FlowSkipValue:         {Name: "SKIPVALUE", Args: 1, ArgTypes: []FlowType{tn}},
	FlowSkipEnd:           {Name: "SKIPEND"},
	FlowSkipKids:          {Name: "SKIPKIDS", Dst: 1, DstTypes: []FlowType{tv}},
	FlowScanReach:         {Name: "SCANREACH", Dst: 1, Args: 2, Imm: FlowImmScanSite, DstTypes: []FlowType{ti}, ArgTypes: []FlowType{ti, ti}},
	FlowScanEnd:           {Name: "SCANEND", Args: 2, Imm: FlowImmScanSite, ArgTypes: []FlowType{ti, ti}},
	FlowScanKids:          {Name: "SCANKIDS", Dst: 1, Args: 3, Imm: FlowImmScanSite, DstTypes: []FlowType{tv}, ArgTypes: []FlowType{ti, ti, ti}},
	FlowPred:              {Name: "PRED", Dst: 1, Imm: FlowImmAction, DstTypes: []FlowType{tb}},
	FlowBind:              {Name: "BIND", Dst: 1, Imm: FlowImmBind, DstTypes: []FlowType{tb}},
	FlowCut:               {Name: "CUT", Dst: 1, DstTypes: []FlowType{tb}},
	FlowSetCut:            {Name: "SETCUT", Args: 1, ArgTypes: []FlowType{tb}},
	FlowKeep:              {Name: "KEEP", Dst: 1, Args: 1, DstTypes: []FlowType{te}, ArgTypes: []FlowType{te}},
	FlowMakeError:         {Name: "MAKEERROR", Dst: 1, Args: 2, DstTypes: []FlowType{ty}, ArgTypes: []FlowType{ti, te}},
	FlowAppendError:       {Name: "APPENDERROR", Args: 1, ArgTypes: []FlowType{ty}},
	FlowNewErrorNode:      {Name: "NEWERRORNODE", Dst: 1, Args: 2, Imm: FlowImmOwn, DstTypes: []FlowType{tn}, ArgTypes: []FlowType{ti, ty}},
	FlowRecLen:            {Name: "RECLEN", Dst: 1, DstTypes: []FlowType{ti}},
	FlowRestore:           {Name: "RESTORE", Args: 2, ArgTypes: []FlowType{ti, ti}},
	FlowGuardLit:          {Name: "GUARDLIT", Dst: 1, Imm: FlowImmLitGuard, DstTypes: []FlowType{tb}},
	FlowJumpTrue:          {Name: "JUMPTRUE", Args: 1, Target: true, ArgTypes: []FlowType{tb}},
	FlowMatchClass:        {Name: "MATCHCLASS", Dst: 3, Target: true, Imm: FlowImmClassTest, DstTypes: []FlowType{tr, ti, tb}},
	FlowGuardJump:         {Name: "GUARDJUMP", Args: 2, Target: true, Imm: FlowImmGuardTest, ArgTypes: []FlowType{tr, tb}},
	FlowGuardLitJump:      {Name: "GUARDLITJUMP", Target: true, Imm: FlowImmLitGuardTest},
	FlowAssertJump:        {Name: "ASSERTJUMP", Target: true, Imm: FlowImmAnchorTest},
	FlowMatchLitJump:      {Name: "MATCHLITJUMP", Dst: 2, Target: true, Imm: FlowImmLit, DstTypes: []FlowType{tz, tb}},
	FlowCallJump:          {Name: "CALLJUMP", Dst: 2, Target: true, Imm: FlowImmCall, DstTypes: []FlowType{tn, tb}},
	FlowStreamOn:          {Name: "STREAMON", Dst: 1, Imm: FlowImmRule, DstTypes: []FlowType{tb}},
	FlowStreamStart:       {Name: "STREAMSTART"},
	FlowEmitStream:        {Name: "EMITSTREAM", Args: 1, ArgTypes: []FlowType{tn}},
	FlowResumeOn:          {Name: "RESUMEON", Dst: 1, DstTypes: []FlowType{tb}},
	FlowResumeStart:       {Name: "RESUMESTART", Dst: 1, Imm: FlowImmResume, DstTypes: []FlowType{tu}},
	FlowResumeMore:        {Name: "RESUMEMORE", Dst: 1, Args: 1, DstTypes: []FlowType{tb}, ArgTypes: []FlowType{tu}},
	FlowResumeNext:        {Name: "RESUMENEXT", Dst: 2, Args: 1, DstTypes: []FlowType{tn, tb}, ArgTypes: []FlowType{tu}},
	FlowResumeBegin:       {Name: "RESUMEBEGIN", Args: 1, ArgTypes: []FlowType{tu}},
	FlowResumeEnd:         {Name: "RESUMEEND", Args: 3, ArgTypes: []FlowType{tu, tb, tn}},
	FlowResumeFinish:      {Name: "RESUMEFINISH", Args: 1, ArgTypes: []FlowType{tu}},
	FlowMergeRenamed:      {Name: "MERGERENAMED", Args: 2, Imm: FlowImmExpect, ArgTypes: []FlowType{ti, te}},
	FlowScanReachAt:       {Name: "SCANREACHAT", Dst: 1, Args: 2, Imm: FlowImmScanSite, DstTypes: []FlowType{ti}, ArgTypes: []FlowType{ti, ti}},
	FlowScanEndAt:         {Name: "SCANENDAT", Args: 2, Imm: FlowImmScanSite, ArgTypes: []FlowType{ti, ti}},
	FlowReturnOk:          {Name: "RETURNOK", Args: 1, ArgTypes: []FlowType{tn}},
	FlowReturnFail:        {Name: "RETURNFAIL"},
	FlowScanClass:         {Name: "SCANCLASS", Dst: 3, Imm: FlowImmClassTest, DstTypes: []FlowType{tr, ti, tb}},
	FlowScanClassCount:    {Name: "SCANCLASSCOUNT", Dst: 4, Args: 1, Imm: FlowImmClassTest, DstTypes: []FlowType{tr, ti, tb, ti}, ArgTypes: []FlowType{ti}},
	FlowScanClassAt:       {Name: "SCANCLASSAT", Dst: 4, Args: 2, Imm: FlowImmScanClass, DstTypes: []FlowType{tr, ti, tb, ti}, ArgTypes: []FlowType{ti, ti}},
	FlowMatchClassNode:    {Name: "MATCHCLASSNODE", Dst: 5, Target: true, Imm: FlowImmClassNode, DstTypes: []FlowType{tr, ti, tb, ti, tn}},
	FlowMatchLitNode:      {Name: "MATCHLITNODE", Dst: 4, Target: true, Imm: FlowImmLitNode, DstTypes: []FlowType{ti, tz, tb, tn}},
	FlowInserting:         {Name: "INSERTING", Dst: 1, DstTypes: []FlowType{tb}},
	FlowInsertMissing:     {Name: "INSERTMISSING", Dst: 2, Args: 2, Imm: FlowImmInsertion, DstTypes: []FlowType{ty, tb}, ArgTypes: []FlowType{ti, te}},
	FlowNewMissingNode:    {Name: "NEWMISSINGNODE", Dst: 1, Args: 2, Imm: FlowImmInsertion, DstTypes: []FlowType{tn}, ArgTypes: []FlowType{ti, ty}},
	FlowMissingScope:      {Name: "MISSINGSCOPE", Dst: 1, Imm: FlowImmExpect, DstTypes: []FlowType{ti}},
	FlowMissingScopeEnd:   {Name: "MISSINGSCOPEEND", Args: 1, ArgTypes: []FlowType{ti}},
	FlowMissingLen:        {Name: "MISSINGLEN", Dst: 1, DstTypes: []FlowType{ti}},
	FlowResetMissing:      {Name: "RESETMISSING", Args: 1, ArgTypes: []FlowType{ti}},
	FlowTriviaGuard:       {Name: "TRIVIAGUARD", Dst: 1, Imm: FlowImmTrivia, DstTypes: []FlowType{tb}},
	FlowTriviaGuardJump:   {Name: "TRIVIAGUARDJUMP", Target: true, Imm: FlowImmTrivia},
	FlowTextValue:         {Name: "TEXTVALUE", Dst: 1, Args: 1, Imm: FlowImmRule, DstTypes: []FlowType{tn}, ArgTypes: []FlowType{ti}},
	FlowMissingActivation: {Name: "MISSINGACTIVATION", Dst: 1, DstTypes: []FlowType{ti}},
	FlowCommit:            {Name: "COMMIT"},
	FlowCommitIf:          {Name: "COMMITIF", Args: 1, ArgTypes: []FlowType{tb}},
	FlowMinReached:        {Name: "MINREACHED", Dst: 1, Args: 2, DstTypes: []FlowType{tb}, ArgTypes: []FlowType{ti, ti}},
	FlowMinReachedAnd:     {Name: "MINREACHEDAND", Dst: 1, Args: 3, DstTypes: []FlowType{tb}, ArgTypes: []FlowType{tb, ti, ti}},
	FlowScanHot:           {Name: "SCANHOT", Dst: 1, Imm: FlowImmScanSite, DstTypes: []FlowType{ti}},
	FlowAnchor:            {Name: "ANCHOR", Dst: 1, Args: 1, Imm: FlowImmKeep, DstTypes: []FlowType{ti}, ArgTypes: []FlowType{ti}},
	FlowUnanchor:          {Name: "UNANCHOR", Args: 1, ArgTypes: []FlowType{ti}},
	FlowCallIf:            {Name: "CALLIF", Dst: 2, Args: 1, Imm: FlowImmCall, DstTypes: []FlowType{tn, tb}, ArgTypes: []FlowType{tb}},
	FlowCallJumpIf:        {Name: "CALLJUMPIF", Dst: 2, Args: 1, Target: true, Imm: FlowImmCall, DstTypes: []FlowType{tn, tb}, ArgTypes: []FlowType{tb}},
	FlowScanClassCommit:   {Name: "SCANCLASSCOMMIT", Dst: 4, Args: 4, Imm: FlowImmScanCommit, DstTypes: []FlowType{tr, ti, tb, ti}, ArgTypes: []FlowType{ti, ti, ti, ti}},
	FlowScanClassCommitIf: {Name: "SCANCLASSCOMMITIF", Dst: 4, Args: 5, Imm: FlowImmScanCommit, DstTypes: []FlowType{tr, ti, tb, ti}, ArgTypes: []FlowType{ti, ti, ti, ti, tb}},
	FlowStrict:            {Name: "STRICT", Dst: 1, DstTypes: []FlowType{tb}},
	FlowCheckpointOn:      {Name: "CHECKPOINTON", Dst: 1, Imm: FlowImmRule, DstTypes: []FlowType{tb}},
	FlowResumeTop:         {Name: "RESUMETOP", Dst: 1, Imm: FlowImmRule, DstTypes: []FlowType{tb}},
	FlowCheckpointItem:    {Name: "CHECKPOINTITEM", Args: 1, ArgTypes: []FlowType{tn}},
	FlowCheckpointSlot:    {Name: "CHECKPOINTSLOT", Args: 1, ArgTypes: []FlowType{tn}},
	FlowRestoreItem:       {Name: "RESTOREITEM", Dst: 1, DstTypes: []FlowType{tn}},
	FlowRestoreSlot:       {Name: "RESTORESLOT", Dst: 1, DstTypes: []FlowType{tn}},
	FlowCheckpoint:        {Name: "CHECKPOINT", Args: 4, ArgTypes: []FlowType{ti, tb, tn, tb}},
	FlowResumeStream:      {Name: "RESUMESTREAM", Dst: 2, Args: 1, DstTypes: []FlowType{ti, tb}, ArgTypes: []FlowType{ti}},
}

// Shape returns the shape of o; ok is false for an operation that does not exist.
func (o FlowOp) Shape() (s FlowShape, ok bool) {
	if int(o) >= len(FlowShapes) {
		return FlowShape{}, false
	}
	return FlowShapes[o], true
}

// TargetWrites returns the number of destinations, the first ones, that an instruction of o
// writes before it continues at its target, for an operation that has a target: MATCHCLASSNODE
// and MATCHLITNODE write their last destinations only when they match and continue at the next
// instruction; every other operation writes all its destinations on both edges.
func (o FlowOp) TargetWrites() int {
	switch o {
	case FlowMatchClassNode, FlowMatchLitNode:
		return 3
	}
	s, _ := o.Shape()
	return s.Dst
}

// Ends reports whether an instruction of o never continues at the next instruction: a JUMP or a
// return.
func (o FlowOp) Ends() bool {
	switch o {
	case FlowJump, FlowReturn, FlowReturnOk, FlowReturnFail:
		return true
	}
	return false
}

// Calls reports an operation that calls a rule: FlowCall, FlowCallJump, FlowCallIf and
// FlowCallJumpIf, whose immediate is a FlowCallOf.
func (o FlowOp) Calls() bool {
	switch o {
	case FlowCall, FlowCallJump, FlowCallIf, FlowCallJumpIf:
		return true
	}
	return false
}

func (o FlowOp) String() string {
	if s, ok := o.Shape(); ok {
		return s.Name
	}
	return fmt.Sprintf("FLOWOP%d", uint8(o))
}

// FlowInstr is an instruction of a Flow body. Dst, Args and Target are used as the operation
// documents and its shape (FlowShapes) counts; a destination of -1 discards the value. Imm is its
// immediate.
type FlowInstr struct {
	Op     FlowOp
	Dst    []int
	Args   []int
	Target int
	Imm    any
}

// FlowGuardOf is the immediate of FlowGuard: the class Class (an index of Module.Classes) and the
// depth the guard adds to the parser's depth.
type FlowGuardOf struct {
	Class int
	Depth int
}

// FlowLitGuardOf is the immediate of FlowGuardLit: the first character of the literal (Rune, folded
// for a case-insensitive literal, Fold) and the depth the guard adds to the parser's depth.
type FlowLitGuardOf struct {
	Rune  rune
	Fold  bool
	Depth int
}

// FlowExpectOf is the immediate of FlowExpect: the expectation's ID in the parser's table (below
// FixedExps one of the fixed expectations, otherwise FixedExps plus an index of Module.Strings), and
// whether it is the message of a failed @error.
type FlowExpectOf struct {
	Exp     int
	Message bool
}

// FlowLitOf is the immediate of FlowMatchLit and FlowMatchLitJump: the literal (an index of Module.Strings; for a
// case-insensitive literal, Fold, its text with each ASCII letter lowercased) and the expectation it
// records on failure, as FlowExpectOf.Exp counts it.
type FlowLitOf struct {
	Str  int
	Exp  int
	Fold bool
}

// FlowClassNodeOf is the immediate of FlowMatchClassNode: the test of the character, as FlowMatchClass
// takes it, and whether the node is marked, as FlowNewTerminal takes it.
type FlowClassNodeOf struct {
	Test FlowClassTestOf
	Own  bool
}

// FlowLitNodeOf is the immediate of FlowMatchLitNode: the literal, as FlowMatchLitJump takes it, the
// text of the node, an index of Module.Strings, as FlowStr takes it, and whether the node is marked, as
// FlowNewTerminal takes it.
type FlowLitNodeOf struct {
	Lit  FlowLitOf
	Text int
	Own  bool
}

// FlowInsertionOf is the immediate of FlowInsertMissing and FlowNewMissingNode: the #missing site,
// numbered from 1 as the compiler numbers the sites of the grammar, and the text that its literal
// inserts, an index of Module.Strings. Own reports that the node is marked, as FlowNewTerminal takes it.
type FlowInsertionOf struct {
	Site int
	Text int
	Own  bool
}

// FlowSilenceOf is the immediate of FlowSilent: Delta 1 enters a lookahead and -1 leaves it, whose
// expression matched if Ok. Site is the lookahead's site in the parser's observation of lookaheads,
// or -1 for a lookahead that is no observation.
type FlowSilenceOf struct {
	Delta int
	Site  int
	Ok    bool
}

// FlowShapeOf is the immediate of FlowShapeSingle, FlowShapeCapture and FlowScopeValue, the shape of an expression's
// value: Elems if the value is the tuple node of its elements, Shared if that node is shared through
// a splice rule's memo entry, K the number of valued elements, Mode how the value where it takes one
// element is made (0 no value, 1 the element itself, 2 the tuple node of the elements), and Tuple if
// the value of a scope with this body is the tuple node. Own reports that a node made here is marked, as
// FlowNewTerminal takes it.
type FlowShapeOf struct {
	Elems, Shared, Tuple bool
	K, Mode              int
	Own                  bool
}

// FlowRunWalkOf is the immediate of FlowRunBegin: the run site, whether the iterations of the walk
// have values (FlowSkipValue), which FlowSkipKids gathers in a list, and whether its records are
// keyed by the values of the variables of the site's run key (Module.RunKeys) besides the position.
type FlowRunWalkOf struct {
	Site          int
	Build, KeyEnv bool
}

// FlowResumeOf is the immediate of FlowResumeStart: the repetition, numbered from 1 among those of
// the grammar that a Document parse resumes, the least and the most elements of the repetition (Max
// -1 for no bound), whether the values of its elements hold no position, so that a run may reuse
// old elements that an edit moved, and whether an element may read the current result of a growth of
// left recursion that is open where it starts, so that a run is recorded only if no call in it read
// the result of a growth.
type FlowResumeOf struct {
	Site, Min, Max    int
	Shiftable, Seeded bool
}

// FlowBindOf is the immediate of FlowBind: the variable, an index of Module.Vars, and its action expression, an
// index of Module.Actions.
type FlowBindOf struct {
	Var, Action int
}

// FlowClassTestOf is the immediate of FlowMatchClass: the class, an index of Module.Classes, and the
// expectation recorded when the character is not in it.
type FlowClassTestOf struct {
	Class  int
	Expect FlowExpectOf
}

// FlowScanClassOf is the immediate of FlowScanClassAt: the test of each character, as FlowMatchClass
// takes it, and the scan site of the walk.
type FlowScanClassOf struct {
	Test FlowClassTestOf
	Site int
}

// FlowScanCommitOf is the immediate of FlowScanClassCommit and FlowScanClassCommitIf: the test of
// each character, as FlowMatchClass takes it, the scan site of the walk or 0 for a scan that is no
// scan site, the minimum of the scan and the most characters between two commit points once the scan
// commits (flow.ScanCommitSpan).
type FlowScanCommitOf struct {
	Test      FlowClassTestOf
	Site, Min int
	Span      int
}

// FlowGuardTestOf is the immediate of FlowGuardJump: the guard and the expectation recorded when it
// fails.
type FlowGuardTestOf struct {
	Guard  FlowGuardOf
	Expect FlowExpectOf
}

// FlowLitGuardTestOf is the immediate of FlowGuardLitJump: the guard of a literal and the
// expectation recorded when it fails.
type FlowLitGuardTestOf struct {
	Guard  FlowLitGuardOf
	Expect FlowExpectOf
}

// FlowTriviaOf is the immediate of FlowTriviaGuard and FlowTriviaGuardJump, the guard through trivia
// of an alternative: Calls is the number of calls on the way to the trivia, at least one, and Depth
// the number of those of recursive rules, which the nesting limit must allow; Scan is the class of
// the run of the trivia and the expectation recorded where the run stops, as FlowMatchClass takes
// them; Site is the scan site whose walk the skip makes, as FlowScanReachAt and FlowScanEndAt make
// it, or 0 if the run is not one; Terms are the first characters of the terminal after the run, at
// least one, in order.
type FlowTriviaOf struct {
	Calls, Depth int
	Scan         FlowClassTestOf
	Site         int
	Terms        []FlowTriviaTerm
}

// FlowTriviaTerm is a term of a FlowTriviaOf: the first character of a literal (Lit: Rune, folded
// as FlowLitGuardOf folds it) or a class (Class, an index of Module.Classes), and the expectation
// recorded for it where the skip records them.
type FlowTriviaTerm struct {
	Lit    bool
	Rune   rune
	Fold   bool
	Class  int
	Expect FlowExpectOf
}

// FlowKeepOf is the immediate of FlowAnchor: the offsets after the anchor that the later alternatives
// of a choice read before they fail, in bytes and in UTF-16 units, which the anchor keeps with its
// start; 0 for an anchor that is no choice's.
type FlowKeepOf struct {
	UTF8, UTF16 int
}

// FlowAnchorTestOf is the immediate of FlowAssertJump: the anchor, as the immediate of FlowAtAnchor,
// and the expectation recorded when the position is not at it.
type FlowAnchorTestOf struct {
	Anchor int
	Expect FlowExpectOf
}

// FlowCallOf is the immediate of FlowCall, FlowCallJump, FlowCallIf and FlowCallJumpIf: the rule's
// index and the binding level it is called at, and whether the call is the left call of a leader at
// the start of the body of one of its step rules (RuleInfo.Step), which a parse may answer from the
// growth of the leader in progress at the position without looking it up, with the events of the
// call protocol.
type FlowCallOf struct {
	Rule, Level int
	Left        bool
	// Commit marks a committed call: the callee's frame is committed when the caller's is and the
	// guard of a FlowCallIf or FlowCallJumpIf, if any, holds.
	Commit bool
}

// FixedExps is the number of fixed expectations at the start of the parser's expectation table (any
// character and the four anchors), which the expectation IDs of FlowExpectOf count before the
// strings of the module.
const FixedExps = 5
