package state

// The passes of a parse with recovery enabled (spec/runtime/parsing.md#recovery-passes): the
// strict pass, the parse with recovery off, and, when it fails with a syntax error, the recovery
// pass, the parse with recovery on, from fresh state over the same input and under the same budget
// control. The engine's driver runs them; these are the pieces of the run-time state that it moves
// from one pass to the other.

// RecoveryEnabled reports whether a parse of prog from the start rule start with the options o has
// recovery enabled, which is when its strict pass can differ from its recovery pass: its options do
// not turn recovery off, and the start rule reaches a #recover whose expression can fail
// (program.Rule.Recovers) or, with a positive MissingTokens limit, a #missing (program.Rule.Missing).
// A program loaded from a compiled grammar lists no rules; there it holds for the whole module,
// with a #recover that can recover (program.Program.HasRecover) or a #missing anywhere. A parse with
// recovery enabled runs a strict pass first and the recovery pass only after a failed strict pass.
// Any other parse is its own pass.
func RecoveryEnabled(o ParseOptions, prog *SharedProgram, start string) bool {
	if o.NoRecovery {
		return false
	}
	if r := prog.ByName[start]; r != nil {
		return r.Recovers || o.MissingTokens > 0 && r.Missing
	}
	return prog.HasRecover || o.MissingTokens > 0 && prog.HasMissing
}

// MoveInput moves the input of p, a parser whose strict pass has ended, to q, the parser of the
// recovery pass, which reads it from its start: the input that p has decoded or read stays decoded
// and read, so a reader is not read again. The buffers of the input then belong to q, whose scratch
// keeps them for later parses when it is released (ReleaseScratch), and p keeps no input.
func (p *Parser) MoveInput(q *Parser) {
	q.Input = p.Input
	if sc := p.Scratch; sc != nil {
		sc.runes, sc.offs, sc.bytes = nil, nil, nil
	}
	p.Input = Input{}
}

// ReleasePass returns the memory that the counters of c hold for a pass that has ended, before the
// next pass starts on a parser that AttachMemory attaches: the values, errors and memo records that
// the pass built are no longer reachable. What a Document retains (SetRetained) stays counted. It
// changes no compute count: the units of the passes add up. It is safe on a nil receiver.
func (c *BudgetControl) ReleasePass() {
	if c == nil {
		return
	}
	c.memoryCounts = memoryCounts{retained: c.retained}
	c.memP = nil
}
