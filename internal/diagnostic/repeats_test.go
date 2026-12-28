package diagnostic

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value"
)

func TestMistakes(t *testing.T) {
	strict := &value.SyntaxError{Pos: 9, Expected: []string{`";"`, "[0-9]"}}
	again := &value.SyntaxError{Pos: 9, Expected: []string{`";"`}}
	other := &value.SyntaxError{Pos: 9, Expected: []string{`")"`}}
	said := &value.SyntaxError{Pos: 9, Expected: []string{`";"`}, Messages: []string{"unclosed call"}}
	elsewhere := &value.SyntaxError{Pos: 30, Expected: []string{`";"`}}
	for _, c := range []struct {
		name       string
		list, want value.SyntaxErrors
	}{
		{"none", nil, nil},
		{"one mistake that both passes report", value.SyntaxErrors{strict, again}, value.SyntaxErrors{strict}},
		{"two different errors at one place", value.SyntaxErrors{strict, other, said}, value.SyntaxErrors{strict, other, said}},
		{"the strict error elsewhere", value.SyntaxErrors{elsewhere, again}, value.SyntaxErrors{elsewhere, again}},
		{"a later mistake stays", value.SyntaxErrors{strict, again, elsewhere}, value.SyntaxErrors{strict, elsewhere}},
	} {
		if got := Mistakes(c.list); !slices.Equal(got, c.want) {
			t.Errorf("%s: Mistakes(%v) = %v, want %v", c.name, c.list, got, c.want)
		}
	}
}
