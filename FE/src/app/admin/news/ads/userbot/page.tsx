"use client";
import { useCallback, useEffect, useState } from "react";
import NewsNav from "@/components/news/NewsNav";
import AdsNav from "@/components/news/AdsNav";
import ConfirmAction from "@/components/ui/ConfirmAction";
import { addUserbotSlot, fetchUserbots, setUserbotProxy, pauseUserbot, USERBOT_STATE_LABEL, fetchUserbot, userbotCode, userbotLogin, userbotLogout, userbotPassword } from "@/lib/news-broadcast";
import { relativeTime } from "@/lib/news-flow";
import type { UserbotStatus, UserbotOverview } from "@/types/broadcast";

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

const route = (s: UserbotStatus) => s.proxy_mode === "personal" ? "Свой SOCKS5" : s.proxy_mode === "shared" ? "Общий SOCKS5" : "Напрямую";

function ProxyField({ disabled, required = false }: { disabled: boolean; required?: boolean }) {
  return <label className="block text-sm">SOCKS5{!required && " (необязательно)"}
    <input type="password" className={input + " mt-1 block"} name="proxy" disabled={disabled} required={required}
      maxLength={1024} placeholder="socks5://user:password@host:port" autoComplete="new-password" />
    <span className="mt-1 block text-xs text-slate-400">Можно без логина и пароля. Адрес хранится в зашифрованном виде.</span>
  </label>;
}

