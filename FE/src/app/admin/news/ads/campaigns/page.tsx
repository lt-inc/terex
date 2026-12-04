"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import AdsNav from "@/components/news/AdsNav";
import NewsNav from "@/components/news/NewsNav";
import { fetchAds, fetchNewsChannels } from "@/lib/news";
import { chatLink, fetchCampaign, saveCampaign } from "@/lib/news-broadcast";
import type { CampaignOverview, CampaignMode } from "@/types/broadcast";
import type { NewsAdPost, NewsChannel } from "@/types/news";

const field = "w-full rounded-lg border border-slate-600 bg-slate-800 px-3 py-2 text-sm";
const button = "rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600 disabled:opacity-40";
const primary = "rounded-lg bg-indigo-600 px-3 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40";
const statusText: Partial<Record<string, string>> = {
  ready: "Готов к постановке",
  scheduled: "Ждёт окна",
  queued: "В работе",
  busy: "Уже есть отправка",
  stale: "Правила устарели",
  expired: "Разрешение истекло",
  conflict: "Источники расходятся",
  ad_unavailable: "Объявление недоступно",
  format: "Формат объявления не разрешён",
  blocked: "Чат отключён",
  identity: "Telegram ID чата расходится",
  uncertain: "Результат требует сверки",
  failed: "Предыдущая отправка отклонена",
  skipped: "Отправка пропущена",
  one_time: "Разовое размещение выполнено",
  outside_window: "Нет времени в разрешённом окне",
} as const;
const modeText: Record<CampaignMode, string> = { preview: "Предпросмотр", active: "Активна", paused: "На паузе" };
const displayDate = (value: string | null) => value ? new Date(value).toLocaleString("ru-RU") : "—";

export default function CampaignsPage() {
  const [channels, setChannels] = useState<NewsChannel[]>([]);
  const [ads, setAds] = useState<NewsAdPost[]>([]);
  const [channel, setChannel] = useState(0);
  const [error, setError] = useState("");

  useEffect(() => {
    const abort = new AbortController();
    Promise.all([fetchNewsChannels(abort.signal), fetchAds("active", abort.signal)]).then(([channels, adverts]) => {
      if (abort.signal.aborted) return;
      setChannels(channels ?? []);
      setAds(adverts ?? []);
      setChannel(channels?.find((x) => x.title === "ИИ на практике")?.id ?? channels?.[0]?.id ?? 0);
    }).catch((e) => { if (!abort.signal.aborted) setError(String(e.message ?? e)); });
    return () => abort.abort();
  }, []);

  return (
    <main className="flex flex-col gap-5 p-4 sm:p-6">
      <h1 className="text-xl font-semibold">Постоянные кампании</h1>
      <NewsNav />
      <AdsNav />
      {error && <p role="alert" className="text-sm text-red-300">{error}</p>}
      <label className="max-w-xl text-sm">
        <span className="mb-1 block text-slate-300">Рекламируемый канал</span>
        <select className={field} value={channel} onChange={(e) => setChannel(Number(e.target.value))}>
          <option value={0}>Выбрать канал</option>
          {channels.map((x) => <option key={x.id} value={x.id}>{x.title}</option>)}
        </select>
      </label>
      {channel > 0 && <CampaignEditor key={channel} channel={channel} ads={ads.filter((x) => x.channel_id === channel)} />}
    </main>
  );
}

