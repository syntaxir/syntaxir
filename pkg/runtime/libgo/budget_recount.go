package libgo

import "unsafe"

// The count of the memory that the holders of a memo keep, which the engine and the generated
// parsers share (core.go): each parser provides its memo (eachMemoHolder), its diagnostic limit
// (diagnosticLimited) and its memory limit (BudgetControl.memoryLimit).
//
// A prune replaces what the parse charged as it built keys, lists of errors and buffers with what the
// holders that remain reach, each shared object once. The holders are the memo entries, the skip records
// and, for the lists of errors, the record of recovered errors. The first prune that finds something charged
// walks them all (recountSkipBytes, recountMemoHeld), and from then on each store and each drop of a holder
// tells holdings, so a later prune walks none of the holders that stay.

// holdings counts, in a parse with a memory limit that prunes, the holders of each shared object and the
// bytes of the objects that have one. Its own storage lasts as long as the parse and counts too (heldBytes).
type holdings struct {
	// skips and memo report that the skip records count in skipBytes, and that the memo entries and the errors
	// of the skip records count in bytes.
	skips, memo bool
	// skipBytes is the bytes of the buffers of elements that the skip records share, each once (valBuf.refs),
	// and of the error entries that each record made.
	skipBytes uint64
	// refs holds the number of the holders of each key of a memo entry, by its first value, of each list of
	// recovered errors and, with withErrors, of each error. The lists that refs holds are holders themselves.
	refs map[unsafe.Pointer]uint32
	// bytes is the bytes of the objects in refs.
	bytes uint64
	// withErrors includes the errors themselves; otherwise only the lists count.
	withErrors bool
	// loose are the objects whose last holder went since the last prune. They stay in refs until the next one
	// (settle), so that a store that replaces a holder with another of the same list, or of a list that
	// holds it, as each step of a growth does, does not walk the list again.
	loose []looseObject
	// record is the number of the entries of the record of recovered errors that count as holders: the
	// first ones, as no parse backtracks before a commit.
	record int
	stack  []recEntry
	// loosePeak and stackPeak are the most that loose and stack have held at once.
	loosePeak, stackPeak int
}

const (
	holderBytes = ptrBytes + uint64(unsafe.Sizeof(uint32(0)))
	looseBytes  = uint64(unsafe.Sizeof(looseObject{}))
)

// heldBytes returns the bytes of the holdings themselves: the entries of refs, and the lists at the most that
// each has held at once, as the working stacks of the parse count.
func (h *holdings) heldBytes() uint64 {
	if h == nil {
		return 0
	}
	return uint64(len(h.refs))*holderBytes + notePeak(&h.loosePeak, h.loose)*looseBytes + notePeak(&h.stackPeak, h.stack)*recEntryBytes
}

// looseObject is an object without a holder: errors, or a key of a memo entry.
type looseObject struct {
	errs recEntry
	key  []any
}

// object returns the object that e names and its bytes, or nil if e names none that counts.
func (h *holdings) object(e recEntry) (unsafe.Pointer, uint64) {
	switch {
	case e.list != nil:
		return unsafe.Pointer(e.list), errListBytes + uint64(cap(e.list.entries))*recEntryBytes
	case e.err != nil && h.withErrors:
		return unsafe.Pointer(e.err), syntaxErrorSize(e.err)
	}
	return nil, 0
}

// hold adds a holder of the errors e. It walks the lists that had none in refs and returns its steps: a list
// without a holder at a prune is out of reach of the parse, so each list is walked once, and once more when
// settle removes it.
func (h *holdings) hold(e recEntry) (steps int) {
	h.stack = append(h.stack, e)
	for len(h.stack) > 0 {
		x := h.stack[len(h.stack)-1]
		h.stack = cutStack(&h.stackPeak, h.stack, len(h.stack)-1)
		steps++
		o, bytes := h.object(x)
		if o == nil {
			continue
		}
		n, met := h.refs[o]
		h.refs[o] = n + 1
		if met {
			continue
		}
		h.bytes += bytes
		if x.list != nil {
			h.stack = append(h.stack, x.list.entries...)
		}
	}
	return steps
}

// drop removes a holder of the errors e.
func (h *holdings) drop(e recEntry) {
	if o, _ := h.object(e); o != nil {
		if h.refs[o]--; h.refs[o] == 0 {
			h.loose = append(h.loose, looseObject{errs: e})
		}
	}
}

// holdKey adds a memo entry that holds the key env, and dropKey removes one.
func (h *holdings) holdKey(env []any) {
	if len(env) == 0 {
		return
	}
	o := unsafe.Pointer(&env[0])
	n, met := h.refs[o]
	h.refs[o] = n + 1
	if !met {
		h.bytes += uint64(len(env)) * anyBytes
	}
}

func (h *holdings) dropKey(env []any) {
	if len(env) == 0 {
		return
	}
	o := unsafe.Pointer(&env[0])
	if h.refs[o]--; h.refs[o] == 0 {
		h.loose = append(h.loose, looseObject{key: env})
	}
}

