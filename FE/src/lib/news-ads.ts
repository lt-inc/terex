// Advertising posts: Telegram HTML helpers shared by the template editor and the advert pages.
// The preview never uses innerHTML: the text is parsed into a small tree that React renders.

export type TgNode = string | { tag: TgTag; href?: string; children: TgNode[] };
export type TgTag = "b" | "i" | "u" | "s" | "a" | "code" | "pre" | "blockquote" | "spoiler";

const TAG_ALIAS: Record<string, TgTag> = {
  b: "b",
  strong: "b",
  i: "i",
  em: "i",
  u: "u",
  ins: "u",
  s: "s",
  strike: "s",
  del: "s",
  a: "a",
  code: "code",
  pre: "pre",
  blockquote: "blockquote",
  "tg-spoiler": "spoiler",
  span: "spoiler",
};

const TAG_RE = /^<(\/?)([a-z][a-z0-9-]*)((?:\s+[a-z-]+(?:="[^"<>]*")?)*)\s*>/;
const ATTR_RE = /\s+([a-z-]+)(?:="([^"<>]*)")?/g;
const ENTITY_RE = /^&(?:lt|gt|amp|quot|#[0-9]{1,7}|#x[0-9a-fA-F]{1,6});/;

export function decodeEntities(s: string): string {
  return s.replace(/&(lt|gt|amp|quot|#[0-9]{1,7}|#x[0-9a-fA-F]{1,6});/g, (_, e: string) => {
    if (e === "lt") return "<";
    if (e === "gt") return ">";
    if (e === "amp") return "&";
    if (e === "quot") return '"';
    const code = e.startsWith("#x") ? parseInt(e.slice(2), 16) : parseInt(e.slice(1), 10);
    try {
      return String.fromCodePoint(code);
    } catch {
      return "";
    }
  });
}

export function escapeHTML(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
}

function attrs(raw: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const m of raw.matchAll(ATTR_RE)) out[m[1]] = m[2] ?? "";
  return out;
}

function safeHref(href: string): string | null {
  const h = decodeEntities(href).trim();
  if (/^\{\{\s*(invite|url)\s*\}\}$/.test(h)) return h;
  if (/^https?:\/\/[^\s]+$/i.test(h) || /^tg:\/\//i.test(h)) return h;
  return null;
}

// parseTelegramHTML builds the node tree or reports the first problem (the same rules the collector checks).
export function parseTelegramHTML(html: string): { nodes: TgNode[]; error: string | null } {
  const root: { children: TgNode[] } = { children: [] };
  const stack: { name: string; node: { children: TgNode[] } }[] = [{ name: "", node: root }];
  let text = "";
  const flush = () => {
    if (text) stack[stack.length - 1].node.children.push(decodeEntities(text));
    text = "";
  };
  let i = 0;
  while (i < html.length) {
    const c = html[i];
    if (c === "<") {
      const m = TAG_RE.exec(html.slice(i));
      if (!m) return { nodes: root.children, error: `Лишний символ «<» — для знака пишите &lt;` };
      const [whole, closing, name, rawAttrs] = m;
      const tag = TAG_ALIAS[name];
      if (!tag) return { nodes: root.children, error: `Тег <${name}> Telegram не поддерживает` };
      flush();
      if (closing) {
        if (stack.length < 2 || stack[stack.length - 1].name !== name)
          return { nodes: root.children, error: `Закрывающий тег </${name}> не соответствует открытому` };
        stack.pop();
      } else {
        const a = attrs(rawAttrs);
        let href: string | undefined;
        if (tag === "a") {
          const ok = a.href !== undefined && Object.keys(a).length === 1 ? safeHref(a.href) : null;
          if (!ok) return { nodes: root.children, error: "Ссылка должна быть <a href=\"https://…\"> без других атрибутов" };
          href = ok;
        } else if (name === "span" && !(Object.keys(a).length === 1 && a.class === "tg-spoiler")) {
          return { nodes: root.children, error: 'Поддерживается только <span class="tg-spoiler">' };
        }
        const node = { tag, href, children: [] as TgNode[] };
        stack[stack.length - 1].node.children.push(node);
        stack.push({ name, node });
      }
      i += whole.length;
    } else if (c === ">") {
      return { nodes: root.children, error: "Лишний символ «>» — для знака пишите &gt;" };
    } else if (c === "&") {
      const m = ENTITY_RE.exec(html.slice(i));
      if (!m) return { nodes: root.children, error: "Символ «&» нужно писать как &amp;" };
      text += m[0];
      i += m[0].length;
    } else {
      text += c;
      i++;
    }
  }
  flush();
  if (stack.length > 1) return { nodes: root.children, error: `Тег <${stack[stack.length - 1].name}> не закрыт` };
  return { nodes: root.children, error: null };
}

// visibleLength counts what Telegram counts: characters without markup, entities decoded.
export function visibleLength(html: string): number {
  return Array.from(decodeEntities(html.replace(/<[^>]*>/g, ""))).length;
}

export const CAPTION_LIMIT = 1024;
export const MESSAGE_LIMIT = 4096;

const PLACEHOLDER_RE = /\{\{\s*([#/]?[a-z]+)\s*\}\}/g;
const NEWS_FIELDS = new Set(["n", "num", "url", "text"]);

// validateAdTemplate mirrors the collector: one news block, known placeholders, valid Telegram HTML.
export function validateAdTemplate(body: string): string | null {
  if (!body.trim()) return "Текст шаблона пуст";
  const opens = body.split("{{#news}}").length - 1;
  const closes = body.split("{{/news}}").length - 1;
  if (opens > 1 || opens !== closes) return "Допустим один блок {{#news}}…{{/news}}";
  if (opens === 1 && body.indexOf("{{/news}}") < body.indexOf("{{#news}}")) return "{{/news}} стоит раньше {{#news}}";
  let inside = false;
  for (const m of body.matchAll(PLACEHOLDER_RE)) {
    const p = m[1];
    if (p === "#news") inside = true;
    else if (p === "/news") inside = false;
    else if (NEWS_FIELDS.has(p)) {
      if (!inside) return `{{${p}}} работает только внутри {{#news}}…{{/news}}`;
    } else if (p !== "invite" && p !== "channel") return `Неизвестная подстановка {{${p}}}`;
  }
  const sample = body.replace(PLACEHOLDER_RE, (_, p: string) => (p === "invite" || p === "url" ? "https://t.me/x" : p.startsWith("#") || p.startsWith("/") ? "" : "x"));
  return parseTelegramHTML(sample).error;
}

export const AD_PLACEHOLDERS: [string, string][] = [
  ["{{invite}}", "пригласительная ссылка этого поста (считает вступления)"],
  ["{{channel}}", "название канала"],
  ["{{#news}} … {{/news}}", "блок повторяется для каждой новости"],
  ["{{num}}", "номер-эмодзи 1️⃣ 2️⃣ … (внутри блока)"],
  ["{{n}}", "номер цифрой (внутри блока)"],
  ["{{url}}", "ссылка на пост канала (внутри блока)"],
  ["{{text}}", "заголовок или тизер новости (внутри блока)"],
];

export const AD_TEMPLATE_EXAMPLE = `🔥 <b>Только за эту неделю:</b>{{#news}}
{{num}} <a href="{{url}}">{{text}}</a>{{/news}}

👉 <a href="{{invite}}">ПОДПИСАТЬСЯ НА «{{channel}}»</a>`;

// conversion is joins that are still subscribed, as a whole percentage.
export function retention(joins: number, active: number): string {
  if (joins <= 0) return "—";
  return `${Math.round((active / joins) * 100)}%`;
}

const NUMBER_EMOJI = ["0️⃣", "1️⃣", "2️⃣", "3️⃣", "4️⃣", "5️⃣", "6️⃣", "7️⃣", "8️⃣", "9️⃣", "🔟"];

// renderAdLocal fills a template in the browser for the editor preview; the collector renders the real text.
export function renderAdLocal(body: string, data: { invite: string; channel: string; items: { url: string; text: string }[] }): string {
  let out = body;
  const start = out.indexOf("{{#news}}");
  const end = out.indexOf("{{/news}}");
  if (start >= 0 && end > start) {
    const inner = out.slice(start + "{{#news}}".length, end);
    const block = data.items
      .map((it, k) =>
        inner.replace(PLACEHOLDER_RE, (m, p: string) =>
          p === "n" ? String(k + 1) : p === "num" ? (NUMBER_EMOJI[k + 1] ?? String(k + 1)) : p === "url" ? escapeHTML(it.url) : p === "text" ? it.text : m,
        ),
      )
      .join("");
    out = out.slice(0, start) + block + out.slice(end + "{{/news}}".length);
  }
  return out
    .replace(PLACEHOLDER_RE, (m, p: string) => (p === "invite" ? escapeHTML(data.invite) : p === "channel" ? escapeHTML(data.channel) : m))
    .trim();
}

export const SAMPLE_NEWS = [
  { url: "https://t.me/channel/1", text: "Первая свежая новость канала" },
  { url: "https://t.me/channel/2", text: "Вторая новость — с <b>акцентом</b>" },
  { url: "https://t.me/channel/3", text: "Кто это сделал? <tg-spoiler>Ответ под спойлером</tg-spoiler>" },
  { url: "https://t.me/channel/4", text: "Четвёртая новость" },
  { url: "https://t.me/channel/5", text: "Пятая новость" },
];

// readFileBase64 returns the file's bytes as base64 without the data: prefix.
export function readFileBase64(file: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result).replace(/^data:[^,]*,/, ""));
    reader.onerror = () => reject(new Error("Не удалось прочитать файл"));
    reader.readAsDataURL(file);
  });
}
