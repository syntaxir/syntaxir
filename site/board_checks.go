package main

// The differential conformance checks of the coverage matrix: a corpus run through another tool's
// entrant and a SyntaxIR entrant, and the cases where they decide differently, grouped so that a
// reader sees "encoding/json rejects 5 cases that SyntaxIR accepts" before the case names.

import (
	"fmt"
	"strings"

	"github.com/syntaxir/bench/board"
)

// checkView is one conformance check as the coverage matrix and the leaderboard rows show it.
type checkView struct {
	Entrant, Against         string // entrant IDs
	EntrantName, AgainstName string
	Corpus                   string
	Source                   string // URL of the corpus
	Revision                 string // the corpus's commit, shortened
	Licence                  string
	Summary                  string // "2 of 3 cases decided alike"
	Groups                   []diffGroup
}

// diffGroup is the differences of a check with one pair of verdicts and one expectation.
type diffGroup struct {
	Text  string // "encoding/json rejects 1 case that SyntaxIR accepts; the language leaves it open"
	Cases []diffCase
}

type diffCase struct{ Case, EntrantMessage, AgainstMessage string }

// verdictVerbs say a verdict of a conformance run as a verb. A runaway or a crash never returned,
// so it is not a rejection.
var verdictVerbs = map[string]string{
	board.ConformanceAccept:  "accepts",
	board.ConformanceReject:  "rejects",
	board.ConformanceRunaway: "runs away on",
	board.ConformanceCrash:   "crashes on",
}

// expectWords say what the corpus expects of a group of cases, with %s for "it" or "them".
var expectWords = map[string]string{
	board.ConformanceAccept: "the corpus expects %s accepted",
	board.ConformanceReject: "the corpus expects %s rejected",
	board.ConformanceEither: "the language leaves %s open",
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// entrantName is the name of an entrant as the legend shows it, or its ID when the board has none.
func (v *boardView) entrantName(id string) string {
	if e := v.Entrants.get(id); e != nil {
		return e.Name
	}
	return id
}

func (v *boardView) checkView(c board.ConformanceCheck) *checkView {
	cv := &checkView{Entrant: c.Entrant, Against: c.Against, EntrantName: v.entrantName(c.Entrant), AgainstName: v.entrantName(c.Against), Corpus: c.Corpus, Source: c.Source, Revision: c.Revision, Licence: c.Licence,
		Summary: fmt.Sprintf("%d of %s decided alike", c.Agree, plural(c.Cases, "case", "cases"))}
	if len(cv.Revision) > 12 {
		cv.Revision = cv.Revision[:12]
	}
	type key struct{ entrant, against, expect string }
	var order []key
	groups := map[key][]diffCase{}
	for _, d := range c.Differences {
		k := key{d.Entrant, d.Against, d.Expect}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], diffCase{d.Case, d.EntrantMessage, d.AgainstMessage})
	}
	for _, k := range order {
		cases := groups[k]
		n := plural(len(cases), "case", "cases")
		pronoun := "them"
		if len(cases) == 1 {
			pronoun = "it"
		}
		text := fmt.Sprintf("%s %s %s that %s %s; %s", v.entrantName(c.Entrant), verdictVerbs[k.entrant], n, v.entrantName(c.Against), verdictVerbs[k.against], fmt.Sprintf(expectWords[k.expect], pronoun))
		cv.Groups = append(cv.Groups, diffGroup{Text: text, Cases: cases})
	}
	return cv
}

// checksOf returns the checks of the coverage cells of grammar whose entrant is id.
func (v *boardView) checksOf(grammar, id string) []*checkView {
	var out []*checkView
	for _, c := range v.Version.Board.Coverage {
		if c.Grammar != grammar {
			continue
		}
		for _, ch := range c.Checks {
			if ch.Entrant == id {
				out = append(out, v.checkView(ch))
			}
		}
	}
	return out
}

// referenceText is what the reference rows of a framework leave out on a grammar: the LeavesOut
// of each, by entrant and "; "-joined. Being a reference is a property of an entrant on a grammar,
// so only the rows on this grammar count.
func (v *boardView) referenceText(grammar, framework string) string {
	seen := map[string]bool{}
	var out []string
	for _, c := range v.Version.Board.Leaderboard {
		if c.Grammar != grammar {
			continue
		}
		for _, r := range c.Rows {
			e := v.Entrants.get(r.Entrant)
			if e == nil || r.LeavesOut == "" || e.Framework != framework || seen[e.ID] {
				continue
			}
			seen[e.ID] = true
			out = append(out, e.Name+": "+r.LeavesOut)
		}
	}
	return strings.Join(out, "; ")
}
