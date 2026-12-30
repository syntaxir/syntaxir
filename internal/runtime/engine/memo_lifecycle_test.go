package engine

import (
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"

	checkpkg "syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/statetest"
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
	prog := mustCompile(t, `rule main = expr $$

rule expr = expr "a" / "a"`)
	p := state.AcquirePooledParser(&prog.sharedProgram)
	key := state.MemoKey{Rule: prog.ByName["expr"].ID}
	g := p.GrowBegin(key, inlinedRules(t, prog)[prog.ByName["expr"].ID])
	seed, before := g.Best, *g.Best
	retired := nodes.Ptr(valueimpl.NewString(nil, 0, 0, "retired", 0))
	table := p.Memo
	table.Store(state.MemoStored{Key: state.MemoKey{Rule: 100}, CtxResult: state.CtxResult{Node: retired, Exps: []state.ExpID{1, 2}}})
	holders := table.Holders(retired)
	table.Prune(1)
	if now, ok := p.GrowingSeed(key); !ok || now != seed || !reflect.DeepEqual(*seed, before) {
		t.Fatal("pruning overwrote the seed of a growth in progress")
	}
	if live, free := table.Counts(); live != 0 || free != 1 {
		t.Fatalf("the pruned memo holds %d entries and %d retired ones, want 0 and 1", live, free)
	}
	statetest.RequireMemoCleared(t, holders)
	next := state.MemoStored{Key: state.MemoKey{Rule: 101, Pos: 1}, CtxResult: state.CtxResult{Ok: true, End: 1, From: 1, Examined: 1, Far: 1}}
	table.Store(next)
	if got, _ := table.Load(next.Key); !reflect.DeepEqual(got, next) {
		t.Fatalf("the entry stored after a prune reads %+v, want %+v", got, next)
	}
	table.Reset(state.NewKeepBudget())
	if live, free := table.Counts(); live != 0 || free != 0 || table.StorageBytes() == 0 {
		t.Fatalf("the reset memo holds %d entries, %d retired ones and %d bytes", live, free, table.StorageBytes())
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
