"use client";

import { useState } from "react";
import { checkTelegram, connectTelegram, disconnectTelegram } from "@/lib/api";
import { telegramChannelURL } from "@/lib/telegram";
import type { AccountRecord } from "@/types";

/** Connects a Telegram channel: the Terex bot must be its admin with the right to post. */
export default function TelegramConnectionPanel({
  account,
  onUpdated,
}: {
  account: AccountRecord;
  onUpdated: (a: AccountRecord) => void;
}) {
  const [chat, setChat] = useState(account.url ?? "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const connected = account.connection_state === "connected";
  const link = telegramChannelURL(account);

  async function run(work: () => Promise<AccountRecord>) {
    setBusy(true);
    setError("");
    try {
      onUpdated(await work());
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="mt-1 flex flex-col gap-2 text-xs">
      {account.remote_account_id && (
        <span className="text-slate-400">
          Канал:{" "}
          {link ? (
            <a className="text-sky-300 hover:underline" href={link} target="_blank" rel="noopener noreferrer">
              {account.remote_account_name || account.remote_account_id}
            </a>
          ) : (
            account.remote_account_name || account.remote_account_id
          )}
        </span>
      )}
      {!account.remote_account_id && (
        <div className="flex flex-wrap items-center gap-2">
          <input
            className="min-w-56 flex-1 rounded-md border border-slate-600 bg-slate-700 px-2 py-1 text-sm text-slate-100"
            placeholder="@channel, https://t.me/channel или -100…"
            value={chat}
            onChange={(e) => setChat(e.target.value)}
          />
          <button
            type="button"
            disabled={busy || !chat.trim()}
            className="rounded-md bg-sky-700 px-3 py-1.5 text-white disabled:opacity-40"
            onClick={() => void run(() => connectTelegram(account, chat))}
          >
            Подключить канал
          </button>
        </div>
      )}
      {!account.remote_account_id && (
        <p className="text-slate-500">
          Сначала добавьте бота Terex в администраторы канала с правом «Публикация сообщений». Для приватного
          канала укажите его числовой ID (-100…) — ссылка-приглашение не подходит.
        </p>
      )}
      {account.remote_account_id && (
        <div className="flex gap-3">
          <button type="button" disabled={busy} className="text-slate-400 disabled:opacity-40" onClick={() => void run(() => checkTelegram(account.id))}>
            {connected ? "Проверить права бота" : "Подключить снова"}
          </button>
          {connected && (
            <button type="button" disabled={busy} className="text-red-400 disabled:opacity-40" onClick={() => void run(() => disconnectTelegram(account))}>
              Отключить
            </button>
          )}
        </div>
      )}
      {error && <span role="alert" className="text-red-400">{error}</span>}
    </div>
  );
}
