"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useState, useEffect } from "react";
import Icon from "./icons";

const EXTERNAL_LINKS = [
  { label: "Grafana", icon: "grafana", href: "https://grafana.legendary-trio.me" },
  { label: "MinIO", icon: "minio", href: "https://minio.legendary-trio.me" },
  { label: "RabbitMQ", icon: "rabbitmq", href: "https://rabbitmq.legendary-trio.me" },
  { label: "PgAdmin", icon: "pgadmin", href: "https://pgadmin.legendary-trio.me" },
  { label: "Portainer", icon: "portainer", href: "https://portainer.legendary-trio.me" },
  { label: "Infisical", icon: "infisical", href: "https://infisical.legendary-trio.me" },
  { label: "Mail", icon: "mail", href: "https://mailadmin.legendary-trio.me" },
  { label: "Webmail", icon: "webmail", href: "https://webmail.legendary-trio.me" },
];

const ADMIN_GROUPS = [
  {
    key: "jobs",
    icon: "jobs",
    label: "Jobs",
    links: [
      { href: "/admin/jobs", label: "View" },
      { href: "/admin/upload-video", label: "Upload" },
      { href: "/admin/calendar", label: "Calendar" },
    ],
  },
  {
    key: "accounts",
    icon: "accounts",
    label: "Accounts",
    links: [
      { href: "/admin/accounts", label: "View" },
      { href: "/admin/create-account", label: "Create" },
    ],
  },
  {
    key: "banners",
    icon: "banners",
    label: "Banners",
    links: [
      { href: "/admin/banners-list", label: "View" },
      { href: "/admin/banners", label: "Create" },
    ],
  },
  {
    key: "backgrounds",
    icon: "backgrounds",
    label: "Backgrounds",
    links: [
      { href: "/admin/backgrounds-list", label: "View" },
      { href: "/admin/backgrounds", label: "Create" },
    ],
  },
  {
    key: "channels",
    icon: "channels",
    label: "Channels",
    links: [{ href: "/admin/channels", label: "Monitoring" }],
  },
  {
    key: "clips",
    icon: "clips",
    label: "Clips",
    links: [{ href: "/admin/clips", label: "Approval" }],
  },
  {
    key: "twitch",
    icon: "twitch",
    label: "Twitch",
    links: [
      { href: "/admin/twitch", label: "Потоки" },
      { href: "/admin/twitch/clips", label: "Клипы и состояния" },
      { href: "/admin/compilations", label: "Подборки" },
      { href: "/admin/twitch/storage", label: "Хранение и очистка" },
      { href: "/admin/twitch/settings", label: "Настройки сервиса" },
    ],
  },
  {
    key: "youtube",
    icon: "youtube",
    label: "YouTube",
    links: [
      { href: "/admin/youtube", label: "Потоки" },
      { href: "/admin/youtube/new", label: "Новый поток" },
    ],
  },
  {
    key: "news",
    icon: "news",
    label: "News",
    links: [
      { href: "/admin/news", label: "Потоки" },
      { href: "/admin/news/posts", label: "Посты" },
      { href: "/admin/news/calendar", label: "Календарь" },
      { href: "/admin/news/ads", label: "Реклама" },
      { href: "/admin/news/sources", label: "Источники" },
      { href: "/admin/news/channels", label: "Telegram-каналы" },
    ],
  },
  {
    key: "stories",
    icon: "stories",
    label: "Stories",
    links: [{ href: "/admin/stories", label: "Истории" }],
  },
  {
    key: "ai",
    icon: "ai",
    label: "AI",
    links: [{ href: "/admin/ai", label: "Модели и расход" }],
  },
  {
    key: "legendary-ai",
    icon: "ai",
    label: "Legendary AI",
    links: [
      // exact: the other pages live under this path and must not light it up
      { href: "/admin/legendary-ai", label: "Настройки и расход", exact: true },
      { href: "/admin/legendary-ai/bot", label: "Бот: поиск и документы" },
      { href: "/admin/legendary-ai/presets", label: "Роли и стили" },
      { href: "/admin/legendary-ai/media", label: "Видео и музыка" },
      { href: "/admin/legendary-ai/api", label: "API" },
    ],
  },
];

const activePath = (pathname: string, href: string, exact = false) =>
  pathname === href || (!exact && pathname.startsWith(`${href}/`));

function ChevronIcon({ open }: { open: boolean }) {
  return (
    <svg
      className={`w-3.5 h-3.5 transition-transform duration-200 ${open ? "rotate-90" : ""}`}
      fill="none"
      stroke="currentColor"
      viewBox="0 0 24 24"
    >
      <path
        strokeLinecap="round"
        strokeLinejoin="round"
        strokeWidth={2}
        d="M9 5l7 7-7 7"
      />
    </svg>
  );
}

