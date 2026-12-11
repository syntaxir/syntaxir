//go:build !sxir_budget_controls_reference

package engine

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/statetest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// nestedTextGrammar takes the text of every level of a nesting: the texts sum to the square of
// the depth, so the parse is linear only if a text costs a constant.
const nestedTextGrammar = `rule main = v:a $$ => $v
rule a = s:("(" a ")" / [^()]) => text($s)`

func nestedTextInput(depth int, center string) string {
	return strings.Repeat("(", depth) + center + strings.Repeat(")", depth)
}

// leastParseBudget returns the smallest budget with which parse finishes, by bisection.
func leastParseBudget(t *testing.T, parseFn func(budget uint64) error) uint64 {
	t.Helper()
	finishes := func(budget uint64) bool {
		err := parseFn(budget)
		if errors.Is(err, runtime.ErrLimit) {
			return false
		}
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		return true
	}
	lo, hi := uint64(0), uint64(1)
	for !finishes(hi) {
		lo, hi = hi, hi*2
	}
	for hi-lo > 1 {
		if mid := lo + (hi-lo)/2; finishes(mid) {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}

// assertLinearText checks that the least budget of a parse of each depth grows in proportion to
// the depth: doubling it at most a little more than doubles the cost, where the cost of texts
// that copy would quadruple it.
func assertLinearText(t *testing.T, depths []int, parseFn func(depth int, budget uint64) error) {
	t.Helper()
	var costs []uint64
	for _, depth := range depths {
		costs = append(costs, leastParseBudget(t, func(budget uint64) error { return parseFn(depth, budget) }))
	}
	for i := 1; i < len(costs); i++ {
		if ratio := float64(costs[i]) / float64(costs[i-1]); ratio > 2.3 {
			t.Fatalf("cost at depths %v is %v: doubling the depth multiplies it by %.2f", depths, costs, ratio)
		}
	}
}

func TestTextCostIsConstantInWholeInputs(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, nestedTextGrammar)
	inputs := []struct {
		name   string
		unit   input.PositionUnit
		center string
	}{
		{"bytes", input.Bytes, "x"},
		{"code points", input.CodePoints, "é"},
		{"invalid UTF-8", input.CodePoints, "\xff"},
	}
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, in := range inputs {
			t.Run(fmt.Sprintf("%v/%s", b, in.name), func(t *testing.T) {
				t.Parallel()
				n, err := prog.ParseWith("main", nestedTextInput(2, in.center), ParseOptions{Backend: b, Unit: in.unit})
				if want := "((" + strings.ToValidUTF8(in.center, "�") + "))"; err != nil || !n.IsValid() || n.Value() != any(want) {
					t.Fatalf("value %v, %v; want %q", n, err, want)
				}
				assertLinearText(t, []int{1024, 2048, 4096}, func(depth int, budget uint64) error {
					_, err := prog.ParseWith("main", nestedTextInput(depth, in.center), ParseOptions{Backend: b, Unit: in.unit, Limits: runtime.Limits{Compute: budget}})
					return err
				})
			})
		}
	}
}

func TestTextDecodesInvalidInputOnce(t *testing.T) {
	t.Parallel()
	source := strings.Repeat("é\xff", 1000)
	want := strings.ToValidUTF8(source, "�")
	c := state.NewBudgetControl(nil, runtime.Limits{Compute: 1 << 30})
	in := state.NewControlledTextInput(source, input.CodePoints, false, nil, c)

	// Decoding the input is no event: it counts no unit, so a limit with no room does not stop it.
	c.Limits.Compute = c.Used
	var got string
	if err := statetest.CatchFatal(t, func() { got = in.Text(0, len(source)) }); err != nil || got != want || c.Used != c.Limits.Compute {
		t.Fatalf("decoding with no room: error %v, counted %d", err, c.Used-c.Limits.Compute)
	}
	c.Limits.Compute = 1 << 30
	used := c.Used
	if got := in.Text(len("é"), len(source)-len("\xff")); got != want[len("é"):len(want)-len("�")] {
		t.Fatal("decoded substring differs")
	}
	if c.Used != used {
		t.Fatalf("text of a decoded input spent %d", c.Used-used)
	}

	// An edit of a flat Document decodes its source again.
	doc := state.NewTextInput("a\xffb", input.CodePoints, false)
	if got := doc.Text(0, len("a\xffb")); got != "a�b" {
		t.Fatalf("text %q", got)
	}
	doc.Replace(1, 2, "\xfe\xfd")
	if got := doc.Text(0, len("a\uFFFD\uFFFDb")); got != "a��b" { // Replace stores the text as valid UTF-8 under code points
		t.Fatalf("text after an edit %q", got)
	}
}

