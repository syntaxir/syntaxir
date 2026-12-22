package state

import (
	"strings"
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime/input"
)

// The first text of a code-point source with invalid UTF-8 decodes the input and builds its offset
// table, and a source too large for int32 offsets builds a table of int offsets: the memory count
// holds both, and the decoded input unless it is the source itself.
func TestDecodedSourceCounted(t *testing.T) {
	invalid := strings.Repeat("aé\xff😀", 50)
	valid := strings.Repeat("aé世😀", 50)
	decoded := strings.ToValidUTF8(invalid, "�")
	n := len([]rune(decoded))
	wide := uint64(unsafe.Sizeof(int(0)))
	for _, tc := range []struct {
		name, source string
		limit        int
		want         uint64
	}{
		{"invalid", invalid, offsLimit, uint64(len(decoded)) + uint64(n+1)*4},
		{"invalid/wide", invalid, 64, uint64(len(decoded)) + uint64(n+1)*wide},
		{"valid/wide", valid, 64, uint64(len([]rune(valid))+1) * wide},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := offsLimit
			offsLimit = tc.limit
			defer func() { offsLimit = old }()
			p := &Parser{Input: NewTextInput(tc.source, input.CodePoints, true)}
			before := p.heldBytes()
			_ = p.Text(0, 3)
			if got := p.heldBytes() - before; got != tc.want {
				t.Fatalf("the first text added %d bytes to the count, want %d", got, tc.want)
			}
		})
	}
}
