"use client";
import { useCallback, useEffect, useState } from "react";
import NewsNav from "@/components/news/NewsNav";
import AdsNav from "@/components/news/AdsNav";
import ConfirmAction from "@/components/ui/ConfirmAction";
import { addUserbotSlot, USERBOT_STATE_LABEL, fetchUserbot, userbotCode, userbotLogin, userbotLogout, userbotPassword } from "@/lib/news-broadcast";
import type { UserbotStatus } from "@/types/broadcast";

const input = "w-full max-w-xs rounded-lg border border-slate-600 bg-slate-700 px-3 py-2 text-sm";
const maxSessionBytes = 512 * 1024;
const primary = "rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40";
const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

const deliveryHints = new Map([
  ["telegram_app", "Откройте служебный чат Telegram на устройстве, где уже выполнен вход в этот аккаунт."],
  ["sms", "Проверьте SMS на указанном номере."],
  ["sms_word", "Проверьте SMS и введите слово целиком."],
  ["sms_phrase", "Проверьте SMS и введите фразу целиком."],
  ["call", "Telegram сообщит код в телефонном звонке."],
  ["flash_call", "Введите номер, с которого позвонил Telegram."],
  ["missed_call", "Введите последние цифры номера из пропущенного вызова Telegram."],
  ["email", "Проверьте почту, привязанную к аккаунту Telegram."],
  ["email_setup", "Telegram требует сначала настроить почту для входа в официальном приложении."],
  ["fragment", "Telegram направил код через Fragment. Откройте Fragment для этого номера."],
  ["firebase_sms", "Telegram выбрал SMS через Firebase. Для этого способа нужно официальное мобильное приложение Telegram."],
]);

function sessionBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(new Error("Не удалось прочитать файл .session."));
    reader.onload = () => resolve(String(reader.result).split(",", 2)[1]);
    reader.readAsDataURL(file);
  });
}

