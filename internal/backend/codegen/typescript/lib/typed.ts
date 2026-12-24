// The typed library: the values that the typed tables of a parser build while they parse, and their
// published forms, the objects that parseValue returns.
//
// A typed table builds the values of the value model directly. A string node is a match cell (TMatch),
// a tuple or list node, a tuple value or a list value a sequence (TSeq), an error value of recovery a
// TError and the value of an inserted literal a TMissing; a struct is its published object itself,
// {type, start, end, ...fields} with the published forms of its field values, which the constructor of
// its type makes (tmk_T in the parser). An int, a string or a bool is the JavaScript value itself, never
// boxed. Publication (TParser.tpub) gives a value of the library the form that the conversion of a Node
// result by the same recipe gives (astConvert in the parser): the same keys in the same order, and one
// object for a value however often it is published by a recipe. A struct field read back in an action
// becomes a value of the library again (TParser.tback).
//
// TParser runs the typed tables. It is a Parser: the call protocol, the memo, the growth of left
// recursion, the units and the limits are the Parser's, and the methods that make or read values are
// its own. The compositions of the library that make or read values are printed for it a second time,
// with the typed forms of the value operations, after the marker below.

/** A value of a typed table: a value of the typed library, a struct, an int, a string, a bool or null. */
export type TV = any;
/** The result of a function of a typed table: its value, or undefined where it fails. */
export type TR = any;

// TBase holds what the values of the typed library share: the range, whether the rule that made the
// value may still change it (fresh), and the published forms of the value (pub for the recipe pubId,
// pubs for any other).
export class TBase {
  start: number;
  end: number;
  fresh: boolean;
  pub: unknown = null;
  pubId = -1;
  pubs: Map<number, unknown> | null = null;
  constructor(start: number, end: number, fresh: boolean) {
    this.start = start;
    this.end = end;
    this.fresh = fresh;
  }
}

/** TMatch is a string node: its text, and the named node type nt if it has one, or "". */
export class TMatch extends TBase {
  text: string;
  nt: string;
  constructor(text: string, start: number, end: number, fresh: boolean, nt: string) {
    super(start, end, fresh);
    this.text = text;
    this.nt = nt;
  }
}

/** TField is a field of a tuple node: a capture. */
export interface TField {
  readonly name: string;
  value: TV;
}

/**
 * TSeq is a tuple node, a list node, a tuple value or a list value (typ "tuple", "list", typeTupleValue,
 * typeListValue) of the elements kids. A tuple node holds its captures in fields; a tuple or list node
 * of a named node type has its name in nt, and typ stays "tuple" or "list".
 */
export class TSeq extends TBase {
  typ: string;
  kids: TV[];
  fields: TField[] | null = null;
  nt = "";
  constructor(typ: string, start: number, end: number, kids: TV[], fresh: boolean) {
    super(start, end, fresh);
    this.typ = typ;
    this.kids = kids;
  }
}

/** TError is an error value of recovery: the input it skipped and the message of its error. */
export class TError extends TBase {
  message: string;
  constructor(start: number, end: number, message: string) {
    super(start, end, true);
    this.message = message;
  }
}

/** TMissing is the value of a literal that #missing inserted, at an empty range. */
export class TMissing extends TBase {
  expected: string;
  message: string;
  constructor(start: number, expected: string, message: string) {
    super(start, start, true);
    this.expected = expected;
    this.message = message;
  }
}

// tnoKids are the elements of a value that has none.
const tnoKids: readonly TV[] = Object.freeze([]);

// tisVal reports whether x is a value of the typed library or a struct (node.of): not a scalar and not
// null.
export function tisVal(x: TV): boolean {
  return typeof x === "object" && x !== null;
}

// tisStruct reports whether the value x is a struct (node.isStruct).
export function tisStruct(x: TV): boolean {
  return !(x instanceof TBase);
}

// tname returns the name of the type of the value x as the value model names it: the named node type
// of a node of one, and otherwise "string", the kind of a sequence, "error", "missing" or the name of a
// struct.
export function tname(x: TV): string {
  if (x instanceof TMatch) return x.nt !== "" ? x.nt : "string";
  if (x instanceof TSeq) return x.nt !== "" ? x.nt : x.typ;
  if (x instanceof TError) return "error";
  if (x instanceof TMissing) return "missing";
  return x.type as string;
}

