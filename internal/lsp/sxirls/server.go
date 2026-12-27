// Package sxirls implements a Language Server Protocol server for SyntaxIR grammar files (.sxir).
//
// The server speaks LSP 3.17 over a byte stream (standard input and output for sxir lsp). It keeps
// the open documents in memory, analyzes a document again after every change, and publishes its
// syntax, compile and type errors as diagnostics. It answers formatting, go to definition, find
// references, document highlights, document symbols, hover, rename, completion and semantic token
// requests. Each document is analyzed on its own: a .sxir file is a whole grammar. The design is
// in docs/design/records/017-language-server.md.
//
// The package stays one package: its requests share the analysis of a document, and a split would
// add exported surface between them.
package sxirls

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"

	"syntaxir.dev/sxir/internal/lsp/protocol"
	"syntaxir.dev/sxir/pkg/runtime"
)

// Server is a language server for one client connection.
type Server struct {
	in   *bufio.Reader
	out  *protocol.Conn
	docs map[string]*document
	// state is the stage of the connection.
	state state
	// version is reported to the client as the server's version.
	version string
	// client holds what the client supports, from its initialize request.
	client clientCapabilities
	// recovery is how the documents are parsed, and parse holds its parse options.
	recovery       Recovery
	parse          []runtime.ParseOption
	queue          *analysisQueue
	actor          *responsiveActor
	requestContext context.Context
	generation     uint64
}

// clientCapabilities are the capabilities of the client that change the server's responses.
type clientCapabilities struct {
	Workspace struct {
		WorkspaceEdit struct {
			DocumentChanges bool `json:"documentChanges"`
		} `json:"workspaceEdit"`
	} `json:"workspace"`
	Experimental struct {
		SXIR struct {
			LintDiagnostics    bool `json:"lintDiagnostics"`
			ShowExplanation    bool `json:"showExplanation"`
			ResponsiveAnalysis bool `json:"responsiveAnalysis"`
		} `json:"sxir"`
	} `json:"experimental"`
	TextDocument struct {
		Hover struct {
			ContentFormat []string `json:"contentFormat"`
		} `json:"hover"`
		Completion struct {
			CompletionItem struct {
				// SnippetSupport allows completion items with placeholders.
				SnippetSupport      bool     `json:"snippetSupport"`
				DocumentationFormat []string `json:"documentationFormat"`
			} `json:"completionItem"`
		} `json:"completion"`
		CodeAction struct {
			// DataSupport and ResolveSupport allow code actions without an edit that the client
			// resolves one at a time.
			DataSupport    bool `json:"dataSupport"`
			ResolveSupport struct {
				Properties []string `json:"properties"`
			} `json:"resolveSupport"`
		} `json:"codeAction"`
		Rename struct {
			// PrepareSupport allows the server to announce prepareRename.
			PrepareSupport bool `json:"prepareSupport"`
		} `json:"rename"`
		DocumentSymbol struct {
			// HierarchicalDocumentSymbolSupport allows DocumentSymbol results (otherwise the
			// result is a flat list of SymbolInformation).
			HierarchicalDocumentSymbolSupport bool `json:"hierarchicalDocumentSymbolSupport"`
		} `json:"documentSymbol"`
	} `json:"textDocument"`
}

// resolvesEdits reports whether the client resolves the edit of a code action on request.
func (c *clientCapabilities) resolvesEdits() bool {
	return c.TextDocument.CodeAction.DataSupport && slices.Contains(c.TextDocument.CodeAction.ResolveSupport.Properties, "edit")
}

type state int

const (
	stateNew         state = iota // before the initialize request
	stateInitialized              // after the initialize request
	stateShutdown                 // after the shutdown request
)

// document is an open text document.
type document struct {
	uri     string
	version int
	text    string
	// parse are the options that the analyses of the document parse with.
	parse []runtime.ParseOption
	an    *analysis // analysis of text, nil until needed
	// good is the last analysis that did not fail.
	good       *analysis
	generation uint64
}