export default function UserbotPage() {
  const [st, setSt] = useState<UserbotStatus | null>(null);
  const [slot, setSlot] = useState(1);
  const [slots, setSlots] = useState(1);
  const [phone, setPhone] = useState("");
  const [code, setCode] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [confirmLogout, setConfirmLogout] = useState(false);

  const load = useCallback(async (signal: AbortSignal) => {
    try {
      const status = await fetchUserbot(signal, slot);
      if (signal.aborted) return;
      setSt(status);
      setSlots(status.slots ?? 1);
      setError("");
    } catch (e) {
      if (!signal.aborted) setError(msg(e));
    }
  }, [slot]);
  useEffect(() => {
    const controller = new AbortController();
    void load(controller.signal);
    const t = setInterval(() => void load(controller.signal), 5000);
    return () => { clearInterval(t); controller.abort(); };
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

  async function addAccount(form?: HTMLFormElement) {
    setBusy(true);
    setError("");
    try {
      let input: Parameters<typeof addUserbotSlot>[0] = undefined;
      if (form) {
        const data = new FormData(form);
        const file = data.get("session");
        if (!(file instanceof File) || file.size === 0 || file.size > maxSessionBytes) {
          throw new Error("Выберите файл .session размером до 512 КБ.");
        }
        const details = data.get("details");
        let expectedPhone = String(data.get("expectedPhone") ?? "").trim();
        let userID: number | undefined;
        if (details instanceof File && details.size > 0) {
          if (details.size > 64 * 1024) throw new Error("Файл JSON должен быть меньше 64 КБ.");
          let metadata: { phone?: unknown; user_id?: unknown } | null;
          try {
            metadata = JSON.parse(await details.text());
          } catch {
            throw new Error("Не удалось разобрать файл JSON.");
          }
          if (!expectedPhone && ["string", "number"].includes(typeof metadata?.phone)) {
            expectedPhone = String(metadata?.phone);
          }
          const id = Number(metadata?.user_id);
          if (Number.isSafeInteger(id) && id > 0) userID = id;
        }
        if (!expectedPhone) {
          expectedPhone = file.name.match(/^(\+?[0-9]{7,15})\.session$/i)?.[1] ?? "";
        }
        if (!expectedPhone) throw new Error("Укажите номер Telegram в международном формате.");
        input = { session: await sessionBase64(file), phone: expectedPhone, expected_user_id: userID };
      }
      const { slot: newSlot } = await addUserbotSlot(input);
      form?.reset();
      setSlots((count) => Math.max(count, newSlot));
      setSt(null);
      setPhone("");
      setCode("");
      setPassword("");
      setConfirmLogout(false);
      setSlot(newSlot);
    } catch (e) {
      setError(msg(e));
    } finally {
      setBusy(false);
    }
  }

  const state = st?.state ?? "connecting";
  const delivery = st?.code_delivery ?? "";
  const canEnterCode = delivery !== "email_setup" && delivery !== "firebase_sms";
  const textCode = delivery === "sms_word" || delivery === "sms_phrase";
  return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <h1 className="text-xl font-semibold">Юзербот</h1>
      <NewsNav />
      <AdsNav />
      <label className="flex flex-wrap items-center gap-2 text-sm">
        Аккаунт рассылки
        <select className={input} value={slot} disabled={busy} onChange={(e) => {
          setSt(null); setPhone(""); setCode(""); setPassword(""); setConfirmLogout(false); setError(""); setSlot(Number(e.target.value));
        }}>
          {Array.from({ length: slots }, (_, i) => <option key={i + 1} value={i + 1}>Аккаунт {i + 1}</option>)}
        </select>
        {st && <span className="text-slate-400">Готово к рассылке · {st.ready_count ?? Number(st.state === "ready")}</span>}
      </label>
      {state !== "disabled" && st && (
        <div className="flex max-w-2xl flex-col items-start gap-3">
          <button type="button" className={primary} disabled={busy} onClick={() => void addAccount()}>
            Добавить слот
          </button>
          <details className="w-full rounded-xl border border-slate-700 bg-slate-800/60 p-4">
            <summary className="cursor-pointer text-sm font-medium">Подключить аккаунт из файла</summary>
            <form className="mt-3 flex flex-col gap-3" onSubmit={(e) => {
              e.preventDefault();
              void addAccount(e.currentTarget);
            }}>
              <label className="text-sm">Файл Telethon .session
                <input name="session" type="file" accept=".session" className={input + " mt-1 block"} required disabled={busy} />
              </label>
              <label className="text-sm">Сопутствующий JSON (необязательно)
                <input name="details" type="file" accept=".json,application/json" className={input + " mt-1 block"} disabled={busy} />
              </label>
              <label className="text-sm">Номер телефона аккаунта
                <input name="expectedPhone" type="tel" inputMode="tel" className={input + " mt-1 block"} placeholder="+79991234567" disabled={busy} />
              </label>
              <p className="text-xs text-slate-400">Номер можно взять из JSON или имени файла. Terex сверит его с ответом Telegram и сохранит сессию в зашифрованном виде.</p>
              <div><button type="submit" className={primary} disabled={busy}>Подключить через файл</button></div>
            </form>
          </details>
        </div>
      )}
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
              void step(() => userbotLogin(phone, slot));
            }}
          >
            <label className="text-sm text-slate-300" htmlFor="ub-phone">Телефон аккаунта в международном формате</label>
            <input id="ub-phone" className={input} value={phone} onChange={(e) => setPhone(e.target.value)} placeholder="+79991234567" autoComplete="off" inputMode="tel" />
            <div>
              <button type="submit" className={primary} disabled={busy || phone.trim().length < 7}>Получить код</button>
            </div>
            <p className="text-xs text-slate-500">Telegram выбирает способ доставки при запросе кода.</p>
          </form>
        )}

        {state === "code_sent" && (
          <form
            className="flex flex-col gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              void step(() => userbotCode(code, slot));
            }}
          >
            <p className="text-sm text-slate-300" aria-live="polite">
              {deliveryHints.get(delivery) ?? "У Terex нет данных о способе доставки этого кода."}
            </p>
            {canEnterCode && (
              <>
                <label className="text-sm text-slate-300" htmlFor="ub-code">Код для {st?.phone}</label>
                <input id="ub-code" className={input} value={code} onChange={(e) => setCode(e.target.value)} autoComplete="one-time-code" inputMode={textCode ? "text" : "numeric"} />
              </>
            )}
            <div className="flex gap-2">
              {canEnterCode && <button type="submit" className={primary} disabled={busy || !code.trim()}>Войти</button>}
              <button type="button" className="rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600" disabled={busy} onClick={() => void step(() => userbotLogin(st?.phone ?? phone, slot))}>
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
              void step(() => userbotPassword(password, slot));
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
            void step(() => userbotLogout(slot));
          }}
        />
      )}
    </div>
  );
}
