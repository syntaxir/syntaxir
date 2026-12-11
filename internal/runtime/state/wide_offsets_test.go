package state

import (
	"strings"
	"testing"
	"unicode/utf8"
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// charBounds returns the byte offsets of the characters of the source s under the code-point unit, an
// invalid byte being a character of its own, followed by the end of s: character i spans
// [bounds[i], bounds[i+1]).
func charBounds(s string) []int {
	bounds := []int{0}
	for i := 0; i < len(s); {
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
		bounds = append(bounds, i)
	}
	return bounds
}

// A code-point source too large for int32 offsets still gives text without copying, and its positions
// convert both ways. Text takes byte offsets at character boundaries: under the code-point unit every
// offset the parser holds is one, so the ranges below are the boundaries of the source.
func TestTextOfSourceBeyondInt32Offsets(t *testing.T) {
	old := offsLimit
	offsLimit = 64
	defer func() { offsLimit = old }()
	valid := strings.Repeat("aé世😀", 50)
	invalid := strings.Repeat("aé\xff😀", 50)
	type maker struct {
		name string
		make func(s string) *Input
	}
	makers := []maker{
		{"NewTextInput", func(s string) *Input { in := NewTextInput(s, input.CodePoints, true); return &in }},
		{"NewTextInput/lazy", func(s string) *Input { in := NewTextInput(s, input.CodePoints, false); return &in }},
		{"setSource", func(s string) *Input {
			in := NewTextInput("x", input.CodePoints, false)
			in.Bs = []byte(s)
			in.setSource(s)
			return &in
		}},
	}
	if BudgetControlsEnabled {
		makers = append(makers, maker{"controlled", func(s string) *Input {
			c := NewBudgetControl(nil, runtime.Limits{Compute: 1 << 30})
			in := NewControlledTextInput(s, input.CodePoints, true, nil, c)
			return &in
		}})
	}
	for _, m := range makers {
		for _, tc := range []struct {
			name, source string
			shares       bool
		}{{"valid", valid, true}, {"invalid", invalid, false}} {
			in := m.make(tc.source)
			bounds := charBounds(tc.source)
			n := len(bounds) - 1
			if in.Count() != n {
				t.Fatalf("%s/%s: %d code points, want %d", m.name, tc.name, in.Count(), n)
			}
			// The text of a range is the text of its source bytes, with each invalid byte as U+FFFD. The
			// ranges are whole, middle, empty and last character.
			for _, r := range [][2]int{{0, n}, {3, 40}, {10, 10}, {n - 1, n}} {
				lo, hi := bounds[r[0]], bounds[r[1]]
				want := strings.ToValidUTF8(tc.source[lo:hi], "�")
				if got := in.Text(lo, hi); got != want {
					t.Fatalf("%s/%s: text[%d %d] = %q, want %q", m.name, tc.name, lo, hi, got, want)
				}
			}
			// Above the offset limit the positions convert through the positions converter, both ways.
			for _, i := range []int{0, 1, 3, 40, n - 1, n} {
				if got := in.ByteIndex(i); got != bounds[i] {
					t.Fatalf("%s/%s: ByteIndex(%d) = %d, want %d", m.name, tc.name, i, got, bounds[i])
				}
				if got := in.PositionOf(bounds[i]); got != i {
					t.Fatalf("%s/%s: PositionOf(%d) = %d, want %d", m.name, tc.name, bounds[i], got, i)
				}
			}
			if tc.shares {
				lo := bounds[1]
				if got := in.Text(lo, bounds[n-1]); unsafe.StringData(got) != unsafe.StringData(tc.source[lo:]) {
					t.Fatalf("%s: text copied", m.name)
				}
			}
			if allocs := testing.AllocsPerRun(10, func() { _ = in.Text(bounds[2], bounds[n-2]) }); allocs != 0 {
				t.Fatalf("%s/%s: text allocates %v", m.name, tc.name, allocs)
			}
		}
	}
}
