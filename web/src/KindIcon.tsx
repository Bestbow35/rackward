// Small line icons per kind (stroke = currentColor).
export function KindIcon({ kind }: { kind: string }) {
  const p = { fill: "none", stroke: "currentColor", strokeWidth: 1.6, strokeLinecap: "round" as const, strokeLinejoin: "round" as const };
  switch (kind) {
    case "router":
      return (
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <circle cx="12" cy="12" r="8" {...p} />
          <path d="M8 12h8M12 8v8M9.5 9.5 12 7l2.5 2.5M9.5 14.5 12 17l2.5-2.5" {...p} />
        </svg>
      );
    case "switch":
    case "unmanaged":
      return (
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <rect x="3" y="8" width="18" height="8" rx="1.5" {...p} />
          <path d="M6.5 12h1M9.5 12h1M12.5 12h1M15.5 12h1" {...p} />
        </svg>
      );
    case "ap":
      return (
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path d="M5 10a10 10 0 0 1 14 0M8 13a6 6 0 0 1 8 0M11 16a2 2 0 0 1 2 0" {...p} />
          <circle cx="12" cy="18.5" r="0.8" {...p} />
        </svg>
      );
    case "server":
    case "nas":
      return (
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <rect x="5" y="4" width="14" height="7" rx="1.2" {...p} />
          <rect x="5" y="13" width="14" height="7" rx="1.2" {...p} />
          <path d="M8 7.5h.01M8 16.5h.01" {...p} />
        </svg>
      );
    case "client":
      return (
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <rect x="4" y="5" width="16" height="11" rx="1.2" {...p} />
          <path d="M9 19h6M12 16v3" {...p} />
        </svg>
      );
    default:
      return (
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <rect x="5" y="5" width="14" height="14" rx="2" {...p} />
        </svg>
      );
  }
}
