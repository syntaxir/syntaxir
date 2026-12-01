package state

import (
	"strings"
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/internal/runtime/limits"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// An input in code points whose UTF-8 is longer than the longest input of any parse fails with
// LimitInput, Limit 2^31−1 and Requested its length in bytes, before its code points are counted,
// and the error names the encoding; in Bytes the encoding is the unit, and the error is the Input
// limit's.
func TestCheckInputEncodingLimit(t *testing.T) {
	// CheckInput reads only the length of a text this long before it fails, so the text need not
	// be backed.
	buf := []byte("é")
	long := unsafe.String(&buf[0], limits.MaxInput+1)
	l := runtime.Limits{Input: limits.MaxInput}
	for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
		err := CheckInput(l, long, unit)
		e, ok := err.(*runtime.LimitError)
		if !ok || e.Kind != runtime.LimitInput || e.Limit != limits.MaxInput || e.Requested != limits.MaxInput+1 {
			t.Fatalf("unit %v: %v", unit, err)
		}
		wantEncoding := ""
		if unit == input.CodePoints {
			wantEncoding = "UTF-8"
		}
		if e.Encoding != wantEncoding {
			t.Fatalf("unit %v: encoding %q", unit, e.Encoding)
		}
		if unit == input.CodePoints && !strings.Contains(e.Error(), "in UTF-8") {
			t.Fatalf("message %q does not name the encoding", e.Error())
		}
	}
}