// analysis returns the analysis of the document. If analyzing the text fails (a bug), it returns
// the last good analysis with a diagnostic that reports the failure, so that the client sees that
// something is wrong and the other features keep working on the text as it was.
func (d *document) analysis() *analysis {
	if d.an == nil {
		an, err := analyzeSafely(d.text, d.parse...)
		if err != nil {
			an = failedAnalysis(d.text, d.good, err)
		} else {
			d.good = an
		}
		d.an = an
	}
	return d.an
}

// ErrExitWithoutShutdown is returned by Serve when the client sends exit without shutdown first.
var ErrExitWithoutShutdown = errors.New("exit notification before shutdown")

// Serve runs a server that reads messages from r and writes messages to w until the client sends
// the exit notification. It returns nil if the client shut the server down first, as the protocol
// requires, ErrExitWithoutShutdown if it did not, and an error if the input ends or cannot be read
// as messages. version is reported to the client as the server's version, and recovery is how the server
// parses the documents unless the client configures it.
func Serve(r io.Reader, w io.Writer, version string, recovery Recovery) error {
	s := &Server{in: bufio.NewReader(r), out: protocol.NewConn(w), docs: map[string]*document{}, version: version, recovery: recovery, parse: recovery.parseOptions()}
	return s.run()
}

func (s *Server) run() error {
	for {
		body, err := protocol.ReadMessage(s.in)
		if err == io.EOF {
			return errors.New("the input ended before the exit notification")
		}
		if err != nil {
			return err
		}
		var msg protocol.Incoming
		if err := json.Unmarshal(body, &msg); err != nil {
			if err := s.out.Reply(nil, nil, &protocol.RPCError{Code: protocol.CodeParseError, Message: "invalid JSON: " + err.Error()}); err != nil {
				return err
			}
			continue
		}
		if msg.Method == "exit" {
			if s.state == stateShutdown {
				return nil
			}
			return ErrExitWithoutShutdown
		}
		if err := s.handle(&msg); err != nil {
			return err
		}
		if s.state == stateInitialized && (s.client.Experimental.SXIR.ResponsiveAnalysis || s.client.Experimental.SXIR.LintDiagnostics) {
			return s.runResponsive()
		}
	}
}

// handle handles a message. It returns an error only if the response cannot be written.
func (s *Server) handle(msg *protocol.Incoming) error {
	switch {
	case msg.Method == "" && (len(msg.Result) > 0 || len(msg.Error) > 0):
		return nil // a response; the server sends no requests, so there is nothing to do
	case msg.Method == "" || msg.JSONRPC != "2.0" && msg.HasID():
		return s.out.Reply(msg.ID, nil, &protocol.RPCError{Code: protocol.CodeInvalidRequest, Message: "invalid request"})
	case msg.JSONRPC != "2.0":
		return nil // an invalid notification
	case !msg.HasID():
		s.notification(msg)
		return nil
	}
	result, rerr := s.request(msg)
	return s.out.Reply(msg.ID, result, rerr)
}

// request handles a request and returns its result or error.
func (s *Server) request(msg *protocol.Incoming) (result any, rerr *protocol.RPCError) {
	defer func() {
		if x := recover(); x != nil {
			result, rerr = nil, &protocol.RPCError{Code: protocol.CodeInternalError, Message: fmt.Sprintf("internal error: %v", x)}
		}
	}()
	switch s.state {
	case stateNew:
		if msg.Method != "initialize" {
			return nil, &protocol.RPCError{Code: protocol.CodeServerNotInitialized, Message: "the server is not initialized"}
		}
	case stateInitialized:
		if msg.Method == "initialize" {
			return nil, &protocol.RPCError{Code: protocol.CodeInvalidRequest, Message: "the server is already initialized"}
		}
	case stateShutdown:
		return nil, &protocol.RPCError{Code: protocol.CodeInvalidRequest, Message: "the server is shut down"}
	}
	h, ok := requestHandlers[msg.Method]
	if !ok {
		return nil, &protocol.RPCError{Code: protocol.CodeMethodNotFound, Message: "method not found: " + msg.Method}
	}
	return h(s, msg.Params)
}

