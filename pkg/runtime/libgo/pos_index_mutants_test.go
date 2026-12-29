package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// posMutants change the position index of the Go library (pos_index.go), the chunk index of a
// Document's text (document_text.go) and the decoded offset of a text (budget.go) in one way each.
var posMutants = []struct {
	name, file, head, fn, old, new string
}{
	{"a valid-block mask for a block with an ill-formed character", "pos_index.go", "func ", "startMask", "valid = false", "valid = true"},
	{"the carry is dropped across a block's end", "pos_index.go", "func ", "startMask", "next = i", "next = end"},
	{"a character cut by a block's end is measured without the bytes after it", "pos_index.go", "func ", "startMask", "runeSize(s, i)", "runeSize(s[:end], i)"},
	{"the bytes after a lead start characters", "pos_index.go", "func ", "startMask", "lowBits(size-1)", "lowBits(size-2)"},
	{"a word's first byte that is not ASCII is taken for its first byte", "pos_index.go", "func ", "startMask", "i += bits.TrailingZeros64(w) >> 3", "i += 0"},
	{"the carried bytes start characters", "pos_index.go", "func ", "startMask", "&^lowBits(i-start)", ""},
	{"an encoded surrogate is a character", "pos_index.go", "func ", "runeSize", " && c != 0xED", ""},
	{"an overlong form is a character", "pos_index.go", "func ", "runeSize", "0xC2 <= c", "0xC0 <= c"},
	{"the third byte of a sequence is not read", "pos_index.go", "func ", "runeSize", " && s[i+2]&0xC0 == 0x80", ""},
	{"a conversion keeps the invalid flag in the count", "pos_index.go", "func (x *posIndex) ", "at", "int(x.counts[b]&posCountMask)", "int(x.counts[b])"},
	{"a conversion builds a block past the one it needs", "pos_index.go", "func (x *posIndex) ", "position", "x.count(b)", "x.count(b + 1)"},
	{"an observer's conversion raises the counted bound", "pos_index.go", "func (x *posIndex) ", "observedPosition", "x.build(b)", "x.count(b)"},
	{"a conversion of the parse does not raise the counted bound", "pos_index.go", "func (x *posIndex) ", "position", "x.count(b)", "x.build(b)"},
	{"a validity test builds without counting", "pos_index.go", "func (x *posIndex) ", "valid", "x.ensure(end - 1)", "x.build((end - 1) >> posBlockBits)"},
	{"the inverse builds without counting", "pos_index.go", "func (x *posIndex) ", "offset", "x.find(pos)\n\tx.ensure(off)", "x.find(pos)"},
	{"the position of the start of the input counts a block", "pos_index.go", "func (x *posIndex) ", "position", "off == 0", "off < 0"},
	{"the offset of the start of the input counts a block", "pos_index.go", "func (x *posIndex) ", "offset", "pos == 0 || ", ""},
	{"the ASCII prefix extends over blocks that only an observer built", "pos_index.go", "func (x *posIndex) ", "count", "x.ascii>>posBlockBits < x.counted", "x.ascii>>posBlockBits < len(x.counts)"},
	{"the ASCII prefix takes an invalid block", "pos_index.go", "func (x *posIndex) ", "count", "x.counts[k]&posInvalid != 0 || ", ""},
	{"the ASCII prefix takes a block whose last byte leads a carried character", "pos_index.go", "func (x *posIndex) ", "count", " || x.src[end-1] >= utf8.RuneSelf", ""},
	{"a trace converts as the parse does", "lib.go", "func (p *Parser) ", "observedPosition", "return p.idx.observedPosition(off)", "return p.idx.position(off)"},
	{"the run takes the offset after its last", "lib.go", "func (p *Parser) ", "moveRun", "p.runLen = uint(last - p.runOff)", "p.runLen = uint(last + 1 - p.runOff)"},
	{"the run joins a segment after a character of several bytes", "lib.go", "func (p *Parser) ", "moveRun", "shift != p.runShift {", "shift < 0 {"},
	{"an observer's conversion moves the run", "lib.go", "func (p *Parser) ", "observedPosition", "return p.idx.observedPosition(off)", "n := p.idx.observedPosition(off)\n\tif first, last, ok := p.idx.segment(off); ok {\n\t\tp.moveRun(off, n, first, last)\n\t}\n\treturn n"},
	{"a segment starts one offset early", "pos_index.go", "func ", "maskSegment", "return off + 1 - bits", "return off - bits"},
	{"a select skips a half word that ends with its character", "pos_index.go", "func ", "selectBit", "k >= n", "k > n"},
	{"the ASCII prefix takes the end of the input before its block is counted", "pos_index.go", "func (x *posIndex) ", "count", "end == n && n>>posBlockBits < x.counted", "end == n"},
	{"a stream builds a block before its bytes are loaded", "stream_index.go", "func (s *streamInput) ", "extend", "n := len(w) >> posBlockBits", "n := (len(w) + posBlock - 1) >> posBlockBits\n\t\tw = append(w[:len(w):len(w)], make([]byte, posBlock)...)[:max(len(w), n<<posBlockBits)]"},
	{"a stream builds a block before its last character is decided", "stream_index.go", "func (s *streamInput) ", "extend", "n--", "_ = n"},
	{"a stream keeps the blocks below its base", "stream.go", "func (p *Parser) ", "streamDiscard", "s.index.drop(keep)", "keep = min(keep, s.index.from)"},
	{"a stream counts the blocks below its last commit point", "stream_index.go", "func (s *streamInput) ", "indexBytes", "max(s.index.first, max(s.textFloor-1, 0)>>posBlockBits)", "s.index.first"},
	{"a stream counts only the blocks that are decided", "stream_index.go", "func (p *Parser) ", "streamConvert", "off>>posBlockBits+1", "min(off>>posBlockBits+1, x.from>>posBlockBits+len(x.counts))"},
	{"an observer's conversion of a stream counts", "stream_index.go", "func (p *Parser) ", "streamConvert", "if !observer {", "{"},
	{"a stream converts an offset before its repetition through the window", "stream_index.go", "func (p *Parser) ", "streamConvert", "off <= len(s.prefix.src)", "false"},
	{"the run of a stream reaches below its commit point", "lib.go", "func (p *Parser) ", "cutRun", "p.runOff, p.runLen = floor, uint(end-floor)", "_ = end"},
	{"the lines of a stream that discarded input come from the table of its whole input", "stream.go", "func (p *Parser) ", "streamLineCol", "s.eof && s.lineRef == 0", "s.eof && s.base == 0"},
	{"the line feeds between a stream's window start and its commit point count twice", "stream.go", "func (p *Parser) ", "streamLineCol", "max(s.nlScanned, s.lineRef)", "max(s.nlScanned, s.base)"},
	{"a commit that the copy of the input before the repetition converts leaves the index behind", "stream.go", "func (p *Parser) ", "streamDiscard", "s.extend(floor)", ""},
	{"the run of a stream takes a block that only an observer built", "stream_index.go", "func (s *streamInput) ", "segment", " || off>>posBlockBits >= x.needed", ""},
	{"the run never moves", "lib.go", "func (p *Parser) ", "moveRun", "if last <= end {", "if last >= 0 || end >= 0 {"},
	{"a conversion behind the run of a string moves it", "lib.go", "func (p *Parser) ", "positionSlow", "\tif ok {\n", "\tif p.Stream == nil && p.Document == nil && off < p.runOff {\n\t\tif f, l, ok := p.idx.segment(off); ok {\n\t\t\tp.runOff, p.runLen, p.runShift = f, uint(l-f), off-n\n\t\t}\n\t}\n\tif ok {\n"},
	{"a conversion behind the run of a stream moves it", "lib.go", "func (p *Parser) ", "positionSlow", "\tif ok {\n", "\tif p.Stream != nil && off < p.runOff {\n\t\tif f, l, ok := p.Stream.segment(off); ok {\n\t\t\tp.runOff, p.runLen, p.runShift = f, uint(l-f), off-n\n\t\t}\n\t}\n\tif ok {\n"},
	{"the lead bytes of a word are gathered in reverse", "pos_index.go", "func ", "leadMask", "0x0102040810204080", "0x8040201008040201"},
	{"a decoded offset counts from the block's start", "budget.go", "func (p *Parser) ", "decodedOffset", "p.idx.firstStart(off)", "off >> posBlockBits << posBlockBits"},
	{"a chunk's block counts from the text's start", "document_text.go", "func (c *docChunk) ", "indexChunk", "chars := 0", "chars := c.start"},
	{"a chunk position ignores its mask", "document_text.go", "func (c *docChunk) ", "position", "&(1<<uint(rel&(posBlock-1))-1)", "&(1<<uint(rel&(posBlock-1)))"},
	{"a chunk's odd blocks take the count of the even ones", "document_text.go", "func (c *docChunk) ", "blockCount", "(32 * uint(b&1))", "0"},
	{"an edit keeps the block count of the chunks it rewrites", "document_text.go", "func (d *documentState) ", "editText", "d.indexWords -= chunkIndexWords(cs[lo:hi])", ""},
}

