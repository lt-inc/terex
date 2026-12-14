"use client";
import Link from "next/link";
import { usePathname } from "next/navigation";

const LINKS = [
  ["/admin/news/ads", "Посты", true],
  ["/admin/news/ads/runs", "Проходы", false],
  ["/admin/news/ads/campaigns", "Кампании", false],
  ["/admin/news/ads/chats", "Чаты", false],
  ["/admin/news/ads/discovery", "Поиск чатов", false],
  ["/admin/news/ads/userbot", "Аккаунты", false],
  ["/admin/news/ads/templates", "Шаблоны", false],
] as const;

// AdsNav is the second level of the Реклама tab: adverts, advertising passes, chats, the userbot account, templates.
export default function AdsNav() {
  const path = usePathname();
  return (
    <nav aria-label="Реклама" className="flex flex-wrap gap-2">
      {LINKS.map(([href, label, exact]) => {
        const active = exact ? path === href || /^\/admin\/news\/ads\/(\d+|new)/.test(path) : path === href || path.startsWith(`${href}/`);
        return (
          <Link key={href} href={href} className={`rounded-lg px-3 py-1.5 text-sm ${active ? "bg-slate-600 text-white" : "bg-slate-800 text-slate-300 hover:bg-slate-700"}`}>
            {label}
          </Link>
        );
      })}
    </nav>
  );
}
