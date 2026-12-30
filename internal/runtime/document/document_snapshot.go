package document

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unsafe"
	"weak"

	value "syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Snapshot owns an immutable parse outcome for one document revision. Readers
// may use it concurrently with later edits of its single-owner Document.
type Snapshot struct {
	version    DocumentVersion
	unit       input.PositionUnit
	text       string
	graph      snapshotGraph
	parseError error
	stats      runtime.ParseStats
}

type snapshotGraph struct {
	snapshotPositionState
	nodes       []snapshotRecord
	refs        []*snapshotRecord                        // candidate mode; immutable records may come from older graphs
	childChunks map[*snapshotRecord]*snapshotChildChunks // only records with shared child runs
	root        int
}

type snapshotPosition struct {
	start, end int32
}

type snapshotPositionDelta struct {
	start, end int32
}

func relativeSnapshotPosition(r *snapshotRecord, pos snapshotPosition) (snapshotPositionDelta, bool) {
	start, end := int64(pos.start)-int64(r.start), int64(pos.end)-int64(r.end)
	if start < -(1<<31) || start > (1<<31)-1 || end < -(1<<31) || end > (1<<31)-1 {
		return snapshotPositionDelta{}, false
	}
	return snapshotPositionDelta{int32(start), int32(end)}, true
}

func (g *snapshotGraph) count() int {
	if g.refs != nil {
		return len(g.refs)
	}
	return len(g.nodes)
}

func (g *snapshotGraph) at(i int) *snapshotRecord {
	if g.refs != nil {
		return g.refs[i]
	}
	return &g.nodes[i]
}

type snapshotRecord struct {
	kind                          *valueimpl.Kind
	start, end                    int32
	text                          string
	children                      []int
	fields                        valueimpl.Fields
	fresh, terminal, childChunked bool
}

const snapshotChildChunkSize = 256

type snapshotChildChunks struct {
	parts  [][]int
	length int
}

func (g *snapshotGraph) childCount(r *snapshotRecord) int {
	if r.childChunked {
		return g.childChunks[r].length
	}
	return len(r.children)
}

func (g *snapshotGraph) hasChildren(r *snapshotRecord) bool {
	return r.children != nil || r.childChunked
}

func (g *snapshotGraph) childID(r *snapshotRecord, i int) int {
	if r.childChunked {
		return g.childChunks[r].parts[i/snapshotChildChunkSize][i%snapshotChildChunkSize]
	}
	return r.children[i]
}

func (g *snapshotGraph) childChunk(r *snapshotRecord, i, length int) []int {
	if r.childChunked {
		chunks := g.childChunks[r]
		if i >= len(chunks.parts) || len(chunks.parts[i]) != length {
			return nil
		}
		return chunks.parts[i]
	}
	start := i * snapshotChildChunkSize
	if start+length > len(r.children) {
		return nil
	}
	return r.children[start : start+length]
}

type snapshotRef int

// SnapshotField holds an immutable scalar or SnapshotNode, never a mutable Node.
type SnapshotField struct {
	Name  string
	Value any
}

// Version returns the captured text revision.
func (s *Snapshot) Version() DocumentVersion { return s.version }

// Unit returns the position unit of the captured graph.
func (s *Snapshot) Unit() input.PositionUnit { return s.unit }

// Text returns the captured text.
func (s *Snapshot) Text() string { return s.text }

// Root returns the captured root, or the zero handle for a nil result.
func (s *Snapshot) Root() SnapshotNode { return snapshotHandle(&s.graph, s.graph.root) }

// Stats returns the evaluation and memo counts for this capture's parse.
func (s *Snapshot) Stats() runtime.ParseStats { return s.stats }

// Error returns a defensive copy of the captured diagnostic.
func (s *Snapshot) Error() error { return copySnapshotError(nil, s.parseError) }

func snapshotHandle(g *snapshotGraph, id int) SnapshotNode {
	if id == 0 {
		return SnapshotNode{}
	}
	ref := g.at(id - 1)
	n := newSnapshotHandle(g, ref, id)
	if ref.childChunked {
		n.chunks = g.childChunks[ref]
	}
	return n
}

var zeroSnapshotRecord snapshotRecord

