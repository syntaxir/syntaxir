package print_test

import (
	"encoding/json"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// tsStreamScanHolder records, on a stream under a memory limit, a walk of a scan site at 30, with
// elements if ELEMS is set, commits values and prunes before and after the record. It prints the
// bytes that each prune returns.
const tsStreamScanHolder = `
import { createStream } from "./parser.ts";

const { stream, error } = createStream({ limits: { memory: 1 << 30 } });
if (stream === null) throw error;
const p = (stream as any).p;
const c = p.control;
p.scanStore(0, 30, { end: 100, count: 70, examined: 0, kids: ELEMS ? [null] : null });
c.mem += 1000;
p.values = 1000;
p.streamRelease();
const out: number[] = [];
for (const pos of [20, 31]) {
  const before = c.mem;
  p.memoPrune(pos);
  out.push(before - c.mem);
}
console.log(JSON.stringify(out));
`

// TestStreamScanRecordWithElementsIsHolder checks on a generated TypeScript stream that a prune keeps
// the values of a commit counted while a scan record with elements remains, which may reference them
// (spec/runtime/streaming.md, Memory), and that a record without elements holds nothing.
func TestStreamScanRecordWithElementsIsHolder(t *testing.T) {
	t.Parallel()
	// The grammar has scan sites, so that the parser keeps scanStore.
	g, err := parseTest("@start\nrule main = item* #stream !.\nrule item = [b] [^<]* \"<\" w:[a-z]+ \"!\" / [0-9] [^>]* \">\" v:[A-Z]+ \"!\" / [a-zA-Z0-9<>.]\n")
	if err != nil {
		t.Fatal(err)
	}
	run := func(elems, mutant bool) []int {
		gen := func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
			b, err := codegentest.GenerateTSStreamBundle(g, o)
			if !mutant {
				return b, err
			}
			return []byte(replaceOnce(t, string(b), "if (rec.kids !== null && start > this.memoHigh) this.memoHigh = start;\n", "")), err
		}
		script := strings.ReplaceAll(tsStreamScanHolder, "ELEMS", map[bool]string{false: "false", true: "true"}[elems])
		var returned []int
		out := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, gen)
		if err := json.Unmarshal([]byte(out), &returned); err != nil || len(returned) != 2 {
			t.Fatalf("output %q: %v", out, err)
		}
		return returned
	}
	if got := run(false, false); got[0] != 1000 || got[1] != 0 {
		t.Errorf("without elements the prunes return %v bytes, want [1000 0]", got)
	}
	if got := run(true, false); got[0] != 0 || got[1] != 1000 {
		t.Errorf("with elements the prunes return %v bytes, want [0 1000]", got)
	}
	if got := run(true, true); got[0] != 1000 {
		t.Errorf("the mutant returns %v bytes, want the values at the first prune", got)
	}
}