export default function Sidebar() {
  const pathname = usePathname();
  const [adminOpen, setAdminOpen] = useState(true);
  const [servicesOpen, setServicesOpen] = useState(true);

  // Each subgroup open state — default open if current path is in that group
  const initialGroupOpen = () =>
    Object.fromEntries(
      ADMIN_GROUPS.map((g) => [
        g.key,
        g.links.some((l) => activePath(pathname, l.href, "exact" in l && l.exact === true)),
      ]),
    );

  const [groupOpen, setGroupOpen] =
    useState<Record<string, boolean>>(initialGroupOpen);

  // Sync when pathname changes (e.g. navigation)
  useEffect(() => {
    setGroupOpen((prev) => {
      const next = { ...prev };
      for (const g of ADMIN_GROUPS) {
        if (g.links.some((l) => activePath(pathname, l.href, "exact" in l && l.exact === true))) {
          next[g.key] = true;
        }
      }
      return next;
    });
  }, [pathname]);

  function toggleGroup(key: string) {
    setGroupOpen((prev) => ({ ...prev, [key]: !prev[key] }));
  }

  return (
    <aside className="w-56 bg-slate-800 border-r border-slate-700 hidden md:flex flex-col shrink-0 overflow-y-auto">
      <div className="px-4 py-5 border-b border-slate-700">
        <span className="text-indigo-400 font-bold text-lg tracking-wide">
          Terex
        </span>
      </div>

      <nav className="flex-1 py-3">
        {/* Admin group */}
        <div>
          <button
            onClick={() => setAdminOpen((o) => !o)}
            aria-expanded={adminOpen}
            className="w-full flex items-center gap-2 px-4 py-2 text-xs font-semibold uppercase tracking-widest text-slate-400 hover:text-slate-200 transition-colors"
          >
            <ChevronIcon open={adminOpen} />
            Admin
          </button>

          {adminOpen && (
            <ul className="mt-1">
              {ADMIN_GROUPS.map((group) => {
                const isOpen = groupOpen[group.key] ?? false;
                const isGroupActive = group.links.some((l) =>
                  activePath(pathname, l.href, "exact" in l && l.exact === true),
                );
                return (
                  <li key={group.key}>
                    {/* Sub-group header */}
                    <button
                      onClick={() => toggleGroup(group.key)}
                      aria-expanded={isOpen}
                      className={`w-full flex items-center gap-2 px-5 py-1.5 text-xs font-medium transition-colors ${
                        isGroupActive
                          ? "text-indigo-300"
                          : "text-slate-400 hover:text-slate-200"
                      }`}
                    >
                      <ChevronIcon open={isOpen} />
                      <Icon name={group.icon} className="w-3.5 h-3.5" />
                      {group.label}
                    </button>

                    {/* Sub-group links */}
                    {isOpen && (
                      <ul>
                        {group.links.map((link) => {
                          const { href, label } = link;
                          const exact = "exact" in link && link.exact === true;
                          return (
                          <li key={href}>
                            <Link
                              href={href}
                              aria-current={
                                activePath(pathname, href, exact) ? "page" : undefined
                              }
                              className={`flex items-center gap-2 px-8 py-1.5 text-sm rounded-md mx-2 transition-colors ${
                                activePath(pathname, href, exact)
                                  ? "bg-indigo-600 text-white"
                                  : "text-slate-300 hover:bg-slate-700 hover:text-white"
                              }`}
                            >
                              {label}
                            </Link>
                          </li>
                          );
                        })}
                      </ul>
                    )}
                  </li>
                );
              })}
            </ul>
          )}
        </div>

        {/* Other Services group */}
        <div className="mt-4">
          <button
            onClick={() => setServicesOpen((o) => !o)}
            className="w-full flex items-center gap-2 px-4 py-2 text-xs font-semibold uppercase tracking-widest text-slate-400 hover:text-slate-200 transition-colors"
          >
            <ChevronIcon open={servicesOpen} />
            Other Services
          </button>

          {servicesOpen && (
            <ul className="mt-1">
              {EXTERNAL_LINKS.map((link) => (
                <li key={link.href}>
                  <a
                    href={link.href}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="flex items-center gap-2 px-6 py-2 text-sm text-slate-300 hover:bg-slate-700 hover:text-white rounded-md mx-2 transition-colors"
                  >
                    <Icon name={link.icon} className="w-4 h-4 text-slate-400" />
                    {link.label}
                    <svg
                      className="w-3 h-3 ml-auto text-slate-500"
                      fill="none"
                      stroke="currentColor"
                      viewBox="0 0 24 24"
                    >
                      <path
                        strokeLinecap="round"
                        strokeLinejoin="round"
                        strokeWidth={2}
                        d="M10 6H6a2 2 0 00-2 2v10a2 2 0 002 2h10a2 2 0 002-2v-4M14 4h6m0 0v6m0-6L10 14"
                      />
                    </svg>
                  </a>
                </li>
              ))}
            </ul>
          )}
        </div>
      </nav>
    </aside>
  );
}
