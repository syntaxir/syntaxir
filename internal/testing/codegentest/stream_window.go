package codegentest

// StreamWindowCase is a grammar and a line of it that a stream repeats. Lines is the number of lines of
// the shorter stream, Per the number of elements of a line, Limit the diagnostic limit, 0 for none, and
// Missing the missing-token limit, 0 for none.
type StreamWindowCase struct {
	Name, Src, Line            string
	Lines, Per, Limit, Missing int
}

// StreamWindowCases are streams of a repeated line whose memory count follows the window of the
// memory theorem of the streaming proof (spec/proofs/streaming.md): the largest count after a commit
// is the same, up to the sampling of where node chunks are split, for a stream four times as long.
// They keep the records of skip-run, run and scan sites, and memo entries that hold recovered
// errors, which a stream drops with its memo, and missing-token insertions, which it drops with them.
var StreamWindowCases = []StreamWindowCase{
	{"memo", `@start
rule main = item* #stream !.
rule item = a:word "," b:word "\n" / a:word "," b:word ";"
rule word = [a-z]+
`, "abc,abc\n", 2048, 1, 0, 0},
	{"recover limited", `@start
rule main = stmt* #stream !.
rule stmt = ([a-z]+ "=" [0-9]+ ";") #recover(skip=[^;]* ";")
`, "a=1;b;", 2048, 2, 2, 0},
	// The skip expression of the recovery is a skip-run site whose records keep expectations.
	{"skip records limited", `@start
rule main = item* #stream !.
rule item = x / .
rule x = ("b" #recover(skip=(word / [a-z ])*)) "c"
rule word = [a-z]+ !"="
`, "bab abc cxbaa a!c", 2048, 16, 2, 0},
	// list is a run site, which the second alternative walks again from the second word on.
	{"run sites", `@start
rule main = item* #stream !.
rule item = list "x" ";" / word "," list "y" ";"
rule list = (word ",")*
rule word = [a-z]+
`, "ab,cd,ef,gh,ij,kl,mn,op,qr,st,uv,wx,ab,cd,ef,gh,ij,kl,mn,op,qr,st,uv,wx,y;", 512, 1, 0, 0},
	// ws is a scan site: the second alternative walks the spaces again.
	{"scan sites", `@start
rule main = item* #stream !.
rule item = ws "a" ws ";" / ws "b" ws ";"
rule ws = [ ]*
`, "                                        b;", 512, 1, 0, 0},
	// Each line inserts a semicolon, whose insertion the path records; the diagnostic limit drops the
	// errors of the insertions, so what grows without the drop of the insertions is the path.
	{"missing", `@start
rule main = item* #stream !.
rule item = [a-z]+ ";" #missing [ \n]*
`, "ab cd;\n", 2048, 2, 2, 1 << 20},
	// Each step of the growth of e inserts a semicolon, which the seed that the step adopts keeps
	// until the next step replaces it or the growth ends.
	{"missing left recursion", `@start
rule main = line* #stream !.
rule line = e [\n]*
rule e = e "+" [a-z] ";" #missing / [a-z]
`, "a+b+c\n", 2048, 1, 2, 1 << 20},
	// The seed of the growth of e inserts a semicolon, which every later seed of the growth keeps.
	{"missing seed", `@start
rule main = line* #stream !.
rule line = e [\n]*
rule e = e "+" [a-z] / [a-z] ";" #missing
`, "a+b+c\n", 2048, 1, 2, 1 << 20},
	// The cycle of e, f and g has two leaders, whose growths run in contexts. Its rules insert, so no
	// context and no memo keeps a result of theirs.
	{"missing two leaders", `@start
rule main = line* #stream !.
rule line = e [\n]*
rule e = f "+" [a-z] / [a-z] ";" #missing
rule f = g / e
rule g = f "-" [a-z] / e
`, "a-c+b\n", 2048, 1, 2, 1 << 20},
	{"recover two leaders", `@start
rule main = line* #stream !.
rule line = e [\n]*
rule e = f "+" [a-z] / r
rule f = g / e
rule g = f "-" [a-z] / e
rule r = ([a-z] ";") #recover(skip=[a-z]*)
`, "a-c+b\n", 2048, 1, 2, 0},
	// The growth of the second leader of the cycle reads no seed of the first where g matches "q", so
	// the memo stores a leader's result from a context, in a parse that inserts elsewhere. From 2,048
	// lines on, the largest count changes by less than StreamCountSlack: the engine's still rises by 92
	// bytes from 2,048 to 4,096 lines.
	{"two leaders stored in a context", `@start
rule main = line* #stream !.
rule line = (e / z) [\n]*
rule z = "z" ";" #missing
rule e = f "+" [a-z] / "x"
rule f = g / e
rule g = "q" / f "-" [a-z] / e
`, "q+b\nz\nx-c+b\n", 2048, 3, 2, 1 << 20},
}

// StreamCountSlack is how far the largest memory count of a stream of StreamWindowCases may rise
// when the stream is four times as long: the counts after the commits are sampled where the chunks
// of nodes are split, which falls at more places in an element on a longer stream. Anything a stream
// kept for each element would add a byte or more for each of the three quarters of the elements of
// the longer stream.
const StreamCountSlack = 256
