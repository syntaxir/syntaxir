package print

import (
	"fmt"
	"io/fs"
	"reflect"
	"regexp"
	"strings"
	"sync"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/ir/code/exec/library"
)

// The TypeScript library of generated parsers is the directory internal/backend/codegen/typescript/lib of this module, which
// TypeScript generation reads from GenOptions.TSLib: lib.ts, the library proper, and the modules
// that the generator places after it (libModules). Generation assembles them into one module, the
// lib.ts that parsers import.

// libModules are the files of the library that follow lib.ts in the generated module, with the
// heading that introduces each.
var libModules = []struct{ file, heading string }{
	{"budget.ts", "Invocation limit controls"},
	{"trace.ts", "Tracing"},
	{"profile.ts", "Profiling"},
}

// libRef is a set of the library's reference forms: the text that a setting of the library's own code
// leaves in place of its optimized form when it is off.
type libRef uint

const (
	refBareLengths       libRef = 1 << iota // ts-guarded-lengths off
	refOwnFields                            // ts-shared-empty-fields off
	refOwnFrames                            // ts-frame-reuse off
	refBigShrinks                           // ts-pop-shrinks off
	refNoDeep                               // ts-deep-calls off
	refCopiedConversions                    // ts-owned-conversion off
	refTupleFailures                        // ts-packed-failures off
	refCountedLimit                         // ts-settled-limit off
	refAllocatedGrowths                     // ts-growth-in-place off
	refEagerFields                          // ts-lazy-fields off
	refObjectCarries                        // ts-carry-fields off
	refLibraryReads                         // direct-reads off
)

