"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import NewsNav from "@/components/news/NewsNav";
import { fetchChannelStats } from "@/lib/news";
import type { ChannelStats } from "@/types/news";

const issues: Record<string, string> = {
  bot: "Проверьте доступ бота",
  account: "Нет активного аккаунта Telegram",
  access: "История недоступна аккаунту",
  wait: "Пауза по лимиту Telegram",
};
const fmt = (n?: number | null) => n == null ? "—" : n.toLocaleString("ru-RU");
const signed = (n?: number | null) => (n != null && n > 0 ? "+" : "") + fmt(n);
const date = (time: string | null) => time ? new Date(time).toLocaleString("ru-RU", {
  day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit",
}) : "—";

const columns = [
  ["Подписчики", (r) => r.members],
  ["Прирост", (r) => r.change],
  ["Вступили", (r) => r.polling || r.joined ? r.joined : null],
  ["Вышли", (r) => r.polling || r.left ? r.left : null],
  ["Посты", (r) => r.reach?.posts],
  ["Просмотры", (r) => r.reach?.views],
  ["На пост", (r) => r.reach?.posts ? Math.round(r.reach.views / r.reach.posts) : null],
  ["Комментарии", (r) => r.reach?.comments],
  ["Пересылки", (r) => r.reach?.forwards],
] satisfies [string, (r: ChannelStats) => number | null | undefined][];

function Trend({ values }: { values: number[] | null }) {
  if (!values || values.length < 2) return null;
  const min = Math.min(...values);
  const span = Math.max(...values) - min;
  const points = values.map((v, i) =>
    `${i * 100 / (values.length - 1)},${span ? 22 - (v - min) * 20 / span : 12}`
  ).join(" ");
  return (
    <svg viewBox="0 0 100 24" className="ml-auto mt-1 h-6 w-24" role="img"
      aria-label={`Подписчики от ${fmt(values[0])} до ${fmt(values.at(-1))}`}>
      <polyline points={points} fill="none" strokeWidth="1.7" strokeLinejoin="round"
        stroke={values[0] > values[values.length - 1] ? "#fb7185" : "#38bdf8"} />
    </svg>
  );
}

