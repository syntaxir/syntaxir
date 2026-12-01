package engine

import (
	"io"

	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/schema"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// Reference returns the public reference parser of p: p on the closure backend, with the options
// of package runtime.
func Reference(p *Parser) runtime.Parser { return reference{p.OnBackend(Closure)} }

// reference is a runtime.Parser that runs p.
type reference struct{ p *Parser }

func (r reference) Parse(input string, opts ...runtime.ParseOption) (*value.Node, error) {
	return r.p.Parse(input, Use(opts...))
}

func (r reference) Recognize(input string, opts ...runtime.ParseOption) error {
	return r.p.Recognize(input, Use(opts...))
}

func (r reference) ParseReader(rd io.Reader, opts ...runtime.ParseOption) (*value.Node, error) {
	return r.p.ParseReader(rd, Use(opts...))
}

func (r reference) RecognizeReader(rd io.Reader, opts ...runtime.ParseOption) error {
	return r.p.RecognizeReader(rd, Use(opts...))
}

func (r reference) ParseReaderAt(rd io.ReaderAt, size int64, opts ...runtime.ParseOption) (*value.Node, error) {
	return r.p.ParseReaderAt(rd, size, Use(opts...))
}

func (r reference) RecognizeReaderAt(rd io.ReaderAt, size int64, opts ...runtime.ParseOption) error {
	return r.p.RecognizeReaderAt(rd, size, Use(opts...))
}

func (r reference) ParseStream(rd io.Reader, emit func(*value.Node) error, opts ...runtime.ParseOption) error {
	return r.p.ParseStream(rd, emit, Use(opts...))
}

func (r reference) NewDocument(text string, opts ...runtime.ParseOption) (runtime.Document, error) {
	d, err := r.p.NewDocument(text, Use(opts...))
	if err != nil {
		return nil, err
	}
	return referenceDocument{d}, nil
}

func (r reference) OutputSchema(opts ...runtime.SchemaOption) (*schema.Output, error) {
	return r.p.OutputSchema(opts...)
}

// referenceDocument is a runtime.Document that runs d.
type referenceDocument struct{ d *Document }

func (d referenceDocument) Text() string                           { return d.d.Text() }
func (d referenceDocument) Unit() input.PositionUnit               { return d.d.Unit() }
func (d referenceDocument) Edit(start, end int, text string) error { return d.d.Edit(start, end, text) }
func (d referenceDocument) Stats() runtime.ParseStats              { return d.d.Stats() }
func (d referenceDocument) CacheStats() runtime.CacheStats         { return d.d.CacheStats() }
func (d referenceDocument) ResetHistory()                          { d.d.ResetHistory() }
func (d referenceDocument) Parse(opts ...runtime.ParseOption) (*value.Node, error) {
	return d.d.Parse(Use(opts...))
}
