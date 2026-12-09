package main

// The view model of the performance board's two pages (record 089, Decisions 3 and 4): what each
// section draws, built from a validated board.json. It formats and places values; every statistic,
// rank, tie, verdict, growth class, outcome and marker is taken from the board as it stands.

import (
	"fmt"
	"html/template"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ornew/zerosite/render"
	"github.com/syntaxir/bench/board"
)

// boardVersion is a verified board version: the pin that names it and the board it holds.
type boardVersion struct {
	Repository     string // https://github.com/<owner>/<name>
	Commit         string // the board commit, full SHA-1
	ManifestSHA256 string
	Board          *board.Board
}

// TreeURL is the board commit's tree on GitHub, ResultsURL its raw result files.
func (v *boardVersion) TreeURL() string    { return v.Repository + "/tree/" + v.Commit }
func (v *boardVersion) ResultsURL() string { return v.Repository + "/tree/" + v.Commit + "/results" }

// boardView is the data of both pages' templates.
type boardView struct {
	Version  *boardVersion // nil in a build without the board data
	Pin      benchPin      // the pin, for the frames' link to the board
	Entrants *entrantSet
	Root     string // relative URL of the site root from the page

	Run      *runView
	Contests []*contestGroup
	Headline *contestGroup // the group the page opens with: headlineOf
	Picker   *picker
	Coverage *coverageView
	Scaling  []*scalingCard
	Hostile  *hostileView
	Promise  *promiseView
	Latency  []*latencyCard
	Sizes    []*sizeCard
	Method   *methodView
	Grammars map[string]board.Grammar
}

// newBoardView builds the view of a verified board version.
func newBoardView(v *boardVersion) (*boardView, error) {
	b := v.Board
	view := &boardView{Version: v, Entrants: newEntrantSet(b), Grammars: map[string]board.Grammar{}}
	for _, g := range b.Grammars {
		view.Grammars[g.ID] = g
	}
	view.Run = newRunView(v)
	view.Contests = view.contests()
	view.Headline = headlineOf(view.Contests, b.Grammars)
	view.Picker = newPicker(view.Contests)
	view.Coverage = view.coverage()
	view.Scaling = view.scaling()
	view.Hostile = view.hostile()
	p, err := view.promise()
	if err != nil {
		return nil, err
	}
	view.Promise = p
	view.Latency = view.latency()
	view.Sizes = view.sizes()
	if view.Method, err = newMethodView(b); err != nil {
		return nil, err
	}
	return view, nil
}

// grammarName returns a grammar's display name.
func (v *boardView) grammarName(id string) string {
	if g, ok := v.Grammars[id]; ok {
		return g.Name
	}
	return id
}

// Run section.

type runView struct {
	BoardCommit, BoardShort, BoardURL, Manifest string
	SyntaxIR, SyntaxIRShort, SyntaxIRURL        string
	Harness, HarnessShort, HarnessURL           string
	Window                                      string
	Machine                                     board.Machine
	Memory                                      string
	Toolchains                                  board.Toolchain
	Env                                         []string
	Parts                                       []partView
	Rerun                                       string
	ResultsURL                                  string
}

type partView struct {
	Name, Rounds, AA string
	Timed            bool
}

func newRunView(v *boardVersion) *runView {
	r := v.Board.Run
	rv := &runView{
		BoardCommit: v.Commit, BoardShort: v.Commit[:12], BoardURL: v.TreeURL(), Manifest: v.ManifestSHA256,
		SyntaxIR: r.SyntaxIR.Commit, SyntaxIRShort: r.SyntaxIR.Commit[:12], SyntaxIRURL: r.SyntaxIR.Repository + "/commit/" + r.SyntaxIR.Commit,
		Harness: r.Harness.Commit, HarnessShort: r.Harness.Commit[:12], HarnessURL: r.Harness.Repository + "/commit/" + r.Harness.Commit,
		Window: r.WindowStart + " – " + r.WindowEnd, Machine: r.Machine, Toolchains: r.Toolchains, Env: r.Env,
		Rerun: r.Rerun, ResultsURL: v.ResultsURL(),
		Memory: groupThousands(strconv.FormatInt(r.Machine.MemoryBytes>>30, 10)) + " GiB",
	}
	for _, p := range r.Parts {
		pv := partView{Name: p.Name, Timed: p.Timed, Rounds: "–", AA: "–"}
		if p.Timed {
			pv.Rounds = strconv.Itoa(p.Rounds)
			pv.AA = fmt.Sprintf("%.3f", p.AAGeomean)
		}
		rv.Parts = append(rv.Parts, pv)
	}
	return rv
}

// Who is fastest.

// contestGroup is the leaderboard of one grammar and input: one card per output class on one shared
// throughput axis, the scatter of throughput against allocated bytes, and the detail tables.
type contestGroup struct {
	ID              string // "fastest-json-262144"
	Title           string // "JSON, 256 KB"
	Grammar         string // "JSON"
	GrammarKey      string // the grammar's id, for the picker
	Size            string // "256 KB"
	SizeKey         string // the input's bytes, for the picker
	Input           string
	Answer          string // the group's answer in words, from its ranked rows
	Axis            axis
	Cards           []*contestCard
	Scatter         *scatterChart
	ScatterVariants *scatterChart // the SyntaxIR variations, by variation
	Bytes           int64         // the input size, for choosing the headline
}

