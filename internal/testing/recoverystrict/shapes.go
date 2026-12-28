package recoverystrict

import (
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// shapeGrammars are grammars of the shapes in which a strict pass and a recovery pass differ most:
// left recursion with a recovery or an insertion in the operand or the skip, recoveries inside
// others, in lookaheads and beside captures and variables, errors with messages, and a #stream
// start rule. Their inputs are valid texts, and mutants of texts, valid and not.
var shapeGrammars = []Grammar{
	{Name: "lr-operand", Start: "main", Recovers: 10, Src: `rule main = stmt* $$
rule stmt = (expr semi) #recover(skip=[^;]* ";")
rule semi = ";" #missing
rule expr = expr "+" term / term
rule term = ([0-9]+ / "(" expr close) #recover(skip="?"+)
rule close = ")" #missing`,
		Inputs:   list("1+2;(3+4)+5;", "1;", ""),
		Rejected: list(mutants("?", "1+2;(3+4)+5;", "(1+2;3;", "1+;2;")...), Samples: 10},
	{Name: "lr-skip", Start: "main", Recovers: 10, Src: `rule main = stmt* $$
rule stmt = ("let " name "=" expr ";") #recover(skip="let "? expr ";")
rule expr = expr "+" term / term
rule term = [a-z0-9]+ / "(" expr ")" #missing
rule name = [a-z]+`,
		Inputs:   list("let a=1+2;", "let a=(b+c)+1;let b=2;", ""),
		Rejected: list(mutants("(", "let a=1+2;", "1+b;let a=(1;", "let 1+(b+c);")...), Samples: 10},
	// The left recursion of s through a only exists with insertion, and in the next grammar only with
	// the skip: the strict pass has other leaders than the recovery pass.
	{Name: "insertion-leaders", Start: "s", Src: `rule a = s "x" / a "w" / "a"
rule s = &"(" "(" #missing s / a`,
		Inputs: list("axw", "ax", "a", "(ax", "axx", "awxw", "(axw"), Samples: 10},
	{Name: "insertion-leaders-statements", Start: "main", Recovers: 10, Src: `rule main = item* $$
rule item = (s ";" #missing) #recover(skip=[^;]* ";")
rule a = s "x" / a "w" / "a"
rule s = &"(" "(" #missing s / a`,
		Inputs:   list("axw;ax;a;", "(ax;", ""),
		Rejected: list(mutants("?", "axw;ax;(a;")...), Samples: 10},
	{Name: "skip-leaders", Start: "s", SkipCycle: true, Src: `rule a = s "x" / a "w" / "a"
rule s = "(" #recover(skip=s "z") / a`,
		Inputs:   list("axw", "ax", "a", "(", "axx", "awxw"),
		Rejected: list("axz", "az", "awz", "axwz", "axxz", "azz", "azx", "azw", "(z", "(axz", "q"), Samples: 10},
	{Name: "skip-leaders-statements", Start: "main", SkipCycle: true, Recovers: 10, Src: `rule main = (s ";")* $$
rule a = s "x" / a "w" / "a"
rule s = "(" #recover(skip=s "z") / a`,
		Inputs:   list("axw;ax;a;", "(;", ""),
		Rejected: list(append(mutants("z", "axw;ax;a;", "axz;a;"), "az;awz;", "axxz;(;", "a;axwz;", "awwz;a;", "azz;", "axz;axz;")...), Samples: 10},
	{Name: "sure-strict", Start: "main", SkipCycle: true, Recovers: 10, Src: `rule main = (item #recover(skip=[^;]* ";"))* $$
rule item = r #recover(skip=[^;]+) ";"
rule r = t "a" / "b"?
rule t = "x" #recover(skip=r "y")`,
		Inputs:   list("xa;;b;", ""),
		Rejected: list(mutants("y", "q;xa;", "zya;xa;b;")...), Samples: 10},
	{Name: "growth-identity", Start: "main", Src: `rule main = stmt* $$
rule stmt = (a ";") #recover(skip=[^;]* ";")
rule a = l:a "+" r:t / x:b "!" / t
rule b = l:a "?" / l:b "-" r:t / t
rule t = d:[0-9] / "(" e:a ")"`,
		Inputs:   list("1-1-1!+2;", "1?-2!;3;"),
		Rejected: list("1"+strings.Repeat("-1", 39)+"!+2;x;", "1-1-1!+;2;", "1?-!;(1-2!);", "(1-2;3!;", "1-1;"), Samples: 10},
	{Name: "skip-twin", Start: "main", Recovers: 10, Src: `rule main = stmt* $$
rule stmt = (word "=" word ";") #recover(skip=word [^;]* ";")
rule word = [a-z]+`,
		Inputs:   list("a=b;", "a=b;c=d;", ""),
		Rejected: list(mutants("?", "a=b;c=d;")...), Samples: 10},
	{Name: "recover-nested", Start: "main", Recovers: 10, Src: `rule main = block* $$
rule block = ("{" stmt* "}" #missing) #recover(skip=[^{}]* "}")
rule stmt = (name "=" value ";") #recover(skip=[^;{}]+ ";")
rule value = ([0-9]+ / block) #recover(skip="?"+)
rule name = [a-z]+`,
		Inputs:   list("{a=1;b=2;}", "{a={b=1;};}{}", ""),
		Rejected: list(mutants("?", "{a=1;b=2;}", "{a={b=?;};}", "{a;b={c;};}")...), Samples: 10},
	{Name: "recover-positive-lookahead", Start: "main", Recovers: 10, Src: `rule main = item* $$
rule item = &head body
rule head = (name ":") #recover(skip=[^:;]+ ":")
rule body = (name ":" [0-9]* ";") #recover(skip=[^;]* ";")
rule name = [a-z]+`,
		Inputs:   list("a:1;b:;", ""),
		Rejected: list(mutants("?", "a:1;bc:2;", "a?:1;b:?;")...), Samples: 10},
	{Name: "recover-negative-lookahead", Start: "main", Recovers: 10, Src: `rule main = (item / stop)* $$
rule item = !stop body
rule stop = ("end" ";") #recover(skip="end" [^;]+ ";")
rule body = (name ":" [0-9]* ";") #recover(skip=[^;]* ";")
rule name = [a-z]+`,
		Inputs:   list("a:1;end;b:;", "end:1;", ""),
		Rejected: list(mutants("?", "a:1;end;", "end:1;b:?;")...), Samples: 10},
	{Name: "recover-lookahead-state", Start: "main", Src: `rule main = (pre / item)* $$
rule pre = "@" #recover(skip=&k k ";")
rule item = stmt #recover(skip="+" &k k [^;]* ";")
rule stmt = a "!" ";" / a "?" ";" / w ";"
rule a = ("+" k / "-") => 1
rule k = w "_"?
rule w = [a-z]+`,
		Inputs:   list("zz;-?;+abcdefgh?;"),
		Rejected: list(mutants("%", "zz;-?;+abc?;")...), Samples: 10},
	{Name: "recover-captures", Start: "main", Recovers: 10, Src: `rule main = item* $$
rule item = (k:name "=" v:name ";" {text($k) != text($v)}) #recover(skip=[^;]* ";")
rule name = [a-z]+`,
		Inputs:   list("a=b;", "a=b;cd=c;", ""),
		Rejected: list(mutants("a", "a=b;ab=a;", "a=a;b=c;")...), Samples: 10},
	{Name: "recover-variables", Start: "main", Recovers: 10, Src: `var n int
rule main = item* $$
rule item = {n := 0} (name "=" name ";" {n := 1}) #recover(skip=[^;]* ";" {n := 2}) tail
rule tail = {n == 2} "!" / {n == 1} "."?
rule name = [a-z]+`,
		Inputs:   list("a=b;", "a=b;.c=d;", ""),
		Rejected: list(append(mutants("!", "a=b;.c=;!", "a;!b=c;"), "a;!", "a;!b;!", "a;b=c;", "a=b;!", "a=b;c;!")...), Samples: 10},
	// The errors of both passes at one position: with the same message and other expected items, with
	// other messages, and without messages and with other items.
	{Name: "error-label", Start: "main", Recovers: 10, Src: `rule main = stmt* $$
rule stmt = "let " name semi
rule semi = (";" #missing) @error("a semicolon")
rule name = [a-z]+ #atomic`,
		Inputs: list("let a;let b;", ""),
		Rejected: list(append(mutants(" ", "let a;let bc;"), "let ab", "let alet b;", "let abc",
			"let ab;let c", "let abc;let d", "let a;let b;let c", "let a;let b;let cd", "let a;let bc;let d")...), Samples: 10},
	{Name: "error-messages", Start: "main", Src: `rule main = line* $$
rule line = pair / list
rule pair = "a" (";" #missing) @error("a semicolon")
rule list = "a" ("," "b") @error("a comma")`,
		Inputs:   list("a;a;", ""),
		Rejected: list("a", "a;a", "aa", "a,", "a,b", "a;a,b", "b"), Samples: 10},
	{Name: "error-brackets", Start: "main", Src: `rule main = list $$
rule list = "[" (list / [0-9])* "]" #missing`,
		Inputs:   list("[]", "[[1]]", "[1[2]3]"),
		Rejected: list("[[", "[1", "[1]]", "[[1]", "[1[2", "[[[1]2]", "]", ""), Samples: 10},
	{Name: "stream", Start: "main", Stream: true, Recovers: 10, Src: `@start
rule main = item* #stream $$
rule item = "a" ";" #missing / "b" ("c" ";") #recover(skip=[^;]* ";")`,
		Inputs:   list("a;a;bc;", "bc;", ""),
		Rejected: list(append(mutants("x", "a;a;bc;", "bx;a;bc;"), "a;a;a", "a;q", "a;a;bx;a;")...), Samples: 10},
	{Name: "stream-resume", Start: "main", Stream: true, Src: `@start
rule main = item* #stream $$
rule item = "a" ";" #missing / "a" "b"`,
		Inputs: list("ab", "aba;"), Rejected: list("a", "a;a", "aba", "abb"), Resumed: []string{"aba"}},
}

// mutants returns texts that differ from each base in one character: without it, with the character
// other in its place, and cut before it. The bases are ASCII.
func mutants(other string, bases ...string) []string {
	var out []string
	for _, base := range bases {
		for i := range base {
			out = append(out, base[:i]+base[i+1:], base[:i]+other+base[i+1:], base[:i])
		}
	}
	return out
}

// sxirFiles are the grammars among the inputs of the grammar of SyntaxIR, beside shapeGrammars.
var sxirFiles = []string{"testdata/grammars/json/json.sxir", "testdata/grammars/csv/csv.sxir", "examples/calculator/calc.sxir"}

// sxirInputs returns the grammars of sxirFiles and shapeGrammars.
func sxirInputs(root string) ([]string, error) {
	var out []string
	for _, rel := range sxirFiles {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			return nil, err
		}
		out = append(out, string(data))
	}
	for _, g := range shapeGrammars {
		out = append(out, g.Src)
	}
	return out, nil
}

// sxirMutants returns the inputs of sxirInputs with a character left out, in six places spread over
// each, and without their third quarter.
func sxirMutants(root string) ([]string, error) {
	inputs, err := sxirInputs(root)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, in := range inputs {
		for k := range 6 {
			i := len(in) * (2*k + 1) / 12
			for !utf8.RuneStart(in[i]) {
				i--
			}
			_, size := utf8.DecodeRuneInString(in[i:])
			out = append(out, in[:i]+in[i+size:])
		}
		out = append(out, in[:strings.LastIndexByte(in[:len(in)/2], '\n')+1]+in[len(in)*3/4:])
	}
	return out, nil
}
