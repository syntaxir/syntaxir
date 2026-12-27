//go:build sxir_long

package print_test

import (
	"strings"
	"testing"
)

// TestGeneratedStreamMemoryWindowMutants is the negative control of TestGeneratedStreamMemoryWindow:
// a library whose streams keep counting what the records they drop held, or that drop nothing, or whose
// growths keep counting the insertions of the seeds they no longer hold, fails it on the cases that
// hold such records or seeds. The library derives the count of seed insertions from the growths in
// progress, so it has no line whose removal keeps a seed counted: the two growth mutants are
// detection controls that inject a charge of the replaced or last seed into the count that stays for
// the whole stream (memKept), which the cases must see grow with the stream.
func TestGeneratedStreamMemoryWindowMutants(t *testing.T) {
	t.Parallel()
	for _, m := range []struct{ name, file, old, new, want string }{
		{"the expectations of dropped skip records stay counted", "skip_records.go", "\ts.expBytes -= r.countedBytes()\n", "", "skip records limited:"},
		{"the buffers of dropped run-site records stay counted", "skip_walks.go", "\treturn steps + p.recountSkipBytes()\n", "\treturn steps\n", "run sites:"},
		{"a stream never drops its records", "stream_exec.go", "\t\tp.streamDropRecords(pos)\n", "", "skip records limited:"},
		{"a stream never drops its insertions", "stream_exec.go", "\t\tp.commitMissing(pos)\n", "", "missing:"},
		{"a growth keeps counting the seeds it replaced", "context_memo.go", "\tp.gamma[g.gi].inl = ctxResult{", "\tp.memKept += uint64(len(p.gamma[g.gi].inl.ins)) * missingTokenBytes\n\tp.gamma[g.gi].inl = ctxResult{", "missing left recursion:"},
		{"a growth keeps counting its last seed", "context_memo.go", "\tclear(p.gamma[g.gi:]) // release the seeds\n", "\tp.memKept += uint64(len(best.ins)) * missingTokenBytes\n\tclear(p.gamma[g.gi:]) // release the seeds\n", "missing seed:"},
		{"a stream prunes after two windows", "stream_exec.go", "p.streamFloorBehind(pos, 1024)", "p.streamFloorBehind(pos, 2048)", "memo:"},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			bad := streamWindowGo(t, func(name, src string) string {
				if name != m.file {
					return src
				}
				if strings.Count(src, m.old) != 1 {
					t.Fatalf("%s has %d copies of %q, not one", m.file, strings.Count(src, m.old), m.old)
				}
				return strings.Replace(src, m.old, m.new, 1)
			})
			if !strings.Contains(strings.Join(bad, "\n"), m.want) {
				t.Fatalf("the mutant breaks no %q case:\n%s", m.want, strings.Join(bad, "\n"))
			}
		})
	}
}
