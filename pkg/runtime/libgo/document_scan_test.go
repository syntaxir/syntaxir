package libgo

import (
	"strings"
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// scanDocumentRules returns a main rule that walks the same scan site from the same start four
// times, and the rule of the fourth walk. A walk matches the a characters, each iteration also
// reading the two characters after the one it matches, so that the walk examines two positions past
// the character where it ends. The site turns hot at the second walk, the third records its
// crossings, and the fourth takes the record of its first crossing (ScanReach) while its rule's memo
// entry is recorded; hit tells it did.
func scanDocumentRules(hit *bool) (main, last *Rule) {
	const site = 1
	walk := func(p *Parser) (*valueimpl.Node, bool) {
		start, count, due := p.Pos, 0, p.Pos+ScanHotSpan
		for {
			ch, size, ok := p.Peek()
			if !ok || ch != 'a' {
				p.Expect(p.Pos, 0)
				break
			}
			at := p.Pos
			p.Pos += size
			p.Peek() // the two characters after the matched one
			p.Pos++
			p.Peek()
			p.Pos = at + size
			count++
			if p.Pos >= due {
				count, due = p.ScanReach(site, start, count)
			}
		}
		if count >= ScanHotSpan {
			p.ScanEnd(site, start, count)
		}
		return p.buildNode(valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), 0)), true
	}
	plain := &Rule{Id: 1, Name: "plain", Seen: -1}
	plain.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) { return walk(p) }
	last = &Rule{Id: 2, Name: "last", Memo: true, DocMemo: true, Seen: -1}
	last.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		v, ok := walk(p)
		*hit = p.scan.hit
		return v, ok
	}
	main = &Rule{Id: 0, Name: "main", Memo: true, DocMemo: true, Seen: -1}
	main.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		for range 3 {
			p.Pos = 0
			if _, ok := p.Call(plain, 0); !ok {
				return nil, false
			}
		}
		p.Pos = 0
		v, ok := p.Call(last, 0)
		if !ok {
			return nil, false
		}
		for {
			_, size, ok := p.Peek()
			if !ok {
				break
			}
			p.Pos += size
		}
		return v, true
	}
	return main, last
}

// TestPrivateDocumentScanRecordHitExaminedEnd checks that a walk of a scan site that takes the
// stride record of an earlier walk within a Document parse examines what the rest of that walk
// examined: its rule's entry records the end that a fresh walk records, and an edit of the last
// position before that end drops the entry, so that the parse after it equals a parse of a new
// Document.
func TestPrivateDocumentScanRecordHitExaminedEnd(t *testing.T) {
	for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
		const run = 2*scanStride + ScanHotSpan/2 // one crossing after the hot span
		text := strings.Repeat("a", run) + "bcd"
		var hit bool
		main, last := scanDocumentRules(&hit)
		d := testDocumentState(main, text, unit)
		o := parseOptions{unit: unit, maxDepth: defaultMaxDepth}
		if _, err := d.parse(o); err != nil {
			t.Fatalf("unit %d: %v", unit, err)
		}
		if !hit {
			t.Fatalf("unit %d: the last walk did not take a record", unit)
		}
		// The last matched character, at run-1, reads the two characters after it.
		want := run + 2
		e := d.memo.get(last.Id, 0, 0, nil)
		if e == nil || int(e.examined) != want {
			t.Fatalf("unit %d: entry = %+v, want examined %d", unit, e, want)
		}
		// An edit of the position before the recorded end must drop the entry.
		if err := d.edit(run+1, run+2, "x"); err != nil {
			t.Fatal(err)
		}
		if e := liveEntry(d, last.Id, 0); e != nil {
			t.Fatalf("unit %d: entry survived an edit inside its examined range", unit)
		}
		got, gotErr := d.parse(o)
		var h2 bool
		fresh, _ := scanDocumentRules(&h2)
		wantNode, wantErr := testDocumentState(fresh, d.currentText(), unit).parse(o)
		if (gotErr == nil) != (wantErr == nil) || documentNodeString(got) != documentNodeString(wantNode) {
			t.Fatalf("unit %d: edited parse = %s, %v; fresh = %s, %v", unit, documentNodeString(got), gotErr, documentNodeString(wantNode), wantErr)
		}
	}
}
