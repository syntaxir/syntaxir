package libgo

import (
	"errors"
	"testing"
	"unicode/utf8"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// unitsGettersRule is the rule main = "日本" "語" with a list node, which matches a prefix of its
// input and fails at the first character that is not "語" after it.
func unitsGettersRule() *Rule {
	main := &Rule{Id: 0, Name: "main", Memo: true, DocMemo: true, Seen: -1}
	main.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		start := p.Pos
		a, ok := p.MatchLiteral([]rune("日本"), "日本", IdAny, true)
		if !ok {
			return nil, false
		}
		b, ok := p.MatchLiteral([]rune("語"), "語", IdAny, true)
		if !ok {
			return nil, false
		}
		return p.buildNode(Data{Kind: valueimpl.ListKind, Start: p.At(start), End: p.At(p.Pos)}.WithElems([]*valueimpl.Node{a, b})), true
	}
	// The grammar holds the descriptors the literals name, as testDocumentState sets them.
	g := NewGrammar(defaultMaxDepth)
	g.Descs = []string{"any", "begin input", "end input", "begin line", "end line"}
	main.g = g
	return main
}

// TestPublishedGettersInUnits checks every getter of a published result and of its syntax error against
// the position unit of the parse, on a non-ASCII input. The expectations count the characters of the
// text with utf8.RuneCountInString, not the library's own offsets: under CodePoints a position is the
// number of characters before it, and under Bytes it is the number of bytes. The library stores its
// node offsets in the unit of the parse, so the published getters read them as they are.
func TestPublishedGettersInUnits(t *testing.T) {
	t.Parallel()
	const input = "日本x"
	for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
		o := parseOptions{unit: unit, maxDepth: defaultMaxDepth}
		_, err := runParseResolved(unitsGettersRule(), input, o)
		var se *sxirvalue.SyntaxError
		if err == nil {
			t.Fatalf("unit %d: the parse of %q succeeded", unit, input)
		}
		if !errors.As(err, &se) {
			t.Fatalf("unit %d: error %v is not a syntax error", unit, err)
		}
		// The error is at the first "x", after the two literals.
		want := offsetIn(unit, input, "日本")
		if se.Pos != want || se.Line != 1 || se.Col != want+1 {
			t.Fatalf("unit %d: syntax error at %d (line %d, col %d), want %d (line 1, col %d)", unit, se.Pos, se.Line, se.Col, want, want+1)
		}
	}
	// A successful parse publishes its node's span in the unit of the parse.
	for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
		const ok = "日本語"
		o := parseOptions{unit: unit, maxDepth: defaultMaxDepth}
		n, err := runParseResolved(unitsGettersRule(), ok, o)
		if err != nil {
			t.Fatalf("unit %d: %v", unit, err)
		}
		node := sxirvalue.NodeOf(n, nil)
		if got, want := node.Start(), 0; got != want {
			t.Fatalf("unit %d: Start %d, want %d", unit, got, want)
		}
		if got, want := node.End(), offsetIn(unit, ok, ok); got != want {
			t.Fatalf("unit %d: End %d, want %d", unit, got, want)
		}
	}
}

// offsetIn is the position in unit of the end of the prefix s of text: the number of characters of
// s under CodePoints, and its number of bytes under Bytes.
func offsetIn(unit sxirinput.PositionUnit, text, s string) int {
	if unit == sxirinput.Bytes {
		return len(s)
	}
	return utf8.RuneCountInString(s)
}
