package main

// Formatting and chart geometry of the performance board. The board's data (board.json) carries every
// statistic, rank and verdict; this file only turns numbers into text in one unit per chart and into
// positions on an axis. Charts are SVG without a viewBox: x positions are percentages of the chart's
// width and y positions are pixels of its fixed height, so a chart fills any width while its text and
// marks keep their size, and no page needs a style attribute.

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/syntaxir/bench/board"
)

// unit formats the values of one chart or column: every value of a chart is in the same unit.
type unit struct {
	Name   string  // shown on the axis: "MB/s", "µs"
	Scale  float64 // the value in the unit is the raw value divided by Scale
	family string  // "time" or "bytes": a tick of a logarithmic axis takes the unit of the family that suits it
}

var (
	unitMBps  = unit{"MB/s", 1e6, ""}
	unitNs    = unit{"ns", 1, "time"}
	unitMicro = unit{"µs", 1e3, "time"}
	unitMilli = unit{"ms", 1e6, "time"}
	unitSec   = unit{"s", 1e9, "time"}
	unitB     = unit{"B", 1, "bytes"}
	unitKB    = unit{"kB", 1e3, "bytes"}
	unitMB    = unit{"MB", 1e6, "bytes"}
	unitGB    = unit{"GB", 1e9, "bytes"}
	unitCount = unit{"", 1, ""}
	unitCases = unit{"cases", 1, ""}
	unitUnits = unit{"compute units", 1, ""}
)

// format returns v in the unit with three significant digits, and the unit's name.
func (u unit) format(v float64) string {
	s := sig3(v / u.Scale)
	if u.Name == "" || u == unitCases || u == unitUnits {
		return s
	}
	return s + " " + u.Name
}

// tickLabel returns the label of a tick at v: the number without trailing zeros, in the unit of the
// family that suits v ("100 ns", "1 µs" on one axis), with the unit's name.
func (u unit) tickLabel(v float64) string {
	switch u.family {
	case "time":
		u = durationUnit(v)
	case "bytes":
		u = bytesUnit(v)
	}
	s := compact(v / u.Scale)
	if u.Name == "" || u == unitCases || u == unitUnits {
		return s
	}
	return s + " " + u.Name
}

// compactDuration is a duration in the unit that suits it, without trailing zeros: "1 s".
func compactDuration(ns float64) string { return unitNs.tickLabel(ns) }

// compact is sig3 without the trailing zeros of a fraction: 1.00 → 1, 0.0100 → 0.01.
func compact(x float64) string {
	s := sig3(x)
	if strings.Contains(s, ".") && !strings.ContainsAny(s, "eE") {
		s = strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
	}
	return s
}

// sig3 formats x with three significant digits, without an exponent below 10^15.
func sig3(x float64) string {
	a := math.Abs(x)
	switch {
	case a == 0:
		return "0"
	case a >= 1e15:
		return strconv.FormatFloat(x, 'g', 3, 64)
	case a >= 100:
		return groupThousands(strconv.FormatFloat(math.Round(x), 'f', 0, 64))
	case a >= 10:
		return strconv.FormatFloat(x, 'f', 1, 64)
	case a >= 1:
		return strconv.FormatFloat(x, 'f', 2, 64)
	}
	// Below 1: three significant digits.
	d := 2 - int(math.Floor(math.Log10(a)))
	return strconv.FormatFloat(x, 'f', d, 64)
}

