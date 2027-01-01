# Incremental Parsing Performance

How much an edit costs depends on the grammar and on where the edit is. This guide shows what a reparse after a
one-character edit reuses, with programs that time it on your machine, and lists the limits of the engine `Document`. It
assumes the `Document` API of [Incremental Parsing](incremental.md). Published timings of editing and reparsing are in
[Performance](../performance.md#where-syntaxir-stands).

## Reparsing After One Edit

This program edits one digit in the middle of the text, times each step over repeated runs, and checks that the
incremental tree equals a fresh parse:

<details>
<summary>The benchmark program</summary>

<!-- example: program main.go measured -->
```go
package main

import (
	"encoding/json"
	"fmt"
	"log"
	goruntime "runtime"
	"strings"
	"time"

	"syntaxir.dev/sxir/pkg/compiler"
	"syntaxir.dev/sxir/pkg/grammar"
)

// Three grammars for a file of "key = value" lines.
var grammars = []struct {
	name, grammar string
	line          func(i int) string
}{
	{"settings, one rule per line", `@start
rule main =  (setting / blank)* $$
rule setting =  key " = " value "\n"
rule key =  [a-z_]+ #atomic
rule value =  [^\n]+ #atomic
rule blank =  "\n" `,
		func(i int) string { return fmt.Sprintf("key_%c = value %d\n", 'a'+i%26, i) }},

	{"calc (Operators Rule expressions)", `
@start
rule main =  (assign / blank)* $$
rule assign =  n:name " = " e:expr "\n"
rule name =  [a-z_]+ #atomic
rule blank =  "\n"
rule expr = #operators {
    operand [0-9]+ #atomic
    operand "(" x:expr ")" => $x
    level { infix left "+" / "-" }
    level { infix left "*" / "/" }
}`,
		func(i int) string { return fmt.Sprintf("x_%c = 1+2*(3-%d)*4/5+6\n", 'a'+i%26, i%10) }},

	{"settings, everything in one rule", `@start
rule main =  ([a-z_]+ #atomic " = " [^\n]+ #atomic "\n" / "\n")* $$ `,
		func(i int) string { return fmt.Sprintf("key_%c = value %d\n", 'a'+i%26, i) }},
}

// avg returns the average duration of n runs of f.
func avg(n int, f func()) time.Duration {
	start := time.Now()
	for i := 0; i < n; i++ {
		f()
	}
	return time.Since(start) / time.Duration(n)
}

// live returns how many MiB of heap are still reachable after build has run and the garbage was collected.
func live(build func() any) float64 {
	goruntime.GC()
	var before, after goruntime.MemStats
	goruntime.ReadMemStats(&before)
	keep := build()
	goruntime.GC()
	goruntime.ReadMemStats(&after)
	goruntime.KeepAlive(keep)
	return float64(after.HeapAlloc-before.HeapAlloc) / (1 << 20)
}

func main() {
	for _, g := range grammars {
		p, err := compiler.Compile(grammar.FromString("grammar.sxir", g.grammar), compiler.WithStart("main"))
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(g.name)
		for _, lines := range []int{1000, 10000, 100000} {
			var b strings.Builder
			for i := 0; i < lines; i++ {
				b.WriteString(g.line(i))
			}
			text := b.String()
			runs := 200000 / lines

			parse := avg(runs, func() { p.Parse(text) })
			first := avg(runs, func() {
				doc, _ := p.NewDocument(text)
				doc.Parse()
			})

			// Replace the first digit after "= " in the middle of the text, over and over.
			doc, _ := p.NewDocument(text)
			doc.Parse()
			pos := strings.Index(text[len(text)/2:], "= ") + len(text)/2 + 2 // the text is ASCII
			var edit, reparse time.Duration
			for i := 0; i < runs; i++ {
				start := time.Now()
				doc.Edit(pos, pos+1, string(rune('0'+i%10)))
				edit += time.Since(start)
				start = time.Now()
				doc.Parse()
				reparse += time.Since(start)
			}
			st := doc.Stats()

			// The incremental result must equal a fresh parse.
			got, _ := doc.Parse()
			want, _ := p.Parse(doc.Text())
			gotJSON, _ := json.Marshal(got)
			wantJSON, _ := json.Marshal(want)

			fmt.Printf("  %6d lines: Parse %-8v NewDocument+Parse %-8v Edit %-8v reparse %-8v (evaluated %d, reused %d) equal=%v\n",
				lines, parse.Round(10*time.Microsecond), first.Round(10*time.Microsecond),
				(edit / time.Duration(runs)).Round(10*time.Microsecond), (reparse / time.Duration(runs)).Round(10*time.Microsecond),
				st.Evaluated, st.Reused, string(gotJSON) == string(wantJSON))
		}
		if g.name == grammars[0].name {
			var b strings.Builder
			for i := 0; i < 100000; i++ {
				b.WriteString(g.line(i))
			}
			text := b.String()
			tree := live(func() any { n, _ := p.Parse(text); return n })
			both := live(func() any {
				doc, _ := p.NewDocument(text)
				n, _ := doc.Parse()
				return []any{doc, n}
			})
			fmt.Printf("  memory at 100000 lines (%.1f MiB of text): tree from Parse %.0f MiB, Document with its tree %.0f MiB\n",
				float64(len(text))/(1<<20), tree, both)
		}
	}
}
```

</details>

```text
settings, one rule per line
    1000 lines: Parse ... NewDocument+Parse ... Edit ... reparse ... (evaluated 3, reused 1002) equal=true
   10000 lines: Parse ... NewDocument+Parse ... Edit ... reparse ... (evaluated 3, reused 10002) equal=true
  100000 lines: Parse ... NewDocument+Parse ... Edit ... reparse ... (evaluated 3, reused 100002) equal=true
  memory at 100000 lines (1.9 MiB of text): tree from Parse 6 MiB, Document with its tree 81 MiB