type contestCard struct {
	Class       string
	Ranks       string // what the bars measure and which way is better, the card's first line
	Description string // what the class checks, in details
	Rows        []*contestRow
	Top         *contestRow // the fastest ranked entrant of the class
	TopSyntaxIR *contestRow // the fastest ranked SyntaxIR entrant of the class
}

// RankedRows are the rows that carry a rank: the only bars of the card.
func (c *contestCard) RankedRows() []*contestRow {
	var out []*contestRow
	for _, r := range c.Rows {
		if r.Ranked {
			out = append(out, r)
		}
	}
	return out
}

// UnrankedRows are the rows without a rank: references, variants, noisy and failed measurements.
func (c *contestCard) UnrankedRows() []*contestRow {
	var out []*contestRow
	for _, r := range c.Rows {
		if !r.Ranked {
			out = append(out, r)
		}
	}
	return out
}

// contestRow is one entrant's bar and table row.
type contestRow struct {
	Entrant  *entrantView
	Status   string // "#1", "#2 (tie)", or why it has no rank
	Failure  string // why a measurement failed, beside its marker
	Ranked   bool
	Variant  bool // a labelled variant or reference row: drawn unranked beside the ranked rows
	Versus   string
	Through  cellValue
	Time     cellValue
	Alloc    cellValue
	Allocs   cellValue
	AA       string
	HasBar   bool
	Fastest  bool   // the first ranked row of its card: the only row with the "fastest" tag
	Width    string // the bar's end, a percentage of the axis
	Off      bool   // beyond the axis: drawn to the end, with the value in its tooltip
	Tip      string // the value with its interval, for the tooltip
	Checks   []*checkView // the conformance checks of the entrant on the grammar

	bps board.Value // the throughput that places the bar
}

func (v *boardView) contests() []*contestGroup {
	var groups []*contestGroup
	byKey := map[string]*contestGroup{}
	for _, c := range v.Version.Board.Leaderboard {
		key := fmt.Sprintf("%s-%d", c.Grammar, c.InputBytes)
		g := byKey[key]
		if g == nil {
			name := c.InputName
			if name == "" {
				name = inputSize(c.InputBytes)
			}
			g = &contestGroup{ID: "fastest-" + key, Title: v.grammarName(c.Grammar) + ", " + name,
				Grammar: v.grammarName(c.Grammar), GrammarKey: c.Grammar, Size: name, SizeKey: strconv.FormatInt(c.InputBytes, 10), Bytes: c.InputBytes, Input: name}
			byKey[key] = g
			groups = append(groups, g)
		}
		card := &contestCard{Class: classLabels[c.OutputClass], Ranks: "Megabytes of input per second, " + g.Title + ": longer is faster.", Description: classDescriptions[c.OutputClass]}
		for _, r := range c.Rows {
			row := v.contestRow(r)
			row.Checks = v.checksOf(c.Grammar, r.Entrant)
			card.Rows = append(card.Rows, row)
		}
		for _, row := range card.Rows {
			if row.Ranked {
				row.Fastest = true
				break
			}
		}
		g.Cards = append(g.Cards, card)
	}
	// One linear axis from 0 per grammar and input, shared by its cards (record 089, Decision 3).
	// Only the ranked rows set it: the unranked rows sit in collapsed details and must not move it.
	for _, g := range groups {
		max := 0.0
		for _, card := range g.Cards {
			for _, r := range card.Rows {
				if r.Ranked && r.bps.Value != nil {
					max = math.Max(max, *r.bps.Value)
				}
			}
		}
		g.Axis = linearAxis(max, unitMBps)
		for _, card := range g.Cards {
			for _, r := range card.Rows {
				r.place(g.Axis)
			}
		}
		key := g.GrammarKey + "-" + g.SizeKey
		g.Scatter = v.scatter(key, false)
		g.ScatterVariants = v.scatter(key, true)
	}
	for _, g := range groups {
		slices.SortStableFunc(g.Cards, func(a, b *contestCard) int {
			return slices.Index(classOrderLabels(), a.Class) - slices.Index(classOrderLabels(), b.Class)
		})
		g.summarise()
	}
	return groups
}

// picker is the leaderboard's two rows of choices: one chip per grammar and one per input size. Each
// chip names the group it opens first; board.js picks the group that has both the grammar and the size.
type picker struct {
	Grammars []pickChip
	Sizes    []pickChip
}

type pickChip struct {
	Label string
	Key   string
	Group string
}

// chipGrammars names each grammar's chip without the parenthesised detail after its name, which the
// caption above the table states once. A grammar keeps its full name where two grammars would share
// the short one.
func chipGrammars(groups []*contestGroup) map[string]string {
	fullOf := map[string]map[string]bool{}
	for _, g := range groups {
		short, _, _ := strings.Cut(g.Grammar, " (")
		if fullOf[short] == nil {
			fullOf[short] = map[string]bool{}
		}
		fullOf[short][g.Grammar] = true
	}
	label := map[string]string{}
	for _, g := range groups {
		short, _, _ := strings.Cut(g.Grammar, " (")
		if len(fullOf[short]) > 1 {
			label[g.GrammarKey] = g.Grammar
		} else {
			label[g.GrammarKey] = short
		}
	}
	return label
}

