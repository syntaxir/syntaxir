package bench

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"runtime/pprof"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/bench/inputs"
)

// TestDocumentHeapProbe prints the live heap of a Document after numbers of edits of the traces of
// BenchmarkDocumentEdit, with nothing of its results kept. It is a diagnostic, skipped unless
// SXIR_HEAP_PROBE names the lines of the documents. SXIR_HEAP_AT lists the numbers of edits,
// SXIR_HEAP_PROFILE names a file for the heap profile after the last one and SXIR_HEAP_DUMP a
// directory for the inputs and traces, for the TypeScript probe.
func TestDocumentHeapProbe(t *testing.T) {
	lines, err := strconv.Atoi(os.Getenv("SXIR_HEAP_PROBE"))
	if err != nil {
		t.Skip("SXIR_HEAP_PROBE names no number of lines")
	}
	var at []int
	for _, f := range strings.Split(os.Getenv("SXIR_HEAP_AT"), ",") {
		n, err := strconv.Atoi(f)
		if err != nil {
			t.Fatal(err)
		}
		at = append(at, n)
	}
	// A tight heap: the job's reservation is not far above the live heap at which the probe stops.
	defer debug.SetGCPercent(debug.SetGCPercent(20))
	const stop = 7 << 30
	jsonGrammar := docGrammar{
		name: "JSON", grammar: "../testdata/grammars/json/json.sxir",
		input:  func(lines int) string { return inputs.JSONInput(lines * 140) },
		number: regexp.MustCompile(`"x": ([0-9]+),`),
	}
	live := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	for _, g := range append(docGrammars, jsonGrammar) {
		t.Run(g.name, func(t *testing.T) {
			input := g.input(lines)
			for _, kind := range []struct {
				name           string
				lengthChanging bool
			}{{"same-length", false}, {"length-changing", true}} {
				t.Run(kind.name, func(t *testing.T) {
					trace := documentTrace(&g, input, kind.lengthChanging, documentTraceLen)
					if dir := os.Getenv("SXIR_HEAP_DUMP"); dir != "" {
						var es [][]any
						for _, e := range trace {
							es = append(es, []any{e.start, e.end, e.text})
						}
						data, err := json.Marshal(es)
						if err != nil {
							t.Fatal(err)
						}
						for name, b := range map[string][]byte{g.name + ".txt": []byte(input), g.name + "." + kind.name + ".json": data} {
							if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
								t.Fatal(err)
							}
						}
					}
					for _, target := range docTargets(t, &g) {
						t.Run(target.name, func(t *testing.T) {
							runtime.GC()
							runtime.GC()
							var before, m runtime.MemStats
							runtime.ReadMemStats(&before)
							doc, err := target.open(input)
							if err != nil {
								t.Fatal(err)
							}
							parse := func() {
								if _, err := doc.parse(); err != nil {
									t.Fatal(err)
								}
							}
							parse()
							done := 0
							for _, n := range at {
								for ; done < n; done++ {
									e := trace[done%len(trace)]
									if err := doc.edit(e.start, e.end, e.text); err != nil {
										t.Fatal(err)
									}
									parse()
									if done%16 == 15 {
										if metrics.Read(live); live[0].Value.Uint64() > stop {
											break
										}
									}
								}
								runtime.GC()
								runtime.GC()
								runtime.ReadMemStats(&m)
								fmt.Printf("probe %s/%s/%s lines=%d edits=%d live=%.1fMB document=%.1fMB\n", g.name, kind.name,
									target.name, lines, done, float64(m.HeapAlloc)/(1<<20), float64(int64(m.HeapAlloc-before.HeapAlloc))/(1<<20))
								if done < n {
									fmt.Printf("probe stopped above %d GB of live heap\n", stop>>30)
									break
								}
							}
							if path := os.Getenv("SXIR_HEAP_PROFILE"); path != "" {
								f, err := os.Create(path)
								if err != nil {
									t.Fatal(err)
								}
								defer f.Close()
								if err := pprof.Lookup("heap").WriteTo(f, 0); err != nil {
									t.Fatal(err)
								}
							}
							runtime.KeepAlive(doc)
						})
					}
				})
			}
		})
	}
}
