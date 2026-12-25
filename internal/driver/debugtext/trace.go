// Package debugtext is the text form of a parse's trace and profile. The sxir command prints it,
// and the web playground shows the same text.
package debugtext

import (
	"bufio"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/runtime/engine"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TraceFilter selects the calls of a trace that are shown.
type TraceFilter struct {
	// Rules shows only the calls of these rules and the calls nested in them.
	Rules []string
	// ShowDepth shows calls nested at most this deep, counting from the top call shown (1); 0
	// shows all.
	ShowDepth int
	// root is the depth of the call of one of Rules being shown (0 if none is in progress, or
	// if Rules is empty).
	root int
}

// Depth returns the depth at which the event is shown (1 for the top call shown), or 0 if it is
// hidden. It must be given every event of the parse, in order.
func (f *TraceFilter) Depth(e engine.TraceEvent) int {
	d := e.Depth
	if len(f.Rules) > 0 {
		if f.root == 0 {
			if e.Kind == engine.TraceExit || !slices.Contains(f.Rules, e.Rule) {
				return 0
			}
			f.root = e.Depth
		}
		d = e.Depth - f.root + 1
		// An exit ends the call; a skipped call has no other event.
		if e.Kind != engine.TraceEnter && d == 1 {
			f.root = 0
		}
	}
	if f.ShowDepth > 0 && d > f.ShowDepth {
		return 0
	}
	return d
}

// Trace writes the events of a trace as an indented call tree. A call that shows no nested calls
// takes one line; otherwise its start and its end take a line each, around the nested calls.
type Trace struct {
	w *bufio.Writer
	// Failures shows what was expected where each failed call failed.
	failures bool
	// pending is an enter event not printed yet, since the next event shown may be its exit.
	pending      *engine.TraceEvent
	pendingPos   string
	pendingDepth int
}

// NewTrace returns a Trace that writes to w; failures also shows what each failed call expected.
func NewTrace(w *bufio.Writer, failures bool) *Trace { return &Trace{w: w, failures: failures} }

// Event writes the event, which is shown at depth d (TraceFilter.Depth, at least 1). It reads the
// state of the parser, so call it from the trace function.
func (t *Trace) Event(e engine.TraceEvent, d int) {
	if e.Kind == engine.TraceEnter {
		t.Flush()
		t.pending, t.pendingPos, t.pendingDepth = &e, Position(e, e.Pos), d
		return
	}
	indent := strings.Repeat("  ", d-1)
	if t.pending != nil && t.pending.Depth == e.Depth {
		// A call that shows no nested calls: one line
		fmt.Fprintf(t.w, "%s%s %s -> %s\n", indent, callName(e), t.pendingPos, t.result(e))
		t.pending = nil
		return
	}
	t.Flush()
	fmt.Fprintf(t.w, "%s%s -> %s\n", indent, callName(e), t.result(e))
}

// Flush writes the start of the calls that have not ended, at the end of a trace.
func (t *Trace) Flush() {
	if t.pending == nil {
		return
	}
	fmt.Fprintf(t.w, "%s%s %s\n", strings.Repeat("  ", t.pendingDepth-1), callName(*t.pending), t.pendingPos)
	t.pending = nil
}

func callName(e engine.TraceEvent) string {
	s := e.Rule
	if e.Level != 0 {
		s += fmt.Sprintf("(level %d)", e.Level)
	}
	if e.Lookahead {
		s += " [lookahead]"
	}
	return s
}

// Position is the location of pos in the text of the parse that reported e, as it is printed.
func Position(e engine.TraceEvent, pos int) string {
	line, col := e.LineCol(pos)
	return sxirinput.Location{Pos: pos, Line: line, Col: col}.String()
}

// result describes the outcome of the call that e ends.
func (t *Trace) result(e engine.TraceEvent) string {
	var b strings.Builder
	if e.Matched {
		fmt.Fprintf(&b, "matched %s-%s %s", Position(e, e.Pos), Position(e, e.End), Snippet(e.Text(), 40))
	} else {
		b.WriteString("failed")
		if f := e.Failure(); t.failures && f != nil {
			fmt.Fprintf(&b, " (at %d:%d: %s)", f.Line, f.Col, strings.TrimPrefix(f.Message(), "syntax error: "))
		}
	}
	if e.Memo {
		b.WriteString(" [memo]")
	}
	if e.Evals > 1 {
		fmt.Fprintf(&b, " [%d evaluations]", e.Evals)
	}
	if e.ReusedElements > 0 {
		fmt.Fprintf(&b, " [%d reused elements]", e.ReusedElements)
	}
	return b.String()
}

// Snippet quotes text, shortened to n characters.
func Snippet(text string, n int) string {
	if utf8.RuneCountInString(text) > n {
		text = string([]rune(text)[:n-3]) + "..."
	}
	return strconv.Quote(text)
}