// libSwitches are the optimized texts of lib.ts that a setting turns into their reference forms: each
// text occurs once in the library, and a library assembled with the reference form carries ref in its
// place.
var libSwitches = []struct {
	bit       libRef
	flag      string
	fast, ref string
	// every makes the text one of every occurrence, of which a library may have none (a call in a method
	// that the parser does not specialize); otherwise it occurs once.
	every bool
}{
	{refLibraryReads, "direct-reads", `    const at = this.inPlace;
    if (this.pos < at.length) {
      this.psize = 1;
      return at[this.pos]!;
    }
`, "", false},
	{refLibraryReads, "direct-reads", `    const at = this.inPlace;
    if (this.pos < at.length) {
      const got = at[this.pos]!;
      return got === want || (fold && foldASCII(got) === want) ? 1 : -1;
    }
`, "", false},
	{refLibraryReads, "direct-reads", `      // A literal past the end of the input fails as one that differs: both record it at the position.
      const cps = lit.cps;
      const m = cps.length;
      if (start + m > this.n) {
        this.expect(start, desc);
        return undefined;
      }
      const at = this.cps;
      for (let i = 0; i < m; i++) {
        if (at[start + i] !== cps[i]) {
          this.expect(start, desc);
          return undefined;
        }
      }
      this.pos = start + m;
`, `      for (const r of lit.cps) {
        if (this.pos >= this.n || this.cps[this.pos] !== r) {
          this.pos = start;
          this.expect(start, desc);
          return undefined;
        }
        this.pos++;
      }
`, false},
	{refBareLengths, "ts-guarded-lengths", "if (a.length > n) a.length = n;", "a.length = n;", false},
	{refOwnFields, "ts-shared-empty-fields", "v.vals === noVals ? noVals : v.vals.slice()", "v.vals.slice()", false},
	{refOwnFrames, "ts-frame-reuse", "this.freeFrame(f);", "", true},
	{refBigShrinks, "ts-pop-shrinks", "  if (a.length - n <= 4) { while (a.length > n) a.pop(); return; }\n", "", false},
	{refCopiedConversions, "ts-owned-conversion", "    if (v !== null && v.fresh && convertOwned(r.nodeType, v)) return v;\n", "", false},
	{refCopiedConversions, "ts-owned-conversion", `// convertOwned gives v, a node that nothing else holds, the named node type typ in place, as
// convertNode would give it to a copy: the node keeps its range and content and is no longer fresh.
// It has no rule name, as a copy has none: a fresh node takes the name of its rule only when settle
// ends its freshness. It reports false, and leaves v as it is, if v is not a string, tuple or list
// node.
function convertOwned(typ: string, v: Node): boolean {
  const base = nodeShape(v);
  if (base > shapeList) {
    return false;
  }
  v.type = typ;
  v.base = base;
  v.fresh = false;
  return true;
}

`, "", false},
	{refTupleFailures, "ts-packed-failures", `// Action evaluates an action expression: it returns the value, or the failure that ends the evaluation.
export type Action = (c: Actx) => Value | ActFailure;`, `// Action evaluates an action expression: it returns the value and the failure that ends the evaluation, null if
// there is none.
export type Action = (c: Actx) => [Value, Value];`, false},
	{refCountedLimit, "ts-settled-limit", `  // The default compute limit of a parse starts at the floor and rises to that of the length of the input once the parser
  // has prepared it (BudgetControl.settle), so the input is not read to count it.
  const budget = requested === Unlimited ? 0 : requested !== 0 ? requested : g.controlled ? defaultBudgetFloor : 0;
  const settle = requested === 0 && g.controlled;
`, `  const budget = requested === Unlimited ? 0 : requested !== 0 ? requested : g.controlled ? defaultBudget(inputUnits(input, unit)) : 0;
  const settle = false;
`, false},
	{refAllocatedGrowths, "ts-growth-in-place", `    // A context state is made only for a call in a context: any other is noCtx, as nothing reads the
    // index of a call outside a context.
    this.entered = noCtx;
    const gp = this.gammaAt(this.pos, r.cycle);
`, `    const c = newCtxCall();
    this.entered = c;
    const gp = this.gammaAt(this.pos, r.cycle);
    c.gp = gp;
`, false},
	{refAllocatedGrowths, "ts-growth-in-place", `    this.entered = { gp, present: this.presentOf(gp), ctx: true, framed: false };
`, `    c.ctx = true;
    c.present = this.presentOf(gp);
`, false},
	{refAllocatedGrowths, "ts-growth-in-place", `    // The record and the state of the growth are those of the last growth at its index: a growth is
    // begun for every call of a leader that misses.
    const g = this.growAt(r, min, ms, start, gi, gp);
`, `    const g: GrowState = { rule: r.id, min, ms, start, missing: this.missingLen(), gi, gp, ctx: false, present: 0, evaluated: false, savedExamined: 0, savedFrom: 0, exp: 0, run: [], pendID: 0, pendStep: null };
    const num = growthNumber(r, min);
    this.gamma.push({ rule: r.id, min, ms, pos: start, cycle: r.cycle, bit: growthBit(num), num, seed: newCtxResult(undefined, false, start, false, noErrs, 0, noExp, this.examinedNow(), start), id: failSeed });
`, false},
	{refAllocatedGrowths, "ts-growth-in-place", `    // The seed of a growth outside a context is its own, as no table keeps it: the step overwrites it,
    // the seed it replaces being no longer a valid result.
    const seed = rec.seed;
    seed.node = v;
    seed.ok = true;
    seed.end = this.pos;
    seed.errs = errs;
    seed.examined = this.examinedNow();
    seed.from = this.fromNow();
    seed.ins = this.missingSeedOf(g.missing);
`, `    rec.seed = newCtxResult(v, true, this.pos, false, errs, 0, noExp, this.examinedNow(), this.fromNow(), this.missingSeedOf(g.missing));
`, false},
	{refEagerFields, "ts-lazy-fields", `function keepFieldRecords(_n: Node): void {}
`, `function keepFieldRecords(n: Node): void {
  n.cache = fieldRecords(n);
}
`, false},
	{refEagerFields, "ts-lazy-fields", `const fieldArrays = 1;
const fieldRecordBytes = 0;
`, `const fieldArrays = 2;
const fieldRecordBytes = objectBytes(2);
`, false},
	{refTupleFailures, "ts-packed-failures", `      const v = action(this);
      if (v instanceof ActFailure) {
        return this.failed(where, v.message);
      }
`, `      const [v, f] = action(this);
      if (f !== null) {
        return this.failed(where, f as string);
      }
`, false},
	{refObjectCarries, "ts-carry-fields", `  // The carry of the running activation of an Operators Rule (Expressions That Repeat Cost in the parsing
  // specification) is held in these fields, carryPos -1 for none: the settled outcome carryA, with its cut
  // failure carryCutFailed, of the last iteration of the loop that evaluated the skip and the operator
  // parts, kept at carryPos, at carryDepth, after the insertion carryNewest and in the environment
  // carryEnv; and the failure of the right operand of carryFailOp parsed with the minimum carryFailMin
  // (carryFailOp null for none). With no carry, carryA, carryEnv and carryFailOp are null. Printed code
  // saves a carry, and gives it back, as locals of these parts, so that keeping one allocates nothing.
  carryA: OperatorsRuleAttempt | null = null;
  carryPos = -1;
  carryDepth = 0;
  carryNewest = 0;
  carryEnv: Env | null = null;
  carryCutFailed = false;
  carryFailOp: OperatorsRuleOp | null = null;
  carryFailMin = 0;

  // takeCarry reports whether the iteration of the loop that begins at the position, at the current
  // depth, after the insertion newest and in the current environment takes the carry, and restores its
  // cut failure if so (opr.take). In a whole parse the restored flag is the one the parser holds already: it is
  // read only when the carried match is none, a carry with no match is taken only by the round of an enclosing
  // level that follows the keeping round with no operator part evaluated in between (the keeping round's level
  // ends without parsing), and a carry whose round failed after a cut is never taken, since that failure leaves
  // every level up to where the carry is restored, cleared or dropped (Operator Carries proof, Theorem). The
  // restore is part of opr.take, which the conformance cases check operation by operation.
  takeCarry(newest: number): boolean {
    if (!this.canTakeCarry(newest)) {
      return false;
    }
    this.cutFailed = this.carryCutFailed;
    return true;
  }

  // canTakeCarry reports whether the iteration of the loop that begins at the position, at the current
  // depth, after the insertion newest and in the current environment takes the carry (opr.canTake). No
  // position is -1, so a parser with no carry takes none.
  canTakeCarry(newest: number): boolean {
    return this.carryPos === this.pos && this.depth <= this.carryDepth && this.carryNewest === newest && this.carryEnv === this.env;
  }

  // keepCarry makes the outcome a of the iteration that began at pos in the environment env, after the
  // insertion newest, the carry, with no recorded failure (opr.keep). A recorded failure left in place would
  // differ only at its own position: without a backtrack before that position or the end of the activation, no
  // level parses past a right operand whose failure it recorded, so a round that keeps another carry runs at that
  // position, where Lemma 4 of the Operator Carries proof makes the same failure hold again. The reset is part of
  // opr.keep, which the conformance cases check operation by operation.
  keepCarry(pos: number, env: Env | null, a: OperatorsRuleAttempt | null, newest: number): void {
    this.carryA = a;
    this.carryPos = pos;
    this.carryDepth = this.depth;
    this.carryNewest = newest;
    this.carryEnv = env;
    this.carryCutFailed = this.cutFailed;
    this.carryFailOp = null;
    this.carryFailMin = 0;
  }

  // recordFailure records in the carry the failure of the right operand of op parsed with the minimum
  // min (opr.recordFailure). A saved carry is held in locals of its own, so the fields are changed.
  recordFailure(op: OperatorsRuleOp, min: number): void {
    this.carryFailOp = op;
    this.carryFailMin = min;
  }

  // dropCarry leaves the parser with no carry (opr.clearCarry).
  dropCarry(): void {
    this.carryA = null;
    this.carryPos = -1;
    this.carryEnv = null;
    this.carryFailOp = null;
  }

  // backtrackCarry clears the carry when it was kept at a position after pos (opr.backtrack).
  backtrackCarry(pos: number): void {
    if (this.carryPos > pos) {
      this.dropCarry();
    }
  }

`, `  // carry is the carry of the running activation of an Operators Rule (OperatorsRuleCarry), null for
  // none.
  carry: OperatorsRuleCarry | null = null;

  // takeCarry reports whether the iteration of the loop that begins at the position, at the current
  // depth, after the insertion newest and in the current environment takes the carry, and restores its
  // cut failure if so (opr.take). In a whole parse the restored flag is the one the parser holds already: it is
  // read only when the carried match is none, a carry with no match is taken only by the round of an enclosing
  // level that follows the keeping round with no operator part evaluated in between (the keeping round's level
  // ends without parsing), and a carry whose round failed after a cut is never taken, since that failure leaves
  // every level up to where the carry is restored, cleared or dropped (Operator Carries proof, Theorem). The
  // restore is part of opr.take, which the conformance cases check operation by operation.
  takeCarry(newest: number): boolean {
    if (!this.canTakeCarry(newest)) {
      return false;
    }
    this.cutFailed = this.carry!.cutFailed;
    return true;
  }

  // canTakeCarry reports whether the iteration of the loop that begins at the position, at the current
  // depth, after the insertion newest and in the current environment takes the carry (opr.canTake).
  canTakeCarry(newest: number): boolean {
    const c = this.carry;
    return c !== null && c.pos === this.pos && this.depth <= c.depth && c.newest === newest && c.env === this.env;
  }

  // keepCarry makes the outcome a of the iteration that began at pos in the environment env, after the
  // insertion newest, the carry, with no recorded failure (opr.keep). A recorded failure left in place would
  // differ only at its own position: without a backtrack before that position or the end of the activation, no
  // level parses past a right operand whose failure it recorded, so a round that keeps another carry runs at that
  // position, where Lemma 4 of the Operator Carries proof makes the same failure hold again. The reset is part of
  // opr.keep, which the conformance cases check operation by operation.
  keepCarry(pos: number, env: Env | null, a: OperatorsRuleAttempt | null, newest: number): void {
    this.carry = { a, pos, depth: this.depth, newest, env, cutFailed: this.cutFailed, failOp: null, failMin: 0 };
  }

  // recordFailure records in the carry the failure of the right operand of op parsed with the minimum
  // min (opr.recordFailure). A carry may be saved and restored, so it is replaced, not changed.
  recordFailure(op: OperatorsRuleOp, min: number): void {
    this.carry = { ...this.carry!, failOp: op, failMin: min };
  }

  // backtrackCarry clears the carry when it was kept at a position after pos (opr.backtrack).
  backtrackCarry(pos: number): void {
    if (this.carry !== null && this.carry.pos > pos) {
      this.carry = null;
    }
  }

`, false},
	{refObjectCarries, "ts-carry-fields", "export interface OperatorsRuleAttempt {", `// OperatorsRuleCarry is the carry of an activation of an Operators Rule (Expressions That Repeat Cost in
// the parsing specification): the settled outcome a, with its cut failure, of the last iteration of the
// loop that evaluated the skip and the operator parts, kept at pos, at depth, after the insertion newest
// and in the environment env; and the failure of the right operand of failOp parsed with the minimum
// failMin (failOp null for none).
export interface OperatorsRuleCarry {
  readonly a: OperatorsRuleAttempt | null;
  readonly pos: number;
  readonly depth: number;
  readonly newest: number;
  readonly env: Env | null;
  readonly cutFailed: boolean;
  readonly failOp: OperatorsRuleOp | null;
  readonly failMin: number;
}

export interface OperatorsRuleAttempt {`, false},
	{refOwnFrames, "ts-frame-reuse", `    const closed = this.closedFrames[n];
    if (closed !== undefined && closed.length > 0) {
      this.allocValue(arrayBytes(n));
      return closed.pop()!;
    }
`, "", false},
}

