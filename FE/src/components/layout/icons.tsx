// Minimal 24x24 stroke icons (Lucide-style geometry). One stroke weight, inherits the text colour.
const PATHS: Record<string, string[]> = {
  jobs: ["M9 6h11", "M9 12h11", "M9 18h11", "M4 6h.01", "M4 12h.01", "M4 18h.01"],
  accounts: ["M20 21v-2a4 4 0 00-4-4H8a4 4 0 00-4 4v2", "M12 3a4 4 0 100 8 4 4 0 000-8z"],
  banners: ["M5 3h14a2 2 0 012 2v14a2 2 0 01-2 2H5a2 2 0 01-2-2V5a2 2 0 012-2z", "M8.5 7a1.5 1.5 0 100 3 1.5 1.5 0 000-3z", "M21 15l-5-5L5 21"],
  backgrounds: ["M12 2l10 5-10 5L2 7l10-5z", "M2 17l10 5 10-5", "M2 12l10 5 10-5"],
  channels: ["M12 10a2 2 0 100 4 2 2 0 000-4z", "M16.24 7.76a6 6 0 010 8.49", "M7.76 16.24a6 6 0 010-8.49", "M19.07 4.93a10 10 0 010 14.14", "M4.93 19.07a10 10 0 010-14.14"],
  clips: ["M4 2h16a2 2 0 012 2v16a2 2 0 01-2 2H4a2 2 0 01-2-2V4a2 2 0 012-2z", "M7 2v20", "M17 2v20", "M2 12h20", "M2 7h5", "M2 17h5", "M17 17h5", "M17 7h5"],
  twitch: ["M4 7h16a2 2 0 012 2v11a2 2 0 01-2 2H4a2 2 0 01-2-2V9a2 2 0 012-2z", "M17 2l-5 5-5-5"],
  youtube: ["M12 2a10 10 0 100 20 10 10 0 000-20z", "M10 8l6 4-6 4V8z"],
  news: ["M4 22h16a2 2 0 002-2V4a2 2 0 00-2-2H8a2 2 0 00-2 2v16a2 2 0 01-2 2zm0 0a2 2 0 01-2-2v-9a2 2 0 012-2h2", "M18 14h-8", "M15 18h-5", "M10 6h8v4h-8V6z"],
  stories: ["M2 3h6a4 4 0 014 4v14a3 3 0 00-3-3H2V3z", "M22 3h-6a4 4 0 00-4 4v14a3 3 0 013-3h7V3z"],
  ai: ["M12 3l1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9L12 3z", "M19 15l.7 1.8 1.8.7-1.8.7L19 20l-.7-1.8-1.8-.7 1.8-.7L19 15z"],
  grafana: ["M22 12h-4l-3 9L9 3l-3 9H2"],
  minio: ["M22 12H2", "M5.45 5.11L2 12v6a2 2 0 002 2h16a2 2 0 002-2v-6l-3.45-6.89A2 2 0 0016.76 4H7.24a2 2 0 00-1.79 1.11z", "M6 16h.01", "M10 16h.01"],
  rabbitmq: ["M8 3L4 7l4 4", "M4 7h16", "M16 21l4-4-4-4", "M20 17H4"],
  pgadmin: ["M12 2C7 2 3 3.34 3 5s4 3 9 3 9-1.34 9-3-4-3-9-3z", "M21 12c0 1.66-4 3-9 3s-9-1.34-9-3", "M3 5v14c0 1.66 4 3 9 3s9-1.34 9-3V5"],
  portainer: ["M16.5 9.4l-9-5.19", "M21 16V8a2 2 0 00-1-1.73l-7-4a2 2 0 00-2 0l-7 4A2 2 0 003 8v8a2 2 0 001 1.73l7 4a2 2 0 002 0l7-4A2 2 0 0021 16z", "M3.27 6.96L12 12.01l8.73-5.05", "M12 22.08V12"],
  infisical: ["M7.5 10a5.5 5.5 0 100 11 5.5 5.5 0 000-11z", "M21 2l-9.6 9.6", "M15.5 7.5l3 3L22 7l-3-3"],
  mail: ["M4 4h16a2 2 0 012 2v12a2 2 0 01-2 2H4a2 2 0 01-2-2V6a2 2 0 012-2z", "M22 7l-10 5L2 7"],
  webmail: ["M22 12h-6l-2 3h-4l-2-3H2", "M5.45 5.11L2 12v6a2 2 0 002 2h16a2 2 0 002-2v-6l-3.45-6.89A2 2 0 0016.76 4H7.24a2 2 0 00-1.79 1.11z"],
};

export default function Icon({ name, className = "w-4 h-4" }: { name: string; className?: string }) {
  return (
    <svg
      className={`${className} shrink-0`}
      fill="none"
      stroke="currentColor"
      strokeWidth={1.75}
      strokeLinecap="round"
      strokeLinejoin="round"
      viewBox="0 0 24 24"
      aria-hidden="true"
    >
      {(PATHS[name] ?? []).map((d, i) => (
        <path key={i} d={d} />
      ))}
    </svg>
  );
}
