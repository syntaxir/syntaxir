// Package inputs generates the inputs of the benchmarks: documents of the benchmark grammars in
// sizes that the benchmarks choose, from a fixed random seed.
package inputs

import (
	"fmt"
	"math/rand/v2"
	"strings"
)

// Inputs are generated from a fixed random seed so that results are reproducible.
func newRand() *rand.Rand { return rand.New(rand.NewPCG(1, 2)) }

var words = []string{"alpha", "beta", "gamma", "delta", "日本語", "naïve", "x", "value", "item", "東京"}

// JSONInput returns about size bytes of JSON: an array of objects.
func JSONInput(size int) string {
	r := newRand()
	var b strings.Builder
	b.WriteString("[\n")
	for i := 0; b.Len() < size; i++ {
		if i > 0 {
			b.WriteString(",\n")
		}
		fmt.Fprintf(&b, `  {"id": %d, "name": "%s \"%s\"", "score": %d.%02d, "active": %t, "tags": [`,
			i, words[r.IntN(len(words))], words[r.IntN(len(words))], r.IntN(1000), r.IntN(100), r.IntN(2) == 0)
		for k := r.IntN(4); k > 0; k-- {
			fmt.Fprintf(&b, `"%s"`, words[r.IntN(len(words))])
			if k > 1 {
				b.WriteString(", ")
			}
		}
		fmt.Fprintf(&b, `], "parent": null, "pos": {"x": %d, "y": -%d.5e3}}`, r.IntN(100), r.IntN(100))
	}
	b.WriteString("\n]\n")
	return b.String()
}

// cjkWords are the words of JSONCJKInput: Japanese, three bytes for each character.
var cjkWords = []string{"東京都", "日本語の文章", "株式会社", "こんにちは", "データ", "検索結果", "大阪", "情報処理",
	"東京タワー", "新しい値", "名前", "春夏秋冬", "電車", "山田太郎"}

// JSONCJKInput returns about size bytes of JSON in the shape of JSONInput whose string values are
// drawn from Japanese text: the input is mostly multi-byte characters, about 2.3 bytes per character.
func JSONCJKInput(size int) string {
	r := newRand()
	var b strings.Builder
	b.WriteString("[\n")
	word := func() string { return cjkWords[r.IntN(len(cjkWords))] }
	for i := 0; b.Len() < size; i++ {
		if i > 0 {
			b.WriteString(",\n")
		}
		fmt.Fprintf(&b, `{"名前":"%s「%s」%s","説明":"%s、%s。%s、%s%s。%s%s%s。","値":%d,"タグ":[`, word(), word(), word(), word(), word(), word(), word(), word(), word(), word(), word(), r.IntN(1000))
		for k := r.IntN(4); k > 0; k-- {
			fmt.Fprintf(&b, `"%s"`, word())
			if k > 1 {
				b.WriteString(",")
			}
		}
		fmt.Fprintf(&b, `],"親":{"%s":"%s%s%s"}}`, word(), word(), word(), word())
	}
	b.WriteString("\n]\n")
	return b.String()
}

// CSVInput returns CSV with rows records, including quoted fields with commas, newlines and quotes.
func CSVInput(rows int) string {
	r := newRand()
	var b strings.Builder
	b.WriteString("id,name,city,amount,note,flag\n")
	for i := 0; i < rows; i++ {
		note := words[r.IntN(len(words))]
		switch r.IntN(6) {
		case 0:
			note = `"` + note + `, ` + words[r.IntN(len(words))] + `"`
		case 1:
			note = `"say ""` + note + `"""`
		case 2:
			note = "\"" + note + "\nnext line\""
		}
		fmt.Fprintf(&b, "%d,%s,%s,%d.%02d,%s,%t\n", i, words[r.IntN(len(words))], words[r.IntN(len(words))],
			r.IntN(100000), r.IntN(100), note, r.IntN(2) == 0)
	}
	return b.String()
}

// XMLInput returns about size bytes of XML with nesting, attributes, references, comments and CDATA.
func XMLInput(size int) string {
	r := newRand()
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\"?>\n<catalog>\n")
	for i := 0; b.Len() < size; i++ {
		fmt.Fprintf(&b, "  <book id=\"b%d\" lang='%s'>\n", i, words[r.IntN(len(words))])
		fmt.Fprintf(&b, "    <title>%s &amp; %s</title>\n", words[r.IntN(len(words))], words[r.IntN(len(words))])
		fmt.Fprintf(&b, "    <price currency=\"JPY\">%d</price>\n", r.IntN(10000))
		b.WriteString("    <authors>\n")
		for k := r.IntN(3) + 1; k > 0; k-- {
			fmt.Fprintf(&b, "      <author><name>%s</name><role>%s</role></author>\n", words[r.IntN(len(words))], words[r.IntN(len(words))])
		}
		b.WriteString("    </authors>\n")
		switch r.IntN(3) {
		case 0:
			b.WriteString("    <!-- reviewed -->\n")
		case 1:
			b.WriteString("    <note><![CDATA[<raw> & text]]></note>\n")
		}
		b.WriteString("    <empty/>\n  </book>\n")
	}
	b.WriteString("</catalog>\n")
	return b.String()
}

