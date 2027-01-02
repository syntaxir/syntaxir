package document_test

import (
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
)

// TestLongLooksMemoBytes measures the memory of a memo whose entries are the worst for its cell: calls that match
// one word and fail far behind it, at an expectation. Beside the distances of such a call the cell has no room
// for an expectation, so in a parse that records them nearly each of the entries takes 72 bytes, an extension of 48
// beside the 24 of its cell and its value. A parse that records none keeps the same entries in the 24 alone.
func TestLongLooksMemoBytes(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = (a+ ";")* $$
rule a = b "-"?
rule b = c "-"?
rule c = d "-"?
rule d = w (`+strings.Repeat(`"abc " `, 25)+`"!")?
rule w = [a-z]+ " "`)
	text := strings.Repeat(strings.Repeat("abc ", 400)+";", 20)
	for _, c := range []struct {
		expectations bool
		least, most  float64 // bytes for each entry that looks far, with the chunks that are not full, above 24 for each other one
	}{{false, 24, 25}, {true, 72, 80}} {
		o := ParseOptions{Expectations: c.expectations}
		d, err := prog.NewDocumentWith("main", text, o)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.ParseWith(o); err != nil {
			t.Fatal(err)
		}
		n, long := 0, 0
		d.Memo().Each(func(x state.MemoStored) {
			n++
			if int(x.Far)-int(x.End) >= 64 && len(x.Exps) != 0 {
				long++
			}
		})
		if 4*long < 3*n {
			t.Fatalf("only %d of %d entries fail 64 characters or more past their end", long, n)
		}
		total := float64(d.Memo().ChargedBytes() - d.Memo().SlotStorage())
		if per := (total - float64(24*(n-long))) / float64(long); per < c.least || per > c.most {
			t.Errorf("recorded expectations %t: %d entries of %d that look far take %.1f bytes each, want %g to %g", c.expectations, long, n, per, c.least, c.most)
		}
	}
}
