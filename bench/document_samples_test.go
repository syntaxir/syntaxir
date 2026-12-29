package bench

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"runtime/metrics"
	"strconv"
	"testing"
	"time"
)

// The edit latency of BenchmarkDocumentEdit, edit by edit, for percentiles that can be cited. A
// percentile of one run rests on few edits, and on different ones in every run, and it falls between
// the edits that a collection touches and the others. A harness therefore replays one list of edits
// in several processes, and computes the percentiles over the samples of all of them.

// documentWarmup is the number of edits replayed before the measured ones, to reach the heap of a
// Document that has been edited for a while. They are the trace's edits after documentTraceLen, so
// that no measured edit repeats one of them; it is even, as the length-changing trace needs.
const documentWarmup = 256

// editSample is one edit and the parse after it.
type editSample struct {
	took      time.Duration
	collected bool // a collection ended during it
}

// BenchmarkDocumentEditSamples writes one sample per edit of BenchmarkDocumentEdit's traces on the
// generated parsers to the file that SXIR_EDIT_SAMPLES names, and is skipped without it. Run one
// row per process with a fixed number of edits, such as -benchtime=4096x, so that every process
// times the same edits:
//
//	SXIR_EDIT_SAMPLES=/tmp/s.txt go test -run '^$' -benchtime=4096x \
//		-bench '^BenchmarkDocumentEditSamples$/^CSV$/^same-length$/^generated$' ./bench
//
// SXIR_EDIT_PHASE, a number in [0, 1), moves the start of the timed edits to that share of a cycle
// of the collector (shiftPhase). The processes of a harness take different phases, so that their
// collections fall on different edits.
//
// The file holds a line "NANOSECONDS COLLECTED" per edit, in the order of the trace.
func BenchmarkDocumentEditSamples(b *testing.B) {
	path := os.Getenv("SXIR_EDIT_SAMPLES")
	if path == "" {
		b.Skip("SXIR_EDIT_SAMPLES names no file for the samples")
	}
	phase := 0.0
	if v := os.Getenv("SXIR_EDIT_PHASE"); v != "" {
		var err error
		if phase, err = strconv.ParseFloat(v, 64); err != nil || !(phase >= 0 && phase < 1) {
			b.Fatalf("SXIR_EDIT_PHASE=%q, want a number in [0, 1)", v)
		}
	}
	for i := range docGrammars {
		g := &docGrammars[i]
		b.Run(g.name, func(b *testing.B) {
			input := g.input(documentLines)
			for _, kind := range []struct {
				name           string
				lengthChanging bool
			}{{"same-length", false}, {"length-changing", true}} {
				b.Run(kind.name, func(b *testing.B) {
					trace := documentTrace(g, input, kind.lengthChanging, documentTraceLen+documentWarmup)
					for _, target := range g.generated {
						b.Run(target.name, func(b *testing.B) {
							samples := sampleEdits(b, target, input, trace[documentTraceLen:], trace[:documentTraceLen], phase)
							if err := writeEditSamples(path, samples); err != nil {
								b.Fatal(err)
							}
						})
					}
				})
			}
		})
	}
}

// garbage keeps the allocations of shiftPhase from being removed.
var garbage []byte

// shiftPhase allocates, and drops, the share phase of the bytes between two collections: the live
// heap's distance from the heap goal. A collection then comes that much earlier among the edits
// that follow. The state of the Document and the edits stay what they are.
func shiftPhase(phase float64) {
	heap := []metrics.Sample{{Name: "/gc/heap/goal:bytes"}, {Name: "/gc/heap/live:bytes"}}
	metrics.Read(heap)
	goal, live := heap[0].Value.Uint64(), heap[1].Value.Uint64()
	const chunk = 64 << 10
	for n := uint64(phase * float64(goal-min(live, goal))); n >= chunk; n -= chunk {
		garbage = make([]byte, chunk)
	}
	garbage = nil
}

// sampleEdits opens target on input, replays warmup, shifts the collector's phase, and returns a
// sample of each edit of the loop, which cycles through trace.
func sampleEdits(b *testing.B, target docTarget, input string, warmup, trace []docEdit, phase float64) []editSample {
	doc, err := target.open(input)
	if err != nil {
		b.Fatal(err)
	}
	apply := func(e docEdit) {
		if err := doc.edit(e.start, e.end, e.text); err != nil {
			b.Fatal(err)
		}
		if _, err := doc.parse(); err != nil {
			b.Fatal(err)
		}
	}
	if _, err := doc.parse(); err != nil {
		b.Fatal(err)
	}
	runtime.GC()
	for _, e := range warmup {
		apply(e)
	}
	shiftPhase(phase)
	// Room for the samples of any citable run, so that recording allocates nothing in the loop.
	samples := make([]editSample, 0, 1<<16)
	cycles := []metrics.Sample{{Name: "/gc/cycles/total:gc-cycles"}}
	metrics.Read(cycles)
	last := cycles[0].Value.Uint64()
	n := 0
	for b.Loop() {
		e := trace[n%len(trace)]
		n++
		start := time.Now()
		apply(e)
		took := time.Since(start)
		metrics.Read(cycles)
		now := cycles[0].Value.Uint64()
		if len(samples) == cap(samples) {
			b.Fatalf("more than %d edits: set the number with -benchtime=Nx", cap(samples))
		}
		samples = append(samples, editSample{took, now != last})
		last = now
	}
	return samples
}

// writeEditSamples writes the samples to path, replacing it.
func writeEditSamples(path string, samples []editSample) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	for _, s := range samples {
		collected := 0
		if s.collected {
			collected = 1
		}
		fmt.Fprintln(w, strconv.FormatInt(int64(s.took), 10), collected)
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
