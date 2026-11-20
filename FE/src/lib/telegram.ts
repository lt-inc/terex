/** Public link of a connected Telegram channel: t.me/<username>, or t.me/c/<id> for a private one. */
export function telegramChannelURL(a: { remote_account_id?: string | null; remote_account_name?: string | null }): string {
  const username = /\(@([A-Za-z0-9_]{4,32})\)\s*$/.exec(a.remote_account_name ?? "")?.[1];
  if (username) return `https://t.me/${username}`;
  const id = a.remote_account_id ?? "";
  return id.startsWith("-100") ? `https://t.me/c/${id.slice(4)}` : "";
}