// groupThousands separates the thousands of an integer's digits with commas.
func groupThousands(s string) string {
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// durationUnit is the unit in which a duration of about ns nanoseconds reads best.
func durationUnit(ns float64) unit {
	switch {
	case ns >= 1e9:
		return unitSec
	case ns >= 1e6:
		return unitMilli
	case ns >= 1e3:
		return unitMicro
	}
	return unitNs
}

// bytesUnit is the decimal unit in which a size of about b bytes reads best.
func bytesUnit(b float64) unit {
	switch {
	case b >= 1e9:
		return unitGB
	case b >= 1e6:
		return unitMB
	case b >= 1e3:
		return unitKB
	}
	return unitB
}

// fmtDuration and fmtBytes format one value in the unit that suits it, for text outside a chart.
func fmtDuration(ns float64) string { return durationUnit(ns).format(ns) }
func fmtBytes(b float64) string     { return bytesUnit(b).format(b) }

// inputSize names an input size in binary units, as the ladders double from 1 KB: "256 KB".
func inputSize(b int64) string {
	switch {
	case b >= 1<<30 && b%(1<<30) == 0:
		return strconv.FormatInt(b>>30, 10) + " GB"
	case b >= 1<<20 && b%(1<<20) == 0:
		return strconv.FormatInt(b>>20, 10) + " MB"
	case b >= 1<<10 && b%(1<<10) == 0:
		return strconv.FormatInt(b>>10, 10) + " KB"
	}
	return groupThousands(strconv.FormatInt(b, 10)) + " B"
}

// markerLabels are the words of the markers of record 089 for a value that is absent.
var markerLabels = map[board.Marker]string{
	board.MarkerNotYetMeasured:   "not yet measured",
	board.MarkerNotMeasured:      "not measured",
	board.MarkerNoEquivalent:     "no equivalent grammar",
	board.MarkerNotWritten:       "grammar not written yet",
	board.MarkerNotReproducible:  "not reproducible",
	board.MarkerNotHonoured:      "does not honour cancellation",
	board.MarkerGeneratesNothing: "generates nothing",
	board.MarkerFailed:           "measurement failed",
}

// markerLabel returns the words of a marker. The board is validated before it is drawn, so every
// marker has words; a new marker is a schema change, and a test checks that every one has them.
func markerLabel(m board.Marker) string { return markerLabels[m] }

// cellValue is a Value as a table shows it: the number in the unit, with its interval and noise, or
// the marker's words.
type cellValue struct {
	Text     string // the number in the unit, or the marker's words
	Interval string // "3.80–3.98 ms", for a timed value with an interval
	Noisy    bool
	Marker   bool
	Exact    bool // machine-independent
	Counted  bool // an allocation count: the same within the spread that the method states, not exact
	Single   bool // one run, not repeated: no interval, never a timed median
	Rounds   int  // the rounds of a timed value, which the continuation rule ends for each value
}

// valueText formats a Value in u.
func valueText(x board.Value, u unit) cellValue {
	if x.Value == nil {
		return cellValue{Text: markerLabel(x.Marker), Marker: true}
	}
	c := cellValue{Text: u.format(*x.Value), Noisy: x.Noisy, Exact: x.Kind == board.KindExact, Counted: x.Kind == board.KindCounted, Single: x.Kind == board.KindSingle, Rounds: x.Rounds}
	if x.Lo != nil && x.Hi != nil {
		c.Interval = sig3(*x.Lo/u.Scale) + "–" + u.format(*x.Hi)
	}
	return c
}

// axis maps values to percentages of a chart's width (or fractions of its height).
type axis struct {
	Log      bool
	Min, Max float64
	Unit     unit
	Ticks    []tick
}

// tick is a labelled position on an axis.
type tick struct {
	Pos   string // percentage of the width, "37.5%"
	Frac  float64
	Label string
	Minor bool // 2 or 5 times a decade on a logarithmic axis
	Alt   bool // a tick a narrow chart hides, so that the labels it shows do not run together
}

// Anchor is the end of an x tick's label that sits at the tick: the labels at the ends of the axis
// stay inside the chart.
func (t tick) Anchor() string {
	switch {
	case t.Frac <= 0.001:
		return "start"
	case t.Frac >= 0.999:
		return "end"
	}
	return "middle"
}

// Major are the ticks without the minor ones, for the narrow axes of dot charts.
func (a axis) Major() []tick {
	var out []tick
	for _, t := range a.Ticks {
		if !t.Minor {
			out = append(out, t)
		}
	}
	return out
}

// frac returns the position of v on the axis, from 0 to 1, clamped to the axis.
func (a axis) frac(v float64) float64 {
	var f float64
	if a.Log {
		if v <= 0 {
			return 0
		}
		f = (math.Log10(v) - math.Log10(a.Min)) / (math.Log10(a.Max) - math.Log10(a.Min))
	} else {
		f = (v - a.Min) / (a.Max - a.Min)
	}
	return math.Max(0, math.Min(1, f))
}

// pct returns the position of v as a percentage of the width.
func (a axis) pct(v float64) string { return pctOf(a.frac(v)) }

func pctOf(f float64) string { return strconv.FormatFloat(f*100, 'f', 2, 64) + "%" }

// linearAxis is an axis from 0 to a round value at or above max, with about five ticks.
func linearAxis(max float64, u unit) axis {
	if max <= 0 {
		max = u.Scale
	}
	step := niceStep(max / u.Scale / 5)
	top := math.Ceil(max/u.Scale/step) * step
	a := axis{Min: 0, Max: top * u.Scale, Unit: u}
	for v := 0.0; v <= top+step/2; v += step {
		raw := v * u.Scale
		a.Ticks = append(a.Ticks, tick{Pos: a.pct(raw), Frac: a.frac(raw), Label: compact(v)})
	}
	return a
}

// niceStep is the smallest of 1, 2 and 5 times a power of ten at or above x.
func niceStep(x float64) float64 {
	p := math.Pow(10, math.Floor(math.Log10(x)))
	for _, m := range []float64{1, 2, 5, 10} {
		if m*p >= x {
			return m * p
		}
	}
	return 10 * p
}

// logAxis is a logarithmic axis over whole decades that cover [min, max]; its ticks are the decades,
// and 2 and 5 times them when the axis spans fewer than three decades.
func logAxis(min, max float64, u unit) axis {
	if min <= 0 || max <= 0 {
		min, max = 1, 10
	}
	lo := math.Floor(math.Log10(min))
	hi := math.Ceil(math.Log10(max))
	if hi <= lo {
		hi = lo + 1
	}
	a := axis{Log: true, Min: math.Pow(10, lo), Max: math.Pow(10, hi), Unit: u}
	for e := lo; e <= hi; e++ {
		d := math.Pow(10, e)
		mults := []float64{1}
		if hi-lo < 3 && e < hi {
			mults = []float64{1, 2, 5}
		}
		for _, m := range mults {
			v := m * d
			a.Ticks = append(a.Ticks, tick{Pos: a.pct(v), Frac: a.frac(v), Label: u.tickLabel(v), Minor: m != 1})
		}
	}
	phoneTicks(a.Ticks)
	return a
}

// span is the range of the positive values given, for a logarithmic axis.
type span struct {
	min, max float64
	ok       bool
}

func (s *span) add(v float64) {
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return
	}
	if !s.ok {
		s.min, s.max, s.ok = v, v, true
		return
	}
	s.min = math.Min(s.min, v)
	s.max = math.Max(s.max, v)
}

