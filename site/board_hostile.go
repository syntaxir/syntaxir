package main

// The view model of the hostile-inputs page (record 089, Decision 4) and of the promise section: per
// tool, the cases by growth class and by outcome; the cost to stop and the latency of a cancellation;
// time and memory against input size per case; SyntaxIR's own blow-ups; and SyntaxIR's promise with
// the measurements that check it.

import (
	"fmt"
	"html/template"
	"math"
	"strings"

	"github.com/syntaxir/bench/board"
)

type hostileView struct {
	Caps     capsView
	Tools    *toolChart
	Families []*familyView
	Columns  []*entrantView // the matrix's columns, every entrant in board order
	Stops    []*stopGroup
	Cancel   *cancelCard
	Cases    []*caseCharts
	Losses   *lossesView
}

type capsView struct{ Wall, Memory, Input string }

// toolChart is one row per entrant: a bar of its cases by growth class in time and one by outcome,
// on one axis of case counts.
type toolChart struct {
	Axis axis
	Rows []*toolRow
}

type toolRow struct {
	Entrant  *entrantView
	Growth   []*segmentView
	Outcome  []*segmentView
	Measured int // cases with runs
}

// segmentView is one class of a stacked bar.
type segmentView struct {
	Class string // CSS class: g-linear, o-runaway
	Label string
	Icon  string
	Cases int
	X, W  string // start and width, percentages of the axis
}

type familyView struct {
	ID, Name, Description, Reproduce string
	Targets                          []string
	Cases                            []*caseRow
}

type caseRow struct {
	ID, Grammar, Generator, Classification, Sizes string
	OtherTools                                    string // what the case means for the other tools, where it differs
	Outside                                       bool
	Cells                                         []*hostileCell
}

type hostileCell struct {
	Entrant *entrantView
	Marker  string
	Outcome string // CSS class suffix
	Icon    string
	Label   string
	Message string // what an unexpected end did, from the run that ended so
	Time    string
	Memory  string
}

// stopGroup is the cost to stop on one named case at one named size.
type stopGroup struct {
	Case, Input   string
	Time, Memory  axis
	Rows          []*stopRow
	CapTime, CapM string // the caps' positions on the axes
}

type stopRow struct {
	Entrant       *entrantView
	Outcome, Icon string
	Label         string
	Time, Memory  cellValue
	TimePos       string
	MemPos        string
	HasT, HasM    bool
	Message       string

	stop board.Stop
}

type cancelCard struct {
	Axis axis
	Rows []*cancelRow
}

type cancelRow struct {
	Entrant *entrantView
	Case    string
	Value   cellValue
	Has     bool
	Pos     string
}

// caseCharts are a case's time and peak memory against input size, one line per entrant with runs.
type caseCharts struct {
	ID, Title, Family string
	Time, Memory      *seriesChart
	Without           []string // entrants with a marker instead of runs, with the marker
}

// lossesView is SyntaxIR's own blow-ups: every case for every SyntaxIR entrant, default and variants.
type lossesView struct {
	Columns []*entrantView
	Rows    []*lossRow
}

type lossRow struct {
	Case, Family, Classification string
	Outside                      bool
	Cells                        []*hostileCell
}

