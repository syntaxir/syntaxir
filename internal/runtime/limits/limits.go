// Package limits holds the defaults of the limits of one parse invocation
// (runtime.Limits) and the overflow-safe arithmetic used to spend budget against
// them. The parser, the document and the structural query share it.
package limits

import (
	"math"

	"syntaxir.dev/sxir/pkg/runtime"
)

// DefaultMaxDepth is the default limit on call nesting depth, the same on every backend, so that a
// parse with the default limits stops at the same nesting of the same input wherever it runs. The
// iterative VM, whose call stack is on the heap, takes a larger Depth or Unlimited when one is set.
const DefaultMaxDepth = 100_000

// MaxInput is the length of the longest input of any parse, in its position unit: the largest
// int32, so that every position fits an int32. It is the default of the Input limit, and a larger
// Input counts as it.
const MaxInput = math.MaxInt32

// The default budget of a parse is DefaultBudgetPerUnit for each unit of input, and at least
// DefaultBudgetFloor.
const (
	DefaultBudgetFloor   = 1 << 20
	DefaultBudgetPerUnit = 1024
)

// DefaultBudget returns the budget of a parse whose Compute is zero, for an input of n units of the
// position unit of the parse. It counts the work that a parse of the input from scratch does. A
// Document parse also does work that only a Document does, and the default budget leaves that out,
// so a Document parse under it succeeds where a parse from scratch of its text does.
func DefaultBudget(n uint64) uint64 {
	if n > math.MaxUint64/DefaultBudgetPerUnit {
		return math.MaxUint64 - 1
	}
	return max(DefaultBudgetFloor, n*DefaultBudgetPerUnit)
}

// The default memory limit of a parse is DefaultMemoryPerUnit bytes for each unit of input, and at
// least DefaultMemoryFloor bytes (design record 106).
const (
	DefaultMemoryFloor   = 1 << 26
	DefaultMemoryPerUnit = 1024
)

// DefaultMemory returns the memory limit of a parse whose Memory is zero, in bytes, for an input of n
// units of the position unit of the parse.
func DefaultMemory(n uint64) uint64 {
	if n > math.MaxUint64/DefaultMemoryPerUnit {
		return math.MaxUint64 - 1
	}
	return max(DefaultMemoryFloor, n*DefaultMemoryPerUnit)
}

// Merge returns l with every nonzero field of o in place of the field of l: the limits of a later
// WithLimits over those of an earlier one. A zero field of o keeps the field of l.
func Merge(l, o runtime.Limits) runtime.Limits {
	return runtime.Limits{Compute: nonzero(o.Compute, l.Compute), Memory: nonzero(o.Memory, l.Memory), Input: nonzero(o.Input, l.Input), Depth: nonzero(o.Depth, l.Depth)}
}

// nonzero returns v, or def if v is zero.
func nonzero(v, def uint64) uint64 {
	if v != 0 {
		return v
	}
	return def
}

// ExceedsLimit checks a reservation without computing a potentially
// overflowing used+requested sum. The limit is already resolved: zero, which
// Unlimited resolves to, sets no bound.
func ExceedsLimit(used, requested, limit uint64) bool {
	return limit != 0 && (used > limit || requested > limit-used)
}

// ReachesInterval checks whether adding requested would meet or cross interval
// without overflowing. Progress counters are kept below their interval.
func ReachesInterval(used, requested, interval uint64) bool {
	return used >= interval || requested >= interval-used
}

// SaturatingAdd returns a+b, or the largest uint64 when the sum overflows.
func SaturatingAdd(a, b uint64) uint64 {
	if math.MaxUint64-a < b {
		return math.MaxUint64
	}
	return a + b
}
