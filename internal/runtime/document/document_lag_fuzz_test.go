package document_test

import (
	"fmt"
	"math/rand/v2"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// TestDocumentResultsAfterLongEditRunsAreFresh edits Documents of grammars whose entries depend on
// positions, hold recovered errors, examine the unit before their position, read variables or grow a
// left recursion, with runs of random edits between their parses, some of them hundreds of edits long,
// so that the parses meet memo entries far behind the log, which a lookup brings up to date through the
// index of the log. Every parse returns what a parse of its text from scratch returns.
func TestDocumentResultsAfterLongEditRunsAreFresh(t *testing.T) {
	t.Parallel()
	grammars := []struct {
		name, src, alphabet string
	}{
		{"pinned", `type At = { At int }
@start
rule main = (at / word)* $$
rule at At = "@" n:word => At{At: $n.Start}
rule word = [a-zé]+ ","? #atomic`, "abé,@"},
		{"recovered", `@start
rule main = (stmt)* $$
rule stmt = (name "=" num ";") #recover(skip=[^;]+ ";")
rule name = [a-z]+ #atomic
rule num = [0-9]+ #atomic`, "ab=1;?"},
		{"unit before", `@start
rule main = (line / blank)* $$
rule blank = "\n"
rule line = ^ word ("," word)* "\n"
rule word = [a-z]+ #atomic`, "ab,\n"},
		{"variables", `var s string
var a string
var b string
var c string
@start
rule main = h:head { a := text($h) + "1"; b := text($h) + "2"; c := "z" } ";" ({ s := a } u "!" / { s := c } { s := b } u "!" / { s := c } { s := a } u)* $$
rule head = [a-z]* #atomic
rule u = { s != "" } bb
rule bb = "b"`, "ab;!"},
		{"left recursion", `@start
rule main = x* e $$
rule x = "x"
rule e = e "+" n / n
rule n = [0-9]+ #atomic`, "x+12"},
	}
	runs := []int{1, 7, 130, 400, 3}
	for _, g := range grammars {
		prog := mustCompile(t, g.src)
		alphabet := []rune(g.alphabet)
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			for seed := range uint64(3) {
				t.Run(fmt.Sprintf("%s/%s/%d", g.name, b, seed), func(t *testing.T) {
					rng := rand.New(rand.NewPCG(seed, 110))
					word := func(n int) []rune {
						w := make([]rune, n)
						for i := range w {
							w[i] = alphabet[rng.IntN(len(alphabet))]
						}
						return w
					}
					text := word(20 + rng.IntN(40))
					o := ParseOptions{Backend: b, Unit: input.CodePoints}
					d, err := prog.NewDocumentWith("main", string(text), o)
					if err != nil {
						t.Fatal(err)
					}
					check := func(when string) {
						t.Helper()
						n, err := d.ParseWith(o)
						got := dump(t, n, err)
						fn, ferr := prog.ParseWith("main", d.Text(), o)
						if want := dump(t, fn, ferr); got != want {
							t.Fatalf("%s, text %q: the Document returned\n%s\nwant the result from scratch\n%s", when, d.Text(), got, want)
						}
					}
					check("the first parse")
					for ri, run := range runs {
						for range run {
							start := rng.IntN(len(text) + 1)
							end := start + rng.IntN(min(len(text)-start, 3)+1)
							var rep []rune
							switch rng.IntN(3) {
							case 0: // a replacement of the same length
								rep = word(end - start)
							case 1:
								rep = word(rng.IntN(3))
							}
							if err := d.Edit(start, end, string(rep)); err != nil {
								t.Fatal(err)
							}
							text = append(append(append([]rune{}, text[:start]...), rep...), text[end:]...)
						}
						check(fmt.Sprintf("the parse after run %d of %d edits", ri, run))
					}
				})
			}
		}
	}
}
