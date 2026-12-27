package libgo

import (
	"fmt"
	"strings"
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// classRunWalk is what a scan loop leaves: the position, the units, the count, and the counts of units
// and of characters at which it checked the counter and looked for the record of its walk.
type classRunWalk struct {
	pos, count int
	units      uint64
	checks     []uint64
	reaches    []int
}

// classRunLoop runs the scan loop that a generated parser prints for the class c at a scan site, from
// the start of the input. run, if not nil, is the stretch before the body of an iteration. A check of
// the counter raises its limit by step, as PollUnits sets the next observation.
func classRunLoop(p *Parser, c *Class, site bool, step uint64, run func(p *Parser, count int) int) classRunWalk {
	var w classRunWalk
	for {
		if run != nil && p.ClassAhead(c) {
			if n := run(p, w.count); n > 0 {
				w.count += n
				if site && w.count == scanHotSpan {
					w.reaches = append(w.reaches, p.Pos)
				}
			}
		}
		if p.Units > p.UnitsCheck {
			w.checks = append(w.checks, p.Units)
			p.UnitsCheck = p.Units + step
		}
		ch, size, ok := p.PeekOrdinary()
		if !ok || !c.Has(ch) {
			break
		}
		p.Pos += size
		p.Units += uint64(1 + (size-1)&p.WideMask)
		w.count++
		if site && w.count == scanHotSpan {
			w.reaches = append(w.reaches, p.Pos)
		}
	}
	w.pos, w.units = p.Pos, p.Units
	return w
}

// classRunMismatches returns the walks on which a loop with the stretch run differs from the loop
// without it, over runs of each length around the hot span, ended by a stop character, a non-ASCII
// character or the end of the input, in both units, from each state of the counter around a check.
func classRunMismatches(run func(p *Parser, c *Class, site bool, count int) int) (diffs []string, walks int) {
	// [^,"\r\n], whose non-ASCII characters are members, and [0-9A-Za-z], whose are not.
	classes := []Class{
		{ASCII: [2]uint64{^uint64(1<<',' | 1<<'"' | 1<<'\r' | 1<<'\n'), ^uint64(0)}, Neg: true},
		{ASCII: [2]uint64{0x3ff << '0', 0x3ffffff<<('A'-64) | 0x3ffffff<<('a'-64)}},
	}
	ends := []string{"", ",", "\x00,", "é", "éabc,", "\u65e5\u672c" + strings.Repeat("z", 20) + "\"", "\xffa,"}
	for ci := range classes {
		c := &classes[ci]
		for n := 0; n <= 2*scanHotSpan+2; n++ {
			for _, end := range ends {
				in := strings.Repeat("a0Z", n)[:n] + end
				for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
					for _, site := range []bool{false, true} {
						for check := uint64(0); check <= uint64(n)+2; check++ {
							for _, step := range []uint64{0, 1, 7, 1000} {
								start := func() *Parser {
									p := &Parser{}
									p.setSource(in, unit)
									// The counter starts at 1, past the limit where check is 0.
									p.Units, p.UnitsCheck = 1, check
									return p
								}
								want := classRunLoop(start(), c, site, step, nil)
								got := classRunLoop(start(), c, site, step, func(p *Parser, count int) int { return run(p, c, site, count) })
								walks++
								if fmt.Sprint(got) != fmt.Sprint(want) {
									diffs = append(diffs, fmt.Sprintf("class %d, input %q, unit %v, site %v, check %d, step %d: %+v, want %+v", ci, in, unit, site, check, step, got, want))
								}
							}
						}
					}
				}
			}
		}
	}
	return diffs, walks
}

// TestClassRunIsTheScanLoop checks that a scan loop with its stretch (ClassRun, SiteRun) ends where the
// loop without it ends, with the same count and units, checks the counter at the same units and looks
// for the record of its walk at the same position.
func TestClassRunIsTheScanLoop(t *testing.T) {
	diffs, walks := classRunMismatches(func(p *Parser, c *Class, site bool, count int) int {
		if site {
			return p.SiteRun(c, count)
		}
		return p.ClassRun(c)
	})
	if len(diffs) > 0 {
		t.Fatalf("%d of %d walks differ, first: %s", len(diffs), walks, diffs[0])
	}
	t.Logf("%d walks", walks)
}

// TestClassRunMutants is the negative control of TestClassRunIsTheScanLoop: a run that passes the check
// of the counter, one that passes the hot span, one that counts no units and one that takes the
// character that ends it must each differ from the loop.
func TestClassRunMutants(t *testing.T) {
	for _, m := range []struct {
		name string
		run  func(p *Parser, c *Class, site bool, count int) int
	}{
		{"passes the check", func(p *Parser, c *Class, site bool, count int) int {
			check := p.UnitsCheck
			p.UnitsCheck = 1 << 62
			defer func() { p.UnitsCheck = check }()
			if site {
				return p.SiteRun(c, count)
			}
			return p.ClassRun(c)
		}},
		{"passes the hot span", func(p *Parser, c *Class, _ bool, _ int) int { return p.ClassRun(c) }},
		{"counts no units", func(p *Parser, c *Class, site bool, count int) int {
			units := p.Units
			defer func() { p.Units = units }()
			if site {
				return p.SiteRun(c, count)
			}
			return p.ClassRun(c)
		}},
		{"takes the character that ends it", func(p *Parser, c *Class, site bool, count int) int {
			n := p.ClassRun(c)
			if p.Pos < len(p.Src) {
				p.Pos++
				p.Units++
				n++
			}
			return n
		}},
	} {
		if diffs, _ := classRunMismatches(m.run); len(diffs) == 0 {
			t.Errorf("the walks do not catch a run that %s", m.name)
		}
	}
}
