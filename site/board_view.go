package main

// The view model of the performance board's two pages (record 089, Decisions 3 and 4): what each
// section draws, built from a validated board.json. It formats and places values; every statistic,
// rank, tie, verdict, growth class, outcome and marker is taken from the board as it stands.

import (
	"cmp"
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

	Run       *runView
	Contests  []*contestGroup
	Headline  *contestGroup // the group the page opens with: headlineOf
	Hero      answer        // the page's opening answer
	Picker    *picker
	Coverage  *coverageView
	Scaling   []*scalingCard
	Hostile   *hostileView
	Promise   *promiseView
	Latency   []*latencyCard
	SizeTable *sizeTable
	Method    *methodView
	Grammars  map[string]board.Grammar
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
	view.Hero = view.hero()
	view.Coverage = view.coverage()
	view.Scaling = view.scaling()
	view.Hostile = view.hostile()
	p, err := view.promise()
	if err != nil {
		return nil, err
	}
	view.Promise = p
	view.Latency = view.latency()
	view.SizeTable = view.sizeTable()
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
	Go                                          string // the Go version without its "go" prefix: "1.27.4"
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
		Rerun: r.Rerun, ResultsURL: v.ResultsURL(), Go: strings.TrimPrefix(r.Toolchains.Go, "go"),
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
	Lead            answer // the answer, its figures marked for the display face
	Axis            axis
	SyntaxIRAxis    axis // the axis of the SyntaxIR-only view: every SyntaxIR row of the group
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

	// The rows as the card draws them: Main is the chart, SyntaxIR's default entrant, the winner and
	// the other tools' ranked rows; Backends are SyntaxIR's other backends and variants, drawn in the
	// SyntaxIR-only view; Others are the other tools' rows without a rank. Rows keeps the data's order.
	Main, Backends, Others []*contestRow
	// SyntaxIRView is SyntaxIR's default entrant and then its other backends and variants, each placed
	// on the group's SyntaxIR-only axis.
	SyntaxIRView []*contestRow
}

// answerPart is a piece of an answer sentence: words, or a figure set in the display face.
type answerPart struct {
	Text   string
	Figure bool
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
	Entrant *entrantView
	Status  string // "#1", "#2 (tie)", or why it has no rank
	Failure string // why a measurement failed, beside its marker
	Ranked  bool
	Variant bool // a labelled variant or reference row: drawn unranked beside the ranked rows
	Versus  string
	Through cellValue
	Time    cellValue
	Alloc   cellValue
	Allocs  cellValue
	AA      string
	HasBar  bool
	Fastest bool         // the first ranked row of its card
	Winner  bool         // ranked first, alone or tied: the chart's winner
	Tone    string       // the row's tone class: the entrant's, or toneWinner for a winner of another tool
	Lead    bool         // set in bold: SyntaxIR's default entrant or a winner
	Width   string       // the bar's end, a percentage of the axis
	Off     bool         // beyond the axis: drawn to the end, with the value in its tooltip
	Tip     string       // the value with its interval, for the tooltip
	Num     string       // the throughput without its unit, which the axis states once
	Checks  []*checkView // the conformance checks of the entrant on the grammar

	bps   board.Value // the throughput that places the bar
	alloc board.Value // the allocated bytes that place the row on the scatter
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
		smax := 0.0
		for _, card := range g.Cards {
			card.split()
			for _, r := range append(card.Main, card.Backends...) {
				if r.Entrant.SyntaxIR && r.bps.Value != nil {
					smax = math.Max(smax, *r.bps.Value)
				}
			}
		}
		g.SyntaxIRAxis = linearAxis(smax, unitMBps)
		for _, card := range g.Cards {
			if f := card.Focus(); f != nil {
				card.SyntaxIRView = append(card.SyntaxIRView, f)
			}
			card.SyntaxIRView = append(card.SyntaxIRView, card.Backends...)
			for i, r := range card.SyntaxIRView {
				cp := *r
				cp.place(g.SyntaxIRAxis)
				card.SyntaxIRView[i] = &cp
			}
		}
		var main, sx []*contestRow
		for _, card := range g.Cards {
			main = append(main, card.Main...)
			sx = append(sx, card.SyntaxIRView...)
		}
		g.Scatter = scatter(main, false)
		g.ScatterVariants = scatter(sx, true)
	}
	for _, g := range groups {
		slices.SortStableFunc(g.Cards, func(a, b *contestCard) int {
			return slices.Index(classOrderLabels(), a.Class) - slices.Index(classOrderLabels(), b.Class)
		})
		g.summarise()
	}
	return groups
}

// split sorts a card's rows into its chart, its SyntaxIR-only view and its unranked rows, and gives
// each its tone. A winner is any row ranked first, so tied winners are all set in bold.
func (c *contestCard) split() {
	for _, r := range c.Rows {
		r.Winner = r.Ranked && strings.HasPrefix(r.Status, "#1")
		r.Tone = r.Entrant.Colour
		r.Lead = r.Entrant.Focus || r.Winner
		switch {
		case r.Entrant.Focus:
			c.Main = append(c.Main, r)
		case r.Winner:
			if !r.Entrant.SyntaxIR {
				r.Tone = toneWinner
			}
			c.Main = append(c.Main, r)
		case r.Entrant.SyntaxIR:
			c.Backends = append(c.Backends, r)
		case r.Ranked:
			c.Main = append(c.Main, r)
		default:
			c.Others = append(c.Others, r)
		}
	}
}

