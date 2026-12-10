"use client";
import { useState, type ReactNode } from "react";

export const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
export const field = "w-full rounded-lg border border-slate-600 bg-slate-900 px-3 py-2 text-sm";
export const btn = "rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40";
export const btnGhost = "rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600";

// The error and "saved" lines of a settings form.
export function useNotice() {
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const view = (
    <>
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {notice && <p role="status" className="text-sm text-emerald-400">{notice}</p>}
    </>
  );
  return {
    view,
    fail: (e: unknown, badRequest?: string) => { setNotice(null); setError(msg(e) === "bad_request" && badRequest ? badRequest : msg(e)); },
    ok: (text = "Сохранено. Бот подхватит в течение 30 секунд.") => { setError(null); setNotice(text); },
    clear: () => { setError(null); setNotice(null); },
  };
}

// A page of the Legendary AI section: a title, a line about what it is, and the content.
export function Page({ title, hint, children }: { title: string; hint?: string; children: ReactNode }) {
  return (
    <div className="flex max-w-5xl flex-col gap-5 p-4 sm:p-6">
      <div className="flex flex-col gap-1">
        <h1 className="text-xl font-semibold">{title}</h1>
        {hint && <p className="text-sm text-slate-400">{hint}</p>}
      </div>
      {children}
    </div>
  );
}

export function Card({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-4 rounded-xl border border-slate-700 bg-slate-800 p-4">
      <h2 className="text-base font-semibold">{title}</h2>
      {children}
    </section>
  );
}