func (n SnapshotNode) record() *snapshotRecord {
	if !n.Valid() {
		return &zeroSnapshotRecord
	}
	return n.ref
}

// Valid reports whether the handle denotes a non-nil node.
func (n SnapshotNode) Valid() bool { return n.graph != nil && n.ref != nil }

// Type returns the node type, or an empty string for nil.
func (n SnapshotNode) Type() string { return n.record().kind.TypeName() }

// Rule returns the originating rule, or an empty string for nil.
func (n SnapshotNode) Rule() string { return n.record().kind.RuleName() }

// Text returns terminal text.
func (n SnapshotNode) Text() string { return n.record().text }

// IsTerminal reports whether the node is terminal.
func (n SnapshotNode) IsTerminal() bool { return n.record().terminal }

// ChildCount includes nil child slots.
func (n SnapshotNode) ChildCount() int {
	if !n.Valid() {
		return 0
	}
	if n.chunks != nil {
		return n.chunks.length
	}
	return len(n.ref.children)
}

// Child returns an indexed child; an invalid index panics like slice indexing.
func (n SnapshotNode) Child(i int) SnapshotNode {
	if n.chunks != nil {
		return snapshotHandle(n.graph, n.chunks.parts[i/snapshotChildChunkSize][i%snapshotChildChunkSize])
	}
	return snapshotHandle(n.graph, n.record().children[i])
}

// fields returns the fields of the node, none for a box, which keeps its value in the one field of
// its record.
func (n SnapshotNode) fields() valueimpl.Fields {
	if r := n.record(); r.kind != valueimpl.BoxKind {
		return r.fields
	}
	return nil
}

// Kind returns what the node stands for, as Node.Kind does. Like Node.Kind, it panics on a nil node.
func (n SnapshotNode) Kind() sxirvalue.NodeKind {
	if !n.Valid() {
		panic("sxir: Kind of a nil snapshot node")
	}
	return value.KindOfShape(n.shape())
}

func (n SnapshotNode) shape() valueimpl.Shape {
	r := n.record()
	return valueimpl.ShapeOfKind(r.kind, r.terminal)
}

// Len returns the number of elements of a tuple or a list (KindTuple, KindList, KindTupleValue,
// KindListValue), counting nil elements, and 0 for other nodes and for nil, as Node.Len does.
func (n SnapshotNode) Len() int {
	switch n.shape() {
	case valueimpl.ShapeTuple, valueimpl.ShapeList, valueimpl.ShapeTupleValue, valueimpl.ShapeListValue:
		return n.ChildCount()
	}
	return 0
}

// Value returns the value of a KindValue node (such as an int, a string or a bool) and the string of
// a KindString node; it returns nil for other nodes and for nil, as Node.Value does.
func (n SnapshotNode) Value() any {
	if !n.Valid() {
		return nil
	}
	switch n.shape() {
	case valueimpl.ShapeBox:
		return n.record().fields[0].Value
	case valueimpl.ShapeString:
		return n.record().text
	}
	return nil
}

func (n SnapshotNode) fieldValue(v any) any {
	if id, ok := v.(snapshotRef); ok {
		return snapshotHandle(n.graph, int(id))
	}
	return v
}

// Field distinguishes absent fields from present nil values.
func (n SnapshotNode) Field(name string) (any, bool) {
	v, ok := n.fields().Get(name)
	return n.fieldValue(v), ok
}

// Fields returns an owned slice in stored order. Typed nil nodes remain zero handles.
func (n SnapshotNode) Fields() []SnapshotField {
	fs := n.fields()
	if fs == nil {
		return nil
	}
	out := make([]SnapshotField, len(fs))
	for i, f := range fs {
		out[i] = SnapshotField{f.Name, n.fieldValue(f.Value)}
	}
	return out
}