export default function UserbotPage() {
  const [st, setSt] = useState<UserbotStatus | null>(null);
  const [slot, setSlot] = useState(1);
  const [accounts, setAccounts] = useState<UserbotOverview[]>([]);
  const [loadError, setLoadError] = useState("");
  const [adding, setAdding] = useState(false);
  const [importFile, setImportFile] = useState(false);
  const [phone, setPhone] = useState("");
  const [code, setCode] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [confirmLogout, setConfirmLogout] = useState(false);

  const load = useCallback(async (signal: AbortSignal) => {
    try {
      const [status, list] = await Promise.all([fetchUserbot(signal, slot), fetchUserbots(signal)]);
      if (signal.aborted) return;
      setSt(status);
      setAccounts(list);
      setLoadError("");
    } catch (e) {
      if (!signal.aborted) setLoadError(msg(e));
    }
  }, [slot]);
  useEffect(() => {
    if (busy) return;
    const controller = new AbortController();
    void load(controller.signal);
    const t = setInterval(() => void load(controller.signal), 5000);
    return () => { clearInterval(t); controller.abort(); };
  }, [load, busy]);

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

  async function addAccount(form: HTMLFormElement) {
    setBusy(true);
    setError("");
    try {
      const data = new FormData(form);
      const proxy = String(data.get("proxy") ?? "").trim();
      const input: Parameters<typeof addUserbotSlot>[0] = { proxy, paused: data.has("paused") };
      if (importFile) {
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
        Object.assign(input, { session: await sessionBase64(file), phone: expectedPhone, expected_user_id: userID });
      }
      const { slot: newSlot } = await addUserbotSlot(input);
      form.reset();
      setAdding(false);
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

  function selectSlot(id: number) {
    if (slot !== id) {
      setSt(null); setPhone(""); setCode(""); setPassword(""); setConfirmLogout(false); setError(""); setSlot(id);
    }
    setAdding(false);
  }

  const state = st?.state ?? "connecting";
  const delivery = st?.code_delivery ?? "";
  const canEnterCode = delivery !== "email_setup" && delivery !== "firebase_sms";
  const textCode = delivery === "sms_word" || delivery === "sms_phrase";
  return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <h1 className="text-xl font-semibold">Аккаунты рассылки</h1>
      <NewsNav />
      <AdsNav />
      <section className="rounded-xl border border-slate-700 bg-slate-800/60 p-4">
        <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 className="font-medium">Участвуют в рассылке {st?.ready_count ?? "…"} из {accounts.length}</h2>
            <p className="text-xs text-slate-400">За последние 7 дней · выберите аккаунт для настройки</p>
          </div>
          <button type="button" className={primary} disabled={busy || !accounts.length} onClick={() => {setAdding(!adding); setImportFile(false); setError("");}}>
            {adding ? "Закрыть" : "+ Подключить аккаунт"}
          </button>
        </div>
        {loadError && <p role="alert" className="text-sm text-red-300">{loadError}</p>}
        <div className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
          {accounts.map((a) => (
            <button type="button" key={a.slot} disabled={busy} onClick={() => selectSlot(a.slot)}
              aria-pressed={!adding && slot === a.slot}
              className={"min-w-0 rounded-lg border p-3 text-left text-sm hover:bg-slate-700/50 " + (!adding && slot === a.slot ? "border-indigo-400 bg-indigo-400/10" : "border-slate-700 bg-slate-900/50")}>
              <span className="flex justify-between gap-2">
                <b className="truncate">№{a.slot} · {a.name || a.username || "Аккаунт"}</b>
                <span className="shrink-0 text-xs text-slate-400">{route(a)}</span>
              </span>
              <span className={a.paused || a.state !== "ready" || a.pause_until ? "text-amber-300" : "text-emerald-300"}>
                {a.state !== "ready" ? USERBOT_STATE_LABEL[a.state] : a.paused ? "На паузе вручную" : a.active_run_id ? "Проход №" + a.active_run_id : a.pause_until
                  ? (a.pause_reason === "pace" ? "Пауза" : "Ожидание Telegram") + " до " + new Date(a.pause_until).toLocaleString("ru-RU") : "Готов к отправке"}
              </span>
              <span className="mt-2 grid grid-cols-3 gap-1 border-t border-slate-700 pt-2">
                {[["Отправлено", a.stats.sent], ["Вступило", a.stats.joins], ["Удалено", a.stats.deleted]].map(([label, count]) =>
                  <span key={label}><span className="block text-xs text-slate-400">{label}</span><b>{count}</b></span>)}
              </span>
              <span className="mt-1 block text-xs text-slate-400">
                Ошибок {a.stats.failed} · запретов {a.stats.denied} · заявок {a.stats.pending}
              </span>
              {a.stats.last_sent && <span className="block text-xs text-slate-400">Последняя отправка {relativeTime(a.stats.last_sent)}</span>}
              {a.stats.uncertain > 0 && <span className="block text-xs text-amber-300">Проверить вручную · {a.stats.uncertain}</span>}
            </button>
          ))}
        </div>
      </section>
      {adding && <section className="max-w-2xl rounded-xl border border-slate-700 bg-slate-800/60 p-4">
        <h2 className="mb-3 font-medium">Новый аккаунт</h2>
        <div className="flex flex-wrap gap-2">
          {["По телефону", "Из файла Telethon"].map((label, i) => <button key={label} type="button" aria-pressed={importFile === !!i} disabled={busy}
            onClick={() => {setImportFile(!!i); setError("");}} className={importFile === !!i ? primary : "rounded-lg bg-slate-700 px-4 py-2 text-sm"}>{label}</button>)}
        </div>
        <form className="mt-4 flex flex-col gap-3" onSubmit={(e) => {e.preventDefault(); void addAccount(e.currentTarget);}}>
          {importFile ? <>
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
          </> : <p className="text-sm text-slate-300">После подключения укажите телефон, введите код Telegram и пароль, если включена двухфакторная защита. Можно использовать свободную карточку «Нужен вход» выше.</p>}
          <label className="flex items-center gap-2 text-sm"><input type="checkbox" name="paused" defaultChecked disabled={busy} />Подключить на паузе до ручного включения</label>
          <ProxyField disabled={busy} />
          <p className="text-xs text-slate-400">Пустое поле оставляет настройки сервера. Прокси применяется уже при первой проверке сессии.</p>
          <div><button type="submit" className={primary} disabled={busy}>{busy ? "Подключаем…" : importFile ? "Проверить и подключить" : "Перейти к входу"}</button></div>
        </form>
      </section>}
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {!adding && <section key={slot} className="flex max-w-2xl flex-col gap-4 rounded-xl border border-slate-700 bg-slate-800/60 p-4">
        <div>
          <div className="text-xs text-slate-400">Аккаунт №{slot} · {st && route(st)}</div>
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

        {!!st?.slots && <div>
          <button type="button" className={primary} disabled={busy} onClick={() => void step(() => pauseUserbot(slot, !st.paused))}>
            {st.paused ? "Включить в рассылку" : "Приостановить рассылку для аккаунта"}
          </button>
          <p className="mt-1 text-xs text-slate-400">{st.paused ? "Новые задания не выдаются. Сессия остаётся подключённой." : "Аккаунт сможет брать задания сразу после входа."}</p>
        </div>}
        {st && st.slots && state !== "code_sent" && state !== "need_password" ? (
          <details className="rounded-lg border border-slate-700 p-3">
            <summary className="cursor-pointer text-sm">Подключение · {route(st)}</summary>
            <form className="mt-3 flex flex-col gap-3" onSubmit={(e) => {
              e.preventDefault();
              const form = e.currentTarget;
              const proxy = String(new FormData(form).get("proxy") ?? "").trim();
              if (proxy) void step(async () => { const result = await setUserbotProxy(slot, proxy); form.reset(); return result; });
            }}>
              <ProxyField disabled={busy} required />
              <p className="text-xs text-slate-400">Переподключится только этот аккаунт. При сбое SOCKS5 прямое соединение не используется.</p>
              <div className="flex flex-wrap gap-3">
                <button className={primary} disabled={busy}>Применить SOCKS5</button>
                {st.proxy_mode === "personal" && <button type="button" disabled={busy} className="text-sm text-sky-300" onClick={() => void step(() => setUserbotProxy(slot, ""))}>Вернуть настройки сервера</button>}
              </div>
            </form>
          </details>
        ) : null}
        {state === "disabled" && !st?.last_error && (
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
      </section>}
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
