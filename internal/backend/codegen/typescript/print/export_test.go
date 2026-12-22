package print

// BreakCallsResumable makes the printer call every rule in place, as a printer that never chose the resumable form would,
// until the returned function runs.
func BreakCallsResumable() (restore func()) {
	old := mutateCallsResumable
	mutateCallsResumable = func(bool) bool { return false }
	return func() { mutateCallsResumable = old }
}

// ProtocolBytes returns what the call protocol of the parser's library holds for a call (tsProtocolBytes).
func (g *Generator) ProtocolBytes() (uint64, error) { return tsProtocolBytes(g.tables.Library) }
