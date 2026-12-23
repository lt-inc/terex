"use client";

import { useEffect, useState } from "react";
import { request } from "@/lib/api";
import type { AccountRecord } from "@/types";

type Connection = {
  owner_id: string;
  email: string;
  synced_at: string;
  issue: string;
};

const path = "/accounts/quedula";
const action = "rounded-lg border border-slate-600 px-3 py-2 text-sm hover:bg-slate-700 disabled:opacity-40";

export default function QuedulaPanel({ records, reload }: {
  records: AccountRecord[];
  reload: () => Promise<void>;
}) {
  const [owners, setOwners] = useState<Connection[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    request<Connection[]>(path, { signal: controller.signal })
      .then(setOwners)
      .catch(() => { if (!controller.signal.aborted) setError("Не удалось получить подключения Quedula."); });
    return () => controller.abort();
  }, [records]);

  async function change(suffix: string, method: "POST" | "DELETE", key?: string) {
    setBusy(true);
    setError("");
    try {
      const updated = await request<Connection[]>(path + suffix, {
        method, headers: { "Content-Type": "application/json" },
        body: key ? JSON.stringify({ key }) : undefined,
      });
      setOwners(updated);
      await reload();
    } catch {
      setError(key ? "Не удалось подключиться. Проверьте ключ и доступ к API Quedula." : "Не удалось обновить подключение. Повторите позже.");
    } finally { setBusy(false); }
  }

  return (
    <section className="rounded-xl border border-slate-700 bg-slate-800/50 p-5 text-slate-100">
      <h2 className="font-semibold">TikTok через Quedula</h2>
      <p className="mt-1 text-sm text-slate-400">
        Выберите каналы и создайте ключ в разделе <a className="text-indigo-300 underline" href="https://www.quedula.me/api-access" target="_blank" rel="noreferrer">API Quedula</a>.
        Новый ключ того же владельца заменит предыдущий. Каналы обновляются каждые 15 минут.
      </p>
      <form method="post" className="my-4 flex flex-wrap gap-2" onSubmit={(e) => {
        e.preventDefault();
        const field = e.currentTarget.elements.namedItem("apiKey") as HTMLInputElement;
        const key = field.value.trim();
        field.value = "";
        if (key) void change("", "POST", key);
      }}>
        <input aria-label="API-ключ Quedula" name="apiKey" type="password" autoComplete="off" placeholder="API-ключ Quedula · qdl_…" required disabled={busy}
          className="min-w-0 flex-auto rounded-lg border border-slate-600 bg-slate-900 px-3 py-2 text-sm" />
        <button className="rounded-lg bg-indigo-600 px-4 py-2 text-sm hover:bg-indigo-500 disabled:opacity-40" disabled={busy}>{busy ? "Обновление…" : "Подключить"}</button>
      </form>
      {error && <p role="alert" className="text-sm text-red-300">{error}</p>}
      {owners.map(({owner_id, email, issue, synced_at}) => {
        const channels = records.filter((r) => r.quedula_owner === owner_id);
        const count = channels.filter((a) => a.connection_state === "connected").length;
        return (
          <article key={owner_id} className="mt-4 border-t border-slate-700 pt-4">
            <div className="flex flex-wrap items-center gap-2">
              <div className="mr-auto min-w-0">
                <h3 className="break-all font-medium">{email}</h3>
                <p className="text-xs text-slate-400">Подключено {count} · Проверка {new Date(synced_at).toLocaleString("ru-RU")}</p>
              </div>
              <button disabled={busy} className={action} onClick={() => void change("/" + owner_id + "/sync", "POST")}>Обновить</button>
              <button disabled={busy} className={action + " text-red-300"} onClick={() => {
                if (window.confirm("Удалить ключ " + email + " из Terex? Новые публикации в эти каналы остановятся. Задания, уже переданные в Quedula, могут выйти.")) void change("/" + owner_id, "DELETE");
              }}>Отключить</button>
            </div>
            {issue && <p className="mt-2 text-sm text-amber-300">{issue === "key" ? "Проверьте доступ к API и замените ключ." : "Quedula временно недоступна. Показаны последние данные."}</p>}
            {!issue && !count && <p className="mt-2 text-sm text-slate-400">Нет доступных TikTok-каналов. Проверьте разрешения ключа.</p>}
            <ul className="mt-3 grid gap-2 md:grid-cols-2 xl:grid-cols-3">
              {channels.map((a) => <li key={a.id} className="flex min-w-0 items-center justify-between gap-2 rounded-lg bg-slate-900/70 p-3 text-sm">
                <span className="truncate" title={a.name}>{a.remote_account_name || a.name}</span>
                {a.connection_state === "connected" ? <span className="text-xs text-emerald-300">Подключён</span> : <span className="text-xs text-amber-300">Недоступен</span>}
              </li>)}
            </ul>
          </article>
        );
      })}
    </section>
  );
}
