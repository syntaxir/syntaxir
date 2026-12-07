package value

import (
	"fmt"

	"syntaxir.dev/sxir/pkg/runtime/input"
)

// Cursor filters edge-oriented node visits using spans in Unit. Unit must match
// the parse that populated Root's positions; it is never inferred or converted.
// Parent spans do not prune traversal. Scalar and list values have no spans.
type Cursor struct {
	Root Node
	Unit input.PositionUnit
}

func (c Cursor) validate(start, end int32) error {
	if c.Unit != input.CodePoints && c.Unit != input.Bytes {
		return fmt.Errorf("sxir: invalid cursor unit %d", c.Unit)
	}
	if start < 0 || end < start {
		return fmt.Errorf("sxir: invalid cursor range [%d,%d)", start, end)
	}
	return nil
}

// At visits nodes containing position, including zero-width nodes at position.
func (c Cursor) At(position int32, visit func(WalkVisit) (WalkAction, error)) error {
	if err := c.validate(position, position); err != nil {
		return err
	}
	return c.filter(visit, func(n Node) bool {
		s, e := int32(n.Start()), int32(n.End())
		return s == e && s == position || s <= position && position < e
	})
}

// Range visits nodes overlapping [start,end). An empty range matches no nodes.
// Zero-width nodes match when start <= node.Start < end.
func (c Cursor) Range(start, end int32, visit func(WalkVisit) (WalkAction, error)) error {
	if err := c.validate(start, end); err != nil {
		return err
	}
	return c.filter(visit, func(n Node) bool {
		if start == end {
			return false
		}
		s, e := int32(n.Start()), int32(n.End())
		if s == e {
			return start <= s && s < end
		}
		return s < end && start < e
	})
}

func (c Cursor) filter(visit func(WalkVisit) (WalkAction, error), matches func(Node) bool) error {
	if visit == nil {
		return fmt.Errorf("sxir: nil cursor callback")
	}
	return walk(c.Root, func(v WalkVisit, goValue bool) (WalkAction, error) {
		if v.Node.IsValid() && !goValue && matches(v.Node) {
			return visit(v)
		}
		return WalkContinue, nil
	})
}
