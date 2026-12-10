package engine

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	checkpkg "syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

const memoizedStream = `rule main = item* #stream $$
rule item = word "," word "\n"
rule word = letter+ #atomic
rule letter = [a-z]`

const leftRecursiveStream = `rule main = item* #stream $$
rule item = word "," word "\n"
rule word = word letter / letter
rule letter = [a-z]`

func TestMemoizedStreamMemoryIsBounded(t *testing.T) {
	for _, src := range []string{memoizedStream, leftRecursiveStream} {
		prog := mustCompile(t, src)
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
				var at [2]uint64
				count := 0
				err := prog.ParseStreamWith("main", &lineReader{line: "abc,abc\n", n: 60000}, func(value.Node) error {
					count++
					if count == 20000 || count == 60000 {
						var ms runtime.MemStats
						runtime.GC()
						runtime.ReadMemStats(&ms)
						at[count/60000] = ms.HeapAlloc
					}
					return nil
				}, ParseOptions{Backend: backend, Unit: unit})
				if err != nil || count != 60000 {
					t.Fatalf("%s/%s: emitted %d, error %v", backend, unit, count, err)
				}
				if grown := int64(at[1]) - int64(at[0]); grown > 4<<20 {
					t.Errorf("%s/%s: live heap grew %d KiB", backend, unit, grown>>10)
				}
				t.Logf("stream %s/%s: live heap %d -> %d bytes", backend, unit, at[0], at[1])
			}
		}
	}
}

func TestDocumentReplacedMemoMemoryIsBounded(t *testing.T) {
	prog := mustCompile(t, `rule main = .* #atomic $$`)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
			doc, err := prog.NewDocumentWith("main", strings.Repeat("a", 10000), ParseOptions{Backend: backend, Unit: unit})
			if err != nil {
				t.Fatal(err)
			}
			var at [2]uint64
			for i := 0; i <= 300; i++ {
				if err := doc.Edit(0, 1, string(rune('a'+i%2))); err != nil {
					t.Fatal(err)
				}
				if _, err := doc.Parse(); err != nil {
					t.Fatal(err)
				}
				if i == 20 || i == 300 {
					var ms runtime.MemStats
					runtime.GC()
					runtime.ReadMemStats(&ms)
					at[i/300] = ms.HeapAlloc
				}
			}
			if grown := int64(at[1]) - int64(at[0]); grown > 4<<20 {
				t.Errorf("%s/%s: live heap grew %d KiB across edits", backend, unit, grown>>10)
			}
			t.Logf("Document %s/%s: live heap %d -> %d bytes", backend, unit, at[0], at[1])
			runtime.KeepAlive(doc)
		}
	}
}

func TestMemoPruneKeepsActiveSeed(t *testing.T) {
	t.Parallel()
	table := state.NewMemoTable()
	seed := table.Alloc()
	*seed = state.MemoEntry{Growing: true, Node: nodes.Ptr(valueimpl.NewString(nil, 0, 0, "active", 0))}
	table.Put(state.MemoKey{Rule: 1}, seed)
	completed := table.Alloc()
	*completed = state.MemoEntry{Node: nodes.Ptr(valueimpl.NewString(nil, 0, 0, "retired", 0))}
	table.Put(state.MemoKey{Rule: 2}, completed)
	table.Prune(1)
	if seed.Node == nil || nodes.D(seed.Node).Text() != "active" || !seed.Growing {
		t.Fatal("pruning overwrote a stack-owned growth seed")
	}
	if table.Len() != 0 {
		t.Fatal("pruned entries remain in the lookup table")
	}
	if next := table.Alloc(); next == seed || next.Node != nil || next.EnvKey() != nil || next.Exps() != nil {
		t.Fatal("allocation reused an active seed or retained a retired result")
	}
	table.Reset(state.NewKeepBudget())
	if len(table.Chunks) == 0 {
		t.Fatal("small memo was not kept")
	}
	if next := table.Alloc(); next.Node != nil || next.Next != nil {
		t.Fatal("reset left stale slab/free-list references")
	}
}

// BenchmarkMemoLifecycle measures the same workloads before and after memo
// retirement changes; input construction and grammar compilation are excluded.
func BenchmarkMemoLifecycle(b *testing.B) {
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, c := range []struct{ name, src, line string }{
			{"Stream", memoizedStream, "abc,abc\n"},
			{"StreamLeftRec", leftRecursiveStream, "abc,abc\n"},
		} {
			b.Run(fmt.Sprintf("%s/%s", c.name, backend), func(b *testing.B) {
				g, err := parseTest(c.src)
				if err != nil {
					b.Fatal(err)
				}
				prog, err := Compile(g, checkpkg.Options{})
				if err != nil {
					b.Fatal(err)
				}
				// Prepare lazy VM compilation outside the timed interval.
				if _, err := prog.rule(backend, "main", state.Inlined, nil); err != nil {
					b.Fatal(err)
				}
				b.SetBytes(int64(len(c.line) * 10000))
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if err := prog.ParseStreamWith("main", &lineReader{line: c.line, n: 10000}, func(value.Node) error { return nil }, ParseOptions{Backend: backend}); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
