package print_test

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// SXIR_TYPED_POOL_DIR preserves this generated fixture for standalone heap and
// throughput measurements. Normal tests use an automatically removed directory.
func TestGeneratedTypedPoolRetention(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedTypedPoolRetention)
}

func testGeneratedTypedPoolRetention(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	g, err := parseTest(`type A = { Text string }
rule main A = x:large x:small #cut => $x
rule large A = t:([a]*) #atomic => A{Text: text($t)}
rule small A = t:("b") #atomic => A{Text: text($t)}
rule repeated A = t:((x:"b") #repeat(2) #cut) => A{Text: text($t)}`)
	if err != nil {
		t.Fatal(err)
	}
	name := "direct"
	t.Run(name, func(t *testing.T) {
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "poolfixture", Start: "main", Types: true})
		if err != nil {
			t.Fatal(err)
		}
		dir := os.Getenv("SXIR_TYPED_POOL_DIR")
		if dir == "" {
			dir = t.TempDir()
		} else {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		fixture := typedPoolFixture
		for name, contents := range map[string][]byte{
			"parser.go": code, "pool_test.go": []byte(fixture), "go.mod": []byte(codegentest.GoMod("poolfixture")),
		} {
			if err := os.WriteFile(filepath.Join(dir, name), contents, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cmd := childexec.Command("go", "test", "-count=1", "-run", "^TestTypedPool")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("generated typed pool: %v\n%s", err, out)
		}
	})
}

// TestGeneratedUntypedPoolRetention verifies that the untyped generated parser
// does not keep an oversized source after release, and that a returned short
// terminal remains valid while the parser is reset.
func TestGeneratedUntypedPoolRetention(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedUntypedPoolRetention)
}

func testGeneratedUntypedPoolRetention(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	g, err := parseTest(`type A = node[string]
rule main A = lead value:small => $value
rule lead = [^b]*
rule small A = ("b") #atomic`)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "main", Start: "main"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, contents := range map[string][]byte{
		"parser.go": code, "pool_test.go": []byte(untypedPoolFixture), "go.mod": []byte(codegentest.GoMod("untypedpool")),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), contents, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "-run", "^TestUntypedPoolRetention$")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated untyped pool: %v\n%s", err, out)
	}
}

const untypedPoolFixture = `package main

import (
	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"encoding/json"
	"strings"
	"testing"
)

// clearChunks checks that the chunks of the memo that a released parser keeps hold nothing.
func clearChunks[T comparable](t *testing.T, name string, chunks [][]T) {
	t.Helper()
	for i, chunk := range chunks {
		for j, x := range chunk {
			if x != *new(T) {
				t.Fatalf("memo %s: chunk %d record %d retains parse state", name, i, j)
			}
		}
	}
}

func TestUntypedPoolRetention(t *testing.T) {
	for _, tc := range []struct {
		name string
		unit PositionUnit
		prefix string
		start int32
		retry string
		retryStart int32
	}{
		// Over 4M code points, and invalid UTF-8 in Bytes: the release keeps the storage of the
		// position index and of the decoded offsets only within what a parser keeps of its scratch.
		{"code points", CodePoints, strings.Repeat("é", (1<<22)+1), 1<<22 + 1, "ééb", 2},
		{"bytes with invalid UTF-8", Bytes, strings.Repeat("é", 1<<19) + "\xff", 1<<20 + 1, "\xffb", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := tc.prefix + "b"
			p := &sxirrt.Parser{MaxDepth: sxirGrammar.X_maxDepth}
			p.X_setGrammar(sxirGrammar)
			p.X_setSource(input, tc.unit)
			n, ok := p.Call(rules[0], 0)
			if !ok || p.Pos != p.X_n {
				t.Fatalf("large parse failed at %d/%d", p.Pos, p.X_n)
			}
			before, err := json.Marshal(sxirvalue.NodeOf(n))
			if err != nil {
				t.Fatal(err)
			}
			if n.Type() != "A" || sxirrt.D(n).Text() != "b" || sxirrt.D(n).Start != tc.start || sxirrt.D(n).End != tc.start+1 {
				t.Fatalf("large result: type=%s span=[%d,%d) text=%q", n.Type(), sxirrt.D(n).Start, sxirrt.D(n).End, sxirrt.D(n).Text())
			}

			p.X_release()
			if p.Src != "" || p.X_n != 0 || p.Pos != 0 || p.X_idx.X_src != "" || p.X_dec != "" || len(p.X_idx.X_counts) != 0 || len(p.X_decInv) != 0 {
				t.Fatal("released parser still references the input")
			}
			if kept := uint64(cap(p.X_idx.X_counts))*4 + uint64(cap(p.X_idx.X_flags)) + uint64(cap(p.X_decInv))*4; kept > sxirrt.X_scratchKeepBytes {
				t.Fatalf("oversized input buffers retained: index=%d decoded=%d, %d bytes", cap(p.X_idx.X_counts), cap(p.X_decInv), kept)
			}
			for i, entry := range p.X_memo.X_slots[:cap(p.X_memo.X_slots)] {
				if entry != 0 {
					t.Fatalf("memo slot %d retains an entry", i)
				}
			}
			clearChunks(t, "values", p.X_memo.X_vals.X_chunks)
			clearChunks(t, "extensions", p.X_memo.X_exts.X_chunks)
			clearChunks(t, "rare parts", p.X_memo.X_rares.X_chunks)
			after, err := json.Marshal(sxirvalue.NodeOf(n))
			if err != nil || string(after) != string(before) {
				t.Fatalf("release changed returned node: %s / %s (error %v)", before, after, err)
			}

			if _, err := Parse("x", WithUnit(tc.unit)); err == nil {
				t.Fatal("invalid small input accepted")
			}
			got, err := Parse(tc.retry, WithUnit(tc.unit))
			if err != nil || !got.IsValid() || got.Type() != "A" || got.Text() != "b" || int32(got.Start()) != tc.retryStart || int32(got.End()) != tc.retryStart+1 {
				t.Fatalf("small retry: node=%v error=%v", got, err)
			}
			after, err = json.Marshal(sxirvalue.NodeOf(n))
			if err != nil || string(after) != string(before) {
				t.Fatalf("later parse changed returned node: %s / %s (error %v)", before, after, err)
			}
		})
	}
}
`