// tsExportDecl matches an exported declaration of the library.
var tsExportDecl = regexp.MustCompile(`(?m)^export (?:abstract )?(function|class|const|let|interface|type) ([\p{L}\p{N}_$]+)`)

// tsLib is an assembled library: the text of the generated lib.ts and its exported names, mapped to
// whether they are only types.
type tsLib struct {
	text    string
	exports map[string]bool

	parseOnce sync.Once
	parse     *libParse
}

// libParsed returns the parse of the text of the library, made once. The bundles that shake a
// library all read the same text, and the parse is read-only, so they share it.
func (l *tsLib) libParsed() *libParse {
	l.parseOnce.Do(func() { l.parse = parseLib(l.text) })
	return l.parse
}

// libKey identifies an assembled library: its source, the features of the parsers it serves and the
// printed methods of its specialized compositions.
type libKey struct {
	fsys     fs.FS
	features common.FeatureSet
	methods  string
	// refs are the reference forms of the library's own code (libSwitches).
	refs libRef
}

// libCache memoizes the assembled library of each key, as print keys its library cache: only a source
// whose dynamic type is a string or a pointer is a valid map key.
var libCache struct {
	mu  sync.Mutex
	lib map[libKey]*tsLib
}

// loadLib assembles the library of fsys for parsers with the features fs from lib, the compositions
// specialized for them (LibraryRequests), once per key (libKey).
func loadLib(fsys fs.FS, features common.FeatureSet, lib *library.Library, refs libRef) (*tsLib, error) {
	if fsys == nil {
		return nil, fmt.Errorf("TypeScript generation needs the library source: set GenOptions.TSLib")
	}
	ms, err := tsMethodsFor(lib, refs)
	if err != nil {
		return nil, err
	}
	var key strings.Builder
	for _, m := range ms {
		key.WriteString(m.Name + "\x00" + m.Text + "\x00")
	}
	k := reflect.TypeOf(fsys).Kind()
	cacheable := k == reflect.String || k == reflect.Pointer
	lk := libKey{fsys, features, key.String(), refs}
	libCache.mu.Lock()
	defer libCache.mu.Unlock()
	if cacheable {
		if lib, ok := libCache.lib[lk]; ok {
			return lib, nil
		}
	}
	out, err := assembleLib(fsys, features, ms, refs)
	if err != nil {
		return nil, err
	}
	if cacheable {
		if libCache.lib == nil {
			libCache.lib = map[libKey]*tsLib{}
		}
		libCache.lib[lk] = out
	}
	return out, nil
}

