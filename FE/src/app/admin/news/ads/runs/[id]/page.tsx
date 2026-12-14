"use client";
import { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import NewsNav from "@/components/news/NewsNav";
import AdsNav from "@/components/news/AdsNav";
import ConfirmAction from "@/components/ui/ConfirmAction";
import { retention } from "@/lib/news-ads";
import { RUN_STATUS_LABEL, SEND_STATUS_LABEL, controlBroadcastRun, fetchBroadcastRun, runProgress, survivalLabel } from "@/lib/news-broadcast";
import RunActivity from "@/components/news/RunActivity";
import type { BroadcastRunAction } from "@/lib/news-broadcast";
import { relativeTime } from "@/lib/news-flow";
import type { BroadcastRunDetail } from "@/types/broadcast";

const button = "rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600 disabled:opacity-40";
const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

export default function RunPage() {
  const params = useParams<{ id: string }>();
  const id = Number(params.id);
  const [run, setRun] = useState<BroadcastRunDetail | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [filter, setFilter] = useState("");
  const [query, setQuery] = useState("");
  const [account, setAccount] = useState("");
  const [confirmCancel, setConfirmCancel] = useState(false);

  const load = useCallback(async () => {
    try {
      setRun(await fetchBroadcastRun(id));
      setError("");
    } catch (e) {
      setError(msg(e));
    }
  }, [id]);
  useEffect(() => {
    void load();
    const t = setInterval(() => void load(), 5000);
    return () => clearInterval(t);
  }, [load]);

  async function act(action: BroadcastRunAction) {
    setBusy(true);
    setError("");
    try {
      await controlBroadcastRun(id, action);
      await load();
    } catch (e) {
      setError(msg(e));
    } finally {
      setBusy(false);
    }
  }

  const sends = run?.sends ?? [];
  const retryable = sends.filter((s) => s.retryable).length;
  const denied = sends.filter((s) => s.membership_denied).length;
  const uncertain = sends.filter((s) => s.uncertain).length;
  const shown = sends.filter((s) => (!account || String(s.userbot_id) === account)
    && (!filter || s.status === filter || (filter === "denied" && s.membership_denied)
      || (filter === "uncertain" && s.uncertain) || (filter === "retry" && s.retryable)
      || (filter === "deleted" && s.survived === false))
    && [s.chat_title, s.chat_ref, s.error, s.ad_title].join(" ").toLowerCase().includes(query.trim().toLowerCase()));

  return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <h1 className="text-xl font-semibold">Проход #{id}{run?.name ? ` · ${run.name}` : ""}</h1>
      <NewsNav />
      <AdsNav />
      <Link href="/admin/news/ads/runs" className="text-sm text-sky-300 hover:underline">← Все проходы</Link>
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {run && (
        <>
          <section className="flex flex-col gap-3 rounded-xl border border-slate-700 bg-slate-800/60 p-4">
            <div className="flex flex-wrap items-center gap-3">
              <span className="rounded bg-slate-700 px-2 py-0.5 text-sm">{RUN_STATUS_LABEL[run.status]}</span>
              <span className="text-sm text-slate-400">
                пауза на аккаунт {run.delay_min}–{run.delay_max} с
              </span>
              {run.campaign_channel_id ? <Link className="ml-auto text-sm text-sky-300 underline" href="/admin/news/ads/campaigns">Управление кампанией</Link> : <div className="ml-auto flex flex-wrap gap-2">
                {run.status === "running" && <button type="button" className={button} disabled={busy} onClick={() => void act("pause")}>Пауза</button>}
                {run.status === "paused" && <button type="button" className="rounded-lg bg-indigo-600 px-3 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40" disabled={busy} onClick={() => void act("resume")}>Запустить</button>}
                {retryable > 0 && run.status !== "cancelled" && <button type="button" className={button} disabled={busy} onClick={() => void act("retry")}>Повторить допустимые ошибки ({retryable})</button>}
                {!!run.repeat_hours && <button type="button" className={button} disabled={busy} onClick={() => void act("stop-repeat")}>Остановить автоповтор ({run.repeat_hours} ч)</button>}
                {(run.status === "running" || run.status === "paused") && <button type="button" className={button} disabled={busy} onClick={() => setConfirmCancel(true)}>Отменить</button>}
              </div>}
            </div>
            {run.repeat_parent_id && <Link href={`/admin/news/ads/runs/${run.repeat_parent_id}`} className="text-sm text-sky-300 hover:underline">Автоповтор прохода #{run.repeat_parent_id}</Link>}
            {run.repeat_at && run.status !== "cancelled" && <p className="text-sm text-slate-400">Автоповтор с {new Date(run.repeat_at).toLocaleString("ru-RU")} после завершения прохода</p>}
            {!!run.repeat_hours && run.status !== "cancelled" && (
              <label className="flex items-center gap-2 text-sm">
                <input type="checkbox" checked={!!run.include_new_chats} disabled={busy}
                  onChange={(e) => void act(e.target.checked ? "include-new-chats" : "fixed-recipients")} />
                Добавлять новые одобренные чаты этого канала
              </label>
            )}
            <div className="h-2 overflow-hidden rounded bg-slate-700">
              <div className="h-full bg-indigo-500" style={{ width: `${runProgress(run)}%` }} />
            </div>
            <dl className="grid grid-cols-2 gap-3 text-sm sm:grid-cols-4">
              {[
                ["Чатов", run.total],
                ["Отправлено", run.sent],
                ["В очереди", run.sends.filter((s) => s.status === "queued").length],
                ["Отправляется", run.sends.filter((s) => s.status === "sending").length],
                ["Ждёт одобрения", run.awaiting_join ?? 0],
                ["Ошибок", run.failed],
                ["Пропущено", run.skipped],
                ["Удалено", run.deleted],
                ["Вступило", `${run.joins} (${run.active} · ${retention(run.joins, run.active) || "—"})`],
              ].map(([k, v]) => (
                <div key={String(k)}>
                  <dt className="text-xs text-slate-400">{k}</dt>
                  <dd className="text-base font-semibold">{v}</dd>
                </div>
              ))}
            </dl>
          </section>

          <RunActivity run={run} />

          <section>
            <h2 className="mb-2 font-medium">Рекламные посты прохода</h2>
            <div className="overflow-x-auto rounded-xl border border-slate-700">
              <table className="w-full min-w-[520px] text-left text-sm">
                <thead className="bg-slate-800 text-xs text-slate-400">
                  <tr>
                    <th className="p-3">Пост</th>
                    <th className="p-3">Рекламирует канал</th>
                    <th className="p-3 text-right">Чатов</th>
                    <th className="p-3 text-right">Вступило</th>
                  </tr>
                </thead>
                <tbody>
                  {run.ads.map((a) => (
                    <tr key={a.id} className="border-t border-slate-700">
                      <td className="p-3"><Link href={`/admin/news/ads/${a.id}`} className="text-sky-300 hover:underline">{a.title}</Link></td>
                      <td className="p-3">{a.channel_title}</td>
                      <td className="p-3 text-right">{a.sends}</td>
                      <td className="p-3 text-right font-semibold">{a.joins}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>

          <section>
            <div className="mb-3 flex flex-wrap items-center gap-2 text-sm">
              <h2 className="mr-auto text-base font-medium">Отправки · {shown.length} из {sends.length}</h2>
              <input aria-label="Поиск по отправкам" className={button} value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Чат, пост или ошибка" />
              <select aria-label="Аккаунт" className={button} value={account} onChange={(e) => setAccount(e.target.value)}>
                <option value="">Все аккаунты</option>
                {run.accounts?.filter((a) => a.user_id).map((a) => <option key={a.user_id} value={a.user_id}>{a.name || a.user_id}</option>)}
              </select>
              <select aria-label="Статус отправки" className={button} value={filter} onChange={(e) => setFilter(e.target.value)}>
                <option value="">Все статусы</option>
                {Object.entries(SEND_STATUS_LABEL).map(([v, label]) => <option key={v} value={v}>{label}</option>)}
                <option value="denied">Запреты аккаунту · {denied}</option>
                <option value="uncertain">Нужна проверка · {uncertain}</option>
                <option value="retry">Доступен повтор · {retryable}</option>
                <option value="deleted">Удалено · {run.deleted}</option>
              </select>
            </div>
            {(denied > 0 || uncertain > 0) && <div className="mb-3 flex flex-wrap gap-3 text-sm text-amber-300">
              {denied > 0 && <button className="underline" onClick={() => {setAccount("");setQuery("");setFilter("denied");}}>Запреты в отдельных чатах · {denied}</button>}
              {uncertain > 0 && <button className="underline" onClick={() => {setAccount("");setQuery("");setFilter("uncertain");}}>Сверить с Telegram · {uncertain}</button>}
              <span>Эти отправки не попадут в повтор.</span>
            </div>}
            <div className="overflow-x-auto rounded-xl border border-slate-700">
              <table className="w-full min-w-[820px] text-left text-sm">
                <thead className="bg-slate-800 text-xs text-slate-400">
                  <tr>
                    <th className="p-3">Чат</th>
                    <th className="p-3">Пост</th>
                    <th className="p-3">Статус</th>
                    <th className="p-3">Сообщение</th>
                    <th className="p-3 text-right">Вступило</th>
                    <th className="p-3">Когда</th>
                  </tr>
                </thead>
                <tbody>
                  {shown.map((s) => (
                    <tr key={s.id} className="border-t border-slate-700 align-top">
                      <td className="p-3">
                        <div>{s.chat_title || s.chat_ref}</div>
                        {s.chat_title && <div className="break-all text-xs text-slate-500">{s.chat_ref}</div>}
                      </td>
                      <td className="p-3">{s.ad_title}</td>
                      <td className="p-3">
                        <span className={s.status === "failed" ? "text-red-300" : s.status === "sent" ? "text-emerald-300" : s.status === "awaiting_join" ? "text-amber-300" : "text-slate-300"}>{s.uncertain ? "Результат требует проверки" : s.membership_denied ? "Этому аккаунту нельзя писать в чат" : SEND_STATUS_LABEL[s.status]}</span>
                        {s.subscription_state === "subscribed" && <div className="text-xs text-emerald-300">Подписка подтверждена · канал {s.subscription_channel_id}</div>}
                        {s.subscription_state === "manual" && <div className="text-xs text-amber-300">Подписка требует ручной проверки</div>}
                        {s.subscription_note && <div className="max-w-xs text-xs text-amber-200">{s.subscription_note}</div>}
                        {s.subscription_retried && <div className="text-xs text-slate-400">Право на повтор после подписки использовано</div>}
                        {s.userbot_id && <div className="text-xs text-slate-400">Юзербот {s.userbot_id}</div>}
                        {s.error && <div className="max-w-xs text-xs text-slate-400">{s.error}</div>}
                      </td>
                      <td className="p-3 text-xs">
                        {s.status === "sent" ? <span className={s.survived === false ? "text-amber-300" : "text-slate-300"}>{survivalLabel(s.survived, s.checks)}</span> : "—"}
                      </td>
                      <td className="p-3 text-right font-semibold">{s.status === "sent" ? s.joins : "—"}</td>
                      <td className="p-3 whitespace-nowrap text-slate-400">{s.sent_at ? relativeTime(s.sent_at) : s.processed_at ? relativeTime(s.processed_at) : "—"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>
        </>
      )}
      {confirmCancel && (
        <ConfirmAction
          title="Отменить проход?"
          message="Неотправленные чаты будут пропущены. Уже отправленные сообщения останутся в чатах, их статистика сохранится."
          confirmLabel="Отменить проход"
          onCancel={() => setConfirmCancel(false)}
          onConfirm={() => {
            setConfirmCancel(false);
            void act("cancel");
          }}
        />
      )}
    </div>
  );
}
