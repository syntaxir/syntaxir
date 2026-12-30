package print_test

import (
	"runtime"
	"sync"
	"testing"
	"time"
	"weak"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
)

// weakCache shares a value that is costly to build among the tests that run at the same time, and
// keeps it no longer than the last of them: a test that gets the value holds it until it ends, and the
// cache holds it only weakly, so that a value no test holds is collected and a later test builds it
// anew. A package-level cache that held its values strongly would keep them for the whole run of the
// test binary, which its memory reservation would then have to cover.
type weakCache[T any] struct {
	mu sync.Mutex
	m  map[string]weak.Pointer[T]
}

// get returns the value of the key, built by build when no running test holds it, and keeps it alive
// until t ends. The calls that come while it is built wait for it.
func (c *weakCache[T]) get(t testing.TB, key string, build func() *T) *T {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	v := c.m[key].Value()
	if v == nil {
		v = build()
		if c.m == nil {
			c.m = map[string]weak.Pointer[T]{}
		}
		c.m[key] = weak.Make(v)
	}
	// The cleanup drops the value. The testing package keeps the functions of the cleanups that ran, and
	// the T of a parallel test, until the parent test ends, which for a top-level test is the whole run.
	held := v
	t.Cleanup(func() { runtime.KeepAlive(held); held = nil })
	return v
}

// collected runs the collector until gone reports true, and reports whether it did within a bound.
func collected(gone func() bool) bool {
	for range 100 {
		runtime.GC()
		if gone() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// A weakCache value is shared while a test holds it and built anew once no test does: the cache
// itself keeps nothing alive.
func TestWeakCacheSharesAValueOnlyWhileATestHoldsIt(t *testing.T) {
	t.Parallel()
	type value struct{ b [64]byte }
	var c weakCache[value]
	builds := 0
	build := func() *value { builds++; return new(value) }
	var held weak.Pointer[value]
	t.Run("held", func(t *testing.T) {
		v := c.get(t, "k", build)
		if w := c.get(t, "k", build); w != v || builds != 1 {
			t.Fatalf("a second get while the value is held built it again (builds %d)", builds)
		}
		held = weak.Make(v)
	})
	if !collected(func() bool { return held.Value() == nil }) {
		t.Fatal("the cache keeps the value alive after the last test that held it ended")
	}
	t.Run("again", func(t *testing.T) {
		c.get(t, "k", build)
		if builds != 2 {
			t.Fatalf("builds %d after the value was collected, want 2", builds)
		}
	})
	// The T of a parallel test lives until its parent ends, and the value must not: the cleanup of the
	// parent runs after the parallel test and before the parent lets it go.
	t.Run("parallel", func(t *testing.T) {
		var held weak.Pointer[value]
		t.Cleanup(func() {
			if !collected(func() bool { return held.Value() == nil }) {
				t.Error("the value stays alive after the parallel test that held it ended")
			}
		})
		t.Run("held", func(t *testing.T) {
			t.Parallel()
			held = weak.Make(c.get(t, "p", build))
		})
	})
}

// The record table of coreGenerate keeps no generator alive: once a test lets a generator go, it is
// collected and its record leaves the table.
func TestFlowRecordsLetTheirGeneratorsGo(t *testing.T) {
	t.Parallel()
	gen, ok := coreGenerate("rule main = \"a\" [0-9]* $$\n", common.GenOptions{Types: true, TypedOnly: true})
	if !ok {
		t.Fatal("the grammar does not generate")
	}
	if flowRecordOf(gen) == nil {
		t.Fatal("coreGenerate recorded no record of the generation")
	}
	k := weak.Make(gen)
	gen = nil
	if !collected(func() bool { _, in := flowRecords.Load(k); return k.Value() == nil && !in }) {
		_, in := flowRecords.Load(k)
		t.Fatalf("the generator stays alive (%t) or its record stays in the table (%t) after the test let it go", k.Value() != nil, in)
	}
}
