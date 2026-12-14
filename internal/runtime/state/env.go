package state

import "unsafe"

// Env is a persistent vector with one current value per declared variable, indexed by the
// variable's slot (its position in the declaration order). A vector with at most envWidth
// variables is one node holding the values; a larger one is a trie of nodes with envWidth
// children, whose depth (the levels above the leaves) every holder knows from the variable
// count (EnvLevels). Environments saved for rollback are never modified: a rebind copies the
// nodes on the path to its slot and shares the rest.
type Env struct {
	// vals holds the values of a leaf; in an inner node every element is the *Env of a child.
	vals []any
}

const (
	envBits  = 4
	envWidth = 1 << envBits
	envMask  = envWidth - 1
)

// EnvLevels returns the number of levels above the leaves of an environment of n variables.
func EnvLevels(n int) int {
	levels := 0
	for limit := envWidth; n > limit; limit <<= envBits {
		levels++
	}
	return levels
}

// NewEnv returns the environment that holds vals; levels is EnvLevels(len(vals)).
func NewEnv(vals []any, levels int) *Env {
	if len(vals) == 0 {
		return nil
	}
	if levels == 0 {
		return &Env{vals: append([]any(nil), vals...)}
	}
	span := 1 << (envBits * levels)
	kids := make([]any, 0, (len(vals)+span-1)/span)
	for lo := 0; lo < len(vals); lo += span {
		hi := min(lo+span, len(vals))
		kids = append(kids, NewEnv(vals[lo:hi], levels-1))
	}
	return &Env{vals: kids}
}

// Get returns the value of the variable in slot i.
func (e *Env) Get(i, levels int) any {
	v := e.binding(i, levels)
	if a, ok := v.(assigned); ok {
		return a.s
	}
	return v
}

// binding returns what slot i holds: the value of the variable, or for a string that an assignment of a
// Document parse bound, the value with the stamp of that assignment (assigned).
func (e *Env) binding(i, levels int) any {
	for l := levels; l > 0; l-- {
		e = e.vals[i>>(envBits*l)&envMask].(*Env)
	}
	return e.vals[i&envMask]
}

// Set returns the environment that differs from e in the value of slot i, with its nodes from the
// chunks of p (envChunks). The copied nodes are those on the path to the slot: levels+1 of them.
func (e *Env) Set(p *Parser, i, levels int, v any) *Env {
	if levels == 0 {
		return e.setLeaf(p, i, v)
	}
	k := i >> (envBits * levels) & envMask
	n := p.envNode(len(e.vals))
	copy(n.vals, e.vals)
	n.vals[k] = e.vals[k].(*Env).Set(p, i&(1<<(envBits*levels)-1), levels-1, v)
	return n
}

// setLeaf copies a leaf. The leaves of up to four variables, the common case, are each one node with
// their values.
func (e *Env) setLeaf(p *Parser, i int, v any) *Env {
	var n *Env
	switch len(e.vals) {
	case 1:
		l := &p.envs.leaf1.take(&p.MemUsed, 1, 8, 256)[0]
		l.vals = l.a[:]
		n = &l.Env
	case 2:
		l := &p.envs.leaf2.take(&p.MemUsed, 1, 8, 256)[0]
		l.a = [2]any(e.vals)
		l.vals = l.a[:]
		n = &l.Env
	case 3:
		l := &p.envs.leaf3.take(&p.MemUsed, 1, 8, 256)[0]
		l.a = [3]any(e.vals)
		l.vals = l.a[:]
		n = &l.Env
	case 4:
		l := &p.envs.leaf4.take(&p.MemUsed, 1, 8, 256)[0]
		l.a = [4]any(e.vals)
		l.vals = l.a[:]
		n = &l.Env
	default:
		n = p.envNode(len(e.vals))
		copy(n.vals, e.vals)
	}
	n.vals[i] = v
	return n
}

// envNode returns an environment node with n zero values, for a leaf of more than four variables or an
// inner node.
func (p *Parser) envNode(n int) *Env {
	e := &p.envs.nodes.take(&p.MemUsed, 1, 8, 256)[0]
	e.vals = p.envs.vals.take(&p.MemUsed, n, 64, 1024)
	return e
}

// The leaves of one to four variables, each one node with its values.
type (
	envLeaf1 struct {
		Env
		a [1]any
	}
	envLeaf2 struct {
		Env
		a [2]any
	}
	envLeaf3 struct {
		Env
		a [3]any
	}
	envLeaf4 struct {
		Env
		a [4]any
	}
)

// envChunks holds the chunks of the environment nodes that the rebinds of a parse copy: the leaves of
// one to four variables, the other nodes, and their values. A rebind takes its levels+1 nodes from them
// instead of allocating each, and MemUsed counts each chunk when it is taken. The chunks are never
// rewound, since a node that a rebind copied may still be referenced after the parse backtracks over
// it: by a saved environment (Mark), by the rule scopes and operator results that restore one, and
// by a memo key's values. A stream starts new chunks when it lets go of the storage of the elements
// it delivered (splitChunks, StartStreamChunks), so that the nodes of its later rebinds do not chain
// the earlier elements' chunks to the parser.
type envChunks struct {
	leaf1 envChunk[envLeaf1]
	leaf2 envChunk[envLeaf2]
	leaf3 envChunk[envLeaf3]
	leaf4 envChunk[envLeaf4]
	nodes envChunk[Env]
	vals  envChunk[any]
}

// envChunk holds the unused values of one chunk of environment storage and the size of the next.
type envChunk[T any] struct {
	free []T
	next int
}

// take returns n zero values of the chunk, with capacity n. When it has fewer left it starts a new
// chunk of at least n values, doubling from initial up to limit, and adds its bytes to *mem.
func (s *envChunk[T]) take(mem *uint64, n, initial, limit int) []T {
	if len(s.free) < n {
		size := s.next
		if size == 0 {
			size = initial
		}
		for size < n {
			size *= 2
		}
		s.free = make([]T, size)
		s.next = min(size*2, limit)
		*mem += uint64(size) * uint64(unsafe.Sizeof(s.free[0]))
	}
	v := s.free[:n:n]
	s.free = s.free[n:]
	return v
}

// SetVars makes vals the values of the variables of the parser, in slot order, and the
// environment the current one.
func (p *Parser) SetVars(vals []any) {
	p.envLevels = EnvLevels(len(vals))
	p.Env = NewEnv(vals, p.envLevels)
}

// EnvDepth returns the depth of the parser's environment, for Env.Get and Env.Set.
func (p *Parser) EnvDepth() int { return p.envLevels }
