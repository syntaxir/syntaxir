//go:build sxir_feature_witness

package libgo

import "fmt"

// loopChecks turns on the check of a growth loop's entry in the test build sxir_feature_witness, which the
// tests of generated parsers set themselves.
const loopChecks = true

// checkLoopEntry checks the assumption that the growth-loop function of the leader name, of the cycle, relies on
// (LeftReach, design record 103): no growth of r's cycle is open at the position other than those
// that the loop's left reads can reach, so the growths of the cycle at the position are none of the
// growths the loop's current result answers. A loop entered with such a growth open would read a
// current result that the growth does not.
func (p *Parser) checkLoopEntry(cycle int32, name string) {
	if g := p.gammaAt(p.Pos, cycle); g != len(p.gamma) {
		panic(fmt.Sprintf("growth loop of rule %s entered at %d with %d growths of its cycle open", name, p.Pos, len(p.gamma)-g))
	}
}