// notification handles a notification. Errors are not reported: a notification has no response.
func (s *Server) notification(msg *protocol.Incoming) {
	defer func() { _ = recover() }()
	if s.state != stateInitialized {
		return // dropped before initialize and after shutdown
	}
	switch msg.Method {
	case "textDocument/didOpen":
		var p protocol.DidOpenParams
		if json.Unmarshal(msg.Params, &p) == nil {
			s.docs[p.TextDocument.URI] = &document{uri: p.TextDocument.URI, version: p.TextDocument.Version, text: p.TextDocument.Text, parse: s.parse}
			s.publish(s.docs[p.TextDocument.URI])
		}
	case "textDocument/didChange":
		var p protocol.DidChangeParams
		if json.Unmarshal(msg.Params, &p) != nil {
			return
		}
		d := s.docs[p.TextDocument.URI]
		if d == nil {
			return
		}
		d.text = applyChanges(d.text, p.ContentChanges)
		d.version, d.an = p.TextDocument.Version, nil
		s.publish(d)
	case "textDocument/didSave":
		var p protocol.DidSaveParams
		if json.Unmarshal(msg.Params, &p) != nil {
			return
		}
		if d := s.docs[p.TextDocument.URI]; d != nil {
			if p.Text != nil && *p.Text != d.text {
				d.text, d.an = *p.Text, nil
			}
			s.publish(d)
		}
	case "textDocument/didClose":
		var p protocol.DidCloseParams
		if json.Unmarshal(msg.Params, &p) == nil && s.docs[p.TextDocument.URI] != nil {
			if s.queue != nil {
				s.queue.closeDocument(p.TextDocument.URI)
				s.actor.invalidate(p.TextDocument.URI)
			}
			delete(s.docs, p.TextDocument.URI)
			// Clear the document's diagnostics.
			_ = s.out.Notify("textDocument/publishDiagnostics", publishDiagnosticsParams{URI: p.TextDocument.URI, Diagnostics: []Diagnostic{}})
		}
	}
}

// publish sends the diagnostics of d.
func (s *Server) publish(d *document) {
	if s.queue != nil {
		s.generation++
		d.generation = s.generation
		s.actor.invalidate(d.uri)
		s.queue.submit(d.snapshot())
		return
	}
	s.publishReady(d)
}

func (s *Server) publishReady(d *document) {
	diags := append([]Diagnostic(nil), d.analysis().diags...)
	if s.client.Experimental.SXIR.LintDiagnostics {
		diags = append(diags, d.lintDiagnostics()...)
	}
	s.publishDiagnostics(d.uri, d.version, diags)
}

// publishDiagnostics writes a completed payload; responsive publication must not
// invoke analysis or lint mapping on the protocol actor.
func (s *Server) publishDiagnostics(uri string, version int, diags []Diagnostic) {
	if diags == nil {
		diags = []Diagnostic{}
	}
	_ = s.out.Notify("textDocument/publishDiagnostics", publishDiagnosticsParams{URI: uri, Version: &version, Diagnostics: diags})
}

type requestHandler func(s *Server, params json.RawMessage) (any, *protocol.RPCError)

var requestHandlers map[string]requestHandler

