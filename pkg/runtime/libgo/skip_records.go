package libgo

import (
	"math"
	"unsafe"
)

// The records of the walks of skip-run sites (skip_walks.go; see "Skip Runs" in spec/runtime/parsing.md
// and the proofs in spec/proofs/skip-runs.md). The slot of a position in the table of a site is fresh,
// visited or recorded; a record holds what the rest of a walk from its position did.

// The parts of the records that the mutants of a parse break (the engine's Tuning.SkipMut). A parser
// that breaks none, the library's, has skipMut false for each of them.
const (
	skipKeepPos      = 1 + iota // the end: the position stays at the record
	skipNoExpected              // the farthest failure and its expectations
	skipNoExamined              // the end of the examined range
	skipNoFrom                  // the start of the examined range
	skipNeverRecord             // walks stay plain
	skipEarlyStore              // records are stored when their iteration ends and never completed
	skipIgnoreEnv               // the key leaves out the variables
	skipKeepEnv                 // a hit leaves the variables as they are, not as the walk of the record bound them
	skipAnyList                 // a walk that builds values takes the records of value-free walks
	skipKeyEnvObject            // the key holds the environment as an object besides the values of its variables
	skipScanKeys                // a lookup steps through every record of the site before it takes the one of its key
	skipDocLate                 // a walk of a Document parse records from a visited position only, as other walks do
	skipDocCold                 // the sites of a Document parse turn hot as those of other parses do
	skipDocCopy                 // a Document walk that takes a record after its own iterations counts the suffix as a copy
	skipDocWhole                // the iterations that a Document run takes from a record hold the range of the record's rest
	skipNoMinimum               // a record holds the most iterations, so a walk that takes it never fails below its minimum
	skipNoEmptyLast             // a record leaves out a last iteration that matched the empty string
)

// runKeySlots are the slots of the variables that key the records of a run site that is not free of the
// environment: vars, those that its element reads or binds and those that the rules it calls read, and
// bind, those that it binds, which a walk that takes a record sets to the values the walk of the record
// left in them.
type runKeySlots struct {
	vars, bind []int
}

// The states of a slot.
const (
	skipFresh    = iota // no walk visited the position
	skipVisited         // a walk visited it without recording
	skipRecorded        // the record holds the rest of a walk from it
)

// skipRecord is the state of a position and, once recorded, what the rest of a walk from it did:
// where it ended and the values it left in the variables that the element binds (bind, in the order
// of runKeySlots.bind; none for a site not keyed by the variables), its farthest failure, the input it
// examined, the elements it collected (a run site that builds a value) and the errors it recovered.
// list reports that a walk that builds values made the record, so that it holds the elements: the
// value-free twin of a rule walks the same site without them, and a walk that builds values does not
// take a record of such a walk, but records the position again.
type skipRecord struct {
	end, far       int
	exp            []ExpID
	from, examined int
	state          uint8
	list           bool
	// errBytes is what skipBytes counts for the error entries that the record made (skipLink), none
	// for those it shares with the record of the rest of its walk: at most maxRecErrBytes.
	errBytes uint16
	// doc is, in a Document parse (docWalks), 1 plus the index of the record's Document part in the
	// parser's docParts, 0 for none. It takes the room that errBytes left beside the smaller fields,
	// so the record is no larger for it (recordFieldsFit) and other parses carry no Document state.
	// docParts holds at most one part for each record stored, which uint32 counts: addDocPart checks
	// it.
	doc uint32
	// rest bounds from below what a walk from the position that evaluates the rest instead counts, at
	// most math.MaxUint32: the most that a walk that takes the record counts (SkipHit). The iteration
	// that ends a walk, which failed or matched the empty string, may count nothing, so its record has
	// 0; any other iteration counts at least one unit, for a terminal, a call or a take that advances,
	// and the walk then goes on at the next position, where it evaluates the rest too or takes the
	// record there, so its record has 1 plus the lesser of what a take there counts at most (takeBound)
	// and the next record's rest (restAfter). A segment of a Document run counts its iterations, one for
	// each that did not match the empty string.
	rest uint32
	// iters is the number of iterations of the rest of the walk from the position, at most
	// math.MaxUint32, from which a walk that takes the record before it has the minimum of its site
	// tells whether it reaches it (SkipTaken). The failed iteration that ends a walk is none of them; a
	// last iteration that matched the empty string is one, where the walk told of it (SkipEmpty), as
	// the walks of a site with a minimum do.
	iters uint32
	// key holds the values of the variables of the key that the walk from the position started with.
	key, bind []any
	vals      recVals
	errs      *recEntry // nil for none, so that a record of no errors stays small
}

