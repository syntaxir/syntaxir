package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// explainCmd parses the input and, for each syntax error, prints the rule calls that recorded
// what the error says was expected, each with the calls it was nested in.
func explainCmd(args []string, stdin io.Reader, stdout io.Writer) error {
	f := newDebugFlags("explain")
	limit := f.fs.Int("n", 10, "most calls to show per error (0 shows all)")
	p, src, opts, err := f.load(args, stdin)
	if err != nil {
		return err
	}
	// Parse once to find the errors, then again with a trace that keeps only the calls that
	// recorded expectations at their positions. A single traced parse would have to keep every
	// failing call, since the error positions are known only at its end: a 2.3 MB JSON input with
	// an error at the end has 2.3 million of them, while the untraced parse takes about a quarter
	// of the command's time.
	first := opts
	if _, loaded := p.CompiledMode(); loaded {
		// A compiled grammar here is in document mode, which serves only traced parses.
		first = append(slices.Clip(opts), engine.WithTrace(func(engine.TraceEvent) {}))
	}
	_, perr := p.Parse(src, first...)
	var errs []*value.SyntaxError
	var se *value.SyntaxError
	var list value.SyntaxErrors
	recovered := false // the parse recovered from every error (Parse returned SyntaxErrors)
	switch {
	case perr == nil:
		fmt.Fprintln(stdout, "ok: the input matches")
		return nil
	case errors.As(perr, &se):
		errs = []*value.SyntaxError{se}
	case errors.As(perr, &list):
		errs, recovered = list, true
	default:
		return perr
	}
	// The first error is that of the strict pass, and any that follow it are those that the recovery
	// pass recovered from, so each is explained by the calls of its pass. The recovery pass may
	// recover from the first error too; the calls of the strict pass still explain it, since the
	// recovery pass can answer a call without repeating the calls in it, and those that a #recover
	// recovered in are marked.
	x := &explainer{strict: errs[0]}
	x.expect(instrument.PassStrict, errs[0])
	if recovered {
		for _, e := range errs {
			x.expect(instrument.PassRecovery, e)
		}
	}
	p.Parse(src, append(opts, engine.WithTrace(x.event))...)
	for i, e := range errs {
		if i > 0 {
			fmt.Fprintln(stdout)
		}
		pass := instrument.PassRecovery
		if i == 0 {
			pass = instrument.PassStrict
		}
		ex := x.at[pass][e.Pos]
		switch {
		case !recovered:
			fmt.Fprintln(stdout, e)
		case i == 0 && !x.strictRecovered:
			fmt.Fprintf(stdout, "%s (without recovery)\n", e)
		default:
			fmt.Fprintf(stdout, "%s (recovered)\n", e)
			if i == 0 {
				ex.markRecovered(x.at[instrument.PassRecovery][e.Pos])
			}
		}
		x.print(stdout, e, ex, *limit)
	}
	return nil
}

type explainer struct {
	// strict is the error of the strict pass, and strictRecovered reports that the recovery pass
	// recovered from the same error.
	strict          *value.SyntaxError
	strictRecovered bool
	pass            instrument.Pass // the pass of the calls read so far
	stack           []explainFrame
	at              [2]map[int]*explained // per pass and error position
	// placed holds the recovered errors already attributed to a call.
	placed map[*value.SyntaxError]bool
}

type explainFrame struct {
	rule string
	pos  int
	// nested holds the expectations that calls nested in this one recorded ("pos expected" or
	// "pos #message"): the call's own record includes them.
	nested map[string]bool
}

// explained holds the calls that recorded expectations at an error position.
type explained struct {
	calls []explainedCall
	// items holds what the errors at the position say was expected ("expected" or "#message"):
	// #error replaces the expectations of its expression, which calls in it still recorded.
	items map[string]bool
}

// markRecovered marks the calls of ex, those of the strict pass, in which a #recover of the recovery
// pass recovered from the error, as the calls rec of that pass show.
func (ex *explained) markRecovered(rec *explained) {
	for _, r := range rec.calls {
		for i := range ex.calls {
			if r.recovered && slices.Equal(ex.calls[i].stack, r.stack) {
				ex.calls[i].recovered = true
			}
		}
	}
}

type explainedCall struct {
	stack    []string // innermost first: "rule line:col"
	expected []string // recorded by the call itself, not by the calls nested in it
	messages []string
	matched  bool
	text     string // the input matched, if the call matched
	memo     bool
	// recovered reports that a #recover in the call recovered from the error.
	recovered bool
}

// expect makes the calls of pass explain the error e.
func (x *explainer) expect(pass instrument.Pass, e *value.SyntaxError) {
	if x.at[pass] == nil {
		x.at[pass] = map[int]*explained{}
	}
	ex := x.at[pass][e.Pos]
	if ex == nil {
		ex = &explained{items: map[string]bool{}}
		x.at[pass][e.Pos] = ex
	}
	for _, s := range e.Expected {
		ex.items[s] = true
	}
	for _, s := range e.Messages {
		ex.items["#"+s] = true
	}
}

