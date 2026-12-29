package libgo

import "unsafe"

// The conversion of the result of a typed parse. During the parse, a struct whose fields can hold a list is a
// box (TBox): the struct of the types package with the fields that need no conversion, and beside it the values
// of the parse of the others, whose lists the values of a run site share (spec/runtime/parsing.md#run-sites).
// The conversion starts at the result, makes the public form of each box that it reaches once, and leaves the
// others alone. Its walk keeps what is left to do in a TConversion rather than on the Go stack, so its depth
// does not follow the nesting of the input. The result holds no box, so it keeps none of the lists of the parse.

// TBox is a struct value of a typed parse whose fields can hold a list.
//
// TBox is for generated parsers; not a stable API.
type TBox interface {
	TVal
	TFiller
	// TPublic returns the struct of the types package that the result holds for the box, and leaves its fields
	// to the conversion a (the generated code's *tslabs) the first time.
	TPublic(a any) any
}

// TFiller is a value whose public form the conversion made and has yet to fill.
//
// TFiller is for generated parsers; not a stable API.
type TFiller interface {
	// TFill fills the public form with the conversion a.
	TFill(a any)
}

// TConversion is what the conversion of a result has left to do. The generated storage of the typed values of a
// parse embeds it.
//
// TConversion is for generated parsers; not a stable API.
type TConversion struct {
	fillers []TFiller
	elems   []telemsFill
	// fillerPeak and elemPeak are the most entries that fillers and elems have held at once, by which the
	// memory count holds them (MemoryBytes).
	fillerPeak, elemPeak int
}

// telemsFill is the elements to of the public form of a tuple or list with the elements from, which hooks convert.
type telemsFill struct {
	hooks *TPubHooks
	to    []any
	from  []any
}

// tconverting is implemented by the storage that embeds a TConversion.
type tconverting interface{ tconversion() *TConversion }

func (c *TConversion) tconversion() *TConversion { return c }

// Later leaves f to the conversion.
func (c *TConversion) Later(f TFiller) { c.fillers = append(c.fillers, f) }

// Finish fills what the conversion has left to do, and what that leaves in turn, with the storage a that
// embeds c.
func (c *TConversion) Finish(a any) {
	for {
		if i := len(c.fillers) - 1; i >= 0 {
			f := c.fillers[i]
			c.fillers[i] = nil
			c.fillers = cutStack(&c.fillerPeak, c.fillers, i)
			f.TFill(a)
			continue
		}
		i := len(c.elems) - 1
		if i < 0 {
			return
		}
		f := c.elems[i]
		c.elems[i] = telemsFill{}
		c.elems = cutStack(&c.elemPeak, c.elems, i)
		for k, v := range f.from {
			f.to[k] = TPubIn(f.hooks, a, v)
		}
	}
}

// MemoryBytes returns the bytes of the lists of what is left to do, at the most entries that each has held at
// once.
func (c *TConversion) MemoryBytes() uint64 {
	return notePeak(&c.fillerPeak, c.fillers)*uint64(unsafe.Sizeof(TFiller(nil))) + notePeak(&c.elemPeak, c.elems)*uint64(unsafe.Sizeof(telemsFill{}))
}

// NewListValue returns the list value of elems, which it takes over, for a field of a struct that no action
// reads: it has no range.
func (p *TParser) NewListValue(elems []any) any { return p.newNodeAt(TypeListValue, 0, 0, elems) }
