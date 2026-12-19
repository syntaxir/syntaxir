package libgo

import (
	"errors"
	"testing"
	"unsafe"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The bounds of these tests are written with the ratio 32 itself, not with chunkRatio, so that another
// ratio fails them: 1 or 8 make fewer and larger chunks and a larger unused tail, 64 or fixed chunks make
// more chunks.

// The chunks of an allocator grow with what it has handed out: 200,000 values take between 100 and 200
// chunks (the ratio 32 takes 140; 8 takes 51, 64 takes 230, fixed chunks of 256 take 786), no chunk is
// larger than the larger of 256 and 1/32 of the values before it, and the values allocated exceed those
// handed out by at most 1/32 of them and one fixed chunk.
func TestChunkGrowthIsGeometric(t *testing.T) {
	var c Chunk[[4]uint64]
	const n = 200000
	chunks, largest, before, sum := 0, 0, 0, 0
	for i := 0; i < n; i++ {
		free := len(c.free)
		Alloc(&c)
		switch {
		case len(c.free) > free: // a new chunk was made
			size := len(c.free) + 1
			if size > max(256, before/32) && size > 8 {
				t.Fatalf("chunk of %d after %d values, want at most %d", size, before, max(256, before/32))
			}
			chunks++
			largest = max(largest, size)
			sum += size
		case free == 0: // one of the first values, allocated on its own
			sum++
		}
		before = c.allocated
	}
	if chunks < 100 || chunks > 200 {
		t.Errorf("%d chunks for %d values, want 100 to 200", chunks, n)
	}
	if largest > max(256, c.allocated/32) {
		t.Errorf("the largest chunk is %d, want at most %d", largest, max(256, c.allocated/32))
	}
	if c.allocated != sum {
		t.Errorf("the chunk counts %d values allocated, its chunks hold %d", c.allocated, sum)
	}
	if c.allocated < n || c.allocated > n+n/32+256 {
		t.Errorf("allocated %d values for %d requests, want at most %d", c.allocated, n, n+n/32+256)
	}
}

// chunkMemory is the memory counter of one chunk, as the generated tslabs is of all of them.
type chunkMemory struct{ c Chunk[[4]uint64] }

func (m *chunkMemory) MemoryBytes() uint64 { return m.c.MemoryBytes() }

// The memory a chunk charges is the size of the values it allocated, grown chunks included, and the
// memory limit fails a parse on it.
func TestChunkMemoryIsChargedAndLimited(t *testing.T) {
	var m chunkMemory
	for range 100000 {
		Alloc(&m.c)
	}
	used := m.c.MemoryBytes()
	if want := uint64(m.c.allocated) * 32; used != want || m.c.allocated < 100000 {
		t.Fatalf("MemoryBytes %d for %d values of 32 bytes, want %d", used, m.c.allocated, want)
	}
	check := func(limit uint64) (err error) {
		c := newBudgetControl(sxirruntime.Limits{Memory: limit})
		c.memExt = &m
		defer func() {
			if r := recover(); r != nil {
				f, ok := r.(fatal)
				if !ok {
					panic(r)
				}
				err = f.err
			}
		}()
		c.checkMemory()
		return nil
	}
	if err := check(used); err != nil {
		t.Errorf("a limit of the bytes charged failed: %v", err)
	}
	var le *sxirruntime.LimitError
	if err := check(used - 1); !errors.As(err, &le) || le.Kind != sxirruntime.LimitMemory || le.Used != used {
		t.Errorf("a limit one byte below the bytes charged: %v, want a memory limit error with %d used", err, used)
	}
}

// Match cells are parse scratch in the parser's arena: NewMatch and NewMatchOrdinary, which the bodies
// of a generated parser without Documents call also under a memory limit, charge nothing to the memory
// used, and the held bytes count the arena chunks the cells occupy.
func TestMatchCellsInArena(t *testing.T) {
	for _, ordinary := range []bool{false, true} {
		p := &TParser{Parser: &Parser{g: &grammar{}}}
		const n = 100000
		cells := map[*TMatch]bool{}
		for range n {
			var m *TMatch
			if ordinary {
				m = p.NewMatchOrdinary(0, 0, "", false)
			} else {
				m = p.NewMatch(0, 0, "", false)
			}
			cells[m] = true
		}
		if len(cells) != n {
			t.Errorf("ordinary %v: %d distinct cells for %d matches", ordinary, len(cells), n)
		}
		if p.memUsed != 0 {
			t.Errorf("ordinary %v: match cells charged %d bytes to the memory used, want 0", ordinary, p.memUsed)
		}
		// The chunks start at nodeChunk cells and grow with the cells before them (chunkLimit), so the
		// arena counts the capacity of the chunks it took and no more.
		var want, before int
		for i, c := range p.matches.chunks {
			if size := max(nodeChunk, before/chunkRatio); len(c) != size {
				t.Errorf("ordinary %v: chunk %d holds %d cells after %d, want %d", ordinary, i, len(c), before, size)
			}
			before += len(c)
			want += len(c)
		}
		if want < n || want-n >= len(p.matches.chunks[len(p.matches.chunks)-1]) {
			t.Errorf("ordinary %v: %d cells in %d chunks for %d matches", ordinary, want, len(p.matches.chunks), n)
		}
		if bytes := uint64(want) * uint64(unsafe.Sizeof(TMatch{})); p.matches.bytes() != bytes || p.heldBytes() < bytes {
			t.Errorf("ordinary %v: arena %d bytes, held %d bytes, want %d bytes", ordinary, p.matches.bytes(), p.heldBytes(), bytes)
		}
	}
}

// The first chunk of match cells is nodeChunk cells, so a small parse counts one such chunk, and a pooled
// parser that kept the chunks of a larger parse counts only the chunks the next parse uses.
func TestMatchCellsFirstChunk(t *testing.T) {
	cell := uint64(unsafe.Sizeof(TMatch{}))
	p := &TParser{Parser: &Parser{g: &grammar{}}}
	p.NewMatch(0, 1, "a", false)
	if got, want := p.matches.bytes(), nodeChunk*cell; got != want {
		t.Fatalf("one cell: arena %d bytes, want %d", got, want)
	}
	for range 50000 {
		p.NewMatch(0, 1, "a", false)
	}
	large := p.matches.bytes()
	sizes := make([]int, len(p.matches.chunks))
	for i, c := range p.matches.chunks {
		sizes[i] = len(c)
	}
	b := newKeepBudget()
	p.matches.reset(&b)
	if len(p.matches.chunks) == 0 {
		t.Fatal("the reset kept no chunk")
	}
	for i, c := range p.matches.chunks {
		if len(c) != sizes[i] {
			t.Errorf("kept chunk %d holds %d cells, want %d", i, len(c), sizes[i])
		}
	}
	p.NewMatch(0, 1, "a", false)
	if got, want := p.matches.bytes(), nodeChunk*cell; got != want || got >= large {
		t.Errorf("one cell after a larger parse: arena %d bytes, want %d", got, want)
	}
	for range 50000 {
		p.NewMatch(0, 1, "a", false)
	}
	if got := p.matches.bytes(); got != large {
		t.Errorf("the same parse again: arena %d bytes, want %d", got, large)
	}
}

// Every allocator of node cells charges the chunk it takes, in the branch that takes it, whatever node
// it builds: the bodies of a generated parser without Documents call the Ordinary forms also under a
// memory limit. In a Document parse that may reuse earlier values (reuseHistory), each node is a
// chunk of its own and charges its own size.
func TestNodeChunksCharged(t *testing.T) {
	for name, alloc := range map[string]func(p *Parser){
		"buildNode":           func(p *Parser) { p.buildNode(valueimpl.NewData(valueimpl.SeqKind, 0, 0, 0)) },
		"NewNodeOrdinary":     func(p *Parser) { p.NewNodeOrdinary(valueimpl.NewData(valueimpl.SeqKind, 0, 0, 0)) },
		"NewTerminal":         func(p *Parser) { p.NewTerminal(0, 0, "") },
		"NewTerminalOrdinary": func(p *Parser) { p.NewTerminalOrdinary(0, 0, "") },
		"NewBranch":           func(p *Parser) { p.NewBranch(valueimpl.SeqKind, 0, 0, nil) },
		"NewBranchOrdinary":   func(p *Parser) { p.NewBranchOrdinary(valueimpl.SeqKind, 0, 0, nil) },
	} {
		const n = 3*nodeChunk + 1
		p := &Parser{}
		for range n {
			alloc(p)
		}
		if got, want := p.memUsed+p.nodeMemory(), uint64(4)*nodeChunk*nodeBytes; got != want {
			t.Errorf("%s: %d nodes charged %d bytes, want the 4 chunks, %d", name, n, got, want)
		}
		one := &Parser{}
		one.reuseHistory()
		for range n {
			alloc(one)
			if len(one.nodeSlab) != 0 || cap(one.nodeSlab) != 0 {
				t.Fatalf("%s reusing history: the node slab keeps %d of %d nodes, want none", name, len(one.nodeSlab), cap(one.nodeSlab))
			}
		}
		if got, want := one.memUsed+one.nodeMemory(), uint64(n)*nodeBytes; got != want {
			t.Errorf("%s reusing history: %d nodes charged %d bytes, want their own %d", name, n, got, want)
		}
	}
}

// The growth of a chunk depends on what its allocator has handed out (Chunk.allocated), so every way to
// hand out values counts them: the first values of Alloc and the first nonempty list, which are allocated
// on their own, and the lists above the small-list limit.
func TestChunkAllocatedCountsEveryAllocation(t *testing.T) {
	t.Run("the first values of Alloc", func(t *testing.T) {
		var c Chunk[[4]uint64]
		for i := 1; i <= 3; i++ {
			Alloc(&c)
			if c.allocated != i {
				t.Fatalf("after %d independent values the chunk counts %d", i, c.allocated)
			}
		}
	})
	t.Run("the first nonempty list", func(t *testing.T) {
		var c Chunk[[4]uint64]
		AllocSlice(&c, 5)
		if c.allocated != 5 {
			t.Fatalf("after a first list of 5 the chunk counts %d, want 5", c.allocated)
		}
	})
	t.Run("a list above the small-list limit", func(t *testing.T) {
		var c Chunk[[4]uint64]
		AllocSlice(&c, 5) // the first list is separate
		before := c.allocated
		AllocSlice(&c, 300)
		if c.allocated != before+300 {
			t.Fatalf("after a list of 300 the chunk counts %d, want %d", c.allocated, before+300)
		}
	})
}
