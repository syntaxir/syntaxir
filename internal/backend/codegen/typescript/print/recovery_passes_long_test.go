//go:build sxir_long

package print_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// recoveryCorpus returns the recovering grammars of testdata/recovery with their invalid inputs and
// the inputs that those were made from.
func recoveryCorpus(t *testing.T) []codegentest.Case {
	t.Helper()
	var cases []codegentest.Case
	for _, name := range []string{"json", "cel"} {
		dir := "../../../../../testdata/recovery"
		src, err := os.ReadFile(filepath.Join(dir, name+".sxir"))
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, name+".txt"))
		if err != nil {
			t.Fatal(err)
		}
		c := codegentest.Case{Name: name, Src: string(src)}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			var in struct{ Input, Base string }
			if err := json.Unmarshal([]byte(line), &in); err != nil {
				t.Fatal(err)
			}
			c.Inputs = append(c.Inputs, in.Input, in.Base)
		}
		cases = append(cases, c)
	}
	return cases
}

// TestGeneratedTSRecoveryPassesCorpus is TestGeneratedTSRecoveryPasses and
// TestGeneratedTSRecoveryPassesDocument on the recovery corpus.
func TestGeneratedTSRecoveryPassesCorpus(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases := recoveryCorpus(t)
	for _, opts := range []common.GenOptions{{Expectations: true}, {Expectations: true, Document: true}} {
		for _, o := range recoveryOptions {
			for _, m := range codegentest.TSParsersRecoveryMismatches(t, node, recoveryCasesFor(cases, o.missing), opts, o.missing, o.strict, nil) {
				t.Errorf("Document %v, limit %d, strict-only %v: %s", opts.Document, o.missing, o.strict, m)
			}
		}
	}
}
