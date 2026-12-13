//go:build sxir_long

package print_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// engineObservationRun is a test that an engine mutant runs, and what the test must then report (want),
// or "" if it must pass.
type engineObservationRun struct{ pkg, test, want string }

// engineObservationMutant changes a file of the engine by its edit, and runs tests with the change through the
// overlay of the go command.
type engineObservationMutant struct {
	name string
	edit mutanttest.Edit
	runs []engineObservationRun
}

var (
	agreementRun     = engineObservationRun{"./internal/backend/codegen/golang/print", "TestEngineObservationsAgreeWithGenerated", ""}
	discardRun       = engineObservationRun{"./internal/runtime/engine", "TestProfileStreamMemory", ""}
	engineOptionsRun = engineObservationRun{"./internal/runtime/engine", "TestTraceOptions", ""}
	// The generated parsers of the agreement use a copy of the library that the overlay does not
	// change; a mutant of the library changes that copy too (codegentest.GoLibPatchEnv).
	libOptionsRun = engineObservationRun{"./pkg/runtime/libgo", "TestTraceOption(Selection|Composition)", ""}
	// The Documents of both producers, whose parses share the defaults' trace selection.
	engineDocumentRun    = engineObservationRun{"./internal/runtime/engine", "TestDocumentTraceSelection", ""}
	generatedDocumentRun = engineObservationRun{"./internal/backend/codegen/golang/print", "TestGeneratedDocumentObservation", ""}
	// The generated TypeScript parsers, whose library the go command's overlay does not reach: a mutant
	// of it changes the code that the tests generate (codegentest.TSLibPatchEnv).
	tsAgreementRun = engineObservationRun{"./internal/backend/codegen/golang/print", "TestTSObservationsAgreeWithEngine", ""}
	tsOptionsRun   = engineObservationRun{"./internal/backend/codegen/typescript/print", "TestGeneratedTSObservationOptions", ""}
)

func expecting(r engineObservationRun, want string) engineObservationRun { r.want = want; return r }