func (s *span) addValue(x board.Value) {
	if x.Value != nil {
		s.add(*x.Value)
	}
	if x.Lo != nil {
		s.add(*x.Lo)
	}
	if x.Hi != nil {
		s.add(*x.Hi)
	}
}

// logAxisOf is the logarithmic axis of the span, or a one-decade placeholder when it is empty.
func (s span) logAxisOf(u unit) axis {
	if !s.ok {
		return fitLogAxis(u.Scale, 10*u.Scale, u)
	}
	return fitLogAxis(s.min, s.max, u)
}

// fitLogAxis fits a logarithmic axis to the values' range, padded by a fifth of a decade at each end,
// rather than to whole decades: the data fills the plot. Ticks fall at 1, and where the range is
// narrow also at 2 and 5, times each power of ten in the range; a narrow axis reaches out to the
// ticks around its values, so that it has two ticks or more.
func fitLogAxis(min, max float64, u unit) axis {
	if min <= 0 || max <= 0 {
		min, max = 1, 10
	}
	if max <= min {
		max = min * 10
	}
	lo := math.Log10(min) - 0.2
	hi := math.Log10(max) + 0.2
	if hi-lo < 2.5 {
		// A narrow axis ticks at 1, 2 and 5 times the powers of ten, and reaches out to the tick at
		// or below its least value and at or above its greatest, so that it always has two ticks
		// to show its scale.
		below, above := niceBelow(min), niceStep(max*(1-1e-9))
		if below >= above {
			below = niceBelow(below / 1.01)
		}
		lo, hi = math.Min(lo, math.Log10(below)), math.Max(hi, math.Log10(above))
	}
	a := axis{Log: true, Min: math.Pow(10, lo), Max: math.Pow(10, hi), Unit: u}
	narrow := hi-lo < 2.5
	for e := math.Floor(lo); e <= math.Ceil(hi); e++ {
		for _, m := range []float64{1, 2, 5} {
			if m != 1 && !narrow {
				continue
			}
			v := m * math.Pow(10, e)
			if v < a.Min*(1-1e-9) || v > a.Max*(1+1e-9) {
				continue
			}
			a.Ticks = append(a.Ticks, tick{Pos: a.pct(v), Frac: a.frac(v), Label: u.tickLabel(v), Minor: m != 1})
		}
	}
	phoneTicks(a.Ticks)
	return a
}

