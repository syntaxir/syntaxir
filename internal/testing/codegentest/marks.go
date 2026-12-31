package codegentest

import "strings"

// A MarkCase is a grammar with a place where a node that a memo entry or a record of a Document holds comes back into
// a parse as a value, and a session of edits that parses it again: each grammar once wrote such a node there to clear
// its mark (value.Data.Fresh).
type MarkCase struct {
	Name, Grammar, Text string
	Edits               []MarkEdit
}

// A MarkEdit replaces the text from Start to End, in code points.
type MarkEdit struct {
	Start, End int
	Text       string
}

// Source returns the grammar with main as its start rule.
func (c MarkCase) Source() string {
	i := strings.Index(c.Grammar, "rule main")
	return c.Grammar[:i] + "@start\n" + c.Grammar[i:]
}

// MarkCorpus returns the grammars of MarkCases with the text before the edits and after each as inputs.
//
// A node without the mark that it should have does not take the name of its rule, and captures are not attached to it
// in place but to a tuple around it. So a comparison of the results with source information finds a missing mark. JSON
// has no rule name of an error value, so only a comparison of the views (NodeViews) finds one that misses its mark.
func MarkCorpus() []Case {
	var cases []Case
	for _, c := range MarkCases() {
		text := []rune(c.Text)
		inputs := []string{c.Text}
		for _, e := range c.Edits {
			text = []rune(string(text[:e.Start]) + e.Text + string(text[e.End:]))
			inputs = append(inputs, string(text))
		}
		cases = append(cases, Case{Name: "marks: " + c.Name, Src: c.Source(), Inputs: inputs})
	}
	return cases
}

// MarkCases returns the cases.
func MarkCases() []MarkCase {
	return []MarkCase{
		{"action", `rule main = stmt* $$
rule stmt = mark / semi
rule mark = w:word [0-9]* "!" => $w
rule semi = w:word [0-9]* ";" => $w
rule word = [a-z]+`, "ab12;cd34!ef;", []MarkEdit{{3, 4, "7"}, {4, 5, "!"}, {0, 0, "q;"}}},
		{"element", `rule main = stmt* $$
rule stmt = mark / semi
rule mark = w:pair "!" => $w[1]
rule semi = w:pair ";" => $w[1]
rule pair = [a-z]+ "."`, "ab.;cd.!ef.;", []MarkEdit{{3, 4, "!"}, {7, 8, ";"}, {0, 0, "q.;"}}},
		{"hidden", `rule main = stmt* $$
rule stmt = _q "!" / _p
rule _p = _q
rule _q = -"<" _p -">" ";" / word ";"
rule word = [a-z]+`, "ab;!<cd;>;!ef;", []MarkEdit{{3, 4, ""}, {9, 10, ""}, {0, 0, "q;!"}}},
		{"runs", `rule main = line* [!?] $$
rule line = &(l:item* "!") item / &(l:item* "?") item
rule item = w:word [,.] => $w
rule word = [a-z]+`, strings.Repeat("a,b.c,", 16) + "!", []MarkEdit{{96, 97, "?"}, {0, 0, "z,"}, {98, 99, "!"}}},
		{"scan", `rule main = line* [!?] $$
rule line = &([a-z,.]* "!") item / &([a-z,.]* "?") item
rule item = w:word [,.] => $w
rule word = [a-z]+`, strings.Repeat("a,b.c,", 16) + "!", []MarkEdit{{96, 97, "?"}, {0, 0, "z,"}, {98, 99, "!"}}},
		{"operators", `rule main = (e:expr ";")* $$
rule expr = #operators { operand num; level { infix left plus } }
rule plus = "+" " "
rule num = [0-9]+`, "1+ 2;3+ 4;", []MarkEdit{{3, 4, "8"}, {0, 0, "9;"}, {10, 11, "2"}}},
		{"choices", `rule main = item* $$
rule item = a:(x:word "," / "(" word* ")")? ";" / (word / "." / -"#") "!" / [0-9]+
rule word = [a-z]+`, "ab,;(cdef);gh!.!#!12;", []MarkEdit{{0, 1, "z"}, {4, 5, "("}, {13, 14, "!"}, {0, 0, ";"}}},
		{"recover", `rule main = (stmt #recover(skip=[^;]* ";"))* $$
rule stmt = word "=" word ";"
rule word = [a-z]+`, "a=b;c=;d=e;", []MarkEdit{{0, 1, "z"}, {6, 6, "f"}, {0, 0, "q;"}}},
		{"typed", `type Name = node[string]
type T = node[_]
rule main = (item [0-9]* ";")* $$
rule item T = whole [0-9]* "!" / inner "." / whole
rule inner T = w:whole [0-9]* => $w[1]
rule whole = name ("=" name)
rule name Name = [a-z]+ #atomic`, "a=b;c=d.;e=f1!;", []MarkEdit{{3, 3, "2"}, {8, 9, ""}, {0, 0, "q=q;"}, {12, 12, "."}}},
		{"splice", `rule main = "1"+ c $$ / "2"+ b "." $$
rule c = _p "."
rule b = _p
rule _p = word ";" word
rule word = [a-z]+`, "1ab;cd.", []MarkEdit{{0, 1, "22"}, {0, 2, "1"}}},
		{"ends", markEnds, "k=ab;v:cd;[ef];(gh);ij!;", []MarkEdit{{2, 3, "z"}, {0, 0, "q=q;"}, {9, 10, "x"}, {26, 27, "?"}}},
		{"kinds", markKinds, "k;K;7;abc;<a<b;xy;(ef);k7ab!<c<d>(gh).;=1;@#;+yz;", []MarkEdit{{4, 5, "8"}, {0, 0, "ab;"}, {9, 10, "c"}, {0, 3, "8;"}}},
		{"chosen", markChosen, "[a,b];k=v;?;%;a-b;c;1+2;;", []MarkEdit{{1, 2, "z"}, {0, 0, "%;"}, {16, 19, "d"}, {0, 1, "e=f"}}},
		{"lines", markLines, "1.2+-3.4*(5.6)!;x,y+7.8;6-7*8;", []MarkEdit{{2, 3, "9"}, {0, 0, "1.1;"}, {24, 25, "0"}, {8, 9, ""}}},
	}
}

