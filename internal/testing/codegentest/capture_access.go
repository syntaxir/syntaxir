package codegentest

// CaptureAccessCases returns the grammars and inputs of the capture access tests, which every backend runs.
func CaptureAccessCases() []Case {
	return []Case{
		{Name: "map elements", Src: `rule main = xs:(y:[a-z] [0-9])+ $$ => map($xs, (i) => i.$y)`, Inputs: []string{"a1b2", "a1", "", "a"}},
		{Name: "unmatched alternative", Src: `rule main = xs:(y:"a" / z:"b")+ $$ => filter($xs, (i) => i.$y != nil)`, Inputs: []string{"abab", "bb", ""}},
		{Name: "both captures", Src: `rule main = xs:(y:"a" z:"b")+ $$ => list($xs[0].$z, $xs[0].$y)`, Inputs: []string{"ab", "abab", "a", ""}},
		{Name: "predicate", Src: `rule main = xs:(y:"a"? "b")+ ({$xs[0].$y != nil} "!" / "?") $$`, Inputs: []string{"ab!", "b?", "b!", "ab?"}},
		{Name: "chained", Src: `rule main = xs:(ys:(z:"a" "b")+ "c")+ $$ => $xs[0].$ys[0].$z`, Inputs: []string{"abc", "ababc", "c", ""}},
		{Name: "indexed", Src: `rule main = xs:(y:[a-z] [0-9])+ $$ => $xs[len($xs) - 1].$y`, Inputs: []string{"a1b2", ""}},
		{Name: "struct field", Src: "type Out = { Y *node[string]; Z *node[string] }\nrule main = xs:(y:\"a\"? z:\"b\")+ $$ => Out{Y: $xs[0].$y, Z: $xs[0].$z}", Inputs: []string{"ab", "b", ""}},
		{Name: "sequence capture", Src: `rule main = x:(y:"a" "b") $$ => $x.$y`, Inputs: []string{"ab", "a", ""}},
		{Name: "nested sequence capture", Src: `rule main = x:(y:(z:"a" "b") "c") $$ => list($x.$y, $x.$z, $x.$y.$z)`, Inputs: []string{"abc", "ab"}},
		{Name: "sequence capture after a capture of the same name", Src: `rule main = y:"q" x:((y:"a" / "b") "c") $$ => list($y, $x.$y)`, Inputs: []string{"qac", "qbc", "qc"}},
		{Name: "sequence capture before a capture of the same name", Src: `rule main = x:(y:"a" "b") y:"c" $$ => list($x.$y, $y)`, Inputs: []string{"abc", "ab"}},
		{Name: "capture undone in a sequence capture", Src: `rule main = x:(("a" y:"b" "z" / "a" "b") "c") $$ => list($x.$y)`, Inputs: []string{"abc", "abzc", "ac"}},
		{Name: "struct list", Src: "type Out = { Ys []node[string] }\nrule main = xs:(-\",\" y:[a-z])* $$ => Out{Ys: map($xs, (i) => i.$y)}", Inputs: []string{",a,b", "", ",a,"}},
		{Name: "alternative capture", Src: `rule main = v:(x:"a" "z" / x:"b" "c") $$ => list($v.$x, $v.$x.Start)`, Inputs: []string{"az", "bc", "ac"}},
		{Name: "alternative of a rule body", Src: "rule main = v:q $$ => $v[0].$x\nrule q = x:\"a\" \"z\" / x:\"b\" \"c\"", Inputs: []string{"az", "bc"}},
		{Name: "alternative in a sequence", Src: "rule main = v:q $$ => list($v[0].$x, $v[0].$x.Start)\nrule q = (x:\"a\" \"z\" / x:\"b\" \"c\") \"e\"", Inputs: []string{"aze", "bce", "az"}},
		{Name: "nested alternatives", Src: `rule main = v:(x:"a" (y:"b" "c" / y:"d" "e") / x:"f" (y:"g" "h" / y:"i" "j")) $$ => list($v.$x, $v.$y)`, Inputs: []string{"abc", "ade", "fgh", "fij", "fbc"}},
		{Name: "capture undone in an alternative", Src: `rule main = y:"q" v:((y:"a" "x" / "a") "c" / y:"d" "e") $$ => list($y, $v.$y)`, Inputs: []string{"qac", "qaxc", "qde"}},
		{Name: "optional in a sequence capture", Src: `rule main = x:((y:"a")? "b") $$ => $x.$y`, Inputs: []string{"ab", "b"}},
		{Name: "recovered group in a sequence capture", Src: `rule main = x:((y:"a" "z") #recover(skip=[q]+) "b") $$ => $x.$y`, Inputs: []string{"azb", "qb"}},
		{Name: "optional read through an unknown receiver", Src: "rule main = x:g \"|\" w:((y:\"b\" \"z\")?) \"!\" $$ => list($w, $x[0])[0].$y\nrule g = (\"(\" x:g \")\" => list(list($x[0]))) / (\"a\" => list(1))", Inputs: []string{"a|bz!"}},
		{Name: "recovered group read through an unknown receiver", Src: "rule main = x:g \"|\" w:((y:\"b\" \"z\") #recover(skip=[q]+)) \"!\" $$ => list($w, $x[0])[0].$y\nrule g = (\"(\" x:g \")\" => list(list($x[0]))) / (\"a\" => list(1))", Inputs: []string{"a|bz!", "a|q!"}},
		{Name: "nested optional read through an unknown receiver", Src: "rule main = x:g \"|\" w:(((y:\"b\" \"z\")?)?) \"!\" $$ => list($w, $x[0])[0].$y\nrule g = (\"(\" x:g \")\" => list(list($x[0]))) / (\"a\" => list(1))", Inputs: []string{"a|bz!"}},
		{Name: "tree captures of an unknown receiver", Src: "rule main = x:g \"|\" w:((y:\"b\" \"z\")?) \"!\"\nrule g = (\"(\" x:g \")\" => list(list($x[0]))) / (\"a\" => list(1))", Inputs: []string{"a|bz!"}},
		{Name: "optional at rule level", Src: `rule main = (x:"a" "z")? $$ => $x`, Inputs: []string{"az", ""}},
		{Name: "choice at rule level", Src: `rule main = (x:"a" "z" / x:"q") $$ => $x`, Inputs: []string{"az", "q"}},
		{Name: "recovered sequence at rule level", Src: `rule main = (x:"a" "z") #recover(skip=[b]+) $$ => $x`, Inputs: []string{"az", "bb"}},
		{Name: "optional sequence", Src: `rule main = v:((x:"a" "z")? "q") $$ => list($v.$x)`, Inputs: []string{"azq", "q"}},
		{Name: "recovered sequence", Src: `rule main = v:((x:"a" "z") #recover(skip=[b]+)) $$ => list($x)`, Inputs: []string{"az", "bb"}},
		{Name: "grown alternative", Src: "rule main = v:e $$ => list(text($v.$r))\nrule e = l:e \"+\" r:t / t\nrule t = [0-9]+ #atomic", Inputs: []string{"1+2", "1+2+3"}},
	}
}