// tshape is nodeShape for the values of the typed library and structs.
export function tshape(x: TV): number {
  if (x instanceof TMatch) return shapeString;
  if (x instanceof TSeq) {
    switch (x.typ) {
      case "list":
        return shapeList;
      case typeTupleValue:
        return shapeTupleValue;
      case typeListValue:
        return shapeListValue;
    }
    return shapeTuple;
  }
  if (x instanceof TError || x instanceof TMissing) return shapeError;
  return shapeStruct;
}

// tisNode is node.isNode: a string, tuple or list node or an error value, not a struct and not a
// tuple or list value.
export function tisNode(x: TV): boolean {
  if (x instanceof TSeq) return x.typ === "tuple" || x.typ === "list";
  return x instanceof TBase;
}

// tnodeHasText is node.hasText: whether the value holds a text (a terminal): a string node, an error
// value (its message) or a missing value (the empty text of its range).
export function tnodeHasText(x: TV): boolean {
  return x instanceof TMatch || x instanceof TError || x instanceof TMissing;
}

// ttext returns the text that the value x holds (tnodeHasText), "" if it holds none.
export function ttext(x: TV): string {
  if (x instanceof TMatch) return x.text;
  if (x instanceof TError) return x.message;
  return "";
}

// tnodeHasBase is node.hasBase: whether x is a string, tuple or list node, of a named node type or not.
export function tnodeHasBase(x: TV): boolean {
  if (x instanceof TSeq) return x.typ === "tuple" || x.typ === "list";
  return x instanceof TMatch;
}

// tkids returns the elements of the value x: those of a sequence, and none of any other value.
export function tkids(x: TV): readonly TV[] {
  return x instanceof TSeq ? x.kids : tnoKids;
}

// tvalItems is seq.items: the elements of x, none for null; ok is false for a scalar.
export function tvalItems(x: TV): [readonly TV[], boolean] {
  if (x === null) return [tnoKids, true];
  if (typeof x === "object") return [tkids(x), true];
  return [tnoKids, false];
}

// tsetSpan is node.setSpan: x takes the range [start, end), and so do its published forms that have a
// range.
export function tsetSpan(x: TV, start: number, end: number): void {
  x.start = start;
  x.end = end;
  if (x instanceof TBase) {
    tsetPubSpan(x.pub, start, end);
    if (x.pubs !== null) {
      for (const p of x.pubs.values()) tsetPubSpan(p, start, end);
    }
  }
}

function tsetPubSpan(p: unknown, start: number, end: number): void {
  if (typeof p === "object" && p !== null && !Array.isArray(p)) {
    const o = p as { start: number; end: number };
    o.start = start;
    o.end = end;
  }
}

// tfreshNode returns v if it is a fresh string, tuple or list node, and otherwise null: taken from the
// value of a rule's body before the rule finishes it, it is the node the body made and nothing else
// holds yet (TParser.tconvertResultOwned).
export function tfreshNode(v: TV): TV {
  if (v instanceof TMatch) return v.fresh ? v : null;
  if (v instanceof TSeq) return v.fresh && (v.typ === "tuple" || v.typ === "list") ? v : null;
  return null;
}

// tunfresh makes the value v final: the rule that made it no longer changes it.
export function tunfresh(v: TV): void {
  if (v instanceof TBase) v.fresh = false;
}

// ttypeName is typeName for the values of a typed table.
export function ttypeName(v: TV): string {
  if (v === null || v === undefined) return "nil";
  if (v instanceof TMatch && v.nt !== "") return v.nt;
  if (v instanceof TSeq && v.nt !== "") return v.nt;
  if (typeof v === "object") return valueTypeName(tshape(v), tname(v), tkids(v).length);
  return typeName(v);
}

// TRecipe is the recipe of a published form (ValueRecipe in the parser).
export interface TRecipe {
  readonly kind: string;
  readonly name?: string;
  readonly fields?: readonly { readonly name: string; readonly repr: number }[];
  readonly elem?: number;
  readonly elems?: readonly number[];
  readonly mode?: string;
  readonly type?: string;
  readonly members?: ReadonlyMap<string, number>;
  readonly fallback?: number;
  readonly missing?: number;
}

// TPending is a published form whose elements, value or fields publication has still to fill in.
interface TPending {
  readonly v: TV;
  readonly repr: number;
  readonly out: unknown;
}

/** TActx is the context of an action of a typed table. */
export class TActx extends Actx {
  declare p: TParser;

  // result evaluates the action of a framed rule or of an Operators Rule line and finishes its value.
  override result(action: Action, where: string): TV {
    try {
      const [v, f] = action(this);
      if (f !== null) {
        return this.failed(where, f as string);
      }
      return this.finish(v);
    } finally {
      truncate(this.p.created, this.cbase);
    }
  }

