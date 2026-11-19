import type { NewsFlow, NewsImageMode, NewsPostStatus, NewsSiteStatus } from "@/types/news";

export const DEFAULT_NEWS_FLOW: Omit<NewsFlow, "id"> = {
  name: "",
  enabled: false,
  topic: "",
  language: "ru",
  channel_id: null,
  approve_mode: "by_approve",
  posts_per_day: 3,
  window_start_hour: 9,
  window_end_hour: 22,
  timezone: "Europe/Moscow",
  min_interval_min: 60,
  min_sources: 1,
  min_relevance: 0.25,
  window_hours: 24,
  max_pending: 5,
  style_prompt: "",
  include_link: true,
  max_chars: 900,
  model: "",
  image_mode: "auto",
  use_emoji: true,
  use_hashtags: true,
  footer: "",
  comment_rate: 0,
  comment_prompt: "",
  source_ids: [],
  site_enabled: false,
  site_section: "",
  site_section_title: "",
  site_telegram_url: "",
  site_approve_mode: "by_approve",
  site_per_day: 5,
  site_min_sources: 2,
  site_prompt: "",
  last_generated_at: null,
  last_error: "",
};

export const NEWS_TIMEZONES = [
  "Europe/Moscow",
  "Europe/Kaliningrad",
  "Europe/Samara",
  "Asia/Yekaterinburg",
  "Asia/Novosibirsk",
  "Asia/Tomsk",
  "Asia/Vladivostok",
  "Europe/Kyiv",
  "Europe/London",
  "America/New_York",
  "UTC",
];

export const SITE_SECTION_RE = /^[a-z0-9][a-z0-9-]{0,39}$/;

function whole(value: unknown, min: number, max: number): boolean {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= min && value <= max;
}

// Mirrors the collector's validation so the form can explain a problem before sending it.
export function validateNewsFlow(flow: Omit<NewsFlow, "id"> | NewsFlow): string | null {
  if (!flow.name.trim()) return "Укажите название потока.";
  if (!whole(flow.posts_per_day, 1, 48)) return "Постов в день: целое число от 1 до 48.";
  if (!whole(flow.window_start_hour, 0, 23) || !whole(flow.window_end_hour, 1, 24) || flow.window_start_hour >= flow.window_end_hour)
    return "Часы публикации: начало меньше конца (0–24).";
  if (!whole(flow.min_interval_min, 0, 1440)) return "Минимальный интервал: 0–1440 минут.";
  if (!whole(flow.min_sources, 1, 20)) return "Минимум источников в сюжете: от 1 до 20.";
  if (typeof flow.min_relevance !== "number" || !(flow.min_relevance >= 0 && flow.min_relevance <= 1)) return "Релевантность теме: число от 0 до 1.";
  if (!whole(flow.window_hours, 1, 168)) return "Окно свежести: 1–168 часов.";
  if (!whole(flow.max_pending, 1, 50)) return "Лимит черновиков на ревью: 1–50.";
  if (!whole(flow.max_chars, 200, 3500)) return "Длина поста: 200–3500 символов.";
  if (flow.footer.length > 300) return "Подпись внизу: не длиннее 300 символов.";
  if (!whole(flow.comment_rate, 0, 100)) return "Комментарий админа: доля постов от 0 до 100 %.";
  if (flow.comment_prompt.trim().length > 1000) return "Голос админа: не длиннее 1000 символов.";
  if (/\s/.test(flow.model.trim())) return "Идентификатор модели не должен содержать пробелов.";
  const section = flow.site_section.trim().toLowerCase();
  if (section && !SITE_SECTION_RE.test(section)) return "Раздел сайта: 1–40 символов, латиница a–z, цифры и дефисы.";
  if (flow.site_section_title.trim().length > 80) return "Название раздела сайта: не длиннее 80 символов.";
  const tg = flow.site_telegram_url.trim();
  if (tg && (!tg.startsWith("https://t.me/") || tg.length > 200)) return "Ссылка на Telegram для сайта должна начинаться с https://t.me/.";
  if (!whole(flow.site_per_day, 1, 50)) return "Статей для сайта в день: от 1 до 50.";
  if (!whole(flow.site_min_sources, 1, 20)) return "Минимум изданий для статьи на сайте: от 1 до 20.";
  if (flow.site_prompt.trim().length > 2000) return "Пожелания к статьям сайта: не длиннее 2000 символов.";
  if (flow.site_enabled && (!section || !flow.site_section_title.trim())) return "Укажите раздел сайта и его название, прежде чем включать сайт.";
  if (flow.enabled && flow.channel_id == null && !flow.site_enabled) return "Выберите Telegram-канал или включите сайт, прежде чем включать поток.";
  if (flow.enabled && flow.source_ids.length === 0) return "Выберите хотя бы один источник, прежде чем включать поток.";
  return null;
}

