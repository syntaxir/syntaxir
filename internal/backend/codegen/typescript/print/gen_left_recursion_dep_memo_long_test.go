//go:build sxir_long

package print_test

import (
	"strings"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// depMemoTSMutations are the changes of the TypeScript library for the negative controls of
// TestGeneratedTSLeftRecursionDependencyMemoControls, each a list of replacements: a reuse that
// does not compare the identities of the seeds read, that does not check observations, a result in
// the memo reused whatever its present set, equal step results given the same identity without
// comparing them, a jump that uses observations whose outcomes read the growing seed, a reused
// result that replays the seeds its observations read where it was made, and one that passes on only
// those seeds of its observations with current identities, a result with more dependencies than a
// key holds that is not stored, one identity for every present set of leaders without bits, and the state of a
// growth reused at its index of gamma (ts-growth-in-place) that keeps the start of its context, its context, its
// leader, or the steps of its last run of jumps from the growth before.
var depMemoTSMutations = map[string][][2]string{
	"seed identities": {
		{"k += this.gamma[i]!.id + \",\";\n", "k += \"0,\";\n"},
		{"if (d.kind === depSeed) k += d.val + \",\";\n", "if (d.kind === depSeed) k += \"0,\";\n"},
	},
	"observations": {
		{"const v = this.obsValue(pos, gp, present, o);\n        if (v === obsNone) {\n", "const v = o * 0 - 2;\n        if (v === obsNone) {\n"},
		{"if (d.kind === depObs) k += d.val + \",\";\n", "if (d.kind === depObs) k += \"-2,\";\n"},
		{"if (o.v !== d.val || !o.free) {", "if (false) {"},
	},
	"present growths": {
		{"return !c.ctx || (c.present & ~present) === 0;\n", "return true;\n"},
	},
	"canonical seeds": {
		{"if ((!this.rangeKept() || c.e.examined === e.examined && c.e.from === e.from) && c.e.errs === null && this.nodesEqual(", "if (true || this.nodesEqual("},
	},
	"jumps over observations of the growing seed": {
		{"if (o.v !== d.val || !o.free) {", "if (o.v !== d.val) {"},
	},
	"replayed observations": {
		{"buf.push({ kind: d.kind, idx: i, d: depth, val: this.gamma[i]!.id });", "buf.push({ kind: d.kind, idx: i, d: depth, val: d.val });"},
		{"this.replayObs(buf, pos, gp, present, d.site, depth);\n", "\n"},
	},
	"observations replayed in the current context": {
		{"this.replayObs(buf, pos, gp, present, d.site, depth);\n", "\n"},
	},
	"dependency cap": {
		{"      if (d.kind === depSeed) {\n        seeds.push(d.rule, d.min);", "      if (seeds.length / 2 + obs.length === 6) {\n        return;\n      }\n      if (d.kind === depSeed) {\n        seeds.push(d.rule, d.min);"},
	},
	"reused growth state keeps the start of its context": {
		{"      g.gp = gp;\n", ""},
	},
	"reused growth state stays in a context": {
		{"      g.ctx = false;\n", ""},
	},
	"reused growth state keeps its leader": {
		{"      g.rule = r.id;\n", ""},
	},
	"growth keeps the run of its last jumps": {
		{"    }\n    truncate(g.run, 0);\n  }", "    }\n  }"},
	},
	"wide present identity": {
		{"return -this.intern(\"p\" + w.join(\",\"));", "return -1 - 0 * this.intern(\"p\" + w.join(\",\"));"},
	},
}

// TestGeneratedTSLeftRecursionDependencyMemoControls checks that the grammars of
// TestGeneratedTSLeftRecursionDependencyMemo detect, in generated TypeScript parsers, each check of
// the dependency memo: with the check broken, some result differs from those of the library as it
// is.
func TestGeneratedTSLeftRecursionDependencyMemoControls(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	node := tooltest.RequireNode(t)
	cases := depMemoTSCases(t, 120)
	opts := common.GenOptions{SourceInfo: true}
	// The parsers are generated once; each mutation of their library runs as a parallel subtest.
	bundles := codegentest.TSBundles(t, cases, opts)
	want, took, stopped := codegentest.TSOutputsWithin(t, node, cases, bundles, nil, 0)
	if stopped {
		t.Fatal("the library as it is did not end before the test's deadline")
	}
	// A mutation may make the parsers exponential (the dependency cap does), so each mutated run
	// is bounded by depMemoMutantLimit and a run stopped at the bound counts as a difference.
	limit := depMemoMutantLimit(took)
	t.Logf("the library as it is ran %v; each mutation runs at most %v", took, limit)
	for name, reps := range depMemoTSMutations {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, _, stopped := codegentest.TSOutputsWithin(t, node, cases, bundles, func(src string) string {
				for _, r := range reps {
					if strings.Count(src, r[0]) != 1 {
						t.Fatalf("mutation %s: %q is not in the library once", name, r[0])
					}
					src = strings.Replace(src, r[0], r[1], 1)
				}
				return src
			}, limit)
			switch {
			case stopped:
				t.Logf("%s: detected: the run did not end within %v", name, limit)
			case got == want:
				t.Errorf("%s: the mutation went undetected", name)
			}
		})
	}
}

// depMemoMutantLimit bounds the run of a mutated library of the dependency memo controls, given
// how long the library as it is took on the same inputs: far more than the slowdown that a
// loaded machine causes, and far less than an exponential run takes.
func depMemoMutantLimit(took time.Duration) time.Duration {
	return time.Minute + 20*took
}
