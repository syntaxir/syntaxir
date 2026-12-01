package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"

	"syntaxir.dev/sxir/internal/bench/inputs"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/runtime"
)

func h(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "marshal:" + err.Error()
	}
	s := sha256.Sum256(b)
	return fmt.Sprintf("%x", s[:6])
}

func main() {
	src, _ := os.ReadFile("examples/calculator/calc_lr.sxir")
	p, err := enginetest.CompileSource(string(src), "main")
	if err != nil {
		panic(err)
	}
	ins := []string{inputs.ArithInput(20000), inputs.ArithInput(50), "1", "1^2", "1^", "2^3^", "(1", "1+^2", "", "  2 ^ (3", "2^-3^(4)", "((((1^2))))", "x", "1 ^ ^ 2", "(1^2)^", "-(2)^3"}
	r := rand.New(rand.NewSource(1))
	base := inputs.ArithInput(30)
	for i := 0; i < 300; i++ {
		b := []byte(base)
		for k := 0; k < 3; k++ {
			b[r.Intn(len(b))] = "()^+-*/ 123x"[r.Intn(12)]
		}
		ins = append(ins, string(b[:r.Intn(len(b))]))
	}
	for i, s := range ins {
		for li, lim := range []runtime.Limits{{}, {Depth: 6}, {Depth: 20}, {Compute: 300}, {Compute: 5000}} {
			for _, be := range []engine.Backend{engine.Closure, engine.Bytecode} {
				for mode := 0; mode < 3; mode++ {
					var n uint64
					opts := []engine.ParseOption{engine.WithBackend(be), engine.WithLimits(lim), engine.Use(runtime.WithComputeReport(&n))}
					switch mode {
					case 1:
						opts = append(opts, engine.WithMissingTokens(3))
					case 2:
						opts = append(opts, engine.WithRecognize())
					}
					if li > 0 && i == 0 && mode == 1 {
						continue
					}
					v, err := p.Parse(s, opts...)
					fmt.Printf("%d %+v %v m%d %s %v %d\n", i, lim, be, mode, h(v), err, n)
				}
			}
		}
	}
}
