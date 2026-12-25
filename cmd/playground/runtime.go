package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/driver/debugtext"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// This file holds the runtime features other than a single parse: trace, profile, streams and
// incremental Documents.

// traceRequest is a parse whose rule calls are reported.
type traceRequest struct {
	parseRequest
	// Rules shows only the calls of these rules and the calls nested in them, as sxir trace -rule.
	Rules []string `json:"rules,omitempty"`
	// ShowDepth shows calls nested at most this deep, counting from the top call shown, as
	// sxir trace -show-depth; 0 shows all.
	ShowDepth int `json:"showDepth,omitempty"`
	// MaxEvents bounds the events of the response; 0 selects defaultTraceEvents.
	MaxEvents int `json:"maxEvents,omitempty"`
}

const (
	defaultTraceEvents = 2000
	maxTraceEvents     = 20000
)

type traceResult struct {
	parseResult
	// Text is the trace as sxir trace prints it, of at most the request's MaxEvents events.
	Text string `json:"text,omitempty"`
	// Events counts the events in Text.
	Events int `json:"events"`
	// Truncated reports that the parse had more events than Text shows.
	Truncated bool `json:"truncated,omitempty"`
}

func runTrace(ctx context.Context, req traceRequest) traceResult {
	p, opts, res := prepare(ctx, req.parseRequest)
	out := traceResult{parseResult: res}
	if p == nil {
		return out
	}
	limit := req.MaxEvents
	if limit <= 0 {
		limit = defaultTraceEvents
	}
	limit = min(limit, maxTraceEvents)
	var text bytes.Buffer
	w := bufio.NewWriter(&text)
	filter := debugtext.TraceFilter{Rules: req.Rules, ShowDepth: req.ShowDepth}
	printer := debugtext.NewTrace(w, false)
	opts = append(opts, engine.WithTrace(func(e instrument.TraceEvent) {
		d := filter.Depth(e)
		if d == 0 {
			return
		}
		if out.Events == limit {
			out.Truncated = true
			return
		}
		out.Events++
		printer.Event(e, d)
	}))
	t0 := time.Now()
	node, err := p.Parse(req.Input, opts...)
	out.Micros = time.Since(t0).Microseconds()
	out.fill(node, err)
	printer.Flush()
	_ = w.Flush() // a write to a buffer does not fail
	out.Text = text.String()
	return out
}

type profileResult struct {
	parseResult
	// Text is the profile as sxir profile prints it, with every rule, sorted by self time.
	Text    string                      `json:"text,omitempty"`
	Profile *instrument.ProfileSnapshot `json:"profile,omitempty"`
}

func runProfile(ctx context.Context, req parseRequest) profileResult {
	p, opts, res := prepare(ctx, req)
	out := profileResult{parseResult: res}
	if p == nil {
		return out
	}
	var prof instrument.Profile
	opts = append(opts, engine.WithProfile(&prof))
	t0 := time.Now()
	node, err := p.Parse(req.Input, opts...)
	out.Micros = time.Since(t0).Microseconds()
	out.fill(node, err)
	snap := prof.Snapshot()
	out.Profile = &snap
	rules := slices.Clone(snap.Rules)
	slices.SortStableFunc(rules, func(a, b instrument.RuleProfile) int {
		return cmp.Or(cmp.Compare(b.SelfTime, a.SelfTime), cmp.Compare(a.Rule, b.Rule))
	})
	var text bytes.Buffer
	_ = debugtext.WriteProfile(&text, &snap, rules, err) // a write to a buffer does not fail
	out.Text = text.String()
	return out
}

// streamRequest is a parse of a grammar with a #stream repetition from a reader that returns the
// input ChunkSize units (code points or bytes, the unit of the parse) at a time.
type streamRequest struct {
	parseRequest
	ChunkSize int `json:"chunkSize,omitempty"` // 0 selects defaultChunkSize
}

const (
	defaultChunkSize  = 16
	maxStreamElements = 1000
)

type streamElement struct {
	JSON  string `json:"json"`
	SExpr string `json:"sexpr"`
	// Read is the input the reader had returned when the element was delivered, in the unit of the
	// parse.
	Read int `json:"read"`
}

