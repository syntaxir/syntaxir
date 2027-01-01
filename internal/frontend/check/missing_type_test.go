package check

import "testing"

// TestMissingTypeNamed checks that Model.MissingType is true exactly when the grammar names the
// type missing, wherever it names a type, or uses #missing: the generators declare the missing
// values by it.
func TestMissingTypeNamed(t *testing.T) {
	t.Parallel()
	const word = "\nrule word = [a-z]+"
	action := func(a string) string { return "@start\nrule main = m:word $$ => " + a + word }
	for _, c := range []struct {
		name, src string
		want      bool
	}{
		{"none", action(`$m.(_)`), false},
		{"other casts and lists", action(`([]error{}, $m.(_).(error), $m.(_).(*(string, int)))`), false},
		{"error field", "type S = { E []error }\n" + action(`S{}`), false},
		{"insertion", "@start\nrule main = m:\";\" #missing", true},
		{"rule type", "@start\nrule main = m:word\nrule w missing = m:word => $m.(_).(missing)" + word, true},
		{"struct field", "type S = { M []*missing }\n" + action(`S{}`), true},
		{"alias", "type A ~ node[string] | missing\n" + action(`$m`), true},
		{"node type value", "type M = node[missing]\n" + action(`$m`), true},
		{"node type value nested", "type M = node[[]missing]\n" + action(`$m`), true},
		{"cast", action(`$m.(_).(missing)`), true},
		{"grouped cast", action(`($m.(_)).((missing))`), true},
		{"cast to list", action(`$m.(_).([]missing)`), true},
		{"cast to optional", action(`$m.(_).(*missing)`), true},
		{"cast to tuple", action(`$m.(_).((string, []missing))`), true},
		{"cast to join", action(`$m.(_).(missing | string)`), true},
		{"cast to node", action(`$m.(_).(node[missing])`), true},
		{"cast in a cast", action(`$m.(_).(missing).(error)`), true},
		{"cast in a tuple", action(`(1, $m.(_).(missing))`), true},
		{"cast in a call", action(`len(list($m.(_).(missing)))`), true},
		{"cast in a function", action(`map(list($m.(_)), (x) => x.(missing))`), true},
		{"list constructor", action(`[]missing{}`), true},
		{"nested list constructor", action(`[][]*missing{}`), true},
		{"predicate", "@start\nrule main = m:word &{ $m.(_).(missing) != nil }" + word, true},
		{"operator action", "@start\nrule main = #operators {\n  operand n:[0-9] => $n.(_).(missing)\n  level { infix left \"+\" => $lhs }\n}", true},
		{"inline action", "@start\nrule main = (m:word => $m.(_).(missing))" + word, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := mustCompile(t, c.src).MissingType; got != c.want {
				t.Errorf("MissingType = %v, want %v\n%s", got, c.want, c.src)
			}
		})
	}
}