var engineObservationMutants = []engineObservationMutant{
	{name: "a memo hit records nothing", edit: mutanttest.Edit{File: "internal/runtime/state/call_exec.go",
		Old: "\t\tp.touch(int(e.Examined))\n\t\tif int(e.From) < start {", New: "\t\tif int(e.From) < start {"},
		runs: []engineObservationRun{expecting(agreementRun, "examined end of")}},
	{name: "lookahead flipped", edit: mutanttest.Edit{File: "internal/runtime/state/trace.go",
		Old: "Pos: p.Pos, Lookahead: p.Silent > 0}", New: "Pos: p.Pos, Lookahead: p.Silent == 0}"},
		runs: []engineObservationRun{expecting(agreementRun, "lookahead of the call of")}},
	{name: "profiles not told of discarded input", edit: mutanttest.Edit{File: "internal/runtime/state/stream_ops.go",
		Old: "\t\tp.Tr.discard(pos)\n", New: ""},
		runs: []engineObservationRun{expecting(discardRun, "heap")}},
	// The trace options: a producer that ignores the trace filter or the depth limit, keeps only the
	// last trace function or profile, or lets a Document's parses share what they add to its defaults.
	{name: "engine trace filter ignored", edit: mutanttest.Edit{File: "internal/runtime/state/trace_record.go",
		Old: "return len(r.rules) == 0 || r.rules[rule] ||", New: "return len(r.rules) >= 0 || r.rules[rule] ||"},
		runs: []engineObservationRun{expecting(agreementRun, "the trace filter"), expecting(engineOptionsRun, "filtered events")}},
	{name: "engine depth limit ignored", edit: mutanttest.Edit{File: "internal/runtime/state/trace_record.go",
		Old: "if r.trace == nil || !selected || r.maxDepth > 0 && e.Depth > r.maxDepth {", New: "if r.trace == nil || !selected {"},
		runs: []engineObservationRun{expecting(agreementRun, "the trace filter"), expecting(engineOptionsRun, "filtered events")}},
	{name: "engine keeps the last trace function", edit: mutanttest.Edit{File: "pkg/runtime/options.go",
		Old: "o.Traces = append(slices.Clip(o.Traces), f)", New: "o.Traces = append(o.Traces[:0:0], f)"},
		runs: []engineObservationRun{expecting(engineOptionsRun, "the second trace function")}},
	{name: "engine keeps the last profile", edit: mutanttest.Edit{File: "pkg/runtime/options.go",
		Old: "o.Profiles = append(slices.Clip(o.Profiles), prof)", New: "o.Profiles = append(o.Profiles[:0:0], prof)"},
		runs: []engineObservationRun{expecting(engineOptionsRun, "the second profile")}},
	{name: "engine Document parses change the default selection", edit: mutanttest.Edit{File: "pkg/runtime/options.go",
		Old: "\ts := new(instrument.TraceSelection)\n\tif o.TraceSelection != nil {\n\t\t*s = *o.TraceSelection\n\t}\n\to.TraceSelection = s\n",
		New: "\tif o.TraceSelection == nil {\n\t\to.TraceSelection = new(instrument.TraceSelection)\n\t}\n\ts := o.TraceSelection\n"},
		runs: []engineObservationRun{expecting(engineDocumentRun, "Parse 3 selected")}},
	{name: "generated trace filter ignored", edit: mutanttest.Edit{File: "pkg/runtime/libgo/trace_record.go",
		Old: "return len(r.rules) == 0 || r.rules[rule] ||", New: "return len(r.rules) >= 0 || r.rules[rule] ||"},
		runs: []engineObservationRun{expecting(agreementRun, "generated: the trace filter"), expecting(libOptionsRun, "pair and nested: got")}},
	{name: "generated depth limit ignored", edit: mutanttest.Edit{File: "pkg/runtime/libgo/trace_record.go",
		Old: "if r.trace == nil || !selected || r.maxDepth > 0 && e.Depth > r.maxDepth {", New: "if r.trace == nil || !selected {"},
		runs: []engineObservationRun{expecting(agreementRun, "generated: the trace filter"), expecting(libOptionsRun, "depth: got")}},
	{name: "generated keeps the last trace function", edit: mutanttest.Edit{File: "pkg/runtime/libgo/trace.go",
		Old: "\t\t\t\tprev(e)\n", New: "\t\t\t\t_ = prev\n"},
		runs: []engineObservationRun{expecting(agreementRun, "generated: the second trace function"), expecting(libOptionsRun, "trace functions received")}},
	{name: "generated keeps the last profile", edit: mutanttest.Edit{File: "pkg/runtime/libgo/trace.go",
		Old: "x.more = append(slices.Clip(x.more), p)", New: "x.more, ob.profile = slices.Clip(x.more), p"},
		runs: []engineObservationRun{expecting(agreementRun, "generated: the second profile"), expecting(libOptionsRun, "profiles recorded")}},
	// A generated Document copies its defaults for each parse as the engine's does, and the options of
	// package runtime keep the copies apart; the library's tests reach those options through the overlay.
	{name: "generated Document parses share added profiles", edit: mutanttest.Edit{File: "pkg/runtime/options.go",
		Old: "o.Profiles = append(slices.Clip(o.Profiles), prof)", New: "o.Profiles = append(o.Profiles, prof)"},
		runs: []engineObservationRun{expecting(libOptionsRun, "was replaced")}},
	{name: "generated Document parses change the default filter", edit: mutanttest.Edit{File: "pkg/runtime/options.go",
		Old: "s := new(instrument.TraceSelection)\n\tif o.TraceSelection != nil {\n\t\t*s = *o.TraceSelection\n\t}\n\to.TraceSelection = s\n\treturn s",
		New: "if o.TraceSelection == nil {\n\t\to.TraceSelection = new(instrument.TraceSelection)\n\t}\n\treturn o.TraceSelection"},
		runs: []engineObservationRun{expecting(libOptionsRun, "trace filter changed the defaults")}},
	{name: "typescript trace filter ignored", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/trace.ts",
		Old: "return this.rules === null || this.rules.has(rule) ||", New: "return true || this.rules.has(rule) ||"},
		runs: []engineObservationRun{expecting(tsAgreementRun, "typescript: the trace filter"), expecting(tsOptionsRun, "FAIL the trace filter leaves profiles whole")}},
	{name: "typescript depth limit ignored", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/trace.ts",
		Old: "const traced = call.selected && (this.maxDepth <= 0 || call.depth <= this.maxDepth);", New: "const traced = call.selected;"},
		runs: []engineObservationRun{expecting(tsAgreementRun, "typescript: the trace filter"), expecting(tsOptionsRun, "FAIL the depth limit leaves profiles whole")}},
	{name: "typescript keeps the last trace function", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/trace.ts",
		Old: "for (const trace of this.traces!) trace({ ...event });", New: "this.traces![this.traces!.length - 1]!({ ...event });"},
		runs: []engineObservationRun{expecting(tsAgreementRun, "typescript: the second trace function"), expecting(tsOptionsRun, "FAIL every trace function receives the whole parse")}},
	{name: "typescript keeps the last profile", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/trace.ts",
		Old: "o.profiles.map(profile => new ProfileRecorder(profile, o.profileClock!, o))", New: "[new ProfileRecorder(o.profiles[o.profiles.length - 1]!, o.profileClock!, o)]"},
		runs: []engineObservationRun{expecting(tsAgreementRun, "typescript: the second profile"), expecting(tsOptionsRun, "FAIL every profile receives the whole parse")}},
	{name: "typescript profiles depend on the trace filter", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/trace.ts",
		Old: "if (recorders !== null) for (const r of recorders) r.record(event);\n    if (!traced) return;", New: "if (!traced) return;\n    if (recorders !== null) for (const r of recorders) r.record(event);"},
		runs: []engineObservationRun{expecting(tsAgreementRun, "typescript: the profile depends on the trace filter"), expecting(tsOptionsRun, "FAIL the trace filter leaves profiles whole")}},
	{name: "typescript Document parses change the defaults", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "const out: { [key: string]: unknown } = { ...defaults, ...invocation };", New: "const out: { [key: string]: unknown } = Object.assign(defaults, invocation);"},
		runs: []engineObservationRun{expecting(tsOptionsRun, "FAIL a later parse has the defaults again")}},
	// The records of the examined end in generated TypeScript: in its terminals, and those that the
	// library replays for a result it reuses or keeps for a growth step or a lookahead.
	{name: "typescript unrecorded character read", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "this.documentTouch(this.pos + this.psize);", New: "void this.psize;"},
		runs: []engineObservationRun{expecting(tsAgreementRun, "examined end of")}},
	{name: "typescript unrecorded literal match", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "      if (v !== undefined) {\n        this.documentTouch(this.pos);\n        return v;", New: "      if (v !== undefined) {\n        return v;"},
		runs: []engineObservationRun{expecting(tsAgreementRun, "examined end of")}},
	{name: "typescript memo hit records nothing", edit: mutanttest.Edit{File: "internal/ir/code/exec/compose/core.go",
		Old: "\t\t\t\tb.Do(\"doc.touch\", C(\"memo.examined\", e))\n", New: ""},
		runs: []engineObservationRun{expecting(tsAgreementRun, "examined end of")}},
	{name: "typescript context replay records nothing", edit: mutanttest.Edit{File: "internal/ir/code/exec/compose/core.go",
		Old: "\t\t\tb.Do(\"doc.touch\", C(\"ctx.examined\", s))\n", New: ""},
		runs: []engineObservationRun{expecting(tsAgreementRun, "examined end of")}},
	{name: "typescript skip record reused records nothing", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "this.documentTouch(r.examined);", New: "this.documentTouch(0);"},
		runs: []engineObservationRun{expecting(tsAgreementRun, "examined end of")}},
	{name: "typescript lookahead drops what it examined", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "this.docExamined = Math.max(this.lookExamined.pop()!, this.docExamined);", New: "this.docExamined = this.lookExamined.pop()!;"},
		runs: []engineObservationRun{expecting(tsAgreementRun, "examined end of")}},
	// Lookahead outcomes and growing results told apart by their examined ranges are evaluated again
	// where every parse reuses them (spec/runtime/parsing.md, Evaluations of Rules).
	{name: "typescript lookahead outcomes identified with their examined ends", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "const val = this.obsOutcome(ok);", New: "const val = this.obsOutcome(ok) + 2 * (examined - f.pos);"},
		runs: []engineObservationRun{expecting(tsAgreementRun, "the first producer has exit of r1@0")}},
	{name: "typescript seeds identified with their examined ends", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "if (c.e.errs === null && this.nodesEqual(", New: "if (c.e.examined === e.examined && c.e.from === e.from && c.e.errs === null && this.nodesEqual("},
		runs: []engineObservationRun{expecting(tsAgreementRun, "parse closure: examined end of b@0: 1, 3")}},
	{name: "generated lookahead outcomes identified with their examined ends", edit: mutanttest.Edit{File: "pkg/runtime/libgo/context_table.go",
		Old: "\tval := obsOutcome(ok)\n", New: "\tval := obsOutcome(ok) | uint64(examined-f.pos)<<1\n"},
		runs: []engineObservationRun{expecting(agreementRun, "the first producer has exit of r1@0")}},
	// A Document records the ranges of the growing results and outcomes that a reuse compared: the hull
	// of equal growing results, and the touches of a reuse.
	{name: "typescript equal seeds keep their own examined ends", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "          c.e.examined = Math.max(c.e.examined, e.examined);\n", New: ""},
		runs: []engineObservationRun{expecting(tsAgreementRun, "document closure: examined end of b@0: 3, 1")}},
	{name: "typescript reuse records nothing of what it compared", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "  touchCompared(pos: number, gp: number, present: number, ds: Sdep[]): void {\n    if (!this.docRanges()) {", New: "  touchCompared(pos: number, gp: number, present: number, ds: Sdep[]): void {\n    if (true) {"},
		runs: []engineObservationRun{expecting(tsAgreementRun, "document closure: examined end of _b_2@0: 3, 2")}},
	{name: "generated equal seeds keep their own examined ends", edit: mutanttest.Edit{File: "pkg/runtime/libgo/context_table.go",
		Old: "c.e.widenExamined(e.examinedEnd(), e.examinedFrom())", New: "_ = e"},
		runs: []engineObservationRun{expecting(agreementRun, "document closure: examined end of b@0: 3, 1")}},
	{name: "generated reuse records nothing of what it compared", edit: mutanttest.Edit{File: "pkg/runtime/libgo/context_table.go",
		Old: "if !p.docRanges() || p.ctxMut(ctxMutNoCompareTouch) {", New: "if true {"},
		runs: []engineObservationRun{expecting(agreementRun, "document closure: examined end of _b_2@0: 3, 2")}},
	// examinedExtras reaches the last step of a growth taken from the context.
	{name: "typescript growth step taken from the context records nothing", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "this.documentTouch(s.examined);\n      this.documentTouchFrom(s.from);\n      this.touchCompared(g.start,", New: "void s;\n      this.documentTouchFrom(s.from);\n      this.touchCompared(g.start,"},
		runs: []engineObservationRun{expecting(tsAgreementRun, "examined end of")}},
	// Two records of the examined end in a growth, in both libraries, are left without a mutant, as no parse
	// can observe them: the touch of a jump's examined end (growMemoStep) and the maximum that recordJumps takes
	// for it. A jump
	// stands for a run of steps that each grew the match, and every evaluation of the body at the growth's
	// position follows the same path until it first reads the growing seed, so each of those steps read
	// the seed of the step before it and examined at least as far. The jump's examined end is therefore
	// that of its last step, which is the examined end of the seed it lands on. The growth then always
	// takes one more step, as only a step that does not grow ends it, and that step reads the seed again,
	// recording the same end through the replay of the seed. The touch keeps a jump a complete replay of
	// the steps it stands for, as every other reuse is, at the cost of a maximum per step of a run.
	// A growth in a context that takes every step from the context memo reuses memoized results: its call
	// reports a memo hit and its Document counts the reuse (examinedExtras has a growth that does so in a
	// recognizer and one that does so in a Document); a growth that evaluates a step does neither.
	{name: "generated growth from the context reports no memo hit", edit: mutanttest.Edit{File: "pkg/runtime/libgo/context_memo.go",
		Old: "\t\tp.Observation.memoHit()\n\t\tif p.track && p.Document != nil {", New: "\t\tif p.track && p.Document != nil {"},
		runs: []engineObservationRun{expecting(agreementRun, "exit of r2@0")}},
	{name: "generated growth from the context not counted as a reuse", edit: mutanttest.Edit{File: "pkg/runtime/libgo/context_memo.go",
		Old: "\t\t\tp.Document.stats.Reused++\n\t\t}\n\t}\n\tp.recordJumps(g)", New: "\t\t}\n\t}\n\tp.recordJumps(g)"},
		runs: []engineObservationRun{expecting(agreementRun, "generated Document evaluated")}},
	{name: "generated growth that evaluates reported as a memo hit", edit: mutanttest.Edit{File: "pkg/runtime/libgo/context_grow.go",
		Old: "\tg.evaluated = true\n", New: ""},
		runs: []engineObservationRun{expecting(agreementRun, "exit of b@0")}},
	{name: "typescript growth from the context reports no memo hit", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "  contextReused(): void {\n    this.observation?.memoHit();\n  }", New: "  contextReused(): void {\n  }"},
		runs: []engineObservationRun{expecting(tsAgreementRun, "exit of r2@0")}},
	{name: "typescript growth from the context not counted as a reuse", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "    super.contextReused();\n    this.reused++;", New: "    super.contextReused();"},
		runs: []engineObservationRun{expecting(tsAgreementRun, "typescript Document evaluated")}},
	{name: "typescript growth that evaluates reported as a memo hit", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "    g.evaluated = true;\n", New: ""},
		runs: []engineObservationRun{expecting(tsAgreementRun, "exit of b@0")}},
	{name: "engine growth from the context not counted as a reuse", edit: mutanttest.Edit{File: "internal/runtime/state/runtime.go",
		Old: "\t\tp.Stats.Reused++\n\t}\n\tp.recordJumps(g)", New: "\t}\n\tp.recordJumps(g)"},
		runs: []engineObservationRun{expecting(agreementRun, "engine Document evaluated")}},
	{name: "engine growth that evaluates counted as a reuse", edit: mutanttest.Edit{File: "internal/runtime/state/context_grow.go",
		Old: "\tg.evaluated = true\n", New: ""},
		runs: []engineObservationRun{expecting(agreementRun, "engine Document evaluated")}},
	// A TypeScript package with a Document and a stream marks the rules that a Document memoizes
	// (Rule.docMemo); a stream that memoized them too would differ from the engine only in such a package.
	{name: "typescript stream memoizes what a Document memoizes", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "    const v = !(r.memo && !this.insertsRule(r)) && !r.leader || this.firstCall(r) ? yield* this.callUnmemoizedGen(r, min)",
		New: "    const v = !(r.memo && !this.insertsRule(r)) && !r.docMemo && !r.leader || this.firstCall(r) ? yield* this.callUnmemoizedGen(r, min)"},
		runs: []engineObservationRun{expecting(tsAgreementRun, `left recursive elements "1+2;3;" bytes=false stream closure: exit of t@0`)}},
	{name: "typescript library control", edit: mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/trace.ts",
		Old: "  release(): void {\n", New: "  release(): void {\n    void 0;\n"},
		runs: []engineObservationRun{tsAgreementRun, tsOptionsRun}},
	// The control changes nothing that the tests observe: they must pass with it, so that what makes the
	// other mutants fail is their change, not the overlay.
	{name: "control", edit: mutanttest.Edit{File: "internal/runtime/state/trace.go",
		Old: "\tt.exp, t.val, t.valued = nil, nil, false\n", New: "\tt.exp, t.val, t.valued = nil, nil, false\n\t_ = t\n"},
		runs: []engineObservationRun{agreementRun, discardRun, engineOptionsRun, libOptionsRun, engineDocumentRun}},
	{name: "library control", edit: mutanttest.Edit{File: "pkg/runtime/libgo/trace.go",
		Old: "\tx := new(observeExtras)\n", New: "\tx := new(observeExtras)\n\t_ = x\n"},
		runs: []engineObservationRun{agreementRun, libOptionsRun, generatedDocumentRun}},
}