// Materialize makes an independent graph, preserving sharing, cycles,
// nil child slots, and nil versus allocated-empty slices.
func (s *Snapshot) Materialize() sxirvalue.Node {
	if s.graph.root == 0 {
		return sxirvalue.Node{}
	}
	nodes := make([]*valueimpl.Node, s.graph.count())
	for i := range nodes {
		r := s.graph.at(i)
		pos := s.graph.position(i, r)
		nodes[i] = value.Ptr(valueimpl.NewData(r.kind, pos.start, pos.end, valueimpl.FlagIf(r.fresh, valueimpl.FlagFresh)|valueimpl.FlagIf(r.terminal, valueimpl.FlagTerminal)).WithText(r.text))
	}
	node := func(id int) *valueimpl.Node {
		if id == 0 {
			return nil
		}
		return nodes[id-1]
	}
	for i := range nodes {
		r := s.graph.at(i)
		n := nodes[i]
		if r.childChunked {
			chunks := s.graph.childChunks[r]
			elems := make([]*valueimpl.Node, chunks.length)
			for part, ids := range chunks.parts {
				for j, id := range ids {
					elems[part*snapshotChildChunkSize+j] = node(id)
				}
			}
			value.D(n).SetElems(elems)
		} else if r.children != nil {
			elems := make([]*valueimpl.Node, len(r.children))
			for j, id := range r.children {
				elems[j] = node(id)
			}
			value.D(n).SetElems(elems)
		}
		if r.kind == valueimpl.BoxKind {
			value.D(n).SetBox(r.fields[0].Value)
		} else if r.fields != nil {
			fs := make(valueimpl.Fields, len(r.fields))
			for j, f := range r.fields {
				if id, ok := f.Value.(snapshotRef); ok {
					f.Value = node(int(id))
				}
				fs[j] = f
			}
			value.D(n).SetFields(fs)
		}
	}
	return sxirvalue.NodeOf(node(s.graph.root))
}

// snapshotContext observes actual cancellation without adding a field or a
// branch to ordinary parser controllers. It is private to a capture invocation.
type snapshotContext struct {
	context.Context
	interrupted bool
}

func (c *snapshotContext) Err() error {
	err := c.Context.Err()
	c.interrupted = c.interrupted || err != nil
	return err
}

// SnapshotWith parses and freezes the current text with fully resolved options.
// Cancellation and the memory limit cover both phases and the compute limit the
// parse: freezing is Document work, which no Compute limit counts. Interruption
// returns nil.
func (d *Document) SnapshotWith(o state.ParseOptions) (*Snapshot, error) {
	return d.snapshotWith(o, nil)
}

// interruptsSnapshot reports whether err is an exhausted resource limit of the invocation, which
// publishes no snapshot, so that the snapshot published before stays the last one; a parse that the
// missing-token limit stops captures none either (parseWithCapture). The depth limit is not one: a
// parse nested too deeply is a run-time error of the parse, which a snapshot records as it records
// the error of an action.
func interruptsSnapshot(err error) bool {
	var le *runtime.LimitError
	return errors.As(err, &le) && le.Kind != runtime.LimitDepth
}

func (d *Document) snapshotWith(o state.ParseOptions, legacy **valueimpl.Node) (*Snapshot, error) {
	if err := d.checkOptions(o); err != nil {
		return nil, err
	}
	var observed *snapshotContext
	if o.Context != nil {
		observed = &snapshotContext{Context: o.Context}
		o.Context = observed
	}
	var result *Snapshot
	output := input.OutputUnavailable
	_, err := d.parseWithCapture(o, func(p *state.Parser, root *valueimpl.Node, parseErr error) error {
		if observed != nil && observed.interrupted || interruptsSnapshot(parseErr) {
			return parseErr
		}
		p.Control.Check()
		err := copySnapshotError(p, parseErr)
		graph, captureErr := freezeSnapshotGraph(p, root)
		if captureErr != nil {
			captureErr.ParseError = err
			p.Control.Check()
			return captureErr
		}
		if snapshotSharingEnabled && graph.root != 0 {
			graph = d.shareWithPrevious(p, graph)
		}
		// input.text may lazily build tables. Keep that work private to this
		// capture, rather than mutating Document-owned input during freezing.
		in := p.Input
		in.Control = p.Control
		if in.Pieces != nil {
			pieces := *in.Pieces
			in.Pieces = &pieces
		}
		text := in.Text(0, in.Loaded())
		// Always copy the full text through bounded input reservations.
		var out strings.Builder
		for off := 0; off < len(text); {
			n := min(4096, len(text)-off)
			p.Control.Charge(uint64(n))
			if off == 0 {
				out.Grow(len(text))
			}
			out.WriteString(text[off : off+n])
			off += n
		}
		returnedError := copySnapshotError(p, err)
		p.Control.Check()
		candidate := &Snapshot{version: d.Version(), unit: d.Unit(), text: out.String(), graph: graph, parseError: err, stats: d.stats}
		nextOutput := input.OutputMayHaveChanged
		if d.changes != nil && d.changes.previous != nil {
			nextOutput = input.OutputChanged
			if equalChangeSnapshotsControlled(p, d.changes.previous, candidate) {
				nextOutput = input.OutputUnchanged
			}
		}
		p.Control.Check()
		result, output = candidate, nextOutput
		if legacy != nil {
			*legacy = root
		}
		if snapshotSharingEnabled {
			d.previousSnapshot = weak.Make(&result.graph)
			d.previousRoot = result.graph.root
		}
		return returnedError
	})
	d.recordOutcome(result, output)
	return result, err
}