calc (Operators Rule expressions)
    1000 lines: Parse ... NewDocument+Parse ... Edit ... reparse ... (evaluated 3, reused 1003) equal=true
   10000 lines: Parse ... NewDocument+Parse ... Edit ... reparse ... (evaluated 3, reused 10003) equal=true
  100000 lines: Parse ... NewDocument+Parse ... Edit ... reparse ... (evaluated 3, reused 100003) equal=true
settings, everything in one rule
    1000 lines: Parse ... NewDocument+Parse ... Edit ... reparse ... (evaluated 1, reused 999) equal=true
   10000 lines: Parse ... NewDocument+Parse ... Edit ... reparse ... (evaluated 1, reused 9999) equal=true
  100000 lines: Parse ... NewDocument+Parse ... Edit ... reparse ... (evaluated 1, reused 99999) equal=true
```

## What the Numbers Mean

The times, shown here as `...`, depend on the machine. The counts in parentheses and the comparison with a fresh parse
do not.

- **Here the reparse evaluates a few rules, whatever the size of the document.** With one rule per line, it takes the
  lines before and after the edit from the resumed `line*` and parses one line. The lines before the edit and those
  after it are each taken as one span, which shares its part of the old list, so this work grows only with the
  logarithm of the number of lines. Generated TypeScript parsers take one step for each reused line instead.
- **`Edit` does not visit the whole memo table.** It updates the entries at the positions that it replaced; any other
  entry is brought up to date when it is next looked up. A text of 4,096 positions or more is held in pieces, so an
  edit copies their descriptors and not the text, except when the pieces become so many that they are merged.
- **An edit that changes the length moves no node.** Each reused result after the edit is placed under one shift, a
  small object that holds how far its positions moved, and so is the whole span of lines after the edit. No node
  is visited or changed, and trees from earlier parses keep their positions. Reading the elements of a shifted list, or
  the children of a shifted node, builds each of them at its position, which takes time in proportion to their number;
  in an action, an index builds only the element that it takes, a cast those that it examines, and `map`, `filter` and
  the folds those that they visit.
  `Document.ParseValue` of a generated Go parser returns a view over these nodes, so the same holds for it.
  Generated TypeScript parsers copy such a reused value instead.
- **The gain depends on how much a reused unit costs.** An Operators Rule-expression line costs much more to parse than
  a `key = value` line, and no more to reuse, so a reparse saves more there. A file that one rule parses still gains:
  its repetition resumes.
- **The first parse does more work than `Parse`**, because nearly every rule call is memoized (an ordinary parse
  memoizes only calls that repeat).
- **Memory is a multiple of the tree.** The line starting "memory" shows the live heap for the first grammar at 100,000
  lines: the tree from `Parse` alone against a `Document` that also holds the memo table (an entry per rule call), the
  records of long repetitions (about 80 bytes per element), the text as code points (four bytes each) and an offset
  table next to the string.
- **Bursts of edits are fine up to a point.** Entries that several edits affect are brought up to date once, when they
  are looked up. An entry that is more than 128 edits behind is not used, and its call is evaluated again, so parse from
  time to time during a long run of edits.

## A Real Grammar

A real grammar, [alpha-parsers/json](../../testdata/grammars/json/json.sxir), on an array of 5,000 objects (283 KB). Run it from the
root of the repository:

<!-- example: repository -->

<details>
<summary>The program</summary>

```go
// jsondoc/main.go
package main

