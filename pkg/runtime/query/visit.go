package query

import (
	"sort"

	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// graphVisit is the adapter boundary for a future common graph walker. Each event contains a
// value, the carrier that immediately contains it and an owned root-relative path. Visits occur
// in preorder per edge: the elements of a tuple, a list or a node's value, then a node's captures
// that are not elements, by name, and the fields of a struct by name. Boxes are seen through. The
// walker rejects active-path cycles and charges before discovery.
//
// Value is a value.Node for a node, a struct, a tuple or list value or an error value, an int, a
// string or a bool for a scalar, or nil.
type graphVisit struct {
	Value  any
	parent value.Node
	path   []Edge
}
type visitFrame struct {
	visit graphVisit
	leave bool
}

// unbox returns what the handle n stands for in a query: the scalar of a box or of a scalar field,
// nil for the zero Node, and n otherwise.
func unbox(n value.Node) any {
	if !n.IsValid() {
		return nil
	}
	if n.Kind() == value.KindValue {
		return n.Value()
	}
	return n
}

// unboxStored returns what the field or capture value v of the node at distance dist stands for.
func unboxStored(ctx value.Node, v any, dist int32) any {
	if n, ok := v.(*valueimpl.Node); ok {
		return unbox(ctx.ResultNodeAt(n, dist))
	}
	return v
}

// visitGraph calls visit for every value reachable from root, in the order graphVisit
// describes, charging the spend to b.
func visitGraph(root value.Node, b *budget, visit func(graphVisit) error) error {
	frames := []visitFrame{{visit: graphVisit{Value: unbox(root)}}}
	active := map[value.Node]bool{}
	for len(frames) > 0 {
		f := frames[len(frames)-1]
		frames = frames[:len(frames)-1]
		v := f.visit
		if f.leave {
			delete(active, v.Value.(value.Node))
			continue
		}
		if err := b.charge(uint64(1 + len(v.path))); err != nil {
			return err
		}
		if _, err := valueCategory(v.Value); err != nil {
			return err
		}
		x, ok := v.Value.(value.Node)
		if ok {
			if active[x] {
				return ErrCycle
			}
			active[x] = true
		}
		if err := visit(v); err != nil {
			return err
		}
		if !ok {
			continue
		}
		frames = append(frames, visitFrame{visit: v, leave: true})
		push := func(val any, e Edge) error {
			if err := b.charge(uint64(len(v.path) + 1)); err != nil {
				return err
			}
			frames = append(frames, visitFrame{visit: graphVisit{val, x, appendPath(v.path, e)}})
			return nil
		}
		p, dist := value.StoredOf(x)
		d := p.D()
		switch x.Kind() {
		case value.KindStruct:
			if err := b.charge(uint64(len(d.Fields))); err != nil {
				return err
			}
			fields := append(valueimpl.Fields(nil), d.Fields...)
			sort.SliceStable(fields, func(i, j int) bool { return fields[i].Name < fields[j].Name })
			for i := len(fields) - 1; i >= 0; i-- {
				if err := push(unboxStored(root, fields[i].Value, dist), Edge{Kind: "field", Name: fields[i].Name}); err != nil {
					return err
				}
			}
		case value.KindTuple, value.KindList, value.KindTupleValue, value.KindListValue:
			if err := b.charge(uint64(d.Len() + len(d.Fields))); err != nil {
				return err
			}
			if x.Kind() == value.KindTuple && len(d.Fields) > 0 {
				locations := valueimpl.CaptureLocationsOf(p)
				for i := len(locations) - 1; i >= 0; i-- {
					if c := locations[i]; c.Side {
						if err := push(unboxStored(root, c.Value, dist), Edge{Kind: "capture", Name: c.Name}); err != nil {
							return err
						}
					}
				}
			}
			for i, c := range d.Backward() {
				if err := push(unboxStored(root, c.Node, dist+c.Dist), Edge{Kind: "element", Index: i}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