func copySnapshotError(p *state.Parser, err error) error {
	syntax := func(e *sxirvalue.SyntaxError) *sxirvalue.SyntaxError {
		if e == nil {
			return nil
		}
		if p != nil {
			p.Spend()
		}
		out := *e
		out.Expected, out.Messages = copyStrings(p, e.Expected), copyStrings(p, e.Messages)
		return &out
	}
	switch e := err.(type) {
	case nil:
		return nil
	case *sxirvalue.SyntaxError:
		return syntax(e)
	case sxirvalue.SyntaxErrors:
		if e == nil {
			return sxirvalue.SyntaxErrors(nil)
		}
		out := make(sxirvalue.SyntaxErrors, len(e))
		for i, x := range e {
			out[i] = syntax(x)
		}
		return out
	case *runtime.LimitError:
		if e == nil {
			return (*runtime.LimitError)(nil)
		}
		out := *e
		return &out
	default:
		// Current non-syntax engine errors are immutable formatted messages.
		// Interrupted context errors never reach successful capture.
		return err
	}
}

type snapshotEdge struct {
	child bool
	index int
	name  string
}
type snapshotFrame struct {
	node     *valueimpl.Node // a stored node that is not a shift object
	dist     int32           // the distance at which the graph reaches node
	id, next int
	edge     snapshotEdge
	elems    valueimpl.ElemCursor[valueimpl.Node] // the elements of node not yet visited
}

// newSnapshotFrame returns the frame of the reference (n, dist), whose element edges come before its
// field edges.
func newSnapshotFrame(n *valueimpl.Node, dist int32, id int, edge snapshotEdge) snapshotFrame {
	return snapshotFrame{node: n, dist: dist, id: id, edge: edge, elems: value.D(n).Cursor()}
}

// snapshotKey is the identity of a node in a frozen graph: a reference, the stored node and the
// distance at which the graph reaches it.
type snapshotKey struct {
	node *valueimpl.Node
	dist int32
}

// unsupportedBox returns the dynamic type of the value of a box node that a snapshot cannot hold, as
// it cannot hold a field value of that type, and nil for any other node.
func unsupportedBox(n *valueimpl.Node) reflect.Type {
	if n == nil || n.D().Kind() != valueimpl.BoxKind {
		return nil
	}
	return unsupportedValue(n)
}

// unsupportedValue is unsupportedBox for a box node. It is a call of its own, so that the test of
// the kind, which every node of a snapshot takes, inlines.
func unsupportedValue(n *valueimpl.Node) reflect.Type {
	switch v := value.D(n).Box(); v.(type) {
	case nil, int, string, bool:
		return nil
	default:
		return reflect.TypeOf(v)
	}
}