export default function ChannelAnalytics() {
  const [days, setDays] = useState(7);
  const [rows, setRows] = useState<ChannelStats[] | null>(null);
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const [sort, setSort] = useState(0);
  const [descending, setDescending] = useState(true);
  const [refresh, setRefresh] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    const load = async () => {
      try {
        const data = await fetchChannelStats(days, controller.signal);
        if (!controller.signal.aborted) {
          setRows(data);
          setError("");
        }
      } catch (e) {
        if (!controller.signal.aborted) setError(e instanceof Error ? e.message : String(e));
      }
    };
    void load();
    const timer = setInterval(load, 60000);
    return () => { controller.abort(); clearInterval(timer); };
  }, [days, refresh]);

  const visible = (rows ?? []).filter(r =>
    (r.title + " " + r.chat_id).toLowerCase().includes(query.trim().toLowerCase())
  ).sort((a, b) => {
    const x = columns[sort][1](a), y = columns[sort][1](b);
    if (x == null || y == null) return Number(x == null) - Number(y == null);
    return descending ? y - x : x - y;
  });

  return (
    <div className="flex min-w-0 flex-col gap-5 p-4 sm:p-6">
      <h1 className="text-xl font-semibold">Статистика Telegram-каналов</h1>
      <NewsNav />
      <div className="flex flex-wrap items-center gap-3">
        <div className="flex gap-1 rounded-lg bg-slate-800 p-1">
          {[1, 7, 30].map(d => (
            <button key={d} aria-pressed={days === d} className={`rounded-md px-3 py-1.5 text-sm ${days === d ? "bg-indigo-600 text-white" : "text-slate-300 hover:bg-slate-700"}`}
              onClick={() => { if (days !== d) { setRows(null); setError(""); setDays(d); } }}>
              {d === 1 ? "24 часа" : d + " дней"}
            </button>
          ))}
        </div>
        <input type="search" aria-label="Поиск каналов" placeholder="Название или @канал" value={query}
          onChange={e => setQuery(e.target.value)}
          className="min-w-0 flex-1 rounded-lg border border-slate-700 bg-slate-800 px-3 py-2 text-sm" />
        <button onClick={() => setRefresh(x => x + 1)} className="rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600">Обновить</button>
      </div>
      {error && <p role="alert" className="text-sm text-red-300">{error}</p>}
      {!rows && !error && <p role="status">Загружаем статистику…</p>}
      {rows && !visible.length && <p className="text-slate-400">{rows.length ? "Каналы не найдены" :
        <Link href="/admin/news/channels" className="text-indigo-300">Подключить первый канал</Link>}</p>}
      {!!visible.length && <>
        <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
          {[0, 1, 5, 7].map(i => {
            const values = visible.map(columns[i][1]).filter(v => v != null);
            const sum = values.length ? values.reduce((a, b) => a + b, 0) : null;
            return (
              <div key={i} className="rounded-xl border border-slate-700 bg-slate-800 p-4">
                <div className="text-sm text-slate-300">{columns[i][0]}</div>
                <div className={`my-1 text-2xl font-semibold tabular-nums ${i === 1 && sum ? sum > 0 ? "text-emerald-300" : "text-rose-300" : ""}`}>
                  {i === 1 ? signed(sum) : fmt(sum)}
                </div>
                <div className="text-xs text-slate-400">Каналов с данными {values.length} из {visible.length}</div>
              </div>
            );
          })}
        </div>
        <div className="overflow-x-auto rounded-xl border border-slate-700">
          <table className="w-full whitespace-nowrap text-right text-sm tabular-nums">
            <thead className="bg-slate-800 text-xs text-slate-300">
              <tr>
                <th scope="col" className="sticky left-0 bg-slate-800 p-3 text-left">Канал</th>
                {columns.map(([label], i) => (
                  <th scope="col" key={label} aria-sort={sort === i ? descending ? "descending" : "ascending" : "none"}>
                    <button className="p-3 hover:text-white" onClick={() => { setDescending(sort !== i || !descending); setSort(i); }}>
                      {label}{sort === i && (descending ? " ↓" : " ↑")}
                    </button>
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-700">
              {visible.map(r => (
                <tr key={r.id} className="group bg-slate-900 hover:bg-slate-800">
                  <th scope="row" className="sticky left-0 max-w-[46vw] whitespace-normal bg-slate-900 p-3 text-left font-normal group-hover:bg-slate-800 sm:max-w-64">
                    <div className="break-words font-medium">{r.title || r.chat_id}</div>
                    <div className="text-xs text-slate-400">{r.chat_id}</div>
                    <div className="mt-1 text-xs text-slate-400">Аудитория · {date(r.as_of)}<br />Посты · {date(r.reach_at)}</div>
                    <div className="text-xs text-amber-300">
                      {!r.checked ? "Ждём первый замер" : issues[r.issue]}
                      {r.checked && !r.polling && <div>Нет свежих данных о вступлениях и выходах</div>}
                      {r.reach?.partial && <div>Только последние 500 сообщений</div>}
                    </div>
                  </th>
                  {columns.map(([label, read], i) => {
                    const value = read(r);
                    return (
                      <td key={label} className="px-3 py-4">
                        {i === 1 ? <span className={value ? value > 0 ? "text-emerald-300" : "text-rose-300" : ""}>{signed(value)}</span> : fmt(value)}
                        {i === 0 && <Trend values={r.trend} />}
                        {i === 1 && r.start && <div className="mt-1 text-xs text-slate-400">с {date(r.start)}</div>}
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <div className="space-y-1 text-xs leading-5 text-slate-400">
          <p>Замеры каждые 15 минут. Прирост — разница между последним и первым замерами за выбранный период. Подписчики суммируются по каналам.</p>
          <p>Вступления и выходы считаются по событиям бота с момента подключения сбора. При перебоях в доставке часть событий может отсутствовать.</p>
          <p>Просмотры, комментарии и пересылки — накопленные показатели постов, вышедших за период. «На пост» — среднее число просмотров. Для истории нужен активный аккаунт Telegram с доступом к каналу.</p>
        </div>
      </>}
    </div>
  );
}
