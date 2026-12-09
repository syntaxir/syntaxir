import { test } from "node:test";
import assert from "node:assert/strict";
import { groupOrder, parseState, serializeState, visible } from "../static/assets/board-view.js";

const dims = [
  { key: "framework", values: ["SyntaxIR", "Go standard library", "pigeon"] },
  { key: "class", values: ["Typed values", "Matching only"] },
];

test("the default state has no filter, no grouping and the focus colours", () => {
  const s = parseState("", dims);
  assert.deepEqual(s, { hidden: {}, group: "", colour: "", input: "" });
  assert.equal(serializeState(s), "");
});

test("a state survives the query, without unknown badges or values", () => {
  const s = parseState("?hide-framework=pigeon,nope&group=class&colour=class&input=fastest-json-1&hide-zzz=1&x=1", dims);
  assert.deepEqual([...s.hidden.framework], ["pigeon"]);
  assert.equal(s.hidden.zzz, undefined);
  assert.equal(s.group, "class");
  assert.equal(s.input, "fastest-json-1");
  assert.equal(serializeState(s, "?x=1&group=framework"), "?x=1&hide-framework=pigeon&group=class&input=fastest-json-1");
  assert.equal(parseState("?group=bogus", dims).group, "");
  assert.equal(s.colour, "", "colour takes only tool");
});

test("colour by tool survives the query, and the focus scheme is the default", () => {
  const s = parseState("?colour=tool&input=fastest-json-1", dims);
  assert.equal(s.colour, "tool");
  assert.equal(serializeState(s, "?x=1"), "?x=1&colour=tool&input=fastest-json-1");
  assert.equal(serializeState({ ...s, colour: "" }, "?colour=tool"), "?input=fastest-json-1");
  assert.equal(parseState("?colour=bogus", dims).colour, "");
});

test("filters hide an entrant with any hidden badge", () => {
  const s = parseState("?hide-class=Matching%20only", dims);
  assert.equal(visible({ framework: "SyntaxIR", class: "Typed values" }, s), true);
  assert.equal(visible({ framework: "SyntaxIR", class: "Matching only" }, s), false);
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