func (v *boardView) hostile() *hostileView {
	b := v.Version.Board
	h := b.Hostile
	cells := map[[2]string]board.Cell{}
	onPage := map[string]bool{}
	for _, c := range h.Cells {
		cells[[2]string{c.Case, c.Entrant}] = c
		onPage[c.Entrant] = true
	}
	// The page's entrants are those of its cells, in the board's order: an entrant of the
	// leaderboard alone, such as a reference parser of one grammar, has no column here.
	var columns []*entrantView
	for _, e := range v.Entrants.List {
		if onPage[e.ID] {
			columns = append(columns, e)
		}
	}
	hv := &hostileView{
		Caps:    capsView{Wall: fmtDuration(float64(h.Caps.WallNs)), Memory: fmtBytes(float64(h.Caps.MemoryBytes)), Input: inputSize(h.Caps.InputBytes)},
		Columns: columns,
	}
	cases := map[string]board.Case{}
	for _, c := range h.Cases {
		cases[c.ID] = c
	}
	families := map[string]board.Family{}
	for _, f := range h.Families {
		families[f.ID] = f
	}

	hv.Tools = v.toolChart(h.Summary)

	for _, f := range h.Families {
		fv := &familyView{ID: f.ID, Name: f.Name, Description: f.Description, Reproduce: f.Reproduce, Targets: targetLabels(f.Targets)}
		for _, c := range h.Cases {
			if c.Family != f.ID {
				continue
			}
			row := &caseRow{ID: c.ID, Grammar: v.grammarName(c.Grammar), Generator: c.Generator, Classification: c.Classification, Outside: c.OutsideConditions, Sizes: sizesText(c.SizesBytes), OtherTools: c.OtherTools}
			for _, e := range columns {
				row.Cells = append(row.Cells, cellView(e, cells[[2]string{c.ID, e.ID}]))
			}
			fv.Cases = append(fv.Cases, row)
		}
		hv.Families = append(hv.Families, fv)
	}

	hv.Stops = v.stops(h)
	hv.Cancel = v.cancellation(h)

	for _, c := range h.Cases {
		hv.Cases = append(hv.Cases, v.caseCharts(c, families[c.Family], columns, cells, h.Caps))
	}

	l := &lossesView{}
	for _, e := range columns {
		if e.Attr("framework") == v.syntaxirName() {
			l.Columns = append(l.Columns, e)
		}
	}
	for _, c := range h.Cases {
		row := &lossRow{Case: c.ID, Family: families[c.Family].Name, Classification: c.Classification, Outside: c.OutsideConditions}
		for _, e := range l.Columns {
			row.Cells = append(row.Cells, cellView(e, cells[[2]string{c.ID, e.ID}]))
		}
		l.Rows = append(l.Rows, row)
	}
	hv.Losses = l
	return hv
}

// syntaxirName is the display name of SyntaxIR's framework, the one with id "syntaxir".
func (v *boardView) syntaxirName() string {
	for _, f := range v.Version.Board.Frameworks {
		if f.ID == "syntaxir" {
			return f.Name
		}
	}
	return "SyntaxIR"
}

// targetNames are the parsing methods a family aims at.
var targetNames = map[string]string{
	"peg-packrat":  "PEG and packrat",
	"ll":           "LL",
	"lr":           "LR",
	"glr":          "GLR",
	"hand-written": "hand-written",
	"syntaxir":     "SyntaxIR's own mechanisms",
}

func targetLabels(ts []string) []string {
	var out []string
	for _, t := range ts {
		if n, ok := targetNames[t]; ok {
			out = append(out, n)
		} else {
			out = append(out, t)
		}
	}
	return out
}

func sizesText(sizes []int64) string {
	if len(sizes) == 0 {
		return "–"
	}
	return inputSize(sizes[0]) + " to " + inputSize(sizes[len(sizes)-1]) + fmt.Sprintf(", %d sizes", len(sizes))
}

func cellView(e *entrantView, c board.Cell) *hostileCell {
	hc := &hostileCell{Entrant: e}
	if c.Marker != "" {
		hc.Marker = markerLabel(c.Marker)
		return hc
	}
	hc.Outcome, hc.Icon, hc.Label = string(c.Outcome), outcomeIcons[c.Outcome], outcomeLabels[c.Outcome]
	if c.Outcome == board.OutcomeUnexpectedEnd {
		for _, r := range c.Runs {
			if r.Outcome == board.OutcomeUnexpectedEnd {
				hc.Message = r.Message
			}
		}
	}
	hc.Time = growthLabel(c.TimeGrowth)
	hc.Memory = growthLabel(c.MemoryGrowth)
	return hc
}

