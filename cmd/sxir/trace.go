package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"

	"syntaxir.dev/sxir/internal/driver/debugtext"
	"syntaxir.dev/sxir/internal/runtime/engine"
)

// traceCmd prints the rule calls of a parse as an indented call tree, or as JSON lines.
func traceCmd(args []string, stdin io.Reader, stdout io.Writer) error {
	f := newDebugFlags("trace")
	format := f.fs.String("f", "text", "output format: text (an indented call tree) or json (one event per line)")
	showDepth := f.fs.Int("show-depth", 0, "show calls nested at most this deep, counting from the top call shown (1), which is the start rule or a call of a -rule rule; 0 shows all")
	var rules stringsFlag
	f.fs.Var(&rules, "rule", "show only the calls of this rule and the calls nested in them (repeatable, or comma-separated)")
	failures := f.fs.Bool("failures", false, "show what was expected where each failed call failed")
	p, src, opts, err := f.load(args, stdin)
	if err != nil {
		return err
	}
	if *format != "text" && *format != "json" {
		return fmt.Errorf("unknown format %q", *format)
	}
	w := bufio.NewWriter(stdout)
	t := newTracePrinter(w, *format == "json", rules, *showDepth, *failures)
	_, perr := p.Parse(src, append(opts, engine.WithTrace(t.event))...)
	t.flush()
	if err := w.Flush(); err != nil {
		return err
	}
	if t.err != nil {
		return t.err
	}
	return perr
}

// tracePrinter prints the events of a trace that its filter shows, as text or as JSON lines.
type tracePrinter struct {
	w        *bufio.Writer
	json     bool
	failures bool
	filter   debugtext.TraceFilter
	text     *debugtext.Trace
	err      error
}

// newTracePrinter returns a printer that writes to w the calls of rules (all, if empty) nested at
// most showDepth deep (0 for all).
func newTracePrinter(w *bufio.Writer, json bool, rules []string, showDepth int, failures bool) *tracePrinter {
	return &tracePrinter{w: w, json: json, failures: failures, filter: debugtext.TraceFilter{Rules: rules, ShowDepth: showDepth}, text: debugtext.NewTrace(w, failures)}
}

// flush writes the start of the calls that have not ended.
func (t *tracePrinter) flush() { t.text.Flush() }

func (t *tracePrinter) event(e engine.TraceEvent) {
	d := t.filter.Depth(e)
	if d == 0 || t.err != nil {
		return
	}
	if t.json {
		t.printJSON(e)
		return
	}
	t.text.Event(e, d)
}

// traceJSON is a trace event in JSON.
type traceJSON struct {
	Event          string       `json:"event"`
	Rule           string       `json:"rule"`
	Level          int          `json:"level,omitempty"`
	Depth          int          `json:"depth"`
	Pos            int          `json:"pos"`
	Line           int          `json:"line"`
	Col            int          `json:"col"`
	Lookahead      bool         `json:"lookahead,omitempty"`
	Matched        *bool        `json:"matched,omitempty"`
	End            *int         `json:"end,omitempty"`
	EndLine        int          `json:"endLine,omitempty"`
	EndCol         int          `json:"endCol,omitempty"`
	Memo           bool         `json:"memo,omitempty"`
	Evals          *int         `json:"evals,omitempty"`
	Examined       *int         `json:"examined,omitempty"`
	Failure        *failureJSON `json:"failure,omitempty"`
	ReusedElements int          `json:"reusedElements,omitempty"`
}

type failureJSON struct {
	Pos      int      `json:"pos"`
	Line     int      `json:"line"`
	Col      int      `json:"col"`
	Expected []string `json:"expected,omitempty"`
	Messages []string `json:"messages,omitempty"`
}

func (t *tracePrinter) printJSON(e engine.TraceEvent) {
	j := traceJSON{Event: e.Kind.String(), Rule: e.Rule, Level: e.Level, Depth: e.Depth, Pos: e.Pos, Lookahead: e.Lookahead}
	j.Line, j.Col = e.LineCol(e.Pos)
	if e.Kind == engine.TraceExit {
		j.Matched, j.End, j.Evals, j.Examined = &e.Matched, &e.End, &e.Evals, &e.Examined
		j.EndLine, j.EndCol = e.LineCol(e.End)
		j.Memo = e.Memo
		j.ReusedElements = e.ReusedElements
		if f := e.Failure(); t.failures && f != nil && !e.Matched {
			j.Failure = &failureJSON{Pos: f.Pos, Line: f.Line, Col: f.Col, Expected: f.Expected, Messages: f.Messages}
		}
	}
	data, err := json.Marshal(j)
	if err != nil {
		t.err = err
		return
	}
	t.w.Write(data)
	t.w.WriteByte('\n')
}
