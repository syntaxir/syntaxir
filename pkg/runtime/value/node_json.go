package value

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

type nodeJSONFrame struct {
	// n is the node to write, or, when it is not valid, v is the scalar to write.
	n      Node
	v      any
	fields valueimpl.Fields
	caps   []valueimpl.CaptureLocation
	index  int
	elems  valueimpl.ElemCursor[valueimpl.Node] // the elements of a node not yet written
	phase  uint8
	// closeSide reports that the value of a capture beside the tuple was written and its object
	// needs closing.
	closeSide bool
}

const (
	nodeJSONEnter uint8 = iota
	nodeJSONChildren
	nodeJSONFieldsStart
	nodeJSONFields
	nodeJSONExit
	nodeJSONSliceItems
	nodeJSONCaptures
)

// writeJSONRange writes prefix and the members start and end of n.
func writeJSONRange(out *valueimpl.JSONOutput, n Node, prefix string) error {
	if err := out.Raw(prefix); err != nil {
		return err
	}
	if err := out.Number(int32(n.Start())); err != nil {
		return err
	}
	if err := out.Raw(`,"end":`); err != nil {
		return err
	}
	return out.Number(int32(n.End()))
}

// jsonFrame returns the frame that writes the field or capture value v of the node n.
func jsonFrame(n Node, v any) nodeJSONFrame {
	if x, ok := n.valueOf(v).(Node); ok {
		return nodeJSONFrame{n: x}
	}
	return nodeJSONFrame{v: v}
}

