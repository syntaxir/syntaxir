package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestSuffixWalkMaterializesLinearly checks the typed suffix walk (#397): a failed walk over the rest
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

// TestSuffixWalkBrokenCopyIsQuadratic checks that the check of TestSuffixWalkMaterializesLinearly is
// not vacuous: with each list materialized at its walk's end, the same parse must fail as not linear.
func TestSuffixWalkBrokenCopyIsQuadratic(t *testing.T) {
	t.Setenv(codegentest.GoLibPatchEnv, codegentest.MaterializeAtWalkEndSpec())
	passed, out := codegentest.SuffixWalkLinear(t)
	if passed {
		t.Fatalf("the broken copy passed the linearity check; the check proves nothing:\n%s", out)
	}
	if !strings.Contains(out, "not linear") {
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

// TestFailedBranchBrokenCopyRejected checks that the failed-branch case is not vacuous: the broken copy
// materializes the failed walk's list at its end, and the check must reject it.
func TestFailedBranchBrokenCopyRejected(t *testing.T) {
	t.Setenv(codegentest.GoLibPatchEnv, codegentest.MaterializeAtWalkEndSpec())
	passed, out := codegentest.FailedBranchCheck(t)
	if passed {
		t.Fatalf("the broken copy passed the failed-branch check:\n%s", out)
	}
	if !strings.Contains(out, "must be 0") {
		t.Fatalf("the broken copy failed for another reason than its materialization:\n%s", out)
	}
}
