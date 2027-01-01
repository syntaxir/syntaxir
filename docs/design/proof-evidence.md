# Proof Evidence

This page lists, as implemented, the tests that check each contract of the proofs in
[spec/proofs](../../spec/proofs/README.md): the names of the test functions. The proofs name the
contracts only, and a test is named by its function, with the package before it where several
packages have a test of the name.

## Lowering

The tests below compare the generated parsers with the engine, whose own contract is
[Backend Conformance](../../spec/proofs/backend-conformance.md).

| Contract | Test |
|:--|:--|
| (P1), (P2): the trees, positions and errors of generated Go and of its recognition are the engine's, on the corpus | `TestGeneratedParsersMatchEngine` |
| (P1), (P2): the same for generated TypeScript | `TestGeneratedTSParsersMatchEngine` |
| (P1): printed functions do what the reference interpreter of Code IR does | `golang/print.TestPrintedFunctionsRun`, `typescript/print.TestPrintedFunctionsRun` |
| (P2): the Go library's implementation of the operations of the abstract machine agrees with the reference model, call by call, and a broken library is detected | `TestLibExecConformance`, which runs `TestExecConformance` and the suites for calls of rules, frames, expectations, values, contexts and Documents |
| (P2): the same for the TypeScript library and the printed TypeScript operations | `TestTypeScriptConformanceRule` and the suites of the same prefix for frames, expectations, contexts, actions, Documents, observations and Operators Rules, with tests that mutants fail |
| (P2): action expressions have the engine's values and failures in each target, and broken targets and passes are detected | `TestActionGeneratedTargets`, `TestActionPassesDetectBrokenTargets` |
| Units: the totals of generated Go, its typed parser and generated TypeScript, with the default settings and with every setting off, are the closure backend's | `TestChargeAgreementGenerated` |
| (P5): the decision of the compute limit is the closure backend's at every limit | `TestLimitErrorAgreement` |
| (P4), and (S) for every setting: with each setting off, the generated parsers give the engine's results | `TestOptimizationDisabledParity`, `TestOptimizationDisabledUnits`; `TestOptimizationDisabledTSParity` |
| (S) for the settings of Lemma 2 and of the engine: with each off, the engines give the result and the units of the default build | `TestBuildSettingsKeepTheEngines`; `TestEqualUnitsSettingsKeepTheEngines` |
| Lemma 13, `literal-misses`: the generated Go parsers with the pass on and off give the engine's values, errors, expectations and units, in Node and typed parsers, Documents and reader parses, on literals with and without U+FFFD | `TestLiteralMisses` |
| (L): the loop selects, admits, backtracks and applies as its contract says, in the recursive and the split form, and leaves the state that each line and each attempt needs; mutants of the loop fail | `TestOperatorsLoop`, `TestOperatorsWithoutLedEndAtTheStart`, `TestOperatorsLongestLineState`, `TestOperatorsAttemptKeepsItsState`, `TestOperatorsTrivia`, `TestOperatorsOperandLines`; `TestOperatorsLoopMutantsFail` |
| (L): the loops of generated Go and TypeScript give the results, the state and the units of a loop written by hand, on random rules in Go and on random inputs in TypeScript | `TestOperatorsRuleMatchesReference`; `TestTSOperatorsRuleMatchesReference` |
| (L): the operations that the loop calls agree with the reference model, in the engine and in TypeScript, and broken ones are detected; for Go they are among the suites of `TestLibExecConformance` | `TestEngineOprConformance`, `TestEngineOprConformanceDetectsBrokenEngine`; `TestTypeScriptConformanceOpr`, `TestTypeScriptConformanceOprDetectsMutants`, `TestTypeScriptConformanceOprDetectsLibraryMutants` |
| (L), empty operators and operands: the loop ends and every engine backend gives the same result | `TestOperatorsEmptyInfixTerminates` |
| (L), carries: the units with carries on every engine backend, in ordinary and in Document parses | `TestOperatorsCarryUnits`, `TestOperatorsCarryDocumentUnits` |
| Lemma 17, `go-operators`: the Go parsers with the Operators Rules printed per rule and through the composition give the engine's results, expectations, errors and units, also inserting and recognizing only, and agree with each other on reader parses, limits, traces and Documents; mutants of the printed functions fail | `TestStaticOperatorsUnits`, `TestStaticOperatorsInsertion`, `TestStaticOperatorsRecognizeOnly`, `TestStaticOperatorsAgree`; `TestStaticOperatorsMutants` |
| Lemma 17, `returned-operators`, and Lemma 7 of [Operator Carries](../../spec/proofs/operator-carries.md): the Go parsers whose levels return their outcomes give the engine's results, expectations, errors and units, also inserting, and agree with those whose levels share a carry on limits, reader parses, traces and Documents; parsers that take the form in rules outside its condition differ from the engine, and mutants of the printed functions fail | `TestReturnedOperatorsUnits`, `TestReturnedOperatorsInsertion`, `TestReturnedOperatorsAgree`; `TestReturnedOperatorsCondition`, `TestReturnedOperatorsMutants` |
| Lemma 17, `operator-line-state`: the Go parsers whose Operators Rules keep only the state that their lines change give the engine's results, expectations, errors and units, also inserting, and agree with those without the setting on limits, reader parses, traces and Documents; parsers whose lines are wrongly judged to change no state differ from the engine or are not generated | `TestOperatorLineStateUnits`, `TestOperatorLineStateInsertion`, `TestOperatorLineStateAgree`; `TestOperatorLineStateMisjudged` |
| [Operator Dispatch](../../spec/proofs/lowering.md#operator-dispatch): the engine backends give the same results, expectations and units with the tables and without them, the same examined input of each call of a traced parse, the same reuse in Documents, the same decisions of every compute and nesting limit, and the same errors where a reader fails or the input limit is reached, streams included; mutants of the tables and of their reads fail | `TestOperatorDispatchEngines`, `TestOperatorDispatchLimits`, `TestOperatorDispatchStream`, `TestOperatorDispatchDemand`; `TestOperatorDispatchMutantsFail` |
| Operator Dispatch: the generated Go and TypeScript parsers give the engine's results, expectations and units with the tables and without them, and demand their input where the evaluation of every line does; a TypeScript stream may deliver after an earlier feed where a table passes over a literal of several units | `TestOperatorDispatchUnits`, `TestOperatorDispatchDemandGo`; `TestOperatorDispatchTSUnits`, `TestOperatorDispatchDemandTS` |
| Operator Dispatch: which lines have first terminals, and the rows of a table; the verifier of Core IR refuses a table that is not the one of its list | `TestLineFirsts`, `TestNewOpTable`; `TestVerifyRefusesAWrongOpTable` |
| [Rule Ends](../../spec/proofs/lowering.md#rule-ends): the Go parsers and recognizers with `rule-ends` give the engine's values, errors and units, on the corpus, inserting and in streams, agree with those without it on the compute and nesting limits, reader parses, traces and Documents, and need no more memory; parsers whose ends lose a range or a conversion differ from the engine | `TestRuleEnds`, `TestRuleEndsCorpus`, `TestRuleEndsInsertion`, `TestRuleEndsStreams`, `TestRuleEndsRecognizers`, `TestRuleEndsAgree` |
| Rule Ends: which lines have an end; parsers whose line ends lose a range, a conversion or a rule name differ from the engine; the body of a text rule runs without a value, and its method undoes insertions on a failure | `golang/print.TestLineEnds`; `TestTextRulesRunFlat`, `TestTextRulesUndoInsertions` |
| [Typed Lowering](../../spec/proofs/lowering.md#typed-lowering): with the setting on, the typed parsers give the engine's errors, units and typed values, also on sampled and edited inputs, the same least compute limit as with it off, the same observed parses and the same results in every storage form, also on reader input, for Operators Rules and for grammars at the edges of its conditions; the verifier rejects a typed call that does not fit its callee, an ordinary build stops where a lowered table leaves elements on a scratch stack, and the parsers that the setting changes are Go that compiles, for every `.sxir` file of the repository and every grammar that is a single string literal with `rule ` in one of its Go files | `TestTypedLowering`, `TestTypedLoweringOff`, `TestTypedLoweringValues`, `TestTypedLoweringSampled`, `TestTypedLoweringLimitBoundary`, `TestTypedLoweringObserved`, `TestTypedLoweringStorage`, `TestTypedLoweringReader`, `TestTypedLoweringOperators`, `TestTypedLoweringForms`; `TestTypedRulesCallsAreVerified`, `TestLoweredTableIsChecked`, `TestTypedLoweringCompiles` |
| Lemma 3: the guards of the corpus are sound | `TestCoreDecisions` |
| Lemmas 5 and 6: guards through trivia at the nesting limit, on the engine and in generated parsers, and mutants of them | `TestTriviaGuardsAtTheNestingLimit`, `TestTriviaGuardsAtTheNestingLimitGenerated`, `TestTriviaGuardsAtTheNestingLimitTS`; `TestTriviaGuardMutantsFail` |
| Lemma 6: a skip that passes a call of a rule that is not memoized is taken only within the nesting limit, on the engine | `TestMaxDepthBeforeSkippedAlternative` |
| Lemma 6: a skip that passes calls of memoized rules and of rules that are not leaves the memo and the nesting of the evaluation, with and without limit controls, on the engine and in generated parsers, streams included; mutants of the nesting test of a guard fail | `TestSkipStoresAtTheNestingLimit`, `TestSkipStoresAtTheNestingLimitGenerated`, `TestSkipStoresAtTheNestingLimitStream`, `TestSkipStoresAtTheNestingLimitTS`, `TestSkipStoresAtTheNestingLimitTSStream`; `TestGuardDepthMutantsFail` |
| Lemma 6: which guards each table keeps | `TestDispatchingSetsTheGuardsOfEachTable` |
| Streams and Documents of generated parsers | `TestGeneratedStreamMatchesEngine`; `TestGeneratedDocumentsMatchBatchOnCorpus`; `TestTSDocumentMatchesFreshParse` |
| The order of the steps of each backend, as text | `TestPipelineTextGolden` (generated parsers), `TestRunTimePipelineTextGolden` (engine) |
| [The Pipeline](../../spec/proofs/lowering.md#the-pipeline): its table lists the steps that the compiler runs for each backend, in the order of each, and the page names each setting that a step reads, for most steps in the row of the step | `TestProofLoweringSteps`, with `TestProofLoweringStepsCatchesMissing` |

## Backend Conformance

The closure backend is compared with a reference that shares no code with it;
the bytecode machines are compared with the closure backend.

### The Closure Backend Against the Specification

| Contract | Test | What it compares |
|:--|:--|:--|
| (B1), (B2), in part | `TestExaminedOracle` | The calls of the engine's observed parses with an evaluator written from the language specification, which uses no lowering, IR, memo or runtime code: every reported exit is an exit of the reference with the same match, end and examined range, every skipped call fails in the reference, and the start call matches and ends as the reference's does. On every backend and position unit. It compares no tree, no capture, no position of an error, no expected item and no `@error` message |
| (B1) | `TestActionEngineBackends`, `TestActionReferenceEvaluator` | The values and failures of action expressions with a reference evaluator of the action language |
| (B1) | The conformance tests of [Type Soundness](../../spec/proofs/type-soundness.md) | The value of every successful evaluation of a rule against the rule's type, by a relation that shares no code with the backends |
| The operations of the parser state | `TestEngineExecConformance`, `TestEngineCallConformance`, `TestEngineRuleConformance`, `TestEngineFrameConformance`, `TestEngineExpConformance`, `TestEngineValueConformance`, `TestEngineDocConformance`, `TestEngineOprConformance`, `TestEngineMissingConformance`, `TestEngineCtxConformance`, `TestEngineActionStateConformance` | The engine's implementation of each operation of the abstract machine with the reference model, call by call, including the units charged. Each has a test that a broken engine fails |

### The Bytecode Machines Against the Closure Backend

| Contract | Test | What it compares |
|:--|:--|:--|
| (B1), (B2) | `TestBackendsMatchOnCorpus` | The value, positions and errors of every grammar and input of the corpus, in both position units, with and without memoization, with and without a compute limit |
| (B1), (B2), stream | `TestBackendsMatchOnStream` | The elements, their ranges and the error of a stream |
| (B1), (B2), statistics | `TestVMFamiliesMatchOnCorpus`; `TestClosureFamiliesMatchOnCorpus` | The two families of each backend: results, errors, expectations, recovered errors, positions and statistics |
| (B1), (B2), (B3) of Flow bodies | `TestFlowBodiesTestdataGrammars`, `TestFlowBodyJSONValueDifferential`, `TestFlowBodyDifferentialDetectsMutations`; `TestFlowBodyRecoveryCorpora` | The trees, errors and units of both machines running every rule from its Flow body, and that mutations of a body are detected |
| (B2), insertion | `TestBackendsMatchOnMissingWithoutInsertion`, `TestBackendsMatchOnInsertion` | Results and errors with `#missing`, with and without insertion |
| (B3), in part | `TestChargeAgreementEngine`, `TestChargeAgreementDocument`; `TestChargeAgreementCorpora` | The total of each ordinary parse across the closure backend and both machines, and what it reports at the limits below the total: every limit when the total is at most 400, and a sample of them otherwise; for Documents the totals only. A difference of a grammar and backend on the test's list of known divergences is logged and does not fail |
| (B3), the error | `TestEngineLimitErrors` | The compute `LimitError` under every limit: the closure backend keeps the contract, and the machines report exactly what it reports |
| (B3), (B7) | `TestEqualUnitsEngines`, `TestEqualUnitsSettingsKeepTheEngines`; `TestBuildSettingsKeepTheEngines` | Results, expectations and units of the three backends, at the default settings and with each setting off |
| (B7), reference controls | `TestReferenceTranscript` | The results of a build with each reference tag with those of the default build |
| (B4) | `runtime/engine.TestMemoryLimitThreshold`, `runtime/engine.TestMemoryLimitAlone`, `runtime/engine.TestMemoryLimitStream` | On each backend by itself: a parse succeeds at its final count and fails one below it, a reused parser counts as a fresh one, and the count of a stream follows its window |
| (B5), nesting | `TestMaxDepthCountsRecursion`, `TestMaxDepthBeforeSkippedAlternative`, `TestUnlimitedDepth`; `TestOperatorsRuleNestingLimit`, `TestOperatorsRuleDepthBoundaries`; `TestTriviaGuardsAtTheNestingLimit`, `TestSkipStoresAtTheNestingLimit` | The nesting at which each backend meets the limit, the error, and that a skip is taken only within the limit |
| (B5), input | `TestMaxInputBatch`, `TestMaxInputStream`, `TestMaxInputDocument`; `TestMaxInputBound` | The input limit of batch, stream and Document parses |
| (B6) | `TestTracesAgreeAcrossBackends`, `TestTraceKeepsResults` | That the traces of the backends differ only in the calls that a skip may pass, and that tracing keeps the results |
| Loaded modules | `TestCompiledRoundTrip`; `TestCompiledCanonicalRoundTrip`; `TestTriviaGuardsInLoadedModules` | That a module written and loaded gives the results of the module in memory |
| Documents | `TestDocumentMatchesFreshParse` | A Document after edits with a parse of its text |

The mutation tests that show the comparisons find a broken backend are listed in
[Mutation Tests](#mutation-tests).

## Documents

The tests compare a parse of a [Document](../../spec/proofs/documents.md) after edits with a parse of its text
from scratch.

| Contract | Test |
|:--|:--|
| The theorem on parses without insertion, on the engine and in generated parsers | `TestDocumentMatchesFreshParse`; `TestGeneratedDocumentsMatchBatchOnCorpus`; `TestTSDocumentMatchesFreshParse` |
| (R), seeded repetitions: a run in which a call read the current result of a growth, directly or through an entry, is not recorded, a growth that ended within the run included; a recording that drops either condition is detected | `TestDocumentRunReadsGrowthWithin`, `TestDocumentRunOfEntriesThatReadSeed`; `TestDocumentRunReadsGrowthWithinControl`, `TestDocumentRunOfEntriesThatReadSeedControl` |
| The theorem on parses with insertion, at limits that some inputs reach and one that none reaches: the same results, errors and insertions, on the engine and in generated parsers; a recording that ignores the insertion sites reached, or those reached in a lookahead or a `skip`, is detected | `TestDocumentInsertionMatchesFromScratch`, `TestGeneratedDocumentsInsertMissingTokens`, `TestTSDocumentsInsertMissingTokens`; `TestTSDocumentsInsertMissingTokensDetectsMutation` |
| (R′) and (T): the example of a run that grew an inserting leader inside a lookahead | `TestDocumentRunLookaheadUnderInsertion` |
| A parse with insertion that ends with the limit of missing tokens | `TestDocumentInsertionLimitKeepsSnapshot` |
| The join rule of (E), *Joined entries* in Lemma 2 and *One entry of each key* in Lemma 5: a deletion that joins two positions leaves one entry of each key, by the rule, in the engine and in the Go and TypeScript libraries | `runtime/state.TestSpliceKeepsOneEntryOfEachKey`, `runtime/state.TestDeletionsKeepOneHashedEntryOfEachKey`; `runtime/libgo.TestSpliceKeepsOneEntryOfEachKey`, `runtime/libgo.TestDeletionsKeepOneHashedEntryOfEachKey`; `TestDocumentMemoJoins`; `TestDocumentEditKeepsMemo` |
| Lemma 5: every backend evaluates and reuses the same calls after such deletions | `TestDocumentSessionsAcrossTargets` |
| *Runs* in [Lemma 12 of Linear Cost](../../spec/proofs/linear-cost.md#lemma-12-document-units), in part: what each cut of the new iterations of a run copies, and the levels of the tree of a run of 70,000; a short record takes the form that a run searches once; an attempt to reuse the rest of a record takes at most two searches | `TestPartsBuilderStepsAreBounded`; `runtime/state.TestRunRecordTakenOverOnce`; `TestRunResyncTakesAtMostTwoSteps` |
| *Elements that actions read* in [Lemma 6](../../spec/proofs/documents.md#lemma-6-work-beyond-the-units): a read of a moved list places the elements that it takes and no other; an evaluation of `map`, `filter`, a fold, a cast or `concat` that fails after an edit does no work in proportion to the elements that it did not count, in the engine and in generated Go | `runtime/state.TestReadsOfMovedListPlaceWhatTheyTake`, `runtime/libgo.TestReadsOfMovedListPlaceWhatTheyTake`; `runtime/state.TestIndexInsideMovedListPlacesOneElementPerIndex`, `runtime/libgo.TestIndexInsideMovedListPlacesOneElementPerIndex`; `runtime/document.TestDocumentListReads`, `golang/print.TestDocumentListReads`; `TestDocumentRepeatedFailures` |

## Memo Store Policy

| Contract | Test |
|:--|:--|
| The store policy of the engine's closure and bytecode backends, and of streams | `TestMemoStorePolicy` |
| The store policy of the engine's Documents | `TestMemoStorePolicyDocument` |
| The store policy of generated Go, streams and Documents | `TestGeneratedStorePolicy` |
| The store policy of generated TypeScript, Documents | `TestGeneratedTSStorePolicy` |

## Mutation Tests

The mutation tests that must fail on a broken backend are `TestVMUnitsMutantsFail`,
`TestCallProtocolMutantsFail` and `TestMemoStorePolicyMutantsFail`.
