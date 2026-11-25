import { request } from "./api";
import type {
  BroadcastChat,
  BroadcastImportResult,
  BroadcastRun,
  BroadcastRunDetail,
  BroadcastRunInput,
  UserbotStatus,
} from "@/types/broadcast";

const base = "/news/broadcast";
const json = (method: string, data: unknown): RequestInit => ({ method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(data) });

export const fetchUserbot = (signal?: AbortSignal) => request<UserbotStatus>(`${base}/userbot`, { signal });
export const userbotLogin = (phone: string) => request<UserbotStatus>(`${base}/userbot/login`, json("POST", { phone }));
export const userbotCode = (code: string) => request<UserbotStatus>(`${base}/userbot/code`, json("POST", { code }));
export const userbotPassword = (password: string) => request<UserbotStatus>(`${base}/userbot/password`, json("POST", { password }));
export const userbotLogout = () => request<UserbotStatus>(`${base}/userbot/logout`, json("POST", {}));

export const fetchBroadcastChats = (signal?: AbortSignal) => request<BroadcastChat[]>(`${base}/chats`, { signal });
export const createBroadcastChat = (chat: Partial<BroadcastChat>) => request<BroadcastChat>(`${base}/chats`, json("POST", chat));
export const updateBroadcastChat = (id: number, patch: Partial<BroadcastChat>) => request<BroadcastChat>(`${base}/chats/${id}`, json("PATCH", patch));
export const deleteBroadcastChat = (id: number) => request<{ ok: boolean }>(`${base}/chats/${id}`, { method: "DELETE" });
export const importBroadcastChats = (text: string, keywords: string[], cooldownHours: number) =>
  request<BroadcastImportResult>(`${base}/chats/import`, json("POST", { text, keywords, cooldown_hours: cooldownHours }));

export const fetchBroadcastRuns = (signal?: AbortSignal) => request<BroadcastRun[]>(`${base}/runs`, { signal });
export const fetchBroadcastRun = (id: number, signal?: AbortSignal) => request<BroadcastRunDetail>(`${base}/runs/${id}`, { signal });
export const createBroadcastRun = (input: BroadcastRunInput) => request<BroadcastRun>(`${base}/runs`, json("POST", input));
export const controlBroadcastRun = (id: number, action: "pause" | "resume" | "cancel" | "retry") =>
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
export function runProgress(r: { total: number; queued: number }): number {
  return r.total === 0 ? 0 : Math.round(((r.total - r.queued) / r.total) * 100);
}
