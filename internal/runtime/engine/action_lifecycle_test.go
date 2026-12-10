package engine

import (
	"errors"
	"fmt"
	"runtime"
	"testing"

	checkpkg "syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/input"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

func TestActionResultReleasesTracking(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		value any
		err   error
	}{
		{"nil", nil, nil},
		{"typed nil", (*valueimpl.Node)(nil), nil},
		{"node", nodes.Ptr(valueimpl.NewData(nil, 90, 91, valueimpl.FlagFresh)), nil},
		{"error", nil, errors.New("action failed")},
		{"boxed value", 1, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			prefix := nodes.Ptr(valueimpl.NewString(nil, 0, 0, "keep", 0))
			p := &state.Parser{Created: []*valueimpl.Node{prefix}}
			ctx := &state.EvalCtx{P: p, Cbase: 1, Start: 3, End: 4}
			var panicked any
			func() {
				defer func() { panicked = recover() }()
				n := p.ActionResult(ctx, func(*state.EvalCtx) (any, error) {
					p.Created = append(p.Created, nodes.Ptr(valueimpl.NewString(nil, 0, 0, "temporary", 0)))
					if n, ok := c.value.(*valueimpl.Node); ok && n != nil {
						p.Created = append(p.Created, n)
					}
					return c.value, c.err
				}, "test")
				if n != nil && (nodes.D(n).Start != 3 || nodes.D(n).End != 4 || nodes.D(n).Fresh()) {
					t.Errorf("returned node has wrong span/freshness: %+v", n)
				}
			}()
			wantPanic := c.err != nil
			if (panicked != nil) != wantPanic {
				t.Errorf("panic = %v, want panic %v", panicked, wantPanic)
			}
			if len(p.Created) != 1 || p.Created[0] != prefix {
				t.Fatalf("tracking prefix changed: %v", p.Created)
			}
			for _, n := range p.Created[len(p.Created):cap(p.Created)] {
				if n != nil {
					t.Fatal("tracking backing array retains a discarded node")
				}
			}
		})
	}
}

func TestNilActionStreamMemoryIsBounded(t *testing.T) {
	prog := mustCompile(t, codegentest.NilActionStream)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
			t.Run(fmt.Sprintf("%s/%s", backend, unit), func(t *testing.T) {
				p := state.NewStreamParser(&prog.sharedProgram, &lineReader{line: "a", n: 60000}, unit)
				var at [2]uint64
				count := 0
				p.Emit = func(n *valueimpl.Node) error {
					count++
					if n != nil || len(p.Created) != 0 {
						return fmt.Errorf("element %d: node %v, tracking length %d", count, n, len(p.Created))
					}
					for _, n := range p.Created[:cap(p.Created)] {
						if n != nil {
							return fmt.Errorf("element %d: stale tracking reference", count)
						}
					}
					if count == 20000 || count == 60000 {
						var ms runtime.MemStats
						runtime.GC()
						runtime.ReadMemStats(&ms)
						at[count/60000] = ms.HeapAlloc
					}
					return nil
				}
				if _, err := prog.Run(p, backend, "main"); err != nil || count != 60000 {
					t.Fatalf("emitted %d, error %v", count, err)
				}
				if growth := int64(at[1]) - int64(at[0]); growth > 4<<20 {
					t.Errorf("live heap grew %d KiB", growth>>10)
				}
				t.Logf("live heap %d -> %d bytes, tracking capacity %d", at[0], at[1], cap(p.Created))
				runtime.KeepAlive(p)
			})
		}
	}
}

func BenchmarkNilActionStream(b *testing.B) {
	g, err := parseTest(codegentest.NilActionStream)
	if err != nil {
		b.Fatal(err)
	}
	prog, err := Compile(g, checkpkg.Options{})
	if err != nil {
		b.Fatal(err)
	}
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		b.Run(backend.String(), func(b *testing.B) {
			if _, err := prog.rule(backend, "main", state.Inlined, nil); err != nil {
				b.Fatal(err)
			}
			b.SetBytes(10000)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := prog.ParseStreamWith("main", &lineReader{line: "a", n: 10000}, func(sxirvalue.Node) error { return nil }, ParseOptions{Backend: backend}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
