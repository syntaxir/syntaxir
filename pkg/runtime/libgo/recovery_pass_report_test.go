package libgo

import (
	"errors"
	"strings"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinstrument "syntaxir.dev/sxir/pkg/runtime/instrument"
)

// The report of a parse splits its units by pass: all are the strict pass's until the driver
// starts the recovery pass (startPass, continueUnits), and the units counted after it are the recovery
// pass's.
func TestReportUnitsByPass(t *testing.T) {
	var r sxirruntime.ComputeReport
	p := &Parser{}
	p.units.out = &r
	p.Units = 10
	p.reportUnits()
	if r != (sxirruntime.ComputeReport{Units: 10, StrictUnits: 10}) {
		t.Errorf("the strict pass alone: %+v", r)
	}
	q := recoveryParser(p)
	q.Units = 25
	q.reportUnits()
	if r != (sxirruntime.ComputeReport{Units: 25, StrictUnits: 10, RecoveryUnits: 15}) {
		t.Errorf("both passes: %+v", r)
	}
}

// The limit stops of a parse name its pass, and say so in their message in the recovery pass.
func TestLimitStopPass(t *testing.T) {
	stop := func(p *Parser, f func()) *sxirruntime.LimitError {
		t.Helper()
		var le *sxirruntime.LimitError
		func() {
			defer func() {
				x, ok := recover().(fatal)
				if !ok || !errors.As(x.err, &le) {
					t.Fatalf("no limit stop: %v", x)
				}
			}()
			f()
		}()
		return le
	}
	for _, pass := range []sxirinstrument.Pass{sxirinstrument.PassStrict, sxirinstrument.PassRecovery} {
		p := &Parser{}
		if pass == sxirinstrument.PassRecovery {
			p = recoveryParser(p)
		}
		p.units.limit, p.Units = 5, 6
		compute := stop(p, p.unitsExceeded)
		p.MaxDepth = 3
		depth := stop(p, p.TooDeep)
		for _, le := range []*sxirruntime.LimitError{compute, depth} {
			if le.Pass != pass || strings.HasSuffix(le.Error(), ", in the recovery pass") != (pass == sxirinstrument.PassRecovery) {
				t.Errorf("%v: %v names %v", pass, le, le.Pass)
			}
		}
	}
}

// recoveryParser returns the parser of the recovery pass that follows the strict pass on p.
func recoveryParser(p *Parser) *Parser {
	q := &Parser{}
	q.startPass(parseOptions{}, passRecovery)
	q.continueUnits(p.endPassUnits())
	return q
}
