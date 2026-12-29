# Reparse a Document on Every Keystroke

**Problem.** An editor, a preview or a linter holds a text that the user edits, and wants a fresh tree and the current
errors after every keystroke, without parsing the whole text again each time.

Keep a `Document`: it holds the text and remembers what the last parse did. `Edit` records a change, and `Parse` runs
the grammar again, but takes every result that the change did not touch from the last parse.

The grammar is that of [Report several errors in one run](several-errors.md), with a root that builds nothing. A text that
is half typed is not valid, so the grammar recovers from errors, and every keystroke gets a tree and the errors so far.

```sxir
// settings.sxir
type Setting = { Key node[string]; Value node[string] }
type Item ~ Setting | error

@start
rule main = -ws (setting -ws)* $$

// If a setting does not parse, skip to the next ";" (but not past a line end) and carry on.
rule setting Item = s:entry #recover(skip=[^;\n]+ ";"?) => $s

rule entry Setting = (
    k:key #atomic -ws "=" @error(message="expected '='") -ws v:value -ws ";" @error(message="expected ';'")
) => Setting{Key: $k, Value: $v}
rule value = number #atomic / string #atomic / _|_ @error(message="expected a number or a string")

rule key = [a-z_]+
rule number = [0-9]+
rule string = "\"" [^"\n]* "\"" @error(message="unterminated string")

rule ws = (&[ \t\r\n] .)*
```

The program builds a text of 10,000 settings, then types `timeout = 30;` on a new line in the middle of it, one
character at a time, and prints what each `Parse` cost.

<!-- example: program main.go -->
```go
// main.go
package main

import (
	_ "embed"
	"fmt"
	"log"
	"strings"
	"time"

	"syntaxir.dev/sxir/pkg/compiler"
	"syntaxir.dev/sxir/pkg/grammar"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

//go:embed settings.sxir
var grammarSrc string

func main() {
	p, err := compiler.Compile(grammar.FromString("grammar.sxir", grammarSrc), compiler.WithStart("main"))
	if err != nil {
		log.Fatal(err)
	}

	// A file of 10,000 settings, one per line.
	var b strings.Builder
	for i := 0; i < 10000; i++ {
		fmt.Fprintf(&b, "setting_%c = %d;\n", 'a'+i%26, i)
	}
	text := b.String()

	doc, err := p.NewDocument(text)
	if err != nil {
		log.Fatal(err)
	}
	start := time.Now()
	doc.Parse()
	fmt.Printf("%-18s %8s  evaluated %5d  reused %5d\n", "first parse", time.Since(start).Round(time.Microsecond), doc.Stats().Evaluated, doc.Stats().Reused)

	// The user opens a new line in the middle of the file and types a setting, one character at a time.
	pos := strings.Index(text, "setting_a = 4992;")
	doc.Edit(pos, pos, "\n")
	for _, ch := range "timeout = 30;" {
		if err := doc.Edit(pos, pos, string(ch)); err != nil {
			log.Fatal(err)
		}
		pos++
		start := time.Now()
		_, err := doc.Parse() // an editor would show the errors and use the tree where it can
		elapsed := time.Since(start)
		var n int
		if errs, ok := err.(value.SyntaxErrors); ok {
			n = len(errs)
		}
		fmt.Printf("typed %-12q %8s  evaluated %5d  reused %5d  errors %d\n",
			string(ch), elapsed.Round(time.Microsecond), doc.Stats().Evaluated, doc.Stats().Reused, n)
	}

	// For comparison: parsing the final text from scratch.
	start = time.Now()
	p.Parse(doc.Text())
	fmt.Printf("%-18s %8s\n", "parse from scratch", time.Since(start).Round(time.Microsecond))
}
```

On an Apple M3 Max with Go 1.27.1 (the times, shown as `...`, differ from run to run; `evaluated` and `reused` do not differ much):