const typedPoolFixture = `package poolfixture

import (
	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

const generalCapture = false

func checkTrail(t *testing.T, p *sxirrt.TParser) {
	t.Helper()
	for i, u := range p.Trail[:cap(p.Trail)] {
		if u.X_f != nil || u.X_old != nil || u.X_slot != 0 {
			t.Errorf("trail slot %d retains discarded undo", i)
		}
	}
}

func TestTypedPoolRules(t *testing.T) {
	for _, unit := range []PositionUnit{CodePoints, Bytes} {
		p := &sxirrt.TParser{Parser: &sxirrt.Parser{MaxDepth: sxirGrammar.X_maxDepth}}
		v, err := p.X_run(trules[0], strings.Repeat("a", 2<<20)+"b", sxirrt.X_parseOptions{X_expectations: true, X_unit: unit, X_maxDepth: sxirGrammar.X_maxDepth}, &tslabs{})
		if err != nil || v.(*A).Text != "b" {
			t.Fatalf("large parse: %v", err)
		}
		if len(p.Trail) != 0 || (generalCapture && cap(p.Trail) == 0) || (!generalCapture && cap(p.Trail) != 0) {
			t.Fatal("capture rule did not use and discard the expected undo trail")
		}
		checkTrail(t, p)
		p.X_recycle()
		checkTrail(t, p)
		// Recycling scratch must leave the caller's returned terminal unchanged.
		if v.(*A).Text != "b" {
			t.Fatal("returned value changed")
		}
		if _, err := p.X_run(trules[0], "", sxirrt.X_parseOptions{X_expectations: true, X_unit: unit, X_maxDepth: sxirGrammar.X_maxDepth}, &tslabs{}); err == nil {
			t.Fatal("empty parse accepted")
		}
		p.X_recycle()
		checkTrail(t, p)
		if v, err := p.X_run(trules[0], "ab", sxirrt.X_parseOptions{X_expectations: true, X_unit: unit, X_maxDepth: sxirGrammar.X_maxDepth}, &tslabs{}); err != nil || v.(*A).Text != "b" {
			t.Fatalf("small followup: %v", err)
		}
		p.X_recycle()
		if v, err := p.X_run(trules[3], "bb", sxirrt.X_parseOptions{X_expectations: true, X_unit: unit, X_maxDepth: sxirGrammar.X_maxDepth}, &tslabs{}); err != nil || v.(*A).Text != "bb" {
			t.Fatalf("repeated capture: %v", err)
		}
		checkTrail(t, p)
		p.X_recycle()
	}
}

func TestTypedPoolUndoAndSaved(t *testing.T) {
	p := &sxirrt.TParser{Parser: &sxirrt.Parser{MaxDepth: sxirGrammar.X_maxDepth}}
	f := &sxirrt.TCaptureFrame{Vals: []any{"before"}}
	p.Frame = f
	m := p.Mark()
	p.SetCapture(0, "outer")
	inner := p.Mark()
	p.SetCapture(0, "inner")
	p.Reset(inner)
	if f.Vals[0] != "outer" || len(p.Trail) != 1 || p.Trail[0].X_old != "before" {
		t.Fatal("reset damaged live undo")
	}
	for _, u := range p.Trail[len(p.Trail):cap(p.Trail)] {
		if u.X_f != nil || u.X_old != nil {
			t.Error("reset retained undo tail")
		}
	}
	p.Reset(m)
	if f.Vals[0] != "before" {
		t.Fatal("reset lost original capture")
	}
	checkTrail(t, p)
	// InvokePlain still creates trails for captures in repeated element frames.
	p.SetCapture(0, "outer")
	r := &sxirrt.TRule{Rule: &sxirrt.Rule{Novalue: true}, Body: func(p *sxirrt.TParser, _ int) (any, bool) {
		prev := p.Frame
		p.Frame = p.NewFrame(1)
		p.SetCapture(0, "changed")
		p.Frame = prev
		return nil, true
	}}
	p.InvokePlain(r, 0)
	if len(p.Trail) != 1 || p.Trail[0].X_old != "before" || f.Vals[0] != "outer" {
		t.Fatal("call damaged parent undo")
	}
	for _, u := range p.Trail[len(p.Trail):cap(p.Trail)] {
		if u.X_f != nil || u.X_old != nil {
			t.Error("call retained undo tail")
		}
	}
	p.Reset(m)
	checkTrail(t, p)
	// OperatorsRule's saved-capture scratch can shrink after a wider candidate.
	p.Saved = []any{&A{Text: strings.Repeat("a", 1024)}, &A{Text: "tail"}}
	p.Saved = append(p.Saved[:0], nil)
	p.X_recycle()
	for _, v := range p.Saved[:cap(p.Saved)] {
		if v != nil {
			t.Error("saved capture tail survived recycling")
		}
	}
}

// The parser is kept explicitly, so GC cannot hide references by emptying
// sync.Pool. Returned terminals are dropped before measuring scratch retention.
func retainedTypedParser(unit PositionUnit, n int) *sxirrt.TParser {
	p := &sxirrt.TParser{Parser: &sxirrt.Parser{MaxDepth: sxirGrammar.X_maxDepth}}
	v, err := p.X_run(trules[0], strings.Repeat("a", n)+"b", sxirrt.X_parseOptions{X_expectations: true, X_unit: unit, X_maxDepth: sxirGrammar.X_maxDepth}, &tslabs{})
	if err != nil || v.(*A).Text != "b" {
		panic(err)
	}
	p.X_recycle()
	return p
}

func TestTypedPoolHeap(t *testing.T) {
	if !testing.Verbose() {
		t.Skip("diagnostic retained-heap measurement")
	}
	for _, unit := range []PositionUnit{CodePoints, Bytes} {
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		p := retainedTypedParser(unit, 2<<20)
		runtime.GC()
		runtime.ReadMemStats(&after)
		t.Logf("unit=%v retained_heap_delta=%d bytes trail_capacity=%d", unit, int64(after.HeapAlloc)-int64(before.HeapAlloc), cap(p.Trail))
		runtime.KeepAlive(p)
	}
}

func BenchmarkTypedCapturePool(b *testing.B) {
	for _, n := range []int{64, 4096} {
		input := strings.Repeat("a", n) + "b"
		for _, unit := range []PositionUnit{CodePoints, Bytes} {
			b.Run(fmt.Sprintf("%d/%v", n, unit), func(b *testing.B) {
				if _, err := ParseValue(input, WithUnit(unit)); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				for b.Loop() {
					if v, err := ParseValue(input, WithUnit(unit)); err != nil || v.Text != "b" {
						b.Fatalf("parse: %v", err)
					}
				}
			})
		}
	}
}
`