// niceBelow is the greatest of 1, 2 and 5 times a power of ten at or below x.
func niceBelow(x float64) float64 {
	p := math.Pow(10, math.Floor(math.Log10(x)))
	for _, m := range []float64{10, 5, 2, 1} {
		if m*p <= x*(1+1e-9) {
			return m * p
		}
	}
	return p
}

// The geometry of x tick labels on a narrow chart, in pixels: the narrowest plot (a 375 px screen less
// the margins, the y tick gutter, a scatter's label column and its inset), an upper bound on the width
// of a character of the tick font, and the least gap between two labels. A chart narrower than 720
// pixels (board.css) shows only the ticks phoneTicks keeps.
const (
	phonePlotWidth = 343 - 72 - 132 - 10
	tickCharWidth  = 7
	phoneTickGap   = 6
)

// phoneTicks marks the ticks a narrow chart hides (Alt): from the left, it keeps each tick whose label,
// placed by its anchor on the narrowest plot, starts phoneTickGap past the last kept label. It
// considers the powers of ten first, so that 100 B, 1 kB, ... 1 MB keeps 100 B, 10 kB and 1 MB, and
// only when fewer than two of them fit does it choose among every tick.
func phoneTicks(ticks []tick) {
	keep := func(major bool) int {
		n, right := 0, math.Inf(-1)
		for i := range ticks {
			ticks[i].Alt = true
		}
		for i := range ticks {
			if major && ticks[i].Minor {
				continue
			}
			if left, r := ticks[i].extent(phonePlotWidth); left >= right+phoneTickGap {
				ticks[i].Alt, right = false, r
				n++
			}
		}
		return n
	}
	if keep(true) < 2 {
		keep(false)
	}
}

// extent is the horizontal extent of the tick's label on a plot of the width, placed by its anchor,
// with each character at most tickCharWidth wide.
func (t tick) extent(width float64) (left, right float64) {
	x, w := t.Frac*width, float64(utf8.RuneCountInString(t.Label))*tickCharWidth
	switch t.Anchor() {
	case "start":
		return x, x + w
	case "end":
		return x - w, x
	}
	return x - w/2, x + w/2
}

// plot is the geometry of an x–y chart: the x axis spans the width, the y axis the plot's height
// from Top to Top+Height pixels, growing upwards.
type plot struct {
	X, Y   axis
	Top    float64
	Height float64
}

// The fixed geometry of x–y charts, in pixels: the plot area and the room for the x labels below it.
const (
	plotTop    = 12
	plotHeight = 300 // taller plots, so a stacked column of end labels has room beside them
	plotBottom = 44  // room for the x tick labels and the axis title
)

