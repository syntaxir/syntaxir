package codegentest

import "strings"

// CaptureTupleCase is a grammar with rules or operands without an action, or repetitions, that have captures
// and a body that is not a sequence, with the value of the start rule on each input (spec/language/parser-expressions.md,
// Capture) as its String method writes it, with source information: a tuple in parentheses, a list in
// brackets, "label:" before a capture and "@rule" after a node of a rule; "" where the input does not
// match.
type CaptureTupleCase struct {
	Case
	Want []string
}

// The rules that the grammars of CaptureTupleCases call: t is a tuple of one element, w a string.
const captureTupleRules = "\nrule t = d:[0-9]\nrule w = [0-9]\n"

// operandRule returns a rule main that is an Operators Rule with the operand e and the operator "+".
func operandRule(e string) string {
	return "rule main = #operators {\n    operand " + e + "\n    level { infix left \"+\" }\n}"
}

// CaptureTupleCases cover each way in which a part of the body of a rule or a repetition, or of an operand of
// an Operators Rule, gives the tuple that holds the captures of the rule, the iteration or the operand: a
// tuple that the body makes itself is that tuple, and any other value is wrapped in a tuple of one element.
func CaptureTupleCases() []CaptureTupleCase {
	c := func(name, src string, results ...string) CaptureTupleCase {
		out := CaptureTupleCase{Case: Case{Name: "capture tuple: " + name, Src: src + captureTupleRules}}
		for i := 0; i < len(results); i += 2 {
			out.Inputs = append(out.Inputs, results[i])
			out.Want = append(out.Want, results[i+1])
		}
		return out
	}
	return []CaptureTupleCase{
		c("a sequence or a called rule", `rule main = l:t "-" r:t / t`, "1-2", `(l:(d:"1")@t "-" r:(d:"2")@t)@main`, "1", `((d:"1")@t)@main`, "x", ""),
		c("a sequence or a captured rule", `rule main = l:w "-" r:w / x:w`, "1-2", `(l:"1"@w "-" r:"2"@w)@main`, "1", `(x:"1"@w)@main`),
		c("a sequence or a terminal", `rule main = l:w "-" r:w / "z"`, "1-2", `(l:"1"@w "-" r:"2"@w)@main`, "z", `("z")@main`),
		c("a sequence or a list", `rule main = l:w "-" / [a-z]*`, "1-", `(l:"1"@w "-")@main`, "ab", `(["a" "b"])@main`, "", `([])@main`),
		c("a captured sequence", `rule main = x:(w "-" w) / y:w "+"`, "1-2", `(x:("1"@w "-" "2"@w))@main`, "1+", `(y:"1"@w "+")@main`),
		c("no sequence", `rule main = x:(w "-" w) / w`, "1-2", `(x:("1"@w "-" "2"@w))@main`, "1", `("1"@w)@main`),
		c("an atomic sequence", `rule main = x:w "-" / ([a-z] [a-z]) #atomic`, "1-", `(x:"1"@w "-")@main`, "ab", `("ab")@main`),
		c("an inline action", `rule main = x:w "-" / ("z" => 1)`, "1-", `(x:"1"@w "-")@main`, "z", `(1)@main`),
		c("a sequence with one value", `rule main = -"+" x:w / "z" y:w / w #cut`, "+1", `(x:"1"@w)@main`, "z1", `("z" y:"1"@w)@main`, "1", `("1"@w)@main`),
		c("a sequence with a tuple as its one value", `rule main = -"+" x:t / t`, "+1", `(x:(d:"1")@t)@main`, "1", `((d:"1")@t)@main`),
		c("nested choices", `rule main = (l:w "-" r:w / w "+") / "z" / (x:"a" / ("b" "c"))`,
			"1-2", `(l:"1"@w "-" r:"2"@w)@main`, "1+", `("1"@w "+")@main`, "z", `("z")@main`, "a", `(x:"a")@main`, "bc", `("b" "c")@main`),
		c("parentheses", `rule main = (((l:w "-" r:w)) / (w))`, "1-2", `(l:"1"@w "-" r:"2"@w)@main`, "1", `("1"@w)@main`),
		c("labels", `rule main = ((l:w "-" r:w) @error("pair") / w @diagnostic(name="w")) @error("value")`, "1-2", `(l:"1"@w "-" r:"2"@w)@main`, "1", `("1"@w)@main`, "x", ""),
		c("an alternative without a value", "rule main = p \"z\"?\nrule p = l:w \"-\" / &\"z\"", "1-", `((l:"1"@w "-")@p nil)@main`, "z", `((nil)@p "z")@main`),
		c("a sequence without a value", "rule main = p \"y\"?\nrule p = l:w \"-\" / -\"z\" &\"y\"", "1-", `((l:"1"@w "-")@p nil)@main`, "zy", `((nil)@p "y")@main`),
		c("an optional sequence", `rule main = (l:w "-" r:w)?`, "1-2", `(l:"1"@w "-" r:"2"@w)@main`, "", `(nil)@main`),
		c("an optional choice", `rule main = (l:w "-" r:w / w)?`, "1-2", `(l:"1"@w "-" r:"2"@w)@main`, "1", `("1"@w)@main`, "", `(nil)@main`),
		c("an optional alternative", `rule main = l:w "-" / ("z" x:w)?`, "1-", `(l:"1"@w "-")@main`, "z1", `("z" x:"1"@w)@main`, "", `(nil)@main`),
		c("a hidden sequence", "rule main = _m / x:w\nrule _m = \"a\" \"b\"", "ab", `("a" "b")@main`, "1", `(x:"1"@w)@main`),
		c("a hidden choice", "rule main = _s / x:w \"-\"\nrule _s = \"a\" \"b\" / \"c\"", "ab", `(("a" "b"))@main`, "c", `("c")@main`, "1-", `(x:"1"@w "-")@main`),
		c("cuts", `rule main = l:w "-" #cut r:w / w`, "1-2", `(l:"1"@w "-" r:"2"@w)@main`, "1", `("1"@w)@main`, "1-", ""),
		c("a capture in a lookahead", `rule main = &(k:w) "1" "-" / w`, "1-", `("1" "-" &k:"1"@w)@main`, "2", `("2"@w)@main`),
		c("left recursion", `rule main = l:main "-" r:t / t`, "1", `((d:"1")@t)@main`, "1-2", `(l:((d:"1")@t)@main "-" r:(d:"2")@t)@main`, "1-2-3", `(l:(l:((d:"1")@t)@main "-" r:(d:"2")@t)@main "-" r:(d:"3")@t)@main`),
		c("indirect left recursion", "rule main = e $$\nrule e = s / w\nrule s = l:e \"-\" r:w / \"z\"", "1-2", `((l:"1"@w "-" r:"2"@w)@s)@main`, "z-1", `((l:("z")@s "-" r:"1"@w)@s)@main`),
		c("a result used twice", "rule main = p \"x\" / p \"y\"\nrule p = l:w \"-\" r:w / w", "1-2y", `((l:"1"@w "-" r:"2"@w)@p "y")@main`, "1y", `(("1"@w)@p "y")@main`, "1x", `(("1"@w)@p "x")@main`),
		c("iterations", "rule main = p* $$\nrule p = l:w \"-\" r:w / w", "1-23", `([(l:"1"@w "-" r:"2"@w)@p ("3"@w)@p])@main`, "", `([])@main`),
		c("an iteration of a choice", `rule main = (l:w "-" r:w / w)* $$`, "1-23", `([(l:"1"@w "-" r:"2"@w) ("3"@w)])@main`, "", `([])@main`, "1-", ""),
		c("an iteration of a called rule", `rule main = (l:t "-" r:t / t)+ $$`, "1-23", `([(l:(d:"1")@t "-" r:(d:"2")@t) ((d:"3")@t)])@main`, "", ""),
		c("a bounded iteration", `rule main = (l:w "-" r:w / x:w) #repeat(1, 2) $$`, "1-23", `([(l:"1"@w "-" r:"2"@w) (x:"3"@w)])@main`, "", "", "123", ""),
		c("an iteration of an optional", `rule main = "a" ((l:w "-")?)* $$`, "a1-", `("a" [(l:"1"@w "-") (nil)])@main`, "a", `("a" [(nil)])@main`),
		c("an iteration of an iteration", `rule main = ((x:w "+" / w)+ y:"," / "!")* $$`, "1+2,!", `([([(x:"1"@w "+") ("2"@w)] y:",") ("!")])@main`),
		c("an iteration of a hidden choice", "rule main = (_s / x:w \"-\")* $$\nrule _s = \"a\" \"b\" / \"c\"", "ab1-c", `([(("a" "b")) (x:"1"@w "-") ("c")])@main`),
		c("an iteration in an alternative", `rule main = x:w ";" / (l:w "-" / w)*`, "1-2", `([(l:"1"@w "-") ("2"@w)])@main`, "1;", `(x:"1"@w ";")@main`),
		c("an iteration in a hidden rule", "rule main = _l \".\"\nrule _l = \"a\" ((l:w \"-\" / w)* \";\")*", "a1-2;3;.", `("a" [([(l:"1"@w "-") ("2"@w)] ";") ([("3"@w)] ";")] ".")@main`),
		c("captures of iterations", "rule main = xs:(l:w \"-\" r:w / w)* $$ => map($xs, (x) => list(x.$l, x.$r))", "1-23", `[["1"@w "2"@w] [nil nil]]`),
		c("one capture of iterations", "rule main = xs:(l:w \"-\" r:w / w)* $$ => map($xs, (x) => x.$l)", "1-23", `["1"@w nil]`),
		c("lengths of iterations", "rule main = xs:(l:w \"-\" r:w / w)* $$ => map($xs, (x) => len(x))", "1-23", `[3 1]`),
		c("an operand", operandRule(`l:w "-" r:w / w`), "1-2", `(l:"1"@w "-" r:"2"@w)@main`, "1", `("1"@w)@main`, "1-2+3", `(lhs:(l:"1"@w "-" r:"2"@w)@main op:"+" rhs:("3"@w)@main)@main`, "-", ""),
		c("an operand of a called rule", operandRule(`l:t "-" r:t / t`), "1-2", `(l:(d:"1")@t "-" r:(d:"2")@t)@main`, "1", `((d:"1")@t)@main`),
		c("an operand without a sequence", operandRule(`x:w / "z"`), "1", `(x:"1"@w)@main`, "z", `("z")@main`),
		c("an operand of a hidden sequence", operandRule("_m / x:w")+"\nrule _m = \"a\" \"b\"", "ab", `("a" "b")@main`, "1", `(x:"1"@w)@main`),
		c("an operand of a hidden choice", operandRule(`_s / x:w "-"`)+"\nrule _s = \"a\" \"b\" / \"c\"", "ab", `(("a" "b"))@main`, "c", `("c")@main`, "1-", `(x:"1"@w "-")@main`),
		c("an optional operand", "rule main = #operators {\n    operand (l:w \"-\" r:w)?\n}", "1-2", `(l:"1"@w "-" r:"2"@w)@main`, "", `(nil)@main`),
		c("operands of their own", "rule main = #operators {\n    operand l:w \"-\" / \"z\"\n    operand w\n}", "1-", `(l:"1"@w "-")@main`, "z", `("z")@main`, "1", `"1"@w`),
		c("an operand with an action", "rule main = #operators {\n    operand l:w \"-\" r:w / w => list($l, $r)\n}", "1-2", `["1"@w "2"@w]`, "1", `[nil nil]`),
		c("an operator", "rule main = #operators {\n    operand w\n    level { infix left (x:w \"+\" / \"-\") }\n}", "1-2", `(lhs:"1"@w op:"-" rhs:"2"@w)@main`),
		c("a declared type", "rule main node[_] = l:w \"-\" r:w / w", "1-2", `(l:"1"@w "-" r:"2"@w)@main`, "1", `("1"@w)@main`),
		c("a named node type", "type N = node[_]\nrule main N = l:w \"-\" r:w / w", "1-2", `N(l:"1"@w "-" r:"2"@w)`, "1", `N("1"@w)`),
		c("read by predicates", "rule main = x:p {len($x) == 3} $$ / x:p {len($x) == 1 && text($x[0]) == \"1\"} \"!\"\nrule p = l:w \"-\" r:w / w",
			"1-2", `(x:(l:"1"@w "-" r:"2"@w)@p)@main`, "1!", `(x:("1"@w)@p "!")@main`, "1", ""),
		c("captures read by an action", "rule main = x:p => list($x.$l, $x.$r, $x[0])\nrule p = l:w \"-\" r:w / w", "1-2", `["1"@w "2"@w "1"@w]`, "1", `[nil nil "1"@w]`),
	}
}

