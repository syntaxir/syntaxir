package main

// The performance board's pages, /board/ and /board/hostile/ (record 089, Decisions 3, 4 and 12),
// drawn at build time from the board.json of the pinned board commit (benchmarks.go). The sections,
// their ids and their questions are fixed here, independent of the data, so that a build without
// the board data (-benchmarks=false) draws the same frames with the same anchors and only lacks the
// numbers.

import (
	"bytes"
	"fmt"
	"html/template"

	"github.com/ornew/zerosite/sitegen"
)

// boardSection is a section of a board page: its id, its label in the section nav, its heading and
// the reader's question it answers.
type boardSection struct{ ID, Nav, Title, Question string }

// boardSections are the sections of the board page, in order.
var boardSections = []boardSection{
	{"run", "Run", "Run", "Which run are these numbers from?"},
	{"fastest", "Fastest", "Who is fastest?", "Among parsers that produce the same output, who parses fastest, and with how much memory?"},
	{"coverage", "Coverage", "Which other tools can we compare, and on what?", "Where is a comparison possible today?"},
	{"scaling", "Scaling", "Does it stay fast as files get bigger?", "On ordinary input, does throughput hold as the input grows?"},
	{"hostile-summary", "Hostile", "Can a hostile input blow it up, and does it stop safely?", "How many hostile cases grow faster than their input on each tool, and how do they end?"},
	{"promise-summary", "Promise", "Does SyntaxIR keep its own promise?", "How many of SyntaxIR's complexity controls hold their predicted class?"},
	{"latency", "Latency", "How quick is one small parse, and one edit?", "What does a short input, the first parse of a process, and an edit cost?"},
	{"sizes", "Sizes", "How much do you ship?", "What does the parser cost in source, program size and download?"},
	{"method", "Method", "How these numbers are made", "Can I trust and rerun them?"},
	{"glossary", "Glossary", "Glossary", "What the words of this board mean."},
}

// hostileSections are the sections of the hostile-inputs page, in order.
var hostileSections = []boardSection{
	{"per-tool", "Per tool", "Per tool: how many cases blow up, and how they end", "Which tool grows faster than its input on how many cases, and what happens then?"},
	{"stopping", "Stopping", "Does it stop safely?", "When a case goes wrong, what does stopping cost?"},
	{"per-case", "Per case", "What does one hostile input do to each tool?", "Where does each tool start to blow up?"},
	{"syntaxir-losses", "SyntaxIR's blow-ups", "SyntaxIR's own blow-ups, plainly", "Where does SyntaxIR lose?"},
	{"promise", "Promise", "What does SyntaxIR promise, and is it kept?", "What exactly is promised, and do the measurements agree?"},
}

// singleAbove is the longest parse of a hostile run that the timed rounds repeat: TimedLimit of the
// package github.com/syntaxir/bench/freshproc, which the board does not state. A longer run, or one
// that does not complete, is a single run.
const singleAbove = "1 s"

// boardPage is the data of a board page's template.
type boardPage struct {
	*boardView
	Page       string // board or hostile
	Root       string // relative URL of the site root
	Sections   []boardSection
	SectionMap map[string]boardSection
}

// SingleAbove is the longest parse of a hostile run that is timed, for the method and the glossary.
func (boardPage) SingleAbove() string { return singleAbove }

// The board's pages: their site paths, generated sources and titles.
var boardPages = []struct {
	Page, URL, Source, Title, Template, Description string
	Sections                                        []boardSection
}{
	{"board", "board/", "board/README.md", "Performance Board", "board-page",
		"SyntaxIR's performance against the Go standard library: throughput, scaling, hostile inputs, latency and size, from one pinned capture.", boardSections},
	{"hostile", "board/hostile/", "board/hostile/README.md", "Hostile Inputs", "hostile-page",
		"What hostile inputs do to each parser, how each stops, and whether SyntaxIR keeps its promise on cost.", hostileSections},
}

// renderBoardPage renders one of the board's pages from the view (whose Version is nil for the
// frames).
func renderBoardPage(view *boardView, page, url, tmpl string, sections []boardSection) (string, error) {
	t, err := template.ParseFS(templateFS, "templates/board.html")
	if err != nil {
		return "", err
	}
	data := boardPage{boardView: view, Page: page, Root: relURL(url, ""), Sections: sections, SectionMap: map[string]boardSection{}}
	for _, s := range sections {
		data.SectionMap[s.ID] = s
	}
	var b bytes.Buffer
	if err := t.ExecuteTemplate(&b, tmpl, data); err != nil {
		return "", fmt.Errorf("board page %s: %w", page, err)
	}
	return b.String(), nil
}

// addBoardPages adds the board's pages to the site, drawn from version, or their frames when version
// is nil.
func (s *Site) addBoardPages(ctx *sitegen.Context, mapped map[*sitegen.Page]*Page, pin benchPin, version *boardVersion) error {
	view := &boardView{Pin: pin}
	if version != nil {
		v, err := newBoardView(version)
		if err != nil {
			return err
		}
		v.Pin = pin
		view = v
	}
	for _, bp := range boardPages {
		body, err := renderBoardPage(view, bp.Page, bp.URL, bp.Template, bp.Sections)
		if err != nil {
			return err
		}
		p := &Page{URL: bp.URL, Kind: "board", Title: bp.Title, Nav: bp.Title, Section: "Performance", Description: bp.Description, Body: template.HTML(body),
			Scripts: []string{"assets/board.js"}, Styles: []string{"assets/board.css"}}
		if version != nil {
			p.SourceURL = pin.Repository + "/blob/" + pin.Commit + "/board.json"
		}
		s.add(p)
		q, err := ctx.AddHTMLPage(bp.Source, bp.URL+"index.html", p.Title, []byte(body))
		if err != nil {
			return err
		}
		if q == nil {
			return fmt.Errorf("%s is not a source that site/config.json includes", bp.Source)
		}
		mapped[q] = p
		q.Headings = nil
		for _, sec := range bp.Sections {
			q.Headings = append(q.Headings, sitegen.Heading{ID: sec.ID, Title: sec.Title, Level: 2})
		}
	}
	return nil
}
