package codegentest

// DeadRepetitionCases are grammars with repetitions whose element makes captures and never completes, since it
// begins or ends with the negative lookahead of an expression that never fails: each element runs under a capture
// frame that no value takes captures from. The element sets a capture, reads one in a predicate or a variable, is
// projected, holds or is in another repetition, cuts, or is recovered.
func DeadRepetitionCases() []Case {
	inputs := []string{"", "a", "aa", "ab", "aab", "abd", "b", "bc", "bac", ",a", "q", "aq", "xq", "é"}
	return []Case{
		{Name: "capture of the lookahead", Src: `rule main = (x:!([a]*))*`, Inputs: inputs},
		{Name: "between literals", Src: `rule main = "b" (x:!("a"*))* "c"`, Inputs: inputs},
		{Name: "capture before the lookahead", Src: `rule main = (x:[a] !([b]*))* .*`, Inputs: inputs},
		{Name: "at least one element", Src: `rule main = (x:"a" !([b]*))+ / .*`, Inputs: inputs},
		{Name: "optional", Src: `rule main = (x:"a" !([b]*))? .*`, Inputs: inputs},
		{Name: "captured repetition", Src: `rule main = z:(x:!([a]*))* => $z`, Inputs: inputs},
		{Name: "projected repetition", Src: `rule main = v:("," w:[a] !([b]*))* .* => map($v, (r) => r.$w)`, Inputs: inputs},
		{Name: "predicate", Src: `rule main = (x:[a]+ {text($x) == "aa"} !([b]*))* r:.* => $r`, Inputs: inputs},
		{Name: "variable", Src: "var n int = 0\nrule main = (x:\"a\" {n := n + 1} !([b]*))* .*", Inputs: inputs},
		{Name: "choice", Src: `rule main = (x:"a" !([b]*) / y:"b" !([c]*))* .*`, Inputs: inputs},
		{Name: "in a repetition that completes", Src: `rule main = (x:"a" (y:"b" !([c]*))* "d")* .*`, Inputs: append(inputs, "ad", "adad", "abdad")},
		{Name: "cut", Src: `rule main = (x:"a" #cut !([b]*))* .*`, Inputs: inputs},
		{Name: "recovery", Src: `rule main = ((x:"a" !([b]*))+ #recover(skip=[^q]+)) "q"?`, Inputs: inputs},
	}
}

// DeadRepetitionStreamCases are grammars whose streamed repetition has an element that makes a capture and never
// completes.
func DeadRepetitionStreamCases() []Case {
	return []Case{{Name: "streamed repetition", Src: `rule main = (x:"a" !([b]*))* #stream .*`, Inputs: []string{"", "a", "ab", "b"}}}
}
