const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const assert = require("node:assert/strict");
const ts = require("typescript");

function load(file) {
  const filename = path.resolve(__dirname, "..", "src", file);
  const source = ts.transpileModule(fs.readFileSync(filename, "utf8"), {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText;
  const exports = {};
  new Function("exports", "require", source)(exports, () => ({ request: () => {} }));
  return exports;
}
const bc = load("lib/news-broadcast.ts");

test("keywords are split, trimmed and deduplicated", () => {
  assert.deepEqual(bc.keywordsFromText(" #реклама, продам ; #Реклама\nпродам  гараж,, "), ["#реклама", "продам", "продам гараж"]);
  assert.deepEqual(bc.keywordsFromText("  "), []);
});

test("a sent advert's fate is described", () => {
  assert.equal(bc.survivalLabel(null, 0), "ещё не проверено");
  assert.equal(bc.survivalLabel(false, 1), "удалено");
  assert.equal(bc.survivalLabel(true, 1), "на месте");
  assert.match(bc.survivalLabel(true, 2), /дважды/);
});

test("progress counts everything that left the queue", () => {
  assert.equal(bc.runProgress({ total: 0, queued: 0 }), 0);
  assert.equal(bc.runProgress({ total: 4, queued: 3 }), 25);
  assert.equal(bc.runProgress({ total: 4, queued: 0 }), 100);
});
