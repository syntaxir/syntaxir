//go:build !sxir_feature_witness

package libgo

// loopChecks turns off the check of a growth loop's entry, which then compiles away.
const loopChecks = false

// checkLoopEntry is not called in a build without the check.
func (p *Parser) checkLoopEntry(cycle int32, name string) {}