// docPart is what a Document parse (docWalks) keeps of a record beside it, in the parser's docParts:
// seq holds the iterations of the walk that made the record, and si the index of the first iteration
// of the rest of the walk from the record's position, so that a Document run that takes the record has
// each iteration of the rest, with its start, end, value and the input that its evaluation examined,
// shared with the walk (docSeq). Other parses keep none, so their records neither hold nor count it.
type docPart struct {
	seq *docSeq
	si  int
}

// maxRecErrBytes is the most that a record's errBytes counts: an error list of two entries (skipLink).
// errBytes holds it in 16 bits; the conversion fails to build if it would not fit.
const maxRecErrBytes = errListBytes + 3*recEntryBytes

const _ = uint16(maxRecErrBytes)

// recordFieldsFit holds the fields from state up to key to 16 bytes: the 8 that state, list and
// errBytes took with their padding before the record kept its Document ordinal (doc), which takes
// none of more, and the 8 of the counts of its rest (rest and iters). The array lengths are
// negative, and fail to build, unless the fields take exactly that.
var (
	_ [unsafe.Offsetof(skipRecord{}.key) - unsafe.Offsetof(skipRecord{}.state) - 16]struct{}
	_ [16 - (unsafe.Offsetof(skipRecord{}.key) - unsafe.Offsetof(skipRecord{}.state))]struct{}
)

// restAfter returns the rest (skipRecord.rest) of the record of a position whose n iterations end at
// the position of next, of which a take counts at most bound (takeBound): n plus the lesser of bound and
// next's rest, at most math.MaxUint32.
func restAfter(next skipRecord, n int, bound uint64) uint32 {
	return uint32(min(uint64(n)+min(bound, uint64(next.rest)), math.MaxUint32))
}

// itersAfter returns the iterations (skipRecord.iters) of the record of a position whose n iterations
// end at the position of next: n plus next's, at most math.MaxUint32.
func itersAfter(next skipRecord, n int) uint32 {
	return uint32(min(uint64(n)+uint64(next.iters), math.MaxUint32))
}

// docPart returns the Document part of r, a record of the skip tables: none for a record without one
// (skipRecord.doc).
func (p *Parser) docPart(r *skipRecord) docPart {
	if r.doc == 0 {
		return docPart{}
	}
	return p.docParts[r.doc-1]
}

// setDocPart gives r, which is stored over old (the zero record for none), the Document part d: in the
// place of old's in docParts if it had one, in a new place if d is a part and old had none. A record
// stored over another keeps its place, so docParts holds one part for each record that ever held one,
// until a stream drops records (compactDocParts). Only a Document parse calls it.
func (p *Parser) setDocPart(r *skipRecord, old *skipRecord, d docPart) {
	r.doc = 0
	switch {
	case old.doc != 0:
		r.doc = old.doc
		p.docParts[r.doc-1] = d
	case d.seq != nil:
		p.addDocPart(r, d)
	}
}

// minDocParts is the room that docParts first takes (addDocPart).
const minDocParts = 8

// addDocPart gives r a new place in docParts holding d.
func (p *Parser) addDocPart(r *skipRecord, d docPart) {
	if uint64(len(p.docParts)) >= math.MaxUint32 {
		panic("internal error: more Document parts than a record's ordinal counts")
	}
	if p.docParts == nil {
		// Room for a few parts at once: a reparse stores parts only for the walks it evaluates, often
		// a handful, which would otherwise take an allocation for each of the first doublings.
		p.docParts = make([]docPart, 0, minDocParts)
	}
	p.docParts = append(p.docParts, d)
	r.doc = uint32(len(p.docParts))
}

// compactDocParts renumbers the Document parts of the records that the skip tables hold after a drop,
// dropping those of the records dropped: it walks the records, as the drop does.
func (p *Parser) compactDocParts() {
	old := p.docParts
	p.docParts = nil
	for _, s := range p.skipTables {
		if s == nil {
			continue
		}
		for k, r := range s.recs {
			if r.doc != 0 {
				p.addDocPart(&r, old[r.doc-1])
				s.recs[k] = r
			}
		}
		for _, rs := range s.more {
			for i := range rs {
				if d := rs[i].doc; d != 0 {
					p.addDocPart(&rs[i], old[d-1])
				}
			}
		}
	}
}

// skipKey indexes the records: the position and the hash of the values of the variables of the key
// that the walk from the position started with, zero for a site not keyed by them (skipWalk.key).
// Records whose keys share a hash are told apart by their values (skipSlots.more).
type skipKey struct {
	pos int
	h   uint64
}

