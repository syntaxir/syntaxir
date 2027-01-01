package codegentest

// MissingTypeCases returns typed grammars that name the type missing and use no #missing, one for
// each place a grammar names a type: the typed values of each need the declarations of the missing
// values.
func MissingTypeCases() []Case {
	const word = "\nrule word = [a-z]+"
	action := func(name, a string) Case {
		return Case{Name: name, Src: "@start\nrule main = m:word $$ => " + a + word}
	}
	decl := func(name, d, a string) Case {
		c := action(name, a)
		c.Src = d + "\n" + c.Src
		return c
	}
	return []Case{
		{Name: "rule_type", Src: "@start\nrule main = m:word\nrule w missing = m:word => $m.(_).(missing)" + word},
		decl("struct_field", "type S = { M []*missing }", `S{}`),
		decl("alias", "type A ~ node[string] | missing", `$m`),
		decl("node_type_value", "type M = node[missing]", `$m`),
		decl("node_type_value_nested", "type M = node[[]missing]", `$m`),
		action("cast", `$m.(_).(missing)`),
		action("cast_to_list", `$m.(_).([]missing)`),
		action("cast_to_optional", `$m.(_).(*missing)`),
		action("cast_to_tuple", `$m.(_).((string, []missing))`),
		action("cast_to_join", `$m.(_).(missing | string)`),
		action("cast_to_node", `$m.(_).(node[missing])`),
		action("cast_of_cast", `$m.(_).(missing).(error)`),
		action("cast_in_tuple", `(1, $m.(_).(missing))`),
		action("cast_in_function", `map(list($m.(_)), (x) => x.(missing))`),
		decl("cast_in_field", "type S = { E error }", `S{E: $m.(_).(missing)}`),
		action("list_constructor", `[]missing{}`),
		action("nested_list_constructor", `[][]*missing{}`),
		{Name: "predicate", Src: "@start\nrule main = m:word &{ $m.(_).(missing) != nil }" + word},
		{Name: "operator_action", Src: "@start\nrule main = #operators {\n  operand n:[0-9] => $n.(_).(missing)\n  level { infix left \"+\" => $lhs }\n}"},
		{Name: "inline_action", Src: "@start\nrule main = (m:word => $m.(_).(missing))" + word},
	}
}
