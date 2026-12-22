/** Public link of a connected Telegram channel: t.me/<username>, or t.me/c/<id> for a private one. */
export function telegramChannelURL(a: { remote_account_id?: string | null; remote_account_name?: string | null; url?: string | null }): string {
  const username = telegramUsername(a);
  if (username) return `https://t.me/${username}`;
  const id = a.remote_account_id ?? "";
  return id.startsWith("-100") ? `https://t.me/c/${id.slice(4)}` : "";
}

function telegramUsername(a: { remote_account_name?: string | null; url?: string | null }): string {
  return (
    /\(@([A-Za-z0-9_]{4,32})\)\s*$/.exec(a.remote_account_name ?? "")?.[1] ??
    /^https?:\/\/t\.me\/([A-Za-z0-9_]{4,32})\/?$/.exec(a.url ?? "")?.[1] ??
    ""
  );
}

export interface DestinationAccount {
  id: number;
  platform: string;
  name: string;
  url?: string | null;
  connection_state?: string;
  remote_account_id?: string | null;
  remote_account_name?: string | null;
}
export interface DestinationChannel {
  id: number;
  title: string;
  chat_id: string; // @username or numeric id, as entered on "Telegram-каналы"
  chat_title?: string;
  status: string;
}
export interface DestinationOption {
  value: string; // "a:<account id>" or "c:<news channel id>" (the account is created on save)
  label: string;
  disabled: boolean;
  chat?: string; // for "c:" options: what to pass to /accounts/telegram/ensure
}

/** Does this Terex account publish to that channel of the "Telegram-каналы" list? */
export function sameTelegramChannel(a: DestinationAccount, c: DestinationChannel): boolean {
  if (a.platform !== "telegram") return false;
  const chat = c.chat_id.trim().toLowerCase();
  if (a.remote_account_id && a.remote_account_id === chat) return true;
  const username = telegramUsername(a).toLowerCase();
  return !!username && chat === `@${username}`;
}

/**
 * Destinations of a YouTube flow: YouTube and Quedula TikTok accounts, and Telegram channels from the
 * "Telegram-каналы" list. A channel already used by a flow keeps its account; a new one is
 * created on save. Telegram accounts without a listed channel stay visible so old flows show.
 */
export function flowDestinations(accounts: DestinationAccount[], channels: DestinationChannel[]): DestinationOption[] {
  const out: DestinationOption[] = [];
  const offline = (a: DestinationAccount) => (a.connection_state !== "connected" ? " (не подключён)" : "");
  for (const a of accounts.filter((x) => x.platform === "youtube"))
    out.push({ value: `a:${a.id}`, label: `YouTube · ${a.remote_account_name || a.name}${offline(a)}`, disabled: a.connection_state !== "connected" });
  for (const a of accounts.filter((x) => x.platform === "tiktok"))
    out.push({ value: `a:${a.id}`, label: `TikTok · ${a.remote_account_name || a.name}${offline(a)}`, disabled: a.connection_state !== "connected" });
  const tg = accounts.filter((x) => x.platform === "telegram");
  const linked = new Set<number>();
  for (const c of channels) {
    const a = tg.find((x) => sameTelegramChannel(x, c));
    const name = c.chat_title || c.title;
    if (a) {
      linked.add(a.id);
      out.push({ value: `a:${a.id}`, label: `Telegram · ${name}${offline(a)}`, disabled: a.connection_state !== "connected" });
    } else {
      out.push({ value: `c:${c.id}`, label: `Telegram · ${name}${c.status !== "ok" ? " (бот без доступа)" : ""}`, disabled: c.status !== "ok", chat: c.chat_id });
    }
  }
  for (const a of tg.filter((x) => !linked.has(x.id)))
    out.push({ value: `a:${a.id}`, label: `Telegram · ${a.remote_account_name || a.name}${offline(a)}`, disabled: a.connection_state !== "connected" });
  return out;
}
