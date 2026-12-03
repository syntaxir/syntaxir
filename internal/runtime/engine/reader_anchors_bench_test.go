//go:build !sxir_budget_controls_reference

package engine

import (
	"fmt"
	"strings"
	"testing"
)

// readerAnchorsGrammar returns the grammar of BenchmarkReaderAnchors at nesting depth depth: the top
// rule's committed path nests depth captures of sequences at one position around the repetition of
// the items, each of which records an anchor on that path where one would keep the same input. At
// depth 1 the repetition is captured alone. The input has no "#", so the optionals match nothing.
func readerAnchorsGrammar(depth int) string {
	e := "xs:item*"
	for i := 2; i <= depth; i++ {
		e = fmt.Sprintf("l%d:(%s \"#\"?)", i, e)
	}
	return "rule main = " + e + " \"!\"\nrule item = [a-z] [0-9]?"
}

// readerAnchorsDepths are the nesting depths of BenchmarkReaderAnchors.
var readerAnchorsDepths = []int{1, 4, 16}

// readerAnchorsInput is the input of BenchmarkReaderAnchors: items of about 1 MiB.
var readerAnchorsInput = strings.Repeat("a1b", 1<<20/3) + "!"

// TestReaderAnchorsDepth checks the grammar of BenchmarkReaderAnchors: with reader-commits on, the
// most anchors that a reader parse holds grows with the nesting depth while its window stays bounded,
// and with reader-commits off it records no anchor of the grammar and keeps the whole input.
func TestReaderAnchorsDepth(t *testing.T) {
	t.Parallel()
	in := strings.Repeat("a1b", 2000) + "!"
	o := ParseOptions{Backend: Bytecode}
	var prev watermark
	for i, d := range readerAnchorsDepths {
		on, _ := compileReaderCommits(t, readerAnchorsGrammar(d), 1)
		off, _ := compileReaderCommits(t, readerAnchorsGrammar(d), 0)
		w, x := watermarkState(t, on, in, o), watermarkState(t, off, in, o)
		t.Logf("depth %d: on %+v, off %+v", d, w, x)
		if w.window >= len(in)/2 || i > 0 && w.anchors <= prev.anchors {
			t.Errorf("depth %d with reader-commits on: %d anchors (%d at the depth before) and a window of %d units of %d, want more anchors and the window below half", d, w.anchors, prev.anchors, w.window, len(in))
		}
		if x.window < len(in) || x.anchors > 1 {
			t.Errorf("depth %d with reader-commits off: %d anchors and a window of %d units of %d, want at most the frame's anchor and the whole input", d, x.anchors, x.window, len(in))
		}
		prev = w
	}
}

// BenchmarkReaderAnchors measures the cost of the anchors of expressions nested at one position with
// the watermark in place: for the grammar at each nesting depth, with reader-commits off and on, a
// parse of the string and a parse from a reader, on the bytecode VM. It reports the time per byte
// (MB/s), and for a reader parse the most anchors held and the units that its window holds at its
// end.
func BenchmarkReaderAnchors(b *testing.B) {
	for _, d := range readerAnchorsDepths {
		for _, on := range []int{0, 1} {
			prog, _ := compileReaderCommits(b, readerAnchorsGrammar(d), on)
			o := ParseOptions{Backend: Bytecode}
			name := fmt.Sprintf("depth=%d/commits=%s", d, map[int]string{0: "off", 1: "on"}[on])
			b.Run(name+"/string", func(b *testing.B) {
				b.SetBytes(int64(len(readerAnchorsInput)))
				b.ReportAllocs()
				for b.Loop() {
					if _, err := prog.ParseWith("main", readerAnchorsInput, o); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run(name+"/reader", func(b *testing.B) {
				b.SetBytes(int64(len(readerAnchorsInput)))
				b.ReportAllocs()
				for b.Loop() {
					if _, err := prog.ParseReaderWith("main", strings.NewReader(readerAnchorsInput), o); err != nil {
						b.Fatal(err)
					}
				}
				w := watermarkState(b, prog, readerAnchorsInput, o)
				b.ReportMetric(float64(w.anchors), "anchors")
				b.ReportMetric(float64(w.window), "window-units")
			})
		}
	}
}
