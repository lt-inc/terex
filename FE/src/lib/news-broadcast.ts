import { request } from "./api";
import type {
  BroadcastChat,
  BroadcastCampaign,
  CampaignOverview,
  BroadcastImportResult,
  BroadcastRun,
  BroadcastRunDetail,
  BroadcastRunInput,
  ChatFinding,
  ChatSearchProfile,
  UserbotStatus,
  UserbotOverview,
} from "@/types/broadcast";

const base = "/news/broadcast";
const json = (method: string, data: unknown): RequestInit => ({ method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(data) });

export const fetchUserbot = (signal?: AbortSignal, slot = 1) => request<UserbotStatus>(`${base}/userbot?slot=${slot}`, { signal });
export const fetchUserbots = (signal?: AbortSignal) => request<UserbotOverview[]>(`${base}/userbot/overview`, { signal });
export const setUserbotProxy = (slot: number, proxy: string) => request<UserbotStatus>(`${base}/userbot/proxy?slot=${slot}`, json("PUT", { proxy }));
export const pauseUserbot = (slot: number, paused: boolean) => request<UserbotStatus>(base + "/userbot/participation?slot=" + slot, json("PUT", { paused }));
export const addUserbotSlot = (input: { paused?: boolean; proxy?: string; session?: string; phone?: string; expected_user_id?: number } = {}) =>
  request<{ slot: number }>(`${base}/userbot/slots`, json("POST", input));
export const userbotLogin = (phone: string, slot = 1) => request<UserbotStatus>(`${base}/userbot/login?slot=${slot}`, json("POST", { phone }));
export const userbotCode = (code: string, slot = 1) => request<UserbotStatus>(`${base}/userbot/code?slot=${slot}`, json("POST", { code }));
export const userbotPassword = (password: string, slot = 1) => request<UserbotStatus>(`${base}/userbot/password?slot=${slot}`, json("POST", { password }));
export const userbotLogout = (slot = 1) => request<UserbotStatus>(`${base}/userbot/logout?slot=${slot}`, json("POST", {}));

export const fetchBroadcastChats = (signal?: AbortSignal) => request<BroadcastChat[]>(`${base}/chats`, { signal });
export const fetchBlacklistedChats = () => request<BroadcastChat[]>(`${base}/chats?blacklisted=1`);
export const restoreBroadcastChat = (id: number) => request<{ ok: boolean }>(`${base}/chats/${id}/restore`, { method: "POST" });
export const createBroadcastChat = (chat: Partial<BroadcastChat>) => request<BroadcastChat>(`${base}/chats`, json("POST", chat));
export const updateBroadcastChat = (id: number, patch: Partial<BroadcastChat>) => request<BroadcastChat>(`${base}/chats/${id}`, json("PATCH", patch));
export const deleteBroadcastChat = (id: number) => request<{ ok: boolean }>(`${base}/chats/${id}`, { method: "DELETE" });
export const importBroadcastChats = (text: string, keywords: string[], cooldownHours: number, scope: { all_channels: boolean; channel_ids: number[] }) =>
  request<BroadcastImportResult>(`${base}/chats/import`, json("POST", { text, keywords, cooldown_hours: cooldownHours, ...scope }));
export const bulkBroadcastChats = (ids: number[], patch: { enabled?: boolean; all_channels?: boolean; add_channel_ids?: number[]; remove_channel_ids?: number[] }) =>
  request<{ updated: number }>(`${base}/chats/bulk`, json("POST", { chat_ids: ids, ...patch }));

export const fetchChatSearch = (id: number, signal?: AbortSignal) => request<ChatSearchProfile>(`${base}/search/${id}`, { signal });
export const saveChatSearch = (id: number, form: Pick<ChatSearchProfile, "phrases" | "language" | "enabled" | "interval_days">) =>
  request<ChatSearchProfile>(`${base}/search/${id}`, json("PUT", form));
export const queueChatSearch = (id: number) => request<ChatSearchProfile>(`${base}/search/${id}/run`, json("POST", {}));
export const fetchChatFindings = (id: number, offset: number, signal?: AbortSignal) =>
  request<{ items: ChatFinding[]; more: boolean }>(`${base}/search/${id}/findings?offset=${offset}`, { signal });
