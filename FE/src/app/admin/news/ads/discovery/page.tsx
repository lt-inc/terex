"use client";

import { useCallback, useEffect, useState } from "react";
import AdsNav from "@/components/news/AdsNav";
import NewsNav from "@/components/news/NewsNav";
import { fetchNewsChannels } from "@/lib/news";
import {
  chatLink, fetchChatFindings, fetchChatSearch, importChatFindings,
  queueChatSearch, reviewChatFindings, saveChatSearch, toggleID,
} from "@/lib/news-broadcast";
import type { ChatFinding, ChatSearchProfile } from "@/types/broadcast";
import type { NewsChannel } from "@/types/news";

const input = "w-full rounded-lg border border-slate-600 bg-slate-800 px-3 py-2 text-sm";
const button = "rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600 disabled:opacity-40";
const primary = "rounded-lg bg-indigo-600 px-3 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40";
const date = (value: string | null) => value ? new Date(value).toLocaleString("ru-RU") : "—";
const memberCountFormat = new Intl.NumberFormat("ru-RU");
const errorMessage = (err: unknown) => err instanceof Error ? err.message : String(err);
const jobLabels = { queued: "В очереди", running: "Ищем чаты", done: "Завершён", failed: "Нужна проверка" };

export default function DiscoveryPage() {
  const [channels, setChannels] = useState<NewsChannel[]>([]);
  const [channel, setChannel] = useState(0);
  const [error, setError] = useState("");
  useEffect(() => {
    const abort = new AbortController();
    fetchNewsChannels(abort.signal).then((rows) => {
      setChannels(rows ?? []);
      setChannel(rows?.[0]?.id ?? 0);
    }).catch((e) => { if (!abort.signal.aborted) setError(errorMessage(e)); });
    return () => abort.abort();
  }, []);

  return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <h1 className="text-xl font-semibold">Поиск чатов для рекламы</h1>
      <NewsNav />
      <AdsNav />
      {error && <p role="alert" className="text-sm text-red-300">{error}</p>}
      <label className="max-w-lg text-sm">
        <span className="mb-1 block text-slate-300">Рекламируемый канал</span>
        <select className={input} value={channel} onChange={(e) => setChannel(Number(e.target.value))}>
          <option value={0}>Выбери канал</option>
          {channels.map((c) => <option key={c.id} value={c.id}>{c.title}</option>)}
        </select>
      </label>
      {channel > 0 && <ChannelSearch key={channel} channel={channel} channels={channels} />}
    </div>
  );
}