// markEnds has a rule for each way in which the end of a rule finishes a scope: a tuple with the captures of the
// rule, one of a single element, a node type, a text and the value of another rule.
const markEnds = `type Pair = node[_]
type Name = node[string]
rule main = (stmt [;])* $$
rule stmt = bound / typed / one / text / mark "!" / mark "?"
rule bound = k:word -"=" v:word
rule typed Pair = word ":" word
rule one = -"[" w:word -"]"
rule text = ("(" word ")") #atomic
rule mark = w:word => $w
rule word Name = [a-z]+ #atomic`

// markKinds has a rule for each kind of node that a matcher makes, whose value is that node, and one that holds a node
// of each kind. A capture of an expression without a value has an empty tuple, and one of a hidden sequence a copy of
// its tuple.
const markKinds = `rule main = (stmt ";")* $$
rule stmt = all / literal / folded / digit / run / list / tuple / text / empty / shared / skipped
rule literal = "k"
rule folded = "k"i
rule digit = [0-9]
rule run = [a-c]+
rule list = ("<" [a-z])+
rule tuple = "x" "y"
rule text = ("(" [a-z]+ ")") #atomic
rule empty = "@" x:(-"#")
rule shared = "+" x:_two
rule _two = "y" "z"
rule skipped = "?" #recover(skip=[^;]+)
rule all = "k"i [0-9] [a-c]+ "!" ("<" [a-z])+ ">" (("(" [a-z]+ ")") #atomic) ("?" #recover(skip=[^;]+))?`

// markChosen has rules and an iteration with captures whose value is the tuple of the sequence that matched, or a tuple
// of one element around any other value: a word, the nil of an option and the error of a recovery.
const markChosen = `rule main = (stmt ";")* $$
rule stmt = items / kept / pair / sum
rule items = "[" (l:word "," / word)* "]"
rule kept = (l:word "=" r:word / "?") #recover(skip="%")
rule pair = l:word "-" r:word / word
rule sum = (l:[0-9] "+" r:[0-9])?
rule word = [a-z]+`

// markLines has operand lines that make a tuple, with captures and without, one of them in the sequence of a choice,
// and operators whose actions return an operand or a struct.
const markLines = `type Bin = { L _; R _ }
rule main = (e:expr -";")* $$
rule expr = #operators {
    operand num "." num
    operand l:num "-" r:num / num
    operand x:name "," y:name
    operand "(" e:expr ")" => $e
    level { infix left "+" => Bin{L: $lhs, R: $rhs} }
    level { infix left "*" }
    level { prefix "-" => $rhs }
    level { postfix "!" => $lhs }
}
rule num = [0-9]+
rule name = [a-z]+`
