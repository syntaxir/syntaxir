# Proof Evidence

This page lists, as implemented, the tests that check each contract of the proofs in
[spec/proofs](../../spec/proofs/README.md): the names of the test functions, which the proofs
no longer carry. A test is named by its function. The contracts are named as the proofs name them.

## Lowering


The tests below compare the generated parsers with the engine, whose own
contract and evidence are in [Backend Conformance](../../spec/proofs/backend-conformance.md).
A test is named by its function.

| Contract | Test |
|:--|:--|
| (P1), (P2): the trees, positions and errors of generated Go and of its recognition are the engine's, on the corpus | `TestGeneratedParsersMatchEngine` |
| (P1), (P2): the same for generated TypeScript | `TestGeneratedTSParsersMatchEngine` |
| (P1): printed functions do what the reference interpreter of Code IR does | `TestPrintedFunctionsRun` |
| (P2): the Go library's implementation of the operations of the abstract machine agrees with the reference model, call by call, and a broken library is detected | `TestLibExecConformance`, which runs `TestExecConformance` and the suites for calls of rules, frames, expectations, values, contexts and Documents |
| (P2): the same for the TypeScript library and the printed TypeScript operations | `TestTypeScriptConformanceRule` and the suites of the same prefix for frames, expectations, contexts, actions, Documents, observations and Operators Rules, with tests that mutants fail |
| (P2): action expressions have the engine's values and failures in each target, and broken targets and passes are detected | `TestActionGeneratedTargets`, `TestActionPassesDetectBrokenTargets` |
| Units: the totals of generated Go, its typed parser and generated TypeScript, with the default settings and with every setting off, are the closure backend's | `TestChargeAgreementGenerated` |
| Lemma 6 at the nesting limit: a parser with guards, with or without limit controls and with or without Documents, ends as the parser without guards under each nesting limit | `TestSkipStoresAtTheNestingLimitGenerated`, `TestSkipStoresAtTheNestingLimitTS`, `TestSkipStoresAtTheNestingLimit` |
| (P5): the decision of the compute limit is the closure backend's at every limit | `TestLimitErrorAgreement` |
| (P4), and (S) for every setting: with each setting off, the generated parsers give the engine's results | `TestOptimizationDisabledParity`, `TestOptimizationDisabledUnits`; `TestOptimizationDisabledTSParity` |
| (S) for the settings of Lemma 2 and of the engine: with each off, the engines give the result and the units of the default build | `TestBuildSettingsKeepTheEngines`; `TestEqualUnitsSettingsKeepTheEngines` |
| Lemma 13, `literal-misses`: the generated Go parsers with the pass on and off give the engine's values, errors, expectations and units, in Node and typed parsers, Documents and reader parses, on literals with and without U+FFFD | `TestLiteralMisses` |
| Lemma 17, `go-operators`: the Go parsers with the Operators Rules printed per rule and through the composition give the engine's results, expectations, errors and units, also inserting and recognizing only, and agree with each other on reader parses, limits, traces and Documents; mutants of the printed functions fail | `TestStaticOperatorsUnits`, `TestStaticOperatorsInsertion`, `TestStaticOperatorsRecognizeOnly`, `TestStaticOperatorsAgree`; `TestStaticOperatorsMutants` |
| [Typed Lowering](../../spec/proofs/lowering.md#typed-lowering), open: with the setting on, the typed parsers give the engine's errors, units and typed values, also on sampled and edited inputs, the same least compute limit as with it off, the same observed parses and the same results in every storage form; the verifier rejects a typed call that does not fit its callee | `TestTypedLowering`, `TestTypedLoweringValues`, `TestTypedLoweringSampled`, `TestTypedLoweringLimitBoundary`, `TestTypedLoweringObserved`, `TestTypedLoweringStorage`; `TestTypedRulesCallsAreVerified` |
| Lemma 3: the guards of the corpus are sound | `TestCoreGuardsAreSound` |
| Lemma 5 and 6: guards through trivia at the nesting limit, and mutants of them | `TestTriviaGuardsAtTheNestingLimit`; `TestTriviaGuardMutantsFail` |
| Streams and Documents of generated parsers | `TestGeneratedStreamMatchesEngine`; `TestGeneratedDocumentsMatchBatchOnCorpus`; `TestTSDocumentMatchesFreshParse` |
| The order of the steps of each backend, as text | `TestPipelineTextGolden` (generated parsers), `TestRunTimePipelineTextGolden` (engine) |

## Backend Conformance


A test is named by its function. The
closure backend is compared with a reference that shares no code with it;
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
| (B4) | `TestMemoryLimitThreshold`, `TestMemoryLimitAlone`, `TestMemoryLimitStream` | On each backend by itself: a parse succeeds at its final count and fails one below it, a reused parser counts as a fresh one, and the count of a stream follows its window |
| (B5), nesting | `TestMaxDepthCountsRecursion`, `TestMaxDepthBeforeSkippedAlternative`, `TestUnlimitedDepth`; `TestOperatorsRuleNestingLimit`, `TestOperatorsRuleDepthBoundaries`; `TestTriviaGuardsAtTheNestingLimit` | The nesting at which each backend meets the limit, the error, and that a skip is taken only within the limit |
| (B5), nesting where an entry that a skip stored answers a call at the limit, on the three engine backends with and without limit controls | `TestSkipStoresAtTheNestingLimit` |
| (B5), input | `TestMaxInputBatch`, `TestMaxInputStream`, `TestMaxInputDocument`; `TestMaxInputBound` | The input limit of batch, stream and Document parses |
| (B6) | `TestTracesAgreeAcrossBackends`, `TestTraceKeepsResults` | That the traces of the backends differ only in the calls that a skip may pass, and that tracing keeps the results |
| Loaded modules | `TestCompiledRoundTrip`; `TestCompiledCanonicalRoundTrip`; `TestTriviaGuardsInLoadedModules` | That a module written and loaded gives the results of the module in memory |
| Documents | `TestDocumentMatchesFreshParse` | A Document after edits with a parse of its text |

Mutation tests show that the comparisons find a broken backend: among them
`TestVMUnitsMutantsFail`,
`TestCallProtocolMutantsFail`
and `TestMemoStorePolicyMutantsFail`.

## Memo Store Policy

| Contract | Test |
|:--|:--|
| The store policy of the engine's closure and bytecode backends, and of streams | `TestMemoStorePolicy` |
| The store policy of the engine's Documents | `TestMemoStorePolicyDocument` |
| The store policy of generated Go, streams and Documents | `TestGeneratedStorePolicy` |
| The store policy of generated TypeScript, Documents | `TestGeneratedTSStorePolicy` |


## Mutation Tests

The mutation tests of the backend conformance proof, which must fail on a broken backend, are
`TestVMUnitsMutantsFail`, `TestCallProtocolMutantsFail` and `TestMemoStorePolicyMutantsFail`.