// writeJSONValue encodes a node graph without recursive calls through its edges. Scalars are
// delegated to encoding/json.
func writeJSONValue(w io.Writer, root Node) error {
	out := valueimpl.JSONOutput{W: w, Buf: make([]byte, 0, 512)}
	stack := []nodeJSONFrame{{n: root}}
	activeNodes := make(map[Node]struct{})
	for len(stack) != 0 {
		frame := &stack[len(stack)-1]
		var err error
		value := frame.n
		switch {
		case !value.IsValid():
			if frame.v == nil {
				err = out.Raw("null")
			} else {
				err = out.Encoded(frame.v)
			}
			stack = stack[:len(stack)-1]
		case value.field != 0:
			err = out.Encoded(value.scalar())
			stack = stack[:len(stack)-1]
		default:
			d := value.d()
			switch frame.phase {
			case nodeJSONEnter:
				if _, ok := activeNodes[value]; ok {
					err = jsonCycleError(value)
					break
				}
				activeNodes[value] = struct{}{}
				switch shape := value.p.Shape(); shape {
				case valueimpl.ShapeBox:
					// The box stands for its value.
					delete(activeNodes, value)
					stack[len(stack)-1] = nodeJSONFrame{v: d.Box}
				case valueimpl.ShapeString, valueimpl.ShapeTuple, valueimpl.ShapeList:
					prefix := `{"start":`
					if d.Kind.IsNodeType() {
						// A node of a named node type names its type.
						if err = out.Raw(`{"type":`); err == nil {
							err = out.Encoded(value.Type())
						}
						prefix = `,"start":`
					}
					if err != nil {
						break
					}
					if err = writeJSONRange(&out, value, prefix); err != nil {
						break
					}
					if err = out.Raw(`,"value":`); err != nil {
						break
					}
					if shape == valueimpl.ShapeString {
						err = out.Encoded(d.Text)
						frame.phase = nodeJSONFieldsStart
						break
					}
					err = out.Raw("[")
					frame.elems = d.Cursor()
					frame.phase = nodeJSONChildren
				case valueimpl.ShapeError:
					if err = writeJSONRange(&out, value, `{"start":`); err != nil {
						break
					}
					msg, _ := d.Fields.Get("message")
					if err = out.Raw(`,"error":`); err == nil {
						err = out.Encoded(msg)
					}
					if expected, ok := d.Fields.Get("expected"); ok && err == nil {
						if err = out.Raw(`,"expected":`); err == nil {
							err = out.Encoded(expected)
						}
					}
					frame.phase = nodeJSONExit
				case valueimpl.ShapeTupleValue, valueimpl.ShapeListValue:
					err = out.Raw("[")
					frame.elems = d.Cursor()
					frame.phase = nodeJSONSliceItems
				default: // a struct
					if err = out.Raw(`{"type":`); err == nil {
						err = out.Encoded(value.Type())
					}
					if err == nil {
						err = writeJSONRange(&out, value, `,"start":`)
					}
					if err == nil {
						err = out.Raw(`,"fields":{`)
					}
					frame.fields = d.Fields.Sorted()
					frame.index = 0
					frame.phase = nodeJSONFields
				}
			case nodeJSONChildren, nodeJSONSliceItems:
				if frame.index < d.Len() {
					if frame.index != 0 {
						if err = out.Raw(","); err != nil {
							break
						}
					}
					child, _ := frame.elems.Next()
					frame.index++
					stack = append(stack, nodeJSONFrame{n: value.at(child)})
					break
				}
				if err = out.Raw("]"); err != nil {
					break
				}
				if frame.phase == nodeJSONSliceItems {
					delete(activeNodes, value)
					stack = stack[:len(stack)-1]
					break
				}
				frame.phase = nodeJSONFieldsStart
			case nodeJSONFieldsStart:
				// Source information: the rule, and where the captures are.
				if r := value.Rule(); r != "" {
					if err = out.Raw(`,"rule":`); err != nil {
						break
					}
					if err = out.Encoded(r); err != nil {
						break
					}
				}
				frame.phase = nodeJSONExit
				if !d.Labeled || len(d.Fields) == 0 {
					break
				}
				frame.caps = captureLocations(value)
				frame.index = 0
				frame.phase = nodeJSONCaptures
				err = out.Raw(`,"captures":{`)
			case nodeJSONCaptures:
				if frame.closeSide {
					frame.closeSide = false
					if err = out.Raw("}"); err != nil {
						break
					}
				}
				if frame.index == len(frame.caps) {
					err = out.Raw("}")
					frame.phase = nodeJSONExit
					break
				}
				c := frame.caps[frame.index]
				if frame.index != 0 {
					if err = out.Raw(","); err != nil {
						break
					}
				}
				frame.index++
				if err = out.Encoded(c.Name); err != nil {
					break
				}
				if c.Side {
					if err = out.Raw(`:{"value":`); err != nil {
						break
					}
					frame.closeSide = true
					stack = append(stack, jsonFrame(value, c.Value))
					break
				}
				if err = out.Raw(`:{"path":`); err == nil {
					err = out.Encoded(c.Path)
				}
				if err == nil {
					err = out.Raw("}")
				}
			case nodeJSONFields:
				if frame.index < len(frame.fields) {
					if frame.index != 0 {
						if err = out.Raw(","); err != nil {
							break
						}
					}
					field := frame.fields[frame.index]
					if err = out.Encoded(field.Name); err != nil {
						break
					}
					if err = out.Raw(":"); err != nil {
						break
					}
					frame.index++
					stack = append(stack, jsonFrame(value, field.Value))
				} else {
					if err = out.Raw("}"); err != nil {
						break
					}
					frame.phase = nodeJSONExit
				}
			case nodeJSONExit:
				delete(activeNodes, value)
				err = out.Raw("}")
				stack = stack[:len(stack)-1]
			}
		}
		if err != nil {
			if flushErr := out.Flush(); flushErr != nil {
				return flushErr
			}
			return err
		}
	}
	return out.Flush()
}

func jsonCycleError(value any) error {
	t := reflect.TypeOf(value)
	return &json.UnsupportedValueError{Value: reflect.ValueOf(value), Str: fmt.Sprintf("encountered a cycle via %s", t)}
}

// WriteJSON writes the node graph as JSON without recursive traversal.
// The zero Node writes null. Shared edges are encoded separately; active-path cycles fail.
// It does not close or flush w, and an error may leave a prefix written. A Go value of another
// type in a field, such as a slice or a map, is written by encoding/json, outside the iterative
// depth guarantee.
// Callers must not mutate reachable values concurrently with this method.
func (n Node) WriteJSON(w io.Writer) error {
	return writeJSONValue(w, n)
}