func (v *boardView) toolChart(summary []board.ToolSummary) *toolChart {
	max := 1
	for _, s := range summary {
		for _, list := range [][]board.ClassCount{s.ByGrowth, s.ByOutcome} {
			n := 0
			for _, c := range list {
				n += c.Cases
			}
			max = int(math.Max(float64(max), float64(n)))
		}
	}
	tc := &toolChart{Axis: countAxis(max)}
	for _, s := range summary {
		row := &toolRow{Entrant: v.Entrants.get(s.Entrant)}
		x := 0
		for _, c := range s.ByGrowth {
			label := growthLabel(board.GrowthClass{Class: c.Class, Degree: c.Degree})
			row.Growth = append(row.Growth, tc.segment(growthClassName(c.Class), label, "", c.Cases, &x))
		}
		row.Measured = x
		x = 0
		for _, o := range outcomeOrder {
			for _, c := range s.ByOutcome {
				if c.Class == string(o) {
					row.Outcome = append(row.Outcome, tc.segment("o-"+c.Class, outcomeLabels[o], outcomeIcons[o], c.Cases, &x))
				}
			}
		}
		tc.Rows = append(tc.Rows, row)
	}
	return tc
}

func (tc *toolChart) segment(class, label, icon string, cases int, x *int) *segmentView {
	s := &segmentView{Class: class, Label: label, Icon: icon, Cases: cases, X: tc.Axis.pct(float64(*x)), W: pctOf(tc.Axis.frac(float64(cases)))}
	*x += cases
	return s
}

// countAxis is a linear axis of case counts from 0 with whole-number ticks.
func countAxis(max int) axis {
	a := linearAxis(float64(max), unitCases)
	if a.Max < 1 {
		a = linearAxis(1, unitCases)
	}
	var ticks []tick
	for _, t := range a.Ticks {
		if !strings.Contains(t.Label, ".") {
			ticks = append(ticks, t)
		}
	}
	a.Ticks = ticks
	return a
}

func (v *boardView) stops(h board.Hostile) []*stopGroup {
	var groups []*stopGroup
	byKey := map[string]*stopGroup{}
	spans := map[*stopGroup]*[2]span{}
	for _, s := range h.Stops {
		key := fmt.Sprintf("%s-%d", s.Case, s.InputBytes)
		g := byKey[key]
		if g == nil {
			g = &stopGroup{Case: s.Case, Input: inputSize(s.InputBytes)}
			byKey[key] = g
			spans[g] = &[2]span{}
			groups = append(groups, g)
		}
		sp := spans[g]
		sp[0].addValue(s.TimeNs)
		sp[1].addValue(s.PeakBytes)
		g.Rows = append(g.Rows, &stopRow{
			Entrant: v.Entrants.get(s.Entrant), Outcome: string(s.Outcome), Icon: outcomeIcons[s.Outcome], Label: outcomeLabels[s.Outcome],
			Time: valueText(s.TimeNs, durationUnitOf(s.TimeNs)), Memory: valueText(s.PeakBytes, bytesUnitOf(s.PeakBytes)), Message: s.Message,
			stop: s,
		})
	}
	for _, g := range groups {
		sp := spans[g]
		// The caps belong on the axes: a runaway ends there.
		sp[0].add(float64(h.Caps.WallNs))
		sp[1].add(float64(h.Caps.MemoryBytes))
		g.Time = sp[0].logAxisOf(durationUnit(sp[0].max))
		g.Memory = sp[1].logAxisOf(bytesUnit(sp[1].max))
		g.CapTime, g.CapM = g.Time.pct(float64(h.Caps.WallNs)), g.Memory.pct(float64(h.Caps.MemoryBytes))
		for _, r := range g.Rows {
			s := r.stop
			if x := s.TimeNs.Value; x != nil {
				r.HasT, r.TimePos = true, g.Time.pct(*x)
			}
			if x := s.PeakBytes.Value; x != nil {
				r.HasM, r.MemPos = true, g.Memory.pct(*x)
			}
		}
	}
	return groups
}

