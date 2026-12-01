package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/rand"

	"syntaxir.dev/sxir/internal/bench/inputs"
	calc "syntaxir.dev/sxir/internal/bench/parsers/calclr"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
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
	ins := []string{inputs.ArithInput(20000), inputs.ArithInput(50), "1", "1^2", "1^", "2^3^", "(1", "1+^2", "", "  2 ^ (3", "2^-3^(4)", "((((1^2))))", "x", "1 ^ ^ 2", "(1^2)^", "-(2)^3"}
	r := rand.New(rand.NewSource(1))
	base := inputs.ArithInput(30)
	for i := 0; i < 400; i++ {
		b := []byte(base)
		for k := 0; k < 3; k++ {
			b[r.Intn(len(b))] = "()^+-*/ 123x"[r.Intn(12)]
		}
		ins = append(ins, string(b[:r.Intn(len(b))]))
	}
	for i, s := range ins {
		for _, lim := range []sxirruntime.Limits{{}, {Depth: 6}, {Depth: 20}, {Compute: 300}, {Compute: 5000}} {
			var n1, n2, n3 uint64
			v1, e1 := calc.Parse(s, sxirruntime.WithLimits(lim), sxirruntime.WithComputeReport(&n1))
			v2, e2 := calc.ParseValue(s, sxirruntime.WithLimits(lim), sxirruntime.WithComputeReport(&n2))
			e3 := calc.Recognize(s, sxirruntime.WithLimits(lim), sxirruntime.WithComputeReport(&n3))
			fmt.Printf("%d %+v parse=%s %v %d value=%s %v %d rec=%v %d\n", i, lim, h(v1), e1, n1, h(v2), e2, n2, e3, n3)
		}
	}
}