function ChannelSearch({ channel, channels }: { channel: number; channels: NewsChannel[] }) {
  const [profile, setProfile] = useState<ChatSearchProfile | null>(null);
  const [phrases, setPhrases] = useState("");
  const [language, setLanguage] = useState("ru");
  const [schedule, setSchedule] = useState(false);
  const [interval, setIntervalDays] = useState(7);
  const [findings, setFindings] = useState<ChatFinding[]>([]);
  const [offset, setOffset] = useState(0);
  const [more, setMore] = useState(false);
  const [selected, setSelected] = useState<number[]>([]);
  const [links, setLinks] = useState("");
  const [rules, setRules] = useState("");
  const [rulesURL, setRulesURL] = useState("");
  const [all, setAll] = useState(false);
  const [assign, setAssign] = useState([channel]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const refresh = useCallback(async (signal?: AbortSignal) => {
    const out = await fetchChatFindings(channel, offset, signal);
    if (signal?.aborted) return;
    setFindings(out.items ?? []);
    setMore(out.more);
    setSelected((ids) => ids.filter((id) => out.items.some((item) => item.id === id)));
  }, [channel, offset]);

  useEffect(() => {
    const abort = new AbortController();
    fetchChatSearch(channel, abort.signal).then((p) => {
      if (abort.signal.aborted) return;
      setProfile(p);
      setPhrases(p.phrases.join("\n"));
      setLanguage(p.language);
      setSchedule(p.enabled);
      setIntervalDays(p.interval_days);
    }).catch((e) => { if (!abort.signal.aborted) setError(errorMessage(e)); });
    return () => abort.abort();
  }, [channel]);

  useEffect(() => {
    const abort = new AbortController();
    void refresh(abort.signal).catch((e) => { if (!abort.signal.aborted) setError(errorMessage(e)); });
    return () => abort.abort();
  }, [refresh]);

  useEffect(() => {
    const abort = new AbortController();
    const timer = window.setInterval(async () => {
      try {
        const next = await fetchChatSearch(channel, abort.signal);
        if (abort.signal.aborted) return;
        if (profile?.latest?.finished_at !== next.latest?.finished_at) await refresh(abort.signal);
        if (!abort.signal.aborted) setProfile(next);
      } catch (e) { if (!abort.signal.aborted) setError(errorMessage(e)); }
    }, 10_000);
    return () => { window.clearInterval(timer); abort.abort(); };
  }, [channel, profile?.latest?.finished_at, refresh]);

  async function work(action: () => Promise<void>) {
    setBusy(true);
    setError("");
    setNotice("");
    try { await action(); } catch (e) { setError(errorMessage(e)); } finally { setBusy(false); }
  }

  const draft = { phrases: phrases.split("\n").map((p) => p.trim()).filter(Boolean), language, enabled: schedule, interval_days: interval };
  const searching = profile?.latest?.status === "running" || profile?.latest?.status === "queued";
  const review = (approve: boolean) => work(async () => {
    await reviewChatFindings(channel, { ids: selected, approve, channel_ids: assign, all_channels: all, rules, rules_url: rulesURL });
    setNotice(approve ? `Одобрено: ${selected.length}` : `Отклонено: ${selected.length}`);
    setSelected([]);
    await refresh();
  });

  return <>
    {error && <p role="alert" className="text-sm text-red-300">{error}</p>}
    {notice && <p role="status" className="text-sm text-emerald-300">{notice}</p>}
    <section className="grid max-w-4xl gap-4 rounded-xl border border-slate-700 bg-slate-800/60 p-4 sm:grid-cols-2">
      <label className="text-sm">
        <span className="mb-1 block text-slate-300">Поисковые фразы</span>
        <p className="text-xs text-slate-400">До шести фраз. Можно вводить через запятую, с новой строки или списком хэштегов.</p>
        <textarea className={input} rows={4} value={phrases} onChange={(e) => setPhrases(e.target.value)} placeholder={"нейросети\nфриланс\nбарахолка Томск"} />
        <span className="text-xs text-slate-400">До 6 фраз, каждая на отдельной строке.</span>
      </label>
      <div className="grid gap-2">
        <label className="text-sm">Язык <input className={input} maxLength={3} value={language} onChange={(e) => setLanguage(e.target.value.toLowerCase())} placeholder="ru" /></label>
        <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={schedule} onChange={(e) => setSchedule(e.target.checked)} /> Искать по расписанию</label>
        {schedule && <label className="text-sm">Интервал, дней <input className={input} type="number" min={1} max={90} value={interval} onChange={(e) => setIntervalDays(Number(e.target.value))} /></label>}
      </div>
      <div className="flex flex-wrap items-center gap-2 sm:col-span-2">
        <button className={button} disabled={busy || !profile} onClick={() => void work(async () => { setProfile(await saveChatSearch(channel, draft)); setNotice("Настройки сохранены."); })}>Сохранить</button>
        <button className={primary} disabled={busy || searching || !profile?.provider || !draft.phrases.length} onClick={() => void work(async () => {
          await saveChatSearch(channel, draft);
          setProfile(await queueChatSearch(channel));
        })}>Найти сейчас</button>
        <span className="text-sm text-slate-400">{profile?.provider || "Автоматический источник недоступен"}</span>
      </div>
      {profile && <p className="text-sm text-slate-300 sm:col-span-2">
        Следующий запуск: {date(profile.next_at)}.
        {profile.latest && ` Последний: ${date(profile.latest.requested_at)} · ${jobLabels[profile.latest.status]} · новых ${profile.latest.added}, запросов ${profile.latest.requests}.`}
      </p>}
      {profile?.latest?.error && <p role="status" className="text-sm text-amber-300 sm:col-span-2">{profile.latest.error}</p>}
    </section>

    <section className="flex max-w-6xl flex-col gap-3">
      <h2 className="text-lg font-medium">На проверке</h2>
      <details className="rounded-lg border border-slate-700 p-3">
        <summary className="cursor-pointer text-sm">Добавить ссылки вручную</summary>
        <textarea aria-label="Ссылки на чаты" className={`${input} mt-2`} value={links} onChange={(e) => setLinks(e.target.value)} rows={3} placeholder="Одна ссылка на строку" />
        <button className={button} disabled={busy || !links.trim()} onClick={() => void work(async () => {
          const out = await importChatFindings(channel, links);
          setLinks("");
          setNotice(`Добавлено на проверку: ${out.created}`);
          if (offset) { setOffset(0); setSelected([]); } else { await refresh(); }
        })}>Добавить на проверку</button>
      </details>
      {findings.length === 0 ? <p className="text-sm text-slate-400">На этой странице нет кандидатов.</p> :
        <div className="divide-y divide-slate-700 rounded-xl border border-slate-700">
          <div className="p-3"><button className={button} onClick={() => setSelected(findings.map((f) => f.id))}>Выбрать все на странице</button></div>
          {findings.map((f) => <div key={f.id} className="grid gap-1 p-3 text-sm">
            <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
              <label className="flex min-w-0 items-center gap-2"><input type="checkbox" checked={selected.includes(f.id)} onChange={() => setSelected(toggleID(selected, f.id))} /> {f.title || f.ref}</label>
              <span className="ml-auto text-xs tabular-nums text-slate-300">
                {f.member_count == null ? "Число участников неизвестно" : `Участники · ${memberCountFormat.format(f.member_count)}`}
              </span>
            </div>
            <div className="ml-6 flex flex-wrap items-center gap-3 text-xs text-slate-400">
              <a className="text-sky-300 underline" href={chatLink(f.ref)} target="_blank" rel="noreferrer">Открыть чат</a>
              {f.source_url && <a className="text-sky-300 underline" href={f.source_url} target="_blank" rel="noreferrer">{f.source}</a>}
              {f.phrases.length > 0 && <span>{f.phrases.join(", ")}</span>}
              <span>{date(f.found_at)}</span>
              {f.chat_id && <span>Уже в каталоге · {f.chat_is_common ? "Общий" : f.chat_channel_ids.map((id) => channels.find((c) => c.id === id)?.title ?? id).join(", ") || "Без привязки"}</span>}
            </div>
          </div>)}
        </div>}
      <div className="flex gap-2">
        <button className={button} disabled={!offset} onClick={() => { setSelected([]); setOffset(offset - 50); }}>Назад</button>
        <button className={button} disabled={!more} onClick={() => { setSelected([]); setOffset(offset + 50); }}>Дальше</button>
      </div>
      {selected.length > 0 && <div className="flex max-w-3xl flex-col gap-2 rounded-xl border border-slate-700 p-4">
        <p className="font-medium">Выбрано: {selected.length}</p>
        <label className="text-sm">Условия размещения <input className={input} value={rules} maxLength={500} onChange={(e) => setRules(e.target.value)} placeholder="Например: не чаще раза в неделю" /></label>
        <label className="text-sm">Ссылка на правила <input className={input} type="url" value={rulesURL} onChange={(e) => setRulesURL(e.target.value)} placeholder="https://…" /></label>
        <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={all} onChange={(e) => setAll(e.target.checked)} /> Сделать общими для всех каналов</label>
        {!all && <fieldset className="flex flex-col gap-1 text-sm">
          <legend>Добавить для каналов</legend>
          {channels.map((c) => <label key={c.id} className="flex items-center gap-2"><input type="checkbox" checked={assign.includes(c.id)} onChange={() => setAssign(toggleID(assign, c.id))} /> {c.title}</label>)}
        </fieldset>}
        <div className="flex flex-wrap gap-2">
          <button className={primary} onClick={() => void review(true)} disabled={busy || (!all && !assign.length)}>Условия проверены · одобрить</button>
          <button className={button} onClick={() => void review(false)} disabled={busy}>Отклонить</button>
        </div>
      </div>}
    </section>
  </>;
}
