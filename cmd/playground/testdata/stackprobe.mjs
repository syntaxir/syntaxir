// Measures how deep the playground's WebAssembly program can nest in each browser's Web Worker.
// It is a check run by hand, not by a test: it needs the browsers. Run it when the nesting limits,
// the encoding of results or the way a backend calls rules changes, and record the results in design
// record 016.
//
//   node stackprobe.mjs --playwright <dir of playwright-core> --wasm sxir.wasm --wasm-exec wasm_exec.js
//     --repo <repository> [--tree-wasm sxir-unbounded.wasm] [--browsers chromium,firefox,webkit]
//
// The browsers are the builds that playwright-core downloads; WebKit is Safari's engine but not
// Safari itself. The measurements of design record 016 used WebKit 18.4 and Chromium 136.0.7103.25
// of playwright-core 1.52.0, and Firefox 162.0.1, revision 1589, of playwright-core 1.66.1. For each
// grammar and backend it finds the greatest nesting limit (maxDepth) at which an input nested deeper
// than the limit still ends with the engine's error instead of a stack overflow. With --tree-wasm, a
// build whose maxTreeDepth is raised (see below), it also finds the deepest tree that is encoded and
// displayed. A tree also grows deep from input that does not nest, such as a chain of operators; for
// those inputs it finds the deepest tree on the default and the closure backends:
//
//   sed 's/maxTreeDepth = .*/maxTreeDepth = 1 << 30/' cmd/playground/main_js.go > /tmp/x/main_js.go
//   echo '{"Replace":{"'$PWD'/cmd/playground/main_js.go":"/tmp/x/main_js.go"}}' > /tmp/x/overlay.json
//   GOOS=js GOARCH=wasm go build -overlay /tmp/x/overlay.json -o sxir-unbounded.wasm ./cmd/playground

import http from "node:http";
import { readFileSync } from "node:fs";
import path from "node:path";
import { pathToFileURL } from "node:url";
import { parseArgs } from "node:util";

const { values: args } = parseArgs({
  options: {
    playwright: { type: "string" },
    wasm: { type: "string" },
    "wasm-exec": { type: "string" },
    "tree-wasm": { type: "string" },
    repo: { type: "string" },
    browsers: { type: "string", default: "chromium,firefox,webkit" },
  },
});
for (const k of ["playwright", "wasm", "wasm-exec", "repo"]) {
  if (!args[k]) {
    console.error(`missing --${k}`);
    process.exit(2);
  }
}
const playwright = await import(pathToFileURL(path.resolve(args.playwright, "index.mjs")).href);

const worker = `
self.onerror = (message) => self.postMessage({ thrown: String(message) });
self.onmessage = async (e) => {
  const { wasm, req } = e.data;
  try {
    importScripts("/wasm_exec.js");
    const go = new Go();
    const { instance } = await WebAssembly.instantiateStreaming(fetch(wasm), go.importObject);
    go.run(instance);
    // Only a summary is sent back: the JSON of a deep tree is too large to pass to the driver.
    const res = JSON.parse(await self.sxir.parse(JSON.stringify(req)));
    self.postMessage({ res: { matched: res.matched, depth: res.depth, error: res.error, message: res.errors?.[0]?.message } });
  } catch (err) {
    self.postMessage({ thrown: String(err && err.message ? err.message : err) });
  }
};`;

const files = {
  "/": ["text/html", "<!doctype html>"],
  "/worker.js": ["text/javascript", worker],
  "/wasm_exec.js": ["text/javascript", readFileSync(args["wasm-exec"])],
  "/sxir.wasm": ["application/wasm", readFileSync(args.wasm)],
};
if (args["tree-wasm"]) files["/tree.wasm"] = ["application/wasm", readFileSync(args["tree-wasm"])];
const server = http.createServer((req, res) => {
  const f = files[req.url];
  if (!f) return res.writeHead(404).end();
  res.writeHead(200, { "content-type": f[0] }).end(f[1]);
});
await new Promise((r) => server.listen(0, "127.0.0.1", r));
const base = `http://127.0.0.1:${server.address().port}/`;