func newPicker(groups []*contestGroup) *picker {
	p := &picker{}
	chip := chipGrammars(groups)
	seenG, seenS := map[string]bool{}, map[string]bool{}
	for _, g := range groups {
		if !seenG[g.GrammarKey] {
			seenG[g.GrammarKey] = true
			p.Grammars = append(p.Grammars, pickChip{Label: chip[g.GrammarKey], Key: g.GrammarKey, Group: g.ID})
		}
		if !seenS[g.SizeKey] {
			seenS[g.SizeKey] = true
			p.Sizes = append(p.Sizes, pickChip{Label: g.Size, Key: g.SizeKey, Group: g.ID})
		}
	}
	return p
}

// classPhrases name an output class inside a sentence.
var classPhrases = map[string]string{
	"Matching only": "matching only",
	"Syntax tree":   "with a syntax tree",
	"Typed values":  "to typed values",
}

// summarise picks each card's fastest ranked entrant and fastest ranked SyntaxIR entrant, and states
// the group's answer from them. Only ranked rows count: a noisy or unranked row makes no claim.
func (g *contestGroup) summarise() {
	var phrases []string
	first := 0
	for _, c := range g.Cards {
		for _, r := range c.RankedRows() {
			if r.bps.Value == nil {
				continue
			}
			if c.Top == nil || *r.bps.Value > *c.Top.bps.Value {
				c.Top = r
			}
			if r.Entrant.Framework == "SyntaxIR" && (c.TopSyntaxIR == nil || *r.bps.Value > *c.TopSyntaxIR.bps.Value) {
				c.TopSyntaxIR = r
			}
		}
		if c.TopSyntaxIR == nil {
			continue
		}
		phrases = append(phrases, c.TopSyntaxIR.Through.Text+" "+classPhrases[c.Class])
		if strings.HasPrefix(c.TopSyntaxIR.Status, "#1") {
			first++
		}
	}
	if len(phrases) == 0 {
		g.Answer = "No SyntaxIR entrant has a ranked row for " + g.Title + "."
		return
	}
	g.Answer = fmt.Sprintf("On %s, the fastest SyntaxIR entrant parses at %s. SyntaxIR ranks first in %d of %d output classes.",
		g.Title, strings.Join(phrases, ", "), first, len(g.Cards))
}

func classOrderLabels() []string {
	var out []string
	for _, c := range classOrder {
		out = append(out, classLabels[c])
	}
	return out
}

// noControl stands for the A/A ratio of a timed value that did not run the control arm.
const noControl = "no control"

func (v *boardView) contestRow(r board.Row) *contestRow {
	e := v.Entrants.get(r.Entrant)
	row := &contestRow{
		Entrant: e, Versus: r.VersusFastest,
		Through: valueText(r.BytesPerSecond, unitMBps),
		Alloc:   valueText(r.AllocBytes, bytesUnitOf(r.AllocBytes)),
		Allocs:  valueText(r.Allocs, unitCount),
		AA:      "–",
		bps:     r.BytesPerSecond,
	}
	row.Time = valueText(r.TimeNs, durationUnitOf(r.TimeNs))
	if r.TimeNs.AA != nil {
		row.AA = fmt.Sprintf("%.3f", *r.TimeNs.AA)
	} else if r.TimeNs.Kind == board.KindTimed {
		// An unranked timed value outside the control's sample: neither a tie nor noisy.
		row.AA = noControl
	}
	if r.Rank != nil {
		row.Ranked = true
		row.Status = "#" + strconv.Itoa(*r.Rank)
		if r.Tie {
			row.Status += " (tie)"
		}
	} else {
		// A noisy timed value gets no rank even where the board names no reason for it: the
		// noise flag decides that the row makes no claim.
		why := r.Unranked
		if why == "" && r.TimeNs.Noisy {
			why = board.UnrankedNoisy
		}
		row.Status = unrankedLabels[why]
		if why == board.UnrankedReference && r.LeavesOut != "" {
			row.Status = "reference row, not ranked: " + r.LeavesOut
		}
		if why == board.UnrankedMarked {
			row.Status = markerLabel(r.TimeNs.Marker)
			row.Failure = r.Failure
		}
		row.Variant = true
	}
	return row
}

// place sets the bar's end on the axis. A value beyond the axis is drawn to its end and marked Off.
func (r *contestRow) place(a axis) {
	x := r.bps
	if x.Value == nil {
		return
	}
	r.HasBar = true
	if *x.Value > a.Max {
		r.Off = true
		r.Width = "100%"
	} else {
		r.Width = a.pct(*x.Value)
	}
	r.Tip = r.Through.Text
	if r.Through.Interval != "" {
		r.Tip += ", 95% interval of the median " + r.Through.Interval
	}
}

func durationUnitOf(x board.Value) unit {
	if x.Value == nil {
		return unitNs
	}
	return durationUnit(*x.Value)
}

