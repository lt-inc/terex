"use client";
import { useCallback, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import NewsNav from "@/components/news/NewsNav";
import AdsNav from "@/components/news/AdsNav";
import { fetchAds } from "@/lib/news";
import { RUN_STATUS_LABEL, createBroadcastRun, fetchBroadcastChats, fetchBroadcastRuns, fetchUserbot, runProgress } from "@/lib/news-broadcast";
import { relativeTime } from "@/lib/news-flow";
import type { NewsAdPost } from "@/types/news";
import type { BroadcastChat, BroadcastRun, UserbotStatus } from "@/types/broadcast";

const input = "w-full rounded-lg border border-slate-600 bg-slate-700 px-3 py-2 text-sm";
const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

export default function RunsPage() {
  const router = useRouter();
  const [runs, setRuns] = useState<BroadcastRun[]>([]);
  const [ads, setAds] = useState<NewsAdPost[]>([]);
  const [chats, setChats] = useState<BroadcastChat[]>([]);
  const [bot, setBot] = useState<UserbotStatus | null>(null);
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState("");
  const [adIDs, setAdIDs] = useState<number[]>([]);
  const [allChats, setAllChats] = useState(true);
  const [chatIDs, setChatIDs] = useState<number[]>([]);
  const [delayMin, setDelayMin] = useState(45);
  const [delayMax, setDelayMax] = useState(120);
  const [paused, setPaused] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    const [r, a, c, u] = await Promise.allSettled([fetchBroadcastRuns(), fetchAds("active"), fetchBroadcastChats(), fetchUserbot()]);
    if (r.status === "fulfilled") setRuns(r.value ?? []);
    if (a.status === "fulfilled") setAds(a.value ?? []);
    if (c.status === "fulfilled") setChats(c.value ?? []);
    if (u.status === "fulfilled") setBot(u.value);
    setError(r.status === "rejected" ? msg(r.reason) : "");
  }, []);
  useEffect(() => {
    void load();
    const t = setInterval(() => void load(), 10_000);
    return () => clearInterval(t);
  }, [load]);

  const enabled = useMemo(() => chats.filter((c) => c.enabled), [chats]);
  const target = allChats ? enabled.length : chatIDs.filter((id) => enabled.some((c) => c.id === id)).length;
  const toggle = (list: number[], id: number) => (list.includes(id) ? list.filter((x) => x !== id) : [...list, id]);

  async function create() {
    setBusy(true);
    setError("");
    try {
      const run = await createBroadcastRun({ name, ad_ids: adIDs, chat_ids: allChats ? [] : chatIDs, delay_min: delayMin, delay_max: delayMax, paused });
      router.push(`/admin/news/ads/runs/${run.id}`);
    } catch (e) {
      setError(msg(e));
      setBusy(false);
    }
  }

  return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <h1 className="text-xl font-semibold">Рекламные проходы</h1>
      <NewsNav />
      <AdsNav />
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {bot && bot.state !== "ready" && (
        <p role="alert" className="rounded-lg border border-amber-600/50 bg-amber-500/10 p-3 text-sm text-amber-300">
          Юзербот не вошёл в аккаунт — проход создаст очередь, но отправлять начнёт только после входа. <Link href="/admin/news/ads/userbot" className="underline">Открыть</Link>
        </p>
      )}
      <div>
        <button type="button" className="rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500" onClick={() => setCreating((v) => !v)}>
          {creating ? "Скрыть форму" : "Новый проход"}
        </button>
      </div>

      {creating && (
        <section className="flex max-w-3xl flex-col gap-4 rounded-xl border border-slate-700 bg-slate-800/60 p-4">
          <label className="text-sm">
            <span className="mb-1 block text-slate-300">Название (необязательно)</span>
            <input className={input} value={name} onChange={(e) => setName(e.target.value)} placeholder="Например: весенний набор" />
          </label>
          <fieldset>
            <legend className="mb-1 text-sm text-slate-300">Рекламные посты прохода</legend>
            {ads.length === 0 && <p className="text-sm text-slate-400">Активных постов нет — <Link href="/admin/news/ads/new" className="text-sky-300 underline">создайте</Link>.</p>}
            <div className="flex flex-col gap-1">
              {ads.map((a) => (
                <label key={a.id} className="flex items-center gap-2 text-sm">
                  <input type="checkbox" checked={adIDs.includes(a.id)} onChange={() => setAdIDs(toggle(adIDs, a.id))} />
                  <span>{a.title}</span>
                  <span className="text-xs text-slate-500">→ {a.channel_title}</span>
                </label>
              ))}
            </div>
            {adIDs.length > 1 && <p className="mt-1 text-xs text-slate-500">Несколько постов раздаются чатам по очереди, поэтому результаты можно сравнить.</p>}
          </fieldset>
          <fieldset>
            <legend className="mb-1 text-sm text-slate-300">Чаты</legend>
            <label className="flex items-center gap-2 text-sm">
              <input type="checkbox" checked={allChats} onChange={(e) => setAllChats(e.target.checked)} />
              Все включённые ({enabled.length})
            </label>
            {!allChats && (
              <div className="mt-2 flex max-h-56 flex-col gap-1 overflow-y-auto rounded-lg border border-slate-700 p-2">
                {enabled.map((c) => (
                  <label key={c.id} className="flex items-center gap-2 text-sm">
                    <input type="checkbox" checked={chatIDs.includes(c.id)} onChange={() => setChatIDs(toggle(chatIDs, c.id))} />
                    {c.title || c.ref}
                  </label>
                ))}
              </div>
            )}
          </fieldset>
          <div className="grid gap-3 sm:grid-cols-2">
            <label className="text-sm">
              <span className="mb-1 block text-slate-300">Пауза между отправками: от, сек</span>
              <input type="number" min={5} max={3600} className={input} value={delayMin} onChange={(e) => setDelayMin(Number(e.target.value) || 0)} />
            </label>
            <label className="text-sm">
              <span className="mb-1 block text-slate-300">до, сек</span>
              <input type="number" min={5} max={3600} className={input} value={delayMax} onChange={(e) => setDelayMax(Number(e.target.value) || 0)} />
            </label>
          </div>
          <label className="flex items-center gap-2 text-sm">
            <input type="checkbox" checked={paused} onChange={(e) => setPaused(e.target.checked)} />
            Создать на паузе (запустить вручную)
          </label>
          <div className="flex items-center gap-3">
            <button
              type="button"
              className="rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40"
              disabled={busy || adIDs.length === 0 || target === 0 || delayMin < 5 || delayMax < delayMin}
              onClick={() => void create()}
            >
              {paused ? "Создать" : "Запустить"} · {target} чат.
            </button>
          </div>
        </section>
      )}

      <div className="flex flex-col gap-3">
        {runs.length === 0 && <p className="text-sm text-slate-400">Проходов пока не было.</p>}
        {runs.map((r) => (
          <Link key={r.id} href={`/admin/news/ads/runs/${r.id}`} className="rounded-xl border border-slate-700 bg-slate-800/60 p-4 hover:bg-slate-800">
            <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
              <span className="font-medium">Проход #{r.id}{r.name ? ` · ${r.name}` : ""}</span>
              <span className={`rounded px-2 py-0.5 text-xs ${r.status === "running" ? "bg-emerald-600/30 text-emerald-300" : r.status === "paused" ? "bg-amber-600/30 text-amber-300" : "bg-slate-700 text-slate-300"}`}>{RUN_STATUS_LABEL[r.status]}</span>
              <span className="text-xs text-slate-500">{relativeTime(r.created_at)}</span>
            </div>
            <div className="mt-2 h-1.5 overflow-hidden rounded bg-slate-700">
              <div className="h-full bg-indigo-500" style={{ width: `${runProgress(r)}%` }} />
            </div>
            <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-sm text-slate-300">
              <span>Отправлено {r.sent}/{r.total}</span>
              {r.failed > 0 && <span className="text-red-300">ошибок {r.failed}</span>}
              {r.skipped > 0 && <span className="text-slate-400">пропущено {r.skipped}</span>}
              {r.deleted > 0 && <span className="text-amber-300">удалено {r.deleted}</span>}
              <span>вступило <b className="text-white">{r.joins}</b> (осталось {r.active})</span>
            </div>
            <div className="mt-1 text-xs text-slate-500">
              Реклама: {r.ads.map((a) => `${a.title} → ${a.channel_title}`).join("; ") || "—"}
            </div>
          </Link>
        ))}
      </div>
    </div>
  );
}
