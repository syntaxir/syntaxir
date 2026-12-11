package value_test

import (
	"reflect"
	"testing"

	"syntaxir.dev/sxir/pkg/compiler"
	"syntaxir.dev/sxir/pkg/grammar"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// Two parses of the same input give trees that value.Equal finds equal, on the bytecode VM and on
// the reference parser, while reflect.DeepEqual, which compares the unsafe.Pointer through which a
// node holds its payload by address, does not; another input gives a tree that Equal tells apart.
func TestEqualOfSeparateParses(t *testing.T) {
	g := grammar.FromString("pairs.sxir", `type Pair = { Key node[string]; Value node[string] }

@start
rule main = ws ps:pair+ $$ => $ps
rule pair Pair = k:key "=" v:value ";"? ws => Pair{Key: $k, Value: $v}
rule key = [a-z]+ #atomic
rule value = [0-9]+ #atomic
rule ws = [ \t\n]*
`)
	vm, err := compiler.Compile(g)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := compiler.NewReferenceParser(g)
	if err != nil {
		t.Fatal(err)
	}
	parse := func(input string) []value.Node {
		var out []value.Node
		for _, p := range []runtime.Parser{vm, ref} {
			n, err := p.Parse(input)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, n)
		}
		return out
	}
	a, b, c := parse("x=1; y=22"), parse("x=1; y=22"), parse("x=1; y=23")
	for i := range a {
		if !value.Equal(a[i], b[i]) {
			t.Errorf("parser %d: two parses of one input differ: %v and %v", i, a[i], b[i])
		}
		if reflect.DeepEqual(a[i], b[i]) {
			t.Errorf("parser %d: reflect.DeepEqual compares two parses equal; the doc comment of Equal says it does not", i)
		}
		if value.Equal(a[i], c[i]) {
			t.Errorf("parser %d: parses of two inputs compare equal", i)
		}
	}
	if !value.Equal(a[0], a[1]) {
		t.Errorf("the VM and the reference parser differ: %v and %v", a[0], a[1])
	}
}