type streamResult struct {
	parseResult
	Elements []streamElement `json:"elements"`
	// Count is the number of elements delivered; Elements holds the first ones.
	Count int `json:"count"`
}

// chunkReader returns its input a chunk at a time and counts the units returned.
type chunkReader struct {
	rest, pending string
	size, read    int
	bytes         bool
}

func (r *chunkReader) Read(p []byte) (int, error) {
	if r.pending == "" {
		if r.rest == "" {
			return 0, io.EOF
		}
		n := 0
		for i := 0; i < r.size && n < len(r.rest); i++ {
			if r.bytes {
				n++
			} else {
				_, w := utf8.DecodeRuneInString(r.rest[n:])
				n += w
			}
		}
		r.pending, r.rest = r.rest[:n], r.rest[n:]
		if r.bytes {
			r.read += n
		} else {
			r.read += utf8.RuneCountInString(r.pending)
		}
	}
	n := copy(p, r.pending)
	r.pending = r.pending[n:]
	return n, nil
}

func runStream(ctx context.Context, req streamRequest) streamResult {
	p, opts, res := prepare(ctx, req.parseRequest)
	out := streamResult{parseResult: res, Elements: []streamElement{}}
	if p == nil {
		return out
	}
	size := req.ChunkSize
	if size <= 0 {
		size = defaultChunkSize
	}
	r := &chunkReader{rest: req.Input, size: size, bytes: req.Unit == "bytes"}
	t0 := time.Now()
	err := p.ParseStream(r, func(n value.Node) error {
		out.Count++
		if len(out.Elements) == maxStreamElements {
			return nil
		}
		var one parseResult
		one.fill(n, nil)
		if one.Error != "" {
			return errors.New(one.Error)
		}
		out.Elements = append(out.Elements, streamElement{JSON: one.JSON, SExpr: one.SExpr, Read: r.read})
		return nil
	}, opts...)
	out.Micros = time.Since(t0).Microseconds()
	out.Matched = !isFailure(err)
	out.fail(err)
	return out
}

// document is the incremental Document that documentOpen made, nil if there is none.
var document *openedDocument

type openedDocument struct {
	doc    *engine.Document
	result parseResult // of the request that opened it, without a parse
}

// editRequest replaces the range [Start, End) of the Document's text, in its unit, with Text.
type editRequest struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Text  string `json:"text"`
}

type documentResult struct {
	parseResult
	Stats *documentStats `json:"stats,omitempty"`
}

// documentStats mirrors runtime.ParseStats.
type documentStats struct {
	Evaluated       int `json:"evaluated"`
	Reused          int `json:"reused"`
	MemoHits        int `json:"memoHits"`
	ResumedElements int `json:"resumedElements"`
}

func openDocument(ctx context.Context, req parseRequest) documentResult {
	document = nil
	// The Document keeps its options for later parses, so the context is given to each parse.
	p, opts, res := prepare(context.Background(), req)
	if p == nil {
		return documentResult{parseResult: res}
	}
	d, err := p.NewDocument(req.Input, opts...)
	if err != nil {
		res.fail(err)
		return documentResult{parseResult: res}
	}
	document = &openedDocument{doc: d, result: res}
	return document.parse(ctx)
}

func editDocument(ctx context.Context, req editRequest) (documentResult, error) {
	if document == nil {
		return documentResult{}, fmt.Errorf("no document is open")
	}
	if err := document.doc.Edit(req.Start, req.End, req.Text); err != nil {
		return documentResult{}, err
	}
	return document.parse(ctx), nil
}

func (o *openedDocument) parse(ctx context.Context) documentResult {
	out := documentResult{parseResult: o.result}
	t0 := time.Now()
	node, err := o.doc.Parse(engine.WithContext(ctx))
	out.Micros = time.Since(t0).Microseconds()
	out.fill(node, err)
	s := o.doc.Stats()
	out.Stats = &documentStats{Evaluated: s.Evaluated, Reused: s.Reused, MemoHits: s.MemoHits, ResumedElements: s.ResumedElements}
	return out
}