function CampaignEditor({ channel, ads }: { channel: number; ads: NewsAdPost[] }) {
  const [data, setData] = useState<CampaignOverview | null>(null);
  const [ad, setAd] = useState(0);
  const [interval, setInterval] = useState(24);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const abort = new AbortController();
    fetchCampaign(channel, abort.signal).then((value) => {
      if (abort.signal.aborted) return;
      setData(value);
      setAd(value.ad_post_id);
      setInterval(value.interval_hours);
    }).catch((e) => { if (!abort.signal.aborted) setError(String(e.message ?? e)); });
    return () => abort.abort();
  }, [channel]);

  async function perform(action: () => Promise<CampaignOverview>) {
    setError("");
    setBusy(true);
    try {
      setData(await action());
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }

  function update(mode: CampaignMode) {
    return perform(() => saveCampaign({
      channel_id: channel,
      ad_post_id: mode === "paused" && data ? data.ad_post_id : ad,
      interval_hours: mode === "paused" && data ? data.interval_hours : interval,
      mode,
    }));
  }

  const valid = ads.some((x) => x.id === ad) && Number.isInteger(interval) && interval >= 3 && interval <= 8760;
  const hasSavedPreview = data?.mode === "preview" && data.ad_post_id === ad && data.interval_hours === interval;

  return <>
    {error && <p role="alert" className="text-sm text-red-300">{error}</p>}
    <section className="grid gap-3 rounded-xl border border-slate-700 bg-slate-800/60 p-4 sm:max-w-3xl sm:grid-cols-2">
      <label className="text-sm">
        <span className="mb-1 block text-slate-300">Объявление</span>
        <select className={field} value={ad} onChange={(e) => setAd(Number(e.target.value))}>
          <option value={0}>Выбрать активный рекламный пост</option>
          {ad !== 0 && !ads.some((x) => x.id === ad) && <option value={ad}>Текущее объявление недоступно</option>}
          {ads.map((x) => <option key={x.id} value={x.id}>{x.title}</option>)}
        </select>
      </label>
      <label className="text-sm">
        <span className="mb-1 block text-slate-300">Минимальная пауза между постами в одном чате, ч</span>
        <input className={field} type="number" min={3} max={8760} step={1} value={interval} onChange={(e) => setInterval(Number(e.target.value))} />
      </label>
      <div className="flex flex-wrap items-center gap-2 sm:col-span-2">
        <button className={button} disabled={!data || !valid || busy} onClick={() => void update("preview")}>Сохранить предпросмотр</button>
        <button className={primary} disabled={!valid || !hasSavedPreview || !data?.delivery_enabled || busy} onClick={() => void update("active")}>Запустить кампанию</button>
        <button className={button} disabled={data?.mode !== "active" || busy} onClick={() => void update("paused")}>Поставить на паузу</button>
        <button className={button} disabled={!data || busy} onClick={() => void perform(() => fetchCampaign(channel))}>Обновить</button>
      </div>
      {data && <p role="status" className="text-sm text-slate-300 sm:col-span-2">
        {modeText[data.mode]}. {!data.delivery_enabled && "На сервере доступен режим предпросмотра."}
      </p>}
    </section>
    {data && <section className="grid gap-3">
      <h2 className="text-lg font-medium">Площадки кампании</h2>
      {data.placements.length === 0 && <p className="text-sm text-slate-400">Пока нет площадок с подтверждёнными условиями. Кандидаты остаются в поиске чатов.</p>}
      {data.placements.length > 0 && <ul className="divide-y divide-slate-700 rounded-xl border border-slate-700">
        {data.placements.map((x) => <li key={x.ref} className="grid gap-2 p-3 text-sm sm:grid-cols-[1fr_auto]">
          <div className="min-w-0">
            <a className="break-words font-medium text-sky-300" href={chatLink(x.ref)} target="_blank" rel="noreferrer">{x.title || x.ref}</a>
            <div className="mt-1 flex flex-wrap gap-3 text-xs text-slate-400">
              <a href={x.rules_url} target="_blank" rel="noreferrer" className="underline">Правила</a>
              {x.topic_id > 0 && <span>Ветка №{x.topic_id}</span>}
              <a href={x.source_url} target="_blank" rel="noreferrer" className="underline">Источник</a>
              {x.last_run_id && <Link href={"/admin/news/ads/runs/" + x.last_run_id} className="underline">Последний проход</Link>}
            </div>
          </div>
          <div className="text-slate-300">{statusText[x.status] ?? x.status}{x.next_at && <span className="ml-2 text-xs text-slate-400">{displayDate(x.next_at)}</span>}</div>
        </li>)}
      </ul>}
    </section>}
    {data && <section className="grid gap-3">
      <h2 className="text-lg font-medium">Источники поиска</h2>
      {data.sources.length === 0 && <p className="text-sm text-slate-400">Каталоги на сервере пока не подключены.</p>}
      {data.sources.length > 0 && <ul className="divide-y divide-slate-700 rounded-xl border border-slate-700">
        {data.sources.map((s) => <li key={s.url} className="grid gap-1 p-3 text-sm">
          <a className="break-all text-sky-300 underline" href={s.url} target="_blank" rel="noreferrer">{s.url}</a>
          {s.github_license && <span className="text-xs text-slate-400">Найден автоматически на GitHub · {s.github_license}</span>}
          <span className="text-slate-300">Записей {s.entries} · разрешений для канала {s.approved} · обновление {displayDate(s.updated_at)}</span>
          {s.last_error && <span className="text-amber-300">{s.last_error}</span>}
        </li>)}
      </ul>}
    </section>}
  </>;
}
