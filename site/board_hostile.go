package main

// The view model of the hostile-inputs page (record 089, Decision 4) and of the promise section: per
// tool, the cases by growth class and by outcome; the cost to stop and the latency of a cancellation;
// time and memory against input size per case; SyntaxIR's own blow-ups; and SyntaxIR's promise with
// the measurements that check it.

import (
	"fmt"
	"html/template"
	"math"
	"slices"
	"strings"

	"github.com/syntaxir/bench/board"
)

type hostileView struct {
	Caps       capsView
	Tools      *toolChart
	Families   []*familyView
	Columns    []*entrantView // the matrix's columns, every entrant in board order
	Stops      []*stopGroup
	StopMap    *stopMatrix
	Cancel     *cancelCard
	Cases      []*caseCharts
	CaseAnswer answer
	Losses     *lossesView
	Matrix     *matrixView // SyntaxIR's default entrant beside the other tools
	SyntaxIR   *matrixView // every SyntaxIR backend and variant
	Answer     answer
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
	Axis     axis
	Rows     []*cancelRow
	Main     []*cancelRow // SyntaxIR's default entrant and every other tool
	SyntaxIR []*cancelRow // every SyntaxIR entrant
	Cases    []string     // the cases the latencies are measured on
	Answer   answer
}

type cancelRow struct {
	Entrant *entrantView
	Case    string
	Value   cellValue
	Has     bool
	Pos     string
	Tone    string // the entrant's tone, or toneWinner for the quickest when it is another tool
	Lead    bool
	Num     string // the latency in the axis unit, a bare number
	Before  bool   // the number sits before the dot, near the right edge

	latency  *float64
	measured bool // a latency, or a run that did not honour cancellation
}

// caseCharts are a case's time and peak memory against input size, one line per entrant with runs.
type caseCharts struct {
	ID, Title, Family string
	First, Last       bool         // the first and the last case of its family
	State, Glyph      string       // how SyntaxIR's default entrant ends, as in the matrix
	Words             string       // the state in words, for one case
	Time, Memory      *seriesChart // SyntaxIR's default entrant and every other tool's default
	SxTime, SxMemory  *seriesChart // every SyntaxIR entrant, for the SyntaxIR-only view
	Without           []string     // the entrants with a marker instead of runs, grouped by the marker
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
	hv.StopMap = v.stopMatrix(hv.Stops)
	hv.Cancel = v.cancellation(h)

	var focus *entrantView
	for _, e := range columns {
		if e.Focus {
			focus = e
		}
	}
	for i, c := range h.Cases {
		cc := v.caseCharts(c, families[c.Family], columns, cells, h.Caps)
		cc.First = i == 0 || h.Cases[i-1].Family != c.Family
		cc.Last = i == len(h.Cases)-1 || h.Cases[i+1].Family != c.Family
		if focus != nil {
			cc.State = caseState(cells[[2]string{c.ID, focus.ID}])
			for _, st := range cellStates {
				if st.key == cc.State {
					cc.Glyph = st.glyph
				}
			}
			cc.Words = caseWords[cc.State]
		}
		hv.Cases = append(hv.Cases, cc)
	}
	hv.CaseAnswer = caseAnswer(hv.Cases)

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
	var main, own []*entrantView
	for _, e := range columns {
		if e.Focus || !e.SyntaxIR {
			main = append(main, e)
		}
		if e.SyntaxIR {
			own = append(own, e)
		}
	}
	hv.Matrix = v.matrix(h, hv.Families, main)
	hv.SyntaxIR = v.matrix(h, hv.Families, own)
	hv.Answer = v.hostileAnswer(h, columns)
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
		e := v.Entrants.get(c.Entrant)
		r := &cancelRow{Entrant: e, Case: c.Case, Value: valueText(c.LatencyNs, cc.Axis.Unit), Tone: e.Colour, Lead: e.Focus}
		r.measured = c.LatencyNs.Value != nil || c.LatencyNs.Marker == board.MarkerNotHonoured
		if x := c.LatencyNs.Value; x != nil {
			r.Has, r.Pos, r.latency = true, cc.Axis.pct(*x), x
			r.Num, r.Before = sig3(*x/cc.Axis.Unit.Scale), cc.Axis.frac(*x) > 0.8
		}
		if !slices.Contains(cc.Cases, c.Case) {
			cc.Cases = append(cc.Cases, c.Case)
		}
		if e.SyntaxIR {
			cc.SyntaxIR = append(cc.SyntaxIR, r)
		}
		// The main list leaves out the tools without an equivalent grammar; the table keeps them.
		if (!e.SyntaxIR || e.Focus) && r.measured {
			cc.Main = append(cc.Main, r)
		}
		cc.Rows = append(cc.Rows, r)
	}
	// The quickest latency that makes a claim, when it is another tool's, is set in ink.
	var best *cancelRow
	for _, r := range cc.Rows {
		if r.Has && !r.Value.Noisy && (best == nil || *r.valueOf() < *best.valueOf()) {
			best = r
		}
	}
	if best != nil && !best.Entrant.SyntaxIR {
		best.Tone, best.Lead = toneWinner, true
	}
	cc.Answer = cc.answer()
	return cc
}

