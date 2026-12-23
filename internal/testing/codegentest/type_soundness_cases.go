package codegentest

// TypeSoundnessCases are grammars at the edges of the checks that keep values in their types
// (spec/proofs/type-soundness.md), which every backend and generated parser must run with values of
// the checked types:
//   - a foldl whose accumulator starts with a node that captures k and takes the nodes of the list,
//     which capture k with a value of another type: the accumulator, and so $k, has the types of
//     both;
//   - a capture of a choice of two rules whose nodes locate it alike with values of different
//     types: it has the join of the two;
//   - a node with a part of the type that is not known in a typed list whose element type has _
//     there, which needs no cast;
//   - the tuple node of an operator without an action, with a part of the type that is not known
//     where the declared type of the rule has _;
//   - predicates that read a capture before it may be made, after a failed alternative and after
//     it is made, whose outcomes decide the parse;
//   - comparisons of an optional int with an int and of a node with nil;
//   - a foldl whose accumulator captures k with a value of a type that is not known and takes nodes
//     that capture k with a node;
//   - comparisons of the values of recovered expressions, which may be errors, with nil;
//   - predicates that read captures of literals that #missing may insert, whose values are then
//     missing errors: an insertion skips no item of its sequence, so each capture is made where
//     the predicate runs, as the checker counts it;
//   - a name captured twice with values of different types, and once in every alternative of a
//     choice, whose nodes hold the capture that survives at the location of its own capture;
//   - captures of a capture's operand and of a spliced group, located through the element they
//     share and through the elements the group adds to its scope.
func TypeSoundnessCases() []Case {
	const g = "rule g = (\"(\" x:g \")\" => list(list($x[0]))) / (\"a\" => list(1))\n"
	return []Case{
		{Name: "type soundness: foldl over nodes whose captures have other types",
			Src:    "rule main = i:(&(k:\"x\") \"x\") xs:(&(k:n) [0-9])* => foldl($i, $xs, (acc, e) => e).$k\nrule n = [0-9] => 1\n",
			Inputs: []string{"x", "x5", "x56"}},
		{Name: "type soundness: a capture located alike in two rules",
			Src:    "rule main = x:(a / b) => $x.$k\nrule a = &(k:n) [0-9]\nrule b = &(k:\"s\") \"s\"\nrule n = [0-9] => 1\n",
			Inputs: []string{"5", "s"}},
		{Name: "type soundness: a typed list of nodes with a part of type _",
			Src:    "rule main = x:(\"q\" g) => []node[(node[string], _)]{$x}\n" + g,
			Inputs: []string{"qa", "q(a)", "q((a))"}},
		{Name: "type soundness: an operator tuple node with a part of type _",
			Src:    "rule main = e\nrule e node[(_, _, _)] = #operators {\n    operand \"x\" \"y\" \"z\"\n    level { infix left g }\n}\n" + g,
			Inputs: []string{"xyz", "xyzaxyz", "xyz(a)xyzaxyz"}},
		{Name: "type soundness: predicates read captures where they may be made",
			Src:    "rule main = p / q\nrule p = (x:\"a\")? {$x == nil} x:\"b\" => text($x)\nrule q = x:\"a\" \"z\" / {$x == nil} y:\"a\" {$y.Start == 0} \"c\"\n",
			Inputs: []string{"b", "ab", "az", "ac"}},
		{Name: "type soundness: comparisons with nil",
			Src:    "rule main = x:n? y:(n / \"s\") => ($x == 1, $y == nil, $x != nil)\nrule n = [0-9] => 1\n",
			Inputs: []string{"5s", "s", "55", "5"}},
		{Name: "type soundness: foldl over a capture of a type that is not known",
			Src:    "rule main = i:(&(k:g) g) xs:(&(k:\"y\") \"y\")* => foldl($i, $xs, (acc, e) => e).$k\n" + g,
			Inputs: []string{"a", "ay", "(a)yy"}},
		{Name: "type soundness: comparisons of recovered values with nil",
			Src:    "rule main = x:(\"a\" #recover(skip=\"b\")) y:(n #recover(skip=\"c\")) => ($x == nil, $y != nil)\nrule n = [0-9] => 1\n",
			Inputs: []string{"a5", "b5", "ac", "bc"}},
		{Name: "type soundness: predicates read captures of inserted literals",
			Src:    "rule main = x:\"a\" #missing &{$x.Start == 0} y:m {$y != nil && $x.End <= $y.Start} $$ => ($x, $y, $x == nil)\nrule m = \"b\" #missing\n",
			Inputs: []string{"ab", "a", "b", "", "ba"}},
		{Name: "type soundness: a name captured twice and in every alternative",
			Src:    "rule main = t u w\nrule t = k:n \"=\" k:(\"x\" \"y\") w:(\"a\" / w:\"b\" / \"c\" w:n)? (x:\"p\" / x:\"q\")\nrule u = (x:\"p\" / x:\"q\") \";\"? => $x.Start\nrule w = (z:\"a\" z:\"b\" / z:\"c\") => $z.Start\nrule n = [0-9] => 1\n",
			Inputs: []string{"1=xyapqc", "1=xybqp;ab", "1=xyc5ppc", "1=xyqqab", "1=xy"}},
		{Name: "type soundness: captures of an operand and of a group",
			Src:    "rule main = a:(b:(\"x\" c:\"y\") \"z\") (d:\"u\" (e:\"v\" \"w\"))? f:(g:n)\nrule n = [0-9] => 1\n",
			Inputs: []string{"xyz5", "xyzuvw7", "xyzu"}},
	}
}