import (
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"syntaxir.dev/sxir/pkg/compiler"
	"syntaxir.dev/sxir/pkg/grammar"
)

// Run it from the root of the repository: go run ./jsondoc testdata/grammars/json/json.sxir
func main() {
	src, err := os.ReadFile(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	p, err := compiler.Compile(grammar.FromString("grammar.sxir", string(src)), compiler.WithStart("main"))
	if err != nil {
		log.Fatal(err)
	}

	// An array of 5,000 objects.
	var b strings.Builder
	b.WriteString("[\n")
	for i := 0; i < 5000; i++ {
		if i > 0 {
			b.WriteString(",\n")
		}
		fmt.Fprintf(&b, `  {"id": %d, "name": "item %d", "tags": ["a", "b"]}`, i, i)
	}
	b.WriteString("\n]\n")
	text := b.String()
	fmt.Printf("%d bytes\n", len(text))

	start := time.Now()
	if _, err := p.Parse(text); err != nil {
		log.Fatal(err)
	}
	fmt.Println("Parse:               ", time.Since(start).Round(time.Millisecond))

	doc, err := p.NewDocument(text)
	if err != nil {
		log.Fatal(err)
	}
	start = time.Now()
	if _, err := doc.Parse(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("first Document.Parse:", time.Since(start).Round(time.Millisecond), doc.Stats())

	// Change the last digit of "id": 2500.
	pos := strings.Index(text, `"id": 2500`) + len(`"id": 250`) // the text is ASCII
	start = time.Now()
	if err := doc.Edit(pos, pos+1, "7"); err != nil {
		log.Fatal(err)
	}
	edit := time.Since(start)
	start = time.Now()
	if _, err := doc.Parse(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("Edit:                ", edit.Round(10*time.Microsecond))
	fmt.Println("reparse:             ", time.Since(start).Round(10*time.Microsecond), doc.Stats())
}
```

</details>

```bash
go run ./jsondoc testdata/grammars/json/json.sxir
```

```text
282783 bytes
Parse:                ...
first Document.Parse: ... {315007 10001 10001 0}
Edit:                 ...
reparse:              ... {11 5024 26 4998}
```

The times depend on the machine, so they are not shown. The numbers in braces are the `ParseStats` of the Document:
evaluated, reused, memo hits and resumed repetition elements. The full parse evaluates 315,007 rule bodies; after the
edit 11 run and 5,024 results are reused: 26 from the memo table and 4,998 elements of the top-level array, which the
reparse resumes instead of looking each one up.

## Limits

Keep these in mind:

- Positions are in code points (default) or bytes, never UTF-16 units. An editor protocol that counts UTF-16 units needs
  a conversion, or a `Document` in `Bytes` mode with its own mapping.
- The whole text and memo table are in memory. The engine can discard reuse history with `ResetHistory`; generated
  Go's Node Document has no reset method.
- `Parse` returns a complete tree each time. The engine Document can report conservative changes through
  [opt-in notifications](document-changes.md); generated Go's Node Document has no change-notification API.
- The engine Document is unavailable with `Recognize` or [streams](streaming.md). Generated Go offers the
  smaller [`-document` API](generated-documents.md); `-types` adds
  `Document.ParseValue`, which returns typed views over the result of `Parse`. It does not include the history, batch-edit or snapshot APIs of [Incremental Parsing](incremental.md).
- With `-observability`, generated Go Documents can trace and profile each `Parse` or `ParseValue` invocation. Constructor options are retained defaults; per-call options override only that invocation. Events report actual calls, including a memo hit without replaying nested calls, and per-invocation profile increases in `Evals` and `MemoHits` match `Stats().Evaluated` and `.Reused` after completed parses. Same-Document operations from a callback are unsupported; see [generated Document tracing](debugging.md#tracing-and-profiling-generated-go-documents).
- A `Document` is single-threaded. Parse in the goroutine that owns it.

## Related Topics

- [What Incremental Parsing Reuses](incremental-reuse.md): writing grammars that reuse well.
- [Performance](../performance.md): current benchmark results and how to measure your grammar.
- [Debugging and Profiling](debugging.md): tracing and profiling a `Document`.