// answer states how many tools return after a cancellation, and SyntaxIR's latency only when it is
// not noisy: a noisy value makes no claim.
func (cc *cancelCard) answer() answer {
	var a answer
	returned, noisy, measured := 0, 0, 0
	var focus *cancelRow
	for _, r := range cc.Rows {
		if r.measured {
			measured++
		}
		if r.Has {
			returned++
			if r.Value.Noisy {
				noisy++
			}
		}
		if r.Entrant != nil && r.Entrant.Focus {
			focus = r
		}
	}
	if measured == 0 {
		return a
	}
	if focus != nil && focus.Has && !focus.Value.Noisy {
		a.say("SyntaxIR returns ", false)
		a.say(focus.Value.Text, true)
		a.say(" after its context is cancelled. ", false)
	}
	a.say(fmt.Sprint(returned), true)
	a.say(fmt.Sprintf(" of the %d tools measured return before the cap", measured), false)
	var refused []string
	for _, r := range cc.Rows {
		if r.measured && !r.Has {
			refused = append(refused, r.Entrant.Label())
		}
	}
	switch len(refused) {
	case 0:
	case 1:
		a.say("; "+refused[0]+" does not honour cancellation", false)
	default:
		a.say("; "+joinWords(refused)+" do not honour cancellation", false)
	}
	switch {
	case noisy == 0:
		a.say(".", false)
	case noisy == returned && noisy > 1:
		a.say(". Every latency is noisy, so none makes a claim.", false)
	case noisy == returned:
		a.say(". The latency is noisy, so it makes no claim.", false)
	default:
		a.say(fmt.Sprintf(". %d of the latencies are noisy and make no claim.", noisy), false)
	}
	return a
}