export const importChatFindings = (id: number, text: string) =>
  request<{ created: number }>(`${base}/search/${id}/import`, json("POST", { text }));
export const reviewChatFindings = (id: number, body: { ids: number[]; approve: boolean; channel_ids?: number[]; all_channels?: boolean; rules?: string; rules_url?: string }) =>
  request<{ ok: boolean }>(`${base}/search/${id}/review`, json("POST", body));

export const chatLink = (ref: string) => ref.startsWith("@") ? `https://t.me/${ref.slice(1)}` : ref;
export const chatMatches = (chat: BroadcastChat, query: string) => `${chat.title} ${chat.ref}`.toLowerCase().includes(query.trim().toLowerCase());
export const chatEligible = (chat: BroadcastChat, channel: number) => channel > 0 && chat.enabled && (chat.all_channels || chat.channel_ids?.includes(channel));
export const toggleID = (ids: number[], id: number) => ids.includes(id) ? ids.filter((v) => v !== id) : [...ids, id];

export const fetchCampaign = (id: number, signal?: AbortSignal) => request<CampaignOverview>(`${base}/campaigns/${id}`, { signal });
export const saveCampaign = (input: BroadcastCampaign) =>
  request<CampaignOverview>(`${base}/campaigns/${input.channel_id}`, json("PUT", input));

export const pauseAllRuns = () => request<{updated: number}>(base + "/runs/pause-all", { method: "POST" });
export const fetchBroadcastRuns = (signal?: AbortSignal) => request<BroadcastRun[]>(`${base}/runs`, { signal });
export const fetchBroadcastRun = (id: number, signal?: AbortSignal) => request<BroadcastRunDetail>(`${base}/runs/${id}`, { signal });
export const createBroadcastRun = (input: BroadcastRunInput) => request<BroadcastRun>(`${base}/runs`, json("POST", input));
export type BroadcastRunAction = "pause" | "resume" | "cancel" | "retry" | "stop-repeat" | "include-new-chats" | "fixed-recipients";

export const controlBroadcastRun = (id: number, action: BroadcastRunAction) =>
  request<BroadcastRun>(`${base}/runs/${id}/${action}`, json("POST", {}));

// ---- display helpers ----

export const RUN_STATUS_LABEL: Record<string, string> = {
  running: "Идёт",
  paused: "Пауза",
  done: "Завершён",
  cancelled: "Отменён",
};

export const SEND_STATUS_LABEL: Record<string, string> = {
  queued: "В очереди",
  sending: "Отправляется",
  awaiting_join: "Ждёт одобрения вступления",
  sent: "Отправлено",
  failed: "Ошибка",
  skipped: "Пропущено",
};

export const USERBOT_STATE_LABEL: Record<string, string> = {
  disabled: "Не настроен",
  connecting: "Подключается к Telegram…",
  need_login: "Нужен вход",
  code_sent: "Ждём код из Telegram",
  need_password: "Нужен пароль двухфакторной защиты",
  ready: "Работает",
};

// keywordsFromText turns "a, b ; c" into a clean list (same separators the form accepts).
export function keywordsFromText(text: string): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const part of text.split(/[,;\n]/)) {
    const k = part.trim().replace(/\s+/g, " ");
    if (k && !seen.has(k.toLowerCase())) {
      seen.add(k.toLowerCase());
      out.push(k);
    }
  }
  return out;
}

// survivalLabel says whether a sent advert is still in the chat.
export function survivalLabel(survived: boolean | null, checks: number): string {
  if (survived === false) return "удалено";
  if (survived === true) return checks > 1 ? "на месте (проверено дважды)" : "на месте";
  return "ещё не проверено";
}

// runProgress is "done of total" for the progress bar.
export function runProgress(r: { total: number; queued: number; awaiting_join?: number }): number {
  return r.total === 0 ? 0 : Math.round(((r.total - r.queued - (r.awaiting_join ?? 0)) / r.total) * 100);
}
