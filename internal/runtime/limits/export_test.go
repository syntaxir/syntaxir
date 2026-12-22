package limits

import (
	"syntaxir.dev/sxir/pkg/runtime"
)

// Merge returns l with every nonzero field of o in place of the field of l: the limits of a later
// WithLimits over those of an earlier one. A zero field of o keeps the field of l.
func Merge(l, o runtime.Limits) runtime.Limits {
	return runtime.Limits{Compute: nonzero(o.Compute, l.Compute), Memory: nonzero(o.Memory, l.Memory), Input: nonzero(o.Input, l.Input), Depth: nonzero(o.Depth, l.Depth)}
}