// posIndexTests selects the tests that hold the position index: the index tests, the Document text tests
// and the decoded text tests.
const posIndexTests = "^(TestPosIndex|TestPosIndexBorders|TestRuneSize|TestLeadMask|TestPosIndexCounted|TestDecodedTextAfterCarry|TestObservedPositionCountsNothing|TestTextInPlace|TestPositionIndexOnDemand|TestPositionOrders|TestPositionRunStaysAhead|TestStreamPositionRunStaysAhead|TestStreamIndex|TestStreamIndexObserved|TestStreamCommitAtRepetition|TestStreamLineColMatchesScan|TestStreamLineColAfterDiscard|TestStreamPositionMatchesScan|TestStreamIndexPrefix|TestStreamIndexMemory|TestStreamPositionBelowCommitFails|TestDocumentEditSplicesText|TestDocumentEditTextEdges)$"

// TestPosIndexMutants is the proof that the index tests (pos_index_test.go), the Document text tests
// and the decoded text tests hold the position index: with the source of each mutant, one fails, and
// with the source as it is, all pass.
func TestPosIndexMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	// A test that fails on the source as it is would fail every mutant.
	out, err := goTestLib(libOverlay(t, nil), "-count=1", "-v", "-vet=off", "-run", posIndexTests).CombinedOutput()
	if err != nil {
		t.Fatalf("the index tests fail without a mutant: %v\n%s", err, out)
	}
	for _, name := range strings.Split(strings.Trim(posIndexTests, "^()$"), "|") {
		if !strings.Contains(string(out), "--- PASS: "+name+" ") {
			t.Fatalf("go test did not run %s:\n%s", name, out)
		}
	}
	for _, m := range posMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			overlay := mutatedLib(t, m.file, m.head, m.fn, m.old, m.new)
			// -vet=off: the verdict reads what the tests report, and vet would only analyze the mutated code again.
			out, err := goTestLib(overlay, "-count=1", "-vet=off", "-run", posIndexTests).CombinedOutput()
			if err == nil {
				t.Fatalf("the index tests pass with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: Test") {
				t.Fatalf("the mutant %q fails no test:\n%s", m.name, out)
			}
		})
	}
}
