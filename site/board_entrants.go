package main

// The entrants of the performance board and their badges (record 089, Decision 2). Every chart and
// table mark of an entrant carries data-entrant with its id; the page's legend lists each entrant once
// with its badges as data attributes, which the page-wide toolbar (assets/board.js) reads to filter,
// group and colour the marks. Filters hide marks; they never change ranks, ties or comparisons, which
// come from board.json.

import (
	"fmt"
	"strings"

	"github.com/syntaxir/bench/board"
)

// classLabels are the names of the output classes.
var classLabels = map[board.OutputClass]string{
	board.ClassMatching:    "Matching only",
	board.ClassSyntaxTree:  "Syntax tree",
	board.ClassTypedValues: "Typed values",
}

// classDescriptions say what a result of the class contains.
var classDescriptions = map[board.OutputClass]string{
	board.ClassMatching:    "Acceptance or rejection, and possibly a position; no tree or values.",
	board.ClassSyntaxTree:  "A concrete syntax tree with the source span and the kind of every node, for the whole input.",
	board.ClassTypedValues: "Values shaped by user code or by the grammar's actions.",
}

// classOrder is the order of the output-class cards: the outputs a parser is used for first, and
// matching only last.
var classOrder = []board.OutputClass{board.ClassSyntaxTree, board.ClassTypedValues, board.ClassMatching}

// badgeDim is one badge dimension of the toolbar.
type badgeDim struct {
	Key        string // the data attribute's suffix: data-b-<key>
	Name       string
	Values     []string
	ColourOnly bool // a dimension the legend lists but the toolbar neither filters nor groups by
}

// Tones: colour says whether a mark is SyntaxIR's, never which tool it is. SyntaxIR's default entrant
// is the one saturated colour of the board (the site's accent), its other backends and variants a
// lighter shade of it, and every other tool faint ink; a chart sets its winner in full ink
// (toneWinner). Direct labels name the entrants.
const (
	toneFocus    = "t-sx"     // SyntaxIR's default entrant: defaultBackend in Go, a headline entrant
	toneSyntaxIR = "t-sx-alt" // SyntaxIR's other backends and variants
	toneWinner   = "t-win"    // the fastest of a chart when it is not SyntaxIR's
	toneOther    = "t-other"  // every other tool
)

// identityColours is the number of identity colours of assets/board.css (.c-0 to .c-23), one per
// entrant when colouring by tool; more entrants than that reuse colours, and the direct labels and
// swatches name every one.
const identityColours = 24

// defaultBackend is the backend of SyntaxIR's default entrant: the Go parser that `sxir gen`
// generates, which a user gets without choosing.
const defaultBackend = "generated"

// entrantView is an entrant as the pages show it.
type entrantView struct {
	ID        string
	Name      string // "SyntaxIR generated, speed profile", "Go standard library (encoding/json, Valid)"
	Framework string
	Runtime   string
	Variation string
	Class     string
	Headline  bool
	Default   bool // the entrant a comparison chart draws: one per backend, see markDefaults
	class     board.OutputClass
	backend   string // the SyntaxIR backend, or "" for another tool
	Published bool
	Config    string
	Reproduce string
	Badges    []badgeValue
	Colour    string // the entrant's tone class: toneFocus, toneSyntaxIR or toneOther
	Identity  string // the entrant's identity colour class, "c-0" to "c-23", for colouring by tool
	SyntaxIR  bool   // an entrant of SyntaxIR: one of its backends
	Focus     bool   // SyntaxIR's default entrant of its output class: defaultBackend in Go, headline
	Shape     string // the language's mark, runtimeShape
}

type badgeValue struct{ Key, Value string }

// Attr returns the badge of the dimension key.
func (e *entrantView) Attr(key string) string {
	for _, b := range e.Badges {
		if b.Key == key {
			return b.Value
		}
	}
	return ""
}

// entrantSet is the board's entrants in the order of board.json.
type entrantSet struct {
	List []*entrantView
	ByID map[string]*entrantView
	Dims []badgeDim
}