// settle removes the objects that have no holder, with what only they hold, and returns its steps: one for
// each holder that went, and one for each entry of a list removed.
func (h *holdings) settle() (steps int) {
	for len(h.loose) > 0 {
		x := h.loose[len(h.loose)-1]
		h.loose[len(h.loose)-1] = looseObject{}
		h.loose = cutStack(&h.loosePeak, h.loose, len(h.loose)-1)
		steps++
		var o unsafe.Pointer
		var bytes uint64
		if len(x.key) > 0 {
			o, bytes = unsafe.Pointer(&x.key[0]), uint64(len(x.key))*anyBytes
		} else {
			o, bytes = h.object(x.errs)
		}
		if n, met := h.refs[o]; !met || n != 0 {
			continue // it was removed already, or has a holder again
		}
		delete(h.refs, o)
		h.bytes -= bytes
		if l := x.errs.list; l != nil {
			steps += len(l.entries)
			for _, e := range l.entries {
				h.drop(e)
			}
		}
	}
	return steps
}

// holdRecord makes the entries that the record of recovered errors has new since the last prune holders, and
// returns its steps. No parse backtracks before a commit, so the entries before them are those of the last prune.
func (h *holdings) holdRecord(record []recEntry) (steps int) {
	for _, e := range record[h.record:] {
		steps += h.hold(e)
	}
	h.record = len(record)
	return steps
}

// dropRecord removes the entries of the record, which the commit empties, and returns its steps.
func (h *holdings) dropRecord(record []recEntry) (steps int) {
	for _, e := range record[:h.record] {
		h.drop(e)
	}
	steps, h.record = h.record, 0
	return steps
}

// holdSkip adds the record r of a skip table, and dropSkip removes it.
func (h *holdings) holdSkip(r *skipRecord) {
	if h.skips {
		h.skipBytes += uint64(r.errBytes) + r.holdVals()
	}
	if h.memo && r.errs != nil {
		h.hold(*r.errs)
	}
}

func (h *holdings) dropSkip(r *skipRecord) {
	if h.skips {
		h.skipBytes -= uint64(r.errBytes) + r.dropVals()
	}
	if h.memo && r.errs != nil {
		h.drop(*r.errs)
	}
}

// holdings returns the holdings of the parse, which the first prune makes.
func (p *Parser) holdings() *holdings {
	if p.holds == nil {
		p.holds = &holdings{refs: map[unsafe.Pointer]uint32{}, withErrors: p.diagnosticLimited()}
		for _, s := range p.skipTables {
			if s != nil {
				s.holds = p.holds
			}
		}
	}
	return p.holds
}

// newSkipSlots returns the slots of a site that has none.
func (p *Parser) newSkipSlots() *skipSlots { return &skipSlots{holds: p.holds} }

// recountSkipBytes replaces skipBytes, under a memory limit, with what the records of the skip tables
// hold: the buffers of elements that they share, each once, and the error entries that each made.
// skipBytes counts each buffer and entry where a walk makes it, and nothing takes them off when the
// records that hold them are dropped or stored over; a stream prunes its records with no walk in
// progress, so the records hold all that skipBytes counts that is still held. It returns its steps.
func (p *Parser) recountSkipBytes() (steps int) {
	if !p.countsMemory() {
		return 0
	}
	h := p.holdings()
	if !h.skips {
		h.skips = true
		for _, s := range p.skipTables {
			steps += s.each(func(r *skipRecord) { h.skipBytes += uint64(r.errBytes) + r.holdVals() })
		}
	}
	p.skipBytes = h.skipBytes
	return steps + 1
}

// recountMemoHeld replaces memoryCounts.memoHeld, at a memo prune, with the bytes that the
// holders that remain reach: the keys of the memo entries, and the lists of recovered errors of
// the entries, the skip records and the record, with, under a diagnostic limit, the errors
// themselves, which Recovered counts through errs otherwise. Each shared key and list counts once.
// It runs only for a finite memory limit and only if something was charged, so it costs the
// unlimited path nothing. It is not a charged step: its units would depend on the representation
// of the lists, and the compute total is the same with or without a memory limit.
//
// It returns its steps. The first call that finds something charged walks every holder, which the stores
// of the holders pay for; a later one takes the entries that the record has new, and what lost its last holder.
func (p *Parser) recountMemoHeld() (steps int) {
	if !p.countsMemory() || p.Control.memoryLimit() == 0 || p.Control.memoHeld == 0 {
		return 0
	}
	h := p.holdings()
	if !h.memo {
		h.memo = true
		p.holdMemo(h)
		p.eachMemoHolder(func(errs recEntry, env []any) {
			steps += 1 + h.hold(errs)
			h.holdKey(env)
		})
		for _, s := range p.skipTables {
			steps += s.each(func(r *skipRecord) {
				if r.errs != nil {
					steps += h.hold(*r.errs)
				}
			})
		}
	}
	steps += h.holdRecord(p.Recovered)
	steps += h.settle()
	p.Control.memoHeld = h.bytes
	if h.withErrors {
		// The commit settles the errors, which empties the record (streamSettleErrors).
		steps += h.dropRecord(p.Recovered)
	}
	return steps
}