// parse runs one request in a new worker, so that an overflow cannot affect the next one.
const parse = (page, wasm, req) =>
  page.evaluate(
    ([wasm, req]) =>
      new Promise((resolve) => {
        const w = new Worker("/worker.js");
        const done = (v) => {
          clearTimeout(t);
          w.terminate();
          resolve(v);
        };
        const t = setTimeout(() => done({ thrown: "timeout" }), 60000);
        w.onmessage = (e) => done(e.data);
        w.onerror = (e) => done({ thrown: e.message || "worker error" });
        w.postMessage({ wasm, req });
      }),
    [wasm, req],
  );

const read = (p) => readFileSync(path.join(args.repo, p), "utf8");
const json = read("testdata/grammars/json/json.sxir");
const calc = read("examples/calculator/calc.sxir");
const calcLR = read("examples/calculator/calc_lr.sxir");
const mini = read("examples/minilang/minilang.sxir");
const xml = read("testdata/grammars/xml/xml.sxir");
const nest = (open, mid, close) => (n) => open.repeat(n) + mid + close.repeat(n);
// nestedExpressions returns a grammar whose recursive rule nests depth groups around the call of
// itself, each a capture of a choice and two repetitions.
function nestedExpressions(depth) {
  let e = "a";
  for (let i = 0; i < depth; i++) e = `(v${i}:(("x" / !"y" ${e}) "w"*)+ / "q")`;
  return `@start\nrule main = a\nrule a = "(" ${e} ")" / "z"\n`;
}
const outline = read("examples/outline/outline.sxir");
// chain returns a flat input: n links appended to head, before tail.
const chain = (head, link, tail = "") => (n) => head + link.repeat(n) + tail;
const cases = [
  { name: "json arrays", grammar: json, input: nest("[", "", "]") },
  { name: "calculator parens", grammar: calc, input: nest("(", "1", ")") },
  { name: "calculator-lr parens", grammar: calcLR, input: nest("(", "1", ")") },
  { name: "minilang parens", grammar: mini, input: (n) => "x = " + "(".repeat(n) + "1" + ")".repeat(n) + ";" },
  { name: "minilang blocks", grammar: mini, input: nest("{", "", "}") },
  { name: "xml elements", grammar: xml, input: nest("<a>", "", "</a>") },
  { name: "json objects", grammar: json, input: nest('{"a":', "1", "}") },
  // Rules whose expressions nest more and more deeply around their recursive call.
  ...[1, 3, 6, 10].map((d) => ({ name: `nested expressions ${d}`, grammar: nestedExpressions(d), input: nest("(", "z", ")") })),
];
// Inputs that make a tree deep without nesting: chains of infix, prefix and postfix operators, which
// fold into nested structs, and the lists that other rules nest.
const calculator = [
  ["infix left", chain("1", "+1")],
  ["infix right", chain("1", "^1")],
  ["prefix", (n) => "-".repeat(n) + "1"],
];
const chains = [
  ...calculator.map(([kind, input]) => ({ name: `calculator ${kind}`, grammar: calc, input })),
  ...calculator.map(([kind, input]) => ({ name: `calculator-lr ${kind}`, grammar: calcLR, input })),
  ...[
    ["infix left", chain("x = 1", " + 1", ";")],
    ["infix right (ternary)", chain("x = ", "1 ? 1 : ", "1;")],
    ["prefix", (n) => "x = " + "-".repeat(n) + "1;"],
    ["postfix call", chain("x = f", "()", ";")],
    ["postfix index", chain("x = a", "[1]", ";")],
    ["postfix member", chain("x = a", ".b", ";")],
    ["else-if", chain("if x {}", " else if x {}")],
  ].map(([kind, input]) => ({ name: `minilang ${kind}`, grammar: mini, input })),
  // Each line is indented one space more than the line before; the input grows with the square of n.
  { name: "outline indentation", grammar: outline, top: 1500, lengths: [100, 174, 348, 500, 1000], input: (n) => Array.from({ length: n }, (_, i) => " ".repeat(i) + "a\n").join("") },
];

// greatest returns the greatest k in [1, top] for which ok(k) holds, ok being monotone.
async function greatest(ok, top) {
  let lo = 0;
  let hi = top + 1;
  while (hi - lo > Math.max(1, lo >> 6)) {
    const mid = (lo + hi) >> 1;
    if (await ok(mid)) lo = mid;
    else hi = mid;
  }
  return lo;
}

// The indented JSON of a tree grows with the square of its depth, so the search for the deepest
// tree stops once it has encoded a tree this deep, far above the limit of 350.
const depthCap = 1500;