func (v *boardView) cancellation(h board.Hostile) *cancelCard {
	var s span
	for _, c := range h.Cancel {
		s.addValue(c.LatencyNs)
	}
	max := 1e3
	if s.ok {
		max = s.max
	}
	cc := &cancelCard{Axis: s.logAxisOf(durationUnit(max))}
	for _, c := range h.Cancel {
		r := &cancelRow{Entrant: v.Entrants.get(c.Entrant), Case: c.Case, Value: valueText(c.LatencyNs, cc.Axis.Unit)}
		if x := c.LatencyNs.Value; x != nil {
			r.Has, r.Pos = true, cc.Axis.pct(*x)
		}
		cc.Rows = append(cc.Rows, r)
	}
	return cc
}

func (v *boardView) caseCharts(c board.Case, f board.Family, columns []*entrantView, cells map[[2]string]board.Cell, caps board.Caps) *caseCharts {
	cv := &caseCharts{ID: "case-" + c.ID, Title: c.ID, Family: f.Name}
	var xs, ts, ms span
	var withRuns []board.Cell
	for _, e := range columns {
		cell := cells[[2]string{c.ID, e.ID}]
		if cell.Marker != "" {
			cv.Without = append(cv.Without, e.Name+": "+markerLabel(cell.Marker))
			continue
		}
		withRuns = append(withRuns, cell)
		for _, r := range cell.Runs {
			xs.add(float64(r.InputBytes))
			ts.addValue(r.TimeNs)
			ms.addValue(r.PeakBytes)
		}
	}
	for _, x := range c.SizesBytes {
		xs.add(float64(x))
	}
	ts.add(float64(caps.WallNs))
	ms.add(float64(caps.MemoryBytes))
	chart := func(name string, s span, u unit, get func(board.HostileRun) board.Value, capV float64, capLabel string) *seriesChart {
		p := plot{X: inputAxis(xs), Y: s.logAxisOf(u), Top: plotTop, Height: plotHeight}
		ch := &seriesChart{Measure: name, Unit: u.Name, Plot: p}
		for _, cell := range withRuns {
			e := v.Entrants.get(cell.Entrant)
			sl := &seriesLine{Entrant: e, Label: e.Name}
			for _, r := range cell.Runs {
				x := get(r)
				if x.Value == nil {
					continue
				}
				mk := p.at(float64(r.InputBytes), *x.Value, fmt.Sprintf("%s at %s: %s, %s", e.Name, inputSize(r.InputBytes), u.format(*x.Value), endLabel(r.Outcome, r.Message)))
				mk.Single = x.Kind == board.KindSingle
				if mk.Single {
					mk.Why = v.singleWhy(r.Single)
				}
				sl.Points = append(sl.Points, mk)
				if r.Outcome != board.OutcomeCompletes {
					sl.End = &endMark{point: mk, Outcome: string(r.Outcome), Icon: outcomeIcons[r.Outcome], Label: endLabel(r.Outcome, r.Message)}
				}
			}
			sl.Segments = line(sl.Points)
			ch.Series = append(ch.Series, sl)
		}
		ch.Guides = append(ch.Guides, p.capGuide(capV, capLabel))
		return ch
	}
	tmax, mmax := 1.0, 1.0
	if ts.ok {
		tmax = ts.max
	}
	if ms.ok {
		mmax = ms.max
	}
	cv.Time = chart("Time", ts, durationUnit(tmax), func(r board.HostileRun) board.Value { return r.TimeNs }, float64(caps.WallNs), "wall-clock cap "+fmtDuration(float64(caps.WallNs)))
	cv.Memory = chart("Peak memory", ms, bytesUnit(mmax), func(r board.HostileRun) board.Value { return r.PeakBytes }, float64(caps.MemoryBytes), "memory cap "+fmtBytes(float64(caps.MemoryBytes)))
	return cv
}

// Promise.

type promiseView struct {
	Classes     []board.PromiseClass
	Source      string
	ProofStatus template.HTML
	ProofSource string
	Held, Total int
	ByClass     []promiseCount
	Definition  template.HTML // when a control holds its predicted class
	Chart       *seriesChart
	Controls    []controlRow
	Random      board.RandomCheck
	Worst       []worstRow
	Classified  []classifiedRow
}