  // finish finishes the value v of an action: a struct the action made takes the range of the rule,
  // and the value is final.
  finish(v: TV): TV {
    const created = this.p.created;
    if (typeof v === "object" && v !== null) {
      for (let i = this.cbase; i < created.length; i++) {
        if (created[i] === v) {
          tsetSpan(v, this.start, this.end);
          break;
        }
      }
    }
    truncate(created, this.cbase);
    tunfresh(v);
    return v;
  }

  // raise ends the parse with the failure f of the action that a flat function evaluates in place.
  raise(f: TV): never {
    return this.failed(this.p.where, f as string);
  }

  override cap(slot: number): TV {
    return this.f[slot] ?? null;
  }

  // The range that an element adds to a list or a tuple (seq.span): its own, the build range for a
  // scalar, and none (0) for null.
  override itemStart(it: TV): number {
    return it == null ? 0 : typeof it === "object" ? it.start : this.spanStart();
  }

  override itemEnd(it: TV): number {
    return it == null ? 0 : typeof it === "object" ? it.end : this.spanEnd();
  }

  // actionStruct returns the zero struct of the type typ (the zero value of a struct field).
  override actionStruct(typ: string): TV {
    return this.p.tzeroStruct(typ);
  }
}

/** TParser is the parser of the typed tables. */
export class TParser extends Parser {
  // recipes and nodeRecipes are the parser's recipes of published forms and the recipe of each type
  // name (valueRecipes and astNodeRecipes in the parser).
  recipes: readonly TRecipe[] = [];
  nodeRecipes: ReadonlyMap<string, number> = new Map();
  // where names the rule whose action a flat function evaluates, in the message of its failure.
  where = "";
  // tpending is the work of publication (tpub).
  tpending: TPending[] = [];
  // tsteps counts the steps of publication, which polls the control every 256.
  tsteps = 0;

  constructor(g: Grammar, input: string | Uint8Array, unit: Unit, stride: number, maxDepth: number, control: BudgetControl | null = null) {
    super(g, input, unit, stride, maxDepth, control);
    this.ac = new TActx(this);
  }

  // --- Values ---

  newMatch(start: number, end: number, text: string): TMatch {
    this.allocValue(nodeBytes);
    return new TMatch(text, start, end, true, "");
  }

  newTNode(typ: string, start: number, end: number, kids: TV[]): TSeq {
    this.allocValue(nodeBytes);
    return new TSeq(typ, start, end, kids, true);
  }

  newTError(start: number, end: number, message: string): TError {
    this.allocValue(nodeBytes);
    return new TError(start, end, message);
  }

  newTMissing(start: number, expected: string, message: string): TMissing {
    this.allocValue(nodeBytes);
    return new TMissing(start, expected, message);
  }

  override textValue(r: Rule, start: number): TV {
    return this.finish(r, emptyFrame, this.newMatch(start, this.pos, this.text(start, this.pos)), start);
  }

  // useTCtx sets up the context of the action that a flat function evaluates in place, over the range
  // of the rule from start to the position. The function holds the captures in its locals, so the
  // context has no frame.
  useTCtx(start: number): TActx {
    return this.useCtx(emptyFrame, start, this.pos, null, null, null) as TActx;
  }

  dropCreated(base: number): void {
    truncate(this.created, base);
  }

  // tnodeValue is node.value: the text of a string node, and the tuple or list value of the elements of a
  // tuple or list node.
  tnodeValue(n: TV): TV {
    if (tnodeHasText(n)) return ttext(n);
    this.allocValue(nodeBytes);
    const typ = n instanceof TSeq && n.typ === "list" ? typeListValue : typeTupleValue;
    return new TSeq(typ, n.start, n.end, n.kids, false);
  }

  // tvalSeq is val.seq: the tuple value, if tuple, or the list value of the elements kids.
  tvalSeq(tuple: boolean, kids: readonly TV[]): TSeq {
    this.allocValue(nodeBytes);
    return new TSeq(tuple ? typeTupleValue : typeListValue, 0, 0, kids as TV[], false);
  }

  // tretype is node.convert: the string, tuple or list node n as a node of the named node type t, a
  // copy of n with the same range and content, or n itself if it has the type.
  tretype(n: TV, t: string): TV {
    if (n instanceof TMatch) {
      if (n.nt === t) return n;
      this.allocValue(nodeBytes);
      return new TMatch(n.text, n.start, n.end, false, t);
    }
    const x = n as TSeq;
    if (x.nt === t) return x;
    this.allocValue(nodeBytes);
    // The rule that made a fresh x may still change it; the copy keeps what it holds now.
    const c = new TSeq(x.typ, x.start, x.end, x.fresh ? x.kids.slice() : x.kids, false);
    c.nt = t;
    c.fields = x.fields === null ? null : x.fields.map(f => ({ name: f.name, value: f.value }));
    return c;
  }