// assembleLib returns the generated lib.ts of the library in fsys for parsers with the features fs:
// lib.ts after its marker, with the printed methods ms substituted, followed by libModules, narrowed
// to fs (narrowLib) unless fs has every feature, and the exported names of the result.
func assembleLib(fsys fs.FS, features common.FeatureSet, ms []tsMethod, refs libRef) (*tsLib, error) {
	read := func(name string) (string, error) {
		data, err := fs.ReadFile(fsys, name)
		return string(data), err
	}
	src, err := read(tsLibFileName)
	if err != nil {
		return nil, err
	}
	src = substituteMethods(src, ms)
	for _, sw := range libSwitches {
		if refs&sw.bit == 0 {
			continue
		}
		if n := strings.Count(src, sw.fast); n != 1 && !(sw.every && n > 1) && !(sw.every && n == 0) {
			return nil, fmt.Errorf("the TypeScript library's %s text %q does not occur once", sw.flag, sw.fast)
		}
		src = strings.Replace(src, sw.fast, sw.ref, -1)
	}
	i := strings.Index(src, tsLibMarker)
	if i < 0 {
		return nil, fmt.Errorf("the TypeScript library's %s has no marker %q", tsLibFileName, strings.TrimSpace(tsLibMarker))
	}
	var b strings.Builder
	b.WriteString(TsGeneratedHeader())
	b.WriteString("// The library of the TypeScript parsers generated by sxir: nodes, errors, the parsing machine and\n")
	b.WriteString("// the controls of an invocation. It does not depend on a grammar; every parser imports it.\n\n")
	b.WriteString("/* eslint-disable */\n\n")
	b.WriteString(src[i+len(tsLibMarker):])
	for _, m := range libModules {
		text, err := read(m.file)
		if err != nil {
			return nil, err
		}
		b.WriteString("\n// --- " + m.heading + " ---\n")
		b.WriteString(text)
	}
	text := b.String()
	if features != common.FeatureSet(common.AllFeatures) {
		if text, err = narrowLib(text, features); err != nil {
			return nil, err
		}
	}
	lib := &tsLib{text: text, exports: map[string]bool{}}
	for _, m := range tsExportDecl.FindAllStringSubmatch(lib.text, -1) {
		// An interface merged with a class of the same name is a value.
		isType := m[1] == "interface" || m[1] == "type"
		if prev, ok := lib.exports[m[2]]; ok {
			isType = isType && prev
		}
		lib.exports[m[2]] = isType
	}
	return lib, nil
}

