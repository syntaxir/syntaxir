package state

import (
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// Controlled construction selects pieces after the charged decoding pass,
// avoiding an uninterruptible rune-count scan merely to choose storage.
func NewControlledDocumentInput(text string, unit input.PositionUnit, c *BudgetControl) Input {
	if !BudgetControlsEnabled || c == nil {
		if UseDocumentPieces(text, unit) {
			return Input{Unit: unit, Eof: true, BaseLine: 1, BaseCol: 1, Pieces: NewDocumentPieces(text, unit)}
		}
		return newTextInputIn(text, unit, true, nil)
	}
	if DocumentPieceInput && unit == input.Bytes && len(text) >= DocumentPieceMinSize {
		// Immutable byte pieces retain the supplied string without copying it.
		return Input{Unit: unit, Eof: true, BaseLine: 1, BaseCol: 1, Pieces: NewDocumentPieces(text, unit)}
	}
	in := NewControlledTextInput(text, unit, true, nil, c)
	if !DocumentPieceInput || !UseDocumentPieces(text, unit) {
		return in
	}
	in.Pieces = NewDocumentPieces(text, unit)
	in.Bs, in.Src, in.SrcOK, in.chars = nil, "", false, nil
	return in
}

// Text across immutable pieces copies or flattens as documentPieces.Text does. Building the text is
// no event (spec/runtime/parsing.md#compute-units), so each bounded step is Document work
// (ChargeDoc): it counts against no limit and keeps the polls for cancellation and memory; an
// interrupted step publishes nothing.
func (in *Input) controlledPieceText(start, end int) string {
	d := in.Pieces
	if start == end {
		return ""
	}
	if !d.FullOK {
		i, off := d.find(start)
		if piece := d.Parts[i]; end <= piece.start+piece.length() {
			return piece.Text[off : off+end-start]
		}
		return d.crossingText(i, start, end, in.Control.ChargeDoc)
	}
	return d.fullText(start, end, in.Control.ChargeDoc)
}
