package main

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/syntaxir/bench/board"
)

// boardFixture is the board of testdata/board/board-fixture.json, a copy of the fixture of the
// package github.com/syntaxir/bench/board (board/testdata/board-fixture.json at the version that
// site/go.mod requires; testdata/board/SOURCE names it). It uses every section, output class,
// coverage state, marker, reason for no rank, outcome, growth class and value kind; its numbers are
// made up.
const boardFixture = "testdata/board/board-fixture.json"

func fixtureVersion(t *testing.T) *boardVersion {
	t.Helper()
	data, err := os.ReadFile(boardFixture)
	if err != nil {
		t.Fatal(err)
	}
	b, err := board.Decode(data)
	if err != nil {
		t.Fatalf("the fixture does not decode: %v", err)
	}
	return &boardVersion{Repository: board.PinRepository, Commit: strings.Repeat("c", 40), ManifestSHA256: strings.Repeat("d", 64), Board: b}
}

func renderFixturePages(t *testing.T) (boardHTML, hostileHTML string) {
	t.Helper()
	return renderPages(t, fixtureVersion(t))
}

// renderPages draws both pages of a board version, such as one constructed from the fixture.
func renderPages(t *testing.T, v *boardVersion) (boardHTML, hostileHTML string) {
	t.Helper()
	view, err := newBoardView(v)
	if err != nil {
		t.Fatal(err)
	}
	view.Pin = benchPin{Repository: board.PinRepository, Commit: strings.Repeat("c", 40), ManifestSHA256: strings.Repeat("d", 64)}
	var out [2]string
	for i, bp := range boardPages {
		out[i], err = renderBoardPage(view, bp.Page, bp.URL, bp.Template, bp.Sections)
		if err != nil {
			t.Fatal(err)
		}
	}
	return out[0], out[1]
}

var htmlID = regexp.MustCompile(`\sid="([^"]+)"`)

func ids(html string) map[string]bool {
	m := map[string]bool{}
	for _, s := range htmlID.FindAllStringSubmatch(html, -1) {
		m[s[1]] = true
	}
	return m
}

// TestBoardSections requires each page to have its sections in order, with the ids the section nav
// links to, and the frames of a build without the data to have the same sections.
func TestBoardSections(t *testing.T) {
	boardHTML, hostileHTML := renderFixturePages(t)
	frames := map[string]string{}
	for _, bp := range boardPages {
		html, err := renderBoardPage(&boardView{Pin: benchPin{Repository: board.PinRepository, Commit: strings.Repeat("c", 40)}}, bp.Page, bp.URL, bp.Template, bp.Sections)
		if err != nil {
			t.Fatalf("frames of %s: %v", bp.Page, err)
		}
		frames[bp.Page] = html
	}
	for _, tc := range []struct {
		page, html string
		sections   []boardSection
	}{{"board", boardHTML, boardSections}, {"hostile", hostileHTML, hostileSections}} {
		last := -1
		for _, s := range tc.sections {
			i := strings.Index(tc.html, `<h2 id="`+s.ID+`">`)
			if i < 0 {
				t.Errorf("%s: no section %s", tc.page, s.ID)
				continue
			}
			if i < last {
				t.Errorf("%s: section %s out of order", tc.page, s.ID)
			}
			last = i
			if !strings.Contains(tc.html, `href="#`+s.ID+`"`) {
				t.Errorf("%s: the section nav does not link %s", tc.page, s.ID)
			}
			if !strings.Contains(frames[tc.page], `<h2 id="`+s.ID+`">`) {
				t.Errorf("%s: the frames have no section %s", tc.page, s.ID)
			}
		}
		if !strings.Contains(frames[tc.page], "This build does not draw the board data") {
			t.Errorf("%s: the frames do not say that they lack the data", tc.page)
		}
		if strings.Contains(frames[tc.page], "MB/s</span>") {
			t.Errorf("%s: the frames draw a number", tc.page)
		}
	}
}

// TestBoardNoInline requires the pages to have no inline style or script, as the site's
// Content-Security-Policy demands.
func TestBoardNoInline(t *testing.T) {
	boardHTML, hostileHTML := renderFixturePages(t)
	for name, html := range map[string]string{"board": boardHTML, "hostile": hostileHTML} {
		if m := inlineRe.FindString(html); m != "" {
			t.Errorf("%s has inline style or script: %s", name, m)
		}
	}
}

