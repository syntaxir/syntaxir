package recoverystrict

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// MissingTokens is the missing-token limit of the parses with insertion.
const MissingTokens = 8

// RecoveredRecord is a golden line, after the Header, of the recovered differential: an input that
// G^k rejects with a syntax error, that error, and what the engine before strict-first recovery
// gave for the input on the grammar as written, without insertion and with it. Insertion is nil
// when both are the same.
type RecoveredRecord struct {
	Source
	Strict    *value.SyntaxError `json:"strict"`
	Recovery  *Outcome           `json:"recovery"`
	Insertion *Outcome           `json:"insertion,omitempty"`
}

// Outcome is the end of a parse that recovers from its start: its Class, the node, as ResultText
// renders it, with the recovered errors when it returned one, the text of any other error, and the
// compute units.
type Outcome struct {
	Class      Class                `json:"class"`
	Node       string               `json:"node,omitempty"`
	NodeBase64 []byte               `json:"node_base64,omitempty"` // instead of Node if that is invalid UTF-8
	Errors     []*value.SyntaxError `json:"errors,omitempty"`
	Error      string               `json:"error,omitempty"`
	Units      uint64               `json:"units"`
}

// Class says how a parse that recovers from its start ended, which decides what a parse that is
// strict first returns on the same input (spec/runtime/parsing.md, "Strict-First Recovery").
type Class string

const (
	// Recovered: a node with recovered errors.
	Recovered Class = "recovered"
	// Silent: a node without an error, since every recovery was made inside a lookahead.
	Silent Class = "silent"
	// Failed: a syntax error and no node.
	Failed Class = "failed"
	// MissingLimit: the stop at the missing-token limit.
	MissingLimit Class = "missing limit"
	// Stopped: any other error.
	Stopped Class = "stopped"
)

// NodeText returns the text of the node, or "" if the parse returned none.
func (o *Outcome) NodeText() string { return o.Node + string(o.NodeBase64) }

// OutcomeOf returns the outcome of a parse of input by the engine before strict-first recovery that
// returned n and err and spent the units.
func OutcomeOf(input string, n value.Node, err error, units uint64) *Outcome {
	o := &Outcome{Units: units}
	var one *value.SyntaxError
	switch errs, ok := err.(value.SyntaxErrors); {
	case err == nil:
		o.Class = Silent
	case ok && n.IsValid():
		o.Class, o.Errors = Recovered, errs
	case errors.As(err, &one):
		o.Class, o.Errors = Failed, []*value.SyntaxError{one}
	case strings.HasPrefix(err.Error(), "missing token insertion limit "):
		// The type of this error is only in the engine before strict-first recovery.
		o.Class = MissingLimit
	default:
		o.Class, o.Error = Stopped, err.Error()
	}
	if o.Class == Silent || o.Class == Recovered {
		o.Node, o.NodeBase64 = split(ResultText(input, n, nil))
	}
	return o
}

// RecoveredOracle returns the golden records of the recovered differential of the grammar: those of
// its candidate inputs and of its Rejected ones that G^k rejects with a syntax error.
func (g Grammar) RecoveredOracle(root string) ([]RecoveredRecord, error) {
	strict, err := g.Compile(root, true)
	if err != nil {
		return nil, err
	}
	p, err := g.Compile(root, false)
	if err != nil {
		return nil, err
	}
	withRejected := g
	withRejected.Inputs = func(root string) ([]string, error) {
		inputs, err := g.Inputs(root)
		if err != nil || g.Rejected == nil {
			return inputs, err
		}
		rejected, err := g.Rejected(root)
		return append(inputs[:len(inputs):len(inputs)], rejected...), err
	}
	inputs, err := withRejected.candidates(root, strict)
	if err != nil {
		return nil, err
	}
	var out []RecoveredRecord
	for _, in := range inputs {
		_, err := strict.Parse(in)
		var e *value.SyntaxError
		if !errors.As(err, &e) {
			continue
		}
		n, units, err := ParseNode(p, in)
		r := RecoveredRecord{Source: SourceOf(in), Strict: e, Recovery: OutcomeOf(in, n, err, units)}
		n, units, err = ParseNode(p, in, engine.WithMissingTokens(MissingTokens))
		if o := OutcomeOf(in, n, err, units); !reflect.DeepEqual(o, r.Recovery) {
			r.Insertion = o
		}
		out = append(out, r)
	}
	return out, nil
}

// corpusMutants returns the mutated inputs of a recovery-quality corpus.
func corpusMutants(rel string) func(string) ([]string, error) {
	return func(root string) ([]string, error) {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			return nil, err
		}
		var out []string
		for line := range strings.Lines(string(data)) {
			var c struct {
				Input string `json:"input"`
			}
			if err := json.Unmarshal([]byte(line), &c); err != nil {
				return nil, fmt.Errorf("%s: %w", rel, err)
			}
			out = append(out, c.Input)
		}
		return out, nil
	}
}

// RecoveredPath returns the path of the goldens of the recovered differential of the grammar in
// dir.
func (g Grammar) RecoveredPath(dir string) string {
	return filepath.Join(dir, "recovered", g.Name+".jsonl")
}