// captureTupleRecovery are the cases whose results have recovered errors or inserted tokens, which
// CaptureTupleCases does not write down.
var captureTupleRecovery = []Case{
	{Name: "capture tuple: a recovered sequence", Src: `rule main = (l:w "-" r:w) #recover(skip=[^;]+)` + captureTupleRules, Inputs: []string{"1-2", "1+2", ""}},
	{Name: "capture tuple: a recovered alternative", Src: `rule main = (l:w "-" r:w) #recover(skip="!") / w` + captureTupleRules, Inputs: []string{"1-2", "!", "1"}},
	{Name: "capture tuple: a recovered choice", Src: `rule main = (l:w "-" r:w / w) #recover(skip="!") @error("value")` + captureTupleRules, Inputs: []string{"1-2", "1", "!"}},
	{Name: "capture tuple: recovery in left recursion", Src: `rule main = (l:main "-" r:w) #recover(skip="!") / w` + captureTupleRules, Inputs: []string{"1-2", "!", "1", "1-2-3"}},
	{Name: "capture tuple: a recovered iteration", Src: `rule main = ((l:w "-" r:w) #recover(skip="!") / w)* $$` + captureTupleRules, Inputs: []string{"1-2!3", "3-4", "!2", "3"}},
	{Name: "capture tuple: a recovered operand", Src: operandRule(`(l:w "-" r:w) #recover(skip="!") / w`) + captureTupleRules, Inputs: []string{"1-2", "!", "1", "1-2+!"}},
	{Name: "capture tuple: an inserted token", Src: `rule main = l:w "-" #missing r:w ";" / w` + captureTupleRules, Inputs: []string{"1-2;", "12;", "1"}},
}

