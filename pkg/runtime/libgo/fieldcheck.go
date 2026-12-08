package libgo

// FieldType is a type that a cast checks a dynamically typed value
// against. Generated code declares one for each cast.
//
// FieldType is for generated parsers; not a stable API.
type FieldType struct {
	Kind byte // i int, s string, b bool, z nil, n node[_], S node[string], v node[elem], E error, N struct or named node type, l list, t tuple (alts), o optional, u union, _ top
	Name string
	Elem *FieldType
	Alts []*FieldType
	Text string
}

// ActionCastFailed returns the failure of a cast of v to t, a type that v does not fit. The failure names
// the input position where the action started and, when line is positive, the grammar position of the
// cast.
//
// ActionCastFailed is for generated parsers; not a stable API.
func (c *ActCtx) ActionCastFailed(v any, t *FieldType, line, col int) any {
	start, _ := c.rng()
	return c.P.castFailure(typeName(v), t.Text, start, line, col)
}

// ActionCastFailed is ActCtx.ActionCastFailed for the values of the typed library.
//
// ActionCastFailed is for generated parsers; not a stable API.
func (c *TActCtx) ActionCastFailed(v any, t *FieldType, line, col int) any {
	start, _ := c.Range()
	return c.P.Parser.castFailure(ttypeName(v), t.Text, start, line, col)
}

// castFailure returns the evaluation error of a failed cast of a value of type from to type to, at
// input position pos (in the position unit, as a context's range is) and, when gline is positive, at
// grammar position gline:gcol.
func (p *Parser) castFailure(from, to string, pos, gline, gcol int) evalError {
	e := p.MakeError(p.offsetOf(pos), nil)
	if gline > 0 {
		return p.evalErrorValue("cannot cast %s to %s at input position %d (line %d, column %d); cast at grammar position %d:%d", from, to, pos, e.Line, e.Col, gline, gcol)
	}
	return p.evalErrorValue("cannot cast %s to %s at input position %d (line %d, column %d)", from, to, pos, e.Line, e.Col)
}