func (x *explainer) event(e engine.TraceEvent) {
	if e.Pass != x.pass {
		// A pass starts with the call of the start rule, so no call of the last pass is open.
		x.pass, x.stack, x.placed = e.Pass, nil, nil
	}
	if e.Kind == engine.TraceEnter {
		x.stack = append(x.stack, explainFrame{rule: e.Rule, pos: e.Pos})
		return
	}
	top := x.stack[len(x.stack)-1]
	x.stack = x.stack[:len(x.stack)-1]
	if f := e.Failure(); f != nil {
		x.record(e, top, f, false)
	}
	// A recovered error is no longer in the record of the call whose #recover recovered from it:
	// the first call to report it (the innermost, since calls end innermost first) is that call.
	for _, r := range e.Recovered() {
		if sameError(r, x.strict) {
			x.strictRecovered = true
		}
		if !x.placed[r] {
			if x.placed == nil {
				x.placed = map[*value.SyntaxError]bool{}
			}
			x.placed[r] = true
			x.record(e, top, r, true)
		}
	}
}

// sameError reports whether the parser counts a and b as one error: the same position and messages,
// and, without messages, the same expectations.
func sameError(a, b *value.SyntaxError) bool {
	return a.Pos == b.Pos && slices.Equal(a.Messages, b.Messages) && (len(a.Messages) > 0 || slices.Equal(a.Expected, b.Expected))
}

// record lists, for the call top that e ends, the expectations of f (its failure or an error it
// recovered from) that it recorded itself, and passes all of them on to its caller.
func (x *explainer) record(e engine.TraceEvent, top explainFrame, f *value.SyntaxError, recovered bool) {
	ex := x.at[x.pass][f.Pos]
	if ex == nil {
		return
	}
	var parent map[string]bool
	if n := len(x.stack); n > 0 {
		if x.stack[n-1].nested == nil {
			x.stack[n-1].nested = map[string]bool{}
		}
		parent = x.stack[n-1].nested
	}
	c := explainedCall{matched: e.Matched && !recovered, text: e.Text(), memo: e.Memo, recovered: recovered}
	own := func(key, item, s string, dst *[]string) {
		if !top.nested[key] && ex.items[item] {
			*dst = append(*dst, s)
		}
		if parent != nil {
			parent[key] = true
		}
	}
	for _, s := range f.Expected {
		own(fmt.Sprintf("%d %s", f.Pos, s), s, s, &c.expected)
	}
	for _, s := range f.Messages {
		own(fmt.Sprintf("%d #%s", f.Pos, s), "#"+s, s, &c.messages)
	}
	if len(c.expected) == 0 && len(c.messages) == 0 {
		return
	}
	c.stack = append(c.stack, fmt.Sprintf("%s %s", top.rule, position(e, top.pos)))
	for i := len(x.stack) - 1; i >= 0; i-- {
		c.stack = append(c.stack, fmt.Sprintf("%s %s", x.stack[i].rule, position(e, x.stack[i].pos)))
	}
	if !slices.ContainsFunc(ex.calls, func(o explainedCall) bool {
		return slices.Equal(o.stack, c.stack) && slices.Equal(o.expected, c.expected) && slices.Equal(o.messages, c.messages)
	}) {
		ex.calls = append(ex.calls, c)
	}
}

func (x *explainer) print(w io.Writer, e *value.SyntaxError, ex *explained, limit int) {
	if len(ex.calls) > 0 {
		fmt.Fprintf(w, "\nCalls that recorded what was expected at %d:%d (innermost first):\n", e.Line, e.Col)
	}
	for i, c := range ex.calls {
		if limit > 0 && i == limit {
			fmt.Fprintf(w, "\n(%d more; -n 0 shows all)\n", len(ex.calls)-limit)
			break
		}
		var what []string
		if len(c.expected) > 0 {
			what = append(what, "expected "+strings.Join(c.expected, ", "))
		}
		what = append(what, c.messages...)
		how := ""
		if c.matched {
			how = "matched " + snippet(c.text, 30) + ", then "
		}
		note := ""
		if c.memo {
			note = " [memo]"
		}
		if c.recovered {
			note += " (recovered by #recover)"
		}
		fmt.Fprintf(w, "\n  %s: %s%s%s\n", c.stack[0], how, strings.Join(what, "; "), note)
		for _, call := range c.stack[1:] {
			fmt.Fprintf(w, "    in %s\n", call)
		}
	}
	// The end of the input is expected after the start rule returns, outside every call.
	if slices.Contains(e.Expected, "end of input") && !slices.ContainsFunc(ex.calls, func(c explainedCall) bool {
		return slices.Contains(c.expected, "end of input")
	}) {
		fmt.Fprintf(w, "\n  The start rule matched up to %d:%d, but the input does not end there.\n", e.Line, e.Col)
	}
}