// Focus is SyntaxIR's default entrant's row of the card, or nil.
func (c *contestCard) Focus() *contestRow {
	for _, r := range c.Main {
		if r.Entrant.Focus {
			return r
		}
	}
	return nil
}

// OnlySyntaxIR reports whether no other tool has a ranked row in the card: its chart is then
// SyntaxIR's default entrant alone, and the SyntaxIR-only view opens with it.
func (c *contestCard) OnlySyntaxIR() bool {
	for _, r := range c.Rows {
		if r.Ranked && !r.Entrant.SyntaxIR {
			return false
		}
	}
	return true
}

// picker is the leaderboard's two rows of choices: one chip per grammar, and one per input of each
// grammar. A grammar's chip names the group it opens first, an input's chip its own group; board.js
// shows the input chips of the chosen grammar.
type picker struct {
	Grammars []pickChip
	Sizes    []pickChip
}

type pickChip struct {
	Label   string
	Key     string
	Grammar string // of an input's chip: its grammar's key
	Group   string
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
	seen := map[string]bool{}
	for _, g := range groups {
		if !seen[g.GrammarKey] {
			seen[g.GrammarKey] = true
			p.Grammars = append(p.Grammars, pickChip{Label: chip[g.GrammarKey], Key: g.GrammarKey, Group: g.ID})
		}
		p.Sizes = append(p.Sizes, pickChip{Label: g.sizeLabel(), Key: g.SizeKey, Grammar: g.GrammarKey, Group: g.ID})
	}
	return p
}

// classVerbs say what SyntaxIR does in an output class.
var classVerbs = map[string]string{
	"Matching only": "matches the input",
	"Syntax tree":   "builds a syntax tree",
	"Typed values":  "builds typed values",
}

// classNouns name an output class's result inside a sentence.
var classNouns = map[string]string{
	"Matching only": "matching",
	"Syntax tree":   "syntax-tree",
	"Typed values":  "typed-values",
}

// summarise picks each card's fastest ranked entrant and fastest ranked SyntaxIR entrant, and states
// the group's answer: per class, what SyntaxIR's default entrant reaches and who is fastest. Only
// ranked rows make a claim: a noisy or unranked row of SyntaxIR is said to make none.
func (g *contestGroup) summarise() {
	for _, c := range g.Cards {
		for _, r := range c.RankedRows() {
			if r.bps.Value == nil {
				continue
			}
			if c.Top == nil || *r.bps.Value > *c.Top.bps.Value {
				c.Top = r
			}
			if r.Entrant.SyntaxIR && (c.TopSyntaxIR == nil || *r.bps.Value > *c.TopSyntaxIR.bps.Value) {
				c.TopSyntaxIR = r
			}
		}
	}
	var a answer
	a.say("On "+g.Context()+": ", false)
	said := false
	for _, c := range g.Cards {
		if len(c.Rows) == 0 {
			continue
		}
		if said {
			a.say(" ", false)
		}
		c.sentence(&a)
		said = true
	}
	if !said {
		a = answer{{Text: "No SyntaxIR entrant has a ranked row for " + g.Title + "."}}
	}
	g.Lead = a
	g.Answer = a.String()
}

// answer is a sentence being written: words, and figures set apart.
type answer []answerPart

func (a *answer) say(text string, figure bool) {
	if n := len(*a); n > 0 && !figure && !(*a)[n-1].Figure {
		(*a)[n-1].Text += text
		return
	}
	*a = append(*a, answerPart{text, figure})
}

// String is the sentence in plain words.
func (a answer) String() string {
	var b strings.Builder
	for _, p := range a {
		b.WriteString(p.Text)
	}
	return b.String()
}

// winners are the card's rows ranked first, more than one when they are tied.
func (c *contestCard) winners() []*contestRow {
	var out []*contestRow
	for _, r := range c.Rows {
		if r.Winner {
			out = append(out, r)
		}
	}
	return out
}