// ArithInput returns an arithmetic expression with action expressions action expressions, nested parentheses and unary minus.
// It uses only operators that also form a valid Go expression.
func ArithInput(actionExprs int) string {
	r := newRand()
	ops := []string{"+", "-", "*", "/", "%"}
	var b strings.Builder
	depth := 0
	for i := 0; i < actionExprs; i++ {
		if i > 0 {
			b.WriteString(" " + ops[r.IntN(len(ops))] + " ")
		}
		for r.IntN(4) == 0 && depth < 40 {
			b.WriteString("(")
			depth++
		}
		if r.IntN(8) == 0 {
			b.WriteString("-")
		}
		fmt.Fprintf(&b, "%d", r.IntN(1000))
		for depth > 0 && r.IntN(3) == 0 {
			b.WriteString(")")
			depth--
		}
	}
	b.WriteString(strings.Repeat(")", depth))
	return b.String()
}

// CELInput returns a CEL expression of terms conditions joined by || and &&: comparisons, calls, macros,
// indexes, list, map and string literals, conditionals and comments.
func CELInput(terms int) string {
	r := newRand()
	var b strings.Builder
	word := func() string { return words[r.IntN(len(words))] }
	// CEL identifiers are ASCII.
	name := func() string { return []string{"alpha", "beta", "gamma", "delta", "x", "value"}[r.IntN(6)] }
	for i := 0; i < terms; i++ {
		if i > 0 {
			b.WriteString([]string{" ||\n", " &&\n"}[r.IntN(2)])
		}
		switch r.IntN(6) {
		case 0:
			fmt.Fprintf(&b, "request.%s.size() > %d", name(), r.IntN(1000))
		case 1:
			fmt.Fprintf(&b, "items.exists(i, i.%s in [\"%s\", '%s'])", name(), word(), word())
		case 2:
			fmt.Fprintf(&b, "!(resource[\"%s\"] == %d.%d) // %s", word(), r.IntN(100), r.IntN(100), word())
		case 3:
			fmt.Fprintf(&b, "(has(user.%s) ? %d + %d * 2 : -%d) != 0", name(), r.IntN(100), r.IntN(100), r.IntN(100))
		case 4:
			fmt.Fprintf(&b, "{\"%s\": true, '%s': null}.%s == false", word(), word(), name())
		default:
			fmt.Fprintf(&b, "%s.%s.startsWith(\"%s\")", name(), name(), word())
		}
	}
	b.WriteString("\n")
	return b.String()
}

// MinilangInput returns a minilang program with funcs functions. If broken is positive, about one line in
// broken is corrupted to exercise error recovery.
func MinilangInput(funcs, broken int) string {
	r := newRand()
	var b strings.Builder
	line := 0
	stmt := func(indent, s string) {
		line++
		if broken > 0 && line%broken == 0 {
			s = strings.Replace(s, "=", "= ) $", 1)
		}
		b.WriteString(indent + s + "\n")
	}
	for i := 0; i < funcs; i++ {
		fmt.Fprintf(&b, "// function %d\nfn f%d(a, b, c) {\n", i, i)
		stmt("    ", fmt.Sprintf("let x = a * %d + b[%d] - c.size;", r.IntN(100), r.IntN(10)))
		stmt("    ", fmt.Sprintf("let s = \"%s\";", words[r.IntN(len(words))]))
		b.WriteString("    while x < 100 && !done(x) {\n")
		stmt("        ", fmt.Sprintf("x = x + f%d(x, [1, 2, x %% 3], s);", r.IntN(i+1)))
		b.WriteString("        if x == 42 {\n")
		stmt("            ", "return x > 10 ? -x : x;")
		b.WriteString("        } else {\n")
		stmt("            ", "print(s, x);")
		b.WriteString("        }\n    }\n")
		stmt("    ", "return x;")
		b.WriteString("}\n")
	}
	return b.String()
}

// OutlineInput returns an outline with lines lines, nested at most 10 levels deep.
func OutlineInput(lines int) string {
	r := newRand()
	var b strings.Builder
	depth := 0
	for i := 0; i < lines; i++ {
		switch {
		case r.IntN(3) == 0 && depth < 10:
			depth++
		case r.IntN(3) == 0:
			depth = r.IntN(depth + 1)
		}
		if i == 0 {
			depth = 0
		}
		fmt.Fprintf(&b, "%s%s %d\n", strings.Repeat("  ", depth), words[r.IntN(len(words))], i)
	}
	return b.String()
}

// ActionsInput returns lines lines of four to twelve lowercase words, each word followed by a space, and
// each line ended by ` ;`: the input of the action benchmarks.
func ActionsInput(lines int) string {
	r := newRand()
	var b strings.Builder
	for i := 0; i < lines; i++ {
		for n := 4 + r.IntN(9); n > 0; n-- {
			b.WriteString(strings.Repeat(string(rune('a'+r.IntN(26))), 1+r.IntN(7)))
			b.WriteByte(' ')
		}
		b.WriteString(";\n")
	}
	return b.String()
}