func TestDocumentPieceTextFlattensOnce(t *testing.T) {
	t.Parallel()
	if !state.DocumentPieceInput {
		t.Skip("piece input is disabled")
	}
	for _, unit := range []input.PositionUnit{input.Bytes, input.CodePoints} {
		orig := strings.Repeat("é", 8192)
		origAt := func(i int) int { // the byte offset of position i of the source before the edit
			if unit == input.Bytes {
				return i
			}
			return len(string([]rune(orig)[:i]))
		}
		pieces := state.NewDocumentPieces(orig, unit)
		pieces.Replace(origAt(10), origAt(11), "x\xff")
		c := state.NewBudgetControl(nil, runtime.Limits{Compute: 1 << 30})
		in := state.Input{Unit: unit, Eof: true, BaseLine: 1, BaseCol: 1, Pieces: pieces, Control: c}
		flat := strings.Repeat("é", 8192)
		if unit == input.Bytes {
			flat = flat[:10] + "x\xff" + flat[11:]
		} else {
			flat = string([]rune(flat)[:10]) + "x�" + string([]rune(flat)[11:])
		}
		at := func(i int) int { // the byte offset of position i of flat
			if unit == input.Bytes {
				return i
			}
			return len(string([]rune(flat)[:i]))
		}
		n := pieces.N
		// A text within one piece neither copies nor flattens.
		if got := in.Text(at(100), at(200)); got != flat[at(100):at(200)] || c.Used != 0 || pieces.FullOK {
			t.Fatalf("%v: text within a piece spent %d (flattened %t)", unit, c.Used, pieces.FullOK)
		}
		// Texts across pieces are copied while the copies stay shorter than the document;
		// the one that would reach its length flattens the document.
		for range (n - 1) / (at(100) - at(5)) { // the copies are in bytes: 95 characters in Bytes, more in code points
			if got := in.Text(at(5), at(100)); got != flat[at(5):at(100)] || pieces.FullOK {
				t.Fatalf("%v: crossing text differs or flattened early: got %q (%d bytes) want %q, flattened %t", unit, got, len(got), flat[at(5):at(100)], pieces.FullOK)
			}
		}
		if got := in.Text(at(5), at(100)); got != flat[at(5):at(100)] || !pieces.FullOK {
			t.Fatalf("%v: crossing text differs or did not flatten", unit)
		}
		if c.Used > uint64(4*len(flat)) {
			t.Fatalf("%v: copies and flattening spent %d for a document of %d bytes", unit, c.Used, len(flat))
		}
		used := c.Used
		units := len(flat) // the positions of the whole text, in the unit
		if unit != input.Bytes {
			units = len([]rune(flat))
		}
		for _, r := range [][2]int{{0, units}, {3, units - 3}, {9, 12}} {
			if got := in.Text(at(r[0]), at(r[1])); got != flat[at(r[0]):at(r[1])] {
				t.Fatalf("%v: text %v differs", unit, r)
			}
		}
		if c.Used != used {
			t.Fatalf("%v: texts of a flattened document spent %d", unit, c.Used-used)
		}
		// An edit discards the flattened copy and the count of copies.
		pieces.Replace(at(0), at(1), "y")
		if pieces.FullOK {
			t.Fatalf("%v: an edit kept the flattened copy", unit)
		}
		if got := in.Text(0, 1+at(12)-at(1)); got[0] != 'y' || got[1:] != flat[at(1):at(12)] || pieces.FullOK {
			t.Fatalf("%v: text after an edit %q", unit, got)
		}
	}
}