  // tconvert returns v as a node of the named node type t, or undefined if v is not a string, tuple or
  // list node.
  tconvert(t: string, v: TV): TV {
    return v instanceof TBase && tnodeHasBase(v) ? this.tretype(v, t) : undefined;
  }

  // tconvertResult converts v, the value of the rule named where (Rule.where or its name), to the
  // rule's named node type t.
  tconvertResult(where: string, t: string, v: TV): TV {
    const n = this.tconvert(t, v);
    if (n === undefined) {
      throw new Fatal(new Error(`cannot convert ${ttypeName(v)} to ${t} in result of rule ${where}`));
    }
    return n;
  }

  // tconvertResultOwned is tconvertResult for the value v of a rule whose body made the fresh node body
  // (tfreshNode): if v is that node, nothing else holds it, so it takes the type in place.
  tconvertResultOwned(where: string, t: string, v: TV, body: TV): TV {
    if (body !== null && v === body) {
      (v as TMatch | TSeq).nt = t;
      return v;
    }
    return this.tconvertResult(where, t, v);
  }

  // --- Rules ---

  // finish makes the rule's value from the value of its body. The row of a flat function has neither
  // an action, captures nor a node type: its body made the rule's value, which finish passes on.
  override finish(r: Rule, f: Frame, v: TV, start: number): TV {
    let body: TV = null;
    if (r.nodeType !== "" && r.action === null) {
      body = tfreshNode(v);
    }
    v = this.finishValue(r, f, v, start);
    if (r.nodeType !== "") {
      v = this.tconvertResultOwned(r.where || r.name, r.nodeType, v, body);
    }
    return v;
  }

  override finishValue(r: Rule, f: Frame, v: TV, start: number): TV {
    if (r.novalue) {
      return null;
    }
    if (r.action !== null) {
      const c = this.useCtx(f, start, this.pos, null, null, null);
      if (r.operatorsRule !== null) {
        c.value = v; // the folded value, $value of the whole-rule action
      }
      return c.result(r.action, r.where || r.name);
    }
    if (r.splice) {
      tunfresh(v);
      return v;
    }
    v = this.scopeValue(r.value, v, start);
    if (r.scope.length > 0) {
      v = this.attachCaptures(v, r.scope, f, start, this.pos);
    }
    tunfresh(v);
    return v;
  }

  // attachCaptures attaches the captures vals that are not null (named names) as fields of the value v,
  // first wrapping it in a tuple node unless it is a fresh sequence that is not itself captured.
  override attachCaptures(v: TV, names: string[], vals: readonly TV[], start: number, end: number): TV {
    let found = false;
    let wrap = !(v instanceof TBase) || !v.fresh;
    for (const c of vals) {
      if (c !== null) {
        found = true;
        if (c === v) {
          wrap = true;
        }
      }
    }
    if (!found) {
      return v;
    }
    let t: TSeq;
    if (wrap || !(v instanceof TSeq)) {
      this.allocValue(nodeBytes + arrayBytes(1));
      t = new TSeq("tuple", start, end, [v], true);
    } else {
      t = v;
    }
    if (t.fields === null) {
      t.fields = [];
    }
    for (let i = 0; i < names.length; i++) {
      const c = vals[i];
      if (c !== null && c !== undefined) {
        tsetField(t, names[i]!, c);
      }
    }
    return t;
  }

  // --- Shapes of values ---

  override shapeTuple(s: Shaper, v: TV, start: number): TV {
    if ((s & shaperElems) !== 0) {
      if ((s & shaperShared) !== 0 && v instanceof TSeq) {
        this.allocValue(nodeBytes);
        return new TSeq("tuple", v.start, v.end, v.kids, true);
      }
      return v;
    }
    this.allocValue(nodeBytes + arrayBytes(s >> 5 === 1 ? 1 : 0));
    return new TSeq("tuple", start, this.pos, s >> 5 === 1 ? [v] : [], true);
  }

  override shapeSingle(s: Shaper, v: TV, start: number): TV {
    switch ((s >> 2) & 3) {
      case singlePass:
        return tone(s, v);
      case singleTuple:
        return this.shapeTuple(s, v, start);
    }
    return null;
  }

