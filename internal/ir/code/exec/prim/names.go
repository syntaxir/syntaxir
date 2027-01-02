package prim

import (
	"maps"
	"reflect"
	"slices"
)

// Component is the state component of the primitives: the state of the runtime that each target
// implements.
const Component = "runtime"

// Names of the primitives. Each stands for the Flow operation of the same name (flow.<name> becomes
// runtime.<name>), whose signature, contract, cost, laws and immediate it has (design record 073).
const (
	OpStep              = "runtime.step"
	OpSilent            = "runtime.silent"
	OpPeek              = "runtime.peek"
	OpAdvance           = "runtime.advance"
	OpAdvanceLit        = "runtime.advanceLit"
	OpExpect            = "runtime.expect"
	OpSkippedCalls      = "runtime.skippedCalls"
	OpSkipUnits         = "runtime.skipUnits"
	OpInDocument        = "runtime.inDocument"
	OpUntrackedInPlace  = "runtime.untrackedInPlace"
	OpObserveSkip       = "runtime.observeSkip"
	OpRestore           = "runtime.restore"
	OpMergeExpected     = "runtime.mergeExpected"
	OpMergeRenamed      = "runtime.mergeRenamed"
	OpPushKid           = "runtime.pushKid"
	OpDropKids          = "runtime.dropKids"
	OpStreamStart       = "runtime.streamStart"
	OpSkipBegin         = "runtime.skipBegin"
	OpSkipVisit         = "runtime.skipVisit"
	OpSkipEnd           = "runtime.skipEnd"
	OpRunBegin          = "runtime.runBegin"
	OpRunWalked         = "runtime.runWalked"
	OpSkipValue         = "runtime.skipValue"
	OpScanEnd           = "runtime.scanEnd"
	OpReach             = "runtime.reach"
	OpEmitStream        = "runtime.emitStream"
	OpAppend            = "runtime.append"
	OpSetWhere          = "runtime.setWhere"
	OpDropCreated       = "runtime.dropCreated"
	OpUnfresh           = "runtime.unfresh"
	OpReset             = "runtime.reset"
	OpSetCapture        = "runtime.setCapture"
	OpClearVals         = "runtime.clearVals"
	OpDropTrail         = "runtime.dropTrail"
	OpFreeFrame         = "runtime.freeFrame"
	OpAppendError       = "runtime.appendError"
	OpDeclareNames      = "runtime.declareNames"
	OpEnv               = "runtime.env"
	OpSetEnv            = "runtime.setEnv"
	OpFrame             = "runtime.frame"
	OpSetFrame          = "runtime.setFrame"
	OpRecLen            = "runtime.recLen"
	OpKidsLen           = "runtime.kidsLen"
	OpStreamOn          = "runtime.streamOn"
	OpSkipHit           = "runtime.skipHit"
	OpRunHot            = "runtime.runHot"
	OpSkipKids          = "runtime.skipKids"
	OpScanReach         = "runtime.scanReach"
	OpScanKids          = "runtime.scanKids"
	OpCommit            = "runtime.commit"
	OpMinReached        = "runtime.minReached"
	OpScanHot           = "runtime.scanHot"
	OpAnchor            = "runtime.anchor"
	OpUnanchor          = "runtime.unanchor"
	OpResumeOn          = "runtime.resumeOn"
	OpResumeStart       = "runtime.resumeStart"
	OpResumeMore        = "runtime.resumeMore"
	OpResumeTake        = "runtime.resumeTake"
	OpResumeList        = "runtime.resumeList"
	OpResumeBegin       = "runtime.resumeBegin"
	OpResumeEnd         = "runtime.resumeEnd"
	OpResumeFinish      = "runtime.resumeFinish"
	OpHasLit            = "runtime.hasLit"
	OpMatchLit          = "runtime.matchLit"
	OpMatchClass        = "runtime.matchClass"
	OpInClass           = "runtime.inClass"
	OpGuardFails        = "runtime.guardFails"
	OpGuardLitFails     = "runtime.guardLitFails"
	OpTriviaSkips       = "runtime.triviaSkips"
	OpAtAnchor          = "runtime.atAnchor"
	OpAtEnd             = "runtime.atEnd"
	OpSkipTerminal      = "runtime.skipTerminal"
	OpSkipClasses       = "runtime.skipClasses"
	OpCallRule          = "runtime.callRule"
	OpCallOutline       = "runtime.callOutline"
	OpIsolate           = "runtime.isolate"
	OpUnisolate         = "runtime.unisolate"
	OpText              = "runtime.text"
	OpTextOf            = "runtime.textOf"
	OpLiteralText       = "runtime.literalText"
	OpStr               = "runtime.str"
	OpNewMatch          = "runtime.newMatch"
	OpNewNode           = "runtime.newNode"
	OpNewTerminalNode   = "runtime.newTerminalNode"
	OpTextValue         = "runtime.textValue"
	OpNewBranchNode     = "runtime.newBranchNode"
	OpNewVals           = "runtime.newVals"
	OpKids              = "runtime.kids"
	OpShapeSingle       = "runtime.shapeSingle"
	OpShapeCapture      = "runtime.shapeCapture"
	OpScopeValue        = "runtime.scopeValue"
	OpAttachCaptures    = "runtime.attachCaptures"
	OpAttachFrame       = "runtime.attachFrame"
	OpMarkState         = "runtime.markState"
	OpMarkPos           = "runtime.markPos"
	OpNewFrame          = "runtime.newFrame"
	OpFrameVal          = "runtime.frameVal"
	OpKeep              = "runtime.keep"
	OpMakeError         = "runtime.makeError"
	OpInserting         = "runtime.inserting"
	OpInsertMissing     = "runtime.insertMissing"
	OpNewMissingNode    = "runtime.newMissingNode"
	OpMissingValue      = "runtime.missingValue"
	OpMissingScope      = "runtime.missingScope"
	OpMissingScopeEnd   = "runtime.missingScopeEnd"
	OpMissingLen        = "runtime.missingLen"
	OpMissingActivation = "runtime.missingActivation"
	OpResetMissing      = "runtime.resetMissing"
	OpInputDemand       = "runtime.inputDemand"
	OpErrorValue        = "runtime.errorValue"
	OpNewErrorNode      = "runtime.newErrorNode"
	OpFreshNode         = "runtime.freshNode"
	OpConvertResult     = "runtime.convertResult"
	OpUseCtx            = "runtime.useCtx"
	OpPred              = "runtime.pred"
	OpBind              = "runtime.bind"
	OpEval              = "runtime.eval"
	OpCtxFinish         = "runtime.ctxFinish"
	OpFinishMade        = "runtime.finishMade"
	OpFinishRead        = "runtime.finishRead"
	OpFinishScope       = "runtime.finishScope"
	OpBox               = "runtime.box"
)

