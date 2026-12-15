package print

import (
	"fmt"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/types"
)

// documentClone emits the CloneValue path, which copies the private values retained
// by a typed Document into independent values. Cloning uses an explicit task stack for recursive structs.
func (t *TypedGen) documentClone(b *strings.Builder, result types.Ty) string {
	return t.documentCopy(b, result, false)
}

// documentMove emits typedDocumentMove, the TMover of a typed Document: it copies the struct values
// that edits moved, as CloneValue copies a published value, with their positions moved (TMove). The
// values of the typed library that they hold in their public forms (string nodes, error and missing
// values) are copied by the TMove, which shares each copy with the value's own form. The copies
// that a parse makes are kept until it ends (TMoveForget), apart for each shift, so that a value that
// two values moved by one shift share is copied once, and one that two shifts reach is copied for each.
func (t *TypedGen) documentMove(b *strings.Builder) {
	t.documentCopy(b, types.TyTop, true)
	b.WriteString(`func (c *typedDocumentMove) TMoveStruct(m *TMove, v TVal) TVal {
 c.M = m
 c.turn(m.Shift)
 out, _ := c.toOpen(v).(TVal)
 c.Finish()
 return out
}
func (c *typedDocumentMove) TMoveForget() {
 c.M, c.shift, c.others = nil, 0, nil
`)
	if t.G.chunksInLib {
		b.WriteString(" c.tasksPeak = 0\n")
	}
	b.WriteString(` clear(c.Values)
 clear(c.Slices)
`)
	for _, name := range t.structs {
		fmt.Fprintf(b, " clear(c.seen%s)\n", name)
	}
	b.WriteString(`}
// typedDocumentMoveCopies are the copies that a parse made of values at one shift, by value.
type typedDocumentMoveCopies struct {
 values map[any]any
 slices map[DocumentSliceKey]any
`)
	save, load := "c.Values, c.Slices", " c.Values, c.Slices = copies.values, copies.slices\n"
	for _, name := range t.structs {
		fmt.Fprintf(b, " seen%[1]s map[*%[2]s]*%[2]s\n", name, t.ref(name))
		save += ", c.seen" + name
		load += fmt.Sprintf(" c.seen%[1]s = copies.seen%[1]s\n", name)
	}
	fmt.Fprintf(b, `}
// turn makes shift the shift of the copies that follow, with those that the parse made at it.
func (c *typedDocumentMove) turn(shift int) {
 if c.shift != 0 && c.shift != shift {
 if c.others == nil { c.others = make(map[int]typedDocumentMoveCopies) }
 c.others[c.shift] = typedDocumentMoveCopies{%s}
 copies := c.others[shift]
%s }
 c.shift = shift
}
`, save, load)
}

