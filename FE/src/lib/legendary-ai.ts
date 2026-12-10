import { request } from "./api";
import type { LAIApiLimits, LAIAudioModel, LAIMedia, LAIVideoModel, LAIDocuments, LAIKeyState, LAIKeyStatus, LAIPreset, LAISearch, LAISettings, LAISettingsResponse, LAISpend, LAISpendRow } from "@/types/legendary-ai";

const json = (method: string, data: unknown): RequestInit => ({ method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(data) });

export const fetchLAISettings = () => request<LAISettingsResponse>("/legendary-ai/settings");
export const saveLAISettings = (s: LAISettings) => request<{ settings: LAISettings }>("/legendary-ai/settings", json("PUT", s));
export const fetchLAIKeyStatus = () => request<LAIKeyStatus>("/legendary-ai/openrouter");
export const saveLAIKey = (key: string) => request<{ openrouter: LAIKeyState }>("/legendary-ai/openrouter/key", json("PUT", { key }));
export const deleteLAIKey = () => request<{ openrouter: LAIKeyState }>("/legendary-ai/openrouter/key", { method: "DELETE" });
export const fetchLAISpend = (days: number) => request<LAISpend>(`/legendary-ai/spend?days=${days}`);

export const fetchLAISearch = () => request<{ search: LAISearch; defaults: LAISearch }>("/legendary-ai/search");
export const saveLAISearch = (v: LAISearch) => request<{ search: LAISearch }>("/legendary-ai/search", json("PUT", v));
export const fetchLAIDocuments = () => request<{ documents: LAIDocuments; defaults: LAIDocuments }>("/legendary-ai/documents");
export const saveLAIDocuments = (v: LAIDocuments) => request<{ documents: LAIDocuments }>("/legendary-ai/documents", json("PUT", v));
export const fetchLAIApiLimits = () => request<{ api_limits: LAIApiLimits; defaults: LAIApiLimits }>("/legendary-ai/api-limits");
export const saveLAIApiLimits = (v: LAIApiLimits) => request<{ api_limits: LAIApiLimits }>("/legendary-ai/api-limits", json("PUT", v));
export const fetchLAIMedia = () => request<{ media: LAIMedia; defaults: LAIMedia }>("/legendary-ai/media");
export const saveLAIMedia = (v: LAIMedia) => request<{ media: LAIMedia }>("/legendary-ai/media", json("PUT", v));
export const fetchLAIMediaModels = () => request<{ video: LAIVideoModel[]; audio: LAIAudioModel[] }>("/legendary-ai/media/models");
export const fetchLAIPresets = () => request<{ presets: LAIPreset[]; defaults: LAIPreset[] }>("/legendary-ai/presets");
export const saveLAIPresets = (presets: LAIPreset[]) => request<{ presets: LAIPreset[] }>("/legendary-ai/presets", json("PUT", { presets }));

/** Balances and charges are stored in millicredits (1 credit = 1000). */
export const credits = (milli: number) => (milli / 1000).toLocaleString("ru-RU", { maximumFractionDigits: 2 });
export const usd = (v: number | null | undefined) => (v == null ? "—" : `$${v.toFixed(v < 1 ? 4 : 2)}`);

export interface Margin {
  costCredits: number; // what OpenRouter charged us, expressed in credits at the current rate
  chargedCredits: number;
  marginCredits: number;
  marginPct: number | null;
}

/** Margin in credits: what customers paid minus what the calls cost us at `creditsPerUSD`. */
export function margin(upstreamUSD: number, chargedMilli: number, creditsPerUSD: number): Margin {
  const costCredits = upstreamUSD * creditsPerUSD;
  const chargedCredits = chargedMilli / 1000;
  const marginCredits = chargedCredits - costCredits;
  return { costCredits, chargedCredits, marginCredits, marginPct: chargedCredits > 0 ? (marginCredits / chargedCredits) * 100 : null };
}