type controlRow struct {
	Set, Grammar, Predicted, Measured string
	Holds                             string // "yes", "no", or "no bound predicted" for Unknown
	Fails                             bool
}

// promiseCount is a predicted class with the controls that hold it, and whether its bound is a
// promise or an estimate.
type promiseCount struct {
	Class   string
	Promise bool
	Held    int
	Total   int
}

type worstRow struct{ Set, Measure, Slope, Case string }

// classifiedRow is a hostile case on a SyntaxIR entrant: the classifier's class against the
// measured growth in exact compute units.
type classifiedRow struct {
	Case, Entrant, Classification, Units string
	Outside                              bool
}

func (v *boardView) promise() (*promiseView, error) {
	pr := v.Version.Board.Promise
	pv := &promiseView{Classes: pr.Classes, Source: pr.Source, ProofSource: pr.ProofSource, Held: pr.Held, Total: pr.Total, Random: pr.RandomGrammars}
	html, err := markdownLinksAt(pr.ProofStatus, pr.ProofSource)
	if err != nil {
		return nil, fmt.Errorf("board.json: the proof status: %w", err)
	}
	pv.ProofStatus = html
	if pv.Definition, err = markdownHTML(v.Version.Board.Method.PromiseHolds); err != nil {
		return nil, fmt.Errorf("board.json: the definition of a control that holds: %w", err)
	}
	for _, c := range pr.ByClass {
		pv.ByClass = append(pv.ByClass, promiseCount{c.Class, c.Promise, c.Held, c.Total})
	}
	var xs, ys span
	for _, c := range pr.Controls {
		for _, p := range c.Points {
			xs.add(float64(p.InputBytes))
			ys.addValue(p.Value)
		}
	}
	p := plot{X: inputAxis(xs), Y: ys.logAxisOf(unitUnits), Top: plotTop, Height: plotHeight}
	ch := &seriesChart{Measure: "Compute units", Unit: unitUnits.Name, Plot: p}
	for _, c := range pr.Controls {
		sl := &seriesLine{Label: c.Set + ": " + c.Grammar}
		for _, pt := range c.Points {
			if pt.Value.Value != nil {
				sl.Points = append(sl.Points, p.at(float64(pt.InputBytes), *pt.Value.Value, fmt.Sprintf("%s at %s: %s units", c.Grammar, inputSize(pt.InputBytes), sig3(*pt.Value.Value))))
			}
		}
		sl.Segments = line(sl.Points)
		ch.Series = append(ch.Series, sl)
		row := controlRow{Set: c.Set, Grammar: c.Grammar, Predicted: c.Predicted, Measured: growthLabel(c.Measured), Holds: "no bound predicted"}
		if c.PredictedDegree != nil {
			row.Predicted = fmt.Sprintf("Polynomial of degree %d", *c.PredictedDegree)
		}
		if c.Holds != nil {
			row.Holds, row.Fails = "yes", !*c.Holds
			if row.Fails {
				row.Holds = "no"
			}
		}
		pv.Controls = append(pv.Controls, row)
	}
	// The line of slope 1 through the smallest value: a cost proportional to the input.
	if xs.ok && ys.ok {
		ch.Guides = append(ch.Guides, p.powerGuide(xs.min, ys.min, 1, "slope 1"))
	}
	pv.Chart = ch
	for _, w := range pr.WorstSlopes {
		pv.Worst = append(pv.Worst, worstRow{w.Set, measureNames[w.Measure], fmt.Sprintf("%.2f", w.Slope), w.Case})
	}
	cases := map[string]board.Case{}
	for _, c := range v.Version.Board.Hostile.Cases {
		cases[c.ID] = c
	}
	for _, c := range v.Version.Board.Hostile.Cells {
		if c.UnitsGrowth == nil {
			continue
		}
		cs := cases[c.Case]
		pv.Classified = append(pv.Classified, classifiedRow{Case: c.Case, Entrant: v.Entrants.get(c.Entrant).Name, Classification: cs.Classification, Units: growthLabel(*c.UnitsGrowth), Outside: cs.OutsideConditions})
	}
	return pv, nil
}