// imms holds the type of the immediate of each primitive, nil for a primitive without one.
var imms = map[string]reflect.Type{
	OpStep:              nil,
	OpSilent:            reflect.TypeFor[Silence](),
	OpPeek:              nil,
	OpAdvance:           nil,
	OpAdvanceLit:        reflect.TypeFor[Lit](),
	OpExpect:            reflect.TypeFor[Expectation](),
	OpSkippedCalls:      reflect.TypeFor[SkippedCalls](),
	OpSkipUnits:         nil,
	OpInDocument:        nil,
	OpUntrackedInPlace:  nil,
	OpObserveSkip:       reflect.TypeFor[ObservedSkip](),
	OpRestore:           nil,
	OpMergeExpected:     nil,
	OpMergeRenamed:      reflect.TypeFor[ExpID](),
	OpPushKid:           nil,
	OpDropKids:          nil,
	OpStreamStart:       nil,
	OpSkipBegin:         reflect.TypeFor[Site](),
	OpSkipVisit:         nil,
	OpSkipEnd:           nil,
	OpRunBegin:          reflect.TypeFor[RunWalk](),
	OpRunWalked:         reflect.TypeFor[Site](),
	OpSkipValue:         nil,
	OpScanEnd:           reflect.TypeFor[Site](),
	OpReach:             nil,
	OpEmitStream:        nil,
	OpAppend:            reflect.TypeFor[Spread](),
	OpSetWhere:          reflect.TypeFor[Chars](),
	OpDropCreated:       nil,
	OpUnfresh:           nil,
	OpReset:             nil,
	OpSetCapture:        reflect.TypeFor[Captured](),
	OpClearVals:         nil,
	OpDropTrail:         nil,
	OpFreeFrame:         nil,
	OpAppendError:       nil,
	OpDeclareNames:      reflect.TypeFor[*Names](),
	OpEnv:               nil,
	OpSetEnv:            nil,
	OpFrame:             nil,
	OpSetFrame:          nil,
	OpRecLen:            nil,
	OpKidsLen:           nil,
	OpStreamOn:          nil,
	OpSkipHit:           nil,
	OpRunHot:            reflect.TypeFor[Site](),
	OpSkipKids:          nil,
	OpScanReach:         reflect.TypeFor[Site](),
	OpScanKids:          reflect.TypeFor[Site](),
	OpCommit:            nil,
	OpMinReached:        nil,
	OpScanHot:           reflect.TypeFor[Site](),
	OpAnchor:            reflect.TypeFor[Keep](),
	OpUnanchor:          nil,
	OpResumeOn:          nil,
	OpResumeStart:       reflect.TypeFor[Resume](),
	OpResumeMore:        nil,
	OpResumeTake:        nil,
	OpResumeList:        reflect.TypeFor[Own](),
	OpResumeBegin:       nil,
	OpResumeEnd:         nil,
	OpResumeFinish:      nil,
	OpHasLit:            reflect.TypeFor[Lit](),
	OpMatchLit:          reflect.TypeFor[Lit](),
	OpMatchClass:        reflect.TypeFor[ClassID](),
	OpInClass:           reflect.TypeFor[ClassID](),
	OpGuardFails:        reflect.TypeFor[Guard](),
	OpGuardLitFails:     reflect.TypeFor[Guard](),
	OpTriviaSkips:       reflect.TypeFor[TriviaGuard](),
	OpAtAnchor:          reflect.TypeFor[Anchor](),
	OpAtEnd:             reflect.TypeFor[Anchor](),
	OpSkipTerminal:      reflect.TypeFor[TerminalProgram](),
	OpSkipClasses:       reflect.TypeFor[ClassRun](),
	OpCallRule:          reflect.TypeFor[RuleCall](),
	OpCallOutline:       reflect.TypeFor[Outline](),
	OpIsolate:           nil,
	OpUnisolate:         nil,
	OpText:              nil,
	OpTextOf:            nil,
	OpLiteralText:       reflect.TypeFor[Chars](),
	OpStr:               reflect.TypeFor[Chars](),
	OpNewMatch:          reflect.TypeFor[Own](),
	OpNewNode:           reflect.TypeFor[Branch](),
	OpNewTerminalNode:   reflect.TypeFor[Own](),
	OpTextValue:         reflect.TypeFor[RuleOf](),
	OpNewBranchNode:     reflect.TypeFor[Branch](),
	OpNewVals:           reflect.TypeFor[Room](),
	OpKids:              nil,
	OpShapeSingle:       reflect.TypeFor[Shape](),
	OpShapeCapture:      reflect.TypeFor[Shape](),
	OpScopeValue:        reflect.TypeFor[Shape](),
	OpAttachCaptures:    reflect.TypeFor[Attach](),
	OpAttachFrame:       reflect.TypeFor[Attach](),
	OpMarkState:         reflect.TypeFor[StateMark](),
	OpMarkPos:           nil,
	OpNewFrame:          reflect.TypeFor[*Names](),
	OpFrameVal:          reflect.TypeFor[Slot](),
	OpKeep:              nil,
	OpMakeError:         nil,
	OpInserting:         nil,
	OpInsertMissing:     reflect.TypeFor[Insertion](),
	OpNewMissingNode:    reflect.TypeFor[Insertion](),
	OpMissingValue:      reflect.TypeFor[Insertion](),
	OpMissingScope:      reflect.TypeFor[ExpID](),
	OpMissingScopeEnd:   nil,
	OpMissingLen:        nil,
	OpMissingActivation: nil,
	OpResetMissing:      nil,
	OpInputDemand:       reflect.TypeFor[Demand](),
	OpErrorValue:        reflect.TypeFor[Own](),
	OpNewErrorNode:      reflect.TypeFor[Own](),
	OpFreshNode:         nil,
	OpConvertResult:     reflect.TypeFor[Conversion](),
	OpUseCtx:            nil,
	OpPred:              reflect.TypeFor[Predicate](),
	OpBind:              reflect.TypeFor[Binding](),
	OpEval:              reflect.TypeFor[Action](),
	OpCtxFinish:         nil,
	OpFinishMade:        nil,
	OpFinishRead:        nil,
	OpFinishScope:       reflect.TypeFor[RuleOf](),
	OpBox:               nil,
}

// ImmType returns the Go type of the immediate of the primitive name, nil if it has none, and whether
// name is a primitive.
func ImmType(name string) (reflect.Type, bool) {
	t, ok := imms[name]
	return t, ok
}

// IsOp reports whether name is the name of a primitive.
func IsOp(name string) bool {
	_, ok := imms[name]
	return ok
}

// OpNames returns the names of the primitives, sorted.
func OpNames() []string { return slices.Sorted(maps.Keys(imms)) }

// ScanHotSpan is the number of characters that a walk of a scan site matches before it looks for the
// record of its start (OpScanReach), and the least count of a walk that ends as a long one
// (OpScanKids); the runtimes and the engine use the same number.
const ScanHotSpan = 16

// ThresholdUnits is the number of position units past the start of an evaluation of a threshold rule from which on
// the end of a repetition that consumed input makes the evaluation long (OpReach).
const ThresholdUnits = 16