// CaptureAccessResults returns the result of the parse of each input of each case of CaptureAccessCases,
// by the case's name, as ResultJSON writes it for a program that records source information: the
// values that the specification gives (spec/language/actions.md), which every backend must return.
func CaptureAccessResults() map[string][]string {
	return map[string][]string{
		"map elements": {
			`{"node":[{"start":0,"end":1,"value":"a"},{"start":2,"end":3,"value":"b"}]}`,
			`{"node":[{"start":0,"end":1,"value":"a"}]}`,
			`{"err":"1:1: syntax error","node":null}`,
			`{"err":"1:2: syntax error","node":null}`,
		},
		"unmatched alternative": {
			`{"node":[{"start":0,"end":1,"value":[{"start":0,"end":1,"value":"a"}],"captures":{"y":{"path":[0]}}},{"start":2,"end":3,"value":[{"start":2,"end":3,"value":"a"}],"captures":{"y":{"path":[0]}}}]}`,
			`{"node":[]}`,
			`{"err":"1:1: syntax error","node":null}`,
		},
		"both captures": {
			`{"node":[{"start":1,"end":2,"value":"b"},{"start":0,"end":1,"value":"a"}]}`,
			`{"node":[{"start":1,"end":2,"value":"b"},{"start":0,"end":1,"value":"a"}]}`,
			`{"err":"1:2: syntax error","node":null}`,
			`{"err":"1:1: syntax error","node":null}`,
		},
		"predicate": {
			`{"node":{"start":0,"end":3,"value":[{"start":0,"end":2,"value":[{"start":0,"end":2,"value":[{"start":0,"end":1,"value":"a"},{"start":1,"end":2,"value":"b"}],"captures":{"y":{"path":[0]}}}]},{"start":2,"end":3,"value":[{"start":2,"end":3,"value":"!"}]}],"rule":"main","captures":{"xs":{"path":[0]}}}}`,
			`{"node":{"start":0,"end":2,"value":[{"start":0,"end":1,"value":[{"start":0,"end":1,"value":[null,{"start":0,"end":1,"value":"b"}]}]},{"start":1,"end":2,"value":"?"}],"rule":"main","captures":{"xs":{"path":[0]}}}}`,
			`{"err":"1:2: syntax error","node":null}`,
			`{"node":{"start":0,"end":3,"value":[{"start":0,"end":2,"value":[{"start":0,"end":2,"value":[{"start":0,"end":1,"value":"a"},{"start":1,"end":2,"value":"b"}],"captures":{"y":{"path":[0]}}}]},{"start":2,"end":3,"value":"?"}],"rule":"main","captures":{"xs":{"path":[0]}}}}`,
		},
		"chained": {
			`{"node":{"start":0,"end":1,"value":"a"}}`,
			`{"node":{"start":0,"end":1,"value":"a"}}`,
			`{"err":"1:1: syntax error","node":null}`,
			`{"err":"1:1: syntax error","node":null}`,
		},
		"indexed": {
			`{"node":{"start":2,"end":3,"value":"b"}}`,
			`{"err":"1:1: syntax error","node":null}`,
		},
		"struct field": {
			`{"node":{"type":"Out","start":0,"end":2,"fields":{"Y":{"start":0,"end":1,"value":"a"},"Z":{"start":1,"end":2,"value":"b"}}}}`,
			`{"node":{"type":"Out","start":0,"end":1,"fields":{"Y":null,"Z":{"start":0,"end":1,"value":"b"}}}}`,
			`{"err":"1:1: syntax error","node":null}`,
		},
		"sequence capture": {
			`{"node":{"start":0,"end":1,"value":"a"}}`,
			`{"err":"1:2: syntax error","node":null}`,
			`{"err":"1:1: syntax error","node":null}`,
		},
		"nested sequence capture": {
			`{"node":[{"start":0,"end":2,"value":[{"start":0,"end":1,"value":"a"},{"start":1,"end":2,"value":"b"}],"captures":{"z":{"path":[0]}}},{"start":0,"end":1,"value":"a"},{"start":0,"end":1,"value":"a"}]}`,
			`{"err":"1:3: syntax error","node":null}`,
		},
		"sequence capture after a capture of the same name": {
			`{"node":[{"start":1,"end":2,"value":"a"},{"start":1,"end":2,"value":"a"}]}`,
			`{"node":[{"start":0,"end":1,"value":"q"},null]}`,
			`{"err":"1:2: syntax error","node":null}`,
		},
		"sequence capture before a capture of the same name": {
			`{"node":[{"start":0,"end":1,"value":"a"},{"start":2,"end":3,"value":"c"}]}`,
			`{"err":"1:3: syntax error","node":null}`,
		},
		"capture undone in a sequence capture": {
			`{"node":[null]}`,
			`{"node":[{"start":1,"end":2,"value":"b"}]}`,
			`{"err":"1:2: syntax error","node":null}`,
		},
		"struct list": {
			`{"node":{"type":"Out","start":0,"end":4,"fields":{"Ys":[{"start":1,"end":2,"value":"a"},{"start":3,"end":4,"value":"b"}]}}}`,
			`{"node":{"type":"Out","start":0,"end":0,"fields":{"Ys":[]}}}`,
			`{"err":"1:4: syntax error","node":null}`,
		},
		// The alternative of a choice carries the captures of its match (actions.md: $x.$y reads the y of the
		// alternative that matched), so $v.$x reads the x of the alternative; a node's Start is an int.
		"alternative capture": {
			// "az" takes the first alternative: x is "a" at 0..1. "bc" takes the second: x is "b" at 0..1.
			// "ac" fails the first at "z" (column 2) and the second at "b" (column 1): the furthest is column 2.
			`{"node":[{"start":0,"end":1,"value":"a"},0]}`,
			`{"node":[{"start":0,"end":1,"value":"b"},0]}`,
			`{"err":"1:2: syntax error","node":null}`,
		},
		// $v is the rule call q, whose value is the one element of its choice: the alternative, which carries x.
		"alternative of a rule body": {
			`{"node":{"start":0,"end":1,"value":"a"}}`,
			`{"node":{"start":0,"end":1,"value":"b"}}`,
		},
		// The choice is an element of q's sequence, so $v[0] is the choice's node, which carries x; the
		// choice commits to its first match, so "az" fails at the "e" at column 3.
		"alternative in a sequence": {
			`{"node":[{"start":0,"end":1,"value":"a"},0]}`,
			`{"node":[{"start":0,"end":1,"value":"b"},0]}`,
			`{"err":"1:3: syntax error","node":null}`,
		},
		// "abc": x is "a" at 0..1 and the inner choice's first alternative gives y "b" at 1..2. "ade" takes the
		// inner second alternative: y is "d" at 1..2. "fgh" and "fij" take the outer second alternative: x is "f",
		// y is "g" or "i" at 1..2. "fbc" fails both inner alternatives at column 2.
		"nested alternatives": {
			`{"node":[{"start":0,"end":1,"value":"a"},{"start":1,"end":2,"value":"b"}]}`,
			`{"node":[{"start":0,"end":1,"value":"a"},{"start":1,"end":2,"value":"d"}]}`,
			`{"node":[{"start":0,"end":1,"value":"f"},{"start":1,"end":2,"value":"g"}]}`,
			`{"node":[{"start":0,"end":1,"value":"f"},{"start":1,"end":2,"value":"i"}]}`,
			`{"err":"1:2: syntax error","node":null}`,
		},
		// The y of "a" inside the first alternative of v is undone when "x" fails, so the rule's y keeps "q" and v
		// carries no y. "qaxc" keeps the y of "a" (1..2) in v, which the rule's y reads too: the slot takes the
		// latest capture, as in "sequence capture after a capture of the same name". "qde" takes the second
		// alternative, whose y is "d" at 1..2.
		"capture undone in an alternative": {
			`{"node":[{"start":0,"end":1,"value":"q"},null]}`,
			`{"node":[{"start":1,"end":2,"value":"a"},{"start":1,"end":2,"value":"a"}]}`,
			`{"node":[{"start":1,"end":2,"value":"d"},{"start":1,"end":2,"value":"d"}]}`,
		},
		// The optional takes "a" "z" when they match, so x is "a" at 0..1; without them x is unset and reads nil.
		"optional sequence": {
			`{"node":[{"start":0,"end":1,"value":"a"}]}`,
			`{"node":[null]}`,
		},
		// The sequence x is not nil and carries the optional's y: "ab" reads y "a" at 0..1; "b" leaves the
		// optional unmatched, so y reads nil.
		"optional in a sequence capture": {
			`{"node":{"start":0,"end":1,"value":"a"}}`,
			`{"node":null}`,
		},
		// "azb" matches the group, so y is "a" at 0..1. "qb" recovers the group by skipping "q" at 0..1, which
		// makes no capture (y reads nil); the recorded error is at column 1, and "b" matches at column 2.
		"recovered group in a sequence capture": {
			`{"node":{"start":0,"end":1,"value":"a"}}`,
			`{"err":"1:1: syntax error","node":null}`,
		},
		// The receiver of list($w, $x[0])[0] has no static type, so $y is read at run time. "a|bz!" matches
		// the optional: y is "b" at 2..3, and the optional's value carries it.
		"optional read through an unknown receiver": {
			`{"node":{"start":2,"end":3,"value":"b"}}`,
		},
		// "a|bz!" matches the group, so y is "b" at 2..3. "a|q!" recovers the group by skipping "q" at 2..3:
		// the recovered value has no captures, so $y reads nil, and the recorded error is at column 3.
		"recovered group read through an unknown receiver": {
			`{"node":{"start":2,"end":3,"value":"b"}}`,
			`{"err":"1:3: syntax error","node":null}`,
		},
		// The inner optional matches "bz" and the outer optional's value is the inner one, which carries y "b" at 2..3.
		"nested optional read through an unknown receiver": {
			`{"node":{"start":2,"end":3,"value":"b"}}`,
		},
		// The rule has no action, so its value is the sequence of its parts. The group node 2..4 carries y, the
		// first element of the group, and the rule node carries w (2), x (0) and y (2, 0), reported with rule "main".
		"tree captures of an unknown receiver": {
			`{"node":{"start":0,"end":5,"value":[[1],{"start":1,"end":2,"value":"|"},{"start":2,"end":4,"value":[{"start":2,"end":3,"value":"b"},{"start":3,"end":4,"value":"z"}],"captures":{"y":{"path":[0]}}},{"start":4,"end":5,"value":"!"}],"rule":"main","captures":{"w":{"path":[2]},"x":{"path":[0]},"y":{"path":[2,0]}}}}`,
		},
		// "az" is the optional's match: x is "a" at 0..1. The empty input leaves the optional unmatched, so x is nil.
		"optional at rule level": {
			`{"node":{"start":0,"end":1,"value":"a"}}`,
			`{"node":null}`,
		},
		// The first alternative matches "az" and x is "a". "q" matches the second alternative, so x is "q" at 0..1.
		"choice at rule level": {
			`{"node":{"start":0,"end":1,"value":"a"}}`,
			`{"node":{"start":0,"end":1,"value":"q"}}`,
		},
		// "az" matches, so x is "a" at 0..1. On "bb" the body fails at column 1 and the skip [b]+ consumes "bb";
		// x is not made, so it reads nil and the recorded error is at column 1.
		"recovered sequence at rule level": {
			`{"node":{"start":0,"end":1,"value":"a"}}`,
			`{"err":"1:1: syntax error","node":null}`,
		},
		// "az" matches, so x is "a" at 0..1. On "bb" the body fails at column 1, the skip [b]+ consumes "bb", so x
		// is unset and reads nil; the error is recorded at column 1.
		"recovered sequence": {
			`{"node":[{"start":0,"end":1,"value":"a"}]}`,
			`{"err":"1:1: syntax error","node":[null]}`,
		},
		// "1+2" is e(1) "+" t(2): the right operand r is "2". "1+2+3" grows to (1+2) "+" 3: r is "3". The
		// action reads the text of r, the operand of the alternative that grew the left recursion.
		"grown alternative": {
			`{"node":["2"]}`,
			`{"node":["3"]}`,
		},
	}
}