// documentCopy emits the copy of the values of a typed Document that documentClone (move false) or
// documentMove (move true) emits, and returns the expression of the copy of value, of type result.
func (t *TypedGen) documentCopy(b *strings.Builder, result types.Ty, move bool) string {
	var methods, tasks strings.Builder
	listNames := map[string]string{}
	var lists []listConv
	recv, helpers, prefix, pointer := "typedDocumentClone", &t.chelpers, "cv", "typedDocumentClonePointer"
	// span is the copy of the range of the value v.
	span := func(v string) string { return v + ".Span" }
	if move {
		recv, helpers, prefix, pointer = "typedDocumentMove", &t.mhelpers, "mv", "typedDocumentMovePointer"
		span = func(v string) string { return "c.M.Span(" + v + ".Span)" }
	}
	// spanLit is the field of a composite literal that copies the range of v, and spanAssign the statement
	// that does, which a parser without ranges leaves out.
	spanLit := func(v string) string { return t.rangeLit(span(v)) }
	spanAssign := func(v string) string {
		if t.spanless() {
			return ""
		}
		return "out.Span = " + span(v)
	}
	var clone func(types.Ty, string) string
	clone = func(x types.Ty, value string) string {
		switch x := x.(type) {
		case types.BasicTy:
			if x == types.TyInt || x == types.TyString || x == types.TyBool {
				return value
			}
			if x == types.TyErr && t.missing() {
				return "c.toErrorValue(" + value + ")"
			}
			if x == types.TyErr {
				return "c.toError(" + value + ")"
			}
			return "c.toOpen(" + value + ")"
		case common.Vrule:
			return "c." + helpers.get(prefix, "rule "+x.Name, x) + "(" + value + ")"
		case types.TupleTy:
			if len(x.Elems) == 0 {
				return value
			}
			return "c." + helpers.get(prefix, t.goType(x), x) + "(" + value + ")"
		case types.NodeTy:
			if x.Name == "" && (x.Value == types.TyTop || x.Value == types.TyAny) {
				return "c.toNode(" + value + ")"
			}
			return "c." + helpers.get(prefix, t.goType(x), x) + "(" + value + ")"
		case types.RecordTy:
			return "c.toNode(" + value + ")"
		case types.NamedTy:
			if x.Kind == 'c' {
				return "c.toMissing(" + value + ")"
			}
			return "c." + convName(x.Name) + "(" + value + ")"
		case types.JoinTy:
			if name, ok := t.Joins[x.String()]; ok {
				return "c." + convName(name) + "(" + value + ")"
			}
			if _, ok := t.joinGoType(x); ok {
				return clone(x.Alts[0], value)
			}
			return "c.toOpen(" + value + ")"
		case types.OptTy:
			switch optKind(t.goType(x.Elem)) {
			case "":
			case "tuple":
				return "c." + helpers.get(prefix, t.goType(x), x) + "(" + value + ")"
			default:
				return pointer + "(c, " + value + ")"
			}
			return clone(x.Elem, value)
		case types.ListTy:
			key := t.goType(x)
			name := listNames[key]
			if name == "" {
				name = fmt.Sprintf("list%d", len(lists))
				listNames[key] = name
				lists = append(lists, listConv{name: name, elem: x.Elem})
			}
			return "c." + name + "(" + value + ")"
		}
		panic("unrepresentable typed Document clone")
	}
	publication := clone(result, "value")
	// Values that hold text are copied whole: a string node (method Match, type TNode[string]),
	// Error and, in a grammar with #missing, Missing.
	terminals := []struct{ name, goType, chunk string }{{"Match", "TNode[string]", "match"}, {"Error", "Error", "error"}}
	if t.missing() {
		terminals = append(terminals, struct{ name, goType, chunk string }{"Missing", "Missing", "missing"})
		fmt.Fprintf(&methods, `func (c *%s) toErrorValue(v ErrorValue) ErrorValue {
 switch v := v.(type) {
 case *Error: return c.toError(v)
 case *Missing: return c.toMissing(v)
 }
 return nil
}
`, recv)
	}
	for _, terminal := range terminals {
		if move {
			// The TMove copies them, sharing each copy with the copy of the value's own form.
			move := "TMove" + terminal.name
			if terminal.name == "Match" && t.G.moveV() {
				move = "TMoveMatchV" // the cell holds no range to move
			}
			fmt.Fprintf(&methods, "func (c *typedDocumentMove) to%[1]s(v *%[2]s) *%[2]s { return %[3]s(c.M, v) }\n", terminal.name, terminal.goType, move)
			continue
		}
		fmt.Fprintf(&methods, `func (c *typedDocumentClone) to%[1]s(v *%[3]s) *%[3]s {
 if v == nil { return nil }
 if old, ok := c.seen%[1]s[v]; ok { return old }
 out := astNew(&c.%[2]s)
 *out = *v
 if c.seen%[1]s == nil { c.seen%[1]s = make(map[*%[3]s]*%[3]s) }; c.seen%[1]s[v] = out
 return out
}
`, terminal.name, terminal.chunk, terminal.goType)
	}
	var containsStruct func(types.Ty) bool
	containsStruct = func(x types.Ty) bool {
		switch x := x.(type) {
		case types.BasicTy:
			return x != types.TyInt && x != types.TyString && x != types.TyBool // an open value may hold one
		case types.RecordTy:
			return true
		case types.NamedTy:
			_, ok := t.Info.Fields[x.Name]
			return ok
		case types.OptTy:
			return containsStruct(x.Elem)
		case types.ListTy:
			return containsStruct(x.Elem)
		case types.JoinTy:
			for _, a := range x.Alts {
				if containsStruct(a) {
					return true
				}
			}
		case common.Vrule, types.TupleTy, types.NodeTy:
			return true
		}
		return false
	}
	for _, name := range t.structs {
		deferred := false
		for _, f := range t.Info.Fields[name] {
			deferred = deferred || containsStruct(f.T)
		}
		fmt.Fprintf(&methods, `func (c *%[6]s) %[3]s(v *%[1]s) *%[1]s {
 if v == nil { return nil }
 if old, ok := c.seen%[4]s[v]; ok { return old }
 out := astNew(&c.t%[4]s)
 %[2]s
%[5]s if c.seen%[4]s == nil { c.seen%[4]s = make(map[*%[1]s]*%[1]s) }; c.seen%[4]s[v] = out
`, t.ref(name), spanAssign("v"), convName(name), name, copyRanges(t, name, move), recv)
		target := &methods
		if deferred {
			methods.WriteString(" c.Tasks = append(c.Tasks, TypedDocumentCloneTask{Source: v, Target: out})\n return out\n}\n")
			fmt.Fprintf(&tasks, " case *%s:\n out := task.Target.(*%s)\n _ = out; _ = v\n", t.ref(name), t.ref(name))
			target = &tasks
		}
		for _, f := range t.Info.Fields[name] {
			fmt.Fprintf(target, " out.%s = %s\n", t.fieldGo(f.Name), clone(f.T, "v."+t.fieldGo(f.Name)))
		}
		if !deferred {
			methods.WriteString(" return out\n}\n")
		}
	}
	for _, name := range t.aliases {
		u := t.joinOf(name)
		if !t.representable(u) {
			continue
		}
		fmt.Fprintf(&methods, "func (c *%s) %s(v %s) %s {\n switch v := v.(type) {\n case *Error: return c.toError(v)\n", recv, convName(name), t.ref(name), t.ref(name))
		seen := map[string]bool{"*Error": true}
		if t.missing() {
			methods.WriteString(" case *Missing: return c.toMissing(v)\n")
			seen["*Missing"] = true
		}
		open := false
		for _, alternative := range u.Alts {
			goType := t.goType(alternative)
			if goType == "any" {
				// An open member, such as node, takes every other value of the join. A case
				// for it would hide the cases after it, and its clone is an any.
				open = true
				continue
			}
			if seen[goType] {
				continue // tuple and list nodes are all *TNode[any]
			}
			seen[goType] = true
			fmt.Fprintf(&methods, " case %s: return %s\n", goType, clone(alternative, "v"))
		}
		if open {
			fmt.Fprintf(&methods, " case nil:\n default: out, _ := c.toOpen(v).(%s); return out\n", t.ref(name))
		}
		methods.WriteString(" }\n return nil\n}\n")
	}
	// Values of open types (node, any, joins without a Go type of their own) are cloned by
	// their dynamic types.
	fmt.Fprintf(&methods, `func (c *%s) toOpen(v any) any {
 switch v := v.(type) {
 case *TNode[string]: return c.toMatch(v)
 case *TNode[any]: return c.toNode(v)
 case *Error: return c.toError(v)
 case []any: return c.toElems(v)
`, recv)
	if t.missing() {
		methods.WriteString(" case *Missing: return c.toMissing(v)\n")
	}
	for _, name := range t.structs {
		fmt.Fprintf(&methods, " case *%s: return c.%s(v)\n", t.ref(name), convName(name))
	}
	for _, name := range t.NodeTypes {
		n, _ := t.G.Prog.Check.NodeTypeOf(name)
		fmt.Fprintf(&methods, " case *%s: return %s\n", t.ref(name), clone(n, "v"))
	}
	fmt.Fprintf(&methods, ` }
 return v
}
func (c *%[1]s) toNode(v *TNode[any]) *TNode[any] {
 if v == nil { return nil }
 if old, ok := c.Values[v]; ok { return old.(*TNode[any]) }
 out := &TNode[any]{%[2]s}
 c.Remember(v, out)
 if elems, ok := v.Value.([]any); ok { out.Value = c.toElems(elems) } else { out.Value = v.Value }
 return out
}
func (c *%[1]s) toElems(v []any) []any {
 out := make([]any, len(v))
 for i, x := range v { out[i] = c.toOpen(x) }
 return out
}
`, recv, spanLit("v"))
	// The helpers of value-model types and the list cloners (more may be added while writing them).
	written := 0
	for i := 0; ; i++ {
		for ; written < len(helpers.order); written++ {
			h := helpers.order[written]
			g := t.goType(h.x)
			fmt.Fprintf(&methods, "func (c *%s) %s(v %s) %s {\n", recv, h.name, g, g)
			switch x := h.x.(type) {
			case common.Vrule:
				fmt.Fprintf(&methods, " return %s\n", clone(t.Vres[x.Name], "v"))
			case types.OptTy:
				fmt.Fprintf(&methods, " if v == nil { return nil }\n x := %s\n return &x\n", clone(x.Elem, "*v"))
			case types.TupleTy:
				methods.WriteString(" out := v\n")
				for j, e := range x.Elems {
					fmt.Fprintf(&methods, " out.E%d = %s\n", j, clone(e, fmt.Sprintf("v.E%d", j)))
				}
				methods.WriteString(" return out\n")
			case types.NodeTy:
				if x.Name != "" && move && x.Value == types.TyString {
					// A string node of a named node type is a string node of the typed library seen as
					// its type (TMatchAs), which the TMove copies.
					if t.G.moveV() {
						methods.WriteString(" return TMoveMatchV(c.M, v)\n")
					} else {
						methods.WriteString(" return TMoveMatch(c.M, v)\n")
					}
					break
				}
				if x.Name != "" {
					// A node of a named node type clones the node it embeds.
					fmt.Fprintf(&methods, " if v == nil { return nil }\n if old, ok := c.Values[v]; ok { return old.(%s) }\n out := &%s{}\n c.Remember(v, out)\n if u := %s; u != nil { out.TNode = *u }\n return out\n", g, g[1:], clone(x.Underlying(), "&v.TNode"))
					break
				}
				fmt.Fprintf(&methods, " if v == nil { return nil }\n if old, ok := c.Values[v]; ok { return old.(%s) }\n out := &%s{%s}\n c.Remember(v, out)\n out.Value = %s\n return out\n", g, g[1:], spanLit("v"), clone(x.Value, "v.Value"))
			}
			methods.WriteString("}\n")
		}
		if i >= len(lists) {
			break
		}
		list := lists[i]
		elem := t.goType(list.elem)
		value := clone(list.elem, "item")
		fmt.Fprintf(&methods, `func (c *%[4]s) %[1]s(v []%[2]s) []%[2]s {
 if v == nil { return nil }
 key := DocumentSliceKey{Length: len(v), Capacity: cap(v)}
 if cap(v) > 0 { key.First = &v[:1][0] }
 if key.First != nil { if old, ok := c.Slices[key]; ok { return old.([]%[2]s) } }
 out := astSlice(&c.%[1]sChunk, len(v))
 if key.First != nil { if c.Slices == nil { c.Slices = make(map[DocumentSliceKey]any) }; c.Slices[key] = out }
 for i, item := range v { out[i] = %[3]s }
 return out
}
`, list.name, elem, value, recv)
	}
	var seen []string
	if move {
		b.WriteString(`// typedDocumentMove copies the struct values of a typed Document that edits moved (TMover).
type typedDocumentMove struct {
 TypedDocumentCloneBase
 M *TMove
 // shift is the shift of the copies below, 0 before the first, and others holds those of the other
 // shifts of the parse.
 shift int
 others map[int]typedDocumentMoveCopies
`)
	} else {
		b.WriteString(`// typedDocumentClone publishes independent values without exposing cached nodes.
type typedDocumentClone struct {
 TypedDocumentCloneBase
 match astChunk[TNode[string]]
 error astChunk[Error]
`)
		seen = []string{"Match", "Error"}
		if t.missing() {
			b.WriteString(" missing astChunk[Missing]\n")
			seen = append(seen, "Missing")
		}
	}
	seen = append(seen, t.structs...)
	for _, name := range t.structs {
		fmt.Fprintf(b, " t%s astChunk[%s]\n", name, t.ref(name))
	}
	for _, name := range seen {
		goType := t.ref(name)
		switch name {
		case "Match":
			goType = "TNode[string]"
		case "Error", "Missing":
			goType = name
		}
		fmt.Fprintf(b, " seen%s map[*%s]*%s\n", name, goType, goType)
	}
	for _, list := range lists {
		fmt.Fprintf(b, " %sChunk astChunk[%s]\n", list.name, t.goType(list.elem))
	}
	if move && t.G.chunksInLib {
		// The most tasks that the stack of tasks has held at once in the parse.
		b.WriteString(" tasksPeak int\n")
		// MemoryBytes counts the copies for the memory limit of the parse (tslabs.MemoryBytes), and the
		// maps that keep them until the parse ends (TMoveForget), a key and a value for each entry,
		// and the stack of their tasks at the most that it has held at once in the parse, as the other
		// working stacks count. The local chunk helpers of the measurement references do not count.
		var chunks []string
		for _, name := range t.structs {
			chunks = append(chunks, "c.t"+name+".MemoryBytes()")
		}
		for _, list := range lists {
			chunks = append(chunks, "c."+list.name+"Chunk.MemoryBytes()")
		}
		chunks = append(chunks, "uint64(len(c.Values))*uint64(unsafe.Sizeof([2]any{}))",
			"uint64(len(c.Slices))*uint64(unsafe.Sizeof(DocumentSliceKey{})+unsafe.Sizeof([1]any{}))",
			"uint64(max(c.tasksPeak, len(c.Tasks)))*uint64(unsafe.Sizeof(TypedDocumentCloneTask{}))")
		if len(seen) > 0 {
			lens := make([]string, len(seen))
			for i, name := range seen {
				lens[i] = "len(c.seen" + name + ")"
			}
			chunks = append(chunks, "uint64("+strings.Join(lens, "+")+")*uint64(unsafe.Sizeof([2]uintptr{}))")
		}
		b.WriteString("}\nfunc (c *typedDocumentMove) MemoryBytes() uint64 { return " + strings.Join(chunks, " + ") + " }\n")
		b.WriteString("// OwnValues makes the copies that follow each have storage of their own.\nfunc (c *typedDocumentMove) OwnValues() {\n")
		for _, name := range t.structs {
			fmt.Fprintf(b, "\tc.t%s.OwnValues()\n", name)
		}
		for _, list := range lists {
			fmt.Fprintf(b, "\tc.%sChunk.OwnValues()\n", list.name)
		}
		b.WriteString("}\n")
	} else {
		b.WriteString("}\n")
	}
	peak := ""
	if move && t.G.chunksInLib {
		peak = "  c.tasksPeak = max(c.tasksPeak, len(c.Tasks))\n"
	}
	fmt.Fprintf(b, `func (c *%s) Finish() {
 for len(c.Tasks) > 0 {
%s  i := len(c.Tasks)-1
  task := c.Tasks[i]
  c.Tasks[i] = TypedDocumentCloneTask{}
  c.Tasks = c.Tasks[:i]
  switch v := task.Source.(type) {
`, recv, peak)
	b.WriteString(tasks.String())
	b.WriteString(`
 default: _ = v
 }
 }
 c.Control.Check()
}
`)
	if !move {
		b.WriteString("func (c *typedDocumentClone) Release() {\n c.ReleaseBase()\n")
		for _, name := range seen {
			fmt.Fprintf(b, " c.seen%s = nil\n", name)
		}
		b.WriteString("\n}\n")
	}
	fmt.Fprintf(b, `func %[1]s[T any](c *%[2]s, v *T) *T {
 if v == nil { return nil }
 if old, ok := c.Values[v]; ok { return old.(*T) }
 out := new(T)
 *out = *v
 c.Remember(v, out)
 return out
}
`, pointer, recv)
	b.WriteString(methods.String())
	return publication
}

// copyRanges returns the statement of the clone of the struct name that copies the ranges it keeps,
// moved by the move c.M if move.
func copyRanges(t *TypedGen, name string, move bool) string {
	if !t.hasRanges(name) {
		return ""
	}
	if move {
		return " out.TMoveRanges(v, c.M)\n"
	}
	return " out.TCopyRanges(v)\n"
}
