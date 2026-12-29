//go:build sxir_long

package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

var (
	// The tests of codegentest.SiteRecordCases on the engine, the generated Go parsers and the
	// TypeScript ones.
	engineSiteRecordsRun  = engineObservationRun{"./internal/runtime/document", "TestDocumentSiteRecordsAfterEdits", ""}
	goSiteRecordsRun      = engineObservationRun{"./internal/backend/codegen/golang/print", "TestGeneratedDocumentSiteRecordsAgreeWithEngine", ""}
	goTypedSiteRecordsRun = engineObservationRun{"./internal/backend/codegen/golang/print", "TestGeneratedTypedDocumentSiteRecords", ""}
	engineShortWalksRun   = engineObservationRun{"./internal/runtime/document", "TestDocumentShortWalks", ""}
	engineTwinWalkRun     = engineObservationRun{"./internal/runtime/document", "TestDocumentShortWalks/in_a_twin", ""}
	engineMergedRulesRun  = engineObservationRun{"./internal/runtime/document", "TestDocumentMergedRules", ""}
	mergedSetRun          = engineObservationRun{"./internal/frontend/elaborate", "TestMergedRules", ""}
	goMergedRulesRun      = engineObservationRun{"./internal/backend/codegen/golang/print", "TestGeneratedDocumentMergedRulesAgreeWithEngine", ""}
	goTypedTwinCallsRun   = engineObservationRun{"./internal/backend/codegen/golang/print", "TestGeneratedTypedDocumentTwinCalls", ""}
	goTraceRulesRun       = engineObservationRun{"./pkg/runtime/libgo", "TestTraceRulesLinksTwins", ""}
	tsMergedRulesRun      = engineObservationRun{"./internal/backend/codegen/typescript/print", "TestTSDocumentMergedRulesAgreeWithEngine", ""}
	tsSiteRecordsRun      = engineObservationRun{"./internal/backend/codegen/typescript/print", "TestTSDocumentSiteRecordsAgreeWithEngine", ""}
)