func bytesUnitOf(x board.Value) unit {
	if x.Value == nil {
		return unitKB
	}
	return bytesUnit(*x.Value)
}

// scatterChart is throughput against allocated bytes, log–log, one mark per row with both values.
type scatterChart struct {
	Plot     plot
	Variants bool // the SyntaxIR variations, drawn apart from the default entrants
	Points   []scatterPoint
	Omitted  []string // entrants without both values, named under the chart
}

type scatterPoint struct {
	Entrant *entrantView
	Class   string // the output class, named in the mark's tooltip
	Shape   string // the language's mark: runtimeShape
	Label   string // the entrant's name, labelled beside the mark
	Anchor  string // "start", or "end" to keep a label near the right edge inside the plot
	DX      string
	point
}

// runtimeShape is the mark of a language or backend, the same in every chart and the legend: a
// circle for Go, a diamond for TypeScript, a square for C, a triangle for anything else. Colour
// tells the entrant apart, the shape its language.
func runtimeShape(runtime string) string {
	switch {
	case strings.HasPrefix(runtime, "Go"):
		return "go"
	case strings.HasPrefix(runtime, "TypeScript"):
		return "ts"
	case strings.HasPrefix(runtime, "C"):
		return "c"
	default:
		return "other"
	}
}

// directLabel names a line in a label column beside its plot. The name sits at LabelY, and a leader
// runs from the line's last point (X, Y) to it. Long is the entrant's name; Short the variation
// alone, for the narrow column of a phone.
type directLabel struct {
	X, Y, LabelY string
	Long, Short  string // the names, clipped to fit the column; Full is the whole name, for the tooltip
	Full         string
	ID           string // the entrant, whose colour the label takes like its line
	Colour       string // the entrant's colour class
}

// clip shortens a label to n characters, marking the cut.
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// A SyntaxIR entrant keeps its variation's label, which is already short ("VM, iterative"). Another
// tool's variation names a package and a function, "encoding/json, Unmarshal into any", so its short
// name is the package and the first word of the function: "json.Unmarshal".
func shortName(e *entrantView) string {
	if e.backend != "" {
		if e.Variation != "" {
			return e.Variation
		}
		return e.Name
	}
	if e.Variation == "" {
		return e.Framework
	}
	pkg, rest, found := strings.Cut(e.Variation, ", ")
	pkg = pkg[strings.LastIndex(pkg, "/")+1:]
	if !found {
		return pkg
	}
	op, _, _ := strings.Cut(rest, " ")
	return pkg + "." + op
}

// ShortName is shortName for the templates.
func (e *entrantView) ShortName() string { return shortName(e) }

// placeDirect stacks each entrant's name in a label column, in the order of the lines' ends, at
// least labelGap pixels apart. The column is outside the plot, so a label never sits on a line.
func placeDirect(ch *seriesChart) {
	const labelGap = 16.0
	type end struct {
		line *seriesLine
		x    string
		y    float64
	}
	var ends []end
	for _, sl := range ch.Series {
		if sl.Entrant == nil || len(sl.Points) == 0 {
			continue
		}
		last := sl.Points[len(sl.Points)-1]
		y, err := strconv.ParseFloat(last.Y, 64)
		if err != nil {
			continue
		}
		ends = append(ends, end{sl, last.X, y})
	}
	slices.SortStableFunc(ends, func(a, b end) int {
		switch {
		case a.y < b.y:
			return -1
		case a.y > b.y:
			return 1
		}
		return 0
	})
	ys := make([]float64, len(ends))
	for i, e := range ends {
		ys[i] = e.y
		if i > 0 && ys[i] < ys[i-1]+labelGap {
			ys[i] = ys[i-1] + labelGap
		}
	}
	// A column pushed past the bottom is stacked upwards from the bottom.
	if n := len(ys); n > 0 && ys[n-1] > ch.Plot.bottomEdge() {
		ys[n-1] = ch.Plot.bottomEdge()
		for i := n - 2; i >= 0; i-- {
			if ys[i] > ys[i+1]-labelGap {
				ys[i] = ys[i+1] - labelGap
			}
		}
	}
	for i, e := range ends {
		e.line.Direct = &directLabel{
			X: e.x, Y: strconv.FormatFloat(e.y, 'f', 1, 64), LabelY: strconv.FormatFloat(ys[i], 'f', 1, 64),
			Long: clip(e.line.Entrant.Name, 34), Short: clip(shortName(e.line.Entrant), 15), Full: e.line.Entrant.Name, ID: e.line.Entrant.ID, Colour: e.line.Entrant.Colour,
		}
	}
	ch.Direct = true
}