export function byModel(rows: LAISpendRow[] | null) {
  const map = new Map<string, LAISpendRow>();
  for (const r of rows ?? []) {
    const t = map.get(r.model) ?? { day: "", model: r.model, requests: 0, input_tokens: 0, output_tokens: 0, upstream_usd: 0, charged_milli: 0 };
    t.requests += r.requests; t.input_tokens += r.input_tokens; t.output_tokens += r.output_tokens;
    t.upstream_usd += r.upstream_usd; t.charged_milli += r.charged_milli;
    map.set(r.model, t);
  }
  return [...map.values()].sort((a, b) => b.upstream_usd - a.upstream_usd);
}

export function byDay(rows: LAISpendRow[] | null) {
  const map = new Map<string, LAISpendRow>();
  for (const r of rows ?? []) {
    const day = r.day.slice(0, 10);
    const t = map.get(day) ?? { day, model: "", requests: 0, input_tokens: 0, output_tokens: 0, upstream_usd: 0, charged_milli: 0 };
    t.requests += r.requests; t.upstream_usd += r.upstream_usd; t.charged_milli += r.charged_milli;
    map.set(day, t);
  }
  return [...map.values()].sort((a, b) => b.day.localeCompare(a.day));
}

/** Moves an item inside the list of one kind, keeping the other kind where it was. */
export function movePreset(list: LAIPreset[], index: number, delta: -1 | 1): LAIPreset[] {
  const kind = list[index]?.kind;
  if (!kind) return list;
  let j = index + delta;
  while (j >= 0 && j < list.length && list[j].kind !== kind) j += delta;
  if (j < 0 || j >= list.length) return list;
  const next = [...list];
  [next[index], next[j]] = [next[j], next[index]];
  return next;
}


/** Moves an id inside a list, like a reorder button; out-of-range moves leave the list as it was. */
export function moveId(list: string[], index: number, delta: -1 | 1): string[] {
  const j = index + delta;
  if (index < 0 || index >= list.length || j < 0 || j >= list.length) return list;
  const next = [...list];
  [next[index], next[j]] = [next[j], next[index]];
  return next;
}

export interface PickerItem {
  id: string;
  name: string;
  badges: string[]; // what the model is for: "🎬 видео", "🎵 музыка", ...
  detail: string; // one line under the name: limits, price, description
}

const dollars = (v: number) => (v < 0.01 ? v.toPrecision(2) : v.toFixed(2));

/** A video model as a picker row: what it does, what it accepts and what a second costs. */
export function videoItem(m: LAIVideoModel): PickerItem {
  const badges = ["🎬 видео"];
  if (m.first_frame) badges.push("🖼 фото → видео");
  if (m.audio) badges.push("🔊 со звуком");
  const parts = [];
  if (m.per_second_usd > 0) parts.push(`$${dollars(m.per_second_usd)}/с`);
  if (m.durations?.length) parts.push(`${m.durations.join(", ")} с`);
  if (m.aspect_ratios?.length) parts.push(m.aspect_ratios.join(", "));
  return { id: m.id, name: m.name || m.id, badges, detail: parts.join(" · ") };
}

/** An audio model as a picker row: music or speech/sound, with its price and what OpenRouter says about it. */
export function audioItem(m: LAIAudioModel): PickerItem {
  const price = [];
  if (m.prices?.request) price.push(`$${dollars(m.prices.request)} за запрос`);
  if (m.prices?.prompt) price.push(`вход $${dollars(m.prices.prompt * 1e6)}/1M`);
  if (m.prices?.completion) price.push(`выход $${dollars(m.prices.completion * 1e6)}/1M`);
  return {
    id: m.id, name: m.name || m.id,
    badges: [m.kind === "music" ? "🎵 музыка" : "🔊 речь и звук"],
    detail: [...price, m.description].filter(Boolean).join(" · "),
  };
}

/** Rows that match what was typed (name, id, badge or detail), the ones already chosen left out. */
export function filterItems(items: PickerItem[], query: string, chosen: string[], limit = 40): PickerItem[] {
  const q = query.trim().toLowerCase();
  return items
    .filter((it) => !chosen.includes(it.id))
    .filter((it) => !q || `${it.name} ${it.id} ${it.badges.join(" ")} ${it.detail}`.toLowerCase().includes(q))
    .slice(0, limit);
}