// sentence states what SyntaxIR's default entrant reaches in the card's class and who is fastest.
// Only ranked rows make a claim: a noisy or unranked row of SyntaxIR is said to make none.
func (c *contestCard) sentence(a *answer) {
	focus := c.Focus()
	winners := c.winners()
	switch {
	case focus != nil && focus.Ranked && focus.HasBar:
		a.say("SyntaxIR "+classVerbs[c.Class]+" at ", false)
		a.say(focus.Through.Text, true)
		switch {
		case focus.Winner && len(winners) > 1:
			var others []string
			for _, w := range winners {
				if w != focus {
					others = append(others, w.Entrant.Label())
				}
			}
			a.say(", tied for fastest with "+strings.Join(others, " and ")+".", false)
		case focus.Winner && c.OnlySyntaxIR():
			a.say(", the fastest of its "+classNouns[c.Class]+" backends; no other tool is ranked here.", false)
		case focus.Winner:
			a.say(", the fastest of "+strconv.Itoa(c.tools())+" tools.", false)
		case len(winners) > 0:
			a.say("; "+winners[0].Entrant.Label()+" is fastest at ", false)
			a.say(winners[0].Through.Text, true)
			a.say(".", false)
		default:
			a.say(".", false)
		}
	case focus != nil:
		a.say("SyntaxIR's "+classNouns[c.Class]+" time here is "+focus.Status+", so it makes no claim.", false)
		if len(winners) > 0 {
			a.say(" "+winners[0].Entrant.Label()+" is fastest at ", false)
			a.say(winners[0].Through.Text, true)
			a.say(".", false)
		}
	case len(winners) > 0:
		a.say(winners[0].Entrant.Label()+" is fastest "+classPhrases[c.Class]+" at ", false)
		a.say(winners[0].Through.Text, true)
		a.say(".", false)
	}
}

// hero is the page's opening answer: the headline group's first class, and then, over every grammar
// and input of that class where another tool is ranked beside SyntaxIR's default entrant, on how many
// SyntaxIR is fastest, with the grammars compared named.
func (v *boardView) hero() answer {
	g := v.Headline
	if g == nil || len(g.Cards) == 0 {
		return nil
	}
	first := g.Cards[0]
	// The inputs where SyntaxIR's default entrant and another tool both have a ranked row in the
	// headline's class: the inputs the claim is made on.
	type entry struct {
		group *contestGroup
		card  *contestCard
		focus *contestRow
	}
	var compared []entry
	others := false
	for _, o := range v.Contests {
		for _, c := range o.Cards {
			focus := c.Focus()
			if c.Class != first.Class || c.OnlySyntaxIR() || focus == nil || !focus.Ranked || focus.bps.Value == nil {
				continue
			}
			compared = append(compared, entry{o, c, focus})
			others = others || o != g
		}
	}
	var a answer
	// Only the headline input is compared: its own answer is the page's answer.
	if !others {
		a.say("On "+g.Context()+": ", false)
		first.sentence(&a)
		return a
	}
	doing := classDoing[first.Class]
	var won, lost []entry
	for _, e := range compared {
		if e.focus.Winner {
			won = append(won, e)
		} else {
			lost = append(lost, e)
		}
	}
	names := func(es []entry) string {
		var s []string
		for _, e := range es {
			s = append(s, e.group.Context())
		}
		return joinWords(s)
	}
	switch {
	case len(lost) == 0:
		a.say("SyntaxIR is the fastest at "+doing+" on every input where another tool is ranked: "+names(won)+".", false)
		return a
	case len(won) == 0:
		a.say("SyntaxIR is not yet the fastest at "+doing+" on any input where another tool is ranked.", false)
	default:
		a.say("SyntaxIR is the fastest at "+doing+" on "+names(won)+", where another tool is ranked; it is behind on "+names(lost)+".", false)
		return a
	}
	// No win: the closest loss, where SyntaxIR reaches the largest share of the winner's speed.
	// Its figures are left to the Fastest section when that section opens on it.
	share := func(e entry) float64 {
		w := e.card.winners()
		if len(w) == 0 || w[0].bps.Value == nil || *w[0].bps.Value == 0 {
			return 0
		}
		return *e.focus.bps.Value / *w[0].bps.Value
	}
	closest := lost[0]
	for _, e := range lost[1:] {
		if share(e) > share(closest) {
			closest = e
		}
	}
	w := closest.card.winners()
	if len(w) == 0 {
		return a
	}
	a.say(" It comes closest on "+closest.group.Context()+", where "+w[0].Entrant.Label()+" is faster", false)
	if closest.group != g {
		a.say(", at ", false)
		a.say(w[0].Through.Text, true)
		a.say(" against ", false)
		a.say(closest.focus.Through.Text, true)
	}
	a.say(".", false)
	return a
}

// classDoing name the work of an output class after "the fastest at".
var classDoing = map[string]string{
	"Matching only": "matching",
	"Syntax tree":   "building a syntax tree",
	"Typed values":  "building typed values",
}

