import { test } from "node:test";
import assert from "node:assert/strict";
import { PALETTE, colourClass, groupOrder, parseState, serializeState, visible } from "../static/assets/board-view.js";

const dims = [
  { key: "framework", values: ["SyntaxIR", "Go standard library", "pigeon"] },
  { key: "class", values: ["Typed values", "Matching only"] },
];

test("the default state has no filter, no grouping and colours by framework", () => {
  const s = parseState("", dims);
  assert.deepEqual(s, { hidden: {}, group: "", colour: "framework", input: "" });
  assert.equal(serializeState(s), "");
});

test("a state survives the query, without unknown badges or values", () => {
  const s = parseState("?hide-framework=pigeon,nope&group=class&colour=class&input=fastest-json-1&hide-zzz=1&x=1", dims);
  assert.deepEqual([...s.hidden.framework], ["pigeon"]);
  assert.equal(s.hidden.zzz, undefined);
  assert.equal(s.group, "class");
  assert.equal(s.colour, "class");
  assert.equal(s.input, "fastest-json-1");
  assert.equal(serializeState(s, "?x=1&group=framework"), "?x=1&hide-framework=pigeon&group=class&colour=class&input=fastest-json-1");
  assert.equal(parseState("?group=bogus&colour=bogus", dims).group, "");
  assert.equal(parseState("?group=bogus&colour=bogus", dims).colour, "framework");
});

test("filters hide an entrant with any hidden badge", () => {
  const s = parseState("?hide-class=Matching%20only", dims);
  assert.equal(visible({ framework: "SyntaxIR", class: "Typed values" }, s), true);
  assert.equal(visible({ framework: "SyntaxIR", class: "Matching only" }, s), false);
});

test("colours follow the order of the legend and wrap around the palette", () => {
  const values = Array.from({ length: PALETTE + 2 }, (_, i) => "v" + i);
  assert.equal(colourClass(values, "v0"), "c-0");
  assert.equal(colourClass(values, "v3"), "c-3");
  assert.equal(colourClass(values, "v" + (PALETTE + 1)), "c-1");
});

test("grouping orders rows by group and keeps the order within a group; no grouping restores it", () => {
  const items = [
    { index: 0, value: "b" },
    { index: 1, value: "a" },
    { index: 2, value: "b" },
    { index: 3, value: "a" },
  ];
  assert.deepEqual(groupOrder(items, ["a", "b"]), [{ head: "a" }, items[1], items[3], { head: "b" }, items[0], items[2]]);
  const shuffled = [items[2], items[0], items[3], items[1]];
  assert.deepEqual(groupOrder(shuffled, []), items);
});