const overflow = /call stack|recursion|stack overflow|out of bounds|RangeError/i;

// deepestTree searches the lengths up to top of the input of the case c for the deepest tree that is
// encoded. It lengthens the input step by step, so that it never asks for a tree much deeper than
// depthCap, and stops there.
async function deepestTree(page, c, req, top) {
  let deepest = 0;
  let other = "";
  const fits = async (n) => {
    const r = await parse(page, "/tree.wasm", { grammar: c.grammar, input: c.input(n), ...req });
    const error = r.thrown ?? r.res.error ?? r.res.message ?? (r.res.matched ? "" : "not matched");
    if (!error) {
      deepest = Math.max(deepest, r.res.depth);
      return true;
    }
    if (!overflow.test(error)) other = error;
    return false;
  };
  let ok = 0;
  for (let n = 50; n <= top && deepest < depthCap; n = Math.ceil(n * 1.5)) {
    if (await fits(n)) {
      ok = n;
      continue;
    }
    // Narrow down between the longest input that fits and this one.
    let lo = ok;
    let hi = n;
    while (hi - lo > Math.max(1, lo >> 6)) {
      const mid = (lo + hi) >> 1;
      if (await fits(mid)) lo = mid;
      else hi = mid;
    }
    break;
  }
  return { deepest, capped: deepest >= depthCap, other };
}

for (const name of args.browsers.split(",")) {
  const browser = await playwright[name].launch();
  const page = await browser.newPage();
  await page.goto(base);
  console.log(`## ${name} ${browser.version()}`);
  for (const c of cases) {
    // "" is the playground's default.
    for (const backend of ["", "closure", "bytecode"]) {
      // The input nests more rule calls than any limit searched.
      const input = c.input(20000);
      let other = "";
      const k = await greatest(async (k) => {
        const r = await parse(page, "/sxir.wasm", { grammar: c.grammar, input, backend, maxDepth: k, limits: { depth: k } });
        const error = r.thrown ?? r.res.error ?? r.res.message ?? JSON.stringify(r);
        if (/nesting too deep/.test(error)) return true;
        if (!overflow.test(error)) other = error || "no error";
        return false;
      }, 20000);
      console.log(`${c.name}\t${backend || "default"}\trule calls ${k}${other ? `\t(unexpected: ${other.slice(0, 200)})` : ""}`);
    }
    if (!args["tree-wasm"]) continue;
    // Some grammars build a tree of the same depth however deeply the input nests, such as one of
    // the value of a parenthesized expression: there is no deepest tree to find for them.
    const depthAt = async (n) => {
      const r = await parse(page, "/tree.wasm", { grammar: c.grammar, input: c.input(n), backend: "bytecode-iterative" });
      return r.res?.depth;
    };
    const shallow = await depthAt(2);
    if (shallow !== undefined && shallow === (await depthAt(8))) {
      console.log(`${c.name}\ttree\tdepth ${shallow} at every nesting`);
      continue;
    }
    const { deepest, capped, other } = await deepestTree(page, c, { backend: "bytecode-iterative" }, 3000);
    console.log(`${c.name}\ttree\tdepth ${capped ? `at least ${depthCap}` : deepest}${other ? `\t(unexpected: ${other.slice(0, 200)})` : ""}`);
  }
  for (const c of chains) {
    for (const backend of ["", "closure"]) {
      // With the playground's limits, a chain of any length must end with a result or an error.
      const failed = [];
      for (const n of c.lengths ?? [100, 174, 348, 500, 1000, 3000, 10000]) {
        const r = await parse(page, "/sxir.wasm", { grammar: c.grammar, input: c.input(n), backend });
        if (r.thrown) failed.push(`length ${n}: ${r.thrown.slice(0, 100)}`);
      }
      console.log(`${c.name}\t${backend || "default"}\tat the playground's limits: ${failed.join("; ") || "no failure"}`);
      if (!args["tree-wasm"]) continue;
      // The nesting limit is out of the way, so that only the stack stops the parse.
      const { deepest, capped, other } = await deepestTree(page, c, { backend, maxDepth: 1000000 }, c.top ?? 3000);
      console.log(`${c.name}\t${backend || "default"}\ttree depth ${capped ? `at least ${depthCap}` : deepest}${other ? `\t(unexpected: ${other.slice(0, 200)})` : ""}`);
    }
  }
  await browser.close();
}
server.close();