export const POST_STATUS_LABEL: Record<NewsPostStatus, string> = {
  pending: "На ревью",
  approved: "В очереди",
  published: "Опубликован",
  failed: "Ошибка",
  rejected: "Отклонён",
  expired: "Просрочен",
};

export const POST_STATUS_STYLE: Record<NewsPostStatus, string> = {
  pending: "bg-amber-500/15 text-amber-300",
  approved: "bg-sky-500/15 text-sky-300",
  published: "bg-emerald-500/15 text-emerald-300",
  failed: "bg-red-500/15 text-red-300",
  rejected: "bg-slate-600/40 text-slate-300",
  expired: "bg-slate-600/40 text-slate-400",
};

// Why a flow is not producing posts, in the order an operator should fix it.
export function flowBlockers(flow: NewsFlow, llmReady: boolean): string[] {
  const out: string[] = [];
  if (!llmReady) out.push("Не настроены ключи LLM (OPENROUTER_API_KEY, при LLM_PROVIDER=anthropic ещё ANTHROPIC_API_KEY) — генерация остановлена.");
  if (flow.channel_id == null && !flow.site_enabled) out.push("Не выбран Telegram-канал и не включён сайт.");
  if (flow.source_ids.length === 0) out.push("Не выбраны источники.");
  if (!flow.enabled) out.push("Поток выключен.");
  return out;
}

export function relativeTime(iso: string | null, now = Date.now()): string {
  if (!iso) return "—";
  const ms = now - new Date(iso).getTime();
  if (!Number.isFinite(ms)) return "—";
  const s = Math.round(ms / 1000);
  if (s < 0) return "скоро";
  if (s < 60) return "только что";
  if (s < 3600) return `${Math.floor(s / 60)} мин назад`;
  if (s < 86400) return `${Math.floor(s / 3600)} ч назад`;
  return `${Math.floor(s / 86400)} дн назад`;
}

export const IMAGE_MODE_LABEL: Record<NewsImageMode, string> = {
  auto: "Авто: картинка из новости, иначе стоковое фото",
  article: "Только из самой новости",
  web: "Стоковое фото из интернета по теме",
  none: "Без картинки",
};

export type Inline = { text: string; bold?: boolean; italic?: boolean };
export type Block = { kind: "p" | "quote" | "bullet"; inlines: Inline[] };

// Light post markup: **bold**, __italic__, "- " bullets, "> " quotes. Mirrors the collector's renderer,
// so the panel preview shows what Telegram will show. Nothing is ever treated as HTML.
export function parseInlines(line: string): Inline[] {
  const out: Inline[] = [];
  for (const part of line.split(/(\*\*.+?\*\*|__.+?__)/)) {
    if (!part) continue;
    if (part.startsWith("**") && part.endsWith("**") && part.length > 4) out.push({ text: part.slice(2, -2), bold: true });
    else if (part.startsWith("__") && part.endsWith("__") && part.length > 4) out.push({ text: part.slice(2, -2), italic: true });
    else out.push({ text: part.replaceAll("**", "").replaceAll("__", "") });
  }
  return out;
}

