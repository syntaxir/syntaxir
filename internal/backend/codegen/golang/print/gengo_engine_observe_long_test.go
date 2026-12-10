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

// engineObservationMutant changes a file of the engine (file, relative to the module root) by replacing
// old with new, and runs tests with the change through the overlay of the go command.
type engineObservationMutant struct {
	name, file, old, new string
	runs                 []engineObservationRun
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

// lookaheadOutcomeKill is the difference that a lookahead outcome identified without its examined end
// makes on the case of examinedExtras made for it. Only a Document parse compares the examined ranges
// of outcomes in a context (spec/runtime/parsing.md, Evaluations of Rules), so the difference shows in
// the Document entry.
const lookaheadOutcomeKill = `lookahead outcomes of a growth that differ only in their examined ends "a" bytes=false document closure: the first producer has enter of r2@0`

func expecting(r engineObservationRun, want string) engineObservationRun { r.want = want; return r }

var engineObservationMutants = []engineObservationMutant{
	{name: "a memo hit records nothing", file: "internal/runtime/state/call_exec.go",
		old: "\t\tp.touch(int(e.Examined))\n\t\tif int(e.From) < start {", new: "\t\tif int(e.From) < start {",
		runs: []engineObservationRun{expecting(agreementRun, "examined end of")}},
	{name: "lookahead flipped", file: "internal/runtime/state/trace.go",
		old: "Pos: p.Pos, Lookahead: p.Silent > 0}", new: "Pos: p.Pos, Lookahead: p.Silent == 0}",
		runs: []engineObservationRun{expecting(agreementRun, "lookahead of the call of")}},
	{name: "profiles not told of discarded input", file: "internal/runtime/state/stream_ops.go",
		old: "\t\tp.Tr.discard(pos)\n", new: "",
		runs: []engineObservationRun{expecting(discardRun, "heap")}},
	// The trace options: a producer that ignores the trace filter or the depth limit, keeps only the
	// last trace function or profile, or lets a Document's parses share what they add to its defaults.
	{name: "engine trace filter ignored", file: "internal/runtime/state/trace_record.go",
		old: "return len(r.rules) == 0 || r.rules[rule] ||", new: "return len(r.rules) >= 0 || r.rules[rule] ||",
		runs: []engineObservationRun{expecting(agreementRun, "the trace filter"), expecting(engineOptionsRun, "filtered events")}},
	{name: "engine depth limit ignored", file: "internal/runtime/state/trace_record.go",
		old: "if r.trace == nil || !selected || r.maxDepth > 0 && e.Depth > r.maxDepth {", new: "if r.trace == nil || !selected {",
		runs: []engineObservationRun{expecting(agreementRun, "the trace filter"), expecting(engineOptionsRun, "filtered events")}},
	{name: "engine keeps the last trace function", file: "pkg/runtime/options.go",
		old: "o.Traces = append(slices.Clip(o.Traces), f)", new: "o.Traces = append(o.Traces[:0:0], f)",
		runs: []engineObservationRun{expecting(engineOptionsRun, "the second trace function")}},
	{name: "engine keeps the last profile", file: "pkg/runtime/options.go",
		old: "o.Profiles = append(slices.Clip(o.Profiles), prof)", new: "o.Profiles = append(o.Profiles[:0:0], prof)",
		runs: []engineObservationRun{expecting(engineOptionsRun, "the second profile")}},
	{name: "engine Document parses change the default selection", file: "pkg/runtime/options.go",
		old:  "\ts := new(instrument.TraceSelection)\n\tif o.TraceSelection != nil {\n\t\t*s = *o.TraceSelection\n\t}\n\to.TraceSelection = s\n",
		new:  "\tif o.TraceSelection == nil {\n\t\to.TraceSelection = new(instrument.TraceSelection)\n\t}\n\ts := o.TraceSelection\n",
		runs: []engineObservationRun{expecting(engineDocumentRun, "Parse 3 selected")}},
	{name: "generated trace filter ignored", file: "pkg/runtime/libgo/trace_record.go",
		old: "return len(r.rules) == 0 || r.rules[rule] ||", new: "return len(r.rules) >= 0 || r.rules[rule] ||",
		runs: []engineObservationRun{expecting(agreementRun, "generated: the trace filter"), expecting(libOptionsRun, "pair and nested: got")}},
	{name: "generated depth limit ignored", file: "pkg/runtime/libgo/trace_record.go",
		old: "if r.trace == nil || !selected || r.maxDepth > 0 && e.Depth > r.maxDepth {", new: "if r.trace == nil || !selected {",
		runs: []engineObservationRun{expecting(agreementRun, "generated: the trace filter"), expecting(libOptionsRun, "depth: got")}},
	{name: "generated keeps the last trace function", file: "pkg/runtime/libgo/trace.go",
		old: "\t\t\t\tprev(e)\n", new: "\t\t\t\t_ = prev\n",
		runs: []engineObservationRun{expecting(agreementRun, "generated: the second trace function"), expecting(libOptionsRun, "trace functions received")}},
	{name: "generated keeps the last profile", file: "pkg/runtime/libgo/trace.go",
		old: "x.more = append(slices.Clip(x.more), p)", new: "x.more, ob.profile = slices.Clip(x.more), p",
		runs: []engineObservationRun{expecting(agreementRun, "generated: the second profile"), expecting(libOptionsRun, "profiles recorded")}},
	// A generated Document copies its defaults for each parse as the engine's does, and the options of
	// package runtime keep the copies apart; the library's tests reach those options through the overlay.
	{name: "generated Document parses share added profiles", file: "pkg/runtime/options.go",
		old: "o.Profiles = append(slices.Clip(o.Profiles), prof)", new: "o.Profiles = append(o.Profiles, prof)",
		runs: []engineObservationRun{expecting(libOptionsRun, "was replaced")}},
	{name: "generated Document parses change the default filter", file: "pkg/runtime/options.go",
		old:  "s := new(instrument.TraceSelection)\n\tif o.TraceSelection != nil {\n\t\t*s = *o.TraceSelection\n\t}\n\to.TraceSelection = s\n\treturn s",
		new:  "if o.TraceSelection == nil {\n\t\to.TraceSelection = new(instrument.TraceSelection)\n\t}\n\treturn o.TraceSelection",
		runs: []engineObservationRun{expecting(libOptionsRun, "trace filter changed the defaults")}},
	{name: "typescript trace filter ignored", file: "internal/backend/codegen/typescript/lib/trace.ts",
		old: "return this.rules === null || this.rules.has(rule) ||", new: "return true || this.rules.has(rule) ||",
		runs: []engineObservationRun{expecting(tsAgreementRun, "typescript: the trace filter"), expecting(tsOptionsRun, "FAIL the trace filter leaves profiles whole")}},
	{name: "typescript depth limit ignored", file: "internal/backend/codegen/typescript/lib/trace.ts",
		old: "const traced = call.selected && (this.maxDepth <= 0 || call.depth <= this.maxDepth);", new: "const traced = call.selected;",
		runs: []engineObservationRun{expecting(tsAgreementRun, "typescript: the trace filter"), expecting(tsOptionsRun, "FAIL the depth limit leaves profiles whole")}},
	{name: "typescript keeps the last trace function", file: "internal/backend/codegen/typescript/lib/trace.ts",
		old: "for (const trace of this.traces!) trace({ ...event });", new: "this.traces![this.traces!.length - 1]!({ ...event });",
		runs: []engineObservationRun{expecting(tsAgreementRun, "typescript: the second trace function"), expecting(tsOptionsRun, "FAIL every trace function receives the whole parse")}},
	{name: "typescript keeps the last profile", file: "internal/backend/codegen/typescript/lib/trace.ts",
		old: "o.profiles.map(profile => new ProfileRecorder(profile, o.profileClock!, o))", new: "[new ProfileRecorder(o.profiles[o.profiles.length - 1]!, o.profileClock!, o)]",
		runs: []engineObservationRun{expecting(tsAgreementRun, "typescript: the second profile"), expecting(tsOptionsRun, "FAIL every profile receives the whole parse")}},
	{name: "typescript profiles depend on the trace filter", file: "internal/backend/codegen/typescript/lib/trace.ts",
		old: "if (recorders !== null) for (const r of recorders) r.record(event);\n    if (!traced) return;", new: "if (!traced) return;\n    if (recorders !== null) for (const r of recorders) r.record(event);",
		runs: []engineObservationRun{expecting(tsAgreementRun, "typescript: the profile depends on the trace filter"), expecting(tsOptionsRun, "FAIL the trace filter leaves profiles whole")}},
	{name: "typescript Document parses change the defaults", file: "internal/backend/codegen/typescript/lib/lib.ts",
		old: "const out: { [key: string]: unknown } = { ...defaults, ...invocation };", new: "const out: { [key: string]: unknown } = Object.assign(defaults, invocation);",
		runs: []engineObservationRun{expecting(tsOptionsRun, "FAIL a later parse has the defaults again")}},
	// The records of the examined end in generated TypeScript: in its terminals, and those that the
	// library replays for a result it reuses or keeps for a growth step or a lookahead.
	{name: "typescript unrecorded character read", file: "internal/backend/codegen/typescript/lib/lib.ts",
		old: "this.documentTouch(this.pos + this.psize);", new: "void this.psize;",
		runs: []engineObservationRun{expecting(tsAgreementRun, "examined end of")}},
	{name: "typescript unrecorded literal match", file: "internal/backend/codegen/typescript/lib/lib.ts",
		old: "      if (v !== undefined) {\n        this.documentTouch(this.pos);\n        return v;", new: "      if (v !== undefined) {\n        return v;",
		runs: []engineObservationRun{expecting(tsAgreementRun, "examined end of")}},
	{name: "typescript memo hit records nothing", file: "internal/ir/code/exec/compose/core.go",
		old: "\t\t\t\tb.Do(\"doc.touch\", C(\"memo.examined\", e))\n", new: "",
		runs: []engineObservationRun{expecting(tsAgreementRun, "examined end of")}},
	{name: "typescript context replay records nothing", file: "internal/ir/code/exec/compose/core.go",
		old: "\t\t\tb.Do(\"doc.touch\", C(\"ctx.examined\", s))\n", new: "",
		runs: []engineObservationRun{expecting(tsAgreementRun, "examined end of")}},
	{name: "typescript skip record reused records nothing", file: "internal/backend/codegen/typescript/lib/lib.ts",
		old: "this.documentTouch(r.examined);", new: "this.documentTouch(0);",
		runs: []engineObservationRun{expecting(tsAgreementRun, "examined end of")}},
	{name: "typescript lookahead drops what it examined", file: "internal/backend/codegen/typescript/lib/lib.ts",
		old: "this.docExamined = Math.max(this.lookExamined.pop()!, this.docExamined);", new: "this.docExamined = this.lookExamined.pop()!;",
		runs: []engineObservationRun{expecting(tsAgreementRun, "examined end of")}},
	// A lookahead outcome taken for one of a different examined end skips the calls the lookahead makes;
	// the expected difference is that of the case made for it (examinedExtras), on its first input.
	{name: "typescript lookahead outcomes identified without their examined ends", file: "internal/backend/codegen/typescript/lib/lib.ts",
		old: "return lo * 2 ** 31 + hi * 2 + (ok ? 1 : 0);", new: "return ok ? 1 : 0;",
		runs: []engineObservationRun{expecting(tsAgreementRun, lookaheadOutcomeKill)}},
	// examinedExtras reaches the last step of a growth taken from the context.
	{name: "typescript growth step taken from the context records nothing", file: "internal/backend/codegen/typescript/lib/lib.ts",
		old: "this.documentTouch(s.examined);", new: "void s;",
		runs: []engineObservationRun{expecting(tsAgreementRun, "examined ends of")}},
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
	{name: "typescript seeds identified without their examined ends", file: "internal/backend/codegen/typescript/lib/lib.ts",
		old: "c.e.examined === e.examined && ", new: "",
		runs: []engineObservationRun{expecting(tsAgreementRun, "examined end of")}},
	// As for TypeScript, the outcome taken skips the calls of the lookahead.
	{name: "generated lookahead outcomes identified without their examined ends", file: "pkg/runtime/libgo/context_table.go",
		old: "\tv = uint64(hi)<<1 | uint64(lo)<<31\n", new: "\tv = 0\n",
		runs: []engineObservationRun{expecting(agreementRun, lookaheadOutcomeKill)}},
	// A growth in a context that takes every step from the context memo reuses memoized results: its call
	// reports a memo hit and its Document counts the reuse (examinedExtras has a growth that does so in a
	// recognizer and one that does so in a Document); a growth that evaluates a step does neither.
	{name: "generated growth from the context reports no memo hit", file: "pkg/runtime/libgo/context_memo.go",
		old: "\t\tp.Observation.memoHit()\n\t\tif p.track && p.Document != nil {", new: "\t\tif p.track && p.Document != nil {",
		runs: []engineObservationRun{expecting(agreementRun, "exit of r2@0")}},
	{name: "generated growth from the context not counted as a reuse", file: "pkg/runtime/libgo/context_memo.go",
		old: "\t\t\tp.Document.stats.Reused++\n\t\t}\n\t}\n\tp.recordJumps(g)", new: "\t\t}\n\t}\n\tp.recordJumps(g)",
		runs: []engineObservationRun{expecting(agreementRun, "generated Document evaluated")}},
	{name: "generated growth that evaluates reported as a memo hit", file: "pkg/runtime/libgo/context_grow.go",
		old: "\tg.evaluated = true\n", new: "",
		runs: []engineObservationRun{expecting(agreementRun, "exit of b@0")}},
	{name: "typescript growth from the context reports no memo hit", file: "internal/backend/codegen/typescript/lib/lib.ts",
		old: "  contextReused(): void {\n    this.observation?.memoHit();\n  }", new: "  contextReused(): void {\n  }",
		runs: []engineObservationRun{expecting(tsAgreementRun, "exit of r2@0")}},
	{name: "typescript growth from the context not counted as a reuse", file: "internal/backend/codegen/typescript/lib/lib.ts",
		old: "    super.contextReused();\n    this.reused++;", new: "    super.contextReused();",
		runs: []engineObservationRun{expecting(tsAgreementRun, "typescript Document evaluated")}},
	{name: "typescript growth that evaluates reported as a memo hit", file: "internal/backend/codegen/typescript/lib/lib.ts",
		old: "    g.evaluated = true;\n", new: "",
		runs: []engineObservationRun{expecting(tsAgreementRun, "exit of b@0")}},
	{name: "engine growth from the context not counted as a reuse", file: "internal/runtime/state/runtime.go",
		old: "\t\tp.Stats.Reused++\n\t}\n\tp.recordJumps(g)", new: "\t}\n\tp.recordJumps(g)",
		runs: []engineObservationRun{expecting(agreementRun, "engine Document evaluated")}},
	{name: "engine growth that evaluates counted as a reuse", file: "internal/runtime/state/context_grow.go",
		old: "\tg.evaluated = true\n", new: "",
		runs: []engineObservationRun{expecting(agreementRun, "engine Document evaluated")}},
	// A TypeScript package with a Document and a stream marks the rules that a Document memoizes
	// (Rule.docMemo); a stream that memoized them too would differ from the engine only in such a package.
	{name: "typescript stream memoizes what a Document memoizes", file: "internal/backend/codegen/typescript/lib/lib.ts",
		old:  "    const v = !(r.memo && !this.insertsRule(r)) && !r.leader || this.firstCall(r) ? yield* this.callUnmemoizedGen(r, min)",
		new:  "    const v = !(r.memo && !this.insertsRule(r)) && !r.docMemo && !r.leader || this.firstCall(r) ? yield* this.callUnmemoizedGen(r, min)",
		runs: []engineObservationRun{expecting(tsAgreementRun, `left recursive elements "1+2;3;" bytes=false stream closure: exit of t@0`)}},
	{name: "typescript library control", file: "internal/backend/codegen/typescript/lib/trace.ts",
		old: "  release(): void {\n", new: "  release(): void {\n    void 0;\n",
		runs: []engineObservationRun{tsAgreementRun, tsOptionsRun}},
	// The control changes nothing that the tests observe: they must pass with it, so that what makes the
	// other mutants fail is their change, not the overlay.
	{name: "control", file: "internal/runtime/state/trace.go",
		old: "\tt.exp, t.val, t.valued = nil, nil, false\n", new: "\tt.exp, t.val, t.valued = nil, nil, false\n\t_ = t\n",
		runs: []engineObservationRun{agreementRun, discardRun, engineOptionsRun, libOptionsRun, engineDocumentRun}},
	{name: "library control", file: "pkg/runtime/libgo/trace.go",
		old: "\tx := new(observeExtras)\n", new: "\tx := new(observeExtras)\n\t_ = x\n",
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
			path := filepath.Join(root, filepath.FromSlash(m.file))
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(string(src), m.old) != 1 {
				t.Fatalf("%q occurs %d times in %s", m.old, strings.Count(string(src), m.old), m.file)
			}
			dir := t.TempDir()
			mutated := filepath.Join(dir, filepath.Base(path))
			if err := os.WriteFile(mutated, []byte(strings.Replace(string(src), m.old, m.new, 1)), 0o644); err != nil {
				t.Fatal(err)
			}
			replace := map[string]string{path: mutated}
			ts := strings.HasPrefix(m.file, "internal/backend/codegen/typescript/lib/")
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
				if strings.HasPrefix(m.file, "pkg/runtime/libgo/") {
					patch, _ := json.Marshal(struct{ File, Old, New string }{m.file, m.old, m.new})
					cmd.Env = append(cmd.Env, codegentest.GoLibPatchEnv+"="+string(patch))
				}
				if ts {
					patch, _ := json.Marshal(struct{ File, Old, New string }{m.file, m.old, m.new})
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
