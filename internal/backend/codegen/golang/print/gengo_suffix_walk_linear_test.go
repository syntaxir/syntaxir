package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestSuffixWalkMaterializesLinearly checks the typed suffix walk: a failed walk over the rest
// of the run must not materialize its list, so the children that the parse materializes stay linear
// in n. The broken copy, which materializes each list at the walk's end, must fail that check.
func TestSuffixWalkMaterializesLinearly(t *testing.T) {
	t.Parallel()
	passed, out := codegentest.SuffixWalkLinear(t)
	if !passed {
		t.Fatalf("the suffix walk is not linear on the library:\n%s", out)
	}
	if !strings.Contains(out, "suffix walk n=") {
		t.Fatalf("the suffix walk test printed no sizes:\n%s", out)
	}
}

// TestSuffixWalkPlainMaterializesLinearly checks the suffix walk on the typed plain parser (ParseValue, no
// Document), where the walks' lists are placed (the placed branch of the library runs at every size).
func TestSuffixWalkPlainMaterializesLinearly(t *testing.T) {
	t.Parallel()
	passed, out := codegentest.SuffixWalkPlainLinear(t)
	if !passed {
		t.Fatalf("the plain suffix walk is not linear on the library:\n%s", out)
	}
	if !strings.Contains(out, "suffix walk plain n=") {
		t.Fatalf("the plain suffix walk test printed no sizes:\n%s", out)
	}
}

// TestSuffixWalkBrokenCopyIsQuadratic checks that the check of TestSuffixWalkPlainMaterializesLinearly is
// not vacuous: with each list materialized at its walk's end, the same parse must fail as not linear. The
// control runs on the plain parser, because the Document parse of this grammar never places a list (its
// walks are resumed), so a broken placed branch could not fail it.
func TestSuffixWalkBrokenCopyIsQuadratic(t *testing.T) {
	t.Setenv(codegentest.GoLibPatchEnv, codegentest.MaterializeAtWalkEndSpec())
	passed, out := codegentest.SuffixWalkPlainLinear(t)
	if passed {
		t.Fatalf("the broken copy passed the linearity check; the check proves nothing:\n%s", out)
	}
	if !strings.Contains(out, "not linear") && !strings.Contains(out, "materialized") {
		t.Fatalf("the broken copy failed for another reason than its cost:\n%s", out)
	}
}

// TestFailedBranchMaterializesNothing checks that a walk which exists only inside a failed branch
// materializes no child: the parse of s^n "x" takes its second branch by span.
func TestFailedBranchMaterializesNothing(t *testing.T) {
	t.Parallel()
	passed, out := codegentest.FailedBranchCheck(t)
	if !passed {
		t.Fatalf("the failed branch materializes children on the library:\n%s", out)
	}
}

// TestFailedBranchPlainMaterializesNothing checks the failed-branch case on the typed plain parser, whose failed walk
// places no list. TestFailedValuesMaterializeNothing is the case of failed walks that place their lists.
func TestFailedBranchPlainMaterializesNothing(t *testing.T) {
	t.Parallel()
	passed, out := codegentest.FailedBranchPlainCheck(t)
	if !passed {
		t.Fatalf("the plain failed branch materializes children on the library:\n%s", out)
	}
}

// TestFailedValuesMaterializeNothing checks that the failed alternatives of FailedValuesGrammar, whose walks
// build values before they fail, materialize none of them on the typed plain parser.
func TestFailedValuesMaterializeNothing(t *testing.T) {
	t.Parallel()
	passed, out := codegentest.FailedValuesCheck(t)
	if !passed {
		t.Fatalf("the failed alternatives materialize children on the library:\n%s", out)
	}
}

// TestFailedBranchBrokenCopyRejected checks that TestFailedValuesMaterializeNothing is not vacuous: with the failed
// alternatives' lists materialized at their placement, the check must reject the parse with the count
// (not with a missing placement, which would show the control cannot fire).
func TestFailedBranchBrokenCopyRejected(t *testing.T) {
	t.Setenv(codegentest.GoLibPatchEnv, codegentest.MaterializeAtWalkEndSpec())
	passed, out := codegentest.FailedValuesCheck(t)
	if passed {
		t.Fatalf("the broken copy passed the failed-values check; the check proves nothing:\n%s", out)
	}
	if strings.Contains(out, "placed no list") {
		t.Fatalf("the control did not reach the placed branch:\n%s", out)
	}
	if !strings.Contains(out, "must be 0") {
		t.Fatalf("the broken copy failed for another reason than its materialization:\n%s", out)
	}
}

// TestWalkAllocatesLinearly checks the work of walks that take each other's records apart from their units, which a
// copy that counts none leaves linear: the bytes that a generated parser allocates grow linearly in the input. A
// library whose walks copy their suffixes without a charge must fail the check.
func TestWalkAllocatesLinearly(t *testing.T) {
	for _, c := range []struct {
		name, grammar string
		typed         bool
	}{
		{"kept walks/nodes", codegentest.KeptWalkGrammar, false},
		{"kept walks/typed", codegentest.KeptWalkGrammar, true},
		{"failed groups/nodes", codegentest.FailedGroupsGrammar, false},
		{"failed groups/typed", codegentest.FailedGroupsGrammar, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if passed, out := codegentest.WalkBytesCheck(t, c.grammar, c.typed); !passed {
				t.Fatalf("the walks copy their suffixes:\n%s", out)
			}
			t.Setenv(codegentest.GoLibPatchEnv, codegentest.CopyWalkSuffixSpec(c.typed))
			passed, out := codegentest.WalkBytesCheck(t, c.grammar, c.typed)
			if passed {
				t.Fatalf("the library that copies the suffixes passed; the check proves nothing:\n%s", out)
			}
			if !strings.Contains(out, "not linear in n") {
				t.Fatalf("the library that copies the suffixes failed for another reason than its cost:\n%s", out)
			}
		})
	}
}
