//go:build !sxir_budget_controls_reference

package engine_test

import (
	"context"
	"errors"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
)

func TestParsePrefixCancellation(t *testing.T) {
	p, err := compileTestSource(`rule main = "abc"`, "main")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		r, err := p.ParsePrefix("main", "abctail", engine.WithBackend(b), engine.WithContext(ctx))
		if !errors.Is(err, context.Canceled) || r.Node.IsValid() || r.Consumed != 0 || r.ConsumedBytes != 0 {
			t.Fatalf("cancelled: %+v %v", r, err)
		}
		r, err = p.ParsePrefix("main", "abctail", engine.WithBackend(b))
		if err != nil || r.ConsumedBytes != 3 {
			t.Fatalf("retry: %+v %v", r, err)
		}
	}
}
