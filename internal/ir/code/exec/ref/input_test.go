package ref

import "testing"

func TestInput(t *testing.T) {
	// Offsets: a 0, é 1, \n 3, I 4, f 5, \r 6, the end 7.
	in := NewInput("aé\nIf\r")
	if r, size, ok := in.At(1); r != 'é' || size != 2 || !ok {
		t.Fatalf("At(1) = %q %d %v", r, size, ok)
	}
	if _, _, ok := in.At(in.Len()); ok {
		t.Fatal("a code point past the end")
	}
	if r, size, ok := NewInput("a\xffb").At(1); r != '�' || size != 1 || !ok {
		t.Fatalf("an invalid byte reads as %q %d %v", r, size, ok)
	}
	if !in.HasPrefix(4, "if", true) || in.HasPrefix(4, "if", false) || !in.HasPrefix(4, "If", false) || in.HasPrefix(5, "f\r\n", false) || !in.HasPrefix(1, "é\n", false) {
		t.Fatal("HasPrefix")
	}
	if got := in.Slice(1, 4); got != "é\n" {
		t.Fatalf("Slice = %q", got)
	}
	if !in.Within(1, 7) || in.Within(2, 1) || in.Within(0, 8) || in.Within(-1, 0) {
		t.Fatal("Within")
	}
	for off, want := range map[int]int{0: 0, 1: 1, 3: 2, 4: 3, 7: 6, 9: 8} {
		if got := in.Position(off); got != want {
			t.Errorf("Position(%d) = %d, want %d", off, got, want)
		}
	}
	az := Ranges{Ranges: [][2]rune{{'a', 'z'}}}
	if !in.MatchClass(0, az) || in.MatchClass(4, az) || in.MatchClass(in.Len(), az) {
		t.Fatal("MatchClass")
	}
	if !(Ranges{Ranges: az.Ranges, Negated: true}).Contains('I') {
		t.Fatal("a negated class")
	}
	for _, c := range []struct {
		pos, anchor int
		want        bool
	}{
		{0, BeginInput, true}, {1, BeginInput, false}, {7, EndInput, true}, {6, EndInput, false},
		{4, BeginLine, true}, {5, BeginLine, false}, {8, BeginLine, false}, {3, EndLine, true}, {6, EndLine, true}, {7, EndLine, true}, {5, EndLine, false},
	} {
		if got := in.AtAnchor(c.pos, c.anchor); got != c.want {
			t.Errorf("AtAnchor(%d, %d) = %v", c.pos, c.anchor, got)
		}
	}
}
