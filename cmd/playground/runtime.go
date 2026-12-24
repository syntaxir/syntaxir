package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"
	"unicode/utf8"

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
	// Events are the first events of the parse, at most the request's MaxEvents.
	Events []instrument.TraceEvent `json:"events"`
	// Truncated reports that the parse had more events than Events holds.
	Truncated bool `json:"truncated,omitempty"`
}

func runTrace(ctx context.Context, req traceRequest) traceResult {
	p, opts, res := prepare(ctx, req.parseRequest)
	out := traceResult{parseResult: res, Events: []instrument.TraceEvent{}}
	if p == nil {
		return out
	}
	limit := req.MaxEvents
	if limit <= 0 {
		limit = defaultTraceEvents
	}
	limit = min(limit, maxTraceEvents)
	// root is the depth of the call of one of the rules that is being shown, 0 if there is none.
	root := 0
	opts = append(opts, engine.WithTrace(func(e instrument.TraceEvent) {
		d := e.Depth
		if len(req.Rules) > 0 {
			if root == 0 {
				if e.Kind == instrument.TraceExit || !slices.Contains(req.Rules, e.Rule) {
					return
				}
				root = e.Depth
			}
			d = e.Depth - root + 1
			if e.Kind != instrument.TraceEnter && d == 1 {
				root = 0
			}
		}
		if req.ShowDepth > 0 && d > req.ShowDepth {
			return
		}
		if len(out.Events) == limit {
			out.Truncated = true
			return
		}
		// The event's methods read the state of the parser and are not kept.
		out.Events = append(out.Events, e.WithSource(nil))
	}))
	t0 := time.Now()
	node, err := p.Parse(req.Input, opts...)
	out.Micros = time.Since(t0).Microseconds()
	out.fill(node, err)
	return out
}

type profileResult struct {
	parseResult
	Profile *instrument.ProfileSnapshot `json:"profile,omitempty"`
	Hints   []string                    `json:"hints,omitempty"`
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
	out.Profile, out.Hints = &snap, snap.Hints()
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
