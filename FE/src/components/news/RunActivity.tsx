import Link from "next/link";
import { USERBOT_STATE_LABEL } from "@/lib/news-broadcast";
import type { BroadcastAccountLoad, BroadcastRunDetail } from "@/types/broadcast";

const pauseLabels: Record<string, string> = {
  pace: "Пауза прохода",
  telegram: "Лимит Telegram для аккаунта",
  bot_api: "Общий лимит бота для пригласительных ссылок",
};

function accountStatus(account: BroadcastAccountLoad) {
  if (account.active_run_id) return `Отправляется · ${account.active_chat ?? "чат"}`;
  if (account.paused) return "Приостановлен вручную";
  if (account.pause_until && account.state === "ready") {
    const until = new Date(account.pause_until).toLocaleString("ru-RU");
    return `${pauseLabels[account.pause_reason ?? ""] ?? "Пауза"} · до ${until}`;
  }
  return account.state === "ready" ? "Готов брать отправки" : USERBOT_STATE_LABEL[account.state] ?? "Офлайн";
}

export default function RunActivity({ run }: { run: BroadcastRunDetail }) {
  const watched = run.sends.filter((s) => s.moderator_checked).length;
  const confirmed = run.sends.filter((s) => s.subscription_state === "subscribed");
  const sentAfterSubscription = confirmed.filter((s) => s.status === "sent").length;
  const manual = run.sends.filter((s) => s.subscription_state === "manual" || s.subscription_note).length;
  const retried = run.sends.filter((s) => s.subscription_retried);
  const recovered = retried.filter((s) => s.status === "sent");
  const visible = recovered.filter((s) => s.survived === true).length;
  const eta = run.eta_seconds;
  const wanted = (run.accounts ?? []).filter((a) => a.user_id || a.state === "ready");

  return (
    <>
      <section className="rounded-xl border border-slate-700 p-4">
        <h2 className="font-medium">Нагрузка по аккаунтам</h2>
        {run.status === "running" && run.queued > 0 && (
          <p className="mt-1 text-sm text-slate-400">
            {eta == null ? "Оценка времени появится после нескольких отправок." : `На текущую очередь примерно ${Math.max(1, Math.ceil(eta / 60))} мин.`}
          </p>
        )}
        {run.awaiting_join > 0 && (
          <p className="mt-1 text-sm text-amber-300">Ждут одобрения вступления {run.awaiting_join}. Время одобрения в оценку не входит.</p>
        )}
        {wanted.length > 0 ? (
          <div className="mt-3 overflow-x-auto">
            <table className="w-full min-w-[580px] text-left text-sm">
              <thead className="text-slate-400"><tr>
                <th className="p-2">Аккаунт</th><th className="p-2">Сейчас</th>
                <th className="p-2 text-right">Обработано</th><th className="p-2 text-right">Отправлено</th>
              </tr></thead>
              <tbody>{wanted.map((a) => (
                <tr key={a.user_id ?? `slot-${a.slot}`} className="border-t border-slate-700">
                  <td className="p-2">{a.name || (a.slot ? `Аккаунт ${a.slot}` : a.user_id)}</td>
                  <td className="p-2">
                    {accountStatus(a)}
                    {a.active_run_id && a.active_run_id !== run.id && (
                      <Link className="ml-2 text-sky-300 hover:underline" href={`/admin/news/ads/runs/${a.active_run_id}`}>Проход #{a.active_run_id}</Link>
                    )}
                  </td>
                  <td className="p-2 text-right">{a.processed}</td>
                  <td className="p-2 text-right">{a.sent}</td>
                </tr>
              ))}</tbody>
            </table>
          </div>
        ) : <p className="mt-2 text-sm text-slate-400">В проходе пока нет назначенных аккаунтов.</p>}
      </section>
      <section className="rounded-xl border border-slate-700 p-4">
        <h2 className="font-medium">Обязательная подписка по запросу модератора</h2>
        <dl className="mt-3 grid grid-cols-2 gap-3 text-sm sm:grid-cols-3">
          {[
            ["Проверки запущены", watched],
            ["Подписка подтверждена", confirmed.length],
            ["Отправлено после подписки", sentAfterSubscription],
            ["Нужна ручная проверка", manual],
            ["Попытки повтора", retried.length],
            ["Отправлено после повтора", recovered.length],
            ["Видно при проверке после повтора", visible],
          ].map(([label, value]) => (
            <div key={label}><dt className="text-slate-400">{label}</dt><dd className="font-semibold">{value}</dd></div>
          ))}
        </dl>
      </section>
    </>
  );
}
