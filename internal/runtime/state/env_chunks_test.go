package state

import (
	"fmt"
	goruntime "runtime"
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/pkg/runtime"
)

// envTestParser returns a parser with n variables, the variable in slot i holding i.
func envTestParser(n int) *Parser {
	vals := make([]any, n)
	for i := range vals {
		vals[i] = i
	}
	p := &Parser{}
	p.SetVars(vals)
	return p
}

// TestRebindsTakeEnvironmentChunks pins that the rebinds of a parse take their nodes from the chunks
// of the parser (envChunks): a thousand rebinds of an environment of one variable, of a full leaf, of
// a leaf of more than four variables and of a trie of two and three levels allocate a few chunks, not
// a node each, MemUsed counts the bytes of the chunks they took, and every saved environment keeps
// its values.
func TestRebindsTakeEnvironmentChunks(t *testing.T) {
	const binds = 1000
	for _, n := range []int{1, 4, 5, 17, 280} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			p := envTestParser(n)
			saved := make([]*Env, 0, binds)
			// The values are boxed before the count starts: boxing an int allocates.
			vals := make([]any, binds)
			for i := range vals {
				vals[i] = -1 - i
			}
			var before, after goruntime.MemStats
			goruntime.ReadMemStats(&before)
			for i := range binds {
				saved = append(saved, p.Env)
				p.Bind(i%n, vals[i])
			}
			goruntime.ReadMemStats(&after)
			// Each kind of node starts at 8 and doubles up to 256 per chunk; the values of the nodes
			// of more than four variables start at 64 and double up to 1024.
			if allocs, limit := after.Mallocs-before.Mallocs, uint64(binds/16); allocs > limit {
				t.Errorf("%d rebinds of %d variables allocated %d objects, more than %d", binds, n, allocs, limit)
			}
			if p.MemUsed == 0 {
				t.Errorf("MemUsed counted none of the chunks the rebinds took")
			}
			for i, e := range saved {
				for slot := range n {
					want := any(slot)
					for j := i - 1; j >= 0; j-- {
						if j%n == slot {
							want = -1 - j
							break
						}
					}
					if got := e.Get(slot, p.envLevels); got != want {
						t.Fatalf("saved environment %d holds %v in slot %d, want %v", i, got, slot, want)
					}
				}
			}
		})
	}
}

// TestEnvironmentChunksCounted pins that MemUsed counts exactly the bytes of the chunks the rebinds
// take, and that a rebind under a memory limit counts nothing else for its copies: the chunks are its
// memory.
func TestEnvironmentChunksCounted(t *testing.T) {
	p := envTestParser(1)
	p.Control = NewBudgetControl(nil, runtime.Limits{Memory: 1 << 40})
	for i := range 9 {
		p.Bind(0, -1-i)
	}
	// Nine rebinds take a chunk of 8 leaves and one of 16.
	if want := uint64(8+16) * uint64(unsafe.Sizeof(envLeaf1{})); p.MemUsed != want {
		t.Errorf("MemUsed = %d after nine rebinds, want %d (the two chunks of leaves)", p.MemUsed, want)
	}
	if p.Control.values != 0 {
		t.Errorf("the rebinds counted %d bytes of values besides their chunks", p.Control.values)
	}
}

// TestHeldBytesCountEnvironmentOnlyInStreams pins that heldBytes counts the environment in use apart
// from its chunks only in a stream, which returns the chunks of the copies made before its splits: in
// a batch parse MemUsed counts it with those chunks, and counting it again would count it twice.
func TestHeldBytesCountEnvironmentOnlyInStreams(t *testing.T) {
	p := envTestParser(280)
	p.Bind(3, -1)
	batch := p.heldBytes()
	p.Input.Stream = true
	stream := p.heldBytes()
	if want := uint64(p.envLevels+1) * envNodeBytes; stream-batch != want {
		t.Errorf("a stream holds %d bytes more than a batch parse, want %d (the environment in use)", stream-batch, want)
	}
	p.Env = p.initEnv
	if p.heldBytes() != batch {
		t.Errorf("a stream counted the initial environment, which the program holds")
	}
}

// TestStreamsStartNewEnvironmentChunks pins that a stream starts new environment chunks where it lets
// go of the storage of the elements it delivered (splitChunks, StartStreamChunks), and so does a parse
// whose memory a limit counts from zero (AttachMemory): a chunk kept across them would chain the
// earlier elements to the parser, or count a chunk that an earlier parse took.
func TestStreamsStartNewEnvironmentChunks(t *testing.T) {
	for _, c := range []struct {
		name  string
		start func(p *Parser)
	}{
		{"splitChunks", func(p *Parser) { p.splitChunks() }},
		{"StartStreamChunks", func(p *Parser) { p.StartStreamChunks() }},
		{"AttachMemory", func(p *Parser) {
			NewBudgetControl(nil, runtime.Limits{Memory: 1 << 40}).AttachMemory(p)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := envTestParser(1)
			p.Bind(0, -1)
			if len(p.envs.leaf1.free) == 0 {
				t.Fatal("the rebind left no unused leaf in its chunk")
			}
			c.start(p)
			if len(p.envs.leaf1.free) != 0 || p.envs.leaf1.next != 0 {
				t.Errorf("the parser kept the environment chunk (%d unused leaves)", len(p.envs.leaf1.free))
			}
			if got := p.Env.Get(0, p.envLevels); got != -1 {
				t.Errorf("the environment in use holds %v, want -1", got)
			}
		})
	}
}
