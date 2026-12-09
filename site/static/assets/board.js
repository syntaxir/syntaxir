// The performance board's toolbar: page-wide filters, grouping and colouring by the entrants'
// badges, and the leaderboard's choice of grammar and input. The legend (#board-entrants) lists each
// entrant once with its badges as data-b-<dim> attributes; every mark of an entrant carries
// data-entrant. Filters hide marks; ranks, ties and comparisons stay those of the board data.
// Without JavaScript the page shows every entrant, coloured by framework, and every input.

import { colourClass, groupOrder, parseState, serializeState, visible } from "./board-view.js";

const form = document.getElementById("board-controls");
const legend = document.getElementById("board-entrants");

if (form && legend) {
  const dims = [...form.querySelectorAll("fieldset.filter")].map((f) => ({
    key: f.dataset.dim,
    values: [...f.querySelectorAll("input")].map((i) => i.value),
  }));
  const allDims = [...form.elements.colour.options].map((o) => o.value);
  const valuesOf = (key) => {
    const d = dims.find((x) => x.key === key);
    if (d) return d.values;
    const seen = [];
    for (const li of legend.children) {
      const v = li.dataset["b" + key[0].toUpperCase() + key.slice(1)];
      if (v !== undefined && !seen.includes(v)) seen.push(v);
    }
    return seen;
  };
  const badges = new Map();
  for (const li of legend.children) {
    const b = {};
    for (const k of allDims) b[k] = li.getAttribute("data-b-" + k);
    badges.set(li.dataset.entrant, b);
  }

  let state = parseState(location.search, dims);

  const marks = () => document.querySelectorAll(".board [data-entrant]");

  function apply() {
    // Filters.
    for (const el of marks()) {
      const b = badges.get(el.dataset.entrant);
      if (!b) continue;
      const keep = visible(b, state);
      if (el.parentElement === legend) el.classList.toggle("is-filtered-key", !keep);
      else el.classList.toggle("is-filtered", !keep);
    }
    for (const box of form.querySelectorAll("fieldset.filter input")) {
      const set = state.hidden[box.closest("fieldset").dataset.dim];
      box.checked = !(set && set.has(box.value));
    }
    // Colours.
    const colourValues = valuesOf(state.colour);
    for (const el of document.querySelectorAll(".board [class*='c-']")) {
      const owner = el.closest("[data-entrant]");
      const cls = [...el.classList].find((c) => /^c-\d+$/.test(c));
      if (!owner || !cls) continue;
      const b = badges.get(owner.dataset.entrant);
      if (!b) continue;
      el.classList.replace(cls, colourClass(colourValues, b[state.colour]));
    }
    form.elements.colour.value = state.colour;
    // Groups.
    form.elements.group.value = state.group;
    const groupValues = state.group ? valuesOf(state.group) : [];
    for (const list of document.querySelectorAll(".board [data-groupable]")) {
      for (const h of list.querySelectorAll(":scope > .group-head")) h.remove();
      const rows = [...list.children].filter((c) => c.dataset.entrant);
      rows.forEach((r, i) => {
        if (r.dataset.order === undefined) r.dataset.order = String(i);
      });
      const items = rows.map((r) => ({ el: r, index: Number(r.dataset.order), value: badges.get(r.dataset.entrant)?.[state.group] ?? "" }));
      const cols = list.tagName === "TBODY" ? list.closest("table").querySelectorAll("thead th").length : 0;
      for (const it of groupOrder(items, groupValues)) {
        if (it.head !== undefined) {
          const head = document.createElement(list.tagName === "TBODY" ? "tr" : "li");
          head.className = "group-head";
          if (cols) {
            const th = document.createElement("th");
            th.colSpan = cols;
            th.scope = "rowgroup";
            th.textContent = it.head;
            head.append(th);
          } else head.textContent = it.head;
          list.append(head);
        } else list.append(it.el);
      }
    }
    // The leaderboard's grammar and input: the chips show the group that has both.
    const picker = document.getElementById("contest-picker");
    if (picker) {
      const first = picker.querySelector("button[data-contest]");
      const current = document.querySelector(`[data-contest-group="${CSS.escape(state.input)}"]`) ? state.input : first && first.dataset.contest;
      const group = document.querySelector(`[data-contest-group="${CSS.escape(current || "")}"]`);
      for (const b of picker.querySelectorAll("button[data-contest]")) {
        const on = b.dataset.kind === "size" ? b.dataset.size === (group && group.dataset.size) : b.dataset.grammar === (group && group.dataset.grammar);
        b.setAttribute("aria-pressed", String(on));
      }
      for (const g of document.querySelectorAll("[data-contest-group]")) g.hidden = g.dataset.contestGroup !== current;
    }
    history.replaceState(null, "", location.pathname + serializeState(state, location.search) + location.hash);
  }

  form.addEventListener("change", (e) => {
    const t = e.target;
    if (t.name === "group") state.group = t.value;
    else if (t.name === "colour") state.colour = t.value;
    else if (t.name && t.name.startsWith("f-")) {
      const key = t.name.slice(2);
      const set = state.hidden[key] || (state.hidden[key] = new Set());
      if (t.checked) set.delete(t.value);
      else set.add(t.value);
    }
    apply();
  });
  form.addEventListener("reset", (e) => {
    e.preventDefault();
    state = { hidden: {}, group: "", colour: "entrant", input: state.input };
    apply();
  });
  const picker = document.getElementById("contest-picker");
  if (picker) {
    picker.hidden = false;
    picker.addEventListener("click", (e) => {
      const b = e.target.closest("button[data-contest]");
      if (!b) return;
      const cur = document.querySelector(`[data-contest-group="${CSS.escape(state.input)}"]`);
      const grammar = b.dataset.kind === "grammar" ? b.dataset.grammar : cur && cur.dataset.grammar;
      const size = b.dataset.kind === "size" ? b.dataset.size : cur && cur.dataset.size;
      const groups = [...document.querySelectorAll("[data-contest-group]")];
      const match = groups.find((g) => g.dataset.grammar === grammar && g.dataset.size === size) || groups.find((g) => g.dataset.grammar === grammar);
      state.input = match ? match.dataset.contestGroup : b.dataset.contest;
      apply();
    });
  }
  form.hidden = false;
  apply();
}

// The scaling picker: one grammar's card at a time. Without this script every card shows, in order.
const scalingPicker = document.querySelector("[data-scaling-picker]");
const scalingGrid = document.querySelector("[data-scaling-grid]");
if (scalingPicker && scalingGrid) {
  scalingGrid.dataset.scalingOn = "";
  scalingPicker.addEventListener("click", (e) => {
    const pill = e.target.closest("button[data-scaling]");
    if (!pill) return;
    for (const b of scalingPicker.querySelectorAll("button[data-scaling]")) {
      b.setAttribute("aria-pressed", String(b === pill));
    }
    for (const c of scalingGrid.querySelectorAll(".scaling-card")) {
      c.classList.toggle("is-selected", c.id === pill.dataset.scaling);
    }
  });
}