// TestEngineObservationMutants checks that the agreement of the engine's observations with the generated
// parsers' and the bound on the profile of a stream notice an engine that leaves out the examined end of a
// memo hit, inverts Lookahead or keeps the profile's records of discarded input, and that the agreement and
// the tests of the trace options notice either producer getting one of them wrong. A mutant of the library
// also changes the copy of it that the agreement's generated parsers import, and a mutant of the TypeScript
// library the TypeScript parsers that the tests generate.
func TestEngineObservationMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	t.Parallel()
	if testing.Short() {
		t.Skip("builds the engine again for each mutant")
	}
	runSourceMutants(t, engineObservationMutants)
}

// runSourceMutants runs the tests of each mutant with its change: through the overlay of the go command
// for the module's own packages, through codegentest.GoLibPatchEnv for the copy of pkg/runtime/libgo that
// generated Go parsers import, and through codegentest.TSLibPatchEnv for the TypeScript library.
func runSourceMutants(t *testing.T, mutants []engineObservationMutant) {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range mutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(root, filepath.FromSlash(m.edit.File))
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			text, err := m.edit.Apply(string(src))
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			mutated := filepath.Join(dir, filepath.Base(path))
			if err := os.WriteFile(mutated, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			replace := map[string]string{path: mutated}
			ts := strings.HasPrefix(m.edit.File, "internal/backend/codegen/typescript/lib/")
			if ts {
				// The generator embeds the library, which the overlay does not reach.
				replace = map[string]string{}
			}
			overlay, _ := json.Marshal(map[string]map[string]string{"Replace": replace})
			overlayFile := filepath.Join(dir, "overlay.json")
			if err := os.WriteFile(overlayFile, overlay, 0o644); err != nil {
				t.Fatal(err)
			}
			for _, r := range m.runs {
				// -vet=off: the verdict reads what the tests report, and vet would only analyze the mutated code again.
				cmd := childexec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"), "test", "-count=1", "-vet=off", "-overlay="+overlayFile, "-run", "^"+r.test+"$", r.pkg)
				cmd.Dir = root
				// The tests run in the module itself, as go test runs them here.
				cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOFLAGS=")
				if strings.HasPrefix(m.edit.File, "pkg/runtime/libgo/") {
					patch, _ := json.Marshal(m.edit)
					cmd.Env = append(cmd.Env, codegentest.GoLibPatchEnv+"="+string(patch))
				}
				if ts {
					patch, _ := json.Marshal(m.edit)
					cmd.Env = append(cmd.Env, codegentest.TSLibPatchEnv+"="+string(patch))
				}
				out, err := cmd.CombinedOutput()
				switch {
				case r.want == "" && err != nil:
					t.Errorf("%s fails with the mutant: %v\n%s", r.test, err, out)
				case r.want != "" && err == nil:
					t.Errorf("%s passes with the mutant", r.test)
				case r.want != "" && !strings.Contains(string(out), r.want):
					t.Errorf("%s fails with the mutant without reporting %q:\n%s", r.test, r.want, out)
				}
			}
		})
	}
}