```text
first parse ...  evaluated 90005  reused     0
typed "t" ...  evaluated 10009  reused 29988  errors 1
typed "i" ...  evaluated     6  reused 24998  errors 1
typed "m" ...  evaluated     6  reused 24998  errors 1
typed "e" ...  evaluated     6  reused 24998  errors 1
typed "o" ...  evaluated     6  reused 24998  errors 1
typed "u" ...  evaluated     6  reused 24998  errors 1
typed "t" ...  evaluated     6  reused 24998  errors 1
typed " " ...  evaluated     7  reused 24997  errors 1
typed "=" ...  evaluated     9  reused 24999  errors 1
typed " " ...  evaluated     6  reused 25000  errors 1
typed "3" ...  evaluated     8  reused 25000  errors 1
typed "0" ...  evaluated     7  reused 25001  errors 1
typed ";" ...  evaluated     6  reused 15014  errors 0
parse from scratch ...
```

## How It Works

- **`Stats` shows what was reused.** `Evaluated` is the number of rule bodies that ran, `Reused` the number of results
  that were taken instead of run. The first parse ran 90,005 rule bodies. After a keystroke, 6 to 9 ran: the root, the
  setting being typed and the rules inside it, and the 15,000 to 25,000 other results were reused. The first error is
  the exception: the letter `t` ran 10,009, because a recovery pass runs only when the strict pass, the one without
  recovery, finds the text invalid, and this one had no results of its own yet, so it ran `setting` once for each line.
  The first parse is slower than a plain `Parse` (19 ms against 5 ms here), because a `Document` memoizes every rule call so that an edit
  can reuse any of them.
- **Why only a few.** A result is kept if the edit is outside the text that its rule looked at. A setting looks at its own
  text and the character after it, so settings elsewhere are kept; the root and the rules that contain the edit look at
  it, so they run again. The repetition at the root, 10,000 settings long, is not run element by element: it resumes
  from the last parse. See the guide for the details.
- **The cost still grows with the document.** Taking 25,000 results is not free. For this grammar, a keystroke cost
  about 0.1 ms for 1,000 lines, 1.2 ms for 10,000 lines and 16 ms for 100,000 lines, in the median over the 13
  keystrokes, against about 0.45, 4.6 and 47 ms to parse from scratch (measured with a variant of the program that
  takes the number of lines as an argument). Reuse is about four times faster here, not independent of the size, and
  the grammar decides how much: see below.
- **Errors are part of the result.** A half-typed line is an error, and `Parse` returns the tree together with a
  `value.SyntaxErrors`, as in the previous recipe. After `timeout = 30;` is complete, the errors are gone.
- **`Edit(start, end, text)` counts in the position unit of the document** (code points by default; `Bytes` with
  `runtime.WithUnit(input.Bytes)` when `NewDocument` is created). It only records the change; the next `Parse` does the work, and
  several edits can come before one.

## Writing a Grammar That Reuses Well

The unit of reuse is the rule call, so:

- **Give each unit its own rule**: one line, one statement, one declaration, one list item, called from a flat
  repetition (`line*`). A grammar written as one big rule has little to reuse.
- **Use a repetition for a list, not recursion.** With `lines = line lines?`, every call before the edit looks at
  everything after it, so all of them run again.
- **Avoid lookahead that can reach the end of the text** and positions stored in values (`.Start` or `.End` in an action); both
  make the rules that use them run again after every edit.
- **Check with `Stats`** as above: a good grammar evaluates a handful of rule bodies per keystroke.

## Variations and Limits

- **Keep the last good tree.** The next `Parse` may change a tree that `Parse` returned (it may move the nodes that
  it reuses to their new positions). To keep it, take `tree.Clone()` before editing again.
- **Concurrency.** A `Document` is not safe for concurrent use; a `Parser` is. Use one document per editor buffer.
- **Time limit per keystroke.** If a parse can take long, parse after the user pauses, and apply the edits made
  meanwhile together, with several `Edit` calls before one `Parse`.
- **Only the errors.** A `Document` cannot be used with `Recognize`; it always builds the tree.

See the guide on [incremental parsing](../guide/incremental.md) for
the model of reuse, the full API, and more on writing grammars that reuse well.
