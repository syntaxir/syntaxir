//go:build sxir_deep_off && !sxir_deep_at0 && !sxir_deep_at1

package libgo

import "math"

// deepFrom is past every nesting in the test build sxir_deep_off: no call runs its resumable form, as
// a parse without them would (deep_from.go).
const deepFrom = math.MaxInt
