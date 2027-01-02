package codegentest

import (
	"math/rand/v2"
	"strings"
	"unicode/utf8"
)

// DocumentEdit replaces the characters from Start to End of the text of a Document with Text.
type DocumentEdit = struct {
	Start, End int
	Text       string
}

// MinilangEditPieces and CSVEditPieces are the texts that EditedDocument.Trace inserts into texts of
// examples/minilang and testdata/grammars/csv: whitespace, comments, keywords, names, literals and
// punctuation of each language, so that the edits make valid and invalid texts both.
var (
	MinilangEditPieces = []string{" ", "\n", "x", "1", ";", "let y = 2;", "fn", "if", "else", "{", "}", "(", ")", ",", "true", "// c\n", "// a comment of some length\n", "                  ", "\"s\"", "=", "+"}
	CSVEditPieces      = []string{",", "\n", "a", "1", "\"q\"", "\"", " ", "x,y\n"}
)

// EditedDocument is a text of a Document of the grammar Src, whose start rule is main, and the pieces
// that Trace inserts into it.
type EditedDocument struct {
	Name, Src, Text string
	Pieces          []string
}

// LexicalEditedDocuments are texts of blanks and comments of every length around 16 units, whose values
// are discarded, so that the calls evaluate value-less lexical twins, one of them a threshold rule and
// one beside a token that a parse can insert (LexicalMissingGrammar).
func LexicalEditedDocuments() []EditedDocument {
	var list, pairs strings.Builder
	for i := range 24 {
		list.WriteString("ab" + strings.Repeat(" ", i) + ";c/*" + strings.Repeat("d", i) + "*/ ;")
		pairs.WriteString("ab" + strings.Repeat("--", i) + ";c" + strings.Repeat("--", i/2) + ".;")
	}
	blanks := []string{" ", "e", ";", "!", "/*", "*/", "/* fghijklmnop */", strings.Repeat(" ", 15), strings.Repeat(" ", 16), "f;"}
	return []EditedDocument{
		{"blanks and comments", lexicalListGrammar, list.String(), blanks},
		{"blanks and comments beside a missing token", LexicalMissingGrammar, list.String(), blanks},
		{"threshold twins", lexicalThresholdGrammar, pairs.String(), []string{"-", "--", ".", ";", "!", "g", "h;", strings.Repeat("-", 15), strings.Repeat("-", 16)}},
	}
}

// Trace returns n edits of the text that the seed determines, each applied to the text that the edits
// before it leave. Every second edit undoes the one before it, so that the parses between them read
// texts that match again, with the entries of both texts. The others delete up to three characters,
// insert one of the pieces, or do both, at a position near the edit before them half of the time, as an
// editor makes them, and anywhere in the text otherwise. Positions are characters, the default unit of a
// Document.
func (d EditedDocument) Trace(n int, seed uint64) []DocumentEdit {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	text := []rune(d.Text)
	out := make([]DocumentEdit, 0, n+1)
	last := len(text) / 2
	for len(out) < n {
		var at int
		if rng.IntN(2) == 0 {
			at = min(max(last+rng.IntN(41)-20, 0), len(text))
		} else {
			at = rng.IntN(len(text) + 1)
		}
		del := min(rng.IntN(4), len(text)-at)
		piece := ""
		if del == 0 || rng.IntN(3) > 0 {
			piece = d.Pieces[rng.IntN(len(d.Pieces))]
		}
		out = append(out, DocumentEdit{Start: at, End: at + del, Text: piece},
			DocumentEdit{Start: at, End: at + utf8.RuneCountInString(piece), Text: string(text[at : at+del])})
		last = at
	}
	return out[:n]
}

// Apply returns text after the edit e, whose positions are characters.
func (d EditedDocument) Apply(text string, e DocumentEdit) string {
	r := []rune(text)
	return string(r[:e.Start]) + e.Text + string(r[e.End:])
}