// newEntrantSet builds the entrants' views and the toolbar's dimensions.
func newEntrantSet(b *board.Board) *entrantSet {
	frameworks := map[string]board.Framework{}
	for _, f := range b.Frameworks {
		frameworks[f.ID] = f
	}
	s := &entrantSet{ByID: map[string]*entrantView{}}
	dims := []badgeDim{
		{Key: "entrant", Name: "Entrant", ColourOnly: true},
		{Key: "framework", Name: "Framework"},
		{Key: "runtime", Name: "Language and runtime"},
		{Key: "class", Name: "Output class"},
		{Key: "config", Name: "Configuration"},
		{Key: "backend", Name: "SyntaxIR backend"},
		{Key: "profile", Name: "Profile"},
		{Key: "limits", Name: "Compute limits"},
		{Key: "position", Name: "Position unit"},
	}
	for _, e := range b.Entrants {
		f := frameworks[e.Framework]
		v := &entrantView{
			ID: e.ID, Framework: f.Name, Runtime: e.Runtime, Variation: e.Variation.Label,
			Class: classLabels[e.OutputClass], Headline: e.Headline,
			Published: f.Published, Config: e.Configuration, Reproduce: e.Reproduce,
		}
		v.Name = f.Name
		v.Shape = runtimeShape(e.Runtime)
		if l := e.Variation.Label; l != "" && l != f.Name {
			if e.Variation.Backend != "" { // SyntaxIR: its backend and variation read as one name
				v.Name += " " + l
			} else {
				v.Name += " (" + l + ")"
			}
		}
		config := "default"
		if !e.Headline {
			config = "labelled variant"
		}
		other := "other tools"
		backend, profile, limits, position := other, other, other, other
		if e.Variation.Backend != "" {
			backend = e.Variation.Backend
		}
		if e.Variation.Profile != "" {
			profile = e.Variation.Profile
		}
		if e.Variation.Limits != "" {
			limits = e.Variation.Limits
		}
		if e.Variation.Position != "" {
			position = e.Variation.Position
		}
		v.class, v.backend = e.OutputClass, e.Variation.Backend
		v.Badges = []badgeValue{
			{"framework", f.Name}, {"runtime", e.Runtime}, {"class", v.Class}, {"config", config},
			{"backend", backend}, {"profile", profile}, {"limits", limits}, {"position", position},
			{"entrant", v.Name},
		}
		v.SyntaxIR = v.backend != ""
		v.Focus = v.SyntaxIR && v.backend == defaultBackend && e.Language == "go" && e.Headline
		switch {
		case v.Focus:
			v.Colour = toneFocus
		case v.SyntaxIR:
			v.Colour = toneSyntaxIR
		default:
			v.Colour = toneOther
		}
		s.List = append(s.List, v)
		s.ByID[e.ID] = v
	}
	// Identity colours, for colouring by tool: SyntaxIR's default entrants first, then the other
	// tools, then SyntaxIR's other backends and variants, so that the marks drawn by default take the
	// first and most distinct hues.
	n := 0
	for _, pass := range []func(*entrantView) bool{
		func(v *entrantView) bool { return v.Focus },
		func(v *entrantView) bool { return !v.SyntaxIR },
		func(v *entrantView) bool { return v.SyntaxIR && !v.Focus },
	} {
		for _, v := range s.List {
			if pass(v) {
				v.Identity = fmt.Sprintf("c-%d", n%identityColours)
				n++
			}
		}
	}
	markDefaults(s.List)
	for i := range dims {
		seen := map[string]bool{}
		for _, e := range s.List {
			val := e.Attr(dims[i].Key)
			if !seen[val] {
				seen[val] = true
				dims[i].Values = append(dims[i].Values, val)
			}
		}
	}
	// A dimension with one value cannot filter or group anything.
	for _, d := range dims {
		if len(d.Values) > 1 {
			s.Dims = append(s.Dims, d)
		}
	}
	return s
}

// get returns the view of an entrant id; the board is validated, so every reference resolves.
func (s *entrantSet) get(id string) *entrantView { return s.ByID[id] }

// unrankedLabels are the reasons a leaderboard row has no rank, as the status column says them.
var unrankedLabels = map[board.Unranked]string{
	board.UnrankedVariant:   "labelled variant, not ranked",
	board.UnrankedReference: "reference row, not ranked",
	board.UnrankedNoisy:     "noisy, not ranked",
	board.UnrankedUnchecked: "equivalence not checked, not ranked",
	board.UnrankedMarked:    "no time",
}

// coverageLabels are the states of the coverage matrix.
var coverageLabels = map[board.CoverageState]string{
	board.CoverageEquivalent:     "equivalent grammar",
	board.CoverageUnchecked:      "measured, equivalence not checked",
	board.CoverageReference:      "reference: a related language or another output, not ranked",
	board.CoverageNotYetMeasured: "not yet measured",
	board.CoverageNotWritten:     "grammar not written yet",
	board.CoverageNoEquivalent:   "no equivalent grammar",
}