// joinWords joins names as a sentence lists them: "A", "A and B", "A, B and C".
func joinWords(s []string) string {
	switch len(s) {
	case 0:
		return ""
	case 1:
		return s[0]
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}

// classPhrases name an output class inside a sentence.
var classPhrases = map[string]string{
	"Matching only": "matching only",
	"Syntax tree":   "with a syntax tree",
	"Typed values":  "to typed values",
}

// Context names the grammar and input of the group in a few words: the input's name when it names
// the grammar ("JSON document, 256 KB"), else the grammar and the input.
func (g *contestGroup) Context() string {
	short, _, _ := strings.Cut(g.Grammar, " (")
	if strings.Contains(strings.ToLower(g.Input), strings.ToLower(short)) {
		return g.Input
	}
	return g.Grammar + ", " + g.Input
}

// sizeLabel names the input in the size picker without what the grammar picker already says: the
// input's name after its first part ("256 KB" of "JSON document, 256 KB"), or the whole name.
func (g *contestGroup) sizeLabel() string {
	if _, rest, ok := strings.Cut(g.Input, ", "); ok {
		return rest
	}
	return g.Input
}

// tools counts the frameworks with a ranked row in the card.
func (c *contestCard) tools() int {
	seen := map[string]bool{}
	for _, r := range c.Rows {
		if r.Ranked {
			seen[r.Entrant.Framework] = true
		}
	}
	return len(seen)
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
		alloc:   r.AllocBytes,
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
	r.Tip = r.Entrant.Name + ", " + r.Entrant.Runtime + ": " + r.Through.Text
	r.Num = strings.TrimSuffix(r.Through.Text, " "+unitMBps.Name)
	if r.Through.Interval != "" {
		r.Tip += ", 95% interval of the median " + r.Through.Interval
	}
	if r.Through.Noisy {
		r.Tip += "; noisy: beyond the A/A limit, so it makes no claim"
	}
	if !r.Ranked {
		r.Tip += "; " + r.Status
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
	Tone    string // the row's tone class
	Lead    bool   // set in bold: SyntaxIR's default entrant or a winner
	alloc   string // the allocated bytes, for the answer
	Class   string // the output class, named in the mark's tooltip
	Shape   string // the language's mark: runtimeShape
	// Labelled points (SyntaxIR's default entrant and the winner) are named in the label column
	// beside the plot, at LabelY, with a leader line from the mark; the others are named in their
	// tooltip and the table only, so that no label covers a mark.
	Labelled    bool
	Long, Short string // the name, clipped to fit the column
	ShortClass  string // on narrow screens, the output class on a second line when two share the chart
	LabelY      string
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
	Colour       string // the entrant's tone class
	Identity     string // the entrant's identity colour class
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

// Label names an entrant on a chart's row and in an answer: SyntaxIR's entrants by their variation
// ("SyntaxIR VM, iterative"), with the runtime when it is not Go; another tool's by the call a Go
// programmer writes ("json.Unmarshal"), or its own name. Name is the full name, for the tooltip.
func (e *entrantView) Label() string {
	if e.SyntaxIR {
		s := "SyntaxIR " + e.Variation
		if lang, _, _ := strings.Cut(e.Runtime, " "); lang != "Go" {
			s += " (" + lang + ")"
		}
		return s
	}
	if e.Variation == "" {
		return e.Framework
	}
	pkg, rest, found := strings.Cut(e.Variation, ", ")
	if !found || rest == "" || rest[0] < 'A' || rest[0] > 'Z' {
		if found {
			return pkg
		}
		return e.Variation
	}
	op, _, _ := strings.Cut(rest, " ")
	return pkg[strings.LastIndex(pkg, "/")+1:] + "." + op
}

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
			Long: clip(e.line.Entrant.Label(), 34), Short: clip(e.line.Entrant.Label(), 18), Full: e.line.Entrant.Name, ID: e.line.Entrant.ID, Colour: e.line.Entrant.Colour, Identity: e.line.Entrant.Identity,
		}
	}
	ch.Direct = true
}

// scatter draws throughput against allocated bytes for the rows of a view of one grammar and input:
// the chart's rows, or the SyntaxIR-only view's. Its axes fit the rows it draws. A row without both
// values is named under it. Labels that would overlap a label above them move down.
func scatter(rows []*contestRow, variants bool) *scatterChart {
	var xs, ys span
	var drawn []*contestRow
	var omitted []string
	for _, r := range rows {
		if r.alloc.Value == nil || r.bps.Value == nil || *r.alloc.Value <= 0 {
			if r.bps.Value != nil {
				omitted = append(omitted, r.Entrant.Label())
			}
			continue
		}
		xs.add(*r.alloc.Value)
		ys.add(*r.bps.Value)
		drawn = append(drawn, r)
	}
	xmax := 1.0
	if xs.ok {
		xmax = xs.max
	}
	p := plot{X: xs.logAxisOf(bytesUnit(xmax)), Y: ys.logAxisOf(unitMBps), Top: plotTop, Height: plotHeight}
	s := &scatterChart{Plot: p, Omitted: omitted, Variants: variants}
	classes := map[string]bool{}
	for _, r := range drawn {
		classes[r.Entrant.Class] = true
	}
	for _, r := range drawn {
		e := r.Entrant
		title := fmt.Sprintf("%s, %s (%s): %s, %s allocated", e.Name, e.Runtime, e.Class, unitMBps.format(*r.bps.Value), fmtBytes(*r.alloc.Value))
		sp := scatterPoint{Entrant: e, Tone: r.Tone, Lead: r.Lead, alloc: fmtBytes(*r.alloc.Value), Class: e.Class, Shape: runtimeShape(e.Runtime), point: p.at(*r.alloc.Value, *r.bps.Value, title)}
		sp.Labelled = e.Focus || r.Tone == toneWinner
		sp.Long, sp.Short = clip(e.Label(), 30), clip(e.Label(), 18)
		if len(classes) > 1 {
			// Two classes share the chart: each name says its class.
			sp.Long = clip(e.Label(), 24) + " (" + strings.ToLower(e.Class) + ")"
			sp.ShortClass = strings.ToLower(e.Class)
		}
		s.Points = append(s.Points, sp)
	}
	// The labels stack in the column in the order of their marks' heights, at least a line apart, and
	// a stack pushed past the bottom goes up from it.
	lineGap := 16.0
	if len(classes) > 1 {
		lineGap = 30 // a narrow screen sets the class on a second line
	}
	var labelled []*scatterPoint
	for i := range s.Points {
		if s.Points[i].Labelled {
			labelled = append(labelled, &s.Points[i])
		}
	}
	yOf := func(pt *scatterPoint) float64 { y, _ := strconv.ParseFloat(pt.Y, 64); return y }
	slices.SortStableFunc(labelled, func(a, b *scatterPoint) int { return cmp.Compare(yOf(a), yOf(b)) })
	at := make([]float64, len(labelled))
	for i, pt := range labelled {
		at[i] = yOf(pt)
		if i > 0 && at[i] < at[i-1]+lineGap {
			at[i] = at[i-1] + lineGap
		}
	}
	if n := len(at); n > 0 && at[n-1] > p.bottomEdge() {
		at[n-1] = p.bottomEdge()
		for i := n - 2; i >= 0; i-- {
			if at[i] > at[i+1]-lineGap {
				at[i] = at[i+1] - lineGap
			}
		}
	}
	for i, pt := range labelled {
		pt.LabelY = strconv.FormatFloat(at[i], 'f', 1, 64)
	}
	return s
}