export function parseMarkup(text: string): Block[] {
  const blocks: Block[] = [];
  for (const raw of text.replaceAll("\r\n", "\n").split("\n")) {
    const line = raw.trimEnd();
    const t = line.trimStart();
    if (t.startsWith("> ")) {
      const last = blocks[blocks.length - 1];
      const inlines = parseInlines(t.slice(2));
      if (last?.kind === "quote") last.inlines.push({ text: "\n" }, ...inlines);
      else blocks.push({ kind: "quote", inlines });
    } else if (t.startsWith("- ") || t.startsWith("* ") || t.startsWith("• ")) {
      blocks.push({ kind: "bullet", inlines: parseInlines(t.slice(2)) });
    } else if (t === "") {
      blocks.push({ kind: "p", inlines: [] });
    } else {
      blocks.push({ kind: "p", inlines: parseInlines(line) });
    }
  }
  return blocks;
}

// Site article helpers -------------------------------------------------------------------------

export const SITE_STATUS_LABEL: Record<NewsSiteStatus, string> = {
  draft: "На ревью",
  published: "На сайте",
  rejected: "Снята",
};

export const SITE_STATUS_STYLE: Record<NewsSiteStatus, string> = {
  draft: "bg-amber-500/15 text-amber-300",
  published: "bg-emerald-500/15 text-emerald-300",
  rejected: "bg-slate-600/40 text-slate-300",
};

// The collector cuts these, so the form warns before the text is silently shortened.
export const SITE_TITLE_MAX = 110;
export const SITE_DESCRIPTION_MAX = 170;

export type SiteBlock = Block | { kind: "heading"; inlines: Inline[] };

// Site body markup = post markup plus "## " subheadings (any "#" run is a subheading, as in the collector).
export function parseSiteMarkup(text: string): SiteBlock[] {
  const out: SiteBlock[] = [];
  let run: string[] = [];
  const flush = () => {
    if (run.length) out.push(...parseMarkup(run.join("\n")));
    run = [];
  };
  for (const line of text.replaceAll("\r\n", "\n").split("\n")) {
    const t = line.trim();
    if (t.startsWith("#")) {
      flush();
      const heading = t.replace(/^#+/, "").trim();
      if (heading) out.push({ kind: "heading", inlines: parseInlines(heading) });
    } else {
      run.push(line);
    }
  }
  flush();
  return out;
}

// Tags are edited as one comma-separated line; the collector trims, dedupes and keeps six.
export function parseSiteTags(line: string): string[] {
  const out: string[] = [];
  const seen = new Set<string>();
  for (const raw of line.split(/[,;\n]/)) {
    const tag = raw.trim().replace(/^#+/, "").replace(/\s+/g, " ").trim();
    const key = tag.toLowerCase();
    if (!tag || seen.has(key)) continue;
    seen.add(key);
    out.push(tag);
  }
  return out;
}

// Calendar helpers -----------------------------------------------------------------------------

// The moment a post sits at in the calendar: when it went out, else when it is queued to go out.
export function postWhen(p: { published_at: string | null; scheduled_at: string | null }): string | null {
  return p.published_at ?? p.scheduled_at;
}

export const CALENDAR_TONE: Record<NewsPostStatus, string> = {
  published: "border-emerald-700 bg-emerald-950/40",
  failed: "border-red-700 bg-red-950/40",
  approved: "border-indigo-700 bg-indigo-950/40",
  pending: "border-amber-700 bg-amber-950/40",
  rejected: "border-slate-700 bg-slate-800/60 opacity-60",
  expired: "border-slate-700 bg-slate-800/60 opacity-60",
};

// Public channels (@name) have post links of the form https://t.me/<name>/<message id>.
export function telegramPostURL(chatID: string, messageID: number | null): string | null {
  if (!messageID || !/^@[A-Za-z][A-Za-z0-9_]{3,31}$/.test(chatID)) return null;
  return `https://t.me/${chatID.slice(1)}/${messageID}`;
}