// scatter draws the rows of one grammar and size. The default chart draws each backend's default
// entrant; the variation chart draws the other SyntaxIR entrants. Both share one set of axes.
func (v *boardView) scatter(key string, variants bool) *scatterChart {
	var xs, ys span
	type mark struct {
		row   board.Row
		class board.OutputClass
	}
	var marks []mark
	var omitted []string
	for _, c := range v.Version.Board.Leaderboard {
		if fmt.Sprintf("%s-%d", c.Grammar, c.InputBytes) != key {
			continue
		}
		for _, r := range c.Rows {
			if r.AllocBytes.Value == nil || r.BytesPerSecond.Value == nil || *r.AllocBytes.Value <= 0 {
				e := v.Entrants.get(r.Entrant)
				omitted = append(omitted, e.Name+", "+e.Runtime)
				continue
			}
			xs.add(*r.AllocBytes.Value)
			ys.add(*r.BytesPerSecond.Value)
			marks = append(marks, mark{r, c.OutputClass})
		}
	}
	xmax := 1.0
	if xs.ok {
		xmax = xs.max
	}
	p := plot{X: xs.logAxisOf(bytesUnit(xmax)), Y: ys.logAxisOf(unitMBps), Top: plotTop, Height: plotHeight}
	s := &scatterChart{Plot: p, Omitted: omitted, Variants: variants}
	for _, m := range marks {
		e := v.Entrants.get(m.row.Entrant)
		if (variants && (e.backend == "" || e.Default)) || (!variants && !e.Default) {
			continue
		}
		cls := classLabels[m.class]
		title := fmt.Sprintf("%s (%s): %s, %s allocated", e.Name, cls, unitMBps.format(*m.row.BytesPerSecond.Value), fmtBytes(*m.row.AllocBytes.Value))
		sp := scatterPoint{Entrant: e, Class: cls, Shape: runtimeShape(e.Runtime), Label: clip(e.Name, 26), Anchor: "start", DX: "8", point: p.at(*m.row.AllocBytes.Value, *m.row.BytesPerSecond.Value, title)}
		if x, err := strconv.ParseFloat(strings.TrimSuffix(sp.X, "%"), 64); err == nil && x > 60 {
			sp.Anchor, sp.DX = "end", "-8"
		}
		s.Points = append(s.Points, sp)
	}
	return s
}

// Coverage.

type coverageView struct {
	Frameworks []board.Framework
	Rows       []coverageRow
	States     []coverageState
}

type coverageRow struct {
	Grammar string
	Cells   []coverageCell
}

type coverageCell struct {
	Framework string
	State     string // CSS class suffix
	Label     string
	Evidence  string // an https link to the evidence
	Note      string // evidence that is words, not a link
	LeavesOut string // of a reference cell: what its entrants leave out
	Checks    []*checkView
}

type coverageState struct{ State, Label string }

func (v *boardView) coverage() *coverageView {
	b := v.Version.Board
	cv := &coverageView{Frameworks: b.Frameworks}
	cell := map[[2]string]board.Coverage{}
	for _, c := range b.Coverage {
		cell[[2]string{c.Grammar, c.Framework}] = c
	}
	for _, g := range b.Grammars {
		row := coverageRow{Grammar: g.Name}
		for _, f := range b.Frameworks {
			c := cell[[2]string{g.ID, f.ID}]
			cc := coverageCell{Framework: f.Name, State: string(c.State), Label: coverageLabels[c.State]}
			if strings.HasPrefix(c.Evidence, "https://") {
				cc.Evidence = c.Evidence
			} else {
				cc.Note = c.Evidence
			}
			if c.State == board.CoverageReference {
				cc.LeavesOut = v.referenceText(g.ID, f.Name)
			}
			for _, ch := range c.Checks {
				cc.Checks = append(cc.Checks, v.checkView(ch))
			}
			row.Cells = append(row.Cells, cc)
		}
		cv.Rows = append(cv.Rows, row)
	}
	for _, s := range []board.CoverageState{board.CoverageEquivalent, board.CoverageUnchecked, board.CoverageReference, board.CoverageNotYetMeasured, board.CoverageNotWritten, board.CoverageNoEquivalent} {
		cv.States = append(cv.States, coverageState{string(s), coverageLabels[s]})
	}
	return cv
}

// Scaling.

type scalingCard struct {
	ID         string
	Grammar    string
	InputShape string
	Short      string // the input in a few words, for the card; InputShape in full
	Sources    []board.InputSource
	Charts     []*seriesChart // one per measure, throughput first
	Fits       []fitRow
	Absent     []absentSeries
	Compact    []fitRow // the throughput fits, for the compact doubling table
}

type absentSeries struct {
	Entrant *entrantView
	Marker  string
}

// seriesChart is a log–log chart of one measure against input size, one line per entrant.
type seriesChart struct {
	Sparse  bool // only the marks flagged Mark are drawn: the line marks its ends and its single runs
	Measure string
	Unit    string
	Plot    plot
	Series  []*seriesLine
	Guides  []guide
	Note    string
	Direct  bool // the lines are named at their ends, so the chart has no key list
}

type seriesLine struct {
	Entrant  *entrantView // nil for a line that is not an entrant's, such as a promise control
	Label    string
	Points   []point
	Segments []segment
	End      *endMark // where the line ends because the run did not complete
	Shape    string   // the language's mark of the points: runtimeShape
	Direct   *directLabel
	Apart    bool // the end is outside the line: an unexpected end, which no slope uses
	Doubling string
	Verdict  string
	VClass   string // the verdict's key, a CSS class suffix
	Single   bool
}

