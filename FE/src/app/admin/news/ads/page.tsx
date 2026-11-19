"use client";
import { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import NewsNav from "@/components/news/NewsNav";
import { fetchAds, fetchNewsStatus } from "@/lib/news";
import { retention } from "@/lib/news-ads";
import { relativeTime } from "@/lib/news-flow";
import type { NewsAdPost, NewsAdStatus, NewsStatus } from "@/types/news";

const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

const TABS: [NewsAdStatus | "", string][] = [
  ["active", "Активные"],
  ["archived", "Архив"],
  ["revoked", "Ссылка отозвана"],
  ["", "Все"],
];

export default function AdsPage() {
  const [tab, setTab] = useState<NewsAdStatus | "">("active");
  const [ads, setAds] = useState<NewsAdPost[]>([]);
  const [status, setStatus] = useState<NewsStatus | null>(null);
  const [error, setError] = useState("");
  const [copied, setCopied] = useState(0);

  const load = useCallback(async () => {
    const [a, s] = await Promise.allSettled([fetchAds(tab), fetchNewsStatus()]);
    if (a.status === "fulfilled") setAds(a.value ?? []);
    if (s.status === "fulfilled") setStatus(s.value);
    setError(a.status === "rejected" ? msg(a.reason) : "");
  }, [tab]);
  useEffect(() => {
    void load();
    const t = setInterval(() => void load(), 60_000);
    return () => clearInterval(t);
  }, [load]);

  const totalJoins = ads.reduce((n, a) => n + a.joins, 0);
  const totalActive = ads.reduce((n, a) => n + a.active, 0);
  const trackerErrors = (status?.ad_bots ?? []).filter((b) => b.last_error);

  async function copy(ad: NewsAdPost) {
    try {
      await navigator.clipboard.writeText(ad.invite_link);
      setCopied(ad.id);
      setTimeout(() => setCopied(0), 1500);
    } catch {
      setError("Браузер не дал скопировать ссылку");
    }
  }

  return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <h1 className="text-xl font-semibold">Рекламные посты</h1>
      <NewsNav />
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {trackerErrors.map((b) => (
        <p key={b.bot_id} role="alert" className="rounded-lg border border-amber-600/50 bg-amber-500/10 p-3 text-sm text-amber-300">
          Учёт вступлений для бота @{b.bot_username || b.bot_id} не работает: {b.last_error}
        </p>
      ))}
      <div className="flex flex-wrap items-center gap-2">
        <Link href="/admin/news/ads/new" className="rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500">Новый пост</Link>
        <Link href="/admin/news/ads/templates" className="rounded-lg bg-slate-700 px-4 py-2 text-sm hover:bg-slate-600">Шаблоны</Link>
        <div className="ml-auto flex flex-wrap gap-1">
          {TABS.map(([key, label]) => (
            <button
              key={key || "all"}
              type="button"
              onClick={() => setTab(key)}
              className={`rounded-lg px-3 py-1.5 text-sm ${tab === key ? "bg-indigo-600 text-white" : "bg-slate-800 text-slate-300 hover:bg-slate-700"}`}
            >
              {label}
            </button>
          ))}
        </div>
      </div>
      <p className="text-sm text-slate-400">
        Вступило по ссылкам: <b className="text-white">{totalJoins}</b>, из них подписаны сейчас: <b className="text-white">{totalActive}</b>. Telegram сообщает только вступления и
        отписки, клики по ссылке не считаются.
      </p>
      <div className="overflow-x-auto rounded-xl border border-slate-700">
        <table className="w-full min-w-[720px] text-left text-sm">
          <thead className="bg-slate-800 text-xs text-slate-400">
            <tr>
              <th className="p-3">Название</th>
              <th className="p-3">Канал</th>
              <th className="p-3">Создан</th>
              <th className="p-3 text-right">Вступило</th>
              <th className="p-3 text-right">Осталось</th>
              <th className="p-3">Последнее вступление</th>
              <th className="p-3">Ссылка</th>
            </tr>
          </thead>
          <tbody>
            {ads.length === 0 && (
              <tr>
                <td colSpan={7} className="p-4 text-slate-400">Постов нет.</td>
              </tr>
            )}
            {ads.map((a) => (
              <tr key={a.id} className="border-t border-slate-700 hover:bg-slate-800/60">
                <td className="p-3">
                  <Link href={`/admin/news/ads/${a.id}`} className="font-medium text-sky-300 hover:underline">{a.title}</Link>
                  {a.template_name && <div className="text-xs text-slate-500">{a.template_name}</div>}
                </td>
                <td className="p-3">{a.channel_title}</td>
                <td className="p-3 whitespace-nowrap text-slate-400">{new Date(a.created_at).toLocaleDateString("ru-RU")}</td>
                <td className="p-3 text-right font-semibold">{a.joins}</td>
                <td className="p-3 text-right">
                  {a.active} <span className="text-xs text-slate-500">{retention(a.joins, a.active)}</span>
                </td>
                <td className="p-3 whitespace-nowrap text-slate-400">{a.last_join_at ? relativeTime(a.last_join_at) : "—"}</td>
                <td className="p-3">
                  <button type="button" className="rounded bg-slate-700 px-2 py-1 text-xs hover:bg-slate-600" onClick={() => void copy(a)} disabled={a.status === "revoked"} title={a.invite_link}>
                    {copied === a.id ? "Скопировано" : a.status === "revoked" ? "Отозвана" : "Копировать"}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}