// Answer states the allocations of the scatter's SyntaxIR default entrant and its winner, or nil.
func (s *scatterChart) Answer() answer {
	var focus, win *scatterPoint
	for i := range s.Points {
		pt := &s.Points[i]
		if pt.Entrant.Focus && focus == nil {
			focus = pt
		}
		if pt.Tone == toneWinner && win == nil {
			win = pt
		}
	}
	if focus == nil {
		return nil
	}
	var a answer
	a.say(focus.Entrant.Label()+" allocates ", false)
	a.say(focus.alloc, true)
	a.say(" per parse", false)
	if win != nil {
		a.say("; "+win.Entrant.Label()+" allocates ", false)
		a.say(win.alloc, true)
	}
	a.say(". Up is faster, left allocates less; both axes are logarithmic.", false)
	return a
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
	Key        string // the grammar's id, which the page's grammar picker selects
	Grammar    string
	InputShape string
	Short      string // the input in a few words, for the card; InputShape in full
	Sources    []board.InputSource
	Charts     []*seriesChart // one per measure, throughput first
	Fits       []fitRow
	Absent     []absentSeries
	Compact    []fitRow       // the throughput fits, for the compact doubling table
	Main       *seriesChart   // throughput: SyntaxIR's default entrant beside the other tools
	SyntaxIR   []*seriesChart // the SyntaxIR-only charts, throughput first
	Measures   []*seriesChart // the other measures beside the other tools

	// What the section's answer says of the grammar, from the throughput lines of the main chart.
	focusVerdict string   // the verdict of SyntaxIR's default entrant, "" when it has no line
	focusKill    string   // the input size at which it was killed at a cap, if it was
	focusCap     string   // what killed it: "the memory cap"
	otherKills   []string // the other tools killed at a cap, by label
	others       []string // the other tools with a line, by label
}

type absentSeries struct {
	Entrant *entrantView
	Marker  string
}

