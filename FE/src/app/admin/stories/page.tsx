"use client";
import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import FlowEditor from "@/components/story/FlowEditor";
import StatusBadge from "@/components/story/StatusBadge";
import { fetchAccountsList } from "@/lib/api";
import { createStory, emptyFlow, fetchStories, fetchStoryFlows, isActive, retryStory, seconds, usd } from "@/lib/story";
import { relativeTime } from "@/lib/news-flow";
import type { AccountRecord } from "@/types";
import type { Story, StoryFlow } from "@/types/story";

const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
const button = "rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600 disabled:opacity-40";
const input = "rounded-lg border border-slate-600 bg-slate-900 px-3 py-2 text-sm text-slate-100 placeholder:text-slate-500";

export default function StoriesPage() {
  const [stories, setStories] = useState<Story[]>([]);
  const [flows, setFlows] = useState<StoryFlow[]>([]);
  const [flowID, setFlowID] = useState("");
  const [topic, setTopic] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [editing, setEditing] = useState<StoryFlow | null>(null);
  const [accounts, setAccounts] = useState<AccountRecord[]>([]);
  const accountName = (id: number) => accounts.find((a) => a.id === id)?.name ?? `#${id}`;

  const load = useCallback(async () => {
    const [s, f] = await Promise.allSettled([fetchStories(), fetchStoryFlows()]);
    if (s.status === "fulfilled") setStories(s.value ?? []);
    if (f.status === "fulfilled") {
      setFlows(f.value ?? []);
      setFlowID((cur) => cur || f.value?.[0]?.id || "");
    }
    setError([s, f].flatMap((r) => (r.status === "rejected" ? [msg(r.reason)] : [])).join(" · "));
  }, []);

  useEffect(() => {
    void load();
  }, [load]);
  useEffect(() => {
    fetchAccountsList().then(setAccounts, () => setAccounts([]));
  }, []);

  // Poll while something is being made.
  const working = stories.some((s) => isActive(s.status));
  useEffect(() => {
    if (!working) return;
    const t = setInterval(() => void load(), 4000);
    return () => clearInterval(t);
  }, [working, load]);

  async function start(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const s = await createStory(flowID, topic.trim());
      setNotice(`Запущено: ${s.topic}`);
      setTopic("");
      await load();
    } catch (err) {
      setError(msg(err));
    } finally {
      setBusy(false);
    }
  }

  async function retry(id: string) {
    setError("");
    try {
      await retryStory(id);
      await load();
    } catch (err) {
      setError(msg(err));
    }
  }

  return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">Истории</h1>
        <button type="button" className={button} onClick={() => void load()}>Обновить</button>
        {working && <span className="text-xs text-slate-400">идёт работа, список обновляется сам</span>}
      </div>
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {notice && <p role="status" className="text-sm text-emerald-400">{notice}</p>}

      <form onSubmit={start} className="flex flex-wrap items-end gap-3 rounded-xl border border-slate-700 bg-slate-800 p-4">
        <label className="flex flex-col gap-1 text-xs text-slate-400">
          Поток
          <select className={input} value={flowID} onChange={(e) => setFlowID(e.target.value)} required>
            {flows.length === 0 && <option value="">нет потоков</option>}
            {flows.map((f) => (
              <option key={f.id} value={f.id}>{f.name}{f.enabled ? "" : " (выключен)"}</option>
            ))}
          </select>
        </label>
        <label className="flex min-w-64 flex-1 flex-col gap-1 text-xs text-slate-400">
          Статья Википедии или запрос
          <input className={input} value={topic} onChange={(e) => setTopic(e.target.value)} placeholder="Белорусская операция (1944) или «первый полёт человека в космос». Пусто — поток выберет сам" />
        </label>
        <button type="submit" disabled={busy || !flowID} className="rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40">
          {busy ? "Запускаю…" : "Сделать ролик"}
        </button>
      </form>

      <section className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-3">
          <h2 className="text-lg font-semibold">Потоки</h2>
          <span className="text-xs text-slate-400">сами подбирают темы и публикуют ролики на выбранные каналы</span>
          {!editing && (
            <button type="button" className={`${button} ml-auto`} onClick={() => setEditing(emptyFlow())}>+ Новый поток</button>
          )}
        </div>
        {editing && (
          <FlowEditor key={editing.id || "new"} flow={editing} accounts={accounts}
            onCancel={() => setEditing(null)}
            onSaved={(f) => {
              setFlows((prev) => (prev.some((x) => x.id === f.id) ? prev.map((x) => (x.id === f.id ? f : x)) : [...prev, f]));
              setEditing(null);
              setNotice(`Поток «${f.name}» сохранён`);
            }}
            onDeleted={(id) => {
              setFlows((prev) => prev.filter((x) => x.id !== id));
              setEditing(null);
            }} />
        )}
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {flows.map((f) => (
            <button key={f.id} type="button" onClick={() => setEditing(f)}
              className="rounded-xl border border-slate-700 bg-slate-800 p-3 text-left text-sm text-slate-300 hover:border-indigo-600">
              <div className="flex items-center gap-2">
                <span className="font-medium text-slate-100">{f.name}</span>
                <span className={`rounded-full px-2 py-0.5 text-xs ${f.enabled ? "bg-emerald-600/25 text-emerald-200" : "bg-slate-700 text-slate-400"}`}>{f.enabled ? "включён" : "выключен"}</span>
              </div>
              <p className="mt-1 text-xs text-slate-400">
                {f.language.toUpperCase()} · до {f.daily_limit} в сутки · {f.approve_mode === "auto_approve" ? "автопубликация" : "с одобрением"} ·{" "}
                {f.account_ids?.length ? `каналы: ${f.account_ids.map(accountName).join(", ")}` : "без каналов, видео остаётся в хранилище"}
              </p>
              <p className="mt-1 truncate text-xs text-slate-500">{flowSource(f)}</p>
            </button>
          ))}
          {flows.length === 0 && !editing && <p className="text-sm text-slate-500">Потоков нет. Создайте первый.</p>}
        </div>
      </section>

      <div className="overflow-x-auto rounded-xl border border-slate-700">
        <table className="w-full min-w-[760px] text-left text-sm">
          <thead className="bg-slate-800 text-xs uppercase tracking-wide text-slate-400">
            <tr>
              <th className="px-3 py-2">Тема</th>
              <th className="px-3 py-2">Поток</th>
              <th className="px-3 py-2">Статус</th>
              <th className="px-3 py-2">Длина</th>
              <th className="px-3 py-2">Стоимость</th>
              <th className="px-3 py-2">Создана</th>
              <th className="px-3 py-2" />
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-700/70">
            {stories.length === 0 && (
              <tr><td colSpan={7} className="px-3 py-8 text-center text-slate-500">Историй пока нет. Запустите первую выше.</td></tr>
            )}
            {stories.map((s) => (
              <tr key={s.id} className="hover:bg-slate-800/60">
                <td className="max-w-xs px-3 py-2">
                  <Link href={`/admin/stories/${encodeURIComponent(s.id)}`} className="text-indigo-300 hover:underline">{s.topic}</Link>
                  {(s.status === "failed" || s.status === "skipped") && s.error && <p className="mt-0.5 truncate text-xs text-slate-400" title={s.error}>{s.error}</p>}
                </td>
                <td className="px-3 py-2 text-slate-400">{s.flow_id}</td>
                <td className="px-3 py-2"><StatusBadge status={s.status} stage={s.stage} /></td>
                <td className="px-3 py-2 text-slate-300">{seconds(s.seconds)}</td>
                <td className="px-3 py-2 text-slate-300">{s.cost_usd > 0 ? usd(s.cost_usd) : "—"}</td>
                <td className="px-3 py-2 text-slate-400">{relativeTime(s.created)}</td>
                <td className="px-3 py-2 text-right">
                  {(s.status === "failed" || s.status === "skipped") && (
                    <button type="button" className={button} onClick={() => void retry(s.id)}>Повторить</button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

function flowSource(f: StoryFlow): string {
  const parts: string[] = [];
  if (f.topics?.length) parts.push(`статей в списке: ${f.topics.length}`);
  if (f.category) parts.push(`категория «${f.category}»`);
  if (f.theme) parts.push(`тема «${f.theme}»`);
  return parts.length ? parts.join(" · ") : "темы не заданы — только ручной запуск";
}