// LibSettings are the settings of the printer that act on the text of the library: the library alone
// (LibOnly) and the library embedded in a parser are printed with them.
type LibSettings struct {
	// GuardedLengths prints and assembles truncate with a guard (ts-guarded-lengths); off, with the bare store.
	GuardedLengths bool
	// SharedEmptyFields lets a retyped node share the empty field list (ts-shared-empty-fields).
	SharedEmptyFields bool
	// FrameReuse lets a rule's invocation close its capture frame for a later frame (ts-frame-reuse).
	FrameReuse bool
	// PopShrinks lets truncate pop a shrink of at most four entries (ts-pop-shrinks).
	PopShrinks bool
	// DeepCalls prints the resumable forms of the rules that reach a recursive rule and the switch to them past a nesting
	// (ts-deep-calls); off, the parser recurses on the host stack alone.
	DeepCalls bool
	// OwnedConversion converts a fresh node of a rule's value to its named node type in place (ts-owned-conversion).
	OwnedConversion bool
	// PackedFailures returns the value of an action expression and its failure as one value (ts-packed-failures).
	PackedFailures bool
	// SettledLimit sets the default compute limit from the length of the prepared input (ts-settled-limit).
	SettledLimit bool
	// GrowthInPlace reuses the records and states of left-recursion growths (ts-growth-in-place).
	GrowthInPlace bool
	// LazyFields makes the records of the fields of a node on the first read of fields (ts-lazy-fields).
	LazyFields bool
	// CarryFields holds the carry of an Operators Rule in fields of the parser and the printed code's locals
	// (ts-carry-fields).
	CarryFields bool
	// LibraryReads leaves the terminals of the library without their reads in place (common.DirectReads off).
	LibraryReads bool
}