  override shapeCapture(s: Shaper, v: TV, start: number): TV {
    if (((s >> 2) & 3) === singleNone) {
      this.allocValue(nodeBytes + arrayBytes(0));
      return new TSeq("tuple", start, this.pos, [], true);
    }
    return this.shapeSingle(s, v, start);
  }

  override scopeValue(s: Shaper, v: TV, start: number): TV {
    if ((s & shaperTuple) !== 0) {
      return this.shapeTuple(s, v, start);
    }
    return tone(s, v);
  }

  // --- Operators Rule expressions ---

  override lineValue(r: Rule, l: OperatorsRuleLine, f: Frame, v: TV, start: number): TV {
    if (l.action !== null) {
      const c = this.useCtx(f, start, this.pos, null, null, null);
      return c.result(l.action, r.where || r.name);
    }
    v = this.scopeValue(l.value, v, start);
    if (l.scope.length > 0) {
      v = this.attachCaptures(v, l.scope, f, start, this.pos);
    }
    tunfresh(v);
    return v;
  }

  // operatorsRuleBuildTyped applies the operator of a to lhs, which starts at lstart if it is not a
  // value with a range, and rhs; besides the value it returns where the value starts.
  operatorsRuleBuildTyped(r: Rule, a: OperatorsRuleAttempt, lhs: TV, lstart: number, rhs: TV): [TV, number] {
    if (r.novalue) {
      return [null, a.start];
    }
    let start = a.start;
    let end = this.pos;
    if (typeof lhs === "object" && lhs !== null) {
      start = lhs.start;
    } else if (lhs !== null) {
      start = lstart;
    }
    if (a.op.kind === "postfix") {
      end = a.end;
    }
    const l = a.op.line;
    // The operator's value is its one element, or the node of its tuple, which has the line's
    // captures. A span-valued line's operator is the string node of its range.
    let opv: TV = null;
    if (l.span) {
      // Where the action does not read the operator's value, nothing reads the node, and it is not
      // built.
      if (!l.opUnused) {
        opv = this.newMatch(a.start, a.end, this.text(a.start, a.end));
      }
    } else if (((l.value >> 2) & 3) === singleNone) {
      this.allocValue(nodeBytes + arrayBytes(0));
      opv = new TSeq("tuple", a.start, a.end, [], true);
    } else {
      opv = this.shapeSingle(l.value, a.v, a.start);
    }
    if (((l.value >> 2) & 3) === singleTuple && l.scope.length > 0) {
      opv = this.attachCaptures(opv, l.scope, a.frame, a.start, a.end);
    }
    tunfresh(opv);
    if (l.action !== null) {
      const c = this.useCtx(a.frame, start, end, lhs, rhs, opv);
      let v = c.result(l.action, r.where || r.name);
      if (r.opNodeType !== "") {
        v = this.convertOperator(r, v);
      }
      return [v, start];
    }
    // Without an action, the application is the node of the tuple (lhs, op, rhs) of the line's
    // kind, with those captures.
    let kids: TV[];
    let fields: TField[];
    switch (a.op.kind) {
      case "prefix":
        kids = [opv, rhs];
        fields = [{ name: "op", value: opv }, { name: "rhs", value: rhs }];
        break;
      case "postfix":
        kids = [lhs, opv];
        fields = [{ name: "lhs", value: lhs }, { name: "op", value: opv }];
        break;
      default:
        kids = [lhs, opv, rhs];
        fields = [{ name: "lhs", value: lhs }, { name: "op", value: opv }, { name: "rhs", value: rhs }];
    }
    this.allocValue(nodeBytes + arrayBytes(kids.length) + arrayBytes(kids.length) + kids.length * objectBytes(2));
    const n = new TSeq("tuple", start, end, kids, false);
    n.fields = fields;
    n.nt = r.opNodeType; // the named node type of the operators, if any
    return [n, start];
  }

  override convertOperator(r: Rule, v: TV): TV {
    const n = this.tconvert(r.opNodeType, v);
    if (n === undefined) {
      throw new Fatal(new Error(`cannot convert ${ttypeName(v)} to ${r.opNodeType} in result of rule ${r.where || r.name}`));
    }
    return n;
  }

  // --- Structs ---

