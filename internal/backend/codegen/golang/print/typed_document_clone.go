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
// that a parse makes are kept until it ends (TMoveForget), so that a value that two moved values
// share is copied once.
func (t *TypedGen) documentMove(b *strings.Builder) {
	t.documentCopy(b, types.TyTop, true)
	b.WriteString(`func (c *typedDocumentMove) TMoveStruct(m *TMove, v TVal) TVal {
 c.M = m
 out, _ := c.toOpen(v).(TVal)
 c.Finish()
 return out
}
// key is the key of the value v in c.Values for the shift of the move: a value that the parse reuses at
// two shifts is copied once per shift, so that each copy has the range of its position.
func (c *typedDocumentMove) key(v any) any { return struct{ v any; s int }{v, c.M.Shift} }

// sliceKey is the key of a list in c.Values for the shift of the move (see key).
func (c *typedDocumentMove) sliceKey(k DocumentSliceKey) any { return struct{ k DocumentSliceKey; s int }{k, c.M.Shift} }

func (c *typedDocumentMove) TMoveForget() {
 c.M = nil
 clear(c.Values)
`)
	for _, name := range t.structs {
		fmt.Fprintf(b, " clear(c.seen%s)\n", name)
	}
	b.WriteString("}\n")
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
	// valueKey is the key of the value v in c.Values: the value itself for a clone, and for a move the value with the
	// shift of the move (c.key), since a move copies a value once per shift. lookup and remember are the statements
	// that read and write that copy.
	valueKey := func(v string) string {
		if move {
			return "c.key(" + v + ")"
		}
		return v
	}
	lookup := func(v string) string { return "c.Values[" + valueKey(v) + "]" }
	remember := func(v, out string) string { return "c.Remember(" + valueKey(v) + ", " + out + ")" }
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
		// A move copies a value once per shift, since the shift of a move is the one of its entry: one
		// value moved by two shifts in a parse has a copy for each. The key is an anonymous struct, so
		// that the generated code needs no name from the library.
		key, keyType := "v", "*"+t.ref(name)
		if move {
			keyType = "struct{ v *" + t.ref(name) + "; s int }"
			key = keyType + "{v, c.M.Shift}"
		}
		fmt.Fprintf(&methods, `func (c *%[6]s) %[3]s(v *%[1]s) *%[1]s {
 if v == nil { return nil }
 if old, ok := c.seen%[4]s[%[7]s]; ok { return old }
 out := astNew(&c.t%[4]s)
 %[2]s
%[5]s if c.seen%[4]s == nil { c.seen%[4]s = make(map[%[8]s]*%[1]s) }; c.seen%[4]s[%[7]s] = out
`, t.ref(name), spanAssign("v"), convName(name), name, copyRanges(t, name, move), recv, key, keyType)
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
 if old, ok := %[3]s; ok { return old.(*TNode[any]) }
 out := &TNode[any]{%[2]s}
 %[4]s
 if elems, ok := v.Value.([]any); ok { out.Value = c.toElems(elems) } else { out.Value = v.Value }
 return out
}
func (c *%[1]s) toElems(v []any) []any {
 out := make([]any, len(v))
 for i, x := range v { out[i] = c.toOpen(x) }
 return out
}
`, recv, spanLit("v"), lookup("v"), remember("v", "out"))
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
					fmt.Fprintf(&methods, " if v == nil { return nil }\n if old, ok := %s; ok { return old.(%s) }\n out := &%s{}\n %s\n if u := %s; u != nil { out.TNode = *u }\n return out\n", lookup("v"), g, g[1:], remember("v", "out"), clone(x.Underlying(), "&v.TNode"))
					break
				}
				fmt.Fprintf(&methods, " if v == nil { return nil }\n if old, ok := %s; ok { return old.(%s) }\n out := &%s{%s}\n %s\n out.Value = %s\n return out\n", lookup("v"), g, g[1:], spanLit("v"), remember("v", "out"), clone(x.Value, "v.Value"))
			}
			methods.WriteString("}\n")
		}
		if i >= len(lists) {
			break
		}
		list := lists[i]
		elem := t.goType(list.elem)
		value := clone(list.elem, "item")
		// A move copies a list once per shift of its values, so its key carries the shift (sliceKey).
		lookup, store := "c.Slices[key]", "if c.Slices == nil { c.Slices = make(map[DocumentSliceKey]any) }; c.Slices[key] = out"
		if move {
			lookup = "c.Values[c.sliceKey(key)]"
			store = "if c.Values == nil { c.Values = make(map[any]any) }; c.Values[c.sliceKey(key)] = out"
		}
		fmt.Fprintf(&methods, `func (c *%[4]s) %[1]s(v []%[2]s) []%[2]s {
 if v == nil { return nil }
 key := DocumentSliceKey{Length: len(v), Capacity: cap(v)}
 if cap(v) > 0 { key.First = &v[:1][0] }
 if key.First != nil { if old, ok := %[5]s; ok { return old.([]%[2]s) } }
 out := astSlice(&c.%[1]sChunk, len(v))
 if key.First != nil { %[6]s }
 for i, item := range v { out[i] = %[3]s }
 return out
}
`, list.name, elem, value, recv, lookup, store)
	}
	var seen []string
	if move {
		b.WriteString(`// typedDocumentMove copies the struct values of a typed Document that edits moved (TMover).
type typedDocumentMove struct {
 TypedDocumentCloneBase
 M *TMove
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
		if move {
			fmt.Fprintf(b, " seen%s map[struct{ v *%s; s int }]*%s\n", name, goType, goType)
			continue
		}
		fmt.Fprintf(b, " seen%s map[*%s]*%s\n", name, goType, goType)
	}
	for _, list := range lists {
		fmt.Fprintf(b, " %sChunk astChunk[%s]\n", list.name, t.goType(list.elem))
	}
	if move && t.G.chunksInLib {
		// MemoryBytes counts the copies for the memory limit of the parse (tslabs.MemoryBytes); the
		// local chunk helpers of the measurement references do not count.
		var chunks []string
		for _, name := range t.structs {
			chunks = append(chunks, "c.t"+name+".MemoryBytes()")
		}
		for _, list := range lists {
			chunks = append(chunks, "c."+list.name+"Chunk.MemoryBytes()")
		}
		if len(chunks) == 0 {
			chunks = []string{"0"}
		}
		b.WriteString("}\nfunc (c *typedDocumentMove) MemoryBytes() uint64 { return " + strings.Join(chunks, " + ") + " }\n")
	} else {
		b.WriteString("}\n")
	}
	fmt.Fprintf(b, `func (c *%s) Finish() {
 for len(c.Tasks) > 0 {
  i := len(c.Tasks)-1
  task := c.Tasks[i]
  c.Tasks[i] = TypedDocumentCloneTask{}
  c.Tasks = c.Tasks[:i]
  switch v := task.Source.(type) {
`, recv)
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
 if old, ok := %[3]s; ok { return old.(*T) }
 out := new(T)
 *out = *v
 %[4]s
 return out
}
`, pointer, recv, lookup("v"), remember("v", "out"))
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
