package libgo

import (
	"slices"
	"testing"
	"unicode/utf8"
)

// TestPrepareCodePoints checks the preparation against a plain decoding, for inputs that are all
// ASCII, that have as many code points as bytes without being ASCII (invalid bytes), and others.
func TestPrepareCodePoints(t *testing.T) {
	for _, s := range []string{"", "a", "{\"a\": [1, 2]}\n", "\xff", "a\xffb", "\x80\x80", "日本", "a日", "\xef\xbf\xbd", "abc\x7f"} {
		n := utf8.RuneCountInString(s)
		var want []rune
		var wantOffs []int32
		for off, r := range s {
			want = append(want, r)
			wantOffs = append(wantOffs, int32(off))
		}
		wantOffs = append(wantOffs, int32(len(s)))
		for _, withOffs := range []bool{false, true} {
			rs := make([]rune, n)
			// Garbage in the buffers, as a reused buffer holds.
			for i := range rs {
				rs[i] = -1
			}
			var offs []int32
			if withOffs {
				offs = make([]int32, n+1)
				for i := range offs {
					offs[i] = -1
				}
			}
			valid := prepareCodePoints(s, rs, offs)
			if valid != utf8.ValidString(s) {
				t.Errorf("%q: valid %v", s, valid)
			}
			if !slices.Equal(rs, want) && !(len(rs) == 0 && len(want) == 0) {
				t.Errorf("%q: code points %v, want %v", s, rs, want)
			}
			if withOffs && !slices.Equal(offs, wantOffs) {
				t.Errorf("%q: offsets %v, want %v", s, offs, wantOffs)
			}
		}
	}
}
