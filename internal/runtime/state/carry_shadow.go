//go:build !sxir_reference_no_carry

package state

// CarryShadow makes the carries of the Operators Rule a check instead of a saving: the reference
// build sxir_reference_no_carry never takes a carry nor a recorded failure, evaluates instead what
// it would take, checks that the evaluation settles the outcome that the carry holds, and gives the
// units of that evaluation back, so that the parse counts the units of the carry-on parse
// (carry_shadow_reference.go). The ordinary build takes the carry.
const CarryShadow = false

// carryShadow is the state of the checks of the reference build; it is empty here.
type carryShadow struct{}

// CarryShadowRepeated returns the units that the reference build has evaluated again in place of a
// carry, over all its parses; it is zero here.
func CarryShadowRepeated() uint64 { return 0 }

func (p *Parser) shadowCheck()                               {}
func (p *Parser) shadowTake()                                {}
func (p *Parser) shadowKeep(Mark, OperatorsRuleAttempt) bool { return false }
func (p *Parser) shadowFailed()                              {}
func (p *Parser) shadowRecord()                              {}
