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
  new Function("exports", "require", source)(exports, () => ({}));
  return exports;
}
const ads = load("lib/news-ads.ts");

test("Telegram HTML is parsed into a safe tree", () => {
  const { nodes, error } = ads.parseTelegramHTML('Кто? <tg-spoiler>Он</tg-spoiler> → <a href="https://t.me/x/1">читать &amp; смотреть</a>');
  assert.equal(error, null);
  assert.equal(nodes[0], "Кто? ");
  assert.equal(nodes[1].tag, "spoiler");
  assert.equal(nodes[3].tag, "a");
  assert.equal(nodes[3].href, "https://t.me/x/1");
  assert.equal(nodes[3].children[0], "читать & смотреть");
});

test("markup Telegram rejects is reported", () => {
  for (const bad of ["<b>open", "<b>x</i>", "<div>x</div>", "a < b", "Tom & Jerry", '<a href="javascript:alert(1)">x</a>', '<span class="x">y</span>']) {
    assert.ok(ads.parseTelegramHTML(bad).error, bad);
  }
});

test("visible length ignores tags and decodes entities", () => {
  assert.equal(ads.visibleLength("<b>ab</b> &amp; 🔥"), 6);
});

test("template validation mirrors the collector", () => {
  assert.equal(ads.validateAdTemplate(ads.AD_TEMPLATE_EXAMPLE), null);
  assert.match(ads.validateAdTemplate("{{url}}"), /внутри/);
  assert.match(ads.validateAdTemplate("{{price}}"), /Неизвестная/);
  assert.ok(ads.validateAdTemplate("{{#news}}a{{/news}}{{#news}}b{{/news}}"));
  assert.ok(ads.validateAdTemplate(""));
});

test("local render repeats the news block and escapes data", () => {
  const out = ads.renderAdLocal(ads.AD_TEMPLATE_EXAMPLE, {
    invite: "https://t.me/+a&b",
    channel: "A & B",
    items: [
      { url: "https://t.me/c/1", text: "first" },
      { url: "https://t.me/c/2", text: "<b>second</b>" },
    ],
  });
  assert.match(out, /1️⃣ <a href="https:\/\/t.me\/c\/1">first<\/a>\n2️⃣ <a href="https:\/\/t.me\/c\/2"><b>second<\/b><\/a>/);
  assert.match(out, /href="https:\/\/t.me\/\+a&amp;b">ПОДПИСАТЬСЯ НА «A &amp; B»/);
  assert.equal(ads.parseTelegramHTML(out).error, null);
});

test("retention is a rounded share of joins still subscribed", () => {
  assert.equal(ads.retention(0, 0), "—");
  assert.equal(ads.retention(3, 2), "67%");
});
