//go:build sxir_long

package print_test

import "testing"

// TestCorePipelineVerifiesEveryPassLong runs the Core pipeline check of TestCorePipelineVerifiesEveryPass in
// the forms that the default tier leaves out (corePipelineLong): the lean forms, the boxed and the
// without-optimization forms, and the document form without limit controls.
func TestCorePipelineVerifiesEveryPassLong(t *testing.T) {
	t.Parallel()
	verifyCorePipeline(t, corePipelineLong)
}
