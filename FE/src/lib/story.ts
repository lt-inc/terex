import { request } from "./api";
import type { Story, StoryFlow, StoryStatus } from "@/types/story";

const base = "/story";

export const fetchStoryFlows = (signal?: AbortSignal) => request<StoryFlow[]>(`${base}/flows`, { signal });
export const fetchStories = (signal?: AbortSignal) => request<Story[]>(`${base}/stories`, { signal });
export const fetchStory = (id: string, signal?: AbortSignal) => request<Story>(`${base}/stories/${encodeURIComponent(id)}`, { signal });
export const createStory = (flowID: string, topic: string) =>
  request<Story>(`${base}/stories`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ flow_id: flowID, topic }),
  });
export interface StoryVideoLinks {
  video_url: string;
  credits_url: string;
}
export const fetchStoryVideo = (id: string, signal?: AbortSignal) =>
  request<StoryVideoLinks>(`${base}/stories/${encodeURIComponent(id)}/video`, { signal });
export const retryStory = (id: string) => request<{ status: string }>(`${base}/stories/${encodeURIComponent(id)}/retry`, { method: "POST" });

export const STATUS_LABEL: Record<StoryStatus, string> = {
  queued: "В очереди",
  running: "Идёт",
  rendered: "Видео готово",
  submitted: "Отправлено в Terex",
  skipped: "Пропущена",
  failed: "Ошибка",
};

export const STATUS_TONE: Record<StoryStatus, string> = {
  queued: "bg-slate-700 text-slate-200",
  running: "bg-indigo-600/30 text-indigo-200",
  rendered: "bg-emerald-600/25 text-emerald-200",
  submitted: "bg-emerald-600/25 text-emerald-200",
  skipped: "bg-amber-600/25 text-amber-200",
  failed: "bg-red-600/25 text-red-200",
};

export const STAGE_LABEL: Record<string, string> = {
  article: "читаю статью",
  script: "пишу сценарий",
  "fact-check": "проверяю факты",
  pictures: "подбираю картинки",
  render: "собираю видео",
  submit: "отправляю в Terex",
  done: "готово",
};

export const isActive = (s: StoryStatus) => s === "queued" || s === "running";

export const usd = (v: number) => `$${v.toFixed(v < 0.1 ? 3 : 2)}`;

export function seconds(v?: number): string {
  if (!v) return "—";
  return `${Math.floor(v / 60)}:${String(Math.round(v % 60)).padStart(2, "0")}`;
}
