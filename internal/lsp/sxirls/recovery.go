package sxirls

import (
	"bytes"
	"encoding/json"

	"syntaxir.dev/sxir/internal/lsp/protocol"
	"syntaxir.dev/sxir/pkg/runtime"
)

// Recovery is how the server parses the documents: the -missing-tokens and -no-recovery flags of
// sxir lsp, each of which the member of the same name in the client's initializationOptions replaces.
type Recovery struct {
	// MissingTokens is the limit of runtime.WithMissingTokens. It must not be negative.
	MissingTokens int
	// NoRecovery selects runtime.WithoutRecovery, which takes precedence over MissingTokens. A file
	// with a syntax error then has one diagnostic for it and no declarations.
	NoRecovery bool
}

func (r Recovery) parseOptions() []runtime.ParseOption {
	opts := []runtime.ParseOption{runtime.WithMissingTokens(r.MissingTokens)}
	if r.NoRecovery {
		opts = append(opts, runtime.WithoutRecovery())
	}
	return opts
}

// configure returns r with the members that the initializationOptions of the client set. Options
// of another shape than an object belong to no setting of the server: some clients send an empty
// array for no options.
func (r Recovery) configure(options json.RawMessage) (Recovery, *protocol.RPCError) {
	if !bytes.HasPrefix(bytes.TrimSpace(options), []byte("{")) {
		return r, nil
	}
	var o struct {
		MissingTokens *int  `json:"missingTokens"`
		NoRecovery    *bool `json:"noRecovery"`
	}
	if err := json.Unmarshal(options, &o); err != nil {
		return r, &protocol.RPCError{Code: protocol.CodeInvalidParams, Message: "invalid initializationOptions: " + err.Error()}
	}
	if o.MissingTokens != nil {
		if *o.MissingTokens < 0 {
			return r, &protocol.RPCError{Code: protocol.CodeInvalidParams, Message: "invalid initializationOptions: missingTokens must not be negative"}
		}
		r.MissingTokens = *o.MissingTokens
	}
	if o.NoRecovery != nil {
		r.NoRecovery = *o.NoRecovery
	}
	return r, nil
}