// TestBoardWords requires a label for every marker, reason for no rank, coverage state, outcome
// and verdict of the schema, and the pages drawn from the fixture, which uses each, to show them.
func TestBoardWords(t *testing.T) {
	boardHTML, hostileHTML := renderFixturePages(t)
	both := boardHTML + hostileHTML
	for _, m := range []board.Marker{board.MarkerNotYetMeasured, board.MarkerNotMeasured, board.MarkerNoEquivalent, board.MarkerNotWritten, board.MarkerNotReproducible, board.MarkerNotHonoured, board.MarkerGeneratesNothing} {
		if markerLabels[m] == "" {
			t.Errorf("marker %s has no words", m)
		} else if !strings.Contains(both, markerLabels[m]) {
			t.Errorf("the pages do not show the marker %q", markerLabels[m])
		}
	}
	for _, u := range []board.Unranked{board.UnrankedVariant, board.UnrankedReference, board.UnrankedNoisy, board.UnrankedUnchecked, board.UnrankedMarked} {
		if unrankedLabels[u] == "" {
			t.Errorf("reason %s has no words", u)
		}
	}
	for _, w := range []string{"labelled variant, not ranked", "noisy, not ranked"} {
		if !strings.Contains(boardHTML, w) {
			t.Errorf("the board does not show %q", w)
		}
	}
	refs := 0
	for _, c := range fixtureVersion(t).Board.Leaderboard {
		for _, r := range c.Rows {
			if r.Unranked == board.UnrankedReference {
				refs++
				if w := "reference row, not ranked: " + template_escape(r.LeavesOut); !strings.Contains(boardHTML, w) {
					t.Errorf("the board does not show %q", w)
				}
			}
		}
	}
	if refs == 0 {
		t.Error("the fixture has no reference row")
	}
	for _, s := range []board.CoverageState{board.CoverageEquivalent, board.CoverageUnchecked, board.CoverageNotYetMeasured, board.CoverageNotWritten, board.CoverageNoEquivalent} {
		if coverageLabels[s] == "" || !strings.Contains(boardHTML, `cov-`+string(s)+`">`+coverageLabels[s]) {
			t.Errorf("coverage state %s is not shown with its words", s)
		}
	}
	for _, o := range outcomeOrder {
		if outcomeLabels[o] == "" || outcomeIcons[o] == "" {
			t.Errorf("outcome %s has no words or glyph", o)
		}
		if !strings.Contains(hostileHTML, `o-`+string(o)+`">`+outcomeIcons[o]) {
			t.Errorf("the hostile page does not mark the outcome %s by its glyph", o)
		}
	}
	for _, k := range []string{"proportional", "grows-faster", "noisy", "undetermined"} {
		if verdictLabels[k] == "" {
			t.Errorf("verdict %s has no words", k)
		}
	}
	for _, c := range fixtureVersion(t).Board.Scaling {
		for _, f := range seriesFits(c) {
			if !strings.Contains(boardHTML, `verdict-`+f.Verdict+`">`+verdictLabels[f.Verdict]) {
				t.Errorf("the board does not show the verdict %q", f.Verdict)
			}
		}
	}
	for _, w := range []string{"single run", "from single runs", "exact", "polynomial, degree 2.0", "undetermined", "exponential", "6 rounds</span>", "20 rounds</span>", "of 20 rounds", "The other tools face the same input.", "a parse of at least 50 ms and at most 1 s in the sweep", "less than 50 ms or longer than 1 s"} {
		if !strings.Contains(both, w) {
			t.Errorf("the pages do not show %q", w)
		}
	}
	if rule := fixtureVersion(t).Board.Method.Rounds; rule == "" || !strings.Contains(boardHTML, strings.TrimSpace(rule)) {
		t.Errorf("the method does not state the rounds rule %q", rule)
	}
	if peak := fixtureVersion(t).Board.Method.PeakMemory; peak == "" || !strings.Contains(boardHTML, `<div class="method-peak"><p>`+strings.TrimSpace(peak)) {
		t.Errorf("the method does not state what peak memory covers: %q", peak)
	}
}