func init() {
	requestHandlers = map[string]requestHandler{
		"initialize":                       (*Server).initialize,
		"shutdown":                         (*Server).shutdown,
		"textDocument/formatting":          (*Server).formatting,
		"textDocument/definition":          (*Server).definition,
		"textDocument/references":          (*Server).references,
		"textDocument/documentHighlight":   (*Server).documentHighlight,
		"textDocument/documentSymbol":      (*Server).documentSymbol,
		"textDocument/hover":               (*Server).hover,
		"textDocument/prepareRename":       (*Server).prepareRename,
		"textDocument/rename":              (*Server).rename,
		"textDocument/completion":          (*Server).completion,
		"textDocument/codeAction":          (*Server).codeActions,
		"codeAction/resolve":               (*Server).codeActionResolve,
		"textDocument/semanticTokens/full": (*Server).semanticTokens,
	}
}

func (s *Server) initialize(params json.RawMessage) (any, *protocol.RPCError) {
	var p struct {
		Capabilities          clientCapabilities `json:"capabilities"`
		InitializationOptions json.RawMessage    `json:"initializationOptions"`
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	recovery, err := s.recovery.configure(p.InitializationOptions)
	if err != nil {
		return nil, err
	}
	s.recovery, s.parse = recovery, recovery.parseOptions()
	s.client = p.Capabilities
	s.state = stateInitialized
	// LSP allows announcing prepareRename only to clients that support it.
	var rename any = true
	if s.client.TextDocument.Rename.PrepareSupport {
		rename = map[string]any{"prepareProvider": true}
	}
	var codeActions any = s.client.Experimental.SXIR.LintDiagnostics
	if s.client.Experimental.SXIR.LintDiagnostics && s.client.resolvesEdits() {
		codeActions = map[string]any{"resolveProvider": true}
	}
	return map[string]any{
		"capabilities": map[string]any{
			"positionEncoding": "utf-16",
			"textDocumentSync": map[string]any{
				"openClose": true,
				"change":    2, // incremental
				"save":      map[string]any{"includeText": false},
			},
			"documentFormattingProvider": true,
			"definitionProvider":         true,
			"referencesProvider":         true,
			"documentHighlightProvider":  true,
			"documentSymbolProvider":     true,
			"hoverProvider":              true,
			"codeActionProvider":         codeActions,
			"renameProvider":             rename,
			"completionProvider":         map[string]any{"triggerCharacters": []string{"@", "#", "$", "."}},
			"semanticTokensProvider": map[string]any{
				"legend": map[string]any{"tokenTypes": semanticTokenTypes, "tokenModifiers": semanticTokenModifiers},
				"full":   true,
			},
		},
		"serverInfo": map[string]any{"name": "sxir", "version": s.version},
	}, nil
}

func (s *Server) shutdown(json.RawMessage) (any, *protocol.RPCError) {
	s.state = stateShutdown
	return nil, nil
}

// decode decodes the parameters of a request into v.
func decode(params json.RawMessage, v any) *protocol.RPCError {
	if len(params) == 0 || string(params) == "null" {
		return &protocol.RPCError{Code: protocol.CodeInvalidParams, Message: "missing parameters"}
	}
	if err := json.Unmarshal(params, v); err != nil {
		return &protocol.RPCError{Code: protocol.CodeInvalidParams, Message: "invalid parameters: " + err.Error()}
	}
	return nil
}

// doc returns the open document uri.
func (s *Server) doc(uri string) (*document, *protocol.RPCError) {
	d := s.docs[uri]
	if d == nil {
		return nil, &protocol.RPCError{Code: protocol.CodeRequestFailed, Message: "document not open: " + uri}
	}
	return d, nil
}

// position decodes text document position parameters and returns the document and the byte
// offset of the position.
func (s *Server) position(params json.RawMessage) (*document, int, *protocol.RPCError) {
	var p protocol.TextDocumentPositionParams
	if err := decode(params, &p); err != nil {
		return nil, 0, err
	}
	d, err := s.doc(p.TextDocument.URI)
	if err != nil {
		return nil, 0, err
	}
	return d, d.analysis().idx.offset(p.Position), nil
}

func (d *document) snapshot() analysisSnapshot {
	return analysisSnapshot{URI: d.uri, Text: d.text, Version: d.version, Generation: d.generation}
}