// freezeSnapshotGraph registers identities before following their edges. The
// explicit DFS stack gives deterministic child-then-field rejection paths and
// supports arbitrary depth and caller-created cycles without recursion. A node is
// identified by the reference that reaches it: a shift object is followed, and each
// record holds the positions resolved at the distance of its reference.
func freezeSnapshotGraph(p *state.Parser, root *valueimpl.Node) (snapshotGraph, *runtime.SnapshotCaptureError) {
	var g snapshotGraph
	if root == nil {
		return g, nil
	}
	seen := make(map[snapshotKey]int)
	register := func(n *valueimpl.Node, d int32) (int, bool) {
		if n == nil {
			return 0, false
		}
		if id, ok := seen[snapshotKey{n, d}]; ok {
			return id, false
		}
		p.Spend()
		// A snapshot keeps fields as pairs, so it records the kind without a layout.
		r := snapshotRecord{kind: value.D(n).Kind().Plain(), start: value.D(n).Start + d, end: value.D(n).End + d, text: value.D(n).Text(), fresh: value.D(n).Fresh(), terminal: value.D(n).Terminal()}
		// A restored list is flat, with the same elements in the same order as a chunked one.
		if elems, flat := value.D(n).Flat(); !flat || elems != nil {
			r.children = make([]int, value.D(n).Len())
		}
		if value.D(n).HasFields() {
			r.fields = make(valueimpl.Fields, value.D(n).NumFields())
		}
		if r.kind == valueimpl.BoxKind {
			// A box carries its value in the one field of its record, which no accessor exposes
			// as a field, so a record stays as small as it was.
			r.fields = valueimpl.Fields{{Value: value.D(n).Box()}}
		}
		g.nodes = state.GrowSpend(p, g.nodes, 1)
		g.nodes = append(g.nodes, r)
		id := len(g.nodes)
		seen[snapshotKey{n, d}] = id
		return id, true
	}
	root, rootDist := valueimpl.Follow(root, 0)
	if t := unsupportedBox(root); t != nil {
		return snapshotGraph{}, &runtime.SnapshotCaptureError{Path: "root", ValueType: t}
	}
	g.root, _ = register(root, rootDist)
	stack := []snapshotFrame{newSnapshotFrame(root, rootDist, g.root, snapshotEdge{})}
	for len(stack) > 0 {
		p.Spend()
		f := &stack[len(stack)-1]
		var child *valueimpl.Node
		var dist int32
		var edge snapshotEdge
		if f.next < value.D(f.node).Len() {
			edge = snapshotEdge{child: true, index: f.next}
			child, dist, _ = f.elems.Next()
			child, dist = valueimpl.Follow(child, f.dist+dist)
		} else {
			i := f.next - value.D(f.node).Len()
			if i >= value.D(f.node).NumFields() {
				stack = stack[:len(stack)-1]
				continue
			}
			field := value.D(f.node).FieldAt(i)
			edge = snapshotEdge{index: i, name: field.Name}
			var val any
			switch v := field.Value.(type) {
			case *valueimpl.Node:
				child, dist = valueimpl.Follow(v, f.dist)
			case nil, int, string, bool:
				val = v
			default:
				return snapshotGraph{}, &runtime.SnapshotCaptureError{Path: snapshotFieldPath(p, stack, edge), ValueType: reflect.TypeOf(v)}
			}
			g.nodes[f.id-1].fields[i] = valueimpl.NodeField{Name: field.Name, Value: val}
		}
		if t := unsupportedBox(child); t != nil {
			return snapshotGraph{}, &runtime.SnapshotCaptureError{Path: snapshotFieldPath(p, stack, edge), ValueType: t}
		}
		id, fresh := register(child, dist)
		if edge.child {
			g.nodes[f.id-1].children[edge.index] = id
		} else if _, ok := value.D(f.node).FieldAt(edge.index).Value.(*valueimpl.Node); ok {
			g.nodes[f.id-1].fields[edge.index].Value = snapshotRef(id)
		}
		f.next++
		if fresh {
			stack = state.GrowSpend(p, stack, 1)
			stack = append(stack, newSnapshotFrame(child, dist, id, edge))
		}
	}
	return g, nil
}
func snapshotFieldPath(p *state.Parser, stack []snapshotFrame, edge snapshotEdge) string {
	var out strings.Builder
	out.WriteString("root")
	write := func(e snapshotEdge) {
		p.Spend()
		if e.child {
			out.WriteString(".Children[")
			out.WriteString(strconv.Itoa(e.index))
			out.WriteByte(']')
			return
		}
		out.WriteString(".Fields[")
		out.WriteString(strconv.Itoa(e.index))
		out.WriteString("](")
		// Quote one rune at a time so even caller-supplied long field names
		// remain interruptible while building the rejection path.
		out.WriteByte('"')
		for _, r := range e.name {
			p.Spend()
			q := strconv.QuoteRune(r)
			if r == '\'' {
				q = "'"
			} else if r == '"' {
				q = `\"`
			} else {
				q = q[1 : len(q)-1]
			}
			out.WriteString(q)
		}
		out.WriteString("\")")
	}
	for _, f := range stack[1:] {
		write(f.edge)
	}
	write(edge)
	return out.String()
}