// endMark is the glyph at the end of a line whose last run did not complete.
type endMark struct {
	point
	Outcome string // CSS class suffix
	Icon    string
	Label   string
}

type fitRow struct {
	Entrant  *entrantView
	Measure  string
	Slope    string
	Noisy    bool
	Bound    string
	Verdict  string
	Doubling string
	Worst    string
	VClass   string
	Single   bool // the slope uses a value of one run
}

func (v *boardView) scaling() []*scalingCard {
	var cards []*scalingCard
	for _, sc := range v.Version.Board.Scaling {
		g := v.Grammars[sc.Grammar]
		card := &scalingCard{ID: "scaling-" + sc.Grammar, Grammar: g.Name, InputShape: g.InputShape, Short: fewWords(g.InputShape, 7), Sources: g.Sources}
		for _, m := range measureOrder {
			var xs, ys span
			type fitOf struct {
				e   *entrantView
				fit board.Fit
			}
			var fits []fitOf
			for _, s := range sc.Series {
				for _, f := range s.Fits {
					if f.Measure != m {
						continue
					}
					fits = append(fits, fitOf{v.Entrants.get(s.Entrant), f})
					for _, p := range f.Points {
						xs.add(float64(p.InputBytes))
						ys.addValue(p.Value)
					}
				}
			}
			// The table lists every fit; each chart draws its own entrants: the default entrant of each
			// backend, and then the SyntaxIR variations.
			for _, f := range fits {
				card.Fits = append(card.Fits, fitRow{
					Entrant: f.e, Measure: measureNames[m], Slope: slopeText(f.fit.Slope), Noisy: f.fit.SlopeNoisy,
					Bound: fmt.Sprintf("%.2f", f.fit.Bound), Verdict: verdictLabels[f.fit.Verdict], Doubling: f.fit.Doubling,
					Worst: worstText(f.fit), VClass: f.fit.Verdict, Single: f.fit.FromSingleRuns,
				})
			}
			if len(fits) == 0 {
				continue
			}
			for _, variants := range []bool{false, true} {
				var chartFits []fitOf
				for _, f := range fits {
					if (!variants && f.e.Default) || (variants && f.e.backend != "" && !f.e.Default) {
						chartFits = append(chartFits, f)
					}
				}
				if len(chartFits) == 0 {
					continue
				}
				ymax := 1.0
				if ys.ok {
					ymax = ys.max
				}
				u := measureUnit(m, ymax)
				p := plot{X: inputAxis(xs), Y: ys.logAxisOf(u), Top: plotTop, Height: plotHeight}
				ch := &seriesChart{Measure: measureNames[m], Unit: u.Name, Plot: p, Sparse: true}
				if variants {
					ch.Note = "SyntaxIR variations, by variation"
				}
				for _, f := range chartFits {
					sl := &seriesLine{Entrant: f.e, Shape: runtimeShape(f.e.Runtime), Label: f.e.Name, Doubling: f.fit.Doubling, Verdict: verdictLabels[f.fit.Verdict], VClass: f.fit.Verdict, Single: f.fit.FromSingleRuns}
					for _, pt := range f.fit.Points {
						if pt.Value.Value == nil {
							continue
						}
						title := fmt.Sprintf("%s at %s: %s", f.e.Name, inputSize(pt.InputBytes), u.format(*pt.Value.Value))
						if pt.Outcome != "" && pt.Outcome != board.OutcomeCompletes {
							title += ", " + endLabel(pt.Outcome, pt.Message)
						}
						mk := p.at(float64(pt.InputBytes), *pt.Value.Value, title)
						mk.Single = pt.Value.Kind == board.KindSingle
						if mk.Single {
							mk.Why = v.singleWhy(pt.Single)
						}
						sl.Points = append(sl.Points, mk)
						if pt.Outcome != "" && pt.Outcome != board.OutcomeCompletes {
							sl.End = &endMark{point: mk, Outcome: string(pt.Outcome), Icon: outcomeIcons[pt.Outcome], Label: endLabel(pt.Outcome, pt.Message)}
						}
					}
					// A point that ended unexpectedly is the series' last, and no slope uses it: it is
					// drawn labelled, apart from the line through the points the fit uses.
					fitted := sl.Points
					if sl.End != nil && sl.End.Outcome == string(board.OutcomeUnexpectedEnd) {
						fitted = fitted[:len(fitted)-1]
						sl.Apart = true
					}
					for i := range sl.Points {
						sl.Points[i].Mark = sl.Points[i].Single || i == len(sl.Points)-1
					}
					sl.Segments = line(fitted)
					ch.Series = append(ch.Series, sl)
				}
				// The bound of the verdict, drawn from the first point of the first line: for throughput
				// the slowest fall that still counts as proportional, n^(1−bound); for a cost, n^bound.
				if first := firstPoint(chartFits[0].fit); first != nil {
					k := chartFits[0].fit.Bound
					label := fmt.Sprintf("bound, slope %.2f", k)
					if m == board.MeasureThroughput {
						k = 1 - k
						label = fmt.Sprintf("slowest proportional fall (slope %.2f)", chartFits[0].fit.Bound)
					}
					ch.Guides = append(ch.Guides, p.powerGuide(float64(first.InputBytes), *first.Value.Value, k, label))
				}
				if m == board.MeasureThroughput {
					placeDirect(ch)
				}
				card.Charts = append(card.Charts, ch)
			}
		}
		for _, s := range sc.Series {
			if s.Marker != "" {
				card.Absent = append(card.Absent, absentSeries{v.Entrants.get(s.Entrant), markerLabel(s.Marker)})
			}
		}
		for _, f := range card.Fits {
			if f.Measure == measureNames[board.MeasureThroughput] {
				card.Compact = append(card.Compact, f)
			}
		}
		cards = append(cards, card)
	}
	return cards
}

