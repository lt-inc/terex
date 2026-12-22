"use client";
import type { AccountRecord } from "@/types";

const PLATFORM: Record<string, string> = { youtube: "YouTube", tiktok: "TikTok", instagram: "Instagram" };

// Checkbox list of terex accounts grouped by platform. Accounts that are not connected stay
// selectable (they can be connected before the publication time) but are marked.
export default function AccountPicker({ accounts, selected, onChange, disabled }: {
  accounts: AccountRecord[];
  selected: number[];
  onChange: (ids: number[]) => void;
  disabled?: (a: AccountRecord) => string | undefined; // reason the account cannot be chosen
}) {
  const platforms = [...new Set(accounts.map((a) => a.platform))].sort();
  const toggle = (id: number) => onChange(selected.includes(id) ? selected.filter((x) => x !== id) : [...selected, id]);
  if (accounts.length === 0) {
    return <p className="text-sm text-slate-400">Аккаунтов нет — добавьте их во вкладке Accounts.</p>;
  }
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      {platforms.map((p) => (
        <fieldset key={p} className="rounded-lg border border-slate-700 p-3">
          <legend className="px-1 text-xs uppercase tracking-wide text-slate-400">{PLATFORM[p] ?? p}</legend>
          <div className="flex flex-col gap-1.5">
            {accounts.filter((a) => a.platform === p).map((a) => {
              const reason = disabled?.(a) || (p === "tiktok" && a.connection_state !== "connected" && !selected.includes(a.id) ? "Проверьте ключ Quedula" : undefined);
              const connected = !a.connection_state || a.connection_state === "connected";
              return (
                <label key={a.id} className={`flex items-center gap-2 text-sm ${reason ? "text-slate-500" : "text-slate-200"}`} title={reason}>
                  <input type="checkbox" className="accent-indigo-500" checked={selected.includes(a.id)} disabled={!!reason} onChange={() => toggle(a.id)} />
                  <span className="truncate">{a.name}</span>
                  {!connected && <span className="rounded bg-amber-600/25 px-1.5 text-xs text-amber-200">не подключён</span>}
                  {reason && <span className="text-xs">({reason})</span>}
                </label>
              );
            })}
          </div>
        </fieldset>
      ))}
    </div>
  );
}