// shareWithPrevious reuses the records of the previous snapshot's graph where it is still alive.
// Reuse only saves memory, and the collector decides whether the previous graph is alive, so the
// capture reserves the Document units of the reuse as a function of the new graph alone, whenever a
// previous snapshot of the same root was taken: the units never depend on collection, or on what
// the previous snapshot held. The reuse itself then runs unmetered, within what was reserved, and
// still observes cancellation.
//
// A graph whose values a pass from scratch built shares nothing. Its texts are parts of the text of its
// revision, so records shared from snapshot to snapshot over many such passes would keep a whole text for
// each. A recovery pass can be from scratch in every parse: after each drop of the recovery memo alone, and
// where no result of the pass is kept for later ones, as when every rule reaches an insertion.
func (d *Document) shareWithPrevious(p *state.Parser, next snapshotGraph) snapshotGraph {
	if d.previousRoot != next.root {
		return next
	}
	p.SpendN(uint64(snapshotSharingCharge(&next)))
	p.Control.Check()
	if !p.HasOwnValues() && p.Tuning().DocPassMut != state.DocPassScratchShares {
		return next
	}
	previous := d.previousSnapshot.Value()
	if previous == nil {
		return next
	}
	if c := p.Control; c != nil {
		used, limit := c.Used, c.Limits.Compute
		c.Limits.Compute = 0
		defer func() { c.Used, c.Limits.Compute = used, limit }()
	}
	return shareSnapshotGraph(p, previous, next)
}

// snapshotSharingCharge bounds the work of reusing records for next: a visit of each record, one
// unit for every byte read twice of its text and field names and string values, and for every child
// and field.
func snapshotSharingCharge(next *snapshotGraph) int {
	n := 0
	for i := range next.nodes {
		r := &next.nodes[i]
		n += 2 + 2*len(r.text) + len(r.children) + len(r.fields)
		for _, f := range r.fields {
			n += 2 * len(f.Name)
			if s, ok := f.Value.(string); ok {
				n += 2 * len(s)
			}
		}
	}
	return n
}