  // tvalueField is node.field: the value of the field name of n, or undefined if n holds none. A tuple
  // node holds every field, null where it has no such capture; a struct holds the fields of its type,
  // and holds a list or struct field that is null as unset, which a read makes the zero value of
  // (node.zero).
  tvalueField(n: TV, name: string): TV {
    if (n instanceof TSeq) {
      if (n.fields !== null) {
        for (const f of n.fields) {
          if (f.name === name) return f.value;
        }
      }
      return null;
    }
    if (n instanceof TError) return name === "message" ? n.message : null;
    if (n instanceof TMissing) return name === "expected" ? n.expected : name === "message" ? n.message : null;
    if (n instanceof TMatch) return null;
    const id = this.nodeRecipes.get(n.type as string);
    const fields = id === undefined ? undefined : this.recipes[id]!.fields;
    if (fields === undefined) return undefined;
    for (const f of fields) {
      if (f.name !== name) continue;
      const x = n[name];
      const kind = this.recipes[f.repr]!.kind;
      if (x === null && (kind === "list" || kind === "struct")) return undefined;
      return this.tback(x, f.repr);
    }
    return undefined;
  }

  // tzeroStruct returns the zero value of the struct type typ: a struct with the zero value of each of
  // its fields, as the conversion of a struct without fields makes it.
  tzeroStruct(typ: string): TV {
    const v: { [name: string]: unknown } = { type: typ, start: 0, end: 0 };
    const id = this.nodeRecipes.get(typ);
    if (id !== undefined) {
      for (const f of this.recipes[id]!.fields ?? []) {
        v[f.name] = this.tpub(null, f.repr);
      }
    }
    this.allocValue(objectBytes(3 + Object.keys(v).length));
    return v;
  }

  // --- Publication ---

  // tpub returns the published form of the value v by the recipe repr: what the conversion of the Node
  // result that holds the value gives (astConvert), as one object for v and repr however often it is
  // published. A struct is its own published form.
  tpub(v: TV, repr: number): unknown {
    const pending = this.tpending;
    const base = pending.length;
    const out = this.tget(v, repr);
    while (pending.length > base) {
      const w = pending.pop()!;
      const recipe = this.recipes[w.repr]!;
      const n = w.v;
      if (recipe.kind === "list") {
        const array = w.out as unknown[];
        const kids = tkids(n);
        for (let i = 0; i < kids.length; i++) {
          array[i] = this.tget(kids[i] ?? null, recipe.elem!);
        }
      } else if (recipe.kind === "tuple") {
        const array = w.out as unknown[];
        const kids = tkids(n);
        for (let i = 0; i < recipe.elems!.length; i++) {
          array[i] = this.tget(kids[i] ?? null, recipe.elems![i]!);
        }
      } else {
        const obj = w.out as { value: unknown };
        if (recipe.mode === "text") obj.value = ttext(n);
        else if (recipe.mode === "self") obj.value = this.tget(n, recipe.elem!);
        else if (tnodeHasText(n)) obj.value = this.tget(ttext(n), recipe.elem!);
        else if (this.recipes[recipe.elem!]!.kind !== "any") obj.value = this.tget(null, recipe.elem!);
        else obj.value = tkids(n).map(k => this.tget(k, recipe.elem!));
      }
    }
    return out;
  }