func firstPoint(f board.Fit) *board.Point {
	for i := range f.Points {
		if f.Points[i].Value.Value != nil {
			return &f.Points[i]
		}
	}
	return nil
}

func worstText(f board.Fit) string {
	if f.WorstDoubling == nil {
		return "–"
	}
	return fmt.Sprintf("%.2f× from %s", *f.WorstDoubling, inputSize(f.WorstDoublingFromBytes))
}

// inputAxis is the logarithmic axis of input sizes, labelled in binary units.
func inputAxis(xs span) axis {
	a := xs.logAxisOf(unitB)
	if !xs.ok {
		return a
	}
	// Ticks at the powers of two that the ladders double through, at most eight.
	lo := math.Floor(math.Log2(xs.min))
	hi := math.Ceil(math.Log2(xs.max))
	if hi <= lo {
		hi = lo + 1
	}
	a = axis{Log: true, Min: math.Pow(2, lo), Max: math.Pow(2, hi), Unit: unitB}
	step := math.Max(1, math.Ceil((hi-lo)/8))
	for e := lo; e <= hi; e += step {
		x := math.Pow(2, e)
		a.Ticks = append(a.Ticks, tick{Pos: a.pct(x), Frac: a.frac(x), Label: inputSize(int64(x)), Alt: int(e-lo)%2 == 1})
	}
	return a
}

// Latency.

type latencyCard struct {
	Kind, Title, Question, Unit string
	Axis                        axis
	Rows                        []*latencyRow
}

type latencyRow struct {
	Entrant  *entrantView
	Label    string // grammar, input or document, edit kind
	Median   cellValue
	P99      cellValue
	HasMed   bool
	MedPos   string
	HasP99   bool
	P99Pos   string
	Full     bool
	Original board.Latency
}

func (v *boardView) latency() []*latencyCard {
	var cards []*latencyCard
	for _, k := range latencyKinds {
		card := &latencyCard{Kind: k.Kind, Title: k.Title, Question: k.Question, Unit: k.Unit.Name}
		var s span
		for _, l := range v.Version.Board.Latency {
			if l.Kind != k.Kind {
				continue
			}
			s.addValue(l.MedianNs)
			s.addValue(l.P99Ns)
			label := v.grammarName(l.Grammar)
			switch {
			case l.Kind == "edit":
				label += fmt.Sprintf(", %s lines, %s edit", groupThousands(strconv.Itoa(l.DocumentLines)), strings.ReplaceAll(l.EditKind, "-", " "))
			case l.InputBytes > 0:
				label += ", " + inputSize(l.InputBytes)
			}
			card.Rows = append(card.Rows, &latencyRow{Entrant: v.Entrants.get(l.Entrant), Label: label, Median: valueText(l.MedianNs, k.Unit), P99: valueText(l.P99Ns, k.Unit), Full: l.FullReparse, Original: l})
		}
		card.Axis = s.logAxisOf(k.Unit)
		for _, r := range card.Rows {
			if x := r.Original.MedianNs.Value; x != nil {
				r.HasMed, r.MedPos = true, card.Axis.pct(*x)
			}
			if x := r.Original.P99Ns.Value; x != nil {
				r.HasP99, r.P99Pos = true, card.Axis.pct(*x)
			}
		}
		cards = append(cards, card)
	}
	return cards
}

// Sizes.

type sizeCard struct {
	Title, Unit string
	Axis        axis
	Rows        []*sizeRow
}

type sizeRow struct {
	Entrant *entrantView
	Grammar string
	Value   cellValue
	Has     bool
	Pos     string
}

func (v *boardView) sizes() []*sizeCard {
	kinds := []struct {
		title string
		u     unit
		get   func(board.Size) board.Value
	}{
		{"Generated source", unitKB, func(s board.Size) board.Value { return s.GeneratedSourceBytes }},
		{"Program size", unitMB, func(s board.Size) board.Value { return s.ProgramBytes }},
		{"Gzipped TypeScript", unitKB, func(s board.Size) board.Value { return s.GzipBytes }},
	}
	var cards []*sizeCard
	for _, k := range kinds {
		card := &sizeCard{Title: k.title, Unit: k.u.Name}
		var s span
		for _, sz := range v.Version.Board.Sizes {
			s.addValue(k.get(sz))
		}
		card.Axis = s.logAxisOf(k.u)
		for _, sz := range v.Version.Board.Sizes {
			x := k.get(sz)
			r := &sizeRow{Entrant: v.Entrants.get(sz.Entrant), Grammar: v.grammarName(sz.Grammar), Value: valueText(x, k.u)}
			if x.Value != nil {
				r.Has, r.Pos = true, card.Axis.pct(*x.Value)
			}
			card.Rows = append(card.Rows, r)
		}
		cards = append(cards, card)
	}
	return cards
}