// shareSnapshotGraph reuses immutable records after freezing the current parse.
// The default requires exact metadata; the private position-overlay candidate
// keeps changed metadata separately. No mutable Node or parser slice is shared.
func shareSnapshotGraph(p *state.Parser, previous *snapshotGraph, next snapshotGraph) snapshotGraph {
	if previous == nil || previous.root != next.root {
		return next
	}
	matches := make([]uint64, (len(next.nodes)+63)/64)
	ownedCount := 0
	// Keep the flat-record path free of sidecar lookups and comparator wrappers.
	if snapshotPositionOverlayEnabled {
		relative := make([]uint64, len(matches))
		relativeCount := 0
		for i := range next.nodes {
			p.Spend()
			if i < previous.count() && sameSnapshotPayload(p, previous, previous.at(i), &next, &next.nodes[i]) {
				old := previous.position(i, previous.at(i))
				current := next.position(i, &next.nodes[i])
				if old == current {
					matches[i/64] |= 1 << uint(i%64)
					continue
				}
				if _, fits := relativeSnapshotPosition(previous.at(i), current); fits {
					relative[i/64] |= 1 << uint(i%64)
					relativeCount++
				}
			}
			ownedCount++
		}
		// This is an allocation heuristic: sharing the records pays for the
		// positions of every node only where enough of them moved.
		if uint64(relativeCount)*uint64(unsafe.Sizeof(snapshotRecord{})) > uint64(len(next.nodes))*uint64(unsafe.Sizeof(snapshotPositionDelta{}))*4/3 {
			for i := range matches {
				p.Spend()
				matches[i] |= relative[i]
			}
			ownedCount -= relativeCount
		}
	} else if previous.childChunks == nil {
		for i := range next.nodes {
			p.Spend()
			if i < previous.count() && sameFlatSnapshotRecord(p, previous.at(i), &next.nodes[i]) {
				matches[i/64] |= 1 << uint(i%64)
			} else {
				ownedCount++
			}
		}
	} else {
		for i := range next.nodes {
			p.Spend()
			if i < previous.count() && sameSnapshotRecord(p, previous, previous.at(i), &next, &next.nodes[i]) {
				matches[i/64] |= 1 << uint(i%64)
			} else {
				ownedCount++
			}
		}
	}
	// The per-version pointer directory costs one word per node. Keep the
	// contiguous reference graph when too few records can be reused.
	if len(next.nodes) < 128 || (len(next.nodes)-ownedCount)*4 < len(next.nodes) {
		return next
	}
	shared := snapshotGraph{refs: make([]*snapshotRecord, len(next.nodes)), root: next.root}
	needsPositions := false
	for i := range next.nodes {
		p.Spend()
		if matches[i/64]&(1<<uint(i%64)) != 0 {
			ref := previous.at(i)
			shared.refs[i] = ref
			if snapshotPositionOverlayEnabled && (ref.start != next.nodes[i].start || ref.end != next.nodes[i].end) {
				needsPositions = true
			}
			if ref.childChunked {
				chunks := previous.childChunks[ref]
				if shared.childChunks == nil {
					shared.childChunks = make(map[*snapshotRecord]*snapshotChildChunks)
				}
				shared.childChunks[ref] = chunks
			}
		} else {
			// Each new record is an allocation of its own: later graphs share single records, and
			// a record in an array of them would keep the others, which later parses replace.
			ref := new(snapshotRecord)
			*ref = next.nodes[i]
			shared.refs[i] = ref
			if snapshotChildChunksEnabled && i < previous.count() {
				if chunks := shareSnapshotChildren(p, previous, previous.at(i), ref); chunks != nil {
					if shared.childChunks == nil {
						shared.childChunks = make(map[*snapshotRecord]*snapshotChildChunks)
					}
					shared.childChunks[ref] = chunks
				}
			}
		}
	}
	if snapshotPositionOverlayEnabled && needsPositions {
		shared.setPositions(p, &next)
	}
	return shared
}

func sameSnapshotPayload(p *state.Parser, ag *snapshotGraph, a *snapshotRecord, bg *snapshotGraph, b *snapshotRecord) bool {
	if a.kind != b.kind || a.fresh != b.fresh || a.terminal != b.terminal ||
		ag.hasChildren(a) != bg.hasChildren(b) || (a.fields == nil) != (b.fields == nil) ||
		ag.childCount(a) != bg.childCount(b) || len(a.fields) != len(b.fields) || len(a.text) != len(b.text) {
		return false
	}
	if p.CompareText(a.text, b.text) != 0 || !sameSnapshotChildren(p, ag, a, bg, b) {
		return false
	}
	for i, f := range a.fields {
		p.Spend()
		other := b.fields[i]
		if p.CompareText(f.Name, other.Name) != 0 || !sameSnapshotFieldValue(p, f.Value, other.Value) {
			return false
		}
	}
	return true
}

// shareSnapshotChildren keeps only immutable child-ID runs. A reused view may
// point into an older flat child slice, but never into an old graph or parser.
// Changed runs own exact-size backing arrays, so later snapshots do not retain
// a whole discarded child slice through one changed run.
func shareSnapshotChildren(p *state.Parser, previousGraph *snapshotGraph, previous, next *snapshotRecord) *snapshotChildChunks {
	if len(next.children) < 4*snapshotChildChunkSize || !previousGraph.hasChildren(previous) {
		return nil
	}
	count := (len(next.children) + snapshotChildChunkSize - 1) / snapshotChildChunkSize
	equal := make([]bool, count)
	matches := 0
	for i := range equal {
		start := i * snapshotChildChunkSize
		end := min(start+snapshotChildChunkSize, len(next.children))
		p.SpendN(uint64(end - start))
		old := previousGraph.childChunk(previous, i, end-start)
		if len(old) != 0 && slices.Equal(old, next.children[start:end]) {
			equal[i] = true
			matches++
		}
	}
	if matches*4 < count*3 {
		return nil
	}
	chunks := make([][]int, count)
	for i := range chunks {
		p.Spend()
		start := i * snapshotChildChunkSize
		end := min(start+snapshotChildChunkSize, len(next.children))
		if equal[i] {
			chunks[i] = previousGraph.childChunk(previous, i, end-start)
		} else {
			p.SpendN(uint64(end - start))
			chunks[i] = append(make([]int, 0, end-start), next.children[start:end]...)
		}
	}
	length := len(next.children)
	next.children = nil
	next.childChunked = true
	return &snapshotChildChunks{parts: chunks, length: length}
}

