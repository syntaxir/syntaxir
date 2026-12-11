package engine

import (
	"errors"
	"strings"
	"testing"
	"testing/iotest"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestStreamCodePointsMultiDiscard checks that the elements of a stream of non-ASCII text publish the
// positions of the code-point unit as the batch parse of the same text does, over an input long enough
// that the stream discards its committed input several times. The stream's converter covers the live
// window from its base and counts the characters before it (the base count), so a position after a
// discard must count every character before it, not only those of the window.
func TestStreamCodePointsMultiDiscard(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, "rule streamed = items:main* #stream\nrule main = [日本語😀é]+ #atomic \"\\n\"")
	input := strings.Repeat("日本語😀é\n", 20000)
	var elements []string
	err := prog.ParseStreamWith("streamed", strings.NewReader(input), func(n value.Node) error {
		elements = append(elements, codegentest.ResultJSON(n, nil))
		return nil
	}, ParseOptions{Unit: sxirinput.CodePoints})
	if err != nil {
		t.Fatal(err)
	}
	whole, err := prog.ParseWith("streamed", input, ParseOptions{Unit: sxirinput.CodePoints})
	if err != nil {
		t.Fatal(err)
	}
	pos := valueimpl.NewPositions(input)
	var items []valueimpl.Ref[valueimpl.Node]
	for _, c := range nodes.D(nodes.Stored(whole.Field("items"))).All() {
		items = append(items, c)
	}
	if len(elements) != len(items) || len(elements) != 20000 {
		t.Fatalf("stream delivered %d elements, batch has %d, want 20000", len(elements), len(items))
	}
	for i, c := range items {
		if want := codegentest.ResultJSON(value.NodeAt(c.Node, c.Dist, pos), nil); elements[i] != want {
			t.Fatalf("element %d: stream %s, batch %s", i, elements[i], want)
		}
	}
	// Each line is five class characters and a newline: six characters, so the last element ends at
	// 6*20000 in the code-point unit (its byte end is 22 bytes per line).
	if last := items[len(items)-1]; value.NodeAt(last.Node, last.Dist, pos).End() != 6*20000 {
		t.Fatalf("last element ends at %d, want %d", value.NodeAt(last.Node, last.Dist, pos).End(), 6*20000)
	}
}

// TestStreamMaxInputInsideMultibyteCharacter checks that the Input limit of a stream counts characters
// when the window load stops inside a multibyte character: the stream reads one byte at a time, so
// the byte offset of the limit's character is reached between the bytes of a 4-byte character. The
// limit must be the character count, as in the batch parse, not the byte count.
func TestStreamMaxInputInsideMultibyteCharacter(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, "rule streamed = items:main* #stream\nrule main = [a😀]+ #atomic")
	var le *runtime.LimitError
	// Two characters, a and the 4-byte 😀, are within the limit of 2: the element is delivered.
	var got []string
	err := prog.ParseStreamWith("streamed", iotest.OneByteReader(strings.NewReader("a😀")), func(n value.Node) error {
		got = append(got, codegentest.ResultJSON(n, nil))
		return nil
	}, ParseOptions{Unit: sxirinput.CodePoints, Limits: runtime.Limits{Input: 2}})
	if err != nil || len(got) != 1 {
		t.Fatalf("stream of two characters under a limit of 2: %d elements, %v", len(got), err)
	}
	// A third character is beyond the limit: the stream fails with the limit in characters, and the
	// batch parse fails the same way.
	err = prog.ParseStreamWith("streamed", iotest.OneByteReader(strings.NewReader("a😀a")), func(value.Node) error { return nil },
		ParseOptions{Unit: sxirinput.CodePoints, Limits: runtime.Limits{Input: 2}})
	if !errors.As(err, &le) || le.Kind != runtime.LimitInput || le.Limit != 2 {
		t.Fatalf("stream of three characters under a limit of 2: %v", err)
	}
	_, batchErr := prog.ParseWith("streamed", "a😀a", ParseOptions{Unit: sxirinput.CodePoints, Limits: runtime.Limits{Input: 2}})
	if !errors.As(batchErr, &le) || le.Kind != runtime.LimitInput || le.Limit != 2 {
		t.Fatalf("batch of three characters under a limit of 2: %v", batchErr)
	}
}