  // tget is the step of tpub that returns the published form of v by the recipe id, with the elements,
  // the value or the fields of a list, tuple or node form left to the pending work.
  tget(v: TV, id: number): unknown {
    for (;;) {
      // Publication polls the signal and the memory limit as the conversion does (astConvert).
      if (this.control !== null && ++this.tsteps % 256 === 0) this.control.check();
      const recipe = this.recipes[id]!;
      switch (recipe.kind) {
        case "int": return isInt(v) ? v : 0;
        case "string": return typeof v === "string" ? v : "";
        case "bool": return typeof v === "boolean" ? v : false;
        case "optint": return isInt(v) ? v : null;
        case "optstring": return typeof v === "string" ? v : null;
        case "optbool": return typeof v === "boolean" ? v : null;
        case "any": {
          if (!(v instanceof TBase)) return v;
          const next = this.nodeRecipes.get(tname(v));
          if (next === undefined) return v;
          id = next;
          continue;
        }
        case "opt":
          if (v === null) return null;
          id = recipe.elem!;
          continue;
        case "error":
          // A value of type error in a grammar with #missing is also a missing value.
          if (recipe.missing !== undefined && v instanceof TMissing) {
            id = recipe.missing;
            continue;
          }
          break;
        case "union": {
          if (typeof v !== "object" || v === null) return null;
          const next = recipe.members!.get(tname(v));
          if (next === undefined) {
            if (recipe.fallback === undefined) return null;
            id = recipe.fallback;
            continue;
          }
          id = next;
          continue;
        }
      }
      if (typeof v !== "object" || v === null) {
        if (recipe.kind !== "tuple") return null;
        return recipe.elems!.map(e => this.tget(null, e));
      }
      if (!(v instanceof TBase)) {
        // A struct is published as it is made; in a list or tuple form it has no elements.
        if (recipe.kind === "struct") return v.type === recipe.name ? v : null;
        if (recipe.kind === "list") return [];
        if (recipe.kind === "tuple") return recipe.elems!.map(e => this.tget(null, e));
        return null;
      }
      if (recipe.kind === "tnode" && (v instanceof TError || v instanceof TMissing || (v instanceof TSeq && (v.typ === typeTupleValue || v.typ === typeListValue)))) return null;
      if (v.pubId === id) return v.pub;
      if (v.pubs !== null && v.pubs.has(id)) return v.pubs.get(id);
      let out: unknown = null;
      if (recipe.kind === "list") {
        out = new Array<unknown>(tkids(v).length);
      } else if (recipe.kind === "tuple") {
        out = new Array<unknown>(recipe.elems!.length);
      } else if (recipe.kind === "tnode") {
        // A named node type takes only its own nodes.
        const name = tname(v);
        out = recipe.name === undefined || name === recipe.name ? { type: recipe.type ?? name, start: v.start, end: v.end, value: null } : null;
      } else if (tname(v) === recipe.name) {
        if (v instanceof TMissing) out = { type: "missing", start: v.start, end: v.end, expected: v.expected, message: v.message };
        else if (v instanceof TError) out = { type: "error", start: v.start, end: v.end, message: v.message };
        else out = { type: tname(v), start: v.start, end: v.end };
      }
      if (v.pubId < 0) {
        v.pubId = id;
        v.pub = out;
      } else {
        if (v.pubs === null) v.pubs = new Map();
        v.pubs.set(id, out);
      }
      if (out !== null && (recipe.kind === "list" || recipe.kind === "tuple" || recipe.kind === "tnode")) {
        this.tpending.push({ v, repr: id, out });
      }
      return out;
    }
  }

  // tback returns the published form x of a value by the recipe repr as a value of the typed library: a
  // struct as it is, a node as the node it was published from or a node like it, a list as a list value
  // over the range of its elements and a tuple as a tuple value.
  tback(x: unknown, repr: number): TV {
    const recipe = this.recipes[repr]!;
    if (x === null || typeof x !== "object") return x;
    switch (recipe.kind) {
      case "opt":
        return this.tback(x, recipe.elem!);
      case "list":
        if (Array.isArray(x)) return tlistOf(x.map(e => this.tback(e, recipe.elem!)));
        break;
      case "tuple":
        if (Array.isArray(x)) return new TSeq(typeTupleValue, 0, 0, x.map((e, i) => this.tback(e, recipe.elems![i]!)), false);
        break;
      case "tnode":
        return this.tbackNode(x as TPublished, repr, recipe.elem!);
    }
    return this.tbackAny(x);
  }

  // tbackAny is tback by the recipe of any value.
  tbackAny(x: unknown): TV {
    if (x === null || typeof x !== "object") return x;
    if (Array.isArray(x)) return new TSeq(typeTupleValue, 0, 0, x.map(e => this.tbackAny(e)), false);
    const o = x as TPublished;
    const id = this.nodeRecipes.get(o.type);
    const recipe = id === undefined ? undefined : this.recipes[id]!;
    if (recipe === undefined || recipe.kind === "struct") return o;
    if (o.type === "error") return new TError(o.start, o.end, o["message"] as string);
    if (o.type === "missing") return new TMissing(o.start, o["expected"] as string, o["message"] as string);
    return this.tbackNode(o, id!, recipe.kind === "tnode" ? recipe.elem! : -1);
  }

  // tbackNode is tback of the published node o by the recipe repr, whose elements have the recipe elem
  // (-1: any): the string node, with the published form o, or the tuple node of its value.
  tbackNode(o: TPublished, repr: number, elem: number): TV {
    const nt = o.type === "string" || o.type === "tuple" || o.type === "list" ? "" : o.type;
    const value = o["value"];
    if (typeof value === "string") {
      const m = new TMatch(value, o.start, o.end, false, nt);
      m.pubId = repr;
      m.pub = o;
      return m;
    }
    const kids = Array.isArray(value) ? value.map(e => (elem < 0 ? this.tbackAny(e) : this.tback(e, elem))) : [];
    const s = new TSeq("tuple", o.start, o.end, kids, false);
    s.nt = nt;
    return s;
  }
  // --- Printed methods ---
}