// refs returns the reference forms that the library gets under the settings.
func (st LibSettings) refs() libRef {
	var r libRef
	if !st.GuardedLengths {
		r |= refBareLengths
	}
	if !st.SharedEmptyFields {
		r |= refOwnFields
	}
	if !st.FrameReuse {
		r |= refOwnFrames
	}
	if !st.PopShrinks {
		r |= refBigShrinks
	}
	if !st.DeepCalls {
		r |= refNoDeep
	}
	if !st.OwnedConversion {
		r |= refCopiedConversions
	}
	if !st.PackedFailures {
		r |= refTupleFailures
	}
	if !st.SettledLimit {
		r |= refCountedLimit
	}
	if !st.GrowthInPlace {
		r |= refAllocatedGrowths
	}
	if !st.LazyFields {
		r |= refEagerFields
	}
	if !st.CarryFields {
		r |= refObjectCarries
	}
	if st.LibraryReads {
		r |= refLibraryReads
	}
	return r
}

// LibText returns the text of the generated lib.ts of the library in fsys, with the compositions of
// lib specialized for every feature (LibraryRequests of common.AllFeatures), with the settings st: a
// setting that is off gets the reference form of its text (libSwitches).
func LibText(fsys fs.FS, lib *library.Library, st LibSettings) (string, error) {
	out, err := loadLib(fsys, common.FeatureSet(common.AllFeatures), lib, st.refs())
	if err != nil {
		return "", err
	}
	return out.text, nil
}

// LibFiles returns the file of the library alone, as LibOnly generates it, with the compositions of
// lib specialized for every feature (LibraryRequests of common.AllFeatures), with the settings st (LibText).
func LibFiles(fsys fs.FS, lib *library.Library, st LibSettings) ([]common.GeneratedFile, error) {
	text, err := LibText(fsys, lib, st)
	if err != nil {
		return nil, err
	}
	return []common.GeneratedFile{{Path: tsLibFileName, Content: []byte(text)}}, nil
}