func (v *boardView) caseCharts(c board.Case, f board.Family, columns []*entrantView, cells map[[2]string]board.Cell, caps board.Caps) *caseCharts {
	cv := &caseCharts{ID: "case-" + c.ID, Title: c.ID, Family: f.Name}
	var xs, ts, ms span
	var withRuns []board.Cell
	var markers []string
	without := map[string][]string{}
	for _, e := range columns {
		cell := cells[[2]string{c.ID, e.ID}]
		if cell.Marker != "" {
			w := markerLabel(cell.Marker)
			if !slices.Contains(markers, w) {
				markers = append(markers, w)
			}
			without[w] = append(without[w], e.Label())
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
	chart := func(name string, s span, u unit, get func(board.HostileRun) board.Value, capV float64, capLabel string, variants bool) *seriesChart {
		p := plot{X: inputAxis(xs), Y: s.logAxisOf(u), Top: plotTop, Height: plotHeight}
		ch := &seriesChart{Measure: name, Unit: u.Name, Plot: p, Variants: variants}
		for _, cell := range withRuns {
			e := v.Entrants.get(cell.Entrant)
			if (variants && !e.SyntaxIR) || (!variants && !(e.Default && (!e.SyntaxIR || e.Focus))) {
				continue
			}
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
		if !variants {
			placeDirect(ch)
		}
		return ch
	}
	tmax, mmax := 1.0, 1.0
	if ts.ok {
		tmax = ts.max
	}
	if ms.ok {
		mmax = ms.max
	}
	timeOf := func(r board.HostileRun) board.Value { return r.TimeNs }
	memOf := func(r board.HostileRun) board.Value { return r.PeakBytes }
	wall, mem := "wall-clock cap "+fmtDuration(float64(caps.WallNs)), "memory cap "+fmtBytes(float64(caps.MemoryBytes))
	cv.Time = chart("Time", ts, durationUnit(tmax), timeOf, float64(caps.WallNs), wall, false)
	cv.Memory = chart("Peak memory", ms, bytesUnit(mmax), memOf, float64(caps.MemoryBytes), mem, false)
	cv.SxTime = chart("Time", ts, durationUnit(tmax), timeOf, float64(caps.WallNs), wall, true)
	cv.SxMemory = chart("Peak memory", ms, bytesUnit(mmax), memOf, float64(caps.MemoryBytes), mem, true)
	for _, m := range markers {
		cv.Without = append(cv.Without, joinWords(without[m])+" ("+m+")")
	}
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

// The hostile matrix: one row per family, one column per entrant, one glyph per cell for the worst
// way the family's cases ended for the entrant.

// matrixView is a family × entrant matrix of glyphs.
type matrixView struct {
	Columns []*entrantView
	Rows    []*matrixRow
}

type matrixRow struct {
	Family *familyView
	Cells  []*matrixCell
}

// matrixCell is an entrant's cases of one family, summed up by its worst state.
type matrixCell struct {
	Entrant *entrantView
	State   string // the worst state: crash, killed, unexpected, faster, stop, complete; none or later
	Glyph   string
	Title   string // every state with its count, for the tooltip
}

// cellStates are the states of a case for an entrant, worst first, with their glyphs and words.
var cellStates = []struct{ key, glyph, words string }{
	{"crash", outcomeIcons[board.OutcomeCrash], "crash"},
	{"killed", outcomeIcons[board.OutcomeRunaway], "killed at a cap"},
	{"unexpected", outcomeIcons[board.OutcomeUnexpectedEnd], "end unexpectedly"},
	{"faster", "▲", "grow faster than the input"},
	{"stop", outcomeIcons[board.OutcomeControlledStop], "stop cleanly by their own limit"},
	{"complete", "●", "complete in proportion"},
	{"later", "○", "not yet measured"},
	{"none", "–", "no equivalent grammar"},
}

// caseState is the state of one case for one entrant: how its runs ended, and for a run that
// completed or stopped by its limit, whether its time grows faster than the input.
func caseState(c board.Cell) string {
	switch {
	case c.Marker == board.MarkerNoEquivalent:
		return "none"
	case c.Marker != "":
		return "later"
	}
	switch c.Outcome {
	case board.OutcomeCrash:
		return "crash"
	case board.OutcomeRunaway:
		return "killed"
	case board.OutcomeUnexpectedEnd:
		return "unexpected"
	}
	if g := c.TimeGrowth.Class; g == "polynomial" || g == "exponential" {
		return "faster"
	}
	if c.Outcome == board.OutcomeControlledStop {
		return "stop"
	}
	return "complete"
}

func (v *boardView) matrix(h board.Hostile, families []*familyView, columns []*entrantView) *matrixView {
	cells := map[[2]string]board.Cell{}
	for _, c := range h.Cells {
		cells[[2]string{c.Case, c.Entrant}] = c
	}
	// A column with no case measured yet says nothing per family: the answer names it instead.
	var shown []*entrantView
	for _, e := range columns {
		for _, c := range h.Cells {
			if c.Entrant == e.ID && c.Marker != "" && c.Marker != board.MarkerNoEquivalent {
				continue
			}
			if c.Entrant == e.ID {
				shown = append(shown, e)
				break
			}
		}
	}
	columns = shown
	m := &matrixView{Columns: columns}
	for _, f := range families {
		row := &matrixRow{Family: f}
		for _, e := range columns {
			count := map[string]int{}
			for _, c := range f.Cases {
				count[caseState(cells[[2]string{c.ID, e.ID}])]++
			}
			mc := &matrixCell{Entrant: e}
			var parts []string
			for _, s := range cellStates {
				if count[s.key] == 0 {
					continue
				}
				if mc.State == "" {
					mc.State, mc.Glyph = s.key, s.glyph
				}
				parts = append(parts, fmt.Sprintf("%d %s", count[s.key], s.words))
			}
			mc.Title = fmt.Sprintf("%s, %s: of %d cases, %s", e.Label(), f.Name, len(f.Cases), strings.Join(parts, ", "))
			row.Cells = append(row.Cells, mc)
		}
		m.Rows = append(m.Rows, row)
	}
	return m
}

// hostileAnswer states the losses first: on how many cases SyntaxIR's default entrant is killed at a
// cap, against each other tool on the cases it has a grammar for; then how SyntaxIR ends the rest.
func (v *boardView) hostileAnswer(h board.Hostile, columns []*entrantView) answer {
	var focus *entrantView
	for _, e := range columns {
		if e.Focus {
			focus = e
		}
	}
	if focus == nil {
		return nil
	}
	cells := map[[2]string]board.Cell{}
	for _, c := range h.Cells {
		cells[[2]string{c.Case, c.Entrant}] = c
	}
	var a answer
	// SyntaxIR: killed by cap, then stops and completions.
	byCap := map[string]int{}
	var caps []string
	stops, measured := 0, 0
	for _, c := range h.Cases {
		cell := cells[[2]string{c.ID, focus.ID}]
		switch caseState(cell) {
		case "none", "later":
			continue
		case "killed":
			cap := "a cap"
			for _, r := range cell.Runs {
				if r.Outcome == board.OutcomeRunaway {
					if s, ok := strings.CutPrefix(r.Message, "killed at "); ok {
						cap = s
					}
				}
			}
			if byCap[cap] == 0 {
				caps = append(caps, cap)
			}
			byCap[cap]++
		case "stop":
			stops++
		}
		measured++
	}
	if len(caps) == 0 {
		a.say("SyntaxIR is killed at no cap on any of its ", false)
		a.say(fmt.Sprint(measured), true)
		a.say(" cases", false)
	} else {
		a.say("SyntaxIR is killed at ", false)
		for i, c := range caps {
			if i > 0 {
				a.say(" and at ", false)
			}
			a.say(c+" on ", false)
			a.say(fmt.Sprint(byCap[c]), true)
			if i == 0 {
				a.say(" of "+fmt.Sprint(measured)+" cases", false)
			}
		}
	}
	// Every other framework: killed on how many of the cases it has a grammar for.
	type tally struct{ killed, measured int }
	var names []string
	t := map[string]*tally{}
	for _, e := range columns {
		if e.SyntaxIR {
			continue
		}
		fw := e.Framework
		if t[fw] == nil {
			t[fw] = &tally{}
			names = append(names, fw)
		}
	}
	// A case counts once per framework: measured if any of its entrants ran it, killed if any was.
	for _, fw := range names {
		for _, c := range h.Cases {
			ran, killed := false, false
			for _, e := range columns {
				if e.SyntaxIR || e.Framework != fw {
					continue
				}
				switch caseState(cells[[2]string{c.ID, e.ID}]) {
				case "none", "later":
				case "killed":
					ran, killed = true, true
				default:
					ran = true
				}
			}
			if ran {
				t[fw].measured++
			}
			if killed {
				t[fw].killed++
			}
		}
	}
	var unmeasured []string
	first := true
	for _, fw := range names {
		n := t[fw]
		if n.measured == 0 {
			unmeasured = append(unmeasured, fw)
			continue
		}
		if first {
			a.say("; ", false)
			first = false
		} else {
			a.say(", ", false)
		}
		// A framework named in words ("Go standard library") takes an article; a tool's name does not.
		if strings.Contains(fw, " ") {
			a.say("the ", false)
		}
		a.say(fw+" on ", false)
		if n.killed == 0 {
			a.say("none", false)
		} else {
			a.say(fmt.Sprint(n.killed), true)
		}
		a.say(" of the "+fmt.Sprint(n.measured)+" it has a grammar for", false)
	}
	a.say(".", false)
	if stops > 0 {
		a.say(" SyntaxIR stops cleanly by its own limits on ", false)
		a.say(fmt.Sprint(stops), true)
		a.say(" cases.", false)
	}
	if len(unmeasured) > 0 {
		verb := " is"
		if len(unmeasured) > 1 {
			verb = " are"
		}
		a.say(" "+joinWords(unmeasured)+verb+" not measured yet.", false)
	}
	return a
}

// LossesAnswer names the families where some case kills or crashes every SyntaxIR backend and
// variant, and those where the default build stops cleanly by its own limits.
func (m *matrixView) LossesAnswer() answer {
	var lost, stopped []string
	for _, r := range m.Rows {
		all, any := true, false
		for _, c := range r.Cells {
			any = any || c.State == "killed" || c.State == "crash"
			if c.Entrant.Focus && c.State == "stop" {
				stopped = append(stopped, lowerFirst(r.Family.Name))
			}
			if c.State != "killed" && c.State != "crash" && c.State != "none" {
				all = false
			}
		}
		if all && any {
			lost = append(lost, lowerFirst(r.Family.Name))
		}
	}
	var a answer
	if len(lost) > 0 {
		a.say("Every SyntaxIR backend and variant is killed at a cap on some case of ", false)
		a.say(fmt.Sprint(len(lost)), true)
		a.say(fmt.Sprintf(" of the %d families: %s.", len(m.Rows), joinWords(lost)), false)
	}
	if len(stopped) > 0 {
		if len(a) > 0 {
			a.say(" ", false)
		}
		a.say("The default build stops cleanly by its own limits on "+joinWords(stopped)+".", false)
	}
	return a
}

// lowerFirst lowers the first letter of a name set inside a sentence.
func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// stopMatrix is the cost to stop as a matrix of the case sizes where some run ended early against the
// entrants: how each run ended, with its time and peak memory at the end in the tooltip.
type stopMatrix struct {
	States  map[string]bool // the states that occur, for the key
	Columns []*entrantView
	Rows    []*stopMatrixRow
	Answer  answer
}

type stopMatrixRow struct {
	Case, Input string
	Cells       []*matrixCell
}

func (v *boardView) stopMatrix(groups []*stopGroup) *stopMatrix {
	seen := map[string]bool{}
	for _, g := range groups {
		for _, r := range g.Rows {
			seen[r.Entrant.ID] = true
		}
	}
	m := &stopMatrix{States: map[string]bool{}}
	for _, e := range v.Entrants.List {
		if seen[e.ID] {
			m.Columns = append(m.Columns, e)
		}
	}
	type tally struct{ stops, killed, crashed, total int }
	count := map[string]*tally{}
	for _, g := range groups {
		row := &stopMatrixRow{Case: g.Case, Input: g.Input}
		for _, e := range m.Columns {
			mc := &matrixCell{Entrant: e, State: "absent"}
			for _, r := range g.Rows {
				if r.Entrant != e {
					continue
				}
				t := count[e.ID]
				if t == nil {
					t = &tally{}
					count[e.ID] = t
				}
				t.total++
				switch board.Outcome(r.Outcome) {
				case board.OutcomeRunaway:
					mc.State = "killed"
					t.killed++
				case board.OutcomeControlledStop:
					mc.State = "stop"
					t.stops++
				case board.OutcomeCrash:
					mc.State = "crash"
					t.crashed++
				default:
					mc.State = "complete"
				}
				mc.Glyph = r.Icon
				if mc.State == "complete" {
					mc.Glyph = "●"
				}
				mc.Title = fmt.Sprintf("%s, %s at %s: %s after %s, peak %s", e.Label(), g.Case, g.Input, endLabel(board.Outcome(r.Outcome), r.Message), r.Time.Text, r.Memory.Text)
			}
			m.States[mc.State] = true
			row.Cells = append(row.Cells, mc)
		}
		m.Rows = append(m.Rows, row)
	}
	// The answer: SyntaxIR's default entrant first, then each other tool, by how their runs ended.
	var a answer
	for _, e := range m.Columns {
		t := count[e.ID]
		if t == nil || (e.SyntaxIR && !e.Focus) {
			continue
		}
		if len(a) > 0 {
			a.say(" ", false)
		}
		name := e.Label()
		if e.Focus {
			name = "SyntaxIR"
		}
		a.say(name+" ends early on ", false)
		a.say(fmt.Sprint(t.total), true)
		a.say(fmt.Sprintf(" of these %d case sizes", len(m.Rows)), false)
		switch {
		case t.killed == t.total:
			a.say(": killed at a cap on every one.", false)
		case t.stops == t.total:
			a.say(": it stops cleanly by its own limit on every one.", false)
		case t.crashed == t.total:
			a.say(": it crashes on every one.", false)
		default:
			var parts []string
			if t.killed > 0 {
				parts = append(parts, fmt.Sprintf("killed at a cap on %d", t.killed))
			}
			if t.crashed > 0 {
				parts = append(parts, fmt.Sprintf("crashes on %d", t.crashed))
			}
			if t.stops > 0 {
				parts = append(parts, fmt.Sprintf("stops cleanly by its own limit on %d", t.stops))
			}
			a.say(": "+strings.Join(parts, ", ")+".", false)
		}
	}
	m.Answer = a
	return m
}

func (r *cancelRow) valueOf() *float64 { return r.latency }

// caseWords are the states of one case for one entrant, in words.
var caseWords = map[string]string{
	"crash":      "crashes",
	"killed":     "killed at a cap",
	"unexpected": "ends unexpectedly",
	"faster":     "grows faster than the input",
	"stop":       "stops cleanly by its own limit",
	"complete":   "completes in proportion",
	"later":      "not yet measured",
	"none":       "no equivalent grammar",
}

// caseAnswer counts the cases where SyntaxIR's default entrant completes in proportion or grows
// faster: the kills and stops are the hostile summary's.
func caseAnswer(cases []*caseCharts) answer {
	var a answer
	n := map[string]int{}
	for _, c := range cases {
		n[c.State]++
	}
	if len(cases) == 0 || n[""] == len(cases) {
		return a
	}
	a.say("SyntaxIR grows faster than the input on ", false)
	if n["faster"] == 0 {
		a.say(fmt.Sprintf("none of the %d cases", len(cases)), false)
	} else {
		a.say(fmt.Sprint(n["faster"]), true)
		a.say(fmt.Sprintf(" of the %d cases", len(cases)), false)
	}
	a.say("; it completes in proportion on ", false)
	a.say(fmt.Sprint(n["complete"]), true)
	a.say(". Open a case for its time and peak memory against the input size, for every tool that runs it.", false)
	return a
}
