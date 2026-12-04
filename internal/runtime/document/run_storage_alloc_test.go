//go:build !sxir_budget_controls_reference

package document_test

import (
	"runtime"
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
)

// runStorageObjects returns the objects that the allocations made since before were attributed to, by
// the functions that hold the new elements and the state of the runs of a parse: those that add an
// element to a run, start a run or take the state of a run in a machine. It reads the allocation profile
// of the process, which has one record for each call stack that allocated; before is the profile that
// the measured work started from.
func runStorageObjects(before map[string]int64) int64 {
	var n int64
	for stack, objects := range allocStacks() {
		if strings.Contains(stack, "state.(*Parser).runAdd") || strings.Contains(stack, "state.(*Parser).RunStart") ||
			strings.Contains(stack, "vm.(*runSlab).take") {
			n += objects - before[stack]
		}
	}
	return n
}

// allocStacks returns the objects allocated, by call stack, as the allocation profile of the process has
// them after the last collection.
func allocStacks() map[string]int64 {
	runtime.GC()
	runtime.GC()
	var records []runtime.MemProfileRecord
	for n, ok := runtime.MemProfile(nil, true); ; n, ok = runtime.MemProfile(records, true) {
		if ok {
			records = records[:n]
			break
		}
		records = make([]runtime.MemProfileRecord, n+50)
	}
	out := map[string]int64{}
	for i := range records {
		var b strings.Builder
		frames := runtime.CallersFrames(records[i].Stack())
		for {
			f, more := frames.Next()
			b.WriteString(f.Function)
			b.WriteByte('\n')
			if !more {
				break
			}
		}
		out[b.String()] += records[i].AllocObjects
	}
	return out
}

// TestFirstParseAllocatesNoRunStoragePerRun holds the storage of the runs of a Document's first parse to
// storage shared across the parse, on every backend: the objects that the parse allocates for the new
// elements and the states of its runs grow at most with the logarithm of the input (the stack of run
// elements doubles; the machines take a chunk of states), not with the number of runs. The input has a
// run of three items on each of its lines, and one run of the lines.
func TestFirstParseAllocatesNoRunStoragePerRun(t *testing.T) {
	prog := mustCompile(t, `rule main = line* $$
rule line = item+ "\n"
rule item = [a-z] " "`)
	defer func(rate int) { runtime.MemProfileRate = rate }(runtime.MemProfileRate)
	runtime.MemProfileRate = 1
	for _, be := range []Backend{Closure, Bytecode, BytecodeIterative} {
		t.Run(be.String(), func(t *testing.T) {
			var counts []int64
			for _, lines := range []int{1000, 2000, 4000} {
				text := strings.Repeat("a b c \n", lines)
				before := allocStacks()
				d, err := prog.NewDocumentWith("main", text, ParseOptions{Backend: be})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := d.Parse(); err != nil {
					t.Fatal(err)
				}
				counts = append(counts, runStorageObjects(before))
			}
			t.Logf("run-storage objects of the first parse at 1x, 2x, 4x: %v", counts)
			if counts[1] > counts[0]+8 || counts[2] > counts[1]+8 {
				t.Fatalf("run-storage objects at 1x, 2x, 4x: %v; they grow with the number of runs", counts)
			}
		})
	}
}
