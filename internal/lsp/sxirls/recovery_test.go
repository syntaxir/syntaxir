package sxirls

import (
	"encoding/json"
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime"
)

// The members of initializationOptions replace the flags, and values that are not an object leave
// them.
func TestRecoveryConfigure(t *testing.T) {
	flags := Recovery{MissingTokens: 2, NoRecovery: true}
	for _, tc := range []struct {
		options string
		want    Recovery
	}{
		{"", flags},
		{"null", flags},
		{"[]", flags},
		{"{}", flags},
		{`{"other":1}`, flags},
		{`{"missingTokens":0}`, Recovery{NoRecovery: true}},
		{`{"noRecovery":false}`, Recovery{MissingTokens: 2}},
		{` {"missingTokens":5,"noRecovery":false}`, Recovery{MissingTokens: 5}},
	} {
		got, err := flags.configure(json.RawMessage(tc.options))
		if err != nil || got != tc.want {
			t.Errorf("%q: %+v, %v; want %+v", tc.options, got, err, tc.want)
		}
	}
	for _, bad := range []string{`{"missingTokens":-1}`, `{"missingTokens":"1"}`, `{"noRecovery":1}`} {
		if _, err := flags.configure(json.RawMessage(bad)); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}

// The server parses the documents with its recovery options.
func TestRecoveryParseOptions(t *testing.T) {
	s := &Server{docs: map[string]*document{}, recovery: Recovery{MissingTokens: 3}}
	if _, err := s.initialize(json.RawMessage(`{"initializationOptions":{"noRecovery":true}}`)); err != nil {
		t.Fatal(err)
	}
	var o runtime.ParseOptions
	for _, opt := range s.parse {
		opt(&o)
	}
	if o.MissingTokens != 3 || !o.NoRecovery {
		t.Errorf("parse options %+v", o)
	}
	// The options reach the parser of the grammar file, which rejects a negative limit.
	if _, err := analyzeSafely("", runtime.WithMissingTokens(-1)); err == nil || !strings.Contains(err.Error(), "token") {
		t.Errorf("a negative limit: %v", err)
	}
}

func TestInitializationOptions(t *testing.T) {
	c := newServer(t)
	e := c.requestError("initialize", map[string]any{"initializationOptions": map[string]any{"missingTokens": -1}})
	if !strings.Contains(e.Message, "missingTokens") {
		t.Errorf("error %+v", e)
	}
}

// TestNoRecoveryDiagnostics checks what a client sees: a file with two syntax errors has a
// diagnostic for each by default, and one diagnostic with noRecovery.
func TestNoRecoveryDiagnostics(t *testing.T) {
	const src = "rule a = )\n\nrule b = )\n"
	for _, noRecovery := range []bool{false, true} {
		c := newServer(t)
		c.request("initialize", map[string]any{"capabilities": fullCapabilities, "initializationOptions": map[string]any{"noRecovery": noRecovery}})
		c.notify("initialized", map[string]any{})
		got := c.open("file:///two.sxir", src)
		if noRecovery && len(got) != 1 {
			t.Errorf("noRecovery: %d diagnostics, want the first error alone: %+v", len(got), got)
		}
		if !noRecovery && len(got) < 2 {
			t.Errorf("recovery: %d diagnostics, want one per error: %+v", len(got), got)
		}
		c.exit()
	}
}
