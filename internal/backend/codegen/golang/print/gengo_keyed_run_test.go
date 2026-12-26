package print_test

import (
	"math"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
)

// TestKeyedRunGeneratedLinear checks that the keyed run of #397 spends a budget linear in the input in
// generated parsers: its records share the list of their walk, so a walk does not copy the rest of the
// run at each record. The spends are those of the generated library's skip walks.
func TestKeyedRunGeneratedLinear(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testKeyedRunGeneratedLinear)
}

func testKeyedRunGeneratedLinear(t *testing.T) {
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	c := complexitytest.Control{
		Name: "keyed run (#397)", Family: "keyed run", Positive: true,
		Source: complexitytest.KeyedRunSource(), Input: complexitytest.KeyedRunInput,
		Sizes: complexitytest.KeyedRunSizes, ShortSizes: complexitytest.KeyedRunSizes,
		Order: complexitytest.Linear, Class: complexitytest.ClassLinear,
	}
	slopes := func(row []uint64) (lo, hi float64) {
		lo, hi = math.Inf(1), math.Inf(-1)
		for i := 1; i < len(row); i++ {
			s := math.Log2(float64(row[i]) / float64(row[i-1]))
			lo, hi = min(lo, s), max(hi, s)
		}
		return lo, hi
	}
	spends, _ := skipRunSpends(t, goBin, []complexitytest.Control{c}, complexitytest.KeyedRunSizes, nil, "")
	t.Logf("spends at %v: %v", complexitytest.KeyedRunSizes, spends)
	if _, hi := slopes(spends[0]); hi > 1.2 {
		t.Errorf("spends %v grow faster than linearly", spends[0])
	}
}