// seriesChart is a log–log chart of one measure against input size, one line per entrant.
type seriesChart struct {
	Sparse   bool // only the marks flagged Mark are drawn: the line marks its ends and its single runs
	Measure  string
	Unit     string
	Plot     plot
	Series   []*seriesLine
	Guides   []guide
	Note     string
	Direct   bool // the lines are named at their ends, so the chart has no key list
	Variants bool // the SyntaxIR-only chart of every backend and variant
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

// Ends lists the ways the chart's lines end before their ladders do, once each, for its key.
func (c *seriesChart) Ends() []*endMark {
	var out []*endMark
	seen := map[string]bool{}
	for _, sl := range c.Series {
		if sl.End != nil && !seen[sl.End.Label] {
			seen[sl.End.Label] = true
			out = append(out, sl.End)
		}
	}
	return out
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
		card := &scalingCard{ID: "scaling-" + sc.Grammar, Key: sc.Grammar, Grammar: g.Name, InputShape: g.InputShape, Short: fewWords(g.InputShape, 7), Sources: g.Sources}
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
					// The main chart draws SyntaxIR's default entrant beside the other tools; the
					// SyntaxIR-only chart draws every SyntaxIR backend and variant.
					if (!variants && f.e.Default && (!f.e.SyntaxIR || f.e.Focus)) || (variants && f.e.SyntaxIR) {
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
					ch.Variants = true // its details' summary names it
				}
				for _, f := range chartFits {
					sl := &seriesLine{Entrant: f.e, Shape: runtimeShape(f.e.Runtime), Label: f.e.Label(), Doubling: f.fit.Doubling, Verdict: verdictLabels[f.fit.Verdict], VClass: f.fit.Verdict, Single: f.fit.FromSingleRuns}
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
					if m == board.MeasureThroughput && !variants {
						killed := sl.End != nil && sl.End.Outcome == string(board.OutcomeRunaway)
						switch {
						case f.e.Focus:
							card.focusVerdict = f.fit.Verdict
							if killed {
								last := f.fit.Points[len(f.fit.Points)-1]
								card.focusKill = inputSize(roundInput(last.InputBytes))
								card.focusCap = "a cap"
								if c, ok := strings.CutPrefix(last.Message, "killed at "); ok {
									card.focusCap = c
								}
							}
						case !f.e.SyntaxIR:
							card.others = append(card.others, f.e.Label())
							if killed {
								card.otherKills = append(card.otherKills, f.e.Label())
							}
						}
					}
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
		for _, ch := range card.Charts {
			switch {
			case ch.Variants:
				card.SyntaxIR = append(card.SyntaxIR, ch)
			case card.Main == nil:
				card.Main = ch
			default:
				card.Measures = append(card.Measures, ch)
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

// roundInput is the power of two nearest an input's size: the rung of the ladder it was cut to.
func roundInput(b int64) int64 {
	if b <= 0 {
		return b
	}
	return int64(1) << int(math.Round(math.Log2(float64(b))))
}

// ScalingAnswer answers the section for SyntaxIR's default entrant across the grammars, its losses
// first: where a cap killed it, where it grows faster, then where it stays proportional.
func (v *boardView) ScalingAnswer() answer {
	var a answer
	var killed, faster, prop, unclaimed []*scalingCard
	otherKilled := false
	for _, c := range v.Scaling {
		otherKilled = otherKilled || len(c.otherKills) > 0
		if c.focusKill != "" {
			killed = append(killed, c)
		}
		switch c.focusVerdict {
		case "":
		case "proportional":
			prop = append(prop, c)
		case "grows-faster":
			faster = append(faster, c)
		default:
			unclaimed = append(unclaimed, c)
		}
	}
	names := func(cs []*scalingCard) string {
		var s []string
		for _, c := range cs {
			s = append(s, c.Grammar)
		}
		return joinWords(s)
	}
	if len(killed) > 0 {
		a.say("SyntaxIR is killed at ", false)
		for i, c := range killed {
			switch {
			case i == 0:
			case i == len(killed)-1:
				a.say(" and at ", false)
			default:
				a.say(", at ", false)
			}
			if i == 0 || c.focusCap != killed[i-1].focusCap {
				a.say(c.focusCap+" at ", false)
			}
			a.say(c.focusKill, true)
			a.say(" on "+c.Grammar, false)
		}
		if otherKilled {
			a.say(".", false)
		} else {
			a.say("; no other tool is.", false)
		}
		a.say(" Below that, it", false)
	} else {
		a.say("SyntaxIR", false)
	}
	if len(faster) > 0 {
		a.say(" grows faster than the input on "+names(faster), false)
		if len(prop) == 0 && len(unclaimed) == 0 {
			a.say(".", false)
		} else if len(prop) > 0 {
			a.say("; it", false)
		}
	}
	switch {
	case len(prop) > 0 && len(faster) == 0 && len(unclaimed) == 0:
		a.say(" stays proportional on every grammar measured.", false)
	case len(prop) > 0:
		a.say(" stays proportional on "+names(prop), false)
	}
	if len(unclaimed) > 0 {
		verdict := verdictLabels[unclaimed[0].focusVerdict]
		for _, c := range unclaimed[1:] {
			if verdictLabels[c.focusVerdict] != verdict {
				verdict = "noisy or undetermined"
			}
		}
		a.say("; on "+names(unclaimed)+" its slope is "+verdict+", so it makes no claim.", false)
	} else if len(prop) > 0 && len(faster) > 0 {
		a.say(".", false)
	}
	for _, c := range v.Scaling {
		for _, o := range c.otherKills {
			a.say(" "+o+" is killed on "+c.Grammar+".", false)
		}
	}
	return a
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
		a.Ticks = append(a.Ticks, tick{Pos: a.pct(x), Frac: a.frac(x), Label: inputSize(int64(x))})
	}
	phoneTicks(a.Ticks)
	return a
}

// Latency.

type latencyCard struct {
	Kind, Title, Question, Unit string
	Axis                        axis
	Rows                        []*latencyRow
	Groups                      []*latencyGroup // the rows by grammar and input, in the order of the rows
}

// latencyGroup is one grammar and input of a latency kind: SyntaxIR's default entrant beside the other
// tools, and every SyntaxIR entrant in its own view.
type latencyGroup struct {
	Label    string // "JSON, 814 B"
	Grammar  string // the grammar's id, which the page's grammar picker selects
	Rows     []*latencyRow
	SyntaxIR []*latencyRow
	Answer   answer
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
	Tone     string // the entrant's tone, or toneWinner for the quickest when it is another tool
	Lead     bool
	Range    string // the median to the 99th percentile, bare numbers: "10.5 to 50.2"
	RangeX   string // where the range's label starts: past the whisker, or before the dot near the end
	Before   bool   // the label sits before the dot, anchored at its end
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
				r.Range, r.RangeX = sig3(*x/k.Unit.Scale), r.MedPos
				end := card.Axis.frac(*x)
				if y := r.Original.P99Ns.Value; y != nil {
					r.HasP99, r.P99Pos = true, card.Axis.pct(*y)
					r.Range += " to " + sig3(*y/k.Unit.Scale)
					r.RangeX, end = r.P99Pos, card.Axis.frac(*y)
				}
				// A label that would run past the right edge sits before the dot instead.
				if end > 0.72 {
					r.Before, r.RangeX = true, r.MedPos
				}
			}
		}
		card.group()
		cards = append(cards, card)
	}
	return cards
}

// group sorts a kind's rows by grammar and input, picks out the quickest median of each, and words
// the group's answer.
func (c *latencyCard) group() {
	byLabel := map[string]*latencyGroup{}
	for _, r := range c.Rows {
		g := byLabel[r.Label]
		if g == nil {
			g = &latencyGroup{Label: r.Label, Grammar: r.Original.Grammar}
			byLabel[r.Label] = g
			c.Groups = append(c.Groups, g)
		}
		r.Tone = r.Entrant.Colour
		r.Lead = r.Entrant.Focus
		if r.Entrant.SyntaxIR {
			g.SyntaxIR = append(g.SyntaxIR, r)
		}
		if r.Entrant.Focus || !r.Entrant.SyntaxIR {
			g.Rows = append(g.Rows, r)
		}
	}
	for _, g := range c.Groups {
		// A group that only SyntaxIR's other backends measure (an edit in a Document) draws them as
		// its rows, with no SyntaxIR-only view apart.
		if len(g.Rows) == 0 {
			g.Rows, g.SyntaxIR = g.SyntaxIR, nil
		}
	}
	for _, g := range c.Groups {
		var quickest, focus *latencyRow
		noisy := false
		for _, r := range g.Rows {
			x := r.Original.MedianNs
			if r.Entrant.Focus {
				focus = r
			}
			noisy = noisy || x.Noisy
			if x.Value == nil || x.Noisy {
				continue
			}
			if quickest == nil || *x.Value < *quickest.Original.MedianNs.Value {
				quickest = r
			}
		}
		// A row is the quickest only when every row with a lower median is out for a reason other
		// than noise: a noisy row makes no claim, so it is named as lower but not ranked.
		lowerNoisy := func(ref *latencyRow) []string {
			var names []string
			for _, r := range g.Rows {
				x := r.Original.MedianNs
				if r != ref && x.Noisy && x.Value != nil && *x.Value < *ref.Original.MedianNs.Value {
					names = append(names, r.Entrant.Label())
				}
			}
			return names
		}
		tooNoisy := func(names []string) string {
			if len(names) == 1 {
				return names[0] + " has a lower median, but it is too noisy to rank"
			}
			return joinWords(names) + " have lower medians, but they are too noisy to rank"
		}
		// sayQuickest states the quickest row that makes a claim, or that no row can be ranked.
		sayQuickest := func(a *answer) {
			if quickest == nil {
				return
			}
			if lower := lowerNoisy(quickest); len(lower) > 0 {
				a.say(quickest.Entrant.Label()+" has the lowest median that makes a claim, ", false)
				a.say(quickest.Median.Text, true)
				a.say("; "+tooNoisy(lower)+".", false)
				return
			}
			a.say(quickest.Entrant.Label()+" is the quickest, at ", false)
			a.say(quickest.Median.Text, true)
			a.say(".", false)
		}
		if quickest != nil && !quickest.Entrant.SyntaxIR && len(lowerNoisy(quickest)) == 0 {
			quickest.Tone, quickest.Lead = toneWinner, true
		}
		var a answer
		switch {
		case focus != nil && focus == quickest:
			if lower := lowerNoisy(focus); len(lower) > 0 {
				a.say(tooNoisy(lower)+"; SyntaxIR takes ", false)
				a.say(focus.Median.Text, true)
				a.say(".", false)
				break
			}
			a.say("SyntaxIR is the quickest here, at ", false)
			a.say(focus.Median.Text, true)
			a.say(" at the median", false)
			if noisy {
				a.say("; the rows marked noisy are slower and make no claim", false)
			}
			a.say(".", false)
		case focus != nil && focus.Original.MedianNs.Value != nil && !focus.Median.Noisy:
			a.say("SyntaxIR takes ", false)
			a.say(focus.Median.Text, true)
			a.say(" at the median. ", false)
			sayQuickest(&a)
		case focus != nil:
			a.say("SyntaxIR's time here is "+focus.Median.Text, false)
			if focus.Median.Noisy {
				a.say(", noisy", false)
			}
			a.say(", so it makes no claim.", false)
			if quickest != nil {
				a.say(" ", false)
				sayQuickest(&a)
			}
		case quickest != nil:
			sayQuickest(&a)
		}
		g.Answer = a
	}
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

// Answer says on which grammars another tool can be compared: with an equivalent grammar, measured
// without the check or as a reference, and how many grammars are SyntaxIR's alone.
func (c *coverageView) Answer() answer {
	var equal, partial []string
	tools := map[string]bool{}
	alone := 0
	own := "SyntaxIR"
	for _, f := range c.Frameworks {
		if f.ID == "syntaxir" {
			own = f.Name
		}
	}
	for _, r := range c.Rows {
		eq, part := false, false
		for _, cell := range r.Cells {
			if cell.Framework == own {
				continue
			}
			switch cell.State {
			case string(board.CoverageEquivalent):
				eq = true
				tools[cell.Framework] = true
			case string(board.CoverageUnchecked), string(board.CoverageReference):
				part = true
			}
		}
		switch {
		case eq:
			equal = append(equal, r.Grammar)
		case part:
			partial = append(partial, r.Grammar)
		default:
			alone++
		}
	}
	var a answer
	a.say("Another tool has an equivalent grammar on ", false)
	a.say(strconv.Itoa(len(equal)), true)
	a.say(" of the "+strconv.Itoa(len(c.Rows))+" grammars", false)
	if len(equal) > 0 {
		a.say(": "+joinWords(equal), false)
		if len(tools) == 1 {
			for t := range tools {
				if strings.Contains(t, " ") {
					t = "the " + t
				}
				a.say(", all from "+t, false)
			}
		}
	}
	a.say(".", false)
	if len(partial) > 0 {
		a.say(" On "+joinWords(partial)+", other tools are measured without an equivalence check or as a reference.", false)
	}
	if alone > 0 {
		a.say(" The other "+strconv.Itoa(alone)+" are SyntaxIR's alone.", false)
	}
	return a
}

// Sizes.

// sizeTable is the sizes as one compact table: a row per grammar, a column per runtime and measure.
type sizeTable struct {
	Columns []string
	Rows    []*sizeTableRow
	Answer  answer
}

type sizeTableRow struct {
	Grammar string
	Cells   []cellValue
}

// sizeTable lays the sizes out by grammar: the Go source and program of the generated Go parser, and
// the source and gzipped size of the generated TypeScript one.
func (v *boardView) sizeTable() *sizeTable {
	type col struct {
		name, lang string
		u          unit
		get        func(board.Size) board.Value
	}
	cols := []col{
		{"Go source", "go", unitKB, func(s board.Size) board.Value { return s.GeneratedSourceBytes }},
		{"Go program", "go", unitMB, func(s board.Size) board.Value { return s.ProgramBytes }},
		{"TypeScript source", "ts", unitKB, func(s board.Size) board.Value { return s.GeneratedSourceBytes }},
		{"TypeScript, gzipped", "ts", unitKB, func(s board.Size) board.Value { return s.GzipBytes }},
	}
	t := &sizeTable{}
	for _, c := range cols {
		t.Columns = append(t.Columns, c.name)
	}
	byGrammar := map[string]*sizeTableRow{}
	for _, sz := range v.Version.Board.Sizes {
		e := v.Entrants.get(sz.Entrant)
		lang := "go"
		if !strings.HasPrefix(e.Runtime, "Go") {
			lang = "ts"
		}
		r := byGrammar[sz.Grammar]
		if r == nil {
			r = &sizeTableRow{Grammar: v.grammarName(sz.Grammar), Cells: make([]cellValue, len(cols))}
			for i := range r.Cells {
				r.Cells[i] = cellValue{Text: markerLabel(board.MarkerNotMeasured), Marker: true}
			}
			byGrammar[sz.Grammar] = r
			t.Rows = append(t.Rows, r)
		}
		for i, c := range cols {
			if c.lang == lang {
				r.Cells[i] = valueText(c.get(sz), c.u)
			}
		}
	}
	// The answer: the headline grammar's sizes, and the largest generated Go source.
	var head *sizeTableRow
	if v.Headline != nil {
		head = byGrammar[v.Headline.GrammarKey]
	}
	var a answer
	if head != nil && !head.Cells[0].Marker {
		a.say("A generated "+head.Grammar+" parser is ", false)
		a.say(head.Cells[0].Text, true)
		a.say(" of Go source", false)
		if !head.Cells[1].Marker {
			a.say(" in a ", false)
			a.say(head.Cells[1].Text, true)
			a.say(" program", false)
		}
		if !head.Cells[2].Marker {
			a.say(", or ", false)
			a.say(head.Cells[2].Text, true)
			a.say(" of TypeScript", false)
			if !head.Cells[3].Marker {
				a.say(", ", false)
				a.say(head.Cells[3].Text, true)
				a.say(" gzipped", false)
			}
		}
		a.say(".", false)
	}
	var largest *board.Size
	for i, sz := range v.Version.Board.Sizes {
		x := sz.GeneratedSourceBytes.Value
		if x != nil && strings.HasPrefix(v.Entrants.get(sz.Entrant).Runtime, "Go") && (largest == nil || *x > *largest.GeneratedSourceBytes.Value) {
			largest = &v.Version.Board.Sizes[i]
		}
	}
	if largest != nil && (head == nil || byGrammar[largest.Grammar] != head) {
		a.say(" The largest here, "+v.grammarName(largest.Grammar)+", is ", false)
		a.say(valueText(largest.GeneratedSourceBytes, unitMB).Text, true)
		a.say(" of Go source.", false)
	}
	t.Answer = a
	return t
}
