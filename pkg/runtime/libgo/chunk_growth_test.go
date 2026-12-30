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
// memory limit.
func TestNodeChunksCharged(t *testing.T) {
	for name, alloc := range map[string]func(p *Parser){
		"buildNode":           func(p *Parser) { p.buildNode(valueimpl.NewData(valueimpl.SeqKind, 0, 0, 0)) },
		"NewNodeOrdinary":     func(p *Parser) { p.NewNodeOrdinary(valueimpl.NewData(valueimpl.SeqKind, 0, 0, 0)) },
		"NewTerminalOrdinary": func(p *Parser) { p.NewTerminalOrdinary(0, 0, "", FlagTerminal) },
		"NewBranchOrdinary":   func(p *Parser) { p.NewBranchOrdinary(valueimpl.SeqKind, 0, 0, nil, 0) },
	} {
		p := &Parser{}
		const n = 3*nodeChunk + 1
		for range n {
			alloc(p)
		}
		if want := uint64(4) * nodeChunk * nodeBytes; p.takenBytes() != want {
			t.Errorf("%s: %d nodes charged %d bytes, want the 4 chunks, %d", name, n, p.takenBytes(), want)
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

// countedChunk takes the chunks of Chunk with a count of its own of the values and lists allocated alone, where
// Chunk reads it from the values allocated and the size of the next chunk.
type countedChunk struct {
	c     Chunk[uint64]
	alone int
}

func (s *countedChunk) alloc() {
	if len(s.c.free) == 0 {
		if s.alone < 3 {
			s.alone++
			s.c.allocated++
			return
		}
		s.c.grow(1, 8, 256)
	}
	s.c.free = s.c.free[1:]
}

func (s *countedChunk) allocSlice(n int) {
	if n == 0 {
		return
	}
	if n > 256 {
		s.c.allocated += n
		return
	}
	if len(s.c.free) < n {
		if s.alone == 0 {
			s.alone = 1
			s.c.allocated += n
			return
		}
		s.c.grow(n, 64, 1024)
	}
	s.c.free = s.c.free[n:]
}

// The first three values are allocated on their own, and so is the first nonempty small list, also after lists
// above the small-list limit; every later request finds the chunk that a separate count of them gives.
func TestChunkFirstValuesOnTheirOwn(t *testing.T) {
	check := func(t *testing.T, i, n int, c *Chunk[uint64], want *countedChunk) {
		t.Helper()
		if len(c.free) != len(want.c.free) || c.allocated != want.c.allocated {
			t.Fatalf("request %d of %d: %d free of %d allocated, want %d of %d", i, n, len(c.free), c.allocated, len(want.c.free), want.c.allocated)
		}
	}
	var c Chunk[uint64]
	var want countedChunk
	for i := range 20000 {
		Alloc(&c)
		want.alloc()
		check(t, i, 1, &c, &want)
	}
	sizes := []int{0, 1, 300, 5, 64, 256, 257, 3, 0, 100, 2000, 1}
	for first := range sizes {
		var c Chunk[uint64]
		var want countedChunk
		for i := range 5000 {
			n := sizes[(first+i*(1+i/len(sizes)))%len(sizes)]
			if got := AllocSlice(&c, n); len(got) != n || cap(got) != n {
				t.Fatalf("a list of %d has length %d and capacity %d", n, len(got), cap(got))
			}
			want.allocSlice(n)
			check(t, i, n, &c, &want)
		}
	}
}

// A parser holds a chunk for each type of its values in every parse, so a chunk is its unused values, the size of
// the next chunk and the count, and nothing more.
func TestChunkSize(t *testing.T) {
	if got, want := unsafe.Sizeof(Chunk[uint64]{}), 5*unsafe.Sizeof(uintptr(0)); got != want {
		t.Errorf("a chunk takes %d bytes, want %d", got, want)
	}
}
