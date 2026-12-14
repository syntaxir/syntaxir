package codegentest

import "strings"

// StreamMemoGrammar's elements backtrack into a memoized rule that reads
// variables, bind variables and produce nil.
const StreamMemoGrammar = `var n int
var last string
rule main = {n := 0} item* #stream $$
rule item = (k:key ":" / k:key {n := n + 1} {last := text($k)} "=") val "\n" => nil
rule key = {n >= 0} word
rule word = [a-z]+ #atomic
rule val = [0-9]+ #atomic`

// StreamCorpus are the stream grammars with the inputs that compare the generated stream parsers with
// the engine, and the guards of the engines with the plain evaluation.
var StreamCorpus = []Case{
	{Name: "records", Src: Records, Inputs: []string{"#records\na=1\nbc=22\n", "#records\nx\n", "#records\n", "", "#records\na=1\nb"}},
	{Name: "actions", Src: `type Pair = { Key node[string]; Value node[string] }
rule main = item* #stream $$
rule item Pair = k:[a-z]+ #atomic "=" v:[0-9]+ #atomic "\n" => Pair{Key: $k, Value: $v}`, Inputs: []string{"a=1\nb=2\n", "a=1\nb=x\n", ""}},
	{Name: "discarded text", Src: `type T = { H string; N int }
rule main = h:("a" "b") rs:r* #stream "!" => T{H: text($h), N: len($rs)}
rule r = "x" "y"`, Inputs: []string{"abxyxy!", "ab!", "abxyx!", "ab" + strings.Repeat("xy", 3000) + "!"}},
	{Name: "start action", Src: StreamStartActionGrammar, Inputs: StreamStartActionInputs},
	{Name: "zero width", Src: `rule main = ("a" / "") * #stream $$`, Inputs: []string{"", "a", "aa", "ab"}},
	{Name: "bounded", Src: `rule main = ("é" / "x") #repeat(1, 2) #stream rest
rule rest = "!" $$`, Inputs: []string{"!", "é!", "éx!", "éxé!", "xé"}},
	{Name: "minimum failure", Src: `rule main = "x" #repeat(3) #stream $$`, Inputs: []string{"xx", "xxx", "xxxx", "y", ""}},
	{Name: "lookahead", Src: `rule main = item* #stream $$
rule item = "a" &"b" / "b" !"c" / "c"`, Inputs: []string{"abab", "abc", "bc", "cab", "ac"}},
	{Name: "line anchors", Src: `rule main = line* #stream $$
rule line = ^ [a-z]* #atomic $ "\n"`, Inputs: []string{"ab\ncd\n", "ab\n\nc\n", "ab\nc", "\n\n"}},
	{Name: "left recursive elements", Src: `rule main = (e ";") * #stream $$
rule e = e "+" t / t
rule t = [0-9]+ #atomic`, Inputs: []string{"1+2;3;", "1+;", "1+2+3;4+5;"}},
	{Name: "operators elements", Src: `rule main = (e ";") * #stream $$
rule e = #operators {
    operand [0-9]+ #atomic
    level { infix left "+" }
    level { prefix "-" }
}`, Inputs: []string{"1+-2;3;", "-;", "1+2+3;"}},
	{Name: "cut elements", Src: `rule main = item* #stream $$
rule item = "a" #cut "b" / "c"`, Inputs: []string{"abc", "ac", "abab"}},
	{Name: "variables", Src: `var n int
rule main = {n := 0} item* #stream $$
rule item = "a" {n := n + 1} / "b" {n > 0}`, Inputs: []string{"ab", "b", "aab"}},
	{Name: "recovery", Src: `rule main = stmt* #stream $$
rule stmt = ([a-z]+ #atomic ";") #recover(skip=[^;]+ ";")`, Inputs: []string{"ab;1x;cd;9;", "1x;ab", "ab;"}},
	// An element that calls pair a second time at its position, after the first alternative failed,
	// takes the result that the memo stored, whose errors are then one list: the reports deliver
	// each of its errors once.
	{Name: "recovery lists", Src: `rule main = item+ #stream $$
rule item = pair ";" / pair "!"
rule pair = part "," part
rule part = "ab" #recover(skip=[^a;,!]+)`, Inputs: []string{"ab,X;Y,Z!", strings.Repeat("ab,X;Y,Z!", 20), "ab,X;Y,Z!ab,ab!X"}},
	{Name: "unicode", Src: `rule main = ch* #stream $$
rule ch = "é" / "😀" / "\u{fffd}" / [a-z]`, Inputs: []string{"aé😀b", "é\xe2\x82", "\xff\xfe", "a\xe2\x82\xacb", "\xf0\x9f\x98", "😀😀"}},
	{Name: "errors after discard", Src: `rule main = line* #stream $$
rule line = [a-z]+ #atomic "\n"`, Inputs: []string{strings.Repeat("abc\n", 3000) + "x1\n", strings.Repeat("ab\n", 2000) + "\n"}},
	// Elements backtrack into a memoized rule that reads variables.
	{Name: "memoized elements", Src: StreamMemoGrammar, Inputs: []string{"a=1\nb:2\n", "a=1\n:2\n", strings.Repeat("ab=1\ncd:2\n", 1500)}},
	// The start rule is memoized at 0 after the memo before it was pruned.
	{Name: "recursive start", Src: `rule main = item* #stream
rule item = "(" main ")" / [a-z] / "[" main "]" / "(" [0-9]`, Inputs: []string{strings.Repeat("x", 3000), strings.Repeat("(a)", 1000), "[a(b)]c(1", "(1"}},
	// The groups and attributes around the stream repetition or its sequence do not change what
	// streams.
	{Name: "stream in an attributed sequence", Src: `rule main = (([a-z] #atomic)* #stream "!") @diagnostic(name="x") $$`, Inputs: []string{"ab!", "!", "", "a"}},
	{Name: "stream in an attributed group", Src: `rule main = (item* #stream) @diagnostic(name="items") "." $$
rule item = [a-z] #atomic`, Inputs: []string{"ab.", "a", ".", "ab"}},
	// Shapes around the stream repetition and its elements: a diagnostic or an error label on the repetition
	// itself, captures with an action in each element, a recursive start rule that keeps captures, the
	// environment changed by an element and read by a predicate and a lookahead after it, recovery in the
	// element rule, and recovery in the start rule.
	{Name: "diagnostic on the repetition", Src: `rule main = (item* #stream @diagnostic(name="items")) "." $$
rule item = [a-z] #atomic`, Inputs: []string{"ab.", "a", ".", "ab1"}},
	{Name: "error label on the repetition", Src: `rule main = (item* #stream @error(message="expected items")) "." $$
rule item = [a-z] #atomic`, Inputs: []string{"ab.", "a", ".", "ab1"}},
	{Name: "element captures and actions", Src: `rule main = h:"#" rs:item* #stream t:"!"? => ($h, len($rs), $t)
rule item = k:[a-z]+ #atomic "=" v:[0-9]+ #atomic ";" => ($k, $v)`, Inputs: []string{"#a=1;b=22;!", "#a=1;b=;", "#", "#a=1;b=2"}},
	{Name: "recursive start with captures", Src: `rule main = a:item* #stream b:"."? => ($a, $b)
rule item = ("(" m:main ")" => $m) / (x:[a-z] #atomic => $x)`, Inputs: []string{"a(b)c.", "((a)", "(a(b))", strings.Repeat("(", 40) + "a" + strings.Repeat(")", 40)}},
	{Name: "environment, predicate and lookahead", Src: `var n int
rule main = {n := 0} item* #stream &"!" $$ "!"
rule item = "a" {n := n + 1} / "b" {n > 1} / "c" !"d"`, Inputs: []string{"aab!", "ab!", "aacc!", "acd!", "b"}},
	{Name: "recovery in the element rule", Src: `rule main = stmt* #stream $$
rule stmt = (word ";") #recover(skip=[^;]* ";")
rule word = [a-z]+ #atomic`, Inputs: []string{"ab;1;cd;", "1;ab", "ab;;", ";"}},
	{Name: "recovery in the start rule", Src: `rule main = (word ";" #recover(skip=[^;]* ";"))* #stream $$
rule word = [a-z]+ #atomic`, Inputs: []string{"ab;1;cd;", "1;ab", "ab;;", ";"}},
	// Cuts and recovery in streamed elements.
	{Name: "stream element with a cut and recovery", Src: `rule main = stmt* #stream $$
rule stmt = ("(" #cut word ")") #recover(skip=[^)]* ")") / word ";"
rule word = [a-z]+ #atomic`, Inputs: []string{"(ab)cd;", "(1)ab;", "(ab", "(1", "cd;(ab)", ";", ""}},
	// A line feed just before a commit point, which the window keeps for a line start test: the line
	// of a later error counts it once, whether the stream holds the whole input when it commits or not.
	{Name: "line feed before a commit point", Src: `rule main = item* #stream "!"
rule item = "xy" / "\n" !(.* "?") / "<"`, Inputs: []string{"xy\n<", "\n\n<x", "xy\n<\nxy?", "<\n"}},
	{Name: "recovered errors after a line feed", Src: `rule main = item* #stream ";" !.
rule item = ("b" #recover(skip=[^;]* ";")) / [^;]`, Inputs: []string{"a\nb;", "\nab\nc;", "a\n\nbx;b;", "ab\n;"}},
	// A line start reads the unit before the position, which it demands: an input limit below it
	// stops the parse there.
	{Name: "line start under an input limit", Src: `rule main = "<" item* #stream
rule item = (^ / .)+`, Inputs: []string{"<éa", "<a\nb", "<\n\né", "<"}},
}
