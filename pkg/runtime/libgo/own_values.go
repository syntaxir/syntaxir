package libgo

// A parse from scratch takes the values that it builds from chunks, and its texts are parts of the text
// that it parses: they live and die together, as its result or as what a Document keeps of it. A parse of
// a Document that starts with results of earlier parses builds values of different lifetimes: those of the
// place that an edit changed stay until that place is edited again, while the root and the lists above the
// place are replaced after the next edit. In one chunk, the first would keep the second, and the root all
// that edits replaced since. Such a parse therefore gives each value, list, field list, side record and set
// of expectations storage of its own, and each text a copy that holds little more than the text, so that
// a value that a Document keeps does not keep those that edits replaced. The lists of a run site that end
// at the same element still share storage (docs/design/implementation/memo-entry-retirement.md).

// ownValues is the state of a parse whose values each have storage of their own (Parser.own).
type ownValues struct {
	// blocks holds the blocks that the parse copied for its long texts (ownText).
	blocks map[textBlock]string
}

// textBlock is a range of the text of a Document, in bytes: that from index*size on, of 2*size bytes or up
// to the end of the text.
type textBlock struct{ size, index int }

// ownTextMax is the length in bytes up to which a text is copied on its own. A longer one is a part of a
// block, so that the texts of nested values that one parse builds, each of which holds those inside it,
// share their bytes. The
// sizes of the blocks are ownTextMax times the powers of ownTextStep.
const (
	ownTextMax  = 64
	ownTextStep = 8
)

// chunkLen returns the length of the chunk that an allocator takes for a request of n elements, whose
// chunks have the length size: the larger of the two, or n in a parse whose values have storage of their
// own, so that the request uses the chunk up.
func (p *Parser) chunkLen(n, size int) int {
	if p.own != nil {
		return n
	}
	return max(n, size)
}

// ownText returns the text of the byte range [start, end) of the Document's text, of size bytes, in storage
// of the parse: a copy, or a part of a block of fewer than 16 times its length, which the parse makes once.
// Every block is at most twice as long as the distance between the starts of the blocks of its size, and
// there are fewer than 10 sizes, so the parse copies at most a constant times the text into blocks.
func (p *Parser) ownText(start, end, size int) string {
	if end-start <= ownTextMax {
		if start == end {
			return ""
		}
		return p.copyText(start, end)
	}
	b := textBlock{size: ownTextMax}
	for b.size < end-start {
		b.size *= ownTextStep
	}
	b.index = start / b.size
	from := b.index * b.size
	s, ok := p.own.blocks[b]
	if !ok {
		s = p.copyText(from, min(from+2*b.size, size))
		if p.own.blocks == nil {
			p.own.blocks = map[textBlock]string{}
		}
		p.own.blocks[b] = s
	}
	return s[start-from : end-from]
}