// CaptureTupleRecoveryCases returns the cases with recovered errors: the error of a recovered sequence
// is wrapped, as any value that is not a tuple of the body.
func CaptureTupleRecoveryCases() []Case { return append([]Case(nil), captureTupleRecovery...) }

// CaptureTupleGenCases returns the grammars and inputs of CaptureTupleCases and
// CaptureTupleRecoveryCases, for the tests that compare the backends and the generated parsers.
func CaptureTupleGenCases() []Case {
	cases := CaptureTupleRecoveryCases()
	for _, c := range CaptureTupleCases() {
		cases = append(cases, c.Case)
	}
	return cases
}

// CaptureTupleDocumentCases returns the cases of CaptureTupleGenCases with one more start rule, which no
// input reaches, that has a #missing: the comparisons of Documents set a missing-token limit, which only
// such a grammar takes.
func CaptureTupleDocumentCases() []Case {
	cases := CaptureTupleGenCases()
	for i := range cases {
		cases[i].Src = strings.Replace(cases[i].Src, "rule main", "@start(default)\nrule main", 1) + "@start\nrule inserts = \"?\" #missing\n"
	}
	return cases
}

// CaptureTupleStreamCases are #stream grammars whose elements are the values of such rules and
// iterations.
func CaptureTupleStreamCases() []Case {
	inputs := []string{"", "1-2;3", "12-3;", "1-2;4-5;6", "1-"}
	return []Case{
		{Name: "capture tuple: stream", Src: `rule main = p* #stream $$
rule p = l:w "-" r:w ";" / w` + captureTupleRules, Inputs: inputs},
		{Name: "capture tuple: stream of iterations", Src: `rule main = (l:w "-" r:w ";" / w)* #stream $$` + captureTupleRules, Inputs: inputs},
	}
}