// siteRecordMutants change, one way each, what a Document run takes from a site record on each backend:
// the start, end, examined range of the elements that a run takes from the record of a run site, which
// are the iterations of the walk that the record shares with it (docSeqEnd, runTakeRecord, ResumeHit),
// or from the record of a scan site (ResumeScan). A run that takes a record is recorded as
// one that evaluated its iterations would be: the walks of the run sites that Documents resume have no
// key, which elaboration checks, so a mutant that lets a repetition reading a variable be resumed
// breaks that check.
//
// A mutant that narrows the input that a taken element examined (its examined end, or the start of
// the range of a scan element) leaves the results and units of the parses of the cases alike, and
// those of each single edit tried at every position after their takes. The runs that a parse
// records hold the ranges, which the next parse reads, so the tests compare them: the engine's with those of a Document without site records, and
// those of the generated Go and TypeScript parsers with the engine's (contextUnitsAgree,
// tsDocumentParsesAgree).
//
// Two changes of the same code are not mutants, as no parse can tell them apart. An element taken
// from the record of a run site that examines from its own start instead of the record's: each
// element of a walk examines from its start, as the record's range covers it, so the narrower range
// is that of the element evaluated. A record of a scan site stored by a resumed run that leaves out
// the test ending the walk (RunState.LastExamined): the run that takes the record evaluates that test
// again, which examines the same input, so the record holds it as the record of a walk from scratch
// does, without a parse depending on it. For the same reason no case tells apart the record at the start of
// a repetition that fell short (ScanFinish) from one that leaves out the input that its resumed
// iterations examined: in code points no test of a character examines input past the one that ends the walk.
var siteRecordMutants = []engineObservationMutant{
	{name: "repetitions whose predicates read variables are resumed", edit: mutanttest.Edit{File: "internal/frontend/result.go",
		Old: "\t\tcase *ast.Predicate:\n\t\t\tok = false\n", New: "\t\tcase *ast.Predicate:\n"},
		runs: []engineObservationRun{expecting(engineSiteRecordsRun, "not free of the environment")}},
	{name: "repetitions that call rules reading variables are resumed", edit: mutanttest.Edit{File: "internal/frontend/result.go",
		Old: "rule == nil || len(rule.Vars) > 0 {", New: "rule == nil {"},
		runs: []engineObservationRun{expecting(engineSiteRecordsRun, "not free of the environment")}},
	{name: "engine record elements start after their starts", edit: mutanttest.Edit{File: "internal/runtime/state/skip_walks.go",
		Old: "own = append(own, newWalkElem(v.pos, d.vis[i].end, v.from, v.examined,", New: "own = append(own, newWalkElem(v.pos+1, d.vis[i].end, v.from, v.examined,"},
		runs: []engineObservationRun{expecting(engineSiteRecordsRun, "starts at")}},
	{name: "engine record elements end at their starts", edit: mutanttest.Edit{File: "internal/runtime/state/skip_walks.go",
		Old: "own = append(own, newWalkElem(v.pos, d.vis[i].end, v.from, v.examined,", New: "own = append(own, newWalkElem(v.pos, v.pos, v.from, v.examined,"},
		runs: []engineObservationRun{expecting(engineSiteRecordsRun, "FAIL")}},
	{name: "engine record elements examine up to their ends", edit: mutanttest.Edit{File: "internal/runtime/state/skip_walks.go",
		Old: "own = append(own, newWalkElem(v.pos, d.vis[i].end, v.from, v.examined,", New: "own = append(own, newWalkElem(v.pos, d.vis[i].end, v.from, d.vis[i].end,"},
		runs: []engineObservationRun{expecting(engineSiteRecordsRun, "not all of the")}},
	{name: "engine scan record elements start after their characters", edit: mutanttest.Edit{File: "internal/runtime/state/resume.go",
		Old: "RunElem{Start: pos, end: pos + size, From: pos,", New: "RunElem{Start: pos + size, end: pos + size, From: pos,"},
		runs: []engineObservationRun{expecting(engineSiteRecordsRun, "starts at")}},
	{name: "engine scan record elements examine from their ends", edit: mutanttest.Edit{File: "internal/runtime/state/resume.go",
		Old: "end: pos + size, From: pos, examined: rec.examined}", New: "end: pos + size, From: pos + size, examined: rec.examined}"},
		runs: []engineObservationRun{expecting(engineSiteRecordsRun, "not all of the")}},

	{name: "generated record elements end at their starts", edit: mutanttest.Edit{File: "pkg/runtime/libgo/skip_walks.go",
		Old: "own = append(own, newWalkElem(v.pos, d.vis[i].end, v.from, v.examined,", New: "own = append(own, newWalkElem(v.pos, v.pos, v.from, v.examined,"},
		runs: []engineObservationRun{expecting(goSiteRecordsRun, "parse ")}},
	{name: "generated record elements examine up to their ends", edit: mutanttest.Edit{File: "pkg/runtime/libgo/skip_walks.go",
		Old: "own = append(own, newWalkElem(v.pos, d.vis[i].end, v.from, v.examined,", New: "own = append(own, newWalkElem(v.pos, d.vis[i].end, v.from, d.vis[i].end,"},
		runs: []engineObservationRun{expecting(goSiteRecordsRun, "parse ")}},
	{name: "generated scan record elements examine their characters only", edit: mutanttest.Edit{File: "pkg/runtime/libgo/document_runs.go",
		Old: "runElem{start: start, end: end, from: start, examined: rec.examined})", New: "runElem{start: start, end: end, from: end, examined: rec.examined})"},
		runs: []engineObservationRun{expecting(goSiteRecordsRun, "parse ")}},

	{name: "typescript record elements end at their starts", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "const end = x + 1 < n ? sb!.a[rec.si + x + 1]!.start : rec.end;", New: "const end = start;"},
		runs: []engineObservationRun{expecting(tsSiteRecordsRun, "Document parses")}},
	{name: "typescript record elements examine up to their ends", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "push({ start, end, from: it.from, examined: it.examined, far: it.far, exp: it.exp, v });", New: "push({ start, end, from: it.from, examined: end, far: it.far, exp: it.exp, v });"},
		runs: []engineObservationRun{expecting(tsSiteRecordsRun, "Document parses")}},
	{name: "typescript scan record elements examine their characters only", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "push({ start, end, from: start, examined: rec.examined, far: 0, exp: [],", New: "push({ start, end, from: end, examined: rec.examined, far: 0, exp: [],"},
		runs: []engineObservationRun{expecting(tsSiteRecordsRun, "Document parses")}},

	{name: "engine short repetitions leave no record of their start", edit: mutanttest.Edit{File: "internal/runtime/state/resume.go",
		Old: "if r.Count < r.Min && r.Count >= p.tune.ScanHotSpan() &&", New: "if false &&"},
		runs: []engineObservationRun{expecting(engineSiteRecordsRun, "made no scan take"), expecting(engineShortWalksRun, "want at most")}},
	{name: "engine short repetitions of twins leave no record of their start", edit: mutanttest.Edit{File: "internal/runtime/state/resume.go",
		Old: "if r.Count < r.Min && r.Count >= p.tune.ScanHotSpan() &&", New: "if false &&"},
		runs: []engineObservationRun{expecting(engineTwinWalkRun, "want at most")}},
	{name: "engine short repetitions whose walk took a record leave none of their start", edit: mutanttest.Edit{File: "internal/runtime/state/resume.go",
		Old: "if r.Count < r.Min && r.Count >= p.tune.ScanHotSpan() &&", New: "if !w.hit && r.Count < r.Min && r.Count >= p.tune.ScanHotSpan() &&"},
		runs: []engineObservationRun{expecting(engineShortWalksRun, "want at most")}},
	{name: "engine short repetitions that evaluated few characters leave no record of their start", edit: mutanttest.Edit{File: "internal/runtime/state/resume.go",
		Old: "if r.Count < r.Min && r.Count >= p.tune.ScanHotSpan() &&", New: "if w.looked && r.Count < r.Min && r.Count >= p.tune.ScanHotSpan() &&"},
		runs: []engineObservationRun{expecting(engineShortWalksRun, "want at most")}},
	{name: "generated short repetitions leave no record of their start", edit: mutanttest.Edit{File: "pkg/runtime/libgo/document_runs.go",
		Old: "p.scanFinish(r.scan, r.key.start,", New: "p.scanFinish(r.scan, p.Pos,"},
		runs: []engineObservationRun{expecting(goSiteRecordsRun, "parse ")}},
	{name: "generated typed short repetitions leave no record of their start", edit: mutanttest.Edit{File: "pkg/runtime/libgo/typed_document_runs.go",
		Old: "p.scanFinish(r.scan, r.key.start,", New: "p.scanFinish(r.scan, p.Pos,"},
		runs: []engineObservationRun{expecting(goTypedSiteRecordsRun, "units, a parse from scratch")}},
	{name: "typescript short repetitions leave no record of their start", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "if (r.count < r.min && r.count >= SCAN_HOT_SPAN &&", New: "if (false &&"},
		runs: []engineObservationRun{expecting(tsSiteRecordsRun, "Document parses")}},

	{name: "no rule is merged because a merged rule calls it", edit: mutanttest.Edit{File: "internal/frontend/elaborate/merged.go",
		Old: `			merge(rule[to])`, New: `			_ = rule[to]`},
		runs: []engineObservationRun{expecting(mergedSetRun, "merged [")}},
	{name: "no repetition makes a rule mixed", edit: mutanttest.Edit{File: "internal/frontend/elaborate/build.go",
		Old: `(build || field != "") && b.prog.RunConditions(e)`, New: `false && b.prog.RunConditions(e)`},
		runs: []engineObservationRun{expecting(mergedSetRun, "merged [")}},
	{name: "the settings of the sites change the merged rules", edit: mutanttest.Edit{File: "internal/middleend/checkfacts/checkfacts.go",
		Old: `	if off != (corepass.SiteSwitches{}) {`, New: `	if false {`},
		runs: []engineObservationRun{expecting(mergedSetRun, "NoRunSites true")}},
	{name: "the closure backend evaluates the twins of merged rules", edit: mutanttest.Edit{File: "internal/backend/closure/build.go",
		Old: `r.Merged = cr.Policy.Merged`, New: `r.Merged = false`},
		runs: []engineObservationRun{expecting(engineMergedRulesRun, "more than the")}},
	{name: "the bytecode backends evaluate the twins of merged rules", edit: mutanttest.Edit{File: "internal/backend/vmlower/compile.go",
		Old: `Merged: c.core.Rules[r.ID].Policy.Merged,`, New: `Merged: false,`},
		runs: []engineObservationRun{expecting(engineMergedRulesRun, "more than the")}},
	{name: "the iterative machine evaluates the twins of merged rules", edit: mutanttest.Edit{File: "internal/runtime/vm/ivm.go",
		Old: `if p.MemoAll && r.Merged {`, New: `if false {`},
		runs: []engineObservationRun{expecting(engineMergedRulesRun, "round ")}},
	{name: "generated Go parsers evaluate the twins of merged rules", edit: mutanttest.Edit{File: "internal/backend/codegen/golang/print/generator.go",
		Old: `if g.Document && g.Core().Rules[r.ID].Policy.Merged {`, New: `if false {`},
		runs: []engineObservationRun{expecting(goMergedRulesRun, "FAIL")}},
	{name: "generated typed Go parsers evaluate the twins of merged rules", edit: mutanttest.Edit{File: "internal/backend/codegen/golang/print/generator.go",
		Old: `if !g.Core().Rules[r.ID].Policy.Merged {`, New: `if true {`},
		runs: []engineObservationRun{expecting(goTypedTwinCallsRun, "units, success")}},
	{name: "the traced copies of twins are linked to the rules", edit: mutanttest.Edit{File: "pkg/runtime/libgo/lib.go",
		Old: `			traced[i].valued = traced[r.valued.Id]`, New: `			_ = i`},
		runs: []engineObservationRun{expecting(goTraceRulesRun, "is linked to")}},
	{name: "TypeScript parsers evaluate the twins of merged rules", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/print/exec_lib.go",
		Old: `return a[0] + ".merged"`, New: `return "false"`},
		runs: []engineObservationRun{expecting(tsMergedRulesRun, "Document parses")}},
}

// TestSiteRecordMutants is the proof that the tests of codegentest.SiteRecordCases hold what a Document
// run takes from site records on every backend, and those of codegentest.MergedRuleCases which calls
// evaluate the rule in place of its twin: each mutant fails the test of its backend.
func TestSiteRecordMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	t.Parallel()
	if testing.Short() {
		t.Skip("builds the engine again for each mutant")
	}
	runSourceMutants(t, siteRecordMutants)
}
