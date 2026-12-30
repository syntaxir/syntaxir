package libgo

import (
	"testing"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// staleState leaves on p what a pass can leave on its parser where it ends inside an Operators Rule and
// between the walks of a run site: a settled outcome (Parser.Settled) and an open walk (runCold.open).
func staleState(p *Parser) {
	p.Settled = OperatorsRuleAttempt{Op: &OperatorsRuleOp{}, End: 1}
	p.runCold = []runCold{{top: 100, open: make([]openWalk, 64), n: 1}}
	p.runCold[0].open[0] = 100
}

// passState describes the state of p that a pass must not take from another one, "" for none.
func passState(p *Parser) string {
	switch {
	case p.Settled.Op != nil || p.Settled.End != 0:
		return "a settled outcome"
	case p.openWalkBytes() != 0:
		return "an open walk"
	}
	for _, c := range p.runCold {
		if c.end != 0 || c.top != 0 || c.hot || len(c.open) != 0 {
			return "the furthest walk of a run site"
		}
	}
	return ""
}

// TestReleasedParserKeepsNoPassState checks that a parser which goes back to its pool, from which the
// recovery pass of a parse can take it, keeps neither a settled outcome nor a walk of a run site. No mark of a
// backtracking position covers them, so nothing else would clear them.
func TestReleasedParserKeepsNoPassState(t *testing.T) {
	p := &Parser{}
	staleState(p)
	p.release()
	if s := passState(p); s != "" {
		t.Errorf("a released parser keeps %s", s)
	}
	q := &TParser{Parser: &Parser{}}
	staleState(q.Parser)
	q.TSettled = TOperatorsRuleAttempt{Op: &TOperatorsRuleOp{}, End: 1}
	q.releaseTParser()
	if s := passState(q.Parser); s != "" {
		t.Errorf("a released typed parser keeps %s", s)
	}
	if q.TSettled.Op != nil || q.TSettled.End != 0 {
		t.Error("a released typed parser keeps a settled outcome of typed values")
	}
}

// TestRecoveryPassStartsWithoutPassState checks that the recovery pass of each form of a parse
// starts without the settled outcome and the walks of run sites that its strict pass left
// (spec/runtime/parsing.md#strict-first-recovery).
func TestRecoveryPassStartsWithoutPassState(t *testing.T) {
	recovered := 0
	r := &Rule{Name: "main", Recovers: true}
	g := NewGrammar(100)
	g.SetRules([]*Rule{r}, 0)
	pass := func(p *Parser) bool {
		if p.Strict {
			staleState(p)
			return false
		}
		if s := passState(p); s != "" {
			t.Errorf("the recovery pass starts with %s", s)
		}
		recovered++
		p.Pos = p.n
		return true
	}
	r.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) { return nil, pass(p) }
	tr := NewTRules([]*Rule{r})[0]
	tr.Body = func(p *TParser, _ int) (any, bool) {
		if p.Strict {
			p.TSettled = TOperatorsRuleAttempt{Op: &TOperatorsRuleOp{}, End: 1}
		} else if p.TSettled.Op != nil {
			t.Error("the recovery pass starts with a settled outcome of typed values")
		}
		return nil, pass(p.Parser)
	}
	d, err := MakeDocument(r, "a", nil)
	if err != nil {
		t.Fatal(err)
	}
	forms := []struct {
		name  string
		parse func() error
	}{
		{"node", func() error { _, err := RunParse(r, "a", nil); return err }},
		{"typed", func() error {
			_, err := TParse(tr, "a", nil, nil, func(v any) any { return v })
			return err
		}},
		{"document", func() error { _, err := d.Parse(); return err }},
	}
	for _, f := range forms {
		for range 3 { // a later parse can take the parsers of an earlier one
			recovered = 0
			if err := f.parse(); err == nil || recovered != 1 {
				t.Errorf("%s: %d recovery passes, error %v; want one pass and the error of the strict pass", f.name, recovered, err)
			}
		}
	}
}
