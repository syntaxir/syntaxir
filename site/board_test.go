package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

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
	view, err := newBoardView(fixtureVersion(t))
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
	for _, w := range []string{"labelled variant, not ranked", "reference row, not ranked: no positions", "noisy, not ranked", "equivalence not checked, not ranked"} {
		if !strings.Contains(boardHTML, w) {
			t.Errorf("the board does not show %q", w)
		}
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
	for _, w := range []string{"single run", "from single runs", "exact", "polynomial, degree 2.0", "undetermined", "exponential", "6 rounds</span>", "20 rounds</span>", "of 20 rounds", "The other tools face the same input.", "a parse of at most " + singleAbove, "longer than " + singleAbove} {
		if !strings.Contains(both, w) {
			t.Errorf("the pages do not show %q", w)
		}
	}
	if rule := fixtureVersion(t).Board.Method.Rounds; rule == "" || !strings.Contains(boardHTML, strings.TrimSpace(rule)) {
		t.Errorf("the method does not state the rounds rule %q", rule)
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

var resultsSectionLink = regexp.MustCompile(`benchmarks\.md#([a-z0-9-]+)`)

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
	// RESULTS.md with a section for every link of the documents to one.
	results := "# Benchmark Results\n\n"
	err = filepath.WalkDir("../docs", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
			return err
		}
		data, err := os.ReadFile(p)
		for _, m := range resultsSectionLink.FindAllStringSubmatch(string(data), -1) {
			results += "## " + m[1] + "\n\n"
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	c.files["RESULTS.md"] = []byte(results)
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
// requires both to have the board's pages with the same anchors and the results page to name the
// board commit.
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
	results, err := os.ReadFile(filepath.Join(with, "docs/benchmarks/index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(results), `class="board-version-note"`) {
		t.Errorf("the results page does not name its board commit")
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
	// What a framework's reference entrants leave out, on a grammar where they have rows.
	for _, e := range view.Entrants.List {
		if !e.Reference {
			continue
		}
		for _, c := range v.Board.Leaderboard {
			for _, r := range c.Rows {
				if r.Entrant == e.ID && !strings.Contains(view.referenceText(c.Grammar, e.Framework), e.Name+": "+e.LeavesOut) {
					t.Errorf("the reference text of %s on %s lacks what %s leaves out", e.Framework, c.Grammar, e.ID)
				}
			}
		}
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