// SVGHeight is the height of the chart's SVG element.
func (p plot) SVGHeight() int { return int(p.Top + p.Height + plotBottom) }

// bottomEdge is the lowest y a label of the plot's column may take: the bottom of the svg, above its edge.
func (p plot) bottomEdge() float64 { return float64(p.SVGHeight()) - 6 }

// y returns the pixel position of v on the y axis.
func (p plot) y(v float64) string {
	return strconv.FormatFloat(p.Top+p.Height*(1-p.Y.frac(v)), 'f', 1, 64)
}

// YTicks are the y ticks with their pixel positions.
func (p plot) YTicks() []ytick {
	var out []ytick
	for _, t := range p.Y.Ticks {
		out = append(out, ytick{Y: strconv.FormatFloat(p.Top+p.Height*(1-t.Frac), 'f', 1, 64), Label: t.Label})
	}
	return out
}

// Bottom is the pixel position of the x axis; LabelY that of the x tick labels; TitleY that of the
// axis title.
func (p plot) Bottom() string { return strconv.FormatFloat(p.Top+p.Height, 'f', 1, 64) }
func (p plot) LabelY() string { return strconv.FormatFloat(p.Top+p.Height+16, 'f', 1, 64) }
func (p plot) TitleY() string { return strconv.FormatFloat(p.Top+p.Height+36, 'f', 1, 64) }
func (p plot) TopY() string   { return strconv.FormatFloat(p.Top, 'f', 1, 64) }

type ytick struct{ Y, Label string }

// point is a mark of an x–y chart.
type point struct {
	X, Y   string
	Title  string // the values, for the mark's tooltip and the chart's text alternative
	Single bool   // a value of one run, drawn hollow
	Why    string // why the rung is a single run, in words: "its sweep parse took longer than 1 s"
	Mark   bool   // drawn as a mark on a sparse chart, which otherwise marks no rung but its outcomes
}

// segment is a line between two marks.
type segment struct{ X1, Y1, X2, Y2 string }

// at returns the mark of (x, y) on the plot.
func (p plot) at(x, y float64, title string) point {
	return point{X: p.X.pct(x), Y: p.y(y), Title: title}
}

// line joins consecutive points.
func line(pts []point) []segment {
	var s []segment
	for i := 1; i < len(pts); i++ {
		s = append(s, segment{pts[i-1].X, pts[i-1].Y, pts[i].X, pts[i].Y})
	}
	return s
}

// guide is a labelled reference line across a plot: a slope or a cap.
type guide struct {
	Segment segment
	Label   string
	LabelX  string
	LabelY  string
}

// powerGuide is the line y = y0 · (x/x0)^k across the plot's x range, clipped to its y range by the
// SVG's overflow, labelled at its right end.
func (p plot) powerGuide(x0, y0, k float64, label string) guide {
	x1 := p.X.Max
	y1 := y0 * math.Pow(x1/x0, k)
	a, b := p.at(x0, y0, ""), p.at(x1, y1, "")
	// The label sits at the top of the plot, where the lines of a chart are not, so no line crosses it.
	ly := strconv.FormatFloat(p.Top+30, 'f', 1, 64)
	return guide{Segment: segment{a.X, a.Y, b.X, b.Y}, Label: label, LabelX: "99%", LabelY: ly}
}

// capGuide is a horizontal line at the value y.
func (p plot) capGuide(y float64, label string) guide {
	yy := p.y(y)
	return guide{Segment: segment{"0%", yy, "100%", yy}, Label: label, LabelX: "99%", LabelY: yy}
}

// percentLabel formats a fraction of the A/A limit or a confidence: 0.015 → "1.5%".
func percentLabel(f float64) string {
	return strings.TrimSuffix(strings.TrimRight(strconv.FormatFloat(f*100, 'f', 2, 64), "0"), ".") + "%"
}

// slopeText formats a fitted slope.
func slopeText(s *float64) string {
	if s == nil {
		return "–"
	}
	return fmt.Sprintf("%.2f", *s)
}
