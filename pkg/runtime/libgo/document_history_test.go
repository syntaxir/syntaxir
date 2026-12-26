package libgo

import (
	"testing"
	"unsafe"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestDocumentParsesFromChunksOnlyWithoutHistory checks which Node parses of a Document build their
// values from chunks: those that start without a memo table and run records, and no other. A parse
// that may reuse values of earlier parses builds its own one by one (reusesHistory), so that no chunk
// holds a value that a later parse reuses beside one that it drops.
func TestDocumentParsesFromChunksOnlyWithoutHistory(t *testing.T) {
	defer func(n int) { maxDocumentEdits = n }(maxDocumentEdits)
	maxDocumentEdits = 4
	main, _ := documentTestRules()
	body := main.Body
	d := testDocumentState(main, "aa", sxirinput.CodePoints)
	o := parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth}
	step := func(what string, oneByOne, fails bool, act func() error) {
		t.Helper()
		if err := act(); (err != nil) != fails {
			t.Fatalf("%s: error %v, want one: %v", what, err, fails)
		}
		if d.stats.oneByOne != oneByOne {
			t.Fatalf("%s: values one by one %v, want %v", what, d.stats.oneByOne, oneByOne)
		}
	}
	parse := func() error { _, err := d.parse(o); return err }
	edit := func(start, end int, text string) func() error {
		return func() error {
			if err := d.edit(start, end, text); err != nil {
				t.Fatal(err)
			}
			return parse()
		}
	}
	step("the first parse", false, false, parse)
	step("a parse after an edit", true, false, edit(2, 2, "a"))
	step("a parse of the same text", true, false, parse)
	d.resetHistory()
	step("the first parse after ResetHistory", false, false, parse)
	step("a parse that fails with a syntax error", true, true, edit(0, 0, "b"))
	step("a parse after a parse that failed", true, false, edit(0, 1, ""))
	main.Body = func(*Parser, int) (*valueimpl.Node, bool) { panic(fatal{err: sxirruntime.ErrLimit}) }
	// After an edit, so that the root is not a memo hit and its body runs.
	step("a parse that stops", true, true, edit(0, 0, "a"))
	main.Body = body
	step("the first parse after a parse that stopped", false, false, parse)
	step("a parse after an edit of the whole text", true, false, edit(0, d.units(), "aaa"))
	for len(d.edits) < maxDocumentEdits {
		if err := d.edit(0, 0, "a"); err != nil {
			t.Fatal(err)
		}
	}
	step("the first parse after the edit log was full", false, false, edit(0, 0, "a"))
	limited := o
	limited.limits = sxirruntime.Limits{Memory: 1}
	step("a parse whose history alone passes the memory limit", false, true, func() error { _, err := d.parse(limited); return err })
}

// TestTypedDocumentParsesFromChunksOnlyWithoutHistory is TestDocumentParsesFromChunksOnlyWithoutHistory
// for typed parses, whose history is the typed memo: a Node parse leaves none, and the reverse.
func TestTypedDocumentParsesFromChunksOnlyWithoutHistory(t *testing.T) {
	main := typedTestRules()
	d := &Document{State: testDocumentState(main.Rule, "aa", sxirinput.CodePoints)}
	o := parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth}
	typed := func() error {
		_, err := TypedDocumentParse(d, main, o, noChunks{}, nil, func(v any) any { return v })
		return err
	}
	node := func() error { _, err := d.State.parse(o); return err }
	nodeMain, _ := documentTestRules()
	d.State.root.Body = nodeMain.Body
	for _, s := range []struct {
		what     string
		oneByOne bool
		act      func() error
	}{
		{"the first typed parse", false, typed},
		{"a typed parse after an edit", true, func() error {
			if err := d.State.edit(2, 2, "a"); err != nil {
				t.Fatal(err)
			}
			return typed()
		}},
		{"the first Node parse of a Document that typed parses parsed", false, node},
		{"a typed parse after a Node parse", true, typed},
		{"the first typed parse after ResetHistory", false, func() error { d.ResetHistory(); return typed() }},
	} {
		if err := s.act(); err != nil {
			t.Fatalf("%s: %v", s.what, err)
		}
		if d.State.stats.oneByOne != s.oneByOne {
			t.Fatalf("%s: values one by one %v, want %v", s.what, d.State.stats.oneByOne, s.oneByOne)
		}
	}
}

// TestReusingParsesTakeNoArenaChunk checks that a typed parse that may reuse earlier values allocates
// every arena slice on its own, and counts each by its own size.
func TestReusingParsesTakeNoArenaChunk(t *testing.T) {
	size := uint64(unsafe.Sizeof(TSeq{}))
	for _, used := range []int{0, 3} {
		// A fresh arena, and one whose chunk an earlier slice has started.
		var a tarena[TSeq]
		if used > 0 {
			a.slice(used)
		}
		a.oneByOne()
		var got []*TSeq
		for n := 1; n <= 4; n++ {
			s := a.slice(n)
			if len(s) != n || cap(s) != n {
				t.Fatalf("slice(%d) has length %d and capacity %d", n, len(s), cap(s))
			}
			got = append(got, &s[0])
		}
		for _, c := range a.chunks {
			for _, p := range got {
				if uintptr(unsafe.Pointer(p))-uintptr(unsafe.Pointer(&c[0])) < uintptr(len(c))*uintptr(size) {
					t.Fatalf("after %d values, a slice comes from a chunk", used)
				}
			}
		}
		if len(a.chunks) != min(used, 1) {
			t.Fatalf("after %d values, the arena has %d chunks", used, len(a.chunks))
		}
		want := uint64(10) * size
		if used > 0 {
			want += uint64(tchunk) * size
		}
		if got := a.bytes(); got != want {
			t.Fatalf("after %d values, the arena counts %d bytes, want %d", used, got, want)
		}
	}
}
