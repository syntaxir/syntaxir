package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"syntaxir.dev/sxir/internal/analysis/commitsites"
	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/pkg/lint"
)

// lintOutput is the JSON document that sxir lint -f json prints.
type lintOutput struct {
	Grammar  string        `json:"grammar"`
	Start    string        `json:"start"`
	Findings []lintFinding `json:"findings"`
	// Classification is present with -classify.
	Classification *lintClassification `json:"classification,omitempty"`
	// Commits is present with -commits.
	Commits *lintCommits `json:"commits,omitempty"`
}

// lintCommits is the commit-site report: the repetitions at whose iteration ends a parse from a
// reader may drop the input before, and why each other repetition is not one.
type lintCommits struct {
	// Starts are the start rules, whose top calls are committed frames.
	Starts  []string     `json:"starts"`
	Sites   []lintCommit `json:"sites"`
	Refused []lintCommit `json:"refused"`
}

type lintCommit struct {
	Line int    `json:"line,omitempty"`
	Col  int    `json:"col,omitempty"`
	Rule string `json:"rule"`
	// MinTested reports a commit site whose commit points wait for a repetition with a minimum of
	// 2 or more to reach it.
	MinTested bool `json:"minTested,omitempty"`
	// Framed reports, for a repetition that is not a commit site, that its rule can run in a
	// committed frame.
	Framed  bool   `json:"framed,omitempty"`
	Message string `json:"message,omitempty"`
}

func lintCommitsOf(r *commitsites.Report) *lintCommits {
	out := &lintCommits{Starts: r.Starts, Sites: []lintCommit{}, Refused: []lintCommit{}}
	for _, x := range r.Sites {
		out.Sites = append(out.Sites, lintCommit{Line: x.Pos.Line, Col: x.Pos.Col, Rule: x.Rule, MinTested: x.MinTested})
	}
	for _, x := range r.Refused {
		out.Refused = append(out.Refused, lintCommit{Line: x.Pos.Line, Col: x.Pos.Col, Rule: x.Rule, Framed: x.Framed, Message: x.Reason})
	}
	return out
}

// printCommits prints the commit sites, and why each repetition of a rule that can run in a
// committed frame is not one; it counts the repetitions of the other rules.
func printCommits(w io.Writer, path string, c *lintCommits) {
	total := len(c.Sites) + len(c.Refused)
	if len(c.Sites) == 0 {
		fmt.Fprintf(w, "%s: none of %d repetitions is a commit site: a parse from a reader keeps all of its input\n", path, total)
	} else {
		fmt.Fprintf(w, "%s: %d of %d repetitions are commit sites: a parse from a reader drops the input before their commit points\n", path, len(c.Sites), total)
	}
	where := func(x lintCommit) string {
		if x.Line > 0 {
			return fmt.Sprintf("%s:%d:%d", path, x.Line, x.Col)
		}
		return path
	}
	for _, x := range c.Sites {
		note := ""
		if x.MinTested {
			note = " (commits once the repetitions of a minimum of 2 or more around it reach it)"
		}
		fmt.Fprintf(w, "\tsite: %s: rule %s%s\n", where(x), x.Rule, note)
	}
	unframed := 0
	for _, x := range c.Refused {
		if !x.Framed {
			unframed++
			continue
		}
		fmt.Fprintf(w, "\tnot a site: %s: rule %s: %s\n", where(x), x.Rule, x.Message)
	}
	if unframed > 0 {
		fmt.Fprintf(w, "\t... and %s in rules that never run in a committed frame\n", plural(unframed, "repetition"))
	}
}

// lintClassification is the classification of the cost of the grammar from the start rule.
type lintClassification struct {
	// Class is linear, linear-env, unknown, polynomial or exponential.
	Class string `json:"class"`
	// Degree is the degree of a polynomial class.
	Degree int `json:"degree,omitempty"`
	// WitnessedDegree is the largest degree of the polynomial witnesses of an unknown class, a
	// lower estimate rather than a bound.
	WitnessedDegree int `json:"witnessedDegree,omitempty"`
	// Combinations bounds K for a linear class whose variables with finite values have more than
	// one combination of values.
	Combinations int `json:"combinations,omitempty"`
	// Budget is the bound on the compute units of a parse that a linear class derives: at most
	// perUnit * n + fixed units for an input of n position units. It is a report, not the default.
	Budget *lintBudget `json:"budget,omitempty"`
	// NoBudget says why a linear class has no budget.
	NoBudget string `json:"noBudget,omitempty"`
	// Witnesses are the polynomial and exponential causes, which an unknown class can have too.
	Witnesses []lintCause `json:"witnesses"`
	// Reasons are the conditions for linear cost that the classifier cannot establish.
	Reasons []lintCause `json:"reasons"`
}

