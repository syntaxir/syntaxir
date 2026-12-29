package print_test

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// memoryLimitGrammar builds nodes, child and field lists, memo entries, typed values and strings
// concatenated by actions.
const memoryLimitGrammar = `type Pair = { K string; V string }
rule main = items:item* $$
rule item = k:key "=" v:val ";" => Pair{K: text($k) + "!", V: text($v)}
rule key = [a-z]+ #atomic
rule val = [0-9]+ #atomic / key`

// The memory limit of a generated parser holds at the final count and fails one byte below it, for
// every entry point; the count does not depend on what a pooled parser parsed before.
func TestGeneratedMemoryLimit(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated parsers")
	}
	g, err := parseTest(memoryLimitGrammar)
	if err != nil {
		t.Fatal(err)
	}
	typed, err := codegentest.Generate(t, g, common.GenOptions{Package: "mem", Module: "mem", Start: "main", Lib: common.LibImport, Types: true, Document: true})
	if err != nil {
		t.Fatal(err)
	}
	gs, err := parseTest(codegentest.Records)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := codegentest.Generate(t, gs, common.GenOptions{Package: "memstream", Module: "mem/memstream", Start: "main", Lib: common.LibImport, Stream: true, Types: true})
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"go.mod":                      []byte(codegentest.GoMod("mem")),
		"parser.go":                   codegentest.MergeGenerated(typed),
		"mem_test.go":                 []byte(memoryLimitConsumer),
		"move_test.go":                []byte(memoryLimitMoveConsumer),
		"memstream/parser.go":         codegentest.MergeGenerated(stream),
		"memstream/memstream_test.go": []byte(memoryLimitStreamConsumer),
	}
	// Streams whose elements carry concatenated strings in struct values, and that recover, and the
	// stream and the reader parse whose Memory decisions do not depend on the read sizes; the reader
	// parse's grammar has no #stream repetition, so it is generated without streams.
	for _, c := range []struct {
		pkg, grammar, consumer string
		stream                 bool
	}{
		{"memconcat", codegentest.RecordsConcat, memoryLimitConcatConsumer, true},
		{"memrecover", codegentest.RecordsRecover, memoryLimitRecoverConsumer, true},
		{"memsizes", codegentest.ReadSizesStream, memoryLimitReadSizesConsumer("memsizes", readSizesStreamParse), true},
		{"memwhole", codegentest.ReadSizesWhole, memoryLimitReadSizesConsumer("memwhole", readSizesReaderParse), false},
	} {
		g, err := parseTest(c.grammar)
		if err != nil {
			t.Fatal(err)
		}
		files[c.pkg+"/input.txt"] = []byte(codegentest.ReadSizesInput(600))
		out, err := codegentest.Generate(t, g, common.GenOptions{Package: c.pkg, Module: "mem/" + c.pkg, Start: "main", Lib: common.LibImport, Stream: c.stream, Types: true})
		if err != nil {
			t.Fatal(err)
		}
		files[c.pkg+"/parser.go"] = codegentest.MergeGenerated(out)
		files[c.pkg+"/"+c.pkg+"_test.go"] = []byte(c.consumer)
	}
	dir := t.TempDir()
	for _, sub := range []string{"memstream", "memconcat", "memrecover", "memsizes", "memwhole"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

const memoryLimitHelpers = `
// minMemory returns the smallest Memory under which parse succeeds, by bisection: the count of a
// parse without returns only grows, so a parse succeeds exactly when the limit is at least its
// final count.
func minMemory(t *testing.T, parse func(mem uint64) error) uint64 {
	t.Helper()
	if err := parse(Unlimited - 1); err != nil {
		t.Fatalf("parse with the largest finite limit: %v", err)
	}
	lo, hi := uint64(0), uint64(1<<40)
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if parse(mid) == nil {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}

// checkThreshold checks both directions of the limit at the final count m: m succeeds, and m-1
// fails with a LimitError that reports the count.
func checkThreshold(t *testing.T, name string, m uint64, parse func(mem uint64) error) {
	t.Helper()
	if err := parse(m); err != nil {
		t.Fatalf("%s: limit %d (the final count): %v", name, m, err)
	}
	err := parse(m - 1)
	var le *LimitError
	if !errors.As(err, &le) || le.Kind != LimitMemory || le.Limit != m-1 || le.Used != m || le.Requested != 0 || !errors.Is(err, ErrLimit) {
		t.Fatalf("%s: limit %d: error %v (%+v), want LimitMemory used %d", name, m-1, err, le, m)
	}
	if want := fmt.Sprintf("parse memory limit exceeded: limit %d, used %d", m-1, m); err.Error() != want {
		t.Fatalf("%s: message %q, want %q", name, err.Error(), want)
	}
}

func memory(mem uint64, opts ...ParseOption) []ParseOption {
	return append(opts, WithLimits(Limits{Compute: Unlimited, Memory: mem}))
}
`

const memoryLimitConsumer = `package mem

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func input(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "k%c=%d;", 'a'+rune(i%26), i)
	}
	return b.String()
}
` + memoryLimitHelpers + `
func TestMemoryLimitThreshold(t *testing.T) {
	text := input(300)
	for _, unit := range []PositionUnit{CodePoints, Bytes} {
		entries := map[string]func(mem uint64) error{
			"Parse": func(mem uint64) error { _, err := Parse(text, memory(mem, WithUnit(unit))...); return err },
			"ParseValue": func(mem uint64) error { _, err := ParseValue(text, memory(mem, WithUnit(unit))...); return err },
			"Document.Parse": func(mem uint64) error {
				d, err := NewDocument(text, WithUnit(unit))
				if err != nil {
					t.Fatal(err)
				}
				_, err = d.Parse(memory(mem)...)
				return err
			},
			"Document.ParseValue": func(mem uint64) error {
				d, err := NewDocument(text, WithUnit(unit))
				if err != nil {
					t.Fatal(err)
				}
				_, err = d.ParseValue(memory(mem)...)
				return err
			},
		}
		for name, parse := range entries {
			name = fmt.Sprintf("%s/%d", name, unit)
			m := minMemory(t, parse)
			if m < uint64(len(text)) {
				t.Fatalf("%s: final count %d is below the input length %d", name, m, len(text))
			}
			checkThreshold(t, name, m, parse)
			// A pooled parser that ran a larger parse counts the same.
			if _, err := Parse(input(3000), WithUnit(unit)); err != nil {
				t.Fatal(err)
			}
			if _, err := ParseValue(input(3000), WithUnit(unit)); err != nil {
				t.Fatal(err)
			}
			checkThreshold(t, name, m, parse)
		}
	}
}

// A finite Memory alone makes the parse controlled; zero and Unlimited leave it unlimited.
func TestMemoryLimitAlone(t *testing.T) {
	text := input(50)
	_, err := Parse(text, WithLimits(Limits{Memory: 1}))
	var le *LimitError
	if !errors.As(err, &le) || le.Kind != LimitMemory || le.Limit != 1 {
		t.Fatalf("Memory 1: %v", err)
	}
	for _, mem := range []uint64{0, Unlimited} {
		if _, err := Parse(text, WithLimits(Limits{Memory: mem})); err != nil {
			t.Fatalf("Memory %d: %v", mem, err)
		}
		if _, err := ParseValue(text, WithLimits(Limits{Memory: mem})); err != nil {
			t.Fatalf("Memory %d: %v", mem, err)
		}
	}
	// A later WithLimits keeps the Memory an earlier one set.
	_, err = Parse(text, WithLimits(Limits{Memory: 1}), WithLimits(Limits{Depth: 50}))
	if !errors.As(err, &le) || le.Kind != LimitMemory {
		t.Fatalf("merged limits: %v", err)
	}
}

// A first parse of a Document counts at least what it leaves the Document for the next parse (the
// memo and the run records), as the engine and TypeScript do: under the least limit of the first
// parse, the next parse keeps what the Document retains instead of dropping it as one that alone
// passes the limit. A dropped history parses from scratch, which that limit admits, and reuses
// nothing; a kept one reuses, or fails on the count of what it reuses with.
func TestMemoryLimitDocumentFirstParseCountsRetained(t *testing.T) {
	text := input(300)
	for name, parse := range map[string]func(d *Document, opts ...ParseOption) error{
		"Parse":      func(d *Document, opts ...ParseOption) error { _, err := d.Parse(opts...); return err },
		"ParseValue": func(d *Document, opts ...ParseOption) error { _, err := d.ParseValue(opts...); return err },
	} {
		first := minMemory(t, func(mem uint64) error {
			d, err := NewDocument(text)
			if err != nil {
				t.Fatal(err)
			}
			return parse(d, memory(mem)...)
		})
		d, err := NewDocument(text)
		if err != nil {
			t.Fatal(err)
		}
		if err := parse(d); err != nil {
			t.Fatal(err)
		}
		if err := parse(d, memory(first)...); err == nil && d.Stats().Reused == 0 {
			t.Fatalf("%s: under the %d bytes of a first parse, the Document dropped what the first parse left it", name, first)
		}
	}
}

// A Document keeps its memo for later parses under a limit its count fits.
func TestMemoryLimitDocumentReuse(t *testing.T) {
	d, err := NewDocument(input(300))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Parse(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Parse(memory(Unlimited - 1)...); err != nil {
		t.Fatal(err)
	}
	if d.Stats().Reused == 0 {
		t.Fatal("a parse under a finite Memory did not reuse the retained memo")
	}
}
`

// memoryLimitMoveConsumer checks that the generated mover of a typed Document (typedDocumentMove)
// counts the maps that keep the copies of a parse and the stack of its tasks, which the parse holds
// until it ends (TMoveForget).
const memoryLimitMoveConsumer = `package mem

import (
	"testing"
	"unsafe"
)

// put makes *m a map of one entry, the zero key and value.
func put[K comparable, V any](m *map[K]V) {
	var k K
	var v V
	*m = map[K]V{k: v}
}

// entry returns the bytes of a key and a value of m.
func entry[K comparable, V any](map[K]V) uint64 {
	var k K
	var v V
	return uint64(unsafe.Sizeof(k) + unsafe.Sizeof(v))
}

func TestMemoryMoveMapsCounted(t *testing.T) {
	var c typedDocumentMove
	before := c.MemoryBytes()
	put(&c.Values)
	put(&c.Slices)
	put(&c.seenPair)
	if got, want := c.MemoryBytes()-before, entry(c.Values)+entry(c.Slices)+entry(c.seenPair); got != want {
		t.Fatalf("an entry in each map adds %d bytes, want %d", got, want)
	}
	maps := c.MemoryBytes()
	c.Tasks = make([]TypedDocumentCloneTask, 1, 8)
	if got, want := c.MemoryBytes()-maps, uint64(unsafe.Sizeof(TypedDocumentCloneTask{})); got != want {
		t.Fatalf("a stack of one task with room for eight adds %d bytes, want %d", got, want)
	}
	c.Tasks = c.Tasks[:0]
	c.TMoveForget()
	if got := c.MemoryBytes(); got != before {
		t.Fatalf("after the parse the maps count %d bytes, want %d", got, before)
	}
}
`

const memoryLimitStreamConsumer = `package memstream

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func records(n int) string {
	var b strings.Builder
	b.WriteString("#records\n")
	for i := range n {
		fmt.Fprintf(&b, "k%c=%d\n", 'a'+rune(i%26), i)
	}
	return b.String()
}
` + memoryLimitHelpers + `
// A stream returns what its commits let go of, so its count follows the window, not the length.
func TestMemoryLimitStream(t *testing.T) {
	for _, unit := range []PositionUnit{CodePoints, Bytes} {
		stream := func(text string) func(uint64) error {
			return func(mem uint64) error {
				return ParseStream(strings.NewReader(text), func(Node) error { return nil }, memory(mem, WithUnit(unit))...)
			}
		}
		short, long := minMemory(t, stream(records(2000))), minMemory(t, stream(records(40000)))
		checkThreshold(t, "stream", long, stream(records(40000)))
		batch := minMemory(t, func(mem uint64) error { _, err := Parse(records(40000), memory(mem, WithUnit(unit))...); return err })
		if 5*long > 6*short || long*4 > batch {
			t.Fatalf("unit %d: stream of 40,000 records needs %d bytes, of 2,000 records %d, batch %d", unit, long, short, batch)
		}
	}
}

// A typed stream returns the typed values of the elements it delivered too.
func TestMemoryLimitStreamAST(t *testing.T) {
	for _, unit := range []PositionUnit{CodePoints, Bytes} {
		stream := func(text string) func(uint64) error {
			return func(mem uint64) error {
				return ParseStreamValue(strings.NewReader(text), func(StreamValue) error { return nil }, memory(mem, WithUnit(unit))...)
			}
		}
		short, long := minMemory(t, stream(records(2000))), minMemory(t, stream(records(40000)))
		checkThreshold(t, "typed stream", long, stream(records(40000)))
		batch := minMemory(t, func(mem uint64) error { _, err := ParseValue(records(40000), memory(mem, WithUnit(unit))...); return err })
		t.Logf("unit %d: typed stream of 2,000 records %d bytes, of 40,000 %d, batch %d", unit, short, long, batch)
		if 5*long > 6*short || long*4 > batch {
			t.Fatalf("unit %d: typed stream of 40,000 records needs %d bytes, of 2,000 records %d, batch %d", unit, long, short, batch)
		}
	}
}
`

const memoryLimitStreamLines = `
// streamRecords returns a stream of a header and n lines, the line of record i given by line.
func streamRecords(n int, line func(i int) string) string {
	var b strings.Builder
	b.WriteString("#records\n")
	for i := range n {
		b.WriteString(line(i))
	}
	return b.String()
}

func recordLine(i int) string { return fmt.Sprintf("k%c=%d\n", 'a'+rune(i%26), i) }

// streamMemory is minMemory for a stream whose result may report recovered errors: only a memory
// limit error counts as failure.
func streamMemory(t *testing.T, parse func(mem uint64) error) uint64 {
	t.Helper()
	isMem := func(err error) bool {
		var le *LimitError
		return errors.As(err, &le) && le.Kind == LimitMemory
	}
	if err := parse(Unlimited - 1); isMem(err) {
		t.Fatalf("parse with the largest finite limit: %v", err)
	}
	lo, hi := uint64(0), uint64(1<<40)
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if isMem(parse(mid)) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return hi
}
`

const memoryLimitConcatConsumer = `package memconcat

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)
` + memoryLimitHelpers + memoryLimitStreamLines + `
// A stream returns the strings that actions concatenated for the elements it delivered, in Node
// and in struct-typed elements.
func TestMemoryLimitStreamConcat(t *testing.T) {
	for _, unit := range []PositionUnit{CodePoints, Bytes} {
		node := func(text string) func(uint64) error {
			return func(mem uint64) error {
				return ParseStream(strings.NewReader(text), func(Node) error { return nil }, memory(mem, WithUnit(unit))...)
			}
		}
		typed := func(text string) func(uint64) error {
			return func(mem uint64) error {
				return ParseStreamValue(strings.NewReader(text), func(StreamValue) error { return nil }, memory(mem, WithUnit(unit))...)
			}
		}
		for name, stream := range map[string]func(string) func(uint64) error{"node": node, "typed": typed} {
			short, long := minMemory(t, stream(streamRecords(2000, recordLine))), minMemory(t, stream(streamRecords(40000, recordLine)))
			checkThreshold(t, name, long, stream(streamRecords(40000, recordLine)))
			t.Logf("%s unit %d: 2,000 records %d bytes, 40,000 %d", name, unit, short, long)
			if 5*long > 6*short {
				t.Fatalf("%s unit %d: stream of 40,000 records needs %d bytes, of 2,000 records %d", name, unit, long, short)
			}
		}
	}
}
`

const memoryLimitRecoverConsumer = `package memrecover

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)
` + memoryLimitHelpers + memoryLimitStreamLines + `
func malformed(i int) string {
	if i%2 == 0 {
		return "!!\n"
	}
	return recordLine(i)
}

// A diagnostic limit hands the recovered errors to its tail at each commit, so the count of the
// stream stays bounded, also when every line is an error; without one the errors are kept for the
// result and grow the count.
func TestMemoryLimitStreamRecover(t *testing.T) {
	blank := func(int) string { return "\n" }
	for _, unit := range []PositionUnit{CodePoints, Bytes} {
		stream := func(text string, opts ...ParseOption) func(uint64) error {
			return func(mem uint64) error {
				return ParseStream(strings.NewReader(text), func(Node) error { return nil }, memory(mem, append(opts, WithUnit(unit))...)...)
			}
		}
		for _, c := range []struct {
			name  string
			line  func(int) string
			opts  []ParseOption
			grows bool
			scale int // of the shorter stream, so that one-byte lines also fill the read buffer
		}{
			{"recover", malformed, []ParseOption{WithDiagnosticLimit(8)}, false, 1},
			{"recover-newlines", blank, []ParseOption{WithDiagnosticLimit(8)}, false, 5},
			{"recover-kept", malformed, nil, true, 1},
		} {
			short := streamMemory(t, stream(streamRecords(2000*c.scale, c.line), c.opts...))
			long := streamMemory(t, stream(streamRecords(40000, c.line), c.opts...))
			t.Logf("%s unit %d: 2,000 lines %d bytes, 40,000 %d", c.name, unit, short, long)
			if c.grows != (long >= 5*short) || !c.grows && 5*long > 6*short {
				t.Fatalf("%s unit %d: stream of 40,000 lines needs %d bytes, of 2,000 lines %d (grows %v)", c.name, unit, long, short, c.grows)
			}
		}
	}
}
`

// readSizesNodeStreamParse, readSizesStreamParse and readSizesReaderParse are the parses of
// memoryLimitReadSizesConsumer: the stream as a tree, the stream as a tree and as typed values, and
// the reader parse.
const (
	readSizesNodeStreamParse = `{"stream", func(r io.Reader, mem uint64) error {
			return ParseStream(r, func(Node) error { return nil }, memory(mem, WithUnit(unit))...)
		}},`
	readSizesStreamParse = readSizesNodeStreamParse + `
		{"stream-value", func(r io.Reader, mem uint64) error {
			return ParseStreamValue(r, func(StreamValue) error { return nil }, memory(mem, WithUnit(unit))...)
		}},`
	readSizesReaderParse = `{"reader", func(r io.Reader, mem uint64) error {
			_, err := ParseReader(r, memory(mem, WithUnit(unit))...)
			return err
		}},`
)

// memoryLimitReadSizesConsumer returns the test of the package pkg that the least Memory a parse
// passes is the same whether each read delivers a byte, a few bytes or the whole input: the count
// follows the window up to the furthest position demanded, and the compaction of the buffer that
// window (spec/runtime/parsing.md, Memory Limit). parses lists the parses, as composite literals of
// a name and a function of the reader and the limit.
func memoryLimitReadSizesConsumer(pkg, parses string) string {
	return `package ` + pkg + `

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"testing/iotest"
)
` + memoryLimitHelpers + `
type chunkReader struct {
	r    io.Reader
	size int
}

func (c chunkReader) Read(b []byte) (int, error) { return c.r.Read(b[:min(len(b), c.size)]) }

func TestMemoryDecisionIndependentOfReadSizes(t *testing.T) {
	data, err := os.ReadFile("input.txt")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	readers := []struct {
		name   string
		reader func() io.Reader
	}{
		{"one-byte", func() io.Reader { return iotest.OneByteReader(strings.NewReader(text)) }},
		{"2", func() io.Reader { return chunkReader{strings.NewReader(text), 2} }},
		{"3", func() io.Reader { return chunkReader{strings.NewReader(text), 3} }},
		{"7", func() io.Reader { return chunkReader{strings.NewReader(text), 7} }},
		{"64", func() io.Reader { return chunkReader{strings.NewReader(text), 64} }},
		{"1000", func() io.Reader { return chunkReader{strings.NewReader(text), 1000} }},
		{"whole", func() io.Reader { return strings.NewReader(text) }},
	}
	for _, unit := range []PositionUnit{CodePoints, Bytes} {
		parses := []struct {
			name  string
			parse func(io.Reader, uint64) error
		}{
		` + parses + `
		}
		for _, p := range parses {
			var want uint64
			for i, r := range readers {
				got := minMemory(t, func(mem uint64) error { return p.parse(r.reader(), mem) })
				if i == 0 {
					want = got
				} else if got != want {
					t.Errorf("unit %d, %s: least memory with reads of %s is %d, with one-byte reads %d", unit, p.name, r.name, got, want)
				}
			}
		}
	}
}
`
}
