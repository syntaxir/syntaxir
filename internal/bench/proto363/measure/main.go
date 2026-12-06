// SCRATCH: not for commit.
package main

import (
	"fmt"
	"os"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"unsafe"

	"syntaxir.dev/sxir/internal/bench/probe"
	cel "syntaxir.dev/sxir/internal/bench/proto363/parsers/cel"
	csv "syntaxir.dev/sxir/internal/bench/proto363/parsers/csv"
	cue "syntaxir.dev/sxir/internal/bench/proto363/parsers/cue"
	duckdb "syntaxir.dev/sxir/internal/bench/proto363/parsers/duckdb"
	golang "syntaxir.dev/sxir/internal/bench/proto363/parsers/golang"
	json "syntaxir.dev/sxir/internal/bench/proto363/parsers/json"
	python "syntaxir.dev/sxir/internal/bench/proto363/parsers/python"
	typescript "syntaxir.dev/sxir/internal/bench/proto363/parsers/typescript"
	xml "syntaxir.dev/sxir/internal/bench/proto363/parsers/xml"
	xmlnotc "syntaxir.dev/sxir/internal/bench/proto363/parsers/xmlnotc"
	yaml "syntaxir.dev/sxir/internal/bench/proto363/parsers/yaml"
	rt "syntaxir.dev/sxir/pkg/runtime/libgo"
)

var parsers = map[string]func(string) (any, error){
	"cel":        func(s string) (any, error) { return cel.ParseValue(s) },
	"csv":        func(s string) (any, error) { return csv.ParseValue(s) },
	"cue":        func(s string) (any, error) { return cue.ParseValue(s) },
	"duckdb":     func(s string) (any, error) { return duckdb.ParseValue(s) },
	"golang":     func(s string) (any, error) { return golang.ParseValue(s) },
	"json":       func(s string) (any, error) { return json.ParseValue(s) },
	"python":     func(s string) (any, error) { return python.ParseValue(s) },
	"typescript": func(s string) (any, error) { return typescript.ParseValue(s) },
	"xml":        func(s string) (any, error) { return xml.ParseValue(s) },
	"xmlnotc":    func(s string) (any, error) { return xmlnotc.ParseValue(s) },
	"yaml":       func(s string) (any, error) { return yaml.ParseValue(s) },
}

type cell struct {
	pc    uintptr
	chunk int
}

func walk(v reflect.Value, seen map[uintptr]bool) {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		a := v.Pointer()
		if seen[a] {
			return
		}
		seen[a] = true
		walk(v.Elem(), seen)
	case reflect.Interface:
		if !v.IsNil() {
			walk(v.Elem(), seen)
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			walk(v.Field(i), seen)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			walk(v.Index(i), seen)
		}
	}
}

type tot struct {
	inputs, failed, chunks, capacity, used, live, dead, pinnedDead, tail, freeCells, deadMemo, deadPub, liveUnpub, multi int
	deadBy, liveBy                                                                                                       map[string]int
}

func measure(parse func(string) (any, error), in string, t *tot) {
	var chunks [][]rt.TMatch
	cells := map[uintptr]cell{}
	rt.DebugMatchChunk = func(c []rt.TMatch) { chunks = append(chunks, c) }
	rt.DebugMatchSite = func(m *rt.TMatch, pc uintptr) {
		cells[uintptr(unsafe.Pointer(m))] = cell{pc: pc, chunk: len(chunks) - 1}
	}
	memod := map[uintptr]bool{}
	rt.DebugMemoPut = func(v any) {
		if m, ok := v.(*rt.TMatch); ok {
			memod[uintptr(unsafe.Pointer(m))] = true
		}
	}
	pub := map[uintptr]int{}
	rt.DebugPublish = func(m *rt.TMatch) { pub[uintptr(unsafe.Pointer(m))]++ }
	v, err := parse(in)
	rt.DebugMatchChunk, rt.DebugMatchSite, rt.DebugMemoPut, rt.DebugPublish = nil, nil, nil, nil
	t.inputs++
	if err != nil {
		t.failed++
		return
	}
	seen := map[uintptr]bool{}
	walk(reflect.ValueOf(&v), seen)
	liveIn := make([]int, len(chunks))
	for a, c := range cells {
		f := runtime.FuncForPC(c.pc)
		_, line := f.FileLine(c.pc)
		key := fmt.Sprintf("%s:%d", f.Name()[strings.LastIndex(f.Name(), "/")+1:], line)
		if seen[a] {
			t.live++
			liveIn[c.chunk]++
			t.liveBy[key]++
			if pub[a] > 1 {
				t.multi++
			}
			if pub[a] == 0 {
				t.liveUnpub++
			}
		} else {
			t.dead++
			t.deadBy[key]++
			if memod[a] {
				t.deadMemo++
			}
			if pub[a] > 0 {
				t.deadPub++
			}
		}
	}
	t.used += len(cells)
	for i, c := range chunks {
		t.chunks++
		t.capacity += len(c)
		used := 0
		for j := range c {
			if _, ok := cells[uintptr(unsafe.Pointer(&c[j]))]; ok {
				used++
			}
		}
		if liveIn[i] > 0 {
			t.pinnedDead += used - liveIn[i]
			t.tail += len(c) - used
		} else {
			t.freeCells += len(c)
		}
	}
}

func main() {
	root := "../../../.."
	sz := int(unsafe.Sizeof(rt.TMatch{}))
	names := os.Args[1:]
	for _, n := range names {
		g := n
		if n == "xmlnotc" {
			g = "xml"
		}
		ins, err := probe.MatrixInputs(root, g)
		if err != nil {
			panic(err)
		}
		t := &tot{deadBy: map[string]int{}, liveBy: map[string]int{}}
		for _, in := range ins {
			if os.Getenv("SCALE") != "" {
				if _, err := parsers[n](in.Text); err != nil || in.Name == "scaled.in" {
					continue
				}
				var b strings.Builder
				for b.Len() < 256<<10 {
					b.WriteString(in.Text)
					b.WriteString(os.Getenv("SEP"))
				}
				if _, err := parsers[n](b.String()); err != nil {
					fmt.Printf("   %s: repeated input fails\n", in.Name)
					continue
				}
				fmt.Printf("   %s: repeated to %d bytes\n", in.Name, b.Len())
				measure(parsers[n], b.String(), t)
				continue
			}
			measure(parsers[n], in.Text, t)
		}
		fmt.Printf("== %s: inputs %d (failed %d); chunks %d capacity %d cells (%d KB); used %d: live %d dead %d\n",
			n, t.inputs, t.failed, t.chunks, t.capacity, t.capacity*sz/1000, t.used, t.live, t.dead)
		fmt.Printf("   dead pinned by live chunk-mates %d (%d KB); unused tail pinned %d (%d KB); collectable %d cells; live cell state %d KB; dead held by a memo entry %d; dead published %d; live unpublished %d; live published more than once %d\n",
			t.pinnedDead, t.pinnedDead*sz/1000, t.tail, t.tail*sz/1000, t.freeCells, t.live*8/1000, t.deadMemo, t.deadPub, t.liveUnpub, t.multi)
		type kv struct {
			k string
			v int
		}
		var ks []kv
		for k, v := range t.deadBy {
			ks = append(ks, kv{k, v})
		}
		sort.Slice(ks, func(i, j int) bool { return ks[i].v > ks[j].v })
		for i, x := range ks {
			if i == 8 {
				break
			}
			fmt.Printf("   dead %6d at %s (live there %d)\n", x.v, x.k, t.liveBy[x.k])
		}
	}
}