type lintBudget struct {
	PerUnit uint64 `json:"perUnit"`
	Fixed   uint64 `json:"fixed"`
	// Unproved reports that the bound holds a count that the proof does not bound by a stated
	// constant (scanning sources, repetitions whose walks keep records, the growth of a leader, or
	// values that grow with the input), so that it is conditional on that count.
	Unproved bool `json:"unproved,omitempty"`
}

type lintCause struct {
	Line    int    `json:"line,omitempty"`
	Col     int    `json:"col,omitempty"`
	Rule    string `json:"rule,omitempty"`
	Message string `json:"message"`
}

// classNames are the names of the classes in the output of sxir lint -classify.
var classNames = map[complexity.ComplexityClass]string{
	complexity.ClassLinear:    "linear",
	complexity.ClassLinearEnv: "linear-env",
	complexity.ClassUnknown:   "unknown",
	complexity.ClassPoly:      "polynomial",
	complexity.ClassExp:       "exponential",
}

// classifyShown is the number of witnesses and of reasons that the text output of -classify shows.
const classifyShown = 3

func lintClassificationOf(c *complexity.Complexity) *lintClassification {
	causes := func(cs []complexity.ComplexityCause) []lintCause {
		out := []lintCause{}
		for _, x := range cs {
			out = append(out, lintCause{x.Pos.Line, x.Pos.Col, x.Rule, x.Message})
		}
		return out
	}
	out := &lintClassification{Class: classNames[c.Class], Degree: c.Degree, WitnessedDegree: c.WitnessedDegree, Witnesses: causes(c.Causes), Reasons: causes(c.Reasons)}
	if c.Class == complexity.ClassLinear && c.Combinations > 1 {
		out.Combinations = c.Combinations
	}
	if c.Budget != nil {
		out.Budget = &lintBudget{c.Budget.PerUnit, c.Budget.Fixed, c.Budget.Unproved}
	}
	out.NoBudget = c.NoBudget
	return out
}

// printClassification prints the class of the cost from start, and the first witnesses and
// reasons.
func printClassification(w io.Writer, path, start string, c *lintClassification) {
	class := c.Class
	if c.Degree > 0 {
		class = fmt.Sprintf("%s (n^%d)", class, c.Degree)
	}
	if c.WitnessedDegree > 0 {
		class = fmt.Sprintf("%s (witnessed n^%d)", class, c.WitnessedDegree)
	}
	if c.Combinations > 0 {
		class = fmt.Sprintf("%s (K <= %d)", class, c.Combinations)
	}
	fmt.Fprintf(w, "%s: the cost from start rule %s is %s\n", path, start, class)
	if b := c.Budget; b != nil {
		derived := "derived"
		if b.Unproved {
			derived = "derived; conditional on unproved counts"
		}
		fmt.Fprintf(w, "\tbudget: at most %d * n + %d compute units for an input of n position units (%s; not applied as the default limit)\n", b.PerUnit, b.Fixed, derived)
	}
	if c.NoBudget != "" {
		fmt.Fprintf(w, "\tbudget: not derived: %s\n", c.NoBudget)
	}
	for _, list := range []struct {
		what   string
		causes []lintCause
	}{{"witness", c.Witnesses}, {"reason", c.Reasons}} {
		for i, x := range list.causes {
			if i == classifyShown {
				fmt.Fprintf(w, "\t... and %d more\n", len(list.causes)-i)
				break
			}
			where := path
			if x.Line > 0 {
				where = fmt.Sprintf("%s:%d:%d", where, x.Line, x.Col)
			}
			fmt.Fprintf(w, "\t%s: %s: %s\n", list.what, where, x.Message)
		}
	}
}

type lintFinding struct {
	Line     int           `json:"line,omitempty"`
	Col      int           `json:"col,omitempty"`
	Severity lint.Severity `json:"severity"`
	Check    string        `json:"check"`
	Rule     string        `json:"rule,omitempty"`
	Message  string        `json:"message"`
	Fix      string        `json:"fix,omitempty"`
}

