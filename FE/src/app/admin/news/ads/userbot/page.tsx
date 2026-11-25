"use client";
import { useCallback, useEffect, useState } from "react";
import NewsNav from "@/components/news/NewsNav";
import AdsNav from "@/components/news/AdsNav";
import ConfirmAction from "@/components/ui/ConfirmAction";
import { USERBOT_STATE_LABEL, fetchUserbot, userbotCode, userbotLogin, userbotLogout, userbotPassword } from "@/lib/news-broadcast";
import type { UserbotStatus } from "@/types/broadcast";

const input = "w-full max-w-xs rounded-lg border border-slate-600 bg-slate-700 px-3 py-2 text-sm";
const primary = "rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40";
const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

export default function UserbotPage() {
  const [st, setSt] = useState<UserbotStatus | null>(null);
  const [phone, setPhone] = useState("");
  const [code, setCode] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [confirmLogout, setConfirmLogout] = useState(false);

  const load = useCallback(async () => {
    try {
      setSt(await fetchUserbot());
      setError("");
    } catch (e) {
      setError(msg(e));
    }
  }, []);
  useEffect(() => {
    void load();
    const t = setInterval(() => void load(), 5000);
    return () => clearInterval(t);
  }, [load]);

  async function step(work: () => Promise<UserbotStatus>) {
    setBusy(true);
    setError("");
    try {
      setSt(await work());
      setCode("");
      setPassword("");
    } catch (e) {
      setError(msg(e));
    } finally {
      setBusy(false);
    }
  }

  const state = st?.state ?? "connecting";
  return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <h1 className="text-xl font-semibold">Юзербот</h1>
      <NewsNav />
      <AdsNav />
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      <section className="flex max-w-2xl flex-col gap-4 rounded-xl border border-slate-700 bg-slate-800/60 p-4">
        <div>
          <div className="text-xs text-slate-400">Аккаунт, от имени которого идёт рассылка</div>
          <div className="mt-1 text-lg font-medium">{USERBOT_STATE_LABEL[state] ?? state}</div>
          {state === "ready" && (
            <div className="mt-1 text-sm text-slate-300">
              {st?.name}
              {st?.username ? ` · @${st.username}` : ""}
              {st?.phone ? ` · +${st.phone.replace(/^\+/, "")}` : ""}
            </div>
          )}
          {st?.last_error && state !== "ready" && <div className="mt-1 text-sm text-amber-300">Последняя ошибка: {st.last_error}</div>}
        </div>

        {state === "disabled" && (
          <p className="text-sm text-slate-300">
            Юзербот выключен: у news-collector нет <code>USERBOT_API_ID</code> и <code>USERBOT_API_HASH</code>. Их выдаёт Telegram на my.telegram.org → API development tools; значения кладутся в
            Infisical (staging), см. docs/NEWS-COLLECTOR.ru.md.
          </p>
        )}

        {state === "need_login" && (
          <form
            className="flex flex-col gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              void step(() => userbotLogin(phone));
            }}
          >
            <label className="text-sm text-slate-300" htmlFor="ub-phone">Телефон аккаунта в международном формате</label>
            <input id="ub-phone" className={input} value={phone} onChange={(e) => setPhone(e.target.value)} placeholder="+79991234567" autoComplete="off" inputMode="tel" />
            <div>
              <button type="submit" className={primary} disabled={busy || phone.trim().length < 7}>Получить код</button>
            </div>
            <p className="text-xs text-slate-500">Код придёт в приложение Telegram этого аккаунта (или по SMS). Сессия хранится в базе в зашифрованном виде.</p>
          </form>
        )}

        {state === "code_sent" && (
          <form
            className="flex flex-col gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              void step(() => userbotCode(code));
            }}
          >
            <label className="text-sm text-slate-300" htmlFor="ub-code">Код из Telegram для {st?.phone}</label>
            <input id="ub-code" className={input} value={code} onChange={(e) => setCode(e.target.value)} placeholder="12345" autoComplete="one-time-code" inputMode="numeric" />
            <div className="flex gap-2">
              <button type="submit" className={primary} disabled={busy || code.trim().length < 4}>Войти</button>
              <button type="button" className="rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600" disabled={busy} onClick={() => void step(() => userbotLogin(st?.phone ?? phone))}>
                Отправить код ещё раз
              </button>
            </div>
          </form>
        )}

        {state === "need_password" && (
          <form
            className="flex flex-col gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              void step(() => userbotPassword(password));
            }}
          >
            <label className="text-sm text-slate-300" htmlFor="ub-pass">Пароль двухфакторной защиты</label>
            <input id="ub-pass" type="password" className={input} value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="off" />
            <div>
              <button type="submit" className={primary} disabled={busy || !password}>Войти</button>
            </div>
          </form>
        )}

        {state === "ready" && (
          <div>
            <button type="button" className="rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600" onClick={() => setConfirmLogout(true)} disabled={busy}>Выйти из аккаунта</button>
          </div>
        )}
      </section>
      {confirmLogout && (
        <ConfirmAction
          title="Выйти из аккаунта?"
          message="Сессия будет завершена и удалена из базы. Идущие проходы не смогут отправлять, пока вы не войдёте снова."
          confirmLabel="Выйти"
          onCancel={() => setConfirmLogout(false)}
          onConfirm={() => {
            setConfirmLogout(false);
            void step(userbotLogout);
          }}
        />
      )}
    </div>
  );
}