// outcomeLabels are the outcomes of a hostile run, and outcomeIcons the glyph that marks each: the
// outcome is told by its glyph and pattern, never by the entrant's colour.
var outcomeLabels = map[board.Outcome]string{
	board.OutcomeCompletes:      "completes",
	board.OutcomeUnexpectedEnd:  "unexpected end",
	board.OutcomeControlledStop: "controlled stop",
	board.OutcomeRunaway:        "runaway",
	board.OutcomeCrash:          "crash",
}

var outcomeIcons = map[board.Outcome]string{
	board.OutcomeCompletes:      "✓",
	board.OutcomeUnexpectedEnd:  "◆",
	board.OutcomeControlledStop: "■",
	board.OutcomeRunaway:        "✕",
	board.OutcomeCrash:          "✱",
}

// outcomeOrder is the order of the outcome segments.
var outcomeOrder = []board.Outcome{board.OutcomeCompletes, board.OutcomeUnexpectedEnd, board.OutcomeControlledStop, board.OutcomeRunaway, board.OutcomeCrash}

// growthLabel says a growth class in words: "linear", "polynomial, degree 2.0", with "from single
// runs" when the class rests on a value of one run.
func growthLabel(g board.GrowthClass) string {
	s := g.Class
	switch g.Class {
	case "polynomial":
		if g.Degree != nil {
			s = fmt.Sprintf("polynomial, degree %.1f", *g.Degree)
		}
	case "undetermined":
		s = "undetermined (too few completed runs)"
	}
	if g.FromSingleRuns {
		s += ", from single runs"
	}
	return s
}

// growthKey is a growth class with its degree, as a CSS class of its segment: "polynomial".
func growthClassName(class string) string { return "g-" + strings.ReplaceAll(class, " ", "-") }

// verdictLabels are the verdicts of a fit.
var verdictLabels = map[string]string{
	"proportional": "proportional",
	"grows-faster": "grows faster",
	"noisy":        "noisy",
	"undetermined": "undetermined",
}

// measureNames name the measures of the scaling and hostile charts.
var measureNames = map[board.Measure]string{
	board.MeasureThroughput: "Throughput",
	board.MeasureTime:       "Time per parse",
	board.MeasurePeakMemory: "Peak memory",
	board.MeasureAllocBytes: "Allocated bytes",
	board.MeasureUnits:      "Compute units",
}

// measureOrder is the order of a scaling card's charts: throughput first (record 089, Decision 3).
var measureOrder = []board.Measure{board.MeasureThroughput, board.MeasureTime, board.MeasurePeakMemory, board.MeasureAllocBytes, board.MeasureUnits}

// measureUnit returns the unit of a measure's chart, chosen from its largest value.
func measureUnit(m board.Measure, max float64) unit {
	switch m {
	case board.MeasureThroughput:
		return unitMBps
	case board.MeasureTime:
		return durationUnit(max)
	case board.MeasurePeakMemory, board.MeasureAllocBytes:
		return bytesUnit(max)
	}
	return unitUnits
}

// latencyKinds are the kinds of the latency section, each a chart of its own unit.
var latencyKinds = []struct {
	Kind, Title, Question string
	Unit                  unit
}{
	{"short", "A short input, warm", "Median and 99th percentile of a warm parse of a short input.", unitMicro},
	{"first-parse", "The first parse of a process", "The first parse in a fresh process, median over processes.", unitMilli},
	{"edit", "One edit in a large document", "An edit and reparse in a large document; tools without an incremental reparse of their own are shown as full reparses.", unitMilli},
}

// endLabel is the words of a run's end: its outcome, and what the run said or did when it has a
// message, such as "unexpected end: rejected a valid input: 1:4090: unexpected end of input".
func endLabel(o board.Outcome, message string) string {
	if message == "" {
		return outcomeLabels[o]
	}
	return outcomeLabels[o] + ": " + message
}

// markDefaults marks the entrants a comparison chart draws: of the headline entrants that parse
// typed values, the first of each framework and backend, in the order of the list. A SyntaxIR
// backend is one line, and the other variations of it (byte positions, node values, limits off,
// the other VM) are drawn in the variation view. Ranked rows and tables keep every entrant.
func markDefaults(list []*entrantView) {
	seen := map[string]bool{}
	for _, e := range list {
		if !e.Headline || e.class != board.ClassTypedValues {
			continue
		}
		key := e.ID // another tool's entrant is its own line
		if e.backend != "" {
			key = e.Framework + "/" + backendFamily(e.backend)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		e.Default = true
	}
}

// backendFamily names the SyntaxIR backend's family: the two VMs are one family, so one of them is
// a default and the other a variation.
func backendFamily(backend string) string {
	if strings.HasPrefix(backend, "vm-") {
		return "vm"
	}
	return backend
}
