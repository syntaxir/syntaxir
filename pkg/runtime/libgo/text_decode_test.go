package libgo

import (
	"strings"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// The first text of a code-point input containing invalid UTF-8 decodes it once; later texts are
// substrings of the decoded input.
func TestTextDecodesInvalidInputOnce(t *testing.T) {
	source := strings.Repeat("é\xff", 1000)
	want := strings.ToValidUTF8(source, "�")
	for _, controlled := range []bool{false, true} {
		p := &Parser{unit: sxirinput.CodePoints}
		if controlled {
			p.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 30}))
		}
		p.setSource(source, true, false)
		if len(p.offs) != 0 {
			t.Fatal("invalid input has an offset table before any text")
		}
		if got := p.Text(0, 2000); got != want {
			t.Fatalf("controlled=%t: text differs", controlled)
		}
		if got := p.Text(1, 1999); got != want[len("é"):len(want)-len("�")] {
			t.Fatalf("controlled=%t: decoded substring differs", controlled)
		}
		// A new source discards the decoded one.
		p.setSource("a\xfeb", true, false)
		if p.decoded || len(p.offs) != 0 {
			t.Fatal("a new source kept the decoded one")
		}
		if got := p.Text(0, 3); got != "a�b" {
			t.Fatalf("text of a new source %q", got)
		}
	}
}

// A recognition's input has no offset table until its first text, which builds it in the buffer of
// an earlier parse; texts then slice the source as with a table built while decoding.
func TestRecognitionOffsetsOnFirstText(t *testing.T) {
	source := strings.Repeat("aé€😀", 100)
	eager := &Parser{unit: sxirinput.CodePoints}
	eager.setSource(source, true, false)
	p := &Parser{unit: sxirinput.CodePoints}
	p.setSource(source, true, false)
	buf := &p.offs[:1][0]
	p.setSource(source, false, false)
	if len(p.offs) != 0 || p.decoded {
		t.Fatal("a recognition's input has an offset table before any text")
	}
	for _, r := range [][2]int{{0, 400}, {1, 3}, {397, 400}, {200, 200}} {
		if got, want := p.Text(r[0], r[1]), eager.Text(r[0], r[1]); got != want {
			t.Fatalf("Text(%d, %d) = %q, want %q", r[0], r[1], got, want)
		}
	}
	if &p.offs[0] != buf {
		t.Fatal("the offset table did not reuse the buffer of the earlier parse")
	}
	if p.src != source {
		t.Fatal("a valid source was replaced")
	}
}
