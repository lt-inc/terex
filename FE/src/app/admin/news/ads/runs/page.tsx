"use client";
import { useCallback, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import NewsNav from "@/components/news/NewsNav";
import ConfirmAction from "@/components/ui/ConfirmAction";
import AdsNav from "@/components/news/AdsNav";
import { fetchAds, fetchNewsChannels } from "@/lib/news";
import { pauseAllRuns, RUN_STATUS_LABEL, chatEligible, chatMatches, createBroadcastRun, fetchBroadcastChats, fetchBroadcastRuns, fetchUserbot, runProgress, toggleID } from "@/lib/news-broadcast";
import { relativeTime } from "@/lib/news-flow";
import type { NewsAdPost, NewsChannel } from "@/types/news";
import type { BroadcastChat, BroadcastRun, UserbotStatus } from "@/types/broadcast";

const input = "w-full rounded-lg border border-slate-600 bg-slate-700 px-3 py-2 text-sm";
const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

export default function RunsPage() {
  const router = useRouter();
  const [runs, setRuns] = useState<BroadcastRun[]>([]);
  const [ads, setAds] = useState<NewsAdPost[]>([]);
  const [chats, setChats] = useState<BroadcastChat[]>([]);
  const [bot, setBot] = useState<UserbotStatus | null>(null);
  const [confirmPause, setConfirmPause] = useState(false);
  const [notice, setNotice] = useState("");
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState("");
  const [adIDs, setAdIDs] = useState<number[]>([]);
  const [channels, setChannels] = useState<NewsChannel[]>([]);
  const [channel, setChannel] = useState(0);
  const [channelFilter, setChannelFilter] = useState(0);
  const [statusFilter, setStatusFilter] = useState("");
  const [segment, setSegment] = useState("");
  const [chatQuery, setChatQuery] = useState("");
  const [chatPage, setChatPage] = useState(0);
  const [chatIDs, setChatIDs] = useState<number[]>([]);
  const [delayMin, setDelayMin] = useState(45);
  const [delayMax, setDelayMax] = useState(120);
  const [paused, setPaused] = useState(false);
  const [repeatHours, setRepeatHours] = useState(0);
  const [includeNewChats, setIncludeNewChats] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [loadError, setLoadError] = useState("");

  const load = useCallback(async () => {
    const [r, a, c, u, n] = await Promise.allSettled([fetchBroadcastRuns(), fetchAds("active"), fetchBroadcastChats(), fetchUserbot(), fetchNewsChannels()]);
    if (r.status === "fulfilled") setRuns(r.value ?? []);
    if (a.status === "fulfilled") setAds(a.value ?? []);
    if (c.status === "fulfilled") setChats(c.value ?? []);
    if (u.status === "fulfilled") setBot(u.value);
    if (n.status === "fulfilled") setChannels(n.value ?? []);
    setLoadError([r, a, c, u, n].map((v) => v.status === "rejected" ? msg(v.reason) : "").find(Boolean) || "");
  }, []);
  useEffect(() => {
    void load();
    const t = setInterval(() => void load(), 10_000);
    return () => clearInterval(t);
  }, [load]);

  const enabled = useMemo(() => chats.filter((c) => chatEligible(c, channel)), [chats, channel]);
  const filteredChats = enabled.filter((c) => chatMatches(c, chatQuery)
    && (!segment || (segment === "joins" && c.joins > 0) || (segment === "new" && !c.sent && !c.restricted_accounts)
      || (segment === "rules" && c.rules_url) || (segment === "deleted" && c.deleted > 0)));
  const selectedIDs = new Set(chatIDs);
  const selected = enabled.filter((c) => selectedIDs.has(c.id));
  const recent = selected.filter((c) => c.last_sent_at && Date.parse(c.last_sent_at) + c.cooldown_hours * 3600000 > Date.now());
  const restricted = selected.filter((c) => c.restricted_accounts);
  const deleted = selected.filter((c) => c.deleted > 0);
  const total = (key: "sent" | "joins") => selected.reduce((sum, c) => sum + c[key], 0);
  const scopedAds = ads.filter((a) => a.channel_id === channel);
  const filteredRuns = runs.filter((r) => (!statusFilter || r.status === statusFilter) && (!channelFilter || r.channel_id === channelFilter || r.ads.some((a) => a.channel_id === channelFilter)));
  const stale = selected.length !== chatIDs.length || adIDs.some((id) => !scopedAds.some((a) => a.id === id));
  const target = selected.length;

  function start(copy?: BroadcastRun) {
    const copiedChannel = copy?.channel_id ?? copy?.ads[0]?.channel_id ?? 0;
    setName(copy ? `${copy.name} (копия)`.slice(0, 120) : "");
    setChannel(copiedChannel);
    setAdIDs(copy?.ads.filter((a) => a.channel_id === copiedChannel && ads.some((current) => current.id === a.id)).map((a) => a.id) ?? []);
    setChatIDs([]);
    setSegment(""); setChatQuery("");
    setChatPage(0);
    setDelayMin(copy?.delay_min ?? 45);
    setDelayMax(copy?.delay_max ?? 120);
    setPaused(true);
    setRepeatHours(0);
    setIncludeNewChats(false);
    setError("");
    setCreating(true);
    window.scrollTo({ top: 0, behavior: "smooth" });
  }

  async function stopSchedules() {
    setConfirmPause(false);
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const result = await pauseAllRuns();
      await load();
      setNotice("Обновлено проходов · " + result.updated);
    } catch (e) {
      setError(msg(e));
    } finally {
      setBusy(false);
    }
  }

  async function create() {
    setBusy(true);
    setError("");
    try {
      const run = await createBroadcastRun({ name, channel_id: channel, ad_ids: adIDs, chat_ids: chatIDs, delay_min: delayMin, delay_max: delayMax, paused, repeat_hours: repeatHours, include_new_chats: repeatHours > 0 && includeNewChats });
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
      {(error || loadError) && <p role="alert" className="text-sm text-red-400">{error || loadError}</p>}
      {bot && (bot.ready_count ?? Number(bot.state === "ready")) === 0 && (
        <p role="alert" className="rounded-lg border border-amber-600/50 bg-amber-500/10 p-3 text-sm text-amber-300">
          Нет активных аккаунтов. Очередь будет ждать входа или снятия ручной паузы. <Link href="/admin/news/ads/userbot" className="underline">Открыть</Link>
        </p>
      )}
      {confirmPause && <ConfirmAction title="Приостановить все проходы?" confirmLabel="Остановить и отключить повторы"
        message="Действующие проходы встанут на паузу. Автоповторы отключатся для всех каналов, включая скрытые фильтром. Уже начатые отправки могут завершиться. Отдельные кампании продолжат работать."
        onCancel={() => setConfirmPause(false)} onConfirm={() => void stopSchedules()} />}
      <div className="flex flex-wrap items-center gap-3">
        <button type="button" className="rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500" onClick={() => creating ? setCreating(false) : start()}>
          {creating ? "Скрыть форму" : "Новый проход"}
        </button>
        <button type="button" className="rounded-lg border border-amber-400/40 px-3 py-2 text-sm text-amber-200 disabled:opacity-40"
          disabled={busy} onClick={() => setConfirmPause(true)}>Пауза всех проходов и отключение повторов</button>
        {notice && <span role="status" className="text-sm text-slate-300">{notice}</span>}
      </div>

      {creating && (
        <section className="flex max-w-3xl flex-col gap-4 rounded-xl border border-slate-700 bg-slate-800/60 p-4">
          <label className="text-sm">
            <span className="mb-1 block text-slate-300">Название (необязательно)</span>
            <input className={input} value={name} onChange={(e) => setName(e.target.value)} placeholder="Например: весенний набор" />
          </label>
          <label className="text-sm">
            <span className="mb-1 block text-slate-300">Рекламируемый канал</span>
            <select className={input} value={channel} onChange={(e) => {
              setChannel(Number(e.target.value)); setAdIDs([]); setChatIDs([]); setSegment(""); setChatQuery(""); setChatPage(0);
            }}>
              <option value={0}>Выбери канал</option>
              {channels.map((c) => <option key={c.id} value={c.id}>{c.title}</option>)}
            </select>
          </label>
          <fieldset>
            <legend className="mb-1 text-sm text-slate-300">Рекламные посты прохода</legend>
            {channel > 0 && scopedAds.length === 0 && <p className="text-sm text-slate-400">Активных постов нет — <Link href="/admin/news/ads/new" className="text-sky-300 underline">создайте</Link>.</p>}
            <div className="flex flex-col gap-1">
              {scopedAds.map((a) => (
                <label key={a.id} className="flex items-center gap-2 text-sm">
                  <input type="checkbox" checked={adIDs.includes(a.id)} onChange={() => setAdIDs(toggleID(adIDs, a.id))} />
                  <span>{a.title}</span>
                  <span className="text-xs text-slate-500">→ {a.channel_title}</span>
                </label>
              ))}
            </div>
            {adIDs.length > 1 && <p className="mt-1 text-xs text-slate-500">Несколько постов раздаются чатам по очереди, поэтому результаты можно сравнить.</p>}
          </fieldset>
          <fieldset>
            <legend className="mb-1 text-sm text-slate-300">Чаты</legend>
            {channel > 0 && <>
              <input aria-label="Поиск подходящих чатов" className={input} value={chatQuery} placeholder="Название или @имя" onChange={(e) => { setChatQuery(e.target.value); setChatPage(0); }} />
              <div className="mt-2 flex flex-wrap gap-1">
                {[["", "Все"], ["rules", "С правилами"], ["joins", "Были вступления"], ["new", "Без отправок и запретов"], ["deleted", "Были удаления"]].map(([key,label]) =>
                  <button type="button" key={key} aria-pressed={key === segment} onClick={() => {setSegment(key);setChatPage(0);}}
                    className={"rounded px-2 py-1 text-xs " + (key === segment ? "bg-indigo-600" : "bg-slate-700")}>{label}</button>)}
              </div>
              <div className="my-2 flex flex-wrap items-center gap-3 text-sm">
                <button type="button" className="rounded bg-slate-700 px-2 py-1 disabled:opacity-40" disabled={!filteredChats.length} onClick={() => setChatIDs([...new Set([...chatIDs, ...filteredChats.map((c) => c.id)])])}>Добавить по фильтру ({filteredChats.length})</button>
                <button type="button" className="text-sky-300 disabled:opacity-40" disabled={!chatIDs.length} onClick={() => setChatIDs([])}>Снять выбор</button>
              </div>
              <div className="mt-2 flex max-h-56 flex-col gap-1 overflow-y-auto rounded-lg border border-slate-700 p-2">
                {filteredChats.length === 0 && <span className="text-sm text-slate-400">Подходящих чатов нет.</span>}
                {filteredChats.slice(chatPage * 50, (chatPage + 1) * 50).map((c) => (
                  <label key={c.id} className="flex items-center gap-2 text-sm">
                    <input type="checkbox" checked={selectedIDs.has(c.id)} onChange={() => setChatIDs(toggleID(chatIDs, c.id))} />
                    <span className="min-w-0 flex-1 truncate">{c.title || c.ref}</span>
                    {!!c.restricted_accounts && <span className="text-xs text-amber-300">Есть запреты</span>}
                    <span className="text-xs text-slate-400">{c.joins} вступл. · {c.sent} отпр.</span>
                    {c.all_channels && <span className="text-xs text-slate-400">Общий</span>}
                  </label>
                ))}
              </div>
              {filteredChats.length > 50 && <div className="my-2 flex gap-3 text-sm text-sky-300">
                <button type="button" disabled={chatPage === 0} onClick={() => setChatPage(chatPage - 1)}>Назад</button>
                <button type="button" disabled={(chatPage + 1) * 50 >= filteredChats.length} onClick={() => setChatPage(chatPage + 1)}>Дальше</button>
              </div>}
              {target > 0 && <aside className="mt-3 space-y-1 rounded-lg bg-slate-900/60 p-3 text-sm">
                <h3 className="font-medium">Перед запуском · {target} чатов</h3>
                <p className="text-slate-300">За всё время для всех каналов · {total("sent")} отправок, {total("joins")} вступлений</p>
                {recent.length > 0 && <p className="text-amber-300">Пауза чата ещё действует · {recent.length}. Если к отправке она не закончится, чат будет пропущен.</p>}
                {restricted.length > 0 && <p className="text-amber-300">Ограничения отдельных аккаунтов · {restricted.length} чатов. Проверьте права на публикацию.</p>}
                {deleted.length > 0 && <p className="text-amber-300">Ранее удаляли публикации · {deleted.length} чатов. Проверьте правила размещения.</p>}
                {!!(recent.length || restricted.length || deleted.length) && <button type="button" className="text-sky-300 underline" onClick={() => {
                  const omit = new Set([...recent, ...restricted, ...deleted].map((c) => c.id));
                  setChatIDs(chatIDs.filter((id) => !omit.has(id)));
                }}>Убрать отмеченные чаты из выбора</button>}
              </aside>}
              <details className="mt-3 text-sm">
                <summary className="cursor-pointer">Выбрано: {target} · показать точный список</summary>
                <ul className="max-h-56 list-inside list-disc overflow-y-auto text-slate-300">
                  {selected.map((c) => <li key={c.id}>{c.title || c.ref} {c.title && `(${c.ref})`}</li>)}
                </ul>
              </details>
              {stale && <p className="text-sm text-amber-300">Список изменился. Проверь выбор чатов и объявлений перед запуском.</p>}
            </>}
          </fieldset>
          <div className="grid gap-3 sm:grid-cols-2">
            <label className="text-sm">
              <span className="mb-1 block text-slate-300">Пауза на аккаунт · от, сек</span>
              <input type="number" min={5} max={3600} className={input} value={delayMin} onChange={(e) => setDelayMin(Number(e.target.value) || 0)} />
            </label>
            <label className="text-sm">
              <span className="mb-1 block text-slate-300">до, сек</span>
              <input type="number" min={5} max={3600} className={input} value={delayMax} onChange={(e) => setDelayMax(Number(e.target.value) || 0)} />
            </label>
          </div>
          <p className="text-xs text-slate-400">Для нового аккаунта рекомендуем начать с небольшого прохода и проверить результат. Интервал выбираете вы. Паузы, которые запросит Telegram, отображаются в разделе «Аккаунты».</p>
          <label className="flex items-center gap-2 text-sm">
            <input type="checkbox" checked={paused} onChange={(e) => setPaused(e.target.checked)} />
            Создать на паузе (запустить вручную)
          </label>
          <label className="flex flex-col gap-1 text-sm">
            Повторять проход каждые N часов
            <input type="number" min={0} max={720} value={repeatHours} className={input}
              onChange={(e) => setRepeatHours(Number(e.target.value))} />
            <span className="text-xs text-slate-400">От 3 часов. Будут использованы выбранные объявления и доступные адресаты. 0 отключает повтор.</span>
          </label>
          {repeatHours > 0 && (
            <label className="flex items-center gap-2 text-sm">
              <input type="checkbox" checked={includeNewChats} onChange={(e) => setIncludeNewChats(e.target.checked)} />
              Добавлять новые одобренные чаты этого канала
            </label>
          )}
          <div className="flex items-center gap-3">
            <button
              type="button"
              className="rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40"
              disabled={busy || stale || !!loadError || adIDs.length === 0 || target === 0 || delayMin < 5 || delayMax < delayMin ||
                !Number.isInteger(repeatHours) || (repeatHours !== 0 && (repeatHours < 3 || repeatHours > 720))}
              onClick={() => void create()}
            >
              {paused ? "Создать" : "Запустить"} · {target} чат.
            </button>
          </div>
        </section>
      )}

      <div className="flex flex-col gap-3">
        <div className="grid max-w-2xl gap-3 sm:grid-cols-2">
          <select aria-label="Фильтр проходов по каналу" className={input} value={channelFilter} onChange={(e) => setChannelFilter(Number(e.target.value))}>
            <option value={0}>Все каналы</option>{channels.map((c) => <option key={c.id} value={c.id}>{c.title}</option>)}
          </select>
          <select aria-label="Фильтр проходов по статусу" className={input} value={statusFilter} onChange={(e) => setStatusFilter(e.target.value)}>
            <option value="">Все статусы</option>{Object.entries(RUN_STATUS_LABEL).map(([status, label]) => <option key={status} value={status}>{label}</option>)}
          </select>
        </div>
        {filteredRuns.length === 0 && <p className="text-sm text-slate-400">Нет проходов по выбранным фильтрам.</p>}
        {filteredRuns.map((r) => (
          <article key={r.id} className="rounded-xl border border-slate-700 bg-slate-800/60 p-4">
            <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
              <Link className="font-medium text-sky-300 hover:underline" href={`/admin/news/ads/runs/${r.id}`}>Проход #{r.id}{r.name ? ` · ${r.name}` : ""}</Link>
              <span className={`rounded px-2 py-0.5 text-xs ${r.status === "running" ? "bg-emerald-600/30 text-emerald-300" : r.status === "paused" ? "bg-amber-600/30 text-amber-300" : "bg-slate-700 text-slate-300"}`}>{RUN_STATUS_LABEL[r.status]}</span>
              <span className="text-xs text-slate-500">{relativeTime(r.created_at)}</span>
            </div>
            <div className="mt-2 h-1.5 overflow-hidden rounded bg-slate-700">
              <div className="h-full bg-indigo-500" style={{ width: `${runProgress(r)}%` }} />
            </div>
            <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-sm text-slate-300">
              <span>Отправлено {r.sent}/{r.total}</span>
              {r.failed > 0 && <span className="text-red-300">ошибок {r.failed}</span>}
              {r.awaiting_join > 0 && <span className="text-amber-300">ждут одобрения {r.awaiting_join}</span>}
              {r.skipped > 0 && <span className="text-slate-400">пропущено {r.skipped}</span>}
              {r.deleted > 0 && <span className="text-amber-300">удалено {r.deleted}</span>}
              <span>вступило <b className="text-white">{r.joins}</b> (осталось {r.active})</span>
            </div>
            <div className="mt-1 text-xs text-slate-500">
              Реклама: {r.ads.map((a) => `${a.title} → ${a.channel_title}`).join("; ") || "—"}
            </div>
            <button type="button" className="mt-2 text-sm text-sky-300" onClick={() => start(r)}>Копировать настройки</button>
          </article>
        ))}
      </div>
    </div>
  );
}