// walkKey is the key of a visit: the values of the variables of the key, and their hash.
type walkKey struct {
	vals []any
	h    uint64
}

// skipSlots holds the slots of a site: a bit for each position from base on, set when the slot is not
// fresh, and the records of the recorded slots by position. The bits take an eighth of a byte per
// position between the first and the last position walked, and a mark costs no allocation once they
// cover the position; the records take memory only for the positions recording walks visited. The
// slots of the positions before floor are dropped: a stream parses there no more.
type skipSlots struct {
	base  int
	marks []uint64
	recs  map[skipKey]skipRecord
	// more holds the records whose key shares the hash of the one in recs but not its values.
	more  map[skipKey][]skipRecord
	floor int
	// expBytes counts the expectations of the records stored, the values of their keys and bindings,
	// and the records in more, for the memory limit.
	expBytes uint64
}

// marked reports whether the slot of pos is not fresh. s may be nil, with every slot fresh.
func (s *skipSlots) marked(pos int) bool {
	if s == nil || pos < s.floor {
		return false
	}
	i := pos - s.base
	return i >= 0 && i>>6 < len(s.marks) && s.marks[i>>6]&(1<<(i&63)) != 0
}

// getSkip returns the slot of pos for walks that start with the key k; a fresh slot is the zero
// record. Comparing the values of the key is no event: the walk counts its key (countWalkKey). p may
// be nil for a site not keyed by the variables.
func (p *Parser) getSkip(s *skipSlots, pos int, k walkKey) skipRecord {
	if !s.marked(pos) {
		return skipRecord{}
	}
	sk := skipKey{pos, k.h}
	if p != nil && p.skipMut(skipScanKeys) {
		for range s.recs {
			p.skipStep()
		}
	}
	if r, ok := s.recs[sk]; ok {
		if len(k.vals) == 0 || p.memoKeyEqual(r.key, k.vals) {
			return r
		}
		for _, r := range s.more[sk] {
			if p.memoKeyEqual(r.key, k.vals) {
				return r
			}
		}
	}
	return skipRecord{state: skipVisited}
}

// putSkip sets the slot of pos to r, which is visited or recorded; a record without values leaves one
// with values in place. Room made for bits before base is as large as the bits, so walks that start
// farther and farther back copy them a logarithmic number of times. p may be nil for a site not keyed
// by the variables. A Document parse stores its records with putSkipDoc instead.
func (p *Parser) putSkip(s *skipSlots, pos int, k walkKey, r skipRecord) {
	if !p.markSkip(s, pos) {
		return
	}
	if r.state == skipRecorded {
		p.putRecord(s, pos, k, r)
	}
}

// putSkipDoc is putSkip for a Document parse, which keeps the Document part d of r beside the record
// (setDocPart). Plain parses keep no parts and never come here, so their records keep the
// ordinal 0 they are built with.
func (p *Parser) putSkipDoc(s *skipSlots, pos int, k walkKey, r skipRecord, d docPart) {
	if !p.markSkip(s, pos) {
		return
	}
	if r.state == skipRecorded {
		p.putDocRecord(s, pos, k, r, d)
	}
}

// markSkip marks the slot of pos visited, unless the parse drops records there, and reports whether it
// did. Marking compares no key and counts no unit.
func (p *Parser) markSkip(s *skipSlots, pos int) bool {
	if p.dropsRecord(pos) {
		return false
	}
	p.noteStored(pos)
	switch {
	case len(s.marks) == 0:
		s.base = pos &^ 63
	case pos < s.base:
		base := max(0, min(pos, s.base-64*len(s.marks))) &^ 63
		marks := make([]uint64, (s.base-base)>>6+len(s.marks))
		copy(marks[(s.base-base)>>6:], s.marks)
		s.marks, s.base = marks, base
	}
	i := pos - s.base
	if i>>6 >= len(s.marks) {
		s.marks = append(s.marks, make([]uint64, i>>6+1-len(s.marks))...)
	}
	s.marks[i>>6] |= 1 << (i & 63)
	return true
}