// TestBoardRanksFromData requires the leaderboard to show the ranks, ties and comparisons of the
// data as they are, and every card of one grammar and input to share one axis.
func TestBoardRanksFromData(t *testing.T) {
	v := fixtureVersion(t)
	view, err := newBoardView(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range view.Contests {
		for _, c := range g.Cards {
			for _, r := range c.Rows {
				if r.Ranked != strings.HasPrefix(r.Status, "#") {
					t.Errorf("%s %s: status %q", g.Title, r.Entrant.ID, r.Status)
				}
			}
		}
		if g.Axis.Min != 0 || g.Axis.Log {
			t.Errorf("%s: the leaderboard axis is not linear from 0", g.Title)
		}
	}
	boardHTML, _ := renderFixturePages(t)
	for _, c := range v.Board.Leaderboard {
		for _, r := range c.Rows {
			if r.VersusFastest != "" && !strings.Contains(boardHTML, template_escape(r.VersusFastest)) {
				t.Errorf("the comparison %q is not shown", r.VersusFastest)
			}
		}
	}
}

func template_escape(s string) string { return strings.ReplaceAll(s, "'", "&#39;") }

// TestBoardEntrantMarks requires every entrant to be in the legend with its badges, and every mark
// that names an entrant to name one of the legend.
func TestBoardEntrantMarks(t *testing.T) {
	v := fixtureVersion(t)
	boardHTML, hostileHTML := renderFixturePages(t)
	legend := map[string]bool{}
	for _, e := range v.Board.Entrants {
		legend[e.ID] = true
		if !strings.Contains(boardHTML, `<li class="legend-entrant" data-entrant="`+e.ID+`" data-b-framework=`) {
			t.Errorf("the legend lacks %s", e.ID)
		}
	}
	for name, html := range map[string]string{"board": boardHTML, "hostile": hostileHTML} {
		for _, m := range regexp.MustCompile(`data-entrant="([^"]+)"`).FindAllStringSubmatch(html, -1) {
			if !legend[m[1]] {
				t.Errorf("%s: a mark of an unknown entrant %s", name, m[1])
			}
		}
	}
}

// buildFixtureSite builds the site with the board of the fixture, served as a board commit whose
// figures.json is the repository's site/figures.json, and returns the output directory.
func buildFixtureSite(t *testing.T, benchmarks bool) string {
	t.Helper()
	c := newBoardCommit(t)
	figures, err := os.ReadFile("figures.json")
	if err != nil {
		t.Fatal(err)
	}
	c.files["figures.json"] = figures
	b, _ := board.Decode(c.files["board.json"])
	c.remanifest(t, b.Run.SyntaxIR, b.Run.Harness)
	base, _ := c.serve(t)
	out := siteTestOutput(t)
	cfg := Config{Repo: "..", Out: out, Check: true, GitHub: "https://github.com/syntaxir/syntaxir", Ref: "main", Benchmarks: benchmarks, benchURL: base, benchPin: &c.pin}
	if _, err := Build(cfg); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestBuildBoard builds the site with the board of the fixture, and without the board data, and
// requires both to have the board's pages with the same anchors and docs/benchmarks.md as the
// repository's own document.
func TestBuildBoard(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the site twice")
	}
	with := buildFixtureSite(t, true)
	without := buildFixtureSite(t, false)
	for _, page := range []string{"board/index.html", "board/hostile/index.html"} {
		a, err := os.ReadFile(filepath.Join(with, page))
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(without, page))
		if err != nil {
			t.Fatal(err)
		}
		for id := range ids(string(b)) {
			if !ids(string(a))[id] {
				t.Errorf("%s: the frames have the anchor %s, the drawn page not", page, id)
			}
		}
		if !strings.Contains(string(a), `src="../`) || !strings.Contains(string(a), "board.js") {
			t.Errorf("%s does not load the board's script", page)
		}
	}
	// docs/benchmarks.md is the repository's own document in both builds, linking to the board.
	a, err := os.ReadFile(filepath.Join(with, "docs/benchmarks/index.html"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(without, "docs/benchmarks/index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) || !strings.Contains(string(a), `href="https://syntaxir.dev/board/#run"`) {
		t.Errorf("docs/benchmarks/ differs between the builds or does not link to the board's run section")
	}
}

// TestTickLabels requires a logarithmic axis of times or sizes to label each tick in the unit that
// suits it, without trailing zeros, and the ticks at the ends of an axis to stay inside the chart.
func TestTickLabels(t *testing.T) {
	var got []string
	for _, tk := range logAxis(100, 1e7, unitMB).Ticks {
		got = append(got, tk.Label)
	}
	if want := "100 B,1 kB,10 kB,100 kB,1 MB,10 MB"; strings.Join(got, ",") != want {
		t.Errorf("byte ticks %s, want %s", strings.Join(got, ","), want)
	}
	got = nil
	a := logAxis(2e3, 5e4, unitMicro)
	for _, tk := range a.Major() {
		got = append(got, tk.Label)
	}
	if want := "1 µs,10 µs,100 µs"; strings.Join(got, ",") != want {
		t.Errorf("major duration ticks %s, want %s", strings.Join(got, ","), want)
	}
	if len(a.Ticks) <= len(a.Major()) {
		t.Errorf("an axis of two decades has no minor ticks")
	}
	lin := linearAxis(950e6, unitMBps)
	if first, last := lin.Ticks[0], lin.Ticks[len(lin.Ticks)-1]; first.Anchor() != "start" || last.Anchor() != "end" || lin.Ticks[1].Anchor() != "middle" {
		t.Errorf("anchors %s, %s, %s", first.Anchor(), lin.Ticks[1].Anchor(), last.Anchor())
	}
	if c := compact(0.0100); c != "0.01" {
		t.Errorf("compact(0.0100) = %s", c)
	}
}

// TestBoardConformance requires the coverage matrix to show each conformance check with its
// differences grouped by verdicts and named by the entrants, the leaderboard rows of the checked
// entrant to repeat them, and a reference cell to say what its entrants leave out.
func TestBoardConformance(t *testing.T) {
	v := fixtureVersion(t)
	var check *board.ConformanceCheck
	for _, c := range v.Board.Coverage {
		if len(c.Checks) > 0 {
			check = &c.Checks[0]
		}
	}
	if check == nil || len(check.Differences) == 0 {
		t.Fatal("the fixture has no conformance check with a difference")
	}
	view, err := newBoardView(v)
	if err != nil {
		t.Fatal(err)
	}
	view.Pin = benchPin{Repository: board.PinRepository, Commit: strings.Repeat("c", 40)}
	html, err := renderBoardPage(view, "board", "board/", "board-page", boardSections)
	if err != nil {
		t.Fatal(err)
	}
	d := check.Differences[0]
	n := 0
	for _, x := range check.Differences {
		if x.Entrant == d.Entrant && x.Against == d.Against && x.Expect == d.Expect {
			n++
		}
	}
	unit := "cases"
	if n == 1 {
		unit = "case"
	}
	group := fmt.Sprintf("%s %s %d %s that %s %s", view.entrantName(check.Entrant), verdictVerbs[d.Entrant], n, unit, view.entrantName(check.Against), verdictVerbs[d.Against])
	if c := strings.Count(html, template_escape(group)); c < 2 {
		t.Errorf("the group %q is shown %d times, want in the coverage matrix and on the leaderboard", group, c)
	}
	if !strings.Contains(html, "<code>"+d.Case+"</code>") {
		t.Errorf("the case %s is not listed", d.Case)
	}
	// The reference cells, and what their entrants leave out where those have rows on the grammar.
	refs := 0
	for _, c := range v.Board.Coverage {
		if c.State != board.CoverageReference {
			continue
		}
		refs++
		want := `cov-reference">` + coverageLabels[board.CoverageReference] + `</span>`
		if text := view.referenceText(c.Grammar, frameworkName(v.Board, c.Framework)); text != "" {
			want += `<span class="cov-leaves"> (` + template_escape(text) + ")"
		}
		if !strings.Contains(html, want) {
			t.Errorf("the reference cell of %s on %s is not shown as %s", c.Framework, c.Grammar, want)
		}
	}
	if refs == 0 {
		t.Error("the fixture has no reference cell")
	}
	// What a framework's reference rows leave out on their grammar, and nothing on another grammar
	// from a row that is a reference only there.
	for _, c := range v.Board.Leaderboard {
		for _, r := range c.Rows {
			e := view.Entrants.get(r.Entrant)
			text := view.referenceText(c.Grammar, e.Framework)
			if r.LeavesOut != "" && !strings.Contains(text, e.Name+": "+r.LeavesOut) {
				t.Errorf("the reference text of %s on %s lacks what %s leaves out", e.Framework, c.Grammar, e.ID)
			}
			if r.LeavesOut == "" && strings.Contains(text, e.Name+": ") && !referenceOn(v.Board, c.Grammar, r.Entrant) {
				t.Errorf("the reference text of %s on %s names %s, which is no reference there", e.Framework, c.Grammar, e.ID)
			}
		}
	}
}

// referenceOn reports whether an entrant has a reference row on a grammar.
func referenceOn(b *board.Board, grammar, entrant string) bool {
	for _, c := range b.Leaderboard {
		for _, r := range c.Rows {
			if c.Grammar == grammar && r.Entrant == entrant && r.LeavesOut != "" {
				return true
			}
		}
	}
	return false
}

// TestBoardMarkedRows requires a row without a time, such as a tool not yet measured, to show its
// marker and no number or bar, unranked and where the data places it: after every measured row.
func TestBoardMarkedRows(t *testing.T) {
	v := fixtureVersion(t)
	view, err := newBoardView(v)
	if err != nil {
		t.Fatal(err)
	}
	boardHTML, _ := renderPages(t, v)
	marked := 0
	for _, g := range view.Contests {
		for _, c := range g.Cards {
			measured := true
			for _, r := range c.Rows {
				if !r.Time.Marker {
					if !measured {
						t.Errorf("%s: the measured row %s follows a marked row", g.Title, r.Entrant.ID)
					}
					continue
				}
				measured = false
				marked++
				if r.Ranked || r.HasBar {
					t.Errorf("%s: the marked row %s is ranked or has a bar", g.Title, r.Entrant.ID)
				}
			}
		}
	}
	for _, c := range v.Board.Leaderboard {
		for _, r := range c.Rows {
			if r.Unranked != board.UnrankedMarked {
				continue
			}
			row := `<li class="bar-row ` + view.Entrants.get(r.Entrant).Identity + `" data-entrant="` + r.Entrant + `">`
			for _, open := range []string{row, `<tr data-entrant="` + r.Entrant + `">`} {
				// An entrant is drawn once per card: every drawing of this row is checked, and at
				// least one of them, in its own card, must be the marked row.
				drawn := 0
				for from := 0; ; {
					i := strings.Index(boardHTML[from:], open)
					if i < 0 {
						break
					}
					i += from
					from = i + len(open)
					end := strings.Index(boardHTML[i:], "</"+open[1:3])
					el := boardHTML[i : i+end]
					if !strings.Contains(el, `<span class="marker">`+markerLabel(r.TimeNs.Marker)) {
						continue
					}
					drawn++
					// The time and the throughput of the row show no number; its allocation
					// counts are measured apart and may stand.
					for _, timed := range []string{`data-label="Throughput"`, `data-label="Time per parse"`, `<div class="bar-value"`} {
						j := strings.Index(el, timed)
						if j < 0 {
							continue
						}
						if end := strings.Index(el[j:], "</"); end > 0 && strings.Contains(el[j:j+end], `class="num"`) {
							t.Errorf("the marked row %s shows a number beside %s: %s", r.Entrant, timed, el)
						}
					}
				}
				if drawn == 0 {
					t.Errorf("the marked row %s is not drawn as %s with its marker", r.Entrant, open)
				}
			}
		}
	}
	if marked == 0 {
		t.Error("the fixture has no marked row")
	}
}

// TestBoardUncheckedRow draws a row whose grammar's equivalence is not checked, which current
// boards do not have, on a valid board constructed from the fixture: the standard library's JSON
// row, its cell unchecked and SyntaxIR first.
func TestBoardUncheckedRow(t *testing.T) {
	v := fixtureVersion(t)
	b := v.Board
	const grammar, entrant = "json", "go-stdlib/encoding-json"
	found := false
	for i := range b.Leaderboard {
		c := &b.Leaderboard[i]
		if c.Grammar != grammar || !slices.ContainsFunc(c.Rows, func(r board.Row) bool { return r.Entrant == entrant }) {
			continue
		}
		for j := range c.Rows {
			r := &c.Rows[j]
			if r.Rank == nil {
				continue
			}
			if r.Entrant == entrant {
				r.Rank, r.Unranked, found = nil, board.UnrankedUnchecked, true
			} else {
				*r.Rank--
			}
		}
	}
	for i := range b.Coverage {
		if c := &b.Coverage[i]; c.Grammar == grammar && c.Framework == "go-stdlib" {
			c.State, c.Checks = board.CoverageUnchecked, nil
		}
	}
	if !found {
		t.Fatalf("the fixture has no ranked %s row on %s", entrant, grammar)
	}
	if err := b.Validate(); err != nil {
		t.Fatalf("the constructed board is not valid: %v", err)
	}
	boardHTML, _ := renderPages(t, v)
	want := `<td data-label="Rank">` + unrankedLabels[board.UnrankedUnchecked] + `</td>`
	if !strings.Contains(boardHTML, want) {
		t.Errorf("the board does not show %q", want)
	}
}

func frameworkName(b *board.Board, id string) string {
	for _, f := range b.Frameworks {
		if f.ID == id {
			return f.Name
		}
	}
	return ""
}

func seriesFits(c board.ScalingCard) []board.Fit {
	var out []board.Fit
	for _, s := range c.Series {
		out = append(out, s.Fits...)
	}
	return out
}

// TestBoardUnexpectedEnd requires a scaling series that ends unexpectedly to show its last point
// labelled with what the run did and apart from the line through the points its fit uses, while a
// series that ends at a cap keeps its last point on the line; a hostile cell that ends unexpectedly
// to say what its run did; and every outcome of a tool's summary, the unexpected end included, to
// be drawn.
func TestBoardUnexpectedEnd(t *testing.T) {
	v := fixtureVersion(t)
	view, err := newBoardView(v)
	if err != nil {
		t.Fatal(err)
	}
	boardHTML, hostileHTML := renderPages(t, v)
	series := map[[3]string]*seriesLine{}
	for i, sc := range v.Board.Scaling {
		for _, ch := range view.Scaling[i].Charts {
			for _, sl := range ch.Series {
				series[[3]string{sc.Grammar, sl.Entrant.ID, ch.Measure}] = sl
			}
		}
	}
	apart, onLine := 0, 0
	for _, sc := range v.Board.Scaling {
		for _, s := range sc.Series {
			for _, f := range s.Fits {
				last := f.Points[len(f.Points)-1]
				if last.Outcome == "" || last.Outcome == board.OutcomeCompletes {
					continue
				}
				sl := series[[3]string{sc.Grammar, s.Entrant, measureNames[f.Measure]}]
				if sl == nil || sl.End == nil {
					t.Errorf("%s %s %s: no end mark", sc.Grammar, s.Entrant, f.Measure)
					continue
				}
				label := endLabel(last.Outcome, last.Message)
				if sl.End.Label != label || !strings.Contains(boardHTML, template_escape(sl.End.Icon+" "+label)) {
					t.Errorf("%s %s %s: the end is labelled %q, want %q on the board", sc.Grammar, s.Entrant, f.Measure, sl.End.Label, label)
				}
				// The line joins the points before the last; the last is on it only when it is fitted.
				want := len(sl.Points) - 1
				if last.Outcome == board.OutcomeUnexpectedEnd {
					apart++
					want--
					if !sl.Apart || last.Message == "" {
						t.Errorf("%s %s %s: an unexpected end is not drawn apart with its message", sc.Grammar, s.Entrant, f.Measure)
					}
				} else {
					onLine++
					if sl.Apart {
						t.Errorf("%s %s %s: a %s end is drawn apart from the line", sc.Grammar, s.Entrant, f.Measure, last.Outcome)
					}
				}
				if len(sl.Segments) != want {
					t.Errorf("%s %s %s: %d segments, want %d", sc.Grammar, s.Entrant, f.Measure, len(sl.Segments), want)
				}
			}
		}
	}
	if apart == 0 || onLine == 0 {
		t.Errorf("the fixture has %d series that end unexpectedly and %d that end otherwise, want both", apart, onLine)
	}
	if got := strings.Count(boardHTML, `<span class="apart">`); got != apart {
		t.Errorf("%d series are marked as not in the fit, want %d", got, apart)
	}
	cells := 0
	for _, c := range v.Board.Hostile.Cells {
		if c.Outcome != board.OutcomeUnexpectedEnd {
			continue
		}
		for _, r := range c.Runs {
			if r.Outcome == board.OutcomeUnexpectedEnd {
				cells++
				if !strings.Contains(hostileHTML, outcomeLabels[r.Outcome]+` <code class="wrap">`+template_escape(r.Message)+`</code>`) {
					t.Errorf("cell %s/%s does not say what its run did: %q", c.Case, c.Entrant, r.Message)
				}
			}
		}
	}
	if cells == 0 {
		t.Error("the fixture has no hostile cell that ends unexpectedly")
	}
	for i, s := range v.Board.Hostile.Summary {
		row := view.Hostile.Tools.Rows[i]
		if len(row.Outcome) != len(s.ByOutcome) || len(s.ByOutcome) != len(outcomeOrder) {
			t.Errorf("%s: %d outcomes drawn of %d, with %d known", s.Entrant, len(row.Outcome), len(s.ByOutcome), len(outcomeOrder))
		}
	}
}

// TestBoardNoControl requires an unranked timed value that ran without the A/A control, which the
// fixture has, to say "no control" in its A/A cell and keep its own reason for no rank, neither a
// tie nor noisy, while a value with the control keeps its ratio.
func TestBoardNoControl(t *testing.T) {
	v := fixtureVersion(t)
	var row, with *board.Row
	for i := range v.Board.Leaderboard {
		c := &v.Board.Leaderboard[i]
		for j := range c.Rows {
			r := &c.Rows[j]
			switch {
			case row == nil && r.Unranked == board.UnrankedVariant && r.TimeNs.Kind == board.KindTimed && r.TimeNs.AA == nil:
				row = r
			case with == nil && r.Rank != nil && r.TimeNs.AA != nil:
				with = r
			}
		}
	}
	if row == nil || with == nil {
		t.Fatal("the fixture has no timed variant row without the control, or no ranked row")
	}
	view, err := newBoardView(v)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, g := range view.Contests {
		for _, c := range g.Cards {
			for _, r := range c.Rows {
				switch r.Entrant.ID {
				case row.Entrant:
					seen++
					if r.AA != noControl || r.Status != unrankedLabels[board.UnrankedVariant] {
						t.Errorf("%s %s: A/A %q, status %q; want %q and the variant's status", g.Title, r.Entrant.ID, r.AA, r.Status, noControl)
					}
				case with.Entrant:
					if r.AA == noControl || r.AA == "–" {
						t.Errorf("%s %s: a value with the control shows %q", g.Title, r.Entrant.ID, r.AA)
					}
				}
			}
		}
	}
	if seen == 0 {
		t.Fatalf("the row of %s is not drawn", row.Entrant)
	}
	boardHTML, _ := renderPages(t, v)
	if !strings.Contains(boardHTML, `<td data-label="A/A">`+noControl+`</td>`) {
		t.Errorf("the board does not show %q in an A/A cell", noControl)
	}
}

// TestBoardSingleReasons requires every single run of a chart to say why its rung was not timed,
// in words with the method's limits, and the method to state what a run times.
// TestBoardHeadline pins the group the page opens with: the first grammar of the board that has a
// leaderboard group, at its largest input. The expectation is computed from the board's rows, not
// from the view's groups.
func TestBoardHeadline(t *testing.T) {
	v := fixtureVersion(t)
	view, err := newBoardView(v)
	if err != nil {
		t.Fatal(err)
	}
	var wantGrammar string
	var wantBytes int64
	for _, gr := range v.Board.Grammars {
		for _, c := range v.Board.Leaderboard {
			if c.Grammar == gr.ID && (wantGrammar == "" || c.Grammar == wantGrammar) {
				wantGrammar = gr.ID
				wantBytes = max(wantBytes, c.InputBytes)
			}
		}
		if wantGrammar != "" {
			break
		}
	}
	if view.Headline == nil {
		t.Fatal("the page has no headline group")
	}
	if view.Headline.GrammarKey != wantGrammar || view.Headline.Bytes != wantBytes {
		t.Errorf("headline is %s at %d bytes, want %s at %d", view.Headline.GrammarKey, view.Headline.Bytes, wantGrammar, wantBytes)
	}
	// The page opens with the hero: the headline group's answer, its figures set apart.
	boardHTML, _ := renderPages(t, v)
	var hero strings.Builder
	for _, p := range view.Hero {
		if p.Figure {
			hero.WriteString(`<span class="fig">` + template_escape(p.Text) + `</span>`)
		} else {
			hero.WriteString(template_escape(p.Text))
		}
	}
	// The hero answers in the headline's class: across the inputs another tool is ranked on, or
	// for the headline input alone when it is the only one.
	class := view.Headline.Cards[0].Class
	if h := view.Hero.String(); !strings.HasPrefix(h, "On "+view.Headline.Context()+": ") && !strings.Contains(h, "the fastest at "+classDoing[class]+" on ") {
		t.Errorf("the hero %q does not answer for the headline's class %s", h, class)
	}
	if !strings.Contains(boardHTML, `<section class="headline"`) || !strings.Contains(boardHTML, `<p id="headline" class="hero">`+hero.String()+`</p>`) {
		t.Error("the page does not open with the headline answer")
	}
}

// TestBoardLabelColours pins that the name at a line's end takes the colour of its line: within each
// chart, the label and the series carry the same entrant and the same tone class, and an entrant has
// one tone. A tone is per chart, since a chart sets its own winner in full ink.
func TestBoardLabelColours(t *testing.T) {
	v := fixtureVersion(t)
	boardHTML, hostileHTML := renderPages(t, v)
	page := boardHTML + hostileHTML
	checked := 0
	for _, chart := range strings.Split(page, "<figure")[1:] {
		chart, _, _ = strings.Cut(chart, "</figure>")
		seriesColour := map[string]string{}
		for _, m := range seriesOf.FindAllStringSubmatch(chart, -1) {
			if c, ok := seriesColour[m[3]]; ok && c != m[1]+" "+m[2] {
				t.Errorf("entrant %s has two colour classes in one chart: %s and %s", m[3], c, m[1]+" "+m[2])
			}
			seriesColour[m[3]] = m[1] + " " + m[2]
		}
		for _, m := range labelOf.FindAllStringSubmatch(chart, -1) {
			checked++
			// The label takes its line's tone, and its identity colour when colouring by tool.
			if want, ok := seriesColour[m[3]]; !ok || want != m[1]+" "+m[2] {
				t.Errorf("the label of %s has colour %q, its line has %q", m[3], m[1]+" "+m[2], want)
			}
		}
	}
	if checked == 0 {
		t.Fatal("the board has no end label to check")
	}
}

// seriesOf matches a chart's line group with its tone class, its identity colour class and its
// entrant; labelOf matches a line's end label with the same three.
var (
	seriesOf = regexp.MustCompile(`<g class="series (t-[a-z-]+) (c-[0-9]+)[^"]*"[^>]* data-entrant="([^"]+)"`)
	labelOf  = regexp.MustCompile(`<text class="direct (t-[a-z-]+) (c-[0-9]+)[^"]*" data-entrant="([^"]+)"`)
)

func TestBoardSingleReasons(t *testing.T) {
	v := fixtureVersion(t)
	view, err := newBoardView(v)
	if err != nil {
		t.Fatal(err)
	}
	boardHTML, hostileHTML := renderPages(t, v)
	for _, r := range []board.SingleReason{board.SingleEnded, board.SingleSlow, board.SingleFast, board.SingleWarmPeak} {
		if view.singleWhy(r) == "" {
			t.Errorf("reason %s has no words", r)
		}
	}
	seen := map[board.SingleReason]bool{}
	for _, sc := range v.Board.Scaling {
		for _, s := range sc.Series {
			for _, f := range s.Fits {
				for _, p := range f.Points {
					if p.Single != "" {
						seen[p.Single] = true
						if w := "(single run: " + view.singleWhy(p.Single) + ")"; !strings.Contains(boardHTML, w) {
							t.Errorf("the board does not say %q", w)
						}
					}
				}
			}
		}
	}
	for _, c := range v.Board.Hostile.Cells {
		for _, r := range c.Runs {
			if r.Single != "" {
				seen[r.Single] = true
				if w := "(single run: " + view.singleWhy(r.Single) + ")"; !strings.Contains(hostileHTML, w) {
					t.Errorf("the hostile page does not say %q", w)
				}
			}
		}
	}
	if len(seen) < 4 {
		t.Errorf("the fixture gives the reasons %v, want all four", seen)
	}
	// A timed mark is no single run; the fixture has timed marks.
	if len(timedMark.FindAllString(boardHTML, -1)) == 0 {
		t.Error("the board has no timed mark")
	}
	for _, m := range timedMark.FindAllStringSubmatch(boardHTML+hostileHTML, -1) {
		if strings.Contains(m[1], "single run") {
			t.Errorf("a timed mark says it is a single run: %s", m[1])
		}
	}
	runs, err := markdownHTML(v.Board.Method.Runs)
	if err != nil || strings.TrimSpace(string(runs)) == "" || !strings.Contains(boardHTML, `<div class="method-runs">`+string(runs)) {
		t.Errorf("the method does not state what a run times: %q", v.Board.Method.Runs)
	}
}

// timedMark matches a mark of a chart that is not a single run, with its title.
var timedMark = regexp.MustCompile(`<use class="pt" [^>]*>(<title>[^<]*</title>)`)

// TestBoardPhoneTicksApart lays out the x tick labels that a narrow chart shows (those without
// xtick-alt), on every x–y chart of both pages, on the narrowest plot of a phone, and checks that no two
// labels overlap. The label widths are estimated from the label's length at the tick font (12 px; 7 px
// per character is wider than any digit, space or unit letter of the face), so the check errs towards
// a collision.
func TestBoardPhoneTicksApart(t *testing.T) {
	boardHTML, hostileHTML := renderFixturePages(t)
	// A 375 px screen: 343 px of content, less the y tick gutter (72), a scatter's label column (132)
	// and its inset (10); other charts have a narrower label column, so a wider plot.
	const plotWidth, charWidth, gap = 343.0 - 72 - 132 - 10, 7.0, 2.0
	xtick := regexp.MustCompile(`<text class="xtick( xtick-alt)?" text-anchor="(start|middle|end)" x="([0-9.]+)%"[^>]*>([^<]*)</text>`)
	charts := 0
	for page, html := range map[string]string{"board": boardHTML, "hostile": hostileHTML} {
		for n, svg := range strings.Split(html, `<svg class="xy" `)[1:] {
			svg = svg[:strings.Index(svg, "</svg>")]
			ticks := xtick.FindAllStringSubmatch(svg, -1)
			if len(ticks) == 0 {
				continue
			}
			charts++
			shown := 0
			prevRight, prev := math.Inf(-1), ""
			for _, m := range ticks {
				if m[1] != "" {
					continue
				}
				shown++
				pos, err := strconv.ParseFloat(m[3], 64)
				if err != nil {
					t.Fatal(err)
				}
				x, w := pos/100*plotWidth, float64(utf8.RuneCountInString(m[4]))*charWidth
				left := x - w/2
				switch m[2] {
				case "start":
					left = x
				case "end":
					left = x - w
				}
				if left < prevRight+gap {
					t.Errorf("%s chart %d: the x tick labels %q and %q overlap on a narrow chart", page, n, prev, m[4])
				}
				prevRight, prev = left+w, m[4]
			}
			if shown < 2 {
				t.Errorf("%s chart %d: a narrow chart shows %d x ticks, want at least two", page, n, shown)
			}
		}
	}
	if charts == 0 {
		t.Fatal("the pages have no x–y chart to check")
	}
}

func TestPhoneTicksKeepEveryOtherDecade(t *testing.T) {
	a := fitLogAxis(100, 1e6, unitB)
	var shown []string
	for _, tk := range a.Ticks {
		if !tk.Alt {
			shown = append(shown, tk.Label)
		}
	}
	if got, want := strings.Join(shown, ", "), "100 B, 10 kB, 1 MB"; got != want {
		t.Errorf("a phone shows the ticks %s, want %s", got, want)
	}
}

func TestFitLogAxisHasTwoTicks(t *testing.T) {
	for _, r := range [][2]float64{{2e6, 2e6}, {1.9e6, 2.1e6}, {1e6, 1e6}, {3e5, 4e5}, {100, 1e6}} {
		a := fitLogAxis(r[0], r[1], unitB)
		if len(a.Ticks) < 2 {
			t.Errorf("fitLogAxis(%g, %g) has %d ticks, want two or more", r[0], r[1], len(a.Ticks))
		}
		if a.Min > r[0] || a.Max < r[1] {
			t.Errorf("fitLogAxis(%g, %g) spans %g to %g, not the values", r[0], r[1], a.Min, a.Max)
		}
	}
}
