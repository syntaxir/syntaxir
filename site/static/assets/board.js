// The performance board's toolbar: page-wide filters and grouping by the entrants' badges, and the
// leaderboard's choice of grammar and input. The legend (#board-entrants) lists each entrant once
// with its badges as data-b-<dim> attributes; every mark of an entrant carries data-entrant. Filters
// hide marks; ranks, ties and comparisons stay those of the board data. Colour is not a control: it
// says whether a mark is SyntaxIR's. Without JavaScript the page shows every entrant and every input.

import { groupOrder, parseState, serializeState, visible } from "./board-view.js";

// The views that follow the page's grammar listen before the toolbar first applies its state.
// The scaling picker: one grammar at a time on narrow screens. Without this script every grammar shows.
const scalingPicker = document.querySelector("[data-scaling-picker]");
const scalingGrid = document.querySelector("[data-scaling-grid]");
if (scalingPicker && scalingGrid) {
  scalingGrid.dataset.scalingOn = "";
  const pick = (pill) => {
    for (const b of scalingPicker.querySelectorAll("button[data-scaling]")) {
      b.setAttribute("aria-pressed", String(b === pill));
    }
    for (const c of scalingGrid.querySelectorAll(".scaling-card")) {
      c.classList.toggle("is-selected", c.id === pill.dataset.scaling);
    }
  };
  scalingPicker.addEventListener("click", (e) => {
    const pill = e.target.closest("button[data-scaling]");
    if (pill) pick(pill);
  });
  // The page's grammar picker selects the same grammar here, when it has a scaling ladder.
  document.addEventListener("board:grammar", (e) => {
    const pill = [...scalingPicker.querySelectorAll("button[data-scaling]")].find((b) => b.dataset.grammar === e.detail);
    if (pill) pick(pill);
  });
}

// The latency groups follow the page's grammar: only its group shows, where the kind has one.
document.addEventListener("board:grammar", (e) => {
  for (const kind of document.querySelectorAll(".latency-kind")) {
    const groups = [...kind.querySelectorAll(".latency-group")];
    const match = groups.some((g) => g.dataset.grammar === e.detail);
    for (const g of groups) g.hidden = match && g.dataset.grammar !== e.detail;
  }
});

const form = document.getElementById("board-controls");
const legend = document.getElementById("board-entrants");

if (form && legend) {
  const dims = [...form.querySelectorAll("fieldset.filter")].map((f) => ({
    key: f.dataset.dim,
    values: [...f.querySelectorAll("input")].map((i) => i.value),
  }));
  const allDims = [...new Set([...legend.querySelectorAll("li")].flatMap((li) => li.getAttributeNames().filter((n) => n.startsWith("data-b-")).map((n) => n.slice(7))))];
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
    // Colours: the focus scheme, or each tool's identity colour.
    form.elements.colour.checked = state.colour === "tool";
    for (const b of document.querySelectorAll(".board")) b.classList.toggle("colour-tool", state.colour === "tool");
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
    // The leaderboard's grammar and input: the group chosen, and the input chips of its grammar.
    const picker = document.getElementById("contest-picker");
    if (picker) {
      const groups = [...document.querySelectorAll("[data-contest-group]")];
      const group = groups.find((g) => g.dataset.contestGroup === (state.input || picker.dataset.default)) || groups[0];
      const grammar = group ? group.dataset.grammar : "";
      for (const b of picker.querySelectorAll("button[data-contest]")) {
        const on = b.dataset.grammar === grammar;
        b.setAttribute("aria-pressed", String(on));
        // Keep the chosen chip in view within its row, without scrolling the page.
        const row = b.parentElement;
        if (on && (b.offsetLeft < row.scrollLeft || b.offsetLeft + b.offsetWidth > row.scrollLeft + row.clientWidth)) row.scrollLeft = b.offsetLeft - 8;
      }
      const gsel = picker.querySelector('select[data-kind="grammar"]');
      const ssel = picker.querySelector('select[data-kind="size"]');
      if (gsel) {
        for (const o of gsel.options) if (o.dataset.grammar === grammar) gsel.value = o.value;
      }
      if (ssel) {
        if (!ssel.allOptions) ssel.allOptions = [...ssel.options];
        ssel.replaceChildren(...ssel.allOptions.filter((o) => o.dataset.grammar === grammar));
        ssel.value = group ? group.dataset.contestGroup : "";
        ssel.disabled = ssel.options.length < 2;
      }
      for (const g of groups) g.hidden = g !== group;
      if (group) document.dispatchEvent(new CustomEvent("board:grammar", { detail: grammar }));
    }
    history.replaceState(null, "", location.pathname + serializeState(state, location.search) + location.hash);
  }

  form.addEventListener("change", (e) => {
    const t = e.target;
    if (t.name === "group") state.group = t.value;
    else if (t.name === "colour") state.colour = t.checked ? "tool" : "";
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
    state = { hidden: {}, group: "", colour: state.colour, input: state.input };
    apply();
  });
  const picker = document.getElementById("contest-picker");
  if (picker) {
    picker.hidden = false;
    // A grammar's chip opens the group of the current input size when the grammar has it, else its
    // first group; an input's chip and either select open their own group.
    const choose = (kind, grammar, contest) => {
      const groups = [...document.querySelectorAll("[data-contest-group]")];
      const cur = groups.find((g) => g.dataset.contestGroup === (state.input || picker.dataset.default)) || groups[0];
      let match = groups.find((g) => g.dataset.contestGroup === contest);
      if (kind === "grammar") match = groups.find((g) => g.dataset.grammar === grammar && cur && g.dataset.size === cur.dataset.size) || match;
      if (match) state.input = match.dataset.contestGroup;
      apply();
    };
    picker.addEventListener("click", (e) => {
      const b = e.target.closest("button[data-contest]");
      if (b) choose(b.dataset.kind, b.dataset.grammar, b.dataset.contest);
    });
    picker.addEventListener("change", (e) => {
      const sel = e.target.closest("select[data-kind]");
      if (!sel) return;
      const o = sel.selectedOptions[0];
      if (o) choose(sel.dataset.kind, o.dataset.grammar, o.value);
    });
  }
  form.hidden = false;
  apply();
}