// putRecord stores the record r of pos, whose slot is marked, for walks that start with the key k.
// putDocRecord is the same for a Document parse and keeps the same records.
func (p *Parser) putRecord(s *skipSlots, pos int, k walkKey, r skipRecord) {
	if s.recs == nil {
		s.recs = make(map[skipKey]skipRecord)
	}
	sk := skipKey{pos, k.h}
	r.key = k.vals
	old, ok := s.recs[sk]
	if ok && len(k.vals) > 0 && !p.memoKeyEqual(old.key, k.vals) {
		// Another key with the same hash holds the slot: the record goes with the others.
		p.putMore(s, sk, r)
		return
	}
	if ok && old.list && !r.list {
		// A record with values serves the walks without values too, and holds what this one
		// holds besides them (they rest on the same evaluations), so it stays: a key holds a
		// record without values only until a walk with values records it, and never after.
		return
	}
	if ok {
		s.expBytes -= old.countedBytes()
	}
	s.recs[sk] = r
	s.expBytes += r.countedBytes()
}

// putDocRecord is putRecord for a Document parse: it stores the same records, and the Document part d
// of r (setDocPart).
func (p *Parser) putDocRecord(s *skipSlots, pos int, k walkKey, r skipRecord, d docPart) {
	if s.recs == nil {
		s.recs = make(map[skipKey]skipRecord)
	}
	sk := skipKey{pos, k.h}
	r.key = k.vals
	old, ok := s.recs[sk]
	if ok && len(k.vals) > 0 && !p.memoKeyEqual(old.key, k.vals) {
		p.putDocMore(s, sk, r, d)
		return
	}
	if ok && old.list && !r.list {
		return
	}
	if ok {
		s.expBytes -= old.countedBytes()
	}
	p.setDocPart(&r, &old, d)
	s.recs[sk] = r
	s.expBytes += r.countedBytes()
}

// countedBytes is what expBytes counts for r besides the record itself: its expectations and the values
// of its key and bindings.
func (r *skipRecord) countedBytes() uint64 {
	return uint64(len(r.exp))*expIDBytes + uint64(len(r.key)+len(r.bind))*anyBytes
}

// putMore stores r in the records of sk whose key shares the hash of the one in recs, keeping a
// record with values over one without, as putSkip does. putDocMore is the same for a Document parse.
func (p *Parser) putMore(s *skipSlots, sk skipKey, r skipRecord) {
	if s.more == nil {
		s.more = map[skipKey][]skipRecord{}
	}
	rs := s.more[sk]
	for i, old := range rs {
		if p.memoKeyEqual(old.key, r.key) {
			if !old.list || r.list {
				s.expBytes += r.countedBytes() - old.countedBytes()
				rs[i] = r
			}
			return
		}
	}
	if len(rs) == 0 {
		s.expBytes += uint64(unsafe.Sizeof(sk) + unsafe.Sizeof(rs))
	}
	s.more[sk] = append(rs, r)
	s.expBytes += r.countedBytes() + uint64(unsafe.Sizeof(skipRecord{}))
}

// putDocMore is putMore for a Document parse: it stores the same records, and the Document part d of r
// (setDocPart).
func (p *Parser) putDocMore(s *skipSlots, sk skipKey, r skipRecord, d docPart) {
	if s.more == nil {
		s.more = map[skipKey][]skipRecord{}
	}
	rs := s.more[sk]
	for i, old := range rs {
		if p.memoKeyEqual(old.key, r.key) {
			if !old.list || r.list {
				s.expBytes += r.countedBytes() - old.countedBytes()
				p.setDocPart(&r, &rs[i], d)
				rs[i] = r
			}
			return
		}
	}
	if len(rs) == 0 {
		s.expBytes += uint64(unsafe.Sizeof(sk) + unsafe.Sizeof(rs))
	}
	p.setDocPart(&r, &skipRecord{}, d)
	s.more[sk] = append(rs, r)
	s.expBytes += r.countedBytes() + uint64(unsafe.Sizeof(skipRecord{}))
}

// drop drops the slots of the positions before pos: the words of bits wholly before it and every
// record of a position before it, so after a drop all records held are at or after its floor. Its
// cost is that of the records held, which a stream pays once a window, when it prunes its memo.
// expBytes forgets what the removed records held.
func (s *skipSlots) drop(pos int) {
	if pos <= s.floor {
		return
	}
	s.floor = pos
	if k := min((pos-s.base)>>6, len(s.marks)); k > 0 {
		s.marks, s.base = s.marks[k:], s.base+64*k
	}
	for k, r := range s.recs {
		if k.pos < pos {
			s.expBytes -= r.countedBytes()
			delete(s.recs, k)
		}
	}
	for k, rs := range s.more {
		if k.pos < pos {
			s.expBytes -= uint64(unsafe.Sizeof(k) + unsafe.Sizeof(rs))
			for i := range rs {
				s.expBytes -= rs[i].countedBytes() + uint64(unsafe.Sizeof(skipRecord{}))
			}
			delete(s.more, k)
		}
	}
}