// Method.

type methodView struct {
	Rounds         template.HTML // the continuation rule, as the board states it
	SingleAbove    string        // the longest parse of a hostile run that is timed: "1 s"
	SingleBelow    string        // the shortest parse of a hostile run that is timed: "10 ms"
	PeakMemory     template.HTML // what a peak-memory value covers, as the board states it
	Runs           template.HTML // what a run times, as the board states it
	WarmPeak       string        // the largest sweep peak of a scaling rung that is timed: "2 GB"
	Confidence     string
	AALimit        string
	Bounds         []methodBound
	EditBound      string
	ComplexityBand string
}

type methodBound struct{ Measure, Bound string }

func newMethodView(b *board.Board) (*methodView, error) {
	m := b.Method
	rounds, err := markdownHTML(m.Rounds)
	if err != nil {
		return nil, fmt.Errorf("board.json: the rounds rule: %w", err)
	}
	peak, err := markdownHTML(m.PeakMemory)
	if err != nil {
		return nil, fmt.Errorf("board.json: the peak-memory statement: %w", err)
	}
	runs, err := markdownHTML(m.Runs)
	if err != nil {
		return nil, fmt.Errorf("board.json: the statement of what a run times: %w", err)
	}
	mv := &methodView{Rounds: rounds, PeakMemory: peak, Runs: runs, WarmPeak: fmtBytes(float64(m.WarmPeakBytes)), SingleAbove: compactDuration(float64(m.SingleAboveNs)), SingleBelow: compactDuration(float64(m.SingleBelowNs)), Confidence: percentLabel(m.Confidence), AALimit: percentLabel(m.AALimit),
		EditBound: fmt.Sprintf("%.2f", m.EditBound), ComplexityBand: fmt.Sprintf("%.3g", m.ComplexityBand)}
	for _, k := range measureOrder {
		if x, ok := m.Bounds[k]; ok {
			mv.Bounds = append(mv.Bounds, methodBound{measureNames[k], fmt.Sprintf("%.2f", x)})
		}
	}
	return mv, nil
}

// markdownHTML renders a Markdown fragment of the board, such as the quoted proof status.
func markdownHTML(src string) (template.HTML, error) {
	d := render.Parse([]byte(src), render.Options{})
	body, err := d.Render(nil)
	if err != nil {
		return "", err
	}
	return template.HTML(body), nil
}

// boardLink matches the target of an inline Markdown link.
var boardLink = regexp.MustCompile(`\]\(([^)\s]+)\)`)

// markdownLinksAt renders a Markdown fragment whose relative links name files of the repository at
// the commit of base, a page of the pinned SyntaxIR commit: each relative target becomes an absolute
// link to that page, so the board names its own sources and the link check never sees a path of the
// site. Absolute targets are kept.
func markdownLinksAt(src, base string) (template.HTML, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("the base of the links %q: %w", base, err)
	}
	src = boardLink.ReplaceAllStringFunc(src, func(m string) string {
		target := boardLink.FindStringSubmatch(m)[1]
		ref, err := url.Parse(target)
		if err != nil || ref.IsAbs() {
			return m
		}
		return "](" + u.ResolveReference(ref).String() + ")"
	})
	return markdownHTML(src)
}

// singleWhy says, in words with the method's limits, why a rung is its sweep's single run, or ""
// when the board gives no reason.
func (v *boardView) singleWhy(r board.SingleReason) string {
	m := v.Version.Board.Method
	switch r {
	case board.SingleEnded:
		return "the run did not complete"
	case board.SingleSlow:
		return "its sweep parse took longer than " + compactDuration(float64(m.SingleAboveNs))
	case board.SingleFast:
		return "its sweep parse took less than " + compactDuration(float64(m.SingleBelowNs))
	case board.SingleTimedFailed:
		return "its timed run failed on its try and its retry, although the sweep run completed"
	case board.SingleWarmPeak:
		return "its sweep peak was above " + fmtBytes(float64(m.WarmPeakBytes)) + ", half the memory cap, which warm repeats could pass"
	}
	return ""
}

// fewWords shortens text to its first n words, marking the cut; the full text stays in the page.
func fewWords(s string, n int) string {
	w := strings.Fields(s)
	if len(w) <= n {
		return s
	}
	return strings.Join(w[:n], " ") + "…"
}

// headlineOf picks the group the page opens with: the first grammar of the board, in the board's
// order, that has a group, at its largest input. The first grammar of the bench is its headline
// grammar, and its largest input is the size the answer reports.
func headlineOf(groups []*contestGroup, grammars []board.Grammar) *contestGroup {
	for _, gr := range grammars {
		var best *contestGroup
		for _, g := range groups {
			if g.GrammarKey == gr.ID && (best == nil || g.Bytes > best.Bytes) {
				best = g
			}
		}
		if best != nil {
			return best
		}
	}
	if len(groups) > 0 {
		return groups[0]
	}
	return nil
}
