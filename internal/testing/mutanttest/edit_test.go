package mutanttest

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEditApply(t *testing.T) {
	for _, c := range []struct {
		name string
		edit Edit
		src  string
		want string
		err  string
	}{
		{name: "one copy", edit: Edit{File: "a.go", Old: "x", New: "y"}, src: "a x b", want: "a y b"},
		{name: "every counted copy", edit: Edit{File: "a.go", Old: "x", New: "y", Count: 2}, src: "x x", want: "y y"},
		{name: "absent", edit: Edit{File: "a.go", Old: "z", New: "y"}, src: "x", err: `"z" occurs 0 times in a.go, want 1`},
		{name: "more copies than counted", edit: Edit{File: "a.go", Old: "x", New: "y"}, src: "x x", err: `"x" occurs 2 times in a.go, want 1`},
		{name: "fewer copies than counted", edit: Edit{File: "a.go", Old: "x", New: "y", Count: 3}, src: "x x", err: `"x" occurs 2 times in a.go, want 3`},
		{name: "no text", edit: Edit{File: "a.go", New: "y"}, src: "x", err: "the edit of a.go has no text to replace"},
	} {
		got, err := c.edit.Apply(c.src)
		switch {
		case c.err == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.err == "" && got != c.want:
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		case c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)):
			t.Errorf("%s: error %v, want %q", c.name, err, c.err)
		}
	}
}

// TestEditJSON checks the form in which the library patches of codegentest carry an edit: Count is left out
// when it is 0, so that an edit of one copy reads as {File, Old, New}.
func TestEditJSON(t *testing.T) {
	b, err := json.Marshal(Edit{File: "a.go", Old: "x", New: "y"})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"File":"a.go","Old":"x","New":"y"}`; string(b) != want {
		t.Errorf("got %s, want %s", b, want)
	}
	var e Edit
	if err := json.Unmarshal([]byte(`{"File":"a.go","Old":"x","New":"y","Count":2}`), &e); err != nil {
		t.Fatal(err)
	}
	if e.Copies() != 2 {
		t.Errorf("Copies() = %d, want 2", e.Copies())
	}
}