// checkList is a flag that collects check names, given comma-separated or in several flags.
type checkList []string

func (l *checkList) String() string { return strings.Join(*l, ",") }

func (l *checkList) Set(s string) error {
	for _, name := range strings.Split(s, ",") {
		if name = strings.TrimSpace(name); name != "" {
			*l = append(*l, name)
		}
	}
	return nil
}

func lintCmd(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("lint", flag.ContinueOnError)
	grammarPath := fs.String("g", "", "grammar file (.sxir or .json)")
	start := fs.String("s", "", "start rule (default: the grammar's default start rule)")
	format := fs.String("f", "text", "output format: text or json")
	strict := fs.Bool("strict", false, "fail on warnings too, not only on errors")
	list := fs.Bool("list", false, "list the checks and exit")
	classify := fs.Bool("classify", false, "classify the cost of the grammar from the start rule and run the super-linear check")
	commits := fs.Bool("commits", false, "report the commit sites: the repetitions at whose iterations a parse from a reader drops the input before")
	var disable checkList
	fs.Var(&disable, "disable", "comma-separated checks not to run (the flag can be repeated)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *list {
		w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		for _, c := range lint.Checks() {
			fmt.Fprintf(w, "%s\t%s\t%s\n", c.Name, c.Severity, c.Summary)
		}
		return w.Flush()
	}
	if *grammarPath == "" {
		return errors.New("-g is required")
	}
	if *format != "text" && *format != "json" {
		return fmt.Errorf("unknown format %q", *format)
	}
	g, err := loadGrammar(*grammarPath, "lint")
	if err != nil {
		return err
	}
	if *start == "" {
		p, err := entry.CompileParser(g, "", entry.Options{})
		if err != nil {
			return fileError(*grammarPath, err)
		}
		*start = p.Start()
	}
	// The super-linear check classifies the grammar; the class and its witnesses come from that
	// classification, or from one of their own when the check is disabled.
	var classified *complexity.Complexity
	ctx := complexity.WithComplexitySink(context.Background(), func(c *complexity.Complexity) { classified = c })
	findings, err := (lint.Config{Disable: disable, Classify: *classify}).Run(ctx, g, *start)
	if err != nil {
		return fileError(*grammarPath, err)
	}
	var classification *lintClassification
	if *classify {
		if classified == nil {
			classified, err = complexity.ClassifyComplexity(context.Background(), g, *start)
			if err != nil {
				return fileError(*grammarPath, err)
			}
		}
		classification = lintClassificationOf(classified)
	}
	var commitReport *lintCommits
	if *commits {
		r, err := commitsites.Analyze(g, nil)
		if err != nil {
			return fileError(*grammarPath, err)
		}
		commitReport = lintCommitsOf(r)
	}
	counts := map[lint.Severity]int{}
	out := lintOutput{Grammar: *grammarPath, Start: *start, Findings: []lintFinding{}, Classification: classification, Commits: commitReport}
	for _, f := range findings {
		counts[f.Severity]++
		out.Findings = append(out.Findings, lintFinding{f.Pos.Line, f.Pos.Col, f.Severity, f.Check, f.Rule, f.Message, f.Fix})
	}
	if *format == "json" {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(out); err != nil {
			return err
		}
	} else {
		for _, f := range findings {
			where := *grammarPath
			if f.Pos.IsValid() {
				where = fmt.Sprintf("%s:%d:%d", where, f.Pos.Line, f.Pos.Col)
			}
			fmt.Fprintf(stdout, "%s: %s: %s [%s]\n", where, f.Severity, f.Message, f.Check)
			if f.Fix != "" {
				fmt.Fprintf(stdout, "\tfix: %s\n", f.Fix)
			}
		}
		if classification != nil {
			printClassification(stdout, *grammarPath, *start, classification)
		}
		if commitReport != nil {
			printCommits(stdout, *grammarPath, commitReport)
		}
	}
	failed := counts[lint.Error]
	if *strict {
		failed += counts[lint.Warning]
	}
	if failed > 0 {
		return fmt.Errorf("lint: %s, %s, %s", plural(counts[lint.Error], "error"),
			plural(counts[lint.Warning], "warning"), plural(counts[lint.Hint], "hint"))
	}
	return nil
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}