func sameSnapshotRecord(p *state.Parser, ag *snapshotGraph, a *snapshotRecord, bg *snapshotGraph, b *snapshotRecord) bool {
	if !a.childChunked && !b.childChunked {
		return sameFlatSnapshotRecord(p, a, b)
	}
	if a.kind != b.kind || a.start != b.start || a.end != b.end ||
		a.fresh != b.fresh || a.terminal != b.terminal ||
		ag.hasChildren(a) != bg.hasChildren(b) ||
		(a.fields == nil) != (b.fields == nil) || ag.childCount(a) != bg.childCount(b) ||
		len(a.fields) != len(b.fields) || len(a.text) != len(b.text) {
		return false
	}
	if p.CompareText(a.text, b.text) != 0 {
		return false
	}
	// A large repetition root can have many edges even when no node changed.
	// Charge and compare bounded spans so a controller can interrupt the scan.
	if !sameSnapshotChildren(p, ag, a, bg, b) {
		return false
	}
	for i, f := range a.fields {
		p.Spend()
		other := b.fields[i]
		if p.CompareText(f.Name, other.Name) != 0 || !sameSnapshotFieldValue(p, f.Value, other.Value) {
			return false
		}
	}
	return true
}

func sameFlatSnapshotRecord(p *state.Parser, a, b *snapshotRecord) bool {
	if a.kind != b.kind || a.start != b.start || a.end != b.end ||
		a.fresh != b.fresh || a.terminal != b.terminal ||
		(a.children == nil) != (b.children == nil) ||
		(a.fields == nil) != (b.fields == nil) || len(a.children) != len(b.children) ||
		len(a.fields) != len(b.fields) || len(a.text) != len(b.text) {
		return false
	}
	if p.CompareText(a.text, b.text) != 0 {
		return false
	}
	for offset := 0; offset < len(a.children); offset += 4096 {
		end := min(offset+4096, len(a.children))
		p.SpendN(uint64(end - offset))
		if !slices.Equal(a.children[offset:end], b.children[offset:end]) {
			return false
		}
	}
	for i, f := range a.fields {
		p.Spend()
		other := b.fields[i]
		if p.CompareText(f.Name, other.Name) != 0 || !sameSnapshotFieldValue(p, f.Value, other.Value) {
			return false
		}
	}
	return true
}

func sameSnapshotChildren(p *state.Parser, ag *snapshotGraph, a *snapshotRecord, bg *snapshotGraph, b *snapshotRecord) bool {
	count := ag.childCount(a)
	if !a.childChunked && !b.childChunked {
		for offset := 0; offset < count; offset += 4096 {
			end := min(offset+4096, count)
			p.SpendN(uint64(end - offset))
			if !slices.Equal(a.children[offset:end], b.children[offset:end]) {
				return false
			}
		}
		return true
	}
	for offset := 0; offset < count; offset += snapshotChildChunkSize {
		end := min(offset+snapshotChildChunkSize, count)
		p.SpendN(uint64(end - offset))
		if !slices.Equal(ag.childChunk(a, offset/snapshotChildChunkSize, end-offset), bg.childChunk(b, offset/snapshotChildChunkSize, end-offset)) {
			return false
		}
	}
	return true
}

func sameSnapshotFieldValue(p *state.Parser, a, b any) bool {
	switch v := a.(type) {
	case nil:
		return b == nil
	case snapshotRef:
		w, ok := b.(snapshotRef)
		return ok && v == w
	case int:
		w, ok := b.(int)
		return ok && v == w
	case string:
		w, ok := b.(string)
		return ok && p.CompareText(v, w) == 0
	case bool:
		w, ok := b.(bool)
		return ok && v == w
	default:
		panic("unsupported frozen snapshot field")
	}
}
