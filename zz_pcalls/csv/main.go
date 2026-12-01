package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/rand"

	"syntaxir.dev/sxir/internal/bench/inputs"
	csv "syntaxir.dev/sxir/internal/bench/parsers/csv"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

func h(v any) string {
	b, _ := json.Marshal(v)
	s := sha256.Sum256(b)
	return fmt.Sprintf("%x", s[:6])
}

func main() {
	ins := []string{inputs.CSVInput(5000), "", "a", "a,b\n", "\"x\"\"y\",z\r\n1", "\"open", "a,\"b\nc\",d\n"}
	r := rand.New(rand.NewSource(2))
	base := inputs.CSVInput(20)
	for i := 0; i < 300; i++ {
		b := []byte(base)
		for k := 0; k < 3; k++ {
			b[r.Intn(len(b))] = ",\"\n\rab "[r.Intn(7)]
		}
		ins = append(ins, string(b[:r.Intn(len(b))]))
	}
	for i, s := range ins {
		for _, lim := range []sxirruntime.Limits{{}, {Depth: 3}, {Compute: 200}} {
			var n1, n2, n3 uint64
			v1, e1 := csv.Parse(s, sxirruntime.WithLimits(lim), sxirruntime.WithComputeReport(&n1))
			v2, e2 := csv.ParseValue(s, sxirruntime.WithLimits(lim), sxirruntime.WithComputeReport(&n2))
			e3 := csv.Recognize(s, sxirruntime.WithLimits(lim), sxirruntime.WithComputeReport(&n3))
			fmt.Printf("%d %+v %s %v %d %s %v %d %v %d\n", i, lim, h(v1), e1, n1, h(v2), e2, n2, e3, n3)
		}
	}
}
