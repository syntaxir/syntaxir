// Command typed-allocs measures the allocations of a typed ParseValue of the generated Go parsers of
// the benchmark workloads at one, two and four times their benchmark input (log 201): for each size the
// objects and bytes of a cold parse, counted as package internal/bench/allocs counts them (the pools
// emptied, the least of several rounds), those of the objects outside the library's chunks (newChunk),
// and the objects and bytes of a warm parse, the third of three with the collector off, whose pooled
// parser keeps its scratch; and, for JSON and XML, the bytes of a warm parse over those of the standard
// library's. Run it with GOMAXPROCS=1, as the deterministic metrics are, so that no background
// allocation of another processor lands in a count.
//
//	GOMAXPROCS=1 go run ./bench/typed-allocs [-w workload]
package main

import (
	"encoding/json"
	"encoding/xml"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"strings"

	"syntaxir.dev/sxir/internal/bench/allocs"
	"syntaxir.dev/sxir/internal/bench/inputs"
	gcalc "syntaxir.dev/sxir/internal/bench/parsers/calc"
	gcalclr "syntaxir.dev/sxir/internal/bench/parsers/calclr"
	gcsv "syntaxir.dev/sxir/internal/bench/parsers/csv"
	gjson "syntaxir.dev/sxir/internal/bench/parsers/json"
	gminilang "syntaxir.dev/sxir/internal/bench/parsers/minilang"
	goutline "syntaxir.dev/sxir/internal/bench/parsers/outline"
	gxml "syntaxir.dev/sxir/internal/bench/parsers/xml"
)

// workload is a benchmark workload: its input at a multiple of the benchmark size, its typed parse and
// the standard library's parse to compare the bytes with (nil if none).
type workload struct {
	name  string
	input func(times int) string
	parse func(string) error
	std   func(string)
}

func valueErr[T any](_ T, err error) error { return err }

var workloads = []workload{
	{"JSON", func(k int) string { return inputs.JSONInput(256 << 10 * k) }, func(s string) error { return valueErr(gjson.ParseValue(s)) }, func(s string) {
		var v any
		_ = json.Unmarshal([]byte(s), &v)
	}},
	{"CSV", func(k int) string { return inputs.CSVInput(5000 * k) }, func(s string) error { return valueErr(gcsv.ParseValue(s)) }, nil},
	{"XML", func(k int) string { return inputs.XMLInput(256 << 10 * k) }, func(s string) error { return valueErr(gxml.ParseValue(s)) }, func(s string) {
		d := xml.NewDecoder(strings.NewReader(s))
		for {
			if _, err := d.Token(); err != nil {
				return
			}
		}
	}},
	{"Arith_OperatorsRule", func(k int) string { return inputs.ArithInput(20000 * k) }, func(s string) error { return valueErr(gcalc.ParseValue(s)) }, nil},
	{"Arith_LeftRec", func(k int) string { return inputs.ArithInput(20000 * k) }, func(s string) error { return valueErr(gcalclr.ParseValue(s)) }, nil},
	{"Minilang", func(k int) string { return inputs.MinilangInput(300*k, 0) }, func(s string) error { return valueErr(gminilang.ParseValue(s)) }, nil},
	// Recovery parses with errors, which it recovers from and reports.
	{"Recovery", func(k int) string { return inputs.MinilangInput(300*k, 7) }, func(s string) error { _, _ = gminilang.ParseValue(s); return nil }, nil},
	{"Outline", func(k int) string { return inputs.OutlineInput(5000 * k) }, func(s string) error { return valueErr(goutline.ParseValue(s)) }, nil},
}

// row is the measurement of one workload at one size.
type row struct {
	times, length            int
	cold, coldBytes, other   uint64
	warm, warmBytes, stdWarm uint64
}

// warm returns the objects and bytes of the third of three runs of run with the collector off.
func warm(run func()) (objects, bytes uint64) {
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	run()
	run()
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	run()
	runtime.ReadMemStats(&b)
	return b.Mallocs - a.Mallocs, b.TotalAlloc - a.TotalAlloc
}

// chunk reports whether a function allocates the chunks of the generated parser's library.
func chunk(function string) bool { return strings.Contains(function, ".newChunk[") }

// measure measures w at one, two and four times its input.
func measure(w workload, sizes []int) ([]row, error) {
	var rows []row
	for _, k := range sizes {
		in := w.input(k)
		if err := w.parse(in); err != nil {
			return nil, fmt.Errorf("%s %dx: %v", w.name, k, err)
		}
		run := func() { _ = w.parse(in) }
		r := row{times: k, length: len(in)}
		var chunks uint64
		r.cold, r.coldBytes, chunks = allocs.LeastIn(5, 3, run, chunk)
		r.other = r.cold - chunks
		r.warm, r.warmBytes = warm(run)
		if w.std != nil {
			_, r.stdWarm = warm(func() { w.std(in) })
		}
		rows = append(rows, r)
	}
	return rows, nil
}

// ratio is the ratio of the increments of c from the first to the second and from the second to the
// third row, (c₃ − c₂)/(c₂ − c₁): about 1 when c grows with the logarithm of the input, 2 linearly.
func ratio(rows []row, c func(row) uint64) float64 {
	return float64(int64(c(rows[2]))-int64(c(rows[1]))) / float64(int64(c(rows[1]))-int64(c(rows[0])))
}

func report(out io.Writer, w workload, rows []row) {
	for _, r := range rows {
		fmt.Fprintf(out, "%-20s %dx %8d bytes  cold %6d objects %10d B  other %5d  warm %6d objects %10d B", w.name, r.times, r.length, r.cold, r.coldBytes, r.other, r.warm, r.warmBytes)
		if r.stdWarm > 0 {
			fmt.Fprintf(out, "  ÷ std %.3f", float64(r.warmBytes)/float64(r.stdWarm))
		}
		fmt.Fprintln(out)
	}
	if len(rows) == 3 {
		fmt.Fprintf(out, "%-20s cold ratio %.2f  other growth %d\n", w.name, ratio(rows, func(r row) uint64 { return r.cold }),
			max(int64(rows[1].other)-int64(rows[0].other), int64(rows[2].other)-int64(rows[1].other)))
	}
}

func main() {
	only := flag.String("w", "", "measure only the workload of this name")
	flag.Parse()
	found := false
	for _, w := range workloads {
		if *only != "" && w.name != *only {
			continue
		}
		found = true
		rows, err := measure(w, []int{1, 2, 4})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		report(os.Stdout, w, rows)
	}
	if !found {
		fmt.Fprintf(os.Stderr, "no workload %q\n", *only)
		os.Exit(2)
	}
}