// TPublished is a published node, error, missing value or struct.
type TPublished = { readonly type: string; readonly start: number; readonly end: number; readonly [key: string]: unknown };

// tone returns the one element of the result v.
function tone(s: Shaper, v: TV): TV {
  if ((s & shaperElems) !== 0) {
    return v instanceof TSeq && v.kids.length !== 0 ? v.kids[0] : null;
  }
  return v;
}

// tsetField sets the field name of the tuple node t to v.
function tsetField(t: TSeq, name: string, v: TV): void {
  const fields = t.fields!;
  for (const f of fields) {
    if (f.name === name) {
      f.value = v;
      return;
    }
  }
  fields.push({ name, value: v });
}

// tlistOf returns the list value of kids over the range that covers its elements with a range.
function tlistOf(kids: TV[]): TSeq {
  const n = new TSeq(typeListValue, 0, 0, kids, false);
  let first = true;
  for (const it of kids) {
    if (typeof it !== "object" || it === null) continue;
    if (first || it.start < n.start) n.start = it.start;
    if (first || it.end > n.end) n.end = it.end;
    first = false;
  }
  return n;
}

// --- Rows ---
//
// A row of a typed table is a Rule of the library, whose fields hold functions that take a Parser and
// the context of an action (Actx), and the observation of a parse calls the functions of plain rules
// with its Parser (observePlain, observePlainGen). The rows of a typed table run in a TParser alone
// (trun), and their functions take one and its context (TActx): these give each function the type of
// its field or of the observation's argument.

export function tbody(f: (p: TParser, min: number) => TR): Rule["body"] {
  return f as unknown as Rule["body"];
}

export function tgen(f: BodyGen<TParser>): BodyGen {
  return f as unknown as BodyGen;
}

export function tmatcher(f: (p: TParser) => TR): Matcher {
  return f as unknown as Matcher;
}

export function tline(f: (p: TParser) => Generator<number, TR, void>): LineGen {
  return f as unknown as LineGen;
}

export function taction(f: (c: TActx) => [TV, TV]): Action {
  return f as unknown as Action;
}

/** TObservedParser is TParser for a parse with traces or profiles. */
export class TObservedParser extends observedLayer(trackedLayer(TParser)) {}

/** TypedResult is the result of a typed parse: the published value and the error. */
export interface TypedResult {
  readonly value: unknown;
  readonly error: Error | null;
}

/**
 * trun parses the input with the rule r of a typed table, as run does with a rule of the Node table, and
 * returns the published form of its value by the recipe repr of the recipes and nodeRecipes of the
 * parser. A parse with missing-token insertion enabled runs the rule of the typed table of the insertion
 * program (setInsertion).
 */
export function trun(g: Grammar, r: Rule, seen: number, input: string | Uint8Array, unit: Unit | undefined, recipes: readonly TRecipe[], nodeRecipes: ReadonlyMap<string, number>, repr: number, maxDepth = g.maxDepth, control: BudgetControl | null = null, traceOptions: ResolvedParseOptions | null = null): TypedResult {
  let p: TParser | null = null;
  try {
    // Made inside the try, so that decoding the input fails as parsing does.
    const u = unit === Bytes ? Bytes : CodePoints;
    const observed = traceOptions !== null && (traceOptions.traces.length !== 0 || traceOptions.profiles.length !== 0);
    const ins = forMissing(r, traceOptions?.missingTokens ?? 0);
    if (ins !== null) {
      r = ins.rule;
      seen = ins.seen;
    }
    p = observed ? new TObservedParser(g, input, u, seen, maxDepth, control) : new TParser(g, input, u, seen, maxDepth, control);
    p.recipes = recipes;
    p.nodeRecipes = nodeRecipes;
    p.expectations = traceOptions?.expectations === true;
    if (ins !== null) p.startMissing(traceOptions!.missingTokens);
    if (observed) p.observation = new Observation(traceOptions!, p);
    const res = result(p, p.call(r, 0));
    return { value: res.node === null ? null : p.tpub(res.node, repr), error: res.error };
  } catch (x) {
    if (x instanceof Fatal) {
      if (control !== null) throw x;
      return { value: null, error: x.err };
    }
    if (isStackOverflow(x)) {
      // The JavaScript stack is smaller than the nesting limit allows.
      return {
        value: null,
        error: new Error(`nesting too deep: the JavaScript stack overflowed at ${p === null ? 0 : p.depth} nested recursive rule calls`),
      };
    }
    throw x;
  } finally {
    p?.observation?.release();
    if (p !== null) p.observation = null;
  }
}
