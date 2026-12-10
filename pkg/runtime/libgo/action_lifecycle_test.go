package libgo

import (
	"testing"

	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

func TestActionTrackingReleasesReferences(t *testing.T) {
	// A value other than a node is boxed. An action fails by returning its failure ("failure").
	for _, name := range []string{"nil", "node", "value", "failure"} {
		t.Run(name, func(t *testing.T) {
			prefix := nodeOfData(new(valueimpl.NewString(nil, 0, 0, "keep", 0)))
			made := nodeOfData(new(valueimpl.NewData(nil, 0, 0, valueimpl.FlagFresh)))
			p := &Parser{created: []*valueimpl.Node{prefix}}
			c := &ActCtx{P: p, cbase: 1, start: 3, end: 4}
			var got *valueimpl.Node
			var panicValue any
			func() {
				defer func() { panicValue = recover() }()
				got = c.result(func(*ActCtx) (any, any) {
					p.created = append(p.created, made)
					switch name {
					case "node":
						return made, nil
					case "value":
						return 1, nil
					case "failure":
						return nil, evalError{"failed"}
					}
					return nil, nil
				}, "test")
			}()
			if (panicValue != nil) != (name == "failure") {
				t.Fatalf("unexpected panic: %v", panicValue)
			}
			if f, ok := panicValue.(fatal); name == "failure" && (!ok || f.err.Error() != "action in test: failed") {
				t.Fatalf("failure ends the parse with %v", panicValue)
			}
			if len(p.created) != 1 || p.created[0] != prefix || p.created[:cap(p.created)][1] != nil {
				t.Fatal("tracking retains a discarded reference or changed its prefix")
			}
			if name == "node" && (got != made || D(got).Start != 3 || D(got).End != 4 || D(got).Fresh()) {
				t.Fatal("returned node changed identity or has wrong span/freshness")
			}
		})
	}
}

func TestTypedActionTrackingReleasesReferences(t *testing.T) {
	for _, name := range []string{"nil", "node", "value"} {
		t.Run(name, func(t *testing.T) {
			prefix := &TSeq{Typ: "keep"}
			made := &TSeq{fresh: true}
			p := &TParser{Parser: &Parser{}, Where: "test", Created: []TVal{prefix, made}}
			c := &TActCtx{P: p, Cbase: 1, Start: 3, End: 4}
			var got any
			var panicValue any
			func() {
				defer func() { panicValue = recover() }()
				var value any
				if name == "node" {
					value = made
				} else if name == "value" {
					value = 1
				}
				got = c.Finish(value)
			}()
			if panicValue != nil {
				t.Fatalf("unexpected panic: %v", panicValue)
			}
			if len(p.Created) != 1 || p.Created[0] != prefix || p.Created[:cap(p.Created)][1] != nil {
				t.Fatal("tracking retains a discarded reference or changed its prefix")
			}
			if name == "node" && (got != made || made.Start != 3 || made.End != 4 || made.fresh) {
				t.Fatal("returned node changed identity or has wrong span/freshness")
			}
		})
	}
}
