// The state of the performance board's toolbar, and what it shows: which entrants the filters keep,
// the colour of each, and the order of grouped rows. It has no dependencies, so that it can be tested
// in Node (testdata/board_view_test.mjs). The board's data decides every rank and comparison; the
// toolbar only hides, orders and colours what the page draws.

// PALETTE is the number of entrant colours of assets/board.css (.c-0 to .c-7).
export const PALETTE = 8;

// The state is kept in the URL's query, so that a view can be shared: hide-<dim>=v1,v2 lists the
// hidden values of a badge, group=<dim> and colour=<dim> name the badges that group and colour the
// rows, and input=<id> the grammar and input of the leaderboard. The defaults are no filter, no
// grouping, colour by framework and the first input; they are left out of the query.
export function parseState(search, dims) {
  const q = new URLSearchParams(search);
  const keys = new Set(dims.map((d) => d.key));
  const hidden = {};
  for (const d of dims) {
    const v = q.get("hide-" + d.key);
    if (v) hidden[d.key] = new Set(v.split(",").filter((x) => d.values.includes(x)));
  }
  const group = keys.has(q.get("group")) ? q.get("group") : "";
  const colour = keys.has(q.get("colour")) ? q.get("colour") : "framework";
  return { hidden, group, colour, input: q.get("input") || "" };
}

// serializeState returns the query of a state, without its defaults; other parameters of search
// are kept.
export function serializeState(state, search = "") {
  const q = new URLSearchParams(search);
  for (const k of [...q.keys()]) {
    if (k.startsWith("hide-") || k === "group" || k === "colour" || k === "input") q.delete(k);
  }
  for (const [k, set] of Object.entries(state.hidden)) {
    if (set.size) q.set("hide-" + k, [...set].sort().join(","));
  }
  if (state.group) q.set("group", state.group);
  if (state.colour && state.colour !== "framework") q.set("colour", state.colour);
  if (state.input) q.set("input", state.input);
  const s = q.toString();
  return s ? "?" + s : "";
}

// visible reports whether an entrant with the badges is kept by the filters.
export function visible(badges, state) {
  for (const [k, set] of Object.entries(state.hidden)) {
    if (set.has(badges[k])) return false;
  }
  return true;
}

// colourClass returns the colour class of the badge value among the values of its dimension, in the
// order of the legend.
export function colourClass(values, value) {
  const i = values.indexOf(value);
  return "c-" + ((i < 0 ? 0 : i) % PALETTE);
}

// groupOrder orders items ({index, value}) by the position of their group value among values and,
// within a group, by their original index; it returns the items with a head before the first of
// each group ({head: value}). Without a grouping (values empty) it restores the original order.
export function groupOrder(items, values) {
  const sorted = [...items].sort((a, b) => {
    if (values.length) {
      const d = values.indexOf(a.value) - values.indexOf(b.value);
      if (d) return d;
    }
    return a.index - b.index;
  });
  if (!values.length) return sorted;
  const out = [];
  let last;
  for (const it of sorted) {
    if (it.value !== last) out.push({ head: it.value });
    last = it.value;
    out.push(it);
  }
  return out;
}
