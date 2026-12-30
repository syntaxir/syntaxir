package codegentest

// RuleEnds is a grammar with a rule for each way in which the end of a rule makes its value: each form
// of an action's result, each shape of a scope, captures and named node types, in plain, memoized and
// left-recursive rules.
const RuleEnds = `type Pair = { Key node[string]; Value *Pair; N int }
type Word = node[string]
type Inner = { N int }
type Holder = { A Inner; B Inner }
type Words = node[(node[string], node[[]node[string]])]

rule main = (i:item -" "*)* $$
rule item = (made / nested / fields / listed / joined / read / absent / size / test / constant / text
    / picked / failing / one / none / many / single / named / self / leaf / leaves / inline / twice / grown
    / holder / unset / unsetTest / unsetField / unsetElement
    / letters / quoted / nested2 / retried / labelled / shown)

// The action makes the struct that is its value, alone or after another.
rule made Pair = "m" k:word => Pair{Key: $k, N: 1}
rule nested Pair = "n" k:word => Pair{Key: $k, Value: Pair{Key: $k, N: 2}, N: len(list(Pair{Key: $k}))}
rule fields = "f" k:word => list(Pair{Key: $k}, Pair{Key: $k, N: 3})
// The action makes a list or a tuple.
rule listed = "l" xs:word* => list($xs)
rule joined = "j" x:word xs:(-"," w:word => $w)* => concat(list($x), $xs)
// The action returns what it read, or nothing.
rule read = "r" x:word => $x
rule absent = "a" x:word? => $x
// The action makes a scalar.
rule size = "s" x:word => len($x)
rule test = "t" x:word => text($x) == "ab"
rule constant = "k" => "etc."
rule text = "x" x:word => text($x)
// Only the run time knows whether the action's value is a struct that it made.
rule picked = "p" x:word => list(Pair{Key: $x}, $x)[len($x) - 1]
// The action reads a field that was not set, whose zero value is a struct that it makes: as the value,
// beside a scalar, in the struct that is the value, and through the elements of a list.
rule holder Holder = "h" word => Holder{A: Inner{N: 1}}
rule unset = "u" x:holder => $x.B
rule unsetTest = "z" x:holder => $x.B.N == 0
rule unsetField Holder = "q" x:holder => Holder{A: $x.B}
rule unsetElement = "b" x:holder => map(list($x), (e) => e.B)[0]
// The action fails on an element that the list does not have.
rule failing = "e" xs:word* => list($xs)[1]
// The scopes: one element, none, several, with a capture, and one that is itself captured.
rule one = -"o" word
rule none = -"0"
rule many = "y" word word?
rule single = -"c" x:word
rule named = "d" x:word y:word?
rule self = x:(-"S" y:word)
// The named node types over a terminal and over a tuple.
rule leaf Word = "w" / "W"
rule leaves Words = "v" "V"*
// An inline action, whose rule is hidden.
rule inline = "i" x:(w:word "!" => $w)
// A rule that is memoized, since two alternatives call it at one position.
rule twice = memo "?" / memo "!"
rule memo Pair = "2" k:word => Pair{Key: $k}
// Left recursion, whose growth compares the values.
rule grown = "g" sum
rule sum = (l:sum "+" r:word => list($l, $r)) / word
rule word = ([a-z] [a-z]?) #atomic
// The text rules, whose value is the text of their match: with a node type, over backtracking points, a
// call of another rule and a recursion, memoized, below the label of a failure, and captured as a text.
rule letters Word = ("A" ([a-z] "," / [a-z])* !",") #atomic
rule quoted = ("(" (word / [^()])* ")") #atomic
rule nested2 = ("[" nested2* "]") #atomic
rule retried = "B" wide "?" / "B" wide "!"
rule wide Word = [a-z]* #atomic
rule labelled = (("C" [0-9]+ "."?) #atomic) @error("a number")
rule shown = "D" x:wide => text($x)
`

// RuleEndsInputs are the inputs of RuleEnds.
var RuleEndsInputs = []string{"", "mab", "nab", "fab", "lab", "l", "jab", "jab,c,de", "rab", "aab", "a", "sab", "sa",
	"tab", "tac", "k", "xab", "pa", "pab", "eabc", "eab", "oab", "0", "yab", "yabc", "cab", "dab", "dabc", "Sab", "w", "W",
	"v", "vVV", "iab!", "iab", "2ab?", "2ab!", "2ab", "gab", "gab+c+de", "mab nab k 0 w", "hab", "uhab", "zhab", "qhab", "bhab", "uhab qhab uhab", "?", "ma\xff",
	"A", "Aab,c", "Aab,", "Aa,b,cde Aa", "(", "()", "(ab c)", "(é日本)", "(a\xffb)", "[]", "[[][[]]]", "[[]", "Bab!", "B?", "Bab",
	"C1", "C12. C3", "C", "Dab", "D", "é", "Aab ( )é"}
