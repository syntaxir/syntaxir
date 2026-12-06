// SCRATCH: not for commit.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	rt "syntaxir.dev/sxir/pkg/runtime/libgo"

	"syntaxir.dev/sxir/internal/bench/inputs"
	bcsv "syntaxir.dev/sxir/internal/bench/parsers/csv"
	bjson "syntaxir.dev/sxir/internal/bench/parsers/json"
	bxml "syntaxir.dev/sxir/internal/bench/parsers/xml"
	"syntaxir.dev/sxir/internal/bench/probe"
	cue "syntaxir.dev/sxir/internal/bench/proto363/parsers/cue"
	duckdb "syntaxir.dev/sxir/internal/bench/proto363/parsers/duckdb"
	python "syntaxir.dev/sxir/internal/bench/proto363/parsers/python"
	typescript "syntaxir.dev/sxir/internal/bench/proto363/parsers/typescript"
	yaml "syntaxir.dev/sxir/internal/bench/proto363/parsers/yaml"
)

var limited = map[string]func(string, ...sxirruntime.ParseOption) error{
	"cue":        func(s string, o ...sxirruntime.ParseOption) error { _, e := cue.ParseValue(s, o...); return e },
	"duckdb":     func(s string, o ...sxirruntime.ParseOption) error { _, e := duckdb.ParseValue(s, o...); return e },
	"python":     func(s string, o ...sxirruntime.ParseOption) error { _, e := python.ParseValue(s, o...); return e },
	"typescript": func(s string, o ...sxirruntime.ParseOption) error { _, e := typescript.ParseValue(s, o...); return e },
	"yaml":       func(s string, o ...sxirruntime.ParseOption) error { _, e := yaml.ParseValue(s, o...); return e },
	"json":       func(s string, o ...sxirruntime.ParseOption) error { _, e := bjson.ParseValue(s, o...); return e },
	"csv":        func(s string, o ...sxirruntime.ParseOption) error { _, e := bcsv.ParseValue(s, o...); return e },
	"xml":        func(s string, o ...sxirruntime.ParseOption) error { _, e := bxml.ParseValue(s, o...); return e },
}

var parsers = map[string]func(string) (any, error){
	"cue":        func(s string) (any, error) { return cue.ParseValue(s) },
	"duckdb":     func(s string) (any, error) { return duckdb.ParseValue(s) },
	"python":     func(s string) (any, error) { return python.ParseValue(s) },
	"typescript": func(s string) (any, error) { return typescript.ParseValue(s) },
	"yaml":       func(s string) (any, error) { return yaml.ParseValue(s) },
	"json":       func(s string) (any, error) { return bjson.ParseValue(s) },
	"csv":        func(s string) (any, error) { return bcsv.ParseValue(s) },
	"xml":        func(s string) (any, error) { return bxml.ParseValue(s) },
}

func gc() runtime.MemStats {
	var m runtime.MemStats
	for i := 0; i < 3; i++ {
		runtime.GC()
	}
	runtime.ReadMemStats(&m)
	return m
}

var keep any

func measure(name, label string, parse func(string) (any, error), in string) {
	for i := 0; i < 3; i++ {
		if _, err := parse(in); err != nil {
			panic(err)
		}
	}
	b := gc()
	v, _ := parse(in)
	var a runtime.MemStats
	runtime.ReadMemStats(&a)
	cold := a.TotalAlloc - b.TotalAlloc
	keep = v
	r := gc()
	retained := int64(r.HeapAlloc) - int64(b.HeapAlloc)
	keep = nil
	parse(in)
	runtime.ReadMemStats(&b)
	const n = 10
	for i := 0; i < n; i++ {
		parse(in)
	}
	runtime.ReadMemStats(&a)
	if os.Getenv("UNITS") != "" {
		var u uint64
		err := limited[name](in, sxirruntime.WithComputeReport(&u))
		fmt.Printf("%-10s %-16s units %d err %v\n", name, label, u, err != nil)
		return
	}
	if os.Getenv("MEM") != "" {
		fmt.Printf("%-10s %-16s memory count %9d B\n", name, label, memCount(limited[name], in))
		return
	}
	if os.Getenv("DUMP") != "" {
		v, _ := parse(in)
		j, err := json.Marshal(v)
		if err != nil {
			panic(err)
		}
		fmt.Printf("%-10s %-16s sha256 %x len %d\n", name, label, sha256.Sum256(j), len(j))
		return
	}
	fmt.Printf("%-10s %-16s in %7d B  retained %9d B  cold %9d B  warm %9d B/op %6d allocs/op\n", name, label, len(in), retained,
		cold, (a.TotalAlloc-b.TotalAlloc)/n, (a.Mallocs-b.Mallocs)/n)
}

func main() {
	defer func() {
		if os.Getenv("DUMP") != "" {
			fmt.Println("ranges set after a publication:", rt.DebugRespanAfterPublish)
		}
	}()
	for _, n := range os.Args[1:] {
		switch n {
		case "json":
			measure(n, "scaled", parsers[n], inputs.JSONInput(256<<10))
			continue
		case "xml":
			measure(n, "scaled", parsers[n], inputs.XMLInput(256<<10))
			continue
		case "csv":
			measure(n, "scaled", parsers[n], inputs.CSVInput(5000))
			continue
		}
		ins, _ := probe.MatrixInputs("../../../..", n)
		for _, in := range ins {
			if _, err := parsers[n](in.Text); err != nil {
				continue
			}
			var b strings.Builder
			for b.Len() < 256<<10 {
				b.WriteString(in.Text)
				b.WriteString("\n")
			}
			if _, err := parsers[n](b.String()); err != nil {
				continue
			}
			measure(n, in.Name, parsers[n], b.String())
		}
	}
}

// memCount finds the smallest Memory limit under which the parse succeeds.
func memCount(parse func(string, ...sxirruntime.ParseOption) error, in string) uint64 {
	lo, hi := uint64(1), uint64(1)<<34
	for lo < hi {
		mid := lo + (hi-lo)/2
		if err := parse(in, sxirruntime.WithLimits(sxirruntime.Limits{Memory: mid})); err != nil {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
}
