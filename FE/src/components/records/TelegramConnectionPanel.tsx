"use client";

import Link from "next/link";
import { useState } from "react";
import { checkTelegram } from "@/lib/api";
import { telegramChannelURL } from "@/lib/telegram";
import type { AccountRecord } from "@/types";

/**
 * A Telegram channel account is created automatically when a YouTube flow picks a channel from
 * "Telegram-каналы" (shared bot). Here it only shows the channel and re-checks the bot's rights.
 */
export default function TelegramConnectionPanel({
  account,
  onUpdated,
}: {
  account: AccountRecord;
  onUpdated: (a: AccountRecord) => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const link = telegramChannelURL(account);

  async function check() {
    setBusy(true);
    setError("");
    try {
      onUpdated(await checkTelegram(account.id));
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
      <span className="text-slate-500">
        Telegram-каналы подключаются во вкладке{" "}
        <Link className="text-indigo-400 hover:underline" href="/admin/news/channels">
          Новости → Telegram-каналы
        </Link>{" "}
        и выбираются в YouTube-потоке.
      </span>
      {account.remote_account_id && (
        <button type="button" disabled={busy} className="self-start text-slate-400 disabled:opacity-40" onClick={() => void check()}>
          {account.connection_state === "connected" ? "Проверить права бота" : "Проверить и подключить снова"}
        </button>
      )}
      {error && <span role="alert" className="text-red-400">{error}</span>}
    </div>
  );
}
